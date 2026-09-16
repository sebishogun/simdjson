package main

import (
	"fmt"
	"strconv"
	"strings"
)

// Five percent of an observation interval spent with at least some tasks
// stalled on I/O is material for this measurement policy. This is a policy
// threshold, not a kernel constant. loadPlan records it in the normalized plan.
const defaultMaxIOStallFraction = 0.05

// PSI total is cumulative stalled time in microseconds. The rolling averages
// can remain 0.00 while a short interval contains a stall, so the decision uses
// deltas of total instead. See https://docs.kernel.org/accounting/psi.html.
func parseIOPressure(raw string) (*ioPressureTotals, error) {
	values := map[string]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 5 || (fields[0] != "some" && fields[0] != "full") {
			return nil, fmt.Errorf("invalid I/O PSI record")
		}
		if _, exists := values[fields[0]]; exists {
			return nil, fmt.Errorf("duplicate I/O PSI record")
		}
		seen := map[string]bool{}
		var total uint64
		for _, field := range fields[1:] {
			key, value, ok := strings.Cut(field, "=")
			if !ok || seen[key] {
				return nil, fmt.Errorf("invalid I/O PSI field")
			}
			seen[key] = true
			switch key {
			case "total":
				var err error
				total, err = strconv.ParseUint(value, 10, 64)
				if err != nil {
					return nil, fmt.Errorf("invalid I/O PSI total: %w", err)
				}
			case "avg10", "avg60", "avg300":
				v, err := strconv.ParseFloat(value, 64)
				if err != nil || !finite(v) || v < 0 || v > 100 {
					return nil, fmt.Errorf("invalid I/O PSI average")
				}
			default:
				return nil, fmt.Errorf("unknown I/O PSI field %q", key)
			}
		}
		values[fields[0]] = total
	}
	if len(values) != 2 || values["full"] > values["some"] {
		return nil, fmt.Errorf("incomplete or inconsistent I/O PSI totals")
	}
	return &ioPressureTotals{Some: values["some"], Full: values["full"]}, nil
}

func ioPressureChange(before, after hostSnapshot, ownedBlocked bool) (*ioStallInterval, error) {
	if before.IOTotals == nil || after.IOTotals == nil {
		return nil, nil // Unknown availability is recorded, never a zero sample.
	}
	seconds := after.At.Sub(before.At).Seconds()
	if seconds <= 0 || after.IOTotals.Some < before.IOTotals.Some || after.IOTotals.Full < before.IOTotals.Full {
		return nil, fmt.Errorf("I/O PSI clock/counters moved backwards")
	}
	return &ioStallInterval{
		SomeFraction: float64(after.IOTotals.Some-before.IOTotals.Some) / 1e6 / seconds,
		FullFraction: float64(after.IOTotals.Full-before.IOTotals.Full) / 1e6 / seconds,
		OwnedBlocked: ownedBlocked,
	}, nil
}

// Keep cumulative evidence observed at exit even if the final read becomes
// unavailable. Missing endpoints yield a lower bound on the *full* interval,
// never a rate over the short observed subspan or an invented complete zero.
func ioPressureThroughExit(before, exit, after hostSnapshot, ownedBlocked bool) (*ioStallInterval, error) {
	return ioPressureAcross([]hostSnapshot{before, exit, after}, ownedBlocked)
}

// Every known intermediate counter contributes to the full-window lower bound.
func ioPressureAcross(points []hostSnapshot, ownedBlocked bool) (*ioStallInterval, error) {
	before, after := points[0], points[len(points)-1]
	seconds := after.At.Sub(before.At).Seconds()
	if seconds <= 0 {
		return nil, fmt.Errorf("I/O PSI observation clock moved backwards")
	}
	for i := 1; i < len(points); i++ {
		if points[i].At.Before(points[i-1].At) {
			return nil, fmt.Errorf("I/O PSI observation clock moved backwards")
		}
	}
	first, last := -1, -1
	for i, p := range points {
		if p.IOTotals == nil {
			continue
		}
		if last >= 0 && (p.IOTotals.Some < points[last].IOTotals.Some || p.IOTotals.Full < points[last].IOTotals.Full) {
			return nil, fmt.Errorf("I/O PSI counters moved backwards")
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	if first < 0 || first == last {
		return nil, nil
	}
	a, b := points[first], points[last]
	result := &ioStallInterval{SomeFraction: float64(b.IOTotals.Some-a.IOTotals.Some) / 1e6 / seconds, FullFraction: float64(b.IOTotals.Full-a.IOTotals.Full) / 1e6 / seconds, OwnedBlocked: ownedBlocked, LowerBound: first != 0 || last != len(points)-1}
	if result.LowerBound {
		result.ObservedFrom = a.At
		result.ObservedThrough = b.At
	}
	return result, nil
}

func recordIOInterval(r *jobRecord, interval *ioStallInterval) {
	if interval == nil {
		r.IOUnavailableIntervals++
		return
	}
	if interval.LowerBound {
		r.IOUnavailableIntervals++
	} else {
		r.IOObservedIntervals++
	}
	if r.PeakIOStallFraction == nil || interval.SomeFraction > *r.PeakIOStallFraction {
		value := interval.SomeFraction
		r.PeakIOStallFraction = &value
	}
	// Aggregate system PSI cannot identify the responsible process. An owned
	// D-state task at either endpoint is evidence that the benchmark may have
	// caused the stall, so retain the interval without calling it unrelated.
	// This endpoint attribution may miss short owned I/O between observations.
	// External userspace D-state tasks still contaminate independently.
	if !interval.OwnedBlocked && (r.PeakUnexplainedIOStallFraction == nil || interval.SomeFraction > *r.PeakUnexplainedIOStallFraction) {
		value := interval.SomeFraction
		r.PeakUnexplainedIOStallFraction = &value
	}
}
