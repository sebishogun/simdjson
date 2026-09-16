//go:build linux

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type procObserver struct {
	root string
	hz   float64
}

func sameChangeTime(a, b os.FileInfo) bool {
	x, ok := a.Sys().(*syscall.Stat_t)
	y, other := b.Sys().(*syscall.Stat_t)
	return ok && other && x.Ctim == y.Ctim
}

func newObserver() (observer, error) {
	data, e := os.ReadFile("/proc/self/auxv")
	if e != nil {
		return nil, e
	}
	width := strconv.IntSize / 8
	read := func(b []byte) uint64 {
		if width == 8 {
			return binary.NativeEndian.Uint64(b)
		}
		return uint64(binary.NativeEndian.Uint32(b))
	}
	for i := 0; i+2*width <= len(data); i += 2 * width {
		if read(data[i:]) == 17 {
			hz := read(data[i+width:])
			if hz > 0 {
				return &procObserver{"/proc", float64(hz)}, nil
			}
		}
	}
	return nil, fmt.Errorf("AT_CLKTCK unavailable: cannot measure background CPU")
}

// readAncestor reports one process's parent, name and start identity from
// /proc for the orchestrator exclusion walk.
func readAncestor(pid int) (int, string, uint64, bool) {
	data, e := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if e != nil {
		return 0, "", 0, false
	}
	begin, end := strings.IndexByte(string(data), '('), strings.LastIndexByte(string(data), ')')
	if begin < 0 || end <= begin {
		return 0, "", 0, false
	}
	f := strings.Fields(string(data[end+1:]))
	if len(f) < 20 {
		return 0, "", 0, false
	}
	ppid, e := strconv.Atoi(f[1])
	if e != nil {
		return 0, "", 0, false
	}
	start, e := strconv.ParseUint(f[19], 10, 64)
	if e != nil {
		return 0, "", 0, false
	}
	return ppid, string(data[begin+1 : end]), start, true
}

func currentOrchestratorIdentities() (map[processIdentity]bool, []string) {
	ids, names := ancestorIdentities(os.Getpid(), readAncestor)
	// A detached controller has no ancestor in common with the program that
	// launched it, so the walk cannot see the agent or its terminal. The
	// launcher names those PIDs explicitly instead; they are fixed overhead
	// present in every variant, exactly like the walk's own exclusion.
	for _, field := range strings.Split(os.Getenv("BENCHSESSION_EXCLUDE_PIDS"), ",") {
		pid, e := strconv.Atoi(strings.TrimSpace(field))
		if e != nil || pid <= 1 {
			continue
		}
		_, comm, start, ok := readAncestor(pid)
		if !ok {
			continue
		}
		if ids == nil {
			ids = map[processIdentity]bool{}
		}
		ids[processIdentity{pid: pid, start: start}] = true
		names = append(names, fmt.Sprintf("%d:%s", pid, comm))
	}
	return ids, names
}

