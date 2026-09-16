//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func windowSnapshot(at time.Time, ticks uint64) hostSnapshot {
	return hostSnapshot{At: at, Affinity: "0-1", Governor: map[string]string{"0": "performance"}, BusyTicks: ticks, Processes: map[int]processStat{987654321: {Name: "unrelated fixture", Group: 987654320, Ticks: ticks, Start: 1}}}
}

func TestShortExitTailCompletesExistingCPUWindow(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ready := filepath.Join(t.TempDir(), "finish")
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=wait-file", "BENCHSESSION_READY=" + ready, "GORACE=atexit_sleep_ms=0"}
	at := time.Unix(100, 0)
	obs := &fakeObserver{rows: []hostSnapshot{windowSnapshot(at, 0), windowSnapshot(at.Add(250*time.Millisecond), 0), windowSnapshot(at.Add(284450*time.Microsecond), 4), windowSnapshot(at.Add(500*time.Millisecond), 4)}}
	var r jobRecord
	var rows []telemetry
	executeProcess(context.Background(), cmd, obs, 250*time.Millisecond, 2*time.Second, func(row telemetry) error {
		rows = append(rows, row)
		if len(rows) == 1 {
			return os.WriteFile(ready, []byte("finish"), 0600)
		}
		return nil
	}, &r)
	if r.Error != "" || len(rows) != 2 || r.Exit == nil || r.End == nil {
		t.Fatalf("execution: %+v rows=%d", r, len(rows))
	}
	short, _ := background(rows[0].Host, *r.Exit, cmd.Process.Pid, os.Getpid(), 100)
	if short <= 1 || r.PeakBackground != .16 {
		t.Fatalf("short tail was used as CPU denominator: short=%g peak=%g", short, r.PeakBackground)
	}
	if rows[0].PostExit || !rows[1].PostExit || !rows[1].WindowStarted.Equal(rows[0].Host.At) || rows[1].Host.At.Sub(rows[1].WindowStarted) != 250*time.Millisecond {
		t.Fatal("full CPU window boundaries not preserved")
	}
	if !r.MonitoringFinished.After(r.Finished) || r.PostExitMonitorNs <= 0 {
		t.Fatal("post-exit observation confused with actual process finish")
	}
}

func TestExitEvidenceSurvivesDisappearanceBeforeFullWindow(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		vanishCPU, missingPSI bool
	}{
		{"CPU retained", false, false}, {"CPU disappears", true, false}, {"PSI unavailable", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary, e := os.Executable()
			if e != nil {
				t.Fatal(e)
			}
			ready := filepath.Join(t.TempDir(), "finish")
			cmd := exec.Command(binary)
			cmd.Env = []string{"BENCHSESSION_HELPER=wait-file", "BENCHSESSION_READY=" + ready, "GORACE=atexit_sleep_ms=0"}
			at := time.Unix(100, 0)
			start, previous := windowSnapshot(at, 0), windowSnapshot(at.Add(250*time.Millisecond), 0)
			exit, end := windowSnapshot(at.Add(284450*time.Microsecond), 16), windowSnapshot(at.Add(500*time.Millisecond), 16)
			start.IOTotals = &ioPressureTotals{}
			previous.IOTotals = &ioPressureTotals{}
			exit.IOTotals = &ioPressureTotals{Some: 20000}
			end.IOTotals = &ioPressureTotals{Some: 20000}
			if tc.vanishCPU {
				end.Processes = map[int]processStat{}
			}
			if tc.missingPSI {
				end.IOTotals = nil
				end.IOUnavailable = "fixture final read unavailable"
			}
			obs := &fakeObserver{rows: []hostSnapshot{start, previous, exit, end}}
			var r jobRecord
			var rows []telemetry
			executeProcess(context.Background(), cmd, obs, 250*time.Millisecond, 2*time.Second, func(row telemetry) error {
				rows = append(rows, row)
				if len(rows) == 1 {
					return os.WriteFile(ready, []byte("finish"), 0600)
				}
				return nil
			}, &r)
			if r.Error != "" || len(rows) != 2 || r.PeakBackground != .64 || r.PeakUnexplainedIOStallFraction == nil || *r.PeakUnexplainedIOStallFraction != .08 {
				t.Fatalf("exit evidence lost: %+v", r)
			}
			last := rows[1]
			if len(last.Active) != 1 || last.Active[0].Ticks != 16 || last.Active[0].Start != 1 {
				t.Fatalf("CPU numerator/identity missing: %+v", last.Active)
			}
			if last.IOUnavailable != tc.missingPSI || last.IOStall.LowerBound != tc.missingPSI {
				t.Fatalf("I/O coverage mislabeled: %+v", last)
			}
			if tc.missingPSI && (r.IOUnavailableIntervals != 1 || r.IOObservedIntervals != 1 || !last.IOStall.ObservedThrough.Equal(exit.At)) {
				t.Fatalf("partial coverage hidden: %+v", r)
			}
			if r.Exit.Processes[987654321].Ticks != 16 || (tc.vanishCPU && len(r.End.Processes) != 0) {
				t.Fatal("original observations were mutated")
			}
		})
	}
}

