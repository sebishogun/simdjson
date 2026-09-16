package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

func discover(command commandFunc, maxSec int, includeSlow bool) ([]string, []skippedEntry) {
	fmt.Println("listing benchmarks")
	lout, lerr := command(context.Background(), "-test.list", "^Benchmark").CombinedOutput()
	var skipped []skippedEntry
	if lerr != nil {
		skipped = append(skipped, skippedEntry{"-test.list", "listing process failed: " + lerr.Error()})
	}
	parents, err := listBenchmarks(lout)
	if err != nil {
		return nil, append(skipped, skippedEntry{"-test.list", err.Error()})
	}
	fallback := len(parents) == 0
	if fallback {
		fmt.Fprintln(os.Stderr, "benchrunner: -test.list found no benchmarks; falling back to one global 1x discovery run")
		parents = []string{"Benchmark"}
	}
	times := map[string]float64{}
	for i, parent := range parents {
		fmt.Printf("discover [%d/%d] %s\n", i+1, len(parents), parent)
		pattern := exactBenchmarkPattern(parent)
		if fallback {
			pattern = "^Benchmark"
		}
		ctx := context.Background()
		cancel := func() {}
		if !includeSlow && maxSec > 0 {
			ctx, cancel = context.WithTimeout(ctx, time.Duration(maxSec)*time.Second)
		}
		out, rerr := command(ctx,
			"-test.run", "^$", "-test.bench", pattern,
			"-test.benchtime", "1x", "-test.timeout", "0s", "-test.v").CombinedOutput()
		timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
		cancel()
		if rerr != nil && !timedOut {
			skipped = append(skipped, skippedEntry{parent, "discovery process failed: " + rerr.Error()})
			continue
		}
		pt, err := parseDiscoveryTimes(out)
		if err != nil {
			skipped = append(skipped, skippedEntry{parent, "discovery output: " + err.Error()})
			continue
		}
		explicitSkips, err := discoverySkips(out)
		if err != nil {
			skipped = append(skipped, skippedEntry{parent, "discovery output: " + err.Error()})
			continue
		}
		skipped = append(skipped, explicitSkips...)
		if len(pt) == 0 && len(explicitSkips) > 0 && !timedOut {
			continue // The explicit skip already explains the missing result.
		}
		names, skip := planParent(parent, pt, timedOut, maxSec, includeSlow)
		for _, n := range names {
			times[n] = pt[n]
		}
		skipped = append(skipped, skip...)
	}
	return sortedKeys(times), skipped
}

// Validate every result before planning the run set. A malformed child makes
// its parent's discovery incomplete even if its siblings produced valid times.
// Discovery does not request benchmem; present metrics still use the same
// validation as measured samples. Verbose name-only announcements are ignored.
func parseDiscoveryTimes(out []byte) (map[string]float64, error) {
	times := map[string]float64{}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "Benchmark") {
			continue
		}
		s, err := parseSampleMetrics(line, false)
		if err != nil {
			return nil, err
		}
		times[stripSuffix(fields[0])] = s.Ns
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return times, nil
}
