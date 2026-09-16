package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"time"
)

type monitorSpan struct {
	Finished           time.Time `json:"finished"`
	ExitObserved       time.Time `json:"exitObserved"`
	EndObserved        time.Time `json:"endObserved"`
	MonitoringFinished time.Time `json:"monitoringFinished"`
	PostExitMonitorNs  int64     `json:"postExitMonitorNs"`
}

func validateMonitorSpan(prov provenance, r jobRecord) (*monitorSpan, time.Duration, error) {
	if prov.MonitoringPolicy == "" {
		return nil, 0, nil
	} // Earlier evidence retains its original policy.
	if prov.MonitoringPolicy != "full-interval-through-exit-v1" {
		return nil, 0, fmt.Errorf("unsupported monitoring policy")
	}
	interval, e := time.ParseDuration(prov.Plan.SampleInterval)
	if e != nil || interval <= 0 {
		return nil, 0, fmt.Errorf("invalid monitoring interval")
	}
	if r.Exit == nil || r.Finished.IsZero() || r.Exit.UTC.Before(r.Finished) || !r.Exit.UTC.After(r.Start.UTC) || r.End.UTC.Before(r.Exit.UTC) || r.MonitoringFinished.Before(r.End.UTC) || !r.MonitoringFinished.After(r.Finished) || r.PostExitMonitorNs != r.MonitoringFinished.Sub(r.Finished).Nanoseconds() {
		return nil, 0, fmt.Errorf("inconsistent process exit/monitoring extension")
	}
	if r.Exit.Affinity != r.Start.Affinity || !reflect.DeepEqual(r.Exit.Governor, r.Start.Governor) {
		return nil, 0, fmt.Errorf("host state changed at process exit")
	}
	return &monitorSpan{Finished: r.Finished, ExitObserved: r.Exit.UTC, EndObserved: r.End.UTC, MonitoringFinished: r.MonitoringFinished, PostExitMonitorNs: r.PostExitMonitorNs}, interval, nil
}

// comparisonQuietFreshness bounds how long before the comparison start the
// final quiet observation may be. The controller closes this gap immediately;
// a much older proof means the evidence was not produced by that controller.
const comparisonQuietFreshness = time.Minute

type comparisonRow struct {
	WindowStarted time.Time         `json:"windowStarted"`
	Host          host              `json:"host"`
	Background    float64           `json:"backgroundCores"`
	External      []json.RawMessage `json:"externalIOWaiters"`
	Owned         []json.RawMessage `json:"ownedBlockedTasks"`
	IOUnavailable bool              `json:"ioUnavailable"`
	IO            *struct {
		Some            float64   `json:"someFraction"`
		Full            float64   `json:"fullFraction"`
		Owned           bool      `json:"ownedBlocked"`
		LowerBound      bool      `json:"lowerBound"`
		ObservedFrom    time.Time `json:"observedFrom"`
		ObservedThrough time.Time `json:"observedThrough"`
	} `json:"ioStall"`
}

