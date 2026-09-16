package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// comparisonObserver serves synthetic host observations on the real clock.
// Load is high after the first (quiet) observation so any hidden wait would
// have to poll and expire; external-task accounting is configurable.
type comparisonObserver struct {
	mu              sync.Mutex
	calls           int
	quietFirst      bool
	load            float64
	ticksPerCall    uint64
	ioMicrosPerCall uint64
}

func (o *comparisonObserver) TickRate() float64             { return 100 }
func (o *comparisonObserver) SelfSeconds() (float64, error) { return 0, nil }
func (o *comparisonObserver) Snapshot() (hostSnapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls++
	load := o.load
	if o.quietFirst && o.calls == 1 {
		load = .5
	}
	s := hostSnapshot{At: time.Now().UTC(), Load: [3]float64{load, load, load}, Affinity: "0-1", Governor: map[string]string{"0": "performance"}, Processes: map[int]processStat{}}
	if o.ticksPerCall > 0 {
		s.BusyTicks = uint64(o.calls) * o.ticksPerCall
		s.Processes[4242] = processStat{Name: "external fixture", Group: 99, Start: 7, Ticks: uint64(o.calls) * o.ticksPerCall}
	}
	if o.ioMicrosPerCall > 0 {
		total := uint64(o.calls) * o.ioMicrosPerCall
		s.IOTotals = &ioPressureTotals{Some: total, Full: total}
	}
	return s, nil
}

func quietWaitLines(t *testing.T, root string, attempt int) []string {
	t.Helper()
	path := filepath.Join(root, fmt.Sprintf("group-0000-attempt-%02d-monitor", attempt), "wait.jsonl")
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// A complete comparison attempt waits exactly once, before its first job. The
// old policy waited again before every sample; a later wait here would poll
// against load 9 and expire at the 100 ms cap, failing the attempt. Jobs run
// end to end through measureJob with the synthetic runner fixture.
func TestComparisonQuietCheckOccursOncePerAttempt(t *testing.T) {
	p := testPlan(t)
	p.Root = t.TempDir()
	p.WaitTimeout = "100ms"
	p.SampleInterval = "50ms"
	for i := range p.Groups[0].Jobs {
		j := &p.Groups[0].Jobs[i]
		j.Cwd = p.Root
		j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
	}
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	out := t.TempDir()
	obs := &comparisonObserver{quietFirst: true, load: 9}
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(ctx context.Context, j job, folder string) jobRecord {
		return measureJob(ctx, p, j, folder, obs, prov.Artifacts)
	}, &events, &progress, obs)
	if e != nil || s.Status != "complete" {
		t.Fatalf("session did not complete without a second wait: %+v %v", s, e)
	}
	wait := quietWaitLines(t, out, 1)
	if len(wait) != 1 || !strings.Contains(wait[0], `"load":[0.5,0.5,0.5]`) {
		t.Fatalf("quiet check was not a single below-one observation: %v", wait)
	}
	if jobs, e := filepath.Glob(filepath.Join(out, "group-*-job-*")); e != nil || len(jobs) != 2 {
		t.Fatalf("job folders: %v %v", jobs, e)
	}
	for _, pattern := range []string{"group-*-job-*/wait.jsonl"} {
		if paths, e := filepath.Glob(filepath.Join(out, pattern)); e != nil || len(paths) != 0 {
			t.Fatalf("per-job wait evidence under comparison policy: %v %v", paths, e)
		}
	}
	var a attemptRecord
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &a)
	if a.Monitoring == nil || a.Monitoring.Policy != comparisonQuietPolicy || a.Monitoring.Error != "" || len(a.Monitoring.Noise) != 0 {
		t.Fatalf("comparison record missing/failed: %+v", a.Monitoring)
	}
	if a.Monitoring.Start == nil || a.Monitoring.End == nil || a.Monitoring.TelemetrySamples < 1 || !a.Monitoring.End.At.After(a.Monitoring.Start.At) {
		t.Fatalf("comparison record lacks host coverage: %+v", a.Monitoring)
	}
}

