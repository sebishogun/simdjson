package main

import (
	"testing"
	"time"
)

func TestExitCPUCountersCountIdentitiesOnce(t *testing.T) {
	at := time.Unix(100, 0)
	before := hostSnapshot{At: at, Processes: map[int]processStat{7: {Name: "old task", Start: 1, Ticks: 100}}}
	exit := hostSnapshot{At: at.Add(34 * time.Millisecond), Processes: map[int]processStat{7: {Name: "old task", Start: 1, Ticks: 116}, 8: {Name: "owned", Group: 50, Start: 1, Ticks: 1000}, 9: {Name: "controller", Start: 1, Ticks: 1000}}}
	for _, tc := range []struct {
		name       string
		end        map[int]processStat
		want       float64
		identities int
	}{
		{"survivor", map[int]processStat{7: {Name: "old task", Start: 1, Ticks: 120}}, .8, 1},
		{"vanished", map[int]processStat{}, .64, 1},
		{"PID reused", map[int]processStat{7: {Name: "new task", Start: 2, Ticks: 5}}, .84, 2},
		{"same ticks", map[int]processStat{7: {Name: "old task", Start: 1, Ticks: 116}}, .64, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := hostSnapshot{At: at.Add(250 * time.Millisecond), Processes: tc.end}
			cores, rows := background(before, end, 50, 9, 100, exit)
			if cores != tc.want || len(rows) != tc.identities {
				t.Fatalf("identity accounting: cores=%g rows=%+v", cores, rows)
			}
			if exit.Processes[7].Ticks != 116 || before.Processes[7].Ticks != 100 {
				t.Fatal("mutated source observation")
			}
		})
	}
}

func TestPartialPSIUsesFullWindowLowerBoundAndKeepsCoverageUnknown(t *testing.T) {
	at := time.Unix(100, 0)
	for _, tc := range []struct {
		name                string
		before, exit, after *ioPressureTotals
		want                float64
		lower, known        bool
	}{
		{"missing end", &ioPressureTotals{}, &ioPressureTotals{Some: 20000}, nil, .08, true, true},
		{"missing start", nil, &ioPressureTotals{Some: 10000}, &ioPressureTotals{Some: 30000}, .08, true, true},
		{"missing exit", &ioPressureTotals{}, nil, &ioPressureTotals{Some: 20000}, .08, false, true},
		{"only exit known", nil, &ioPressureTotals{Some: 20000}, nil, 0, false, false},
		{"complete", &ioPressureTotals{}, &ioPressureTotals{Some: 20000}, &ioPressureTotals{Some: 25000}, .1, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := hostSnapshot{At: at, IOTotals: tc.before}
			exit := hostSnapshot{At: at.Add(34 * time.Millisecond), IOTotals: tc.exit}
			end := hostSnapshot{At: at.Add(250 * time.Millisecond), IOTotals: tc.after}
			v, e := ioPressureThroughExit(before, exit, end, false)
			if e != nil || (v != nil) != tc.known {
				t.Fatalf("PSI result: %+v %v", v, e)
			}
			var r jobRecord
			recordIOInterval(&r, v)
			if !tc.known {
				if r.IOUnavailableIntervals != 1 || r.PeakIOStallFraction != nil {
					t.Fatal("unknown became observed zero")
				}
				return
			}
			if v.SomeFraction != tc.want || v.LowerBound != tc.lower {
				t.Fatalf("wrong lower bound: %+v", v)
			}
			if tc.lower && (r.IOUnavailableIntervals != 1 || r.IOObservedIntervals != 0 || v.ObservedFrom.IsZero() || v.ObservedThrough.IsZero()) {
				t.Fatal("partial coverage recorded as complete")
			}
		})
	}
	before := hostSnapshot{At: at, IOTotals: &ioPressureTotals{Some: 100}}
	exit := hostSnapshot{At: at.Add(34 * time.Millisecond), IOTotals: &ioPressureTotals{Some: 200}}
	end := hostSnapshot{At: at.Add(250 * time.Millisecond), IOTotals: &ioPressureTotals{Some: 150}}
	if _, e := ioPressureThroughExit(before, exit, end, false); e == nil {
		t.Fatal("exit counter regression accepted")
	}
	end.IOTotals = nil
	v, e := ioPressureThroughExit(before, exit, end, true)
	if e != nil {
		t.Fatal(e)
	}
	var r jobRecord
	recordIOInterval(&r, v)
	if r.PeakUnexplainedIOStallFraction != nil {
		t.Fatal("owned partial I/O mislabeled external")
	}
}
