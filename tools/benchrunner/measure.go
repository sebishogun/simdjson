package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type commandFunc func(context.Context, ...string) *exec.Cmd

// Go splits -test.bench at slashes before matching each name component. An
// anchor around the whole path leaves interior components open to siblings.
func exactBenchmarkPattern(name string) string {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	return strings.Join(parts, "/")
}

func measureBenchmark(ctx context.Context, command commandFunc, name string, count int, benchtime string) bench {
	cmd := command(ctx,
		"-test.run", "^$",
		"-test.bench", exactBenchmarkPattern(name),
		"-test.count", strconv.Itoa(count),
		"-test.benchtime", benchtime,
		"-test.benchmem",
		"-test.timeout", "0s",
		"-test.shuffle", "on")
	out, processErr := cmd.CombinedOutput()
	r := bench{Name: name, ExitCode: -1, TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}
	if cmd.ProcessState != nil {
		r.ExitCode = cmd.ProcessState.ExitCode()
	}
	var problems []error
	if r.TimedOut {
		problems = append(problems, fmt.Errorf("row timed out"))
	}
	if processErr != nil {
		r.ProcessError = processErr.Error()
		problems = append(problems, fmt.Errorf("benchmark process: %w", processErr))
	}
	samples, parseErr := parseMeasuredOutput(name, out)
	r.Samples = samples
	if parseErr != nil {
		problems = append(problems, parseErr)
	}
	if len(samples) != count {
		problems = append(problems, fmt.Errorf("got %d samples, want exactly %d", len(samples), count))
	}
	if err := errors.Join(problems...); err != nil {
		r.Error = err.Error()
		r.Output = string(out)
		return r
	}
	for i, s := range samples {
		if i == 0 || s.Ns < r.NsMin {
			r.NsMin, r.Mbps = s.Ns, s.Mbps
		}
	}
	return r
}