func TestComparisonExternalCPUBetweenSamplesDiscardsWholeGroup(t *testing.T) {
	p := testPlan(t)
	p.WaitTimeout = "100ms"
	p.SampleInterval = "50ms"
	out := t.TempDir()
	obs := &comparisonObserver{quietFirst: true, load: .2, ticksPerCall: 25}
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(_ context.Context, j job, _ string) jobRecord {
		time.Sleep(120 * time.Millisecond)
		return jobRecord{Job: j, Valid: true}
	}, &events, &progress, obs)
	if e == nil || s.AcceptedGroups != 0 || s.DiscardedAttempts != p.MaxAttempts {
		t.Fatalf("external CPU did not discard the comparison: %+v %v", s, e)
	}
	for attempt := 1; attempt <= p.MaxAttempts; attempt++ {
		var a attemptRecord
		readJSON(t, filepath.Join(out, fmt.Sprintf("group-0000-attempt-%02d.json", attempt)), &a)
		if a.Status != "discarded" || a.Monitoring == nil || !strings.Contains(strings.Join(a.Monitoring.Noise, "; "), "whole-comparison external CPU exceeded limit") {
			t.Fatalf("attempt %d not discarded with monitor evidence: %+v", attempt, a)
		}
		// Every retry performs its own fresh quiet check.
		if wait := quietWaitLines(t, out, attempt); len(wait) == 0 {
			t.Fatalf("attempt %d has no fresh quiet proof", attempt)
		}
	}
}

func TestComparisonUnexplainedIOBetweenSamplesDiscardsWholeGroup(t *testing.T) {
	p := testPlan(t)
	p.WaitTimeout = "100ms"
	p.SampleInterval = "50ms"
	out := t.TempDir()
	obs := &comparisonObserver{quietFirst: true, load: .2, ioMicrosPerCall: 100000}
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(_ context.Context, j job, _ string) jobRecord {
		time.Sleep(120 * time.Millisecond)
		return jobRecord{Job: j, Valid: true}
	}, &events, &progress, obs)
	if e == nil || s.AcceptedGroups != 0 || s.DiscardedAttempts != p.MaxAttempts {
		t.Fatalf("unexplained I/O did not discard the comparison: %+v %v", s, e)
	}
	var a attemptRecord
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &a)
	if a.Monitoring == nil || !strings.Contains(strings.Join(a.Monitoring.Noise, "; "), "unexplained comparison system I/O stall exceeded limit") {
		t.Fatalf("I/O noise missing: %+v", a.Monitoring)
	}
	if a.Monitoring.PeakUnexplainedIO == nil || *a.Monitoring.PeakUnexplainedIO <= p.MaxIOStallFraction {
		t.Fatalf("I/O peak not recorded: %+v", a.Monitoring)
	}
}

func TestComparisonQuietWaitHonorsCancellationAndDeadline(t *testing.T) {
	p := testPlan(t)
	p.WaitTimeout = "100ms"
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if m, e := startComparison(ctx, p, filepath.Join(dir, "canceled"), &comparisonObserver{load: 9}); m != nil || !errors.Is(e, context.Canceled) {
		t.Fatalf("cancellation not propagated: m=%v e=%v", m, e)
	}
	start := time.Now()
	if m, e := startComparison(context.Background(), p, filepath.Join(dir, "expired"), &comparisonObserver{load: 9}); m != nil || e == nil || !strings.Contains(e.Error(), "expired") {
		t.Fatalf("quiet deadline not bounded: m=%v e=%v", m, e)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("quiet deadline not bounded: %s", elapsed)
	}
}

// The reporter mirrors this wire shape by hand. Pin the field names from the
// producer side so a controller rename cannot silently disable a check.
func TestComparisonEvidenceWireKeys(t *testing.T) {
	p := testPlan(t)
	p.Root = t.TempDir()
	p.WaitTimeout = "100ms"
	p.SampleInterval = "50ms"
	for i := range p.Groups[0].Jobs {
		j := &p.Groups[0].Jobs[i]
		j.Cwd = p.Root
		j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "runner", "GORACE": "atexit_sleep_ms=0"}
	}
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	out := t.TempDir()
	obs := &comparisonObserver{quietFirst: true, load: .2}
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(ctx context.Context, j job, folder string) jobRecord {
		return measureJob(ctx, p, j, folder, obs, prov.Artifacts)
	}, &events, &progress, obs)
	if e != nil || s.Status != "complete" {
		t.Fatalf("session: %+v %v", s, e)
	}
	var raw struct {
		Monitoring map[string]json.RawMessage `json:"monitoring"`
	}
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &raw)
	for _, key := range []string{"policy", "waitFile", "traceFile", "start", "end", "finished", "peakBackgroundCores", "meanBackgroundCores", "telemetrySamples", "ioObservedIntervals", "ioUnavailableIntervals"} {
		if _, ok := raw.Monitoring[key]; !ok {
			t.Fatalf("monitoring record lacks %q", key)
		}
	}
	wait, e := os.ReadFile(filepath.Join(out, "group-0000-attempt-01-monitor", "wait.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	var waitRow map[string]json.RawMessage
	if e = json.Unmarshal(bytes.Split(wait, []byte("\n"))[0], &waitRow); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"utc", "load"} {
		if _, ok := waitRow[key]; !ok {
			t.Fatalf("quiet proof lacks %q", key)
		}
	}
	trace, e := os.ReadFile(filepath.Join(out, "group-0000-attempt-01-monitor", "telemetry.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	var row map[string]json.RawMessage
	if e = json.Unmarshal(bytes.Split(bytes.TrimSpace(trace), []byte("\n"))[0], &row); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"windowStarted", "host", "backgroundCores"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("comparison telemetry lacks %q", key)
		}
	}
	if _, stall := row["ioStall"]; !stall {
		if _, unavailable := row["ioUnavailable"]; !unavailable {
			t.Fatal("comparison telemetry lacks I/O availability evidence")
		}
	}
	jobTrace, e := os.ReadFile(filepath.Join(out, "group-0000-attempt-01-job-000", "telemetry.jsonl"))
	if e != nil {
		t.Fatal(e)
	}
	var jobRow map[string]json.RawMessage
	if e = json.Unmarshal(bytes.Split(bytes.TrimSpace(jobTrace), []byte("\n"))[0], &jobRow); e != nil {
		t.Fatal(e)
	}
	if _, stall := jobRow["ioStall"]; !stall {
		if _, unavailable := jobRow["ioUnavailable"]; !unavailable {
			t.Fatal("job telemetry lacks I/O availability evidence")
		}
	}
}

