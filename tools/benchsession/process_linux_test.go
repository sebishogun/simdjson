//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Synthetic subprocesses exercise orchestration. They write fixed fixture
// records and never execute a benchmark or use elapsed time as performance data.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("perf version fixture")
		os.Exit(0)
	}
	if mode := os.Getenv("BENCHSESSION_HELPER"); mode != "" {
		os.Exit(helperProcess(mode))
	}
	os.Exit(m.Run())
}

func TestCanceledSessionPreservesOriginalPlanBytes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path := writePlan(t, testPlan(t))
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Exercise preparation only: no measurement child can start.
	var stdout, stderr bytes.Buffer
	if e = runCLI(ctx, []string{"-plan", path, "-out", "session"}, &stdout, &stderr); e == nil {
		t.Fatal("canceled session returned success")
	}
	folder := filepath.Join(filepath.Dir(path), "session")
	data, e := os.ReadFile(filepath.Join(folder, "plan-original.json"))
	if e != nil || !bytes.Equal(data, original) {
		t.Fatalf("original bytes not preserved: %v", e)
	}
	var prov provenance
	data, e = os.ReadFile(filepath.Join(folder, "provenance.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = decodeJSON(data, &prov, true); e != nil {
		t.Fatal(e)
	}
	if prov.OriginalPlanPath != path || prov.PlanSHA256 != hashBytes(original) {
		t.Fatal("original plan identity mismatch")
	}
	if e = os.WriteFile(path, []byte("{}\n"), 0600); e != nil {
		t.Fatal(e)
	}
	data, e = os.ReadFile(filepath.Join(folder, "plan-original.json"))
	if e != nil || !bytes.Equal(data, original) {
		t.Fatal("later preparation changed preserved original")
	}
}
func helperProcess(mode string) int {
	switch mode {
	case "exit-now":
		return 0
	case "wait-file":
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if _, e := os.Stat(os.Getenv("BENCHSESSION_READY")); e == nil {
				return 0
			}
			time.Sleep(time.Millisecond)
		}
		return 8
	case "perf":
		return helperPerf()
	case "lock":
		release, e := lockAt(os.Getenv("BENCHSESSION_LOCK"))
		if e != nil {
			return 6
		}
		release()
		return 0
	case "sleep":
		time.Sleep(time.Minute)
		return 0
	case "orphan":
		cmd := exec.Command(os.Args[0])
		cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
		if e := cmd.Start(); e != nil {
			return 2
		}
		if e := os.WriteFile(os.Getenv("BENCHSESSION_READY"), []byte(strconv.Itoa(cmd.Process.Pid)), 0600); e != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return 3
		}
		return 0
	case "tree":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		defer signal.Stop(term)
		cmd := exec.Command(os.Args[0])
		cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
		if e := cmd.Start(); e != nil {
			return 2
		}
		if e := os.WriteFile(os.Getenv("BENCHSESSION_READY"), []byte(strconv.Itoa(cmd.Process.Pid)), 0600); e != nil {
			cmd.Process.Kill()
			cmd.Wait()
			return 3
		}
		<-term
		cmd.Process.Signal(syscall.SIGTERM)
		cmd.Wait()
		return 0
	case "runner":
		args := map[string]string{}
		for i := 1; i < len(os.Args); i++ {
			if os.Args[i] == "-require-complete" {
				continue
			}
			if i+1 == len(os.Args) {
				return 2
			}
			args[os.Args[i]] = os.Args[i+1]
			i++
		}
		manifest, e := os.ReadFile(args["-manifest"])
		if e != nil {
			return 3
		}
		count, e := strconv.Atoi(args["-count"])
		if e != nil {
			return 4
		}
		j := job{Name: strings.TrimSpace(string(manifest)), Count: count, Benchtime: args["-benchtime"]}
		r := fixtureGo(j)
		switch os.Getenv("BENCHSESSION_FIXTURE") {
		case "partial":
			r.Benches[0].Samples = r.Benches[0].Samples[:count-1]
		case "missing-alloc":
			r.Benches[0].Samples[0].Allocs = nil
		case "raw-mismatch":
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, "100 ns/op", "1 ns/op", 1)
		}
		if e = saveJSON(args["-out"], r); e != nil {
			return 5
		}
		fmt.Println("synthetic runner fixture")
		if os.Getenv("BENCHSESSION_FIXTURE") == "exit" {
			return 7
		}
		return 0
	case "cpp":
		args, e := cppArgs(os.Args[1:])
		if e != nil {
			return 2
		}
		count, e := strconv.Atoi(args["--samples"])
		if e != nil {
			return 3
		}
		j := job{Count: count, Args: os.Args[1:], ExpectedChecksum: args["--expect-checksum"]}
		samples := fixtureCPP(j)
		if os.Getenv("BENCHSESSION_FIXTURE") == "partial" {
			samples = samples[:count-1]
		}
		if _, e = os.Stdout.Write(cppJSON(samples)); e != nil {
			return 4
		}
		if os.Getenv("BENCHSESSION_FIXTURE") == "exit" {
			return 7
		}
		return 0
	default:
		return 9
	}
}
func TestCPPSubprocessValidationAndRawEvidence(t *testing.T) {
	for _, mode := range []string{"complete", "partial", "exit"} {
		t.Run(mode, func(t *testing.T) {
			j := fixtureCPPJob(t)
			j.Env = map[string]string{"BENCHSESSION_HELPER": "cpp", "BENCHSESSION_FIXTURE": mode, "GORACE": "atexit_sleep_ms=0"}
			p := testPlan(t)
			p.Root = j.Cwd
			p.Groups = []group{{Name: "cpp", Mode: "measure", Jobs: []job{j}}}
			prov, e := collectProvenance(p, "fixture")
			if e != nil {
				t.Fatal(e)
			}
			r := measureJob(context.Background(), p, j, t.TempDir(), &fakeObserver{}, prov.Artifacts)
			if r.Valid != (mode == "complete") {
				t.Fatalf("CPP process validation: %+v", r)
			}
			if data, e := os.ReadFile(r.ResultFile); e != nil || len(data) == 0 {
				t.Fatalf("CPP raw evidence lost: %v", e)
			}
		})
	}
}
func TestBenchmarkLoadAllowedAndResidualNoiseDetected(t *testing.T) {
	for _, busy := range []uint64{0, 200} {
		t.Run(strconv.FormatUint(busy, 10), func(t *testing.T) {
			p := testPlan(t)
			p.Root = t.TempDir()
			j := p.Groups[0].Jobs[0]
			j.Cwd = p.Root
			j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
			p.Groups[0].Jobs = []job{j}
			prov, e := collectProvenance(p, "fixture")
			if e != nil {
				t.Fatal(e)
			}
			obs := &fakeObserver{rows: []hostSnapshot{{At: time.Unix(1, 0), Load: [3]float64{.5}}, {At: time.Unix(2, 0), Load: [3]float64{.5}}, {At: time.Unix(3, 0), Load: [3]float64{9}, BusyTicks: busy}}}
			r := measureJob(context.Background(), p, j, t.TempDir(), obs, prov.Artifacts)
			if !r.Valid {
				t.Fatalf("synthetic valid output failed: %+v", r)
			}
			if busy == 0 && len(r.Noise) != 0 {
				t.Fatalf("benchmark-generated load rejected: %+v", r)
			}
			if busy != 0 && (len(r.Noise) == 0 || r.MeanBackground <= p.MaxBackgroundCores) {
				t.Fatalf("short-lived external CPU missed: %+v", r)
			}
		})
	}
}
func TestMeasureJobSavesRawAndRejectsFailures(t *testing.T) {
	for _, mode := range []string{"complete", "partial", "missing-alloc", "raw-mismatch", "exit"} {
		t.Run(mode, func(t *testing.T) {
			p := testPlan(t)
			p.Root = t.TempDir()
			j := p.Groups[0].Jobs[0]
			j.Cwd = p.Root
			j.Count = 2
			j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "BENCHSESSION_FIXTURE": mode, "GORACE": "atexit_sleep_ms=0"}
			p.Groups[0].Jobs = []job{j}
			p.Groups[0].Mode = "measure"
			prov, e := collectProvenance(p, "test")
			if e != nil {
				t.Fatal(e)
			}
			folder := t.TempDir()
			obs := &fakeObserver{}
			r := measureJob(context.Background(), p, j, folder, obs, prov.Artifacts)
			if r.Valid != (mode == "complete") {
				t.Fatalf("result %+v", r)
			}
			if mode != "complete" && r.Error == "" {
				t.Fatal("failure has no reason")
			}
			if obs.calls < 3 {
				t.Fatal("did not wait and monitor host")
			}
			if data, e := os.ReadFile(r.ResultFile); e != nil || !json.Valid(data) {
				t.Fatalf("raw result missing: %v", e)
			}
			if st, e := os.Stat(filepath.Join(folder, "stdout.log")); e != nil || st.Size() == 0 {
				t.Fatal("raw subprocess output missing")
			}
			if r.CommandSHA256 == "" || r.Start == nil || r.Exit == nil || (r.Valid && r.End == nil) {
				t.Fatal("execution provenance missing")
			}
		})
	}
}
func TestTimeoutReapsOwnedProcess(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
	r := jobRecord{}
	executeProcess(context.Background(), cmd, &fakeObserver{}, 10*time.Millisecond, 40*time.Millisecond, func(telemetry) error { return nil }, &r)
	if !r.TimedOut || r.Error == "" || cmd.ProcessState == nil {
		t.Fatalf("timeout not reaped: %+v", r)
	}
	if e = syscall.Kill(cmd.Process.Pid, 0); e != syscall.ESRCH {
		t.Fatalf("owned leader remains: %v", e)
	}
}
func TestCancellationOnlyStopsOwnedGroup(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	sentinel := exec.Command(binary)
	sentinel.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
	if e = sentinel.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { sentinel.Process.Kill(); sentinel.Wait() }()
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=tree", "BENCHSESSION_READY=" + ready, "GORACE=atexit_sleep_ms=0"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	obs, e := newObserver()
	if e != nil {
		t.Fatal(e)
	}
	r := jobRecord{}
	done := make(chan struct{})
	go func() {
		executeProcess(ctx, cmd, obs, 20*time.Millisecond, 5*time.Second, func(telemetry) error { return nil }, &r)
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	child := 0
	for time.Now().Before(deadline) {
		data, e := os.ReadFile(ready)
		if e == nil {
			child, e = strconv.Atoi(string(data))
			if e != nil {
				t.Fatal(e)
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if child == 0 {
		cancel()
		<-done
		t.Fatal("owned tree did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("cancellation failed to return")
	}
	if r.Error == "" || cmd.ProcessState == nil {
		t.Fatalf("cancellation lost: %+v", r)
	}
	if e = syscall.Kill(child, 0); e != syscall.ESRCH {
		t.Fatalf("owned worker not reaped: %v", e)
	}
	if e = syscall.Kill(sentinel.Process.Pid, 0); e != nil {
		t.Fatalf("unrelated sentinel was stopped: %v", e)
	}
}
func TestProcessStatAndProcFixture(t *testing.T) {
	fields := []string{"S", "1", "42", "0", "0", "0", "0", "0", "0", "0", "0", "30", "40", "0", "0", "0", "0", "0", "0", "99"}
	line := "123 (name with ) parentheses) " + strings.Join(fields, " ")
	row, e := parseProcessStat(line)
	if e != nil || row.Name != "name with ) parentheses" || row.Group != 42 || row.Ticks != 70 || row.Start != 99 {
		t.Fatalf("stat parse: %+v %v", row, e)
	}
	root := t.TempDir()
	if e = os.MkdirAll(filepath.Join(root, "self"), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(filepath.Join(root, "123"), 0700); e != nil {
		t.Fatal(e)
	}
	files := map[string]string{"loadavg": "0.5 0.2 0.1 1/100 1\n", "stat": "cpu 10 20 30 999 999 40 50 60 777 888\n", "self/status": "Cpus_allowed_list:\t0-3\n", "123/stat": line}
	for path, data := range files {
		if e = os.WriteFile(filepath.Join(root, path), []byte(data), 0600); e != nil {
			t.Fatal(e)
		}
	}
	obs := &procObserver{root: root, hz: 100}
	s, e := obs.Snapshot()
	if e != nil || s.BusyTicks != 210 || s.Load[0] != .5 || s.Affinity != "0-3" || s.Processes[123].Ticks != 70 {
		t.Fatalf("proc fixture: %+v %v", s, e)
	}
	if s.IOTotals != nil || s.IOUnavailable == "" {
		t.Fatal("missing PSI availability not recorded")
	}
	if e = os.MkdirAll(filepath.Join(root, "pressure"), 0700); e != nil {
		t.Fatal(e)
	}
	const pressure = "some avg10=0.00 avg60=0.00 avg300=0.00 total=50\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=10\n"
	if e = os.WriteFile(filepath.Join(root, "pressure/io"), []byte(pressure), 0600); e != nil {
		t.Fatal(e)
	}
	s, e = obs.Snapshot()
	if e != nil || s.IOPressure != pressure || s.IOTotals == nil || s.IOTotals.Some != 50 || s.IOUnavailable != "" {
		t.Fatalf("PSI fixture: %+v %v", s, e)
	}
	if e = os.WriteFile(filepath.Join(root, "pressure/io"), []byte("malformed PSI"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = obs.Snapshot(); e == nil {
		t.Fatal("malformed available PSI accepted")
	}
	if e = os.Remove(filepath.Join(root, "pressure/io")); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "loadavg"), []byte("NaN 0 0"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = obs.Snapshot(); e == nil {
		t.Fatal("invalid telemetry accepted")
	}
}
func TestInheritedRuntimeOptionsAreExplicit(t *testing.T) {
	t.Setenv("GODEBUG", "cpu.avx2=off")
	t.Setenv("GOFLAGS", "-tags=wrong")
	j := job{Cwd: "/fixture", Env: map[string]string{"GOMAXPROCS": "2"}}
	env := strings.Join(effectiveEnv(j), "\n")
	if strings.Contains(env, "GODEBUG=") || strings.Contains(env, "GOFLAGS=") {
		t.Fatal("inherited unrecorded runtime flags")
	}
	j.Env["GODEBUG"] = "cpu.avx2=off"
	if !strings.Contains(strings.Join(effectiveEnv(j), "\n"), "GODEBUG=cpu.avx2=off") {
		t.Fatal("explicit env lost")
	}
}
func TestObserverErrorStopsProcess(t *testing.T) {
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(binary)
	cmd.Env = []string{"BENCHSESSION_HELPER=sleep", "GORACE=atexit_sleep_ms=0"}
	r := jobRecord{}
	executeProcess(context.Background(), cmd, &fakeObserver{}, 10*time.Millisecond, time.Second, func(telemetry) error { return io.ErrClosedPipe }, &r)
	if !strings.Contains(r.Error, "closed pipe") || cmd.ProcessState == nil {
		t.Fatalf("observer failure lost or child leaked: %+v", r)
	}
}
func TestExclusiveSessionLockAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.lock")
	release, e := lockAt(path)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	child := func() *exec.Cmd {
		cmd := exec.Command(binary)
		cmd.Env = []string{"BENCHSESSION_HELPER=lock", "BENCHSESSION_LOCK=" + path, "GORACE=atexit_sleep_ms=0"}
		return cmd
	}
	cmd := child()
	if e = cmd.Run(); e == nil || cmd.ProcessState.ExitCode() != 6 {
		t.Fatalf("second process acquired held lock: %v", e)
	}
	release()
	cmd = child()
	if e = cmd.Run(); e != nil {
		t.Fatalf("released lock remains held: %v", e)
	}
	if _, e = os.Stat(path); e != nil {
		t.Fatal("lock inode must persist")
	}
}

func TestExternalIOWaitersContaminateAndOwnedIOIsExcluded(t *testing.T) {
	s := hostSnapshot{Processes: map[int]processStat{1: {Name: "controller", State: "D", Group: 10}, 2: {Name: "owned worker", State: "D", Group: 20}, 3: {Name: "external writer", State: "D", Group: 30}, 4: {Name: "idle", State: "S", Group: 40}}}
	waiters := externalIOWaiters(s, 20, 1)
	if len(waiters) != 1 || waiters[0].PID != 3 {
		t.Fatalf("incorrect I/O attribution: %+v", waiters)
	}
	p := testPlan(t)
	p.Root = t.TempDir()
	j := p.Groups[0].Jobs[0]
	j.Cwd = p.Root
	j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
	p.Groups[0].Jobs = []job{j}
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	obs := &fakeObserver{rows: []hostSnapshot{{At: time.Unix(1, 0), Load: [3]float64{.5}}, {At: time.Unix(2, 0), Load: [3]float64{.5}}, {At: time.Unix(3, 0), Processes: map[int]processStat{987654321: {Name: "external disk writer", State: "D", Group: 987654320}}}}}
	r := measureJob(context.Background(), p, j, t.TempDir(), obs, prov.Artifacts)
	if !r.Valid || len(r.Noise) != 1 || r.Noise[0] != "unrelated userspace task blocked" {
		t.Fatalf("external I/O was accepted without contamination: %+v", r)
	}
	if r.PeakBackground != 0 || r.MeanBackground != 0 {
		t.Fatalf("fixture must isolate I/O from CPU: %+v", r)
	}
}
func TestFinalObservationFailureStillKillsOwnedDescendants(t *testing.T) {
	// Adopt this test's orphan so it can be reaped explicitly, without relying on
	// the host's PID 1. This setting affects only the test process.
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
	r := jobRecord{}
	executeProcess(context.Background(), cmd, &fakeObserver{failAfter: 1}, time.Second, 3*time.Second, func(telemetry) error { return nil }, &r)
	if !strings.Contains(r.Error, "injected final observation failure") || r.End != nil || cmd.ProcessState == nil {
		t.Fatalf("did not exercise failed final observation: %+v", r)
	}
	data, e := os.ReadFile(ready)
	if e != nil {
		t.Fatal(e)
	}
	pid, e := strconv.Atoi(string(data))
	if e != nil {
		t.Fatal(e)
	}
	defer func() { syscall.Kill(pid, syscall.SIGKILL); syscall.Wait4(pid, nil, 0, nil) }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, e := syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		if e == syscall.ECHILD || got == pid {
			return
		}
		if e != nil {
			t.Fatal(e)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("owned descendant survived final observation failure")
}
