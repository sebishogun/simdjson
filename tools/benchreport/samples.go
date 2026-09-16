package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type goSample struct {
	Iterations uint64   `json:"iterations"`
	Ns         float64  `json:"ns"`
	Mbps       *float64 `json:"mbps"`
	Bytes      *float64 `json:"bytesPerOp"`
	Allocs     *float64 `json:"allocsPerOp"`
	Raw        string   `json:"raw"`
}
type goResult struct {
	RequestedSamples int               `json:"requestedSamples"`
	Benchtime        string            `json:"benchtime"`
	RequireComplete  bool              `json:"requireComplete"`
	Skipped          []json.RawMessage `json:"skipped"`
	Benches          []struct {
		Name         string     `json:"name"`
		Error        string     `json:"error"`
		ProcessError string     `json:"processError"`
		ExitCode     *int       `json:"exitCode"`
		TimedOut     bool       `json:"timedOut"`
		NsMin        float64    `json:"nsMin"`
		Mbps         float64    `json:"mbps"`
		Samples      []goSample `json:"samples"`
	} `json:"benches"`
}

func goSamples(j job, data []byte) ([]sample, error) {
	var r goResult
	if e := decode(data, &r); e != nil {
		return nil, e
	}
	if !r.RequireComplete || r.RequestedSamples != j.Count || r.Benchtime != j.Benchtime || len(r.Skipped) != 0 || len(r.Benches) != 1 {
		return nil, fmt.Errorf("incomplete/mismatched Go snapshot")
	}
	b := r.Benches[0]
	if b.Name != j.Name || b.Error != "" || b.ProcessError != "" || b.ExitCode == nil || *b.ExitCode != 0 || b.TimedOut || len(b.Samples) != j.Count {
		return nil, fmt.Errorf("failed/incomplete Go row")
	}
	result := []sample{}
	minimum, mbps := math.Inf(1), 0.0
	for i, s := range b.Samples {
		if s.Iterations == 0 || !finite(s.Ns) || s.Ns <= 0 {
			return nil, fmt.Errorf("invalid Go sample timing")
		}
		for _, v := range []*float64{s.Mbps, s.Bytes, s.Allocs} {
			if v == nil || !finite(*v) || *v < 0 {
				return nil, fmt.Errorf("missing/invalid Go metrics")
			}
		}
		f := strings.Fields(s.Raw)
		if len(f) < 8 || len(f)%2 != 0 {
			return nil, fmt.Errorf("malformed raw Go record")
		}
		if f[0] != j.Name {
			cpu, e := strconv.ParseUint(strings.TrimPrefix(f[0], j.Name+"-"), 10, 64)
			if !strings.HasPrefix(f[0], j.Name+"-") || e != nil || cpu == 0 {
				return nil, fmt.Errorf("raw Go row name mismatch")
			}
		}
		iterations, e := strconv.ParseUint(f[1], 10, 64)
		if e != nil || iterations != s.Iterations {
			return nil, fmt.Errorf("raw Go iteration mismatch")
		}
		metrics := map[string]float64{}
		for k := 2; k < len(f); k += 2 {
			v, e := strconv.ParseFloat(f[k], 64)
			if _, ok := metrics[f[k+1]]; ok || e != nil || !finite(v) {
				return nil, fmt.Errorf("duplicate/malformed Go metric")
			}
			metrics[f[k+1]] = v
		}
		for unit, value := range map[string]float64{"ns/op": s.Ns, "B/op": *s.Bytes, "allocs/op": *s.Allocs} {
			v, ok := metrics[unit]
			if !ok || v != value {
				return nil, fmt.Errorf("raw Go %s mismatch", unit)
			}
		}
		if metrics["MB/s"] != *s.Mbps {
			return nil, fmt.Errorf("raw Go throughput mismatch")
		}
		if strings.HasSuffix(j.Benchtime, "x") {
			want, e := strconv.ParseUint(strings.TrimSuffix(j.Benchtime, "x"), 10, 64)
			if e != nil || want != s.Iterations {
				return nil, fmt.Errorf("fixed Go workload mismatch")
			}
		}
		if j.ExpectedChecksum != "" {
			parts := [2]uint64{}
			for k, unit := range []string{"checksum_hi", "checksum_lo"} {
				v, ok := metrics[unit]
				if !ok || v < 0 || v > math.MaxUint32 || math.Trunc(v) != v {
					return nil, fmt.Errorf("invalid Go checksum")
				}
				parts[k] = uint64(v)
			}
			if fmt.Sprintf("%016x", parts[0]<<32|parts[1]) != j.ExpectedChecksum {
				return nil, fmt.Errorf("Go checksum mismatch")
			}
		}
		if s.Ns < minimum {
			minimum, mbps = s.Ns, *s.Mbps
		}
		result = append(result, sample{Index: i + 1, Iterations: s.Iterations, Ns: s.Ns, Mbps: s.Mbps, Bytes: s.Bytes, Allocs: s.Allocs})
	}
	if b.NsMin != minimum || b.Mbps != mbps {
		return nil, fmt.Errorf("Go minimum disagrees with raw samples")
	}
	return result, nil
}