func TestTelemetryOwnedWaiterWireKey(t *testing.T) {
	data, e := json.Marshal(telemetry{OwnedWaiters: []activity{{PID: 1, TID: 1, Name: "fixture"}}})
	if e != nil {
		t.Fatal(e)
	}
	var row map[string]json.RawMessage
	if e = json.Unmarshal(data, &row); e != nil {
		t.Fatal(e)
	}
	if _, ok := row["ownedBlockedTasks"]; !ok {
		t.Fatal("owned blocked task evidence is not emitted as ownedBlockedTasks")
	}
}

// A process owned in one observation and released before the next must not be
// charged with its whole lifetime when prior ticks came from the unfiltered
// table. Filtering the owned group out of the prior snapshot loses that prior.
func TestComparisonBackgroundExcludesOwnedIdentitiesAfterRelease(t *testing.T) {
	at := time.Unix(100, 0)
	gov := map[string]string{"0": "performance"}
	before := hostSnapshot{At: at, Affinity: "0-1", Governor: gov, Processes: map[int]processStat{4242: {Name: "released", Group: 777, Start: 1, Ticks: 0}}}
	after := hostSnapshot{At: at.Add(100 * time.Millisecond), Affinity: "0-1", Governor: gov, Processes: map[int]processStat{4242: {Name: "released", Group: 777, Start: 1, Ticks: 50}}}
	points := []comparisonPoint{{Host: before, OwnedGroup: 777}, {Host: after}}
	cores, active := backgroundExcluding(before, after, -1, ownedIdentities(points), os.Getpid(), 100)
	if cores != 0 || len(active) != 0 {
		t.Fatalf("released owned process counted as external: cores=%g active=%+v", cores, active)
	}
	// An unrelated process with the same PID but a new start identity still counts.
	after.Processes[4242] = processStat{Name: "reused", Group: 777, Start: 2, Ticks: 10}
	cores, _ = backgroundExcluding(before, after, -1, ownedIdentities(points), os.Getpid(), 100)
	if cores != 1 {
		t.Fatalf("reused identity not counted: %g", cores)
	}
}

// burstObserver gives one 250 ms window a full core of external CPU and then
// goes quiet, so the peak is recorded while the attempt mean stays low.
type burstObserver struct {
	mu    sync.Mutex
	calls int
}

func (o *burstObserver) TickRate() float64             { return 100 }
func (o *burstObserver) SelfSeconds() (float64, error) { return 0, nil }
func (o *burstObserver) Snapshot() (hostSnapshot, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls++
	load := .2
	if o.calls == 1 {
		load = .5
	}
	ticks := uint64(0)
	if o.calls >= 3 {
		ticks = 25
	}
	s := hostSnapshot{At: time.Now().UTC(), Load: [3]float64{load, load, load}, Affinity: "0-1", Governor: map[string]string{"0": "performance"}, BusyTicks: ticks, Processes: map[int]processStat{}}
	if ticks > 0 {
		s.Processes[4242] = processStat{Name: "burst", Group: 99, Start: 7, Ticks: ticks}
	}
	return s, nil
}

