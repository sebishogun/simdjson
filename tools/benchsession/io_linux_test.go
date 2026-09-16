//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestKernelThreadFlagAndBlockedClassification(t *testing.T) {
	fields := []string{"D", "999", "42", "0", "0", "0", strconv.FormatUint(pfKernelThread, 10), "0", "0", "0", "0", "30", "40", "0", "0", "0", "0", "0", "0", "99"}
	kernel, err := parseProcessStat("123 (ordinary-looking name) " + strings.Join(fields, " "))
	if err != nil || kernel.Flags&pfKernelThread == 0 {
		t.Fatalf("kernel flag not parsed: %+v %v", kernel, err)
	}
	state := hostSnapshot{Processes: map[int]processStat{
		123: kernel,
		124: {Name: "kworker/u129:9", State: "D", Group: 100}, // A name grants no exemption.
		125: {Name: "owned writer", State: "D", Group: 200},
		126: {Name: "controller", State: "D", Group: 300},
	}}
	blocked := classifyBlocked(state, 200, 126)
	if len(blocked.Kernel) != 1 || blocked.Kernel[0].PID != 123 || len(blocked.External) != 1 || blocked.External[0].PID != 124 || len(blocked.Owned) != 1 || blocked.Owned[0].PID != 125 {
		t.Fatalf("incorrect blocked-task classification: %+v", blocked)
	}
	if blocked.Kernel[0].Flags&pfKernelThread == 0 {
		t.Fatal("kernel classification evidence omitted")
	}
}

func TestProcWorkerStatesWithoutDoubleCountingCPU(t *testing.T) {
	root := t.TempDir()
	stat := func(pid int, state string, group int, flags uint64, ticks int) string {
		return fmt.Sprintf("%d (fixture task) %s 1 %d 0 0 0 %d 0 0 0 0 %d 0 0 0 0 0 0 0 99", pid, state, group, flags, ticks)
	}
	files := map[string]string{
		"loadavg": "0.1 0.1 0.1 1/10 1\n", "stat": "cpu 0 0 0 0 0 0 0 0\n", "self/status": "Cpus_allowed_list:\t0\n",
		"123/stat":          stat(123, "S", 123, 0, 10),
		"123/task/123/stat": stat(123, "S", 123, 0, 1),
		"123/task/124/stat": stat(124, "D", 123, 0, 9),
		"200/stat":          stat(200, "S", 200, 0, 20),
		"200/task/200/stat": stat(200, "S", 200, 0, 2),
		"200/task/201/stat": stat(201, "D", 200, 0, 18),
		"300/stat":          stat(300, "D", 300, pfKernelThread, 30),
		"300/task/300/stat": stat(300, "D", 300, pfKernelThread, 30),
	}
	for path, data := range files {
		path = filepath.Join(root, path)
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	obs := &procObserver{root: root, hz: 100}
	s, e := obs.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	blocked := classifyBlocked(s, 123, 999)
	if len(blocked.Owned) != 1 || blocked.Owned[0].PID != 123 || blocked.Owned[0].TID != 124 || len(blocked.External) != 1 || blocked.External[0].TID != 201 || len(blocked.Kernel) != 1 || blocked.Kernel[0].TID != 300 {
		t.Fatalf("nonleader blocked states lost: %+v", blocked)
	}
	if s.Processes[123].State != "S" || s.Processes[200].State != "S" || len(s.Processes) != 3 {
		t.Fatal("thread states contaminated process-wide CPU inventory")
	}
	before := hostSnapshot{At: s.At.Add(-time.Second), IOTotals: &ioPressureTotals{}}
	s.IOTotals = &ioPressureTotals{Some: 200000}
	interval, e := ioPressureChange(before, s, len(blocked.Owned) > 0)
	if e != nil || !interval.OwnedBlocked {
		t.Fatalf("owned worker stall misattributed: %+v %v", interval, e)
	}
	var r jobRecord
	recordIOInterval(&r, interval)
	if r.PeakUnexplainedIOStallFraction != nil {
		t.Fatal("owned S-leader/D-worker PSI labeled unrelated")
	}
	// 20 external process ticks + 30 kernel process ticks, excluding owner;
	// thread ticks are already included in the process totals.
	cores, _ := background(before, s, 123, 999, 100)
	if cores != .5 {
		t.Fatalf("thread CPU was double counted: %g", cores)
	}
}

func TestKernelDStateDoesNotRejectQuietSamplesButPSIContentionDoes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		micros    uint64
		available bool
		noise     bool
	}{
		{"idle kernel D", 0, true, false},
		{"unavailable PSI", 0, false, false},
		{"below threshold", 40000, true, false},
		{"at threshold", 50000, true, false},
		{"material stalls", 60000, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan(t)
			p.Root = t.TempDir()
			j := p.Groups[0].Jobs[0]
			j.Cwd = p.Root
			j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
			p.Groups[0].Jobs = []job{j}
			prov, err := collectProvenance(p, "fixture")
			if err != nil {
				t.Fatal(err)
			}
			kernel := map[int]processStat{987654321: {Name: "fixture kernel worker", State: "D", Group: 900, Flags: pfKernelThread}}
			before := hostSnapshot{At: time.Unix(2, 0), Processes: kernel}
			after := hostSnapshot{At: time.Unix(3, 0), Processes: kernel}
			if tc.available {
				before.IOTotals = &ioPressureTotals{}
				after.IOTotals = &ioPressureTotals{Some: tc.micros}
			} else {
				before.IOUnavailable, after.IOUnavailable = "fixture unavailable", "fixture unavailable"
			}
			obs := &fakeObserver{rows: []hostSnapshot{{At: time.Unix(1, 0)}, before, after}}
			folder := t.TempDir()
			r := measureJob(context.Background(), p, j, folder, obs, prov.Artifacts)
			if !r.Valid || (len(r.Noise) > 0) != tc.noise {
				t.Fatalf("monitor policy: %+v", r)
			}
			if len(r.StartKernelWaiters) != 1 || len(r.StartIOWaiters) != 0 {
				t.Fatalf("kernel observations lost/misclassified: %+v", r)
			}
			data, err := os.ReadFile(filepath.Join(folder, "telemetry.jsonl"))
			if err != nil || !strings.Contains(string(data), "kernelBlockedTasks") {
				t.Fatalf("kernel diagnostic missing: %s %v", data, err)
			}
			if tc.available && r.IOObservedIntervals != 1 {
				t.Fatal("PSI interval not recorded")
			}
			if !tc.available && (r.IOUnavailableIntervals != 1 || r.PeakIOStallFraction != nil) {
				t.Fatal("unknown PSI availability hidden")
			}
		})
	}
}