func TestShortJobsRetainCPUThresholdOverFullWindow(t *testing.T) {
	for _, tc := range []struct {
		name                string
		exitTicks, endTicks uint64
	}{
		{"quantized short job", 4, 4}, {"material job CPU", 16, 16}, {"material post-exit CPU", 0, 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan(t)
			p.SampleInterval = "250ms"
			p.Root = t.TempDir()
			j := p.Groups[0].Jobs[0]
			j.Cwd = p.Root
			j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
			p.Groups[0].Jobs = []job{j}
			prov, e := collectProvenance(p, "fixture")
			if e != nil {
				t.Fatal(e)
			}
			at := time.Unix(100, 0)
			obs := &fakeObserver{rows: []hostSnapshot{windowSnapshot(at.Add(-time.Second), 0), windowSnapshot(at, 0), windowSnapshot(at.Add(3*time.Millisecond), tc.exitTicks), windowSnapshot(at.Add(250*time.Millisecond), tc.endTicks)}}
			r := measureJob(context.Background(), p, j, t.TempDir(), obs, prov.Artifacts)
			if !r.Valid || r.PeakBackground != float64(tc.endTicks)/25 || (len(r.Noise) > 0) != (tc.endTicks == 16) {
				t.Fatalf("short-job threshold: %+v", r)
			}
			if r.TelemetrySamples != 1 || r.Exit == nil || !r.MonitoringFinished.After(r.Finished) {
				t.Fatal("short job lacks one complete monitored interval")
			}
		})
	}
}

type windowObserver struct{ snapshot func() (hostSnapshot, error) }

func (o windowObserver) Snapshot() (hostSnapshot, error) { return o.snapshot() }
func (windowObserver) TickRate() float64                 { return 100 }
func (windowObserver) SelfSeconds() (float64, error)     { return 0, nil }

func TestPostExitWindowCancellationIsBounded(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=exit-now", "GORACE=atexit_sleep_ms=0"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	obs := windowObserver{snapshot: func() (hostSnapshot, error) {
		calls++
		if calls == 2 {
			cancel()
		}
		return windowSnapshot(time.Now().UTC(), 0), nil
	}}
	var r jobRecord
	executeProcess(ctx, cmd, obs, time.Second, 3*time.Second, func(telemetry) error { return nil }, &r)
	if !strings.Contains(r.Error, "context canceled") || r.Exit == nil || r.End != nil || r.PostExitMonitorNs >= int64(500*time.Millisecond) {
		t.Fatalf("canceled grace waited/accepted: %+v", r)
	}
}

func TestExitSurvivorsFailBeforePostExitWindow(t *testing.T) {
	if _, _, errno := syscall.Syscall6(syscall.SYS_PRCTL, 36, 1, 0, 0, 0, 0); errno != 0 {
		t.Fatal(errno)
	}
	defer syscall.Syscall6(syscall.SYS_PRCTL, 36, 0, 0, 0, 0, 0)
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ready := filepath.Join(t.TempDir(), "worker.pid")
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=orphan", "BENCHSESSION_READY=" + ready, "GORACE=atexit_sleep_ms=0"}
	obs := windowObserver{snapshot: func() (hostSnapshot, error) {
		s := windowSnapshot(time.Now().UTC(), 0)
		if cmd.Process != nil {
			s.Processes[cmd.Process.Pid+1] = processStat{Group: cmd.Process.Pid, State: "S"}
		}
		return s, nil
	}}
	var r jobRecord
	executeProcess(context.Background(), cmd, obs, time.Second, 3*time.Second, func(telemetry) error { return nil }, &r)
	if !strings.Contains(r.Error, "owned descendants survived") || r.Exit == nil || r.End != nil || r.PostExitMonitorNs >= int64(500*time.Millisecond) {
		t.Fatalf("leak disappeared during grace: %+v", r)
	}
	data, e := os.ReadFile(ready)
	if e != nil {
		t.Fatal(e)
	}
	var pid int
	if _, e = fmt.Sscanf(string(data), "%d", &pid); e != nil {
		t.Fatal(e)
	}
	defer func() { syscall.Kill(pid, syscall.SIGKILL); syscall.Wait4(pid, nil, 0, nil) }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, e := syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		if got == pid || e == syscall.ECHILD {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("surviving owned worker was not killed immediately")
}