func TestComparisonSingleWindowCPUBurstIsRecordedNotFatal(t *testing.T) {
	p := testPlan(t)
	p.WaitTimeout = "100ms"
	p.SampleInterval = "250ms"
	out := t.TempDir()
	obs := &burstObserver{}
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(_ context.Context, j job, _ string) jobRecord {
		time.Sleep(300 * time.Millisecond)
		return jobRecord{Job: j, Valid: true}
	}, &events, &progress, obs)
	if e != nil || s.Status != "complete" {
		t.Fatalf("single-window burst discarded the comparison: %+v %v", s, e)
	}
	var a attemptRecord
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &a)
	if a.Monitoring == nil || a.Monitoring.PeakBackground < 0.9 || a.Monitoring.PeakBackground < 2*a.Monitoring.MeanBackground || len(a.Monitoring.Noise) != 0 {
		t.Fatalf("burst not recorded or wrongly fatal: %+v", a.Monitoring)
	}
}

func TestAncestorIdentitiesStopsAtDesktopBoundary(t *testing.T) {
	read := func(pid int) (int, string, uint64, bool) {
		switch pid {
		case 100:
			return 50, "bash", 1, true
		case 50:
			return 30, "opencode", 2, true
		case 30:
			return 20, "ghostty", 3, true
		case 20:
			return 10, "Hyprland", 4, true
		case 10:
			return 1, "systemd", 5, true
		}
		return 0, "", 0, false
	}
	ids, names := ancestorIdentities(100, read)
	if len(ids) != 3 || !ids[processIdentity{100, 1}] || !ids[processIdentity{50, 2}] || !ids[processIdentity{30, 3}] || ids[processIdentity{20, 4}] {
		t.Fatalf("walk included the wrong boundary: %v", names)
	}
	if len(names) != 3 || names[0] != "100:bash" || names[1] != "50:opencode" || names[2] != "30:ghostty" {
		t.Fatalf("walk names: %v", names)
	}
}

func TestComparisonExcludedOrchestratorCPUIsNotExternal(t *testing.T) {
	p := testPlan(t)
	p.SampleInterval = "50ms"
	at := time.Unix(100, 0)
	gov := map[string]string{"0": "performance"}
	before := hostSnapshot{At: at, Affinity: "0-1", Governor: gov, Processes: map[int]processStat{4242: {Name: "bun", Group: 99, Start: 7}}}
	after := hostSnapshot{At: at.Add(100 * time.Millisecond), Affinity: "0-1", Governor: gov, Processes: map[int]processStat{4242: {Name: "bun", Group: 99, Start: 7, Ticks: 25}}}
	stop := func(m *comparisonMonitor) *comparisonRecord {
		t.Helper()
		file, e := os.CreateTemp(t.TempDir(), "trace")
		if e != nil {
			t.Fatal(e)
		}
		m.trace = file
		m.finish = make(chan time.Time, 1)
		m.done = make(chan struct{})
		close(m.done)
		m.cancel = func() {}
		return m.stop()
	}
	var buf bytes.Buffer
	m := &comparisonMonitor{obs: &comparisonObserver{load: .2}, p: p, excluded: map[processIdentity]bool{{4242, 7}: true}, writer: json.NewEncoder(&buf)}
	m.points = []comparisonPoint{{Host: before}, {Host: after}}
	m.r.Start = &before
	if e := m.observeLocked(); e != nil {
		t.Fatal(e)
	}
	if rec := stop(m); rec.PeakBackground != 0 || rec.MeanBackground != 0 {
		t.Fatalf("excluded orchestrator CPU counted as external: peak=%g mean=%g", rec.PeakBackground, rec.MeanBackground)
	}
	control := &comparisonMonitor{obs: &comparisonObserver{load: .2}, p: p, writer: json.NewEncoder(&buf)}
	control.points = []comparisonPoint{{Host: before}, {Host: after}}
	control.r.Start = &before
	if e := control.observeLocked(); e != nil {
		t.Fatal(e)
	}
	rec := stop(control)
	if rec.PeakBackground != 2.5 || rec.MeanBackground != 2.5 || len(rec.Noise) == 0 {
		t.Fatalf("control fixture did not register the burst: peak=%g mean=%g noise=%v", rec.PeakBackground, rec.MeanBackground, rec.Noise)
	}
}

func TestComparisonMonitorReportsMachineStateChanges(t *testing.T) {
	p := testPlan(t)
	m := &comparisonMonitor{obs: &comparisonObserver{load: .2}, p: p}
	s, e := m.obs.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	m.r.Start = &s
	changed := s
	changed.Affinity = "0-3"
	changed.Governor = map[string]string{"0": "powersave"}
	m.checkState(changed)
	joined := strings.Join(m.r.Noise, "; ")
	if !strings.Contains(joined, "affinity") || !strings.Contains(joined, "governor") {
		t.Fatalf("machine-state change not recorded: %q", joined)
	}
}
