package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
)

type perfEvent struct {
	Count          float64 `json:"count"`
	RuntimeNs      float64 `json:"runtimeNs"`
	RunningPercent float64 `json:"runningPercent"`
	Raw            string  `json:"raw"`
}
type perfRecord struct {
	File   string               `json:"file"`
	Scope  string               `json:"scope"`
	Events map[string]perfEvent `json:"events,omitempty"`
}

// perf owns counter collection; this command adds no timer. Counts use perf's
// default scaling, so retain running percentage and runtime for multiplexing
// review. Counter evidence covers startup/setup/warmup and every descendant,
// including benchrunner for Go; callers must choose enough fixed iterations.
// CSV fields: tools/perf/Documentation/perf-stat.txt, "CSV FORMAT" in Linux.
func parsePerf(data []byte, requested []string) (map[string]perfEvent, error) {
	result := map[string]perfEvent{}
	wanted := map[string]bool{}
	for _, name := range requested {
		wanted[name] = true
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ",")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		if len(fields) < 5 || len(fields) > 7 || fields[1] != "" || !wanted[fields[2]] {
			return nil, fmt.Errorf("unexpected or malformed perf CSV record: %q", line)
		}
		name := fields[2]
		if _, exists := result[name]; exists {
			return nil, fmt.Errorf("duplicate perf event %s", name)
		}
		values := [3]float64{}
		for i, field := range []string{fields[0], fields[3], fields[4]} {
			v, e := strconv.ParseFloat(field, 64)
			if e != nil || !finite(v) || v <= 0 {
				return nil, fmt.Errorf("perf event %s has unavailable or invalid count/runtime/percentage", name)
			}
			values[i] = v
		}
		if values[2] > 100 {
			return nil, fmt.Errorf("perf event %s has invalid running percentage", name)
		}
		result[name] = perfEvent{Count: values[0], RuntimeNs: values[1], RunningPercent: values[2], Raw: line}
	}
	if e := scanner.Err(); e != nil {
		return nil, e
	}
	if len(result) != len(requested) {
		return nil, fmt.Errorf("perf reported %d events, require %d", len(result), len(requested))
	}
	return result, nil
}

func preparePerf(ctx context.Context, p plan, prov *provenance) error {
	if p.Perf == "" {
		return nil
	}
	// Version belongs to the exact hashed executable, checked on both sides of
	// this untimed command and again around every instrumented benchmark job.
	want, ok := prov.Artifacts[p.Perf]
	if !ok {
		return fmt.Errorf("perf artifact identity missing")
	}
	check := func() error {
		a, e := hashArtifact(p.Perf)
		if e != nil {
			return e
		}
		if a.SHA256 != want.SHA256 {
			return fmt.Errorf("perf executable changed during preparation")
		}
		return nil
	}
	if e := check(); e != nil {
		return e
	}
	version, e := perfVersion(ctx, p.Perf)
	if e != nil {
		return e
	}
	if e = check(); e != nil {
		return e
	}
	version = strings.TrimSpace(version)
	if !strings.HasPrefix(version, "perf version ") || strings.TrimSpace(strings.TrimPrefix(version, "perf version ")) == "" || strings.Contains(version, "\n") {
		return fmt.Errorf("invalid perf version output %q", version)
	}
	prov.PerfVersion = version
	return nil
}
