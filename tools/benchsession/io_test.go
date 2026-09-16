package main

import (
	"strings"
	"testing"
	"time"
)

func TestIOPressureParserAndMonotonicCounters(t *testing.T) {
	const valid = "some avg10=0.00 avg60=0.00 avg300=0.00 total=100000\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=25000\n"
	got, err := parseIOPressure(valid)
	if err != nil || got.Some != 100000 || got.Full != 25000 {
		t.Fatalf("PSI totals: %+v %v", got, err)
	}
	for _, bad := range []string{
		"", strings.Split(valid, "\n")[0], valid + valid,
		strings.Replace(valid, "total=100000", "total=-1", 1),
		strings.Replace(valid, "avg10=0.00", "avg10=NaN", 1),
		strings.Replace(valid, "avg60=0.00", "avg10=0.00", 1),
		strings.Replace(valid, "total=25000", "total=100001", 1),
	} {
		if _, err := parseIOPressure(bad); err == nil {
			t.Fatalf("accepted invalid PSI %q", bad)
		}
	}
	before := hostSnapshot{At: time.Unix(1, 0), IOTotals: &ioPressureTotals{Some: 10, Full: 5}}
	after := hostSnapshot{At: before.At.Add(time.Second), IOTotals: &ioPressureTotals{Some: 100010, Full: 25005}}
	interval, err := ioPressureChange(before, after, false)
	if err != nil || interval.SomeFraction != .1 || interval.FullFraction != .025 {
		t.Fatalf("stall delta: %+v %v", interval, err)
	}
	after.IOTotals.Some = 9
	if _, err := ioPressureChange(before, after, false); err == nil {
		t.Fatal("backwards PSI counters accepted")
	}
	after.IOTotals = nil
	if interval, err := ioPressureChange(before, after, false); err != nil || interval != nil {
		t.Fatalf("unavailable PSI became a zero measurement: %+v %v", interval, err)
	}
}

func TestOwnedIOAndUnknownAvailabilityRemainDistinct(t *testing.T) {
	var r jobRecord
	recordIOInterval(&r, nil)
	if r.IOUnavailableIntervals != 1 || r.PeakIOStallFraction != nil || r.PeakUnexplainedIOStallFraction != nil {
		t.Fatalf("missing PSI treated as observed zero: %+v", r)
	}
	recordIOInterval(&r, &ioStallInterval{SomeFraction: .2, FullFraction: .1, OwnedBlocked: true})
	if r.IOObservedIntervals != 1 || *r.PeakIOStallFraction != .2 || r.PeakUnexplainedIOStallFraction != nil {
		t.Fatalf("owned I/O became unrelated contention: %+v", r)
	}
	recordIOInterval(&r, &ioStallInterval{SomeFraction: .06, FullFraction: .01})
	if *r.PeakUnexplainedIOStallFraction != .06 {
		t.Fatalf("material unexplained I/O disappeared: %+v", r)
	}
}
