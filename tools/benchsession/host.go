package main

import (
	"context"
	"fmt"
	"sort"
	"time"
)

type processStat struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Group int    `json:"group"`
	Ticks uint64 `json:"ticks"`
	Start uint64 `json:"start"`
	Flags uint64 `json:"flags"`
}
type ioPressureTotals struct {
	Some uint64 `json:"someMicros"`
	Full uint64 `json:"fullMicros"`
}
type hostSnapshot struct {
	At            time.Time         `json:"utc"`
	Load          [3]float64        `json:"load"`
	Governor      map[string]string `json:"governor"`
	Affinity      string            `json:"affinity"`
	BusyTicks     uint64            `json:"busyTicks"`
	IOPressure    string            `json:"ioPressure,omitempty"`
	IOTotals      *ioPressureTotals `json:"ioTotals,omitempty"`
	IOUnavailable string            `json:"ioUnavailable,omitempty"`
	// Non-nil (including []) means all visible task states were sampled.
	// Only D tasks are retained; process CPU ticks remain in Processes.
	BlockedTasks []activity          `json:"blockedTasks"`
	Processes    map[int]processStat `json:"-"`
}
type activity struct {
	PID   int     `json:"pid"`
	Start uint64  `json:"processStart,omitempty"`
	Ticks uint64  `json:"cpuTicks,omitempty"`
	TID   int     `json:"tid,omitempty"`
	Name  string  `json:"name"`
	Cores float64 `json:"cores"`
	Group int     `json:"group,omitempty"`
	Flags uint64  `json:"flags,omitempty"`
}
type ioStallInterval struct {
	SomeFraction    float64   `json:"someFraction"`
	FullFraction    float64   `json:"fullFraction"`
	OwnedBlocked    bool      `json:"ownedBlocked"`
	LowerBound      bool      `json:"lowerBound,omitempty"`
	ObservedFrom    time.Time `json:"observedFrom,omitempty"`
	ObservedThrough time.Time `json:"observedThrough,omitempty"`
}
type telemetry struct {
	WindowStarted   time.Time        `json:"windowStarted,omitempty"`
	PostExit        bool             `json:"postExit,omitempty"`
	Host            hostSnapshot     `json:"host"`
	BackgroundCores float64          `json:"backgroundCores"`
	Active          []activity       `json:"active,omitempty"`
	IOWaiters       []activity       `json:"externalIOWaiters,omitempty"`
	KernelWaiters   []activity       `json:"kernelBlockedTasks,omitempty"`
	OwnedWaiters    []activity       `json:"ownedBlockedTasks,omitempty"`
	IOStall         *ioStallInterval `json:"ioStall,omitempty"`
	IOUnavailable   bool             `json:"ioUnavailable,omitempty"`
}
type observer interface {
	Snapshot() (hostSnapshot, error)
	TickRate() float64
	SelfSeconds() (float64, error)
}
type clock interface {
	Now() time.Time
	Sleep(context.Context, time.Duration) error
}
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func waitQuiet(ctx context.Context, obs observer, c clock, limit time.Duration, log func(hostSnapshot)) error {
	deadline := c.Now().Add(limit)
	for {
		if e := ctx.Err(); e != nil {
			return e
		}
		s, e := obs.Snapshot()
		if e != nil {
			return e
		}
		log(s)
		if s.Load[0] < 1 {
			return nil
		}
		left := deadline.Sub(c.Now())
		if left <= 0 {
			return fmt.Errorf("quiet-host wait expired (load %.2f)", s.Load[0])
		}
		if left > time.Second {
			left = time.Second
		}
		if e = c.Sleep(ctx, left); e != nil {
			return e
		}
	}
}

type processIdentity struct {
	pid   int
	start uint64
}

type ancestorReader func(pid int) (ppid int, comm string, start uint64, ok bool)

// ancestorIdentities walks the process's parent chain up to the desktop
// session boundary and returns the programs that drive the benchmark: the
// orchestrating agent, its shell wrappers, and the terminal that renders it.
// Their CPU is fixed overhead present identically in every variant, so it is
// excluded from external CPU accounting and disclosed in the evidence instead.
func ancestorIdentities(self int, read ancestorReader) (map[processIdentity]bool, []string) {
	ids := map[processIdentity]bool{}
	names := []string{}
	seen := map[int]bool{}
	for pid := self; pid > 1 && !seen[pid]; {
		seen[pid] = true
		ppid, comm, start, ok := read(pid)
		if !ok {
			break
		}
		switch comm {
		case "systemd", "init", "Hyprland":
			return ids, names
		}
		ids[processIdentity{pid: pid, start: start}] = true
		names = append(names, fmt.Sprintf("%d:%s", pid, comm))
		pid = ppid
	}
	return ids, names
}

func background(before, after hostSnapshot, group, self int, hz float64, intermediate ...hostSnapshot) (float64, []activity) {
	return backgroundExcluding(before, after, group, nil, self, hz, intermediate...)
}

