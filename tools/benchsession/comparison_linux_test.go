//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

type ownedObserver struct {
	pid   int
	group int
	at    time.Time
	ticks uint64
}

func (o *ownedObserver) TickRate() float64             { return 100 }
func (o *ownedObserver) SelfSeconds() (float64, error) { return 0, nil }
func (o *ownedObserver) Snapshot() (hostSnapshot, error) {
	o.at = o.at.Add(100 * time.Millisecond)
	o.ticks += 25
	s := hostSnapshot{At: o.at, Affinity: "0-1", Governor: map[string]string{"0": "performance"}, BusyTicks: o.ticks, Processes: map[int]processStat{}}
	if o.pid != 0 {
		s.Processes[o.pid] = processStat{Name: "fixture descendant", Group: o.group, State: "D", Start: 1, Ticks: o.ticks}
	}
	return s, nil
}

func TestComparisonMonitorOwnsOnlyRegisteredGroup(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
	setProcessGroup(cmd)
	o := &ownedObserver{at: time.Unix(100, 0)}
	m := &comparisonMonitor{obs: o, p: testPlan(t)}
	if e := m.startOwned(cmd); e != nil {
		t.Fatal(e)
	}
	defer func() {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		cmd.Wait()
	}()
	if m.group != cmd.Process.Pid {
		t.Fatalf("launch did not register ownership: %d", m.group)
	}
	if e := m.startOwned(cmd); e == nil {
		t.Fatal("second owned launch accepted")
	}
	o.pid, o.group = cmd.Process.Pid+1, cmd.Process.Pid
	if _, e := m.Snapshot(); e != nil {
		t.Fatal(e)
	}
	point := m.points[len(m.points)-1]
	if len(point.OwnedBlocked) != 1 || point.OwnedBlocked[0].PID != o.pid {
		t.Fatalf("owned task not classified as owned: %+v", point)
	}
	m.releaseOwned(cmd.Process.Pid)
	if m.group != 0 {
		t.Fatal("group not released")
	}
	if _, e := m.Snapshot(); e != nil {
		t.Fatal(e)
	}
	point = m.points[len(m.points)-1]
	if len(point.OwnedBlocked) != 0 || len(classifyBlocked(point.Host, 0, os.Getpid()).External) != 1 {
		t.Fatalf("released group not external again: %+v", point)
	}
	first, last := m.points[0], m.points[len(m.points)-1]
	if cores, _ := backgroundExcluding(first.Host, last.Host, -1, ownedIdentities(m.points), os.Getpid(), 100); cores != 0 {
		t.Fatalf("owned identity charged as external: %g", cores)
	}
	if cores, _ := background(first.Host, last.Host, -1, os.Getpid(), 100); cores == 0 {
		t.Fatal("fixture ticks did not accumulate; exclusion untested")
	}
}

// The reporter corroborates an owned I/O attribution with the row's
// ownedBlockedTasks. The producer attributes from the window's endpoints, so
// it must emit the same union; an owned D task seen only at the previous
// observation must still appear in the row.
func TestJobTelemetryOwnedEvidenceMatchesAttribution(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
	calls := 0
	obs := windowObserver{snapshot: func() (hostSnapshot, error) {
		calls++
		s := windowSnapshot(time.Now().UTC(), 0)
		s.IOTotals = &ioPressureTotals{Some: uint64(calls) * 1000, Full: uint64(calls) * 100}
		s.Processes = map[int]processStat{}
		if cmd.Process != nil {
			state := "S"
			if calls == 2 {
				state = "D"
			}
			s.Processes[4242] = processStat{Name: "owned fixture", Group: cmd.Process.Pid, Start: 1, State: state}
		}
		return s, nil
	}}
	var r jobRecord
	var rows []telemetry
	executeProcess(context.Background(), cmd, obs, 250*time.Millisecond, 600*time.Millisecond, func(row telemetry) error {
		rows = append(rows, row)
		return nil
	}, &r)
	if !r.TimedOut {
		t.Fatalf("fixture did not live to its timeout: %+v", r)
	}
	seen := false
	for _, row := range rows {
		if row.IOStall != nil && row.IOStall.OwnedBlocked {
			seen = true
			if len(row.OwnedWaiters) == 0 {
				t.Fatalf("owned stall row lacks corroborating task: %+v", row)
			}
		}
	}
	if !seen {
		t.Fatal("fixture never exercised owned attribution")
	}
}

func TestComparisonContextSkipsPerJobQuietWait(t *testing.T) {
	p := testPlan(t)
	p.SampleInterval = "50ms"
	j := p.Groups[0].Jobs[0]
	j.Cwd = p.Root
	j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "exit-now", "GORACE": "atexit_sleep_ms=0"}
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	folder := t.TempDir()
	measureJob(context.Background(), p, j, folder, &fakeObserver{}, prov.Artifacts)
	if _, e := os.Stat(filepath.Join(folder, "wait.jsonl")); e != nil {
		t.Fatalf("legacy job lacks quiet proof: %v", e)
	}
	m := &comparisonMonitor{obs: &fakeObserver{}, p: p}
	grouped := t.TempDir()
	ctx := context.WithValue(context.Background(), comparisonContextKey{}, m)
	measureJob(ctx, p, j, grouped, &fakeObserver{}, prov.Artifacts)
	if _, e := os.Stat(filepath.Join(grouped, "wait.jsonl")); e == nil {
		t.Fatal("comparison job repeated the per-job quiet wait")
	}
	if m.group != 0 {
		t.Fatal("comparison job did not release its process group")
	}
}
