package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// skippedEntry records a benchmark that discovery or the -bench filter left
// out of the run, and why.
type skippedEntry struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

const (
	reasonExceeds  = "exceeds -max-discover-sec at 1x"
	reasonFiltered = "filtered by -bench"
	reasonNoResult = "no result at 1x"
)

// A manifest contains complete, suffix-free row names, one per line. Blank
// lines and lines beginning with # are ignored. Sorting makes a seed replay
// the same order whether names came from discovery or a manifest.
func parseManifest(data []byte) ([]string, error) {
	seen := map[string]bool{}
	var names []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for line := 1; sc.Scan(); line++ {
		name := strings.TrimSpace(sc.Text())
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		if !strings.HasPrefix(name, "Benchmark") || len(strings.Fields(name)) != 1 ||
			strings.Contains(name, "//") || strings.HasSuffix(name, "/") {
			return nil, fmt.Errorf("line %d: invalid benchmark name %q", line, name)
		}
		if seen[name] {
			return nil, fmt.Errorf("line %d: duplicate benchmark %q", line, name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no benchmark names")
	}
	sort.Strings(names)
	return names, nil
}

// sample retains the measured values and the original line, including any
// extra metrics. Zero MB/s means the benchmark did not report throughput.
type sample struct {
	Iterations  uint64  `json:"iterations"`
	Ns          float64 `json:"ns"`
	Mbps        float64 `json:"mbps"`
	BytesPerOp  float64 `json:"bytesPerOp"`
	AllocsPerOp float64 `json:"allocsPerOp"`
	Raw         string  `json:"raw"`
}

func parseSamples(lines []string) ([]sample, error) {
	var samples []sample
	var problems []error
	for _, line := range lines {
		s, err := parseSample(line)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		samples = append(samples, s)
	}
	return samples, errors.Join(problems...)
}

func parseSample(line string) (sample, error) {
	return parseSampleMetrics(line, true)
}

// Measured subprocesses always run with -test.benchmem. The legacy minimum
// parser also reads old result files without memory columns.
func parseSampleMetrics(line string, requireMemory bool) (sample, error) {
	s := sample{Raw: line}
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return s, fmt.Errorf("short benchmark result: %q", line)
	}
	if len(fields)%2 != 0 {
		return s, fmt.Errorf("unpaired benchmark metric: %q", line)
	}
	var err error
	s.Iterations, err = strconv.ParseUint(fields[1], 10, 64)
	if err != nil || s.Iterations == 0 {
		return s, fmt.Errorf("invalid iteration count: %q", line)
	}
	seen := map[string]bool{}
	for i := 2; i+1 < len(fields); i += 2 {
		unit := fields[i+1]
		value, err := strconv.ParseFloat(fields[i], 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return s, fmt.Errorf("invalid %s metric: %q", unit, line)
		}
		var dst *float64
		switch unit {
		case "ns/op":
			dst = &s.Ns
		case "MB/s":
			dst = &s.Mbps
		case "B/op":
			dst = &s.BytesPerOp
		case "allocs/op":
			dst = &s.AllocsPerOp
		default:
			continue
		}
		if value < 0 || seen[unit] {
			return s, fmt.Errorf("invalid %s metric: %q", unit, line)
		}
		*dst, seen[unit] = value, true
	}
	if !seen["ns/op"] || s.Ns <= 0 {
		return s, fmt.Errorf("no positive ns/op result: %q", line)
	}
	if requireMemory && (!seen["B/op"] || !seen["allocs/op"]) {
		return s, fmt.Errorf("missing B/op or allocs/op metric: %q", line)
	}
	return s, nil
}

// parseMeasuredOutput inspects every result-like record before selecting the
// requested row. Short or malformed extra records must not disappear just
// because the requested row already printed enough valid samples. Verbose Go
// benchmark announcements contain only a name and are not result records.
func parseMeasuredOutput(name string, out []byte) ([]sample, error) {
	var samples []sample
	var problems []error
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		s, err := parseSample(line)
		if err != nil {
			problems = append(problems, err)
		}
		if other := stripSuffix(fields[0]); other != name {
			problems = append(problems, fmt.Errorf("unexpected benchmark result %s", other))
		} else if err == nil {
			samples = append(samples, s)
		}
	}
	if err := sc.Err(); err != nil {
		problems = append(problems, err)
	}
	return samples, errors.Join(problems...)
}

// Go emits skipped benchmark names and their indented log messages only in
// verbose mode. The name in --- SKIP is the full b.name without a CPU suffix.
func discoverySkips(out []byte) ([]skippedEntry, error) {
	var skipped []skippedEntry
	active := -1
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "---" && fields[1] == "SKIP:" && strings.HasPrefix(fields[2], "Benchmark") {
			skipped = append(skipped, skippedEntry{fields[2], "skipped during discovery"})
			active = len(skipped) - 1
		} else if active >= 0 && len(line) > 0 && (line[0] == ' ' || line[0] == '\t') && len(fields) > 0 {
			skipped[active].Reason += ": " + strings.TrimSpace(line)
		} else {
			active = -1
		}
	}
	return skipped, sc.Err()
}