// backgroundExcluding subtracts the caller's own CPU and every excluded
// identity from the window's tick delta. Excluded identities are matched by
// (pid, start) because a released process's PID may be reused; prior ticks
// always come from the unfiltered before table so a process owned earlier in
// the window cannot be charged with its whole lifetime after release.
func backgroundExcluding(before, after hostSnapshot, group int, excluded map[processIdentity]bool, self int, hz float64, intermediate ...hostSnapshot) (float64, []activity) {
	seconds := after.At.Sub(before.At).Seconds()
	if seconds <= 0 {
		return 0, nil
	}
	totalTicks := uint64(0)
	active := []activity{}
	count := func(pid int, p processStat) {
		if pid == self || p.Group == group || excluded[processIdentity{pid, p.Start}] {
			return
		}
		prior := uint64(0)
		if old, ok := before.Processes[pid]; ok && old.Start == p.Start {
			prior = old.Ticks
		}
		if p.Ticks < prior {
			return
		}
		cores := float64(p.Ticks-prior) / hz / seconds
		totalTicks += p.Ticks - prior
		if cores >= 0.02 {
			active = append(active, activity{PID: pid, Start: p.Start, Ticks: p.Ticks - prior, Name: p.Name, Cores: cores})
		}
	}
	if len(intermediate) == 0 {
		for pid, p := range after.Processes {
			count(pid, p)
		}
	} else {
		// Exit is an extra observation inside this same window. A process may
		// disappear before End, or its PID may be reused; neither event erases
		// already observed CPU. Maxima per identity avoid counting survivors
		// twice. All identities share the full window's denominator above.
		seen := map[processIdentity]processStat{}
		visit := func(s hostSnapshot) {
			for pid, p := range s.Processes {
				if pid == self || p.Group == group || excluded[processIdentity{pid, p.Start}] {
					continue
				}
				key := processIdentity{pid, p.Start}
				if old, ok := seen[key]; !ok || p.Ticks > old.Ticks {
					seen[key] = p
				}
			}
		}
		for _, s := range intermediate {
			visit(s)
		}
		visit(after)
		for key, p := range seen {
			count(key.pid, p)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].Cores == active[j].Cores {
			if active[i].PID == active[j].PID {
				return active[i].Start < active[j].Start
			}
			return active[i].PID < active[j].PID
		}
		return active[i].Cores > active[j].Cores
	})
	if len(active) > 10 {
		active = active[:10]
	}
	return float64(totalTicks) / hz / seconds, active
}

// PF_KTHREAD is defined by Linux include/linux/sched.h. A kernel task's D
// state is an uninterruptible wait, not proof of disk I/O. Names, PID and PPID
// are deliberately irrelevant to this classification.
const pfKernelThread = 0x00200000

type blockedTasks struct{ External, Owned, Kernel []activity }

func classifyBlocked(s hostSnapshot, group, self int) blockedTasks {
	var blocked blockedTasks
	tasks := s.BlockedTasks
	if tasks == nil {
		// Compatibility for synthetic observers made before task inventories.
		// procObserver always supplies a non-nil inventory, including empty.
		for pid, row := range s.Processes {
			if row.State == "D" {
				tasks = append(tasks, activity{PID: pid, TID: pid, Name: row.Name, Group: row.Group, Flags: row.Flags})
			}
		}
	}
	for _, a := range tasks {
		switch {
		case a.Flags&pfKernelThread != 0:
			blocked.Kernel = append(blocked.Kernel, a)
		case a.PID == self:
			continue
		case a.Group == group:
			blocked.Owned = append(blocked.Owned, a)
		default:
			blocked.External = append(blocked.External, a)
		}
	}
	for _, rows := range [][]activity{blocked.External, blocked.Owned, blocked.Kernel} {
		sort.Slice(rows, func(a, b int) bool {
			if rows[a].PID == rows[b].PID {
				return rows[a].TID < rows[b].TID
			}
			return rows[a].PID < rows[b].PID
		})
	}
	return blocked
}

// mergeActivities returns the union of blocked-task lists in pid/tid order,
// keeping one row per task identity. The telemetry carries this union so the
// emitted owned evidence matches the endpoints used for I/O attribution.
func mergeActivities(groups ...[]activity) []activity {
	type task struct {
		pid, tid int
		start    uint64
	}
	seen := map[task]bool{}
	result := []activity{}
	for _, rows := range groups {
		for _, row := range rows {
			key := task{row.PID, row.TID, row.Start}
			if seen[key] {
				continue
			}
			seen[key] = true
			result = append(result, row)
		}
	}
	sort.Slice(result, func(a, b int) bool {
		if result[a].PID == result[b].PID {
			return result[a].TID < result[b].TID
		}
		return result[a].PID < result[b].PID
	})
	return result
}

// Retain this helper/JSON field name for existing readers. Its values now
// mean external userspace D-state tasks; they are not proof of disk I/O.
func externalIOWaiters(s hostSnapshot, group, self int) []activity {
	return classifyBlocked(s, group, self).External
}