// validateComparisonEvidence verifies one comparison-level monitor record: the
// quiet proof before its start, the contiguous observation chain from start to
// end, and (for accepted attempts) that no CPU/I/O contamination was seen in
// preparation, during a sample, or in a gap between samples. It returns the
// span every accepted job must lie inside.
func validateComparisonEvidence(f *sessionFiles, prov provenance, a attempt, gi, number int, require bool) (*comparisonSpan, error) {
	c := a.Monitoring
	if c == nil {
		return nil, fmt.Errorf("missing comparison monitoring record")
	}
	if c.Policy != comparisonQuietPolicy {
		return nil, fmt.Errorf("unsupported comparison quiet policy %q", c.Policy)
	}
	if c.Start == nil || c.End == nil || c.Start.UTC.IsZero() || !c.End.UTC.After(c.Start.UTC) || c.Finished.IsZero() || c.Finished.Before(c.End.UTC) || c.TelemetrySamples < 1 || c.IOObservedIntervals < 0 || c.IOUnavailableIntervals < 0 || c.IOObservedIntervals+c.IOUnavailableIntervals != c.TelemetrySamples {
		return nil, fmt.Errorf("incomplete comparison monitoring record")
	}
	if c.Start.Affinity == "" || c.Start.Affinity != c.End.Affinity || !reflect.DeepEqual(c.Start.Governor, c.End.Governor) {
		return nil, fmt.Errorf("comparison monitor host state changed")
	}
	p := prov.Plan
	// The CPU limit applies to the whole-comparison mean; the peak is kept as
	// disclosed evidence, not a disqualifier.
	if !finite(c.PeakBackground) || c.PeakBackground < 0 || !finite(c.MeanBackground) || c.MeanBackground < 0 || (require && c.MeanBackground > p.MaxBackgroundCores) {
		return nil, fmt.Errorf("invalid comparison monitor CPU accounting")
	}
	limit := p.MaxIOStallFraction
	if limit == 0 {
		limit = .05
	}
	if c.PeakUnexplainedIO != nil && (!finite(*c.PeakUnexplainedIO) || *c.PeakUnexplainedIO < 0 || (require && *c.PeakUnexplainedIO > limit)) {
		return nil, fmt.Errorf("invalid comparison monitor I/O accounting")
	}
	if require && (c.Error != "" || len(c.Noise) > 0) {
		return nil, fmt.Errorf("comparison monitor reported failure/noise")
	}
	folder := fmt.Sprintf("group-%04d-attempt-%02d-monitor", gi, number)
	if e := f.recordedPath(c.WaitFile, filepath.Join(folder, "wait.jsonl")); e != nil {
		return nil, e
	}
	if e := f.recordedPath(c.TraceFile, filepath.Join(folder, "telemetry.jsonl")); e != nil {
		return nil, e
	}
	wait, e := f.read(filepath.Join(folder, "wait.jsonl"))
	if e != nil {
		return nil, e
	}
	lastQuiet, e := validateQuietStart(wait, c.Start.UTC)
	if e != nil {
		return nil, e
	}
	if c.Start.UTC.Sub(lastQuiet) > comparisonQuietFreshness {
		return nil, fmt.Errorf("stale comparison quiet proof")
	}
	data, e := f.read(filepath.Join(folder, "telemetry.jsonl"))
	if e != nil {
		return nil, e
	}
	interval, e := time.ParseDuration(p.SampleInterval)
	if e != nil || interval <= 0 {
		return nil, fmt.Errorf("invalid comparison monitoring interval")
	}
	maxWindow := 10 * interval
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 4<<20)
	previous := c.Start.UTC
	n := 0
	for scanner.Scan() {
		var t comparisonRow
		if e = decode(scanner.Bytes(), &t); e != nil {
			return nil, e
		}
		n++
		if !t.WindowStarted.Equal(previous) || !t.Host.UTC.After(previous) || t.Host.UTC.Sub(previous) < interval || t.Host.UTC.Sub(previous) > maxWindow || t.Host.UTC.After(c.End.UTC) {
			return nil, fmt.Errorf("comparison monitoring gap or mislabeled interval")
		}
		if !finite(t.Background) || t.Background < 0 {
			return nil, fmt.Errorf("comparison telemetry contains CPU contamination")
		}
		if t.Host.Affinity != c.Start.Affinity || !reflect.DeepEqual(t.Host.Governor, c.Start.Governor) {
			return nil, fmt.Errorf("comparison telemetry host state changed")
		}
		if require && len(t.External) > 0 {
			return nil, fmt.Errorf("comparison telemetry contains external waiters")
		}
		if t.IO == nil && !t.IOUnavailable {
			return nil, fmt.Errorf("comparison telemetry lacks I/O availability evidence")
		}
		if t.IO != nil && t.IO.Owned && len(t.Owned) == 0 {
			return nil, fmt.Errorf("owned I/O stall lacks owned blocked task evidence")
		}
		if t.IO != nil {
			if !finite(t.IO.Some) || !finite(t.IO.Full) || t.IO.Some < 0 || t.IO.Full < 0 {
				return nil, fmt.Errorf("invalid comparison I/O telemetry")
			}
			if t.IO.LowerBound && (!t.IOUnavailable || t.IO.ObservedFrom.Before(previous) || !t.IO.ObservedThrough.After(t.IO.ObservedFrom) || t.IO.ObservedThrough.After(t.Host.UTC)) {
				return nil, fmt.Errorf("I/O lower bound has inconsistent unavailable coverage")
			}
			if require && !t.IO.Owned && t.IO.Some > limit {
				return nil, fmt.Errorf("comparison telemetry contains I/O contention")
			}
		}
		previous = t.Host.UTC
	}
	if e = scanner.Err(); e != nil {
		return nil, e
	}
	if n != c.TelemetrySamples || !previous.Equal(c.End.UTC) {
		return nil, fmt.Errorf("comparison telemetry count mismatch")
	}
	return &comparisonSpan{Start: *c.Start, End: *c.End}, nil
}
