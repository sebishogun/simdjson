package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

type goSample struct {
	Iterations uint64   `json:"iterations"`
	Ns         float64  `json:"ns"`
	Mbps       *float64 `json:"mbps"`
	Bytes      *float64 `json:"bytesPerOp"`
	Allocs     *float64 `json:"allocsPerOp"`
	Raw        string   `json:"raw"`
}
type goRow struct {
	Name         string     `json:"name"`
	Error        string     `json:"error"`
	ProcessError string     `json:"processError"`
	ExitCode     *int       `json:"exitCode"`
	TimedOut     bool       `json:"timedOut"`
	NsMin        float64    `json:"nsMin"`
	Mbps         float64    `json:"mbps"`
	Samples      []goSample `json:"samples"`
}
type goResult struct {
	RequestedSamples int               `json:"requestedSamples"`
	Benchtime        string            `json:"benchtime"`
	RequireComplete  bool              `json:"requireComplete"`
	Benches          []goRow           `json:"benches"`
	Skipped          []json.RawMessage `json:"skipped"`
}

func validateGo(j job, data []byte) error {
	var r goResult
	if e := decodeJSON(data, &r, false); e != nil {
		return e
	}
	if !r.RequireComplete || r.RequestedSamples != j.Count || r.Benchtime != j.Benchtime || len(r.Skipped) != 0 || len(r.Benches) != 1 {
		return fmt.Errorf("incomplete or mismatched benchrunner snapshot")
	}
	b := r.Benches[0]
	if b.Name != j.Name || b.Error != "" || b.ProcessError != "" || b.ExitCode == nil || *b.ExitCode != 0 || b.TimedOut || len(b.Samples) != j.Count {
		return fmt.Errorf("failed or incomplete benchmark row")
	}
	minimum := math.Inf(1)
	mbps := 0.0
	for _, s := range b.Samples {
		if s.Iterations == 0 || !finite(s.Ns) || s.Ns <= 0 || s.Raw == "" {
			return fmt.Errorf("invalid sample timing/iterations")
		}
		for _, v := range []*float64{s.Mbps, s.Bytes, s.Allocs} {
			if v == nil || !finite(*v) || *v < 0 {
				return fmt.Errorf("missing or invalid sample metrics")
			}
		}
		if e := validateGoRaw(j.Name, s); e != nil {
			return e
		}
		if strings.HasSuffix(j.Benchtime, "x") {
			want, _ := strconv.ParseUint(strings.TrimSuffix(j.Benchtime, "x"), 10, 64)
			if s.Iterations != want {
				return fmt.Errorf("fixed iteration count mismatch")
			}
		}
		if j.ExpectedChecksum != "" {
			checksum, e := goChecksum(s.Raw)
			if e != nil || checksum != j.ExpectedChecksum {
				return fmt.Errorf("Go peer checksum mismatch: %s, %v", checksum, e)
			}
		}
		if s.Ns < minimum {
			minimum, mbps = s.Ns, *s.Mbps
		}
	}
	if b.NsMin != minimum || b.Mbps != mbps {
		return fmt.Errorf("minimum does not match raw samples")
	}
	return nil
}