type cppSample struct {
	Operation        string  `json:"operation"`
	File             string  `json:"file"`
	Version          string  `json:"version"`
	Implementation   string  `json:"implementation"`
	Sample           uint64  `json:"sample"`
	Iterations       uint64  `json:"iterations"`
	Elapsed          int64   `json:"elapsedNs"`
	Ns               float64 `json:"ns"`
	Mbps             float64 `json:"mbps"`
	Bytes            int64   `json:"bytes"`
	Warmup           uint64  `json:"warmup"`
	Nodes            uint64  `json:"nodes"`
	DocumentChecksum string  `json:"documentChecksum"`
	Checksum         string  `json:"checksum"`
	Sink             string  `json:"sink"`
}

func cppSamples(j job, data []byte, artifacts map[string]artifact) ([]sample, error) {
	args := map[string]string{}
	if len(j.Args)%2 != 0 {
		return nil, fmt.Errorf("invalid C++ job arguments")
	}
	for i := 0; i < len(j.Args); i += 2 {
		if _, exists := args[j.Args[i]]; exists {
			return nil, fmt.Errorf("duplicate C++ job argument")
		}
		args[j.Args[i]] = j.Args[i+1]
	}
	input, ok := artifacts[args["--file"]]
	if !ok || input.Bytes <= 0 || !isSHA(input.SHA256) {
		return nil, fmt.Errorf("C++ input provenance missing")
	}
	nodes, e := strconv.ParseUint(args["--expect-nodes"], 10, 64)
	if e != nil || nodes == 0 || !isChecksum(args["--expect-checksum"]) || !isChecksum(j.ExpectedChecksum) || j.ExpectedVersion == "" || j.ExpectedIterations == 0 {
		return nil, fmt.Errorf("incomplete C++ expectations")
	}
	count, e := strconv.Atoi(args["--samples"])
	if e != nil || count != j.Count || args["--iterations"] != strconv.FormatUint(j.ExpectedIterations, 10) {
		return nil, fmt.Errorf("C++ workload metadata mismatch")
	}
	warmup := uint64(1)
	if text, ok := args["--warmup"]; ok {
		warmup, e = strconv.ParseUint(text, 10, 32)
		if e != nil {
			return nil, e
		}
	}
	expected, _ := strconv.ParseUint(j.ExpectedChecksum, 16, 64)
	result := []sample{}
	implementation := ""
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		var s cppSample
		if e := decode(scanner.Bytes(), &s); e != nil {
			return nil, e
		}
		strict := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		strict.DisallowUnknownFields()
		if e := strict.Decode(&s); e != nil {
			return nil, e
		}
		if s.Sample != uint64(len(result)+1) || s.Iterations != j.ExpectedIterations || s.Elapsed <= 0 || !finite(s.Ns) || s.Ns <= 0 || !finite(s.Mbps) {
			return nil, fmt.Errorf("invalid C++ timing/index")
		}
		if s.Operation != args["--operation"] || s.File != args["--file"] || s.Version != j.ExpectedVersion || s.Implementation == "" || s.Bytes != input.Bytes || s.Nodes != nodes || s.Warmup != warmup || s.DocumentChecksum != args["--expect-checksum"] || s.Checksum != j.ExpectedChecksum || s.Sink != fmt.Sprintf("%016x", expected*j.ExpectedIterations) {
			return nil, fmt.Errorf("C++ identity/checksum mismatch")
		}
		if implementation != "" && implementation != s.Implementation {
			return nil, fmt.Errorf("C++ implementation changed")
		}
		implementation = s.Implementation
		ns := float64(s.Elapsed) / float64(s.Iterations)
		if s.Ns != ns || s.Mbps != float64(s.Bytes)*1000/ns {
			return nil, fmt.Errorf("C++ derived timing mismatch")
		}
		result = append(result, sample{Index: len(result) + 1, Iterations: s.Iterations, Ns: s.Ns, Mbps: &s.Mbps})
	}
	if e := scanner.Err(); e != nil {
		return nil, e
	}
	if len(result) != j.Count {
		return nil, fmt.Errorf("missing C++ samples")
	}
	return result, nil
}

func checkPerf(data []byte, r *perfRecord, events []string) error {
	wanted := map[string]bool{}
	for _, event := range events {
		if wanted[event] || (event != "instructions:u" && event != "cycles:u") {
			return fmt.Errorf("invalid perf protocol")
		}
		wanted[event] = true
	}
	if len(wanted) != 2 || len(r.Events) != 2 || r.Scope == "" {
		return fmt.Errorf("incomplete perf metadata")
	}
	seen := map[string]bool{}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, ",")
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		if len(f) < 5 || len(f) > 7 || f[1] != "" || !wanted[f[2]] || seen[f[2]] {
			return fmt.Errorf("invalid/duplicate perf CSV event")
		}
		seen[f[2]] = true
		values := [3]float64{}
		for i, text := range []string{f[0], f[3], f[4]} {
			v, e := strconv.ParseFloat(text, 64)
			if e != nil || !finite(v) || v <= 0 {
				return fmt.Errorf("unavailable perf counter")
			}
			values[i] = v
		}
		event, ok := r.Events[f[2]]
		if !ok || event.Count != values[0] || event.RuntimeNs != values[1] || event.RunningPercent != values[2] || values[2] > 100 || event.Raw != line {
			return fmt.Errorf("perf raw/decoded mismatch")
		}
	}
	if len(seen) != len(wanted) {
		return fmt.Errorf("missing perf counters")
	}
	return nil
}