// listBenchmarks parses `-test.list '^Benchmark'` output: one plain top-level
// benchmark name per line, no execution involved.
func listBenchmarks(out []byte) ([]string, error) {
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "Benchmark") {
			seen[line] = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// parseTimes returns every benchmark's ns/op from one per-parent 1x discovery
// run, keyed by the GOMAXPROCS-suffix-stripped name.
func parseTimes(out []byte) (map[string]float64, error) {
	times := map[string]float64{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		ns, ok := firstNs(fields)
		if !ok {
			continue
		}
		times[stripSuffix(fields[0])] = ns
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return times, nil
}

// planParent decides which of a parent's discovered sub-benchmarks run.
//
// A parent whose discovery process was killed by the timeout is skipped as a
// whole — its slow rows never even got measured, so the sub-benchmark names
// are unknown and one skipped entry with the parent's name is all there is to
// record. A parent that completed but has sub-benchmarks whose measured 1x
// time exceeds the threshold keeps its fast sub-benchmarks and skips the slow
// ones individually. With includeSlow nothing is skipped; the caller is
// expected to have run discovery without a timeout.
func planParent(parent string, times map[string]float64, timedOut bool, maxSec int, includeSlow bool) (names []string, skipped []skippedEntry) {
	if timedOut && !includeSlow {
		return nil, []skippedEntry{{parent, reasonExceeds}}
	}
	if len(times) == 0 {
		return nil, []skippedEntry{{parent, reasonNoResult}}
	}
	for _, n := range sortedKeys(times) {
		if !includeSlow && maxSec > 0 && times[n] > float64(maxSec)*1e9 {
			skipped = append(skipped, skippedEntry{
				n, fmt.Sprintf("%s (measured %.1fs)", reasonExceeds, times[n]/1e9),
			})
			continue
		}
		names = append(names, n)
	}
	return names, skipped
}

// filterBench splits discovered names into those matching the -bench regex
// and those left out of the run set.
func filterBench(names []string, re *regexp.Regexp) (kept []string, skipped []skippedEntry) {
	for _, n := range names {
		if re.MatchString(n) {
			kept = append(kept, n)
			continue
		}
		skipped = append(skipped, skippedEntry{n, reasonFiltered})
	}
	return kept, skipped
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// resultLines returns the result lines for one benchmark from `go test -bench`
// output. A result line starts with the benchmark name and a -P GOMAXPROCS
// suffix; the suffix is stripped and the name compared. Lines for other
// benchmarks, the goos/goarch/ok headers and --- FAIL blocks never match.
func resultLines(name string, out []byte) []string {
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		if stripSuffix(fields[0]) == name {
			lines = append(lines, sc.Text())
		}
	}
	return lines
}

// minSample returns the minimum ns/op over the given result lines and the
// MB/s value of that same line.
//
// The minimum is the estimator the gate uses: benchmark interference is
// one-sided — a frequency drop, a migration or a noisy neighbour can only make
// a run slower — so the minimum is the maximum-likelihood estimate of the true
// cost. The MB/s column exists only when the benchmark called SetBytes; lines
// without it contribute MB/s 0.
func minSample(lines []string) (ns, mbps float64, err error) {
	var samples []sample
	for _, line := range lines {
		s, err := parseSampleMetrics(line, false)
		if err != nil {
			return 0, 0, err
		}
		samples = append(samples, s)
	}
	if len(samples) == 0 {
		return 0, 0, fmt.Errorf("no ns/op result for this benchmark")
	}
	for i, s := range samples {
		if i == 0 || s.Ns < ns {
			ns, mbps = s.Ns, s.Mbps
		}
	}
	return ns, mbps, nil
}

// firstNs returns the value preceding the first ns/op token in a result
// line's fields.
func firstNs(fields []string) (float64, bool) {
	for i := 0; i+1 < len(fields); i++ {
		if fields[i+1] != "ns/op" {
			continue
		}
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	return 0, false
}

// discoverNames returns every benchmark name in `go test -bench` output,
// GOMAXPROCS suffix stripped, deduplicated and sorted.
//
// This was the discovery mechanism before per-parent discovery existed. It
// still serves as the fallback for binaries whose -test.list cannot see
// benchmarks — a whole binary at -test.benchtime 1x in one process, slow
// rows included, which is exactly why it is only a fallback.
func discoverNames(out []byte) ([]string, error) {
	times, err := parseTimes(out)
	if err != nil {
		return nil, err
	}
	if len(times) == 0 {
		return nil, fmt.Errorf("discovery run produced no Benchmark lines")
	}
	return sortedKeys(times), nil
}

// stripSuffix removes the trailing -<GOMAXPROCS> from a benchmark name, the
// same way benchcheck does: a "-" followed by digits at the end of the name.
func stripSuffix(name string) string {
	if i := strings.LastIndex(name, "-"); i > 0 {
		if _, err := strconv.Atoi(name[i+1:]); err == nil {
			return name[:i]
		}
	}
	return name
}

// shuffleNames shuffles names in place with a PCG generator seeded from seed,
// so the same seed always produces the same order. With seed 0 the caller is
// expected to have substituted a time-derived seed.
func shuffleNames(names []string, seed uint64) {
	r := rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))
	r.Shuffle(len(names), func(i, j int) {
		names[i], names[j] = names[j], names[i]
	})
}