func (p *procObserver) TickRate() float64 { return p.hz }
func (p *procObserver) SelfSeconds() (float64, error) {
	var usage syscall.Rusage
	if e := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); e != nil {
		return 0, e
	}
	return float64(usage.Utime.Sec+usage.Stime.Sec) + float64(usage.Utime.Usec+usage.Stime.Usec)/1e6, nil
}
func parseProcessStat(data string) (processStat, error) {
	begin, end := strings.IndexByte(data, '('), strings.LastIndexByte(data, ')')
	if begin < 0 || end <= begin {
		return processStat{}, fmt.Errorf("invalid process stat")
	}
	f := strings.Fields(data[end+1:])
	if len(f) < 20 {
		return processStat{}, fmt.Errorf("short process stat")
	}
	group, e := strconv.Atoi(f[2])
	if e != nil {
		return processStat{}, e
	}
	flags, e := strconv.ParseUint(f[6], 10, 64)
	if e != nil {
		return processStat{}, e
	}
	u, e := strconv.ParseUint(f[11], 10, 64)
	if e != nil {
		return processStat{}, e
	}
	s, e := strconv.ParseUint(f[12], 10, 64)
	if e != nil {
		return processStat{}, e
	}
	start, e := strconv.ParseUint(f[19], 10, 64)
	if e != nil {
		return processStat{}, e
	}
	return processStat{Name: data[begin+1 : end], State: f[0], Group: group, Ticks: u + s, Start: start, Flags: flags}, nil
}
func (p *procObserver) Snapshot() (hostSnapshot, error) {
	s := hostSnapshot{At: time.Now().UTC(), Processes: map[int]processStat{}, Governor: map[string]string{}, BlockedTasks: []activity{}}
	data, e := os.ReadFile(filepath.Join(p.root, "loadavg"))
	if e != nil {
		return s, e
	}
	f := strings.Fields(string(data))
	if len(f) < 3 {
		return s, fmt.Errorf("short loadavg")
	}
	for i := 0; i < 3; i++ {
		v, e := strconv.ParseFloat(f[i], 64)
		if e != nil || !finite(v) || v < 0 {
			return s, fmt.Errorf("invalid load average")
		}
		s.Load[i] = v
	}
	data, e = os.ReadFile(filepath.Join(p.root, "stat"))
	if e != nil {
		return s, e
	}
	f = strings.Fields(strings.SplitN(string(data), "\n", 2)[0])
	if len(f) < 9 || f[0] != "cpu" {
		return s, fmt.Errorf("invalid CPU stat")
	}
	for _, i := range []int{1, 2, 3, 6, 7, 8} {
		n, e := strconv.ParseUint(f[i], 10, 64)
		if e != nil {
			return s, e
		}
		s.BusyTicks += n
	}
	data, e = os.ReadFile(filepath.Join(p.root, "self/status"))
	if e != nil {
		return s, e
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "Cpus_allowed_list:") {
			s.Affinity = strings.TrimSpace(strings.TrimPrefix(line, "Cpus_allowed_list:"))
		}
	}
	if s.Affinity == "" {
		return s, fmt.Errorf("CPU affinity unavailable")
	}
	if data, e := os.ReadFile(filepath.Join(p.root, "pressure/io")); e == nil {
		s.IOPressure = string(data)
		s.IOTotals, e = parseIOPressure(s.IOPressure)
		if e != nil {
			return s, e
		}
	} else {
		s.IOUnavailable = e.Error()
	}
	policies, e := filepath.Glob("/sys/devices/system/cpu/cpufreq/policy*/scaling_governor")
	if e != nil {
		return s, e
	}
	for _, path := range policies {
		v, e := os.ReadFile(path)
		if e != nil {
			return s, e
		}
		s.Governor[filepath.Base(filepath.Dir(path))] = strings.TrimSpace(string(v))
	}
	entries, e := os.ReadDir(p.root)
	if e != nil {
		return s, e
	}
	for _, entry := range entries {
		pid, e := strconv.Atoi(entry.Name())
		if e != nil {
			continue
		}
		data, e := os.ReadFile(filepath.Join(p.root, entry.Name(), "stat"))
		if e != nil {
			// A process or thread can exit between readdir and stat; the
			// kernel reports that as ENOENT or ESRCH depending on which part
			// of the pid namespace entry is already gone.
			if os.IsNotExist(e) || errors.Is(e, syscall.ESRCH) {
				continue
			}
			return s, fmt.Errorf("read process %d: %w", pid, e)
		}
		row, e := parseProcessStat(string(data))
		if e != nil {
			return s, fmt.Errorf("parse process %d: %w", pid, e)
		}
		s.Processes[pid] = row
		// /proc/PID/stat reports process-wide CPU, but only the leader's
		// state. Inspect /task/TID/stat for every worker's blocked state;
		// never add those per-thread CPU ticks to process-wide accounting.
		taskDir := filepath.Join(p.root, entry.Name(), "task")
		tasks, e := os.ReadDir(taskDir)
		if e != nil {
			if os.IsNotExist(e) { // Process exited during this observation.
				continue
			}
			return s, fmt.Errorf("read tasks for process %d: %w", pid, e)
		}
		for _, task := range tasks {
			tid, e := strconv.Atoi(task.Name())
			if e != nil {
				continue
			}
			data, e := os.ReadFile(filepath.Join(taskDir, task.Name(), "stat"))
			if e != nil {
				// Thread exited during this observation. The kernel reports
				// ENOENT or ESRCH depending on how far the exit has gone.
				if os.IsNotExist(e) || errors.Is(e, syscall.ESRCH) {
					continue
				}
				return s, fmt.Errorf("read process %d task %d: %w", pid, tid, e)
			}
			state, e := parseProcessStat(string(data))
			if e != nil {
				return s, fmt.Errorf("parse process %d task %d: %w", pid, tid, e)
			}
			if state.State == "D" {
				s.BlockedTasks = append(s.BlockedTasks, activity{PID: pid, TID: tid, Name: state.Name, Group: state.Group, Flags: state.Flags})
			}
		}
	}
	return s, nil
}