// The raw line is the primary evidence. Check the runner's decoded values
// against it so truncated, unrelated, or inconsistent records cannot become
// accepted merely because their JSON fields look plausible.
func validateGoRaw(name string, s goSample) error {
	f := strings.Fields(s.Raw)
	if len(f) < 8 || len(f)%2 != 0 {
		return fmt.Errorf("malformed raw Go benchmark record")
	}
	row := f[0]
	if row != name {
		prefix := name + "-"
		if !strings.HasPrefix(row, prefix) {
			return fmt.Errorf("raw Go benchmark name mismatch")
		}
		cpu, e := strconv.ParseUint(strings.TrimPrefix(row, prefix), 10, 64)
		if e != nil || cpu == 0 {
			return fmt.Errorf("raw Go benchmark CPU suffix is invalid")
		}
	}
	n, e := strconv.ParseUint(f[1], 10, 64)
	if e != nil || n == 0 || n != s.Iterations {
		return fmt.Errorf("raw Go iteration count mismatch")
	}
	metrics := map[string]float64{}
	for i := 2; i < len(f); i += 2 {
		v, e := strconv.ParseFloat(f[i], 64)
		if e != nil || !finite(v) {
			return fmt.Errorf("malformed raw Go %s metric", f[i+1])
		}
		unit := f[i+1]
		if _, exists := metrics[unit]; exists {
			return fmt.Errorf("duplicate raw Go %s metric", unit)
		}
		metrics[unit] = v
	}
	for unit, want := range map[string]float64{"ns/op": s.Ns, "B/op": *s.Bytes, "allocs/op": *s.Allocs} {
		v, ok := metrics[unit]
		if !ok || v != want {
			return fmt.Errorf("raw Go %s metric missing or inconsistent", unit)
		}
	}
	// testing.B omits throughput when the benchmark never calls SetBytes.
	if metrics["MB/s"] != *s.Mbps {
		return fmt.Errorf("raw Go MB/s metric inconsistent")
	}
	return nil
}
func goChecksum(raw string) (string, error) {
	fields := strings.Fields(raw)
	found := map[string]uint64{}
	for i := 2; i+1 < len(fields); i += 2 {
		unit := fields[i+1]
		if unit != "checksum_hi" && unit != "checksum_lo" {
			continue
		}
		if _, ok := found[unit]; ok {
			return "", fmt.Errorf("duplicate checksum")
		}
		// testing.B formats small integral custom metrics as 5.000 or 100.0.
		// Every uint32 is exactly representable in binary64; accept only finite
		// integral values in range, without rounding a fractional checksum.
		v, e := strconv.ParseFloat(fields[i], 64)
		if e != nil || !finite(v) || v < 0 || v > math.MaxUint32 || math.Trunc(v) != v {
			return "", fmt.Errorf("invalid uint32 checksum metric %q", fields[i])
		}
		found[unit] = uint64(v)
	}
	hi, hok := found["checksum_hi"]
	lo, lok := found["checksum_lo"]
	if !hok || !lok {
		return "", fmt.Errorf("missing checksum metrics")
	}
	return fmt.Sprintf("%016x", hi<<32|lo), nil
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

func validateCPP(j job, data []byte) error {
	args, e := cppArgs(j.Args)
	if e != nil {
		return e
	}
	st, e := os.Stat(args["--file"])
	if e != nil {
		return e
	}
	nodes, _ := strconv.ParseUint(args["--expect-nodes"], 10, 64)
	warmup := uint64(1)
	if s, ok := args["--warmup"]; ok {
		warmup, _ = strconv.ParseUint(s, 10, 32)
	}
	expected, _ := strconv.ParseUint(j.ExpectedChecksum, 16, 64)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	n := 0
	implementation := ""
	for scanner.Scan() {
		var s cppSample
		if e := decodeJSON(scanner.Bytes(), &s, true); e != nil {
			return fmt.Errorf("invalid C++ sample JSON: %w", e)
		}
		n++
		if s.Sample != uint64(n) || s.Iterations != j.ExpectedIterations || s.Elapsed <= 0 || !finite(s.Ns) || s.Ns <= 0 {
			return fmt.Errorf("invalid C++ sample count/timing")
		}
		if s.Operation != args["--operation"] || s.File != args["--file"] || s.Version != j.ExpectedVersion || s.Implementation == "" || s.Bytes != st.Size() || s.Nodes != nodes || s.Warmup != warmup || s.DocumentChecksum != args["--expect-checksum"] || s.Checksum != j.ExpectedChecksum || s.Sink != fmt.Sprintf("%016x", expected*j.ExpectedIterations) {
			return fmt.Errorf("C++ sample identity/checksum mismatch")
		}
		if implementation != "" && implementation != s.Implementation {
			return fmt.Errorf("C++ implementation changed")
		}
		implementation = s.Implementation
		ns := float64(s.Elapsed) / float64(s.Iterations)
		if s.Ns != ns || !finite(s.Mbps) || s.Mbps != float64(s.Bytes)*1000/ns {
			return fmt.Errorf("C++ derived timing disagrees with raw elapsed time")
		}
	}
	if e := scanner.Err(); e != nil {
		return e
	}
	if n != j.Count {
		return fmt.Errorf("got %d C++ samples, want %d", n, j.Count)
	}
	return nil
}
