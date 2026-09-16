package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func readJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(data, value); e != nil {
		t.Fatal(e)
	}
}
func TestNoiseDiscardsComparedGroupTogether(t *testing.T) {
	p := testPlan(t)
	out := t.TempDir()
	var variants []string
	var events, progress bytes.Buffer
	measure := func(_ context.Context, j job, _ string) jobRecord {
		variants = append(variants, j.Variant)
		r := jobRecord{Job: j, Valid: true}
		if len(variants) == 2 {
			r.Noise = []string{"external CPU"}
		}
		return r
	}
	s, e := executeSession(context.Background(), p, out, measure, &events, &progress)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(variants, []string{"base", "candidate", "base", "candidate"}) || s.AcceptedGroups != 1 || s.DiscardedAttempts != 1 || s.Status != "complete" {
		t.Fatalf("unexpected session %+v, calls %v", s, variants)
	}
	var a attemptRecord
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &a)
	if a.Status != "discarded" || len(a.Jobs) != 2 {
		t.Fatalf("pair not discarded together: %+v", a)
	}
	readJSON(t, filepath.Join(out, "group-0000-attempt-02.json"), &a)
	if a.Status != "accepted" || len(a.Jobs) != 2 {
		t.Fatalf("pair not repeated together: %+v", a)
	}
}
func TestFailedProcessNeverRetriesAndCompletenessSurvives(t *testing.T) {
	p := testPlan(t)
	second := p.Groups[0]
	second.Name = "standalone"
	second.Mode = "measure"
	second.Jobs = second.Jobs[:1]
	p.Groups = append(p.Groups, second)
	out := t.TempDir()
	calls := 0
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, out, func(_ context.Context, j job, _ string) jobRecord {
		calls++
		if calls == 1 {
			return jobRecord{Job: j, Error: "exit status 9", Noise: []string{"also noisy"}}
		}
		return jobRecord{Job: j, Valid: true}
	}, &events, &progress)
	if e == nil || calls != 2 || s.Status == "complete" || s.FailedGroups != 1 || s.AcceptedGroups != 1 || s.DiscardedAttempts != 0 {
		t.Fatalf("failed run laundered: %+v %v calls=%d", s, e, calls)
	}
	var a attemptRecord
	readJSON(t, filepath.Join(out, "group-0000-attempt-01.json"), &a)
	if a.Status != "failed" || a.ExpectedJobs != 2 || len(a.Jobs) != 1 {
		t.Fatalf("missing jobs hidden: %+v", a)
	}
	var saved summary
	readJSON(t, filepath.Join(out, "summary.json"), &saved)
	if saved.Status == "complete" || saved.Error == "" {
		t.Fatalf("incomplete summary not saved: %+v", saved)
	}
}
func TestNoiseAttemptBound(t *testing.T) {
	p := testPlan(t)
	calls := 0
	var events, progress bytes.Buffer
	s, e := executeSession(context.Background(), p, t.TempDir(), func(_ context.Context, j job, _ string) jobRecord {
		calls++
		return jobRecord{Job: j, Valid: true, Noise: []string{"busy"}}
	}, &events, &progress)
	if e == nil || calls != 4 || s.DiscardedAttempts != 2 || s.FailedGroups != 1 || s.AcceptedGroups != 0 {
		t.Fatalf("noise bound failed: %+v %v calls=%d", s, e, calls)
	}
}
func TestCancellationSavesIncompleteSummary(t *testing.T) {
	p := testPlan(t)
	ctx, cancel := context.WithCancel(context.Background())
	out := t.TempDir()
	var events, progress bytes.Buffer
	calls := 0
	s, e := executeSession(ctx, p, out, func(_ context.Context, j job, _ string) jobRecord {
		calls++
		cancel()
		return jobRecord{Job: j, Error: "cancelled"}
	}, &events, &progress)
	if !errors.Is(e, context.Canceled) || calls != 1 || s.AcceptedGroups != 0 {
		t.Fatalf("cancellation lost: %+v %v", s, e)
	}
	var saved summary
	readJSON(t, filepath.Join(out, "summary.json"), &saved)
	if saved.Status == "complete" || saved.ExpectedGroups != 1 {
		t.Fatalf("cancellation completeness lost: %+v", saved)
	}
}

type fakeClock struct {
	now    time.Time
	sleeps int
}

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	c.now = c.now.Add(d)
	c.sleeps++
	return nil
}

type fakeObserver struct {
	rows      []hostSnapshot
	calls     int
	err       error
	failAfter int
}

func (o *fakeObserver) TickRate() float64             { return 100 }
func (o *fakeObserver) SelfSeconds() (float64, error) { return 0, nil }
func (o *fakeObserver) Snapshot() (hostSnapshot, error) {
	if o.failAfter > 0 && o.calls >= o.failAfter {
		return hostSnapshot{}, errors.New("injected final observation failure")
	}
	if o.err != nil {
		return hostSnapshot{}, o.err
	}
	o.calls++
	if len(o.rows) > 0 {
		i := min(o.calls-1, len(o.rows)-1)
		return o.rows[i], nil
	}
	return hostSnapshot{At: time.Unix(100, 0).Add(time.Duration(o.calls) * time.Second), Affinity: "0-1", Governor: map[string]string{"0": "performance"}, Processes: map[int]processStat{}}, nil
}
func TestWaitQuietInjectedClock(t *testing.T) {
	c := &fakeClock{}
	o := &fakeObserver{rows: []hostSnapshot{{Load: [3]float64{1.1}}, {Load: [3]float64{1}}, {Load: [3]float64{.9}}}}
	logged := 0
	if e := waitQuiet(context.Background(), o, c, 3*time.Second, func(hostSnapshot) { logged++ }); e != nil || logged != 3 || c.sleeps != 2 {
		t.Fatalf("wait failed: %v logs=%d sleeps=%d", e, logged, c.sleeps)
	}
	c = &fakeClock{}
	o = &fakeObserver{rows: []hostSnapshot{{Load: [3]float64{1}}}}
	if e := waitQuiet(context.Background(), o, c, 2*time.Second, func(hostSnapshot) {}); e == nil || c.sleeps != 2 {
		t.Fatalf("unbounded wait: %v %+v", e, c)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := waitQuiet(ctx, o, c, time.Hour, func(hostSnapshot) {}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestBackgroundExcludesOwnedGroupAndAccountsPIDReuse(t *testing.T) {
	before := hostSnapshot{At: time.Unix(100, 0), Processes: map[int]processStat{
		1: {Group: 20, Start: 1, Ticks: 100}, 2: {Group: 30, Start: 1, Ticks: 100}, 3: {Group: 40, Start: 1, Ticks: 100}, 4: {Group: 50, Start: 1, Ticks: 100},
	}}
	after := hostSnapshot{At: before.At.Add(time.Second), Processes: map[int]processStat{
		1: {Name: "controller", Group: 20, Start: 1, Ticks: 200}, 2: {Name: "benchmark", Group: 30, Start: 1, Ticks: 300}, 3: {Name: "outside", Group: 40, Start: 1, Ticks: 125}, 4: {Name: "reused", Group: 50, Start: 2, Ticks: 10}, 5: {Name: "new", Group: 60, Start: 3, Ticks: 15}, 6: {Name: "worker", Group: 30, Start: 4, Ticks: 500},
	}}
	total, active := background(before, after, 30, 1, 100)
	if total != .5 || len(active) != 3 || active[0].Name != "outside" {
		t.Fatalf("incorrect external accounting: %v %+v", total, active)
	}
}
