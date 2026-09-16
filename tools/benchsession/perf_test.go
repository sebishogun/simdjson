package main

import (
	"strings"
	"testing"
)

const fixturePerf = "# synthetic perf fixture, never measured\n100000,,instructions:u,1000000,100.00,1.00,insn per cycle\n50000,,cycles:u,500000,50.00,,\n"

func TestPerfCSVRequiresAvailableCountersAndSchedulingEvidence(t *testing.T) {
	events := []string{"instructions:u", "cycles:u"}
	got, e := parsePerf([]byte(fixturePerf), events)
	if e != nil || len(got) != 2 || got["cycles:u"].Count != 50000 || got["cycles:u"].RunningPercent != 50 || got["cycles:u"].RuntimeNs != 500000 || got["cycles:u"].Raw == "" {
		t.Fatalf("valid CSV: %+v %v", got, e)
	}
	for _, bad := range []string{
		"", strings.Split(fixturePerf, "50000")[0], fixturePerf + fixturePerf,
		strings.Replace(fixturePerf, "100000,", "<not counted>,", 1),
		strings.Replace(fixturePerf, "100000,", "<not supported>,", 1),
		strings.Replace(fixturePerf, "100000,", "0,", 1),
		strings.Replace(fixturePerf, "100000,", "NaN,", 1),
		strings.Replace(fixturePerf, "1000000", "0", 1),
		strings.Replace(fixturePerf, "100.00", "101.00", 1),
		strings.Replace(fixturePerf, "100.00", "NaN", 1),
		strings.Replace(fixturePerf, "cycles:u", "cycles:k", 1),
		fixturePerf + "garbage\n",
	} {
		if _, e := parsePerf([]byte(bad), events); e == nil {
			t.Fatalf("accepted malformed/unavailable perf: %q", bad)
		}
	}
}

func TestPerfPlanRequiresFixedSeparateProtocols(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*plan)
		good bool
	}{
		{"valid", func(*plan) {}, true},
		{"duration", func(p *plan) { p.Groups[0].Jobs[0].Benchtime = "1s" }, false},
		{"multiple samples", func(p *plan) { p.Groups[0].Jobs[0].Count = 2 }, false},
		{"missing event", func(p *plan) { p.Groups[0].Jobs[0].PerfEvents = []string{"cycles:u"} }, false},
		{"duplicate event", func(p *plan) { p.Groups[0].Jobs[0].PerfEvents = []string{"cycles:u", "cycles:u"} }, false},
		{"unsafe event", func(p *plan) { p.Groups[0].Jobs[0].PerfEvents[0] = "instructions:k" }, false},
		{"mixed instrumentation", func(p *plan) { p.Groups[0].Jobs[0].PerfEvents = nil }, false},
		{"missing executable", func(p *plan) { p.Perf = "absent-perf" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPlan(t)
			p.Perf = p.Runner
			for i := range p.Groups[0].Jobs {
				p.Groups[0].Jobs[i].PerfEvents = []string{"cycles:u", "instructions:u"}
			}
			tc.edit(&p)
			got, _, e := loadPlan(writePlan(t, p))
			if (e == nil) != tc.good {
				t.Fatalf("error = %v; good = %v", e, tc.good)
			}
			if e == nil && strings.Join(got.Groups[0].Jobs[0].PerfEvents, ",") != "instructions:u,cycles:u" {
				t.Fatal("event set not canonicalized")
			}
		})
	}
}
