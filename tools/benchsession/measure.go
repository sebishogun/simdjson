package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func benchmarkCommand(p plan, j job, folder string) []string {
	if j.Kind == "cpp" {
		return append([]string{j.Binary}, j.Args...)
	}
	limit, _ := positiveDuration(j.Timeout)
	return []string{p.Runner, "-bench-bin", j.Binary, "-cwd", j.Cwd, "-manifest", filepath.Join(folder, "manifest.txt"), "-require-complete", "-count", strconv.Itoa(j.Count), "-benchtime", j.Benchtime, "-max-row-sec", strconv.FormatInt(int64(math.Ceil(limit.Seconds())), 10), "-shuffle-seed", strconv.FormatUint(p.Seed, 10), "-out", filepath.Join(folder, "result.json")}
}
func commandFor(p plan, j job, folder string) []string {
	command := benchmarkCommand(p, j, folder)
	if len(j.PerfEvents) > 0 {
		prefix := []string{p.Perf, "stat", "--no-big-num", "-x", ",", "-o", filepath.Join(folder, "perf.csv"), "-e", "instructions:u,cycles:u", "--"}
		command = append(prefix, command...)
	}
	return command
}
func unchanged(p plan, j job, artifacts map[string]artifact) error {
	paths := []string{j.Binary}
	if len(j.PerfEvents) > 0 {
		paths = append(paths, p.Perf)
	}
	if j.Kind == "go" {
		paths = append(paths, p.Runner)
	} else {
		args, _ := cppArgs(j.Args)
		paths = append(paths, args["--file"])
	}
	if f := j.Env["SIMDJSON_CPP_PEER_FILE"]; f != "" {
		paths = append(paths, f)
	}
	if j.Inputs == nil {
		for path := range p.ExpectedArtifacts {
			paths = append(paths, path)
		}
	} else {
		paths = append(paths, j.Inputs...)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		a, ok := artifacts[path]
		if !ok {
			return fmt.Errorf("missing artifact identity for %s", path)
		}
		st, e := os.Stat(path)
		if e != nil {
			return e
		}
		if st.Size() != a.Bytes || !st.ModTime().Equal(a.Modified) {
			return fmt.Errorf("artifact changed since session preparation: %s", path)
		}
		current, e := hashArtifact(path)
		if e != nil {
			return e
		}
		if current.SHA256 != a.SHA256 {
			return fmt.Errorf("artifact contents changed since session preparation: %s", path)
		}
	}
	return nil
}
func measureJob(ctx context.Context, p plan, j job, folder string, obs observer, artifacts map[string]artifact) (r jobRecord) {
	if monitor, ok := ctx.Value(comparisonContextKey{}).(*comparisonMonitor); ok {
		obs = monitor
	}
	r.Job = j
	r.Command = commandFor(p, j, folder)
	r.Environment = effectiveEnv(j)
	if len(j.PerfEvents) > 0 {
		r.Perf = &perfRecord{File: filepath.Join(folder, "perf.csv"), Scope: "whole command and descendants, including startup, setup and warmup"}
	}
	encoded, _ := json.Marshal(struct {
		Command     []string
		Cwd         string
		Environment []string
	}{r.Command, j.Cwd, r.Environment})
	r.CommandSHA256 = hashBytes(encoded)
	defer func() {
		if r.Finished.IsZero() {
			r.Finished = time.Now().UTC()
		}
	}()
	if e := unchanged(p, j, artifacts); e != nil {
		r.Error = e.Error()
		return
	}
	trace, e := os.OpenFile(filepath.Join(folder, "telemetry.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		r.Error = e.Error()
		return
	}
	defer trace.Close()
	telemetryWriter := json.NewEncoder(trace)
	if _, grouped := obs.(*comparisonMonitor); !grouped {
		quiet, e := os.OpenFile(filepath.Join(folder, "wait.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			r.Error = e.Error()
			return
		}
		defer quiet.Close()
		quietWriter := json.NewEncoder(quiet)
		var quietError error
		wait, _ := positiveDuration(p.WaitTimeout)
		if e = waitQuiet(ctx, obs, realClock{}, wait, func(s hostSnapshot) {
			if quietError == nil {
				quietError = quietWriter.Encode(s)
			}
		}); e != nil {
			r.Error = e.Error()
			return
		}
		if quietError != nil {
			r.Error = quietError.Error()
			return
		}
	}
	if j.Kind == "go" {
		if e = os.WriteFile(filepath.Join(folder, "manifest.txt"), []byte(j.Name+"\n"), 0600); e != nil {
			r.Error = e.Error()
			return
		}
	}
	stdoutPath := filepath.Join(folder, "stdout.log")
	if j.Kind == "cpp" {
		stdoutPath = filepath.Join(folder, "samples.jsonl")
	}
	stdout, e := os.OpenFile(stdoutPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		r.Error = e.Error()
		return
	}
	defer stdout.Close()
	stderr, e := os.OpenFile(filepath.Join(folder, "stderr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		r.Error = e.Error()
		return
	}
	defer stderr.Close()
	cmd := exec.Command(r.Command[0], r.Command[1:]...)
	cmd.Dir = j.Cwd
	cmd.Env = r.Environment
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	interval, _ := positiveDuration(p.SampleInterval)
	limit, _ := positiveDuration(j.Timeout)
	executeProcess(ctx, cmd, obs, interval, limit, func(t telemetry) error { return telemetryWriter.Encode(t) }, &r)
	// Mean external CPU over the job is the contamination signal; a single
	// sampled peak is retained in PeakBackground and disclosed by the report.
	if r.MeanBackground > p.MaxBackgroundCores {
		r.Noise = append(r.Noise, "whole-process external CPU exceeded limit")
	}
	ioLimit := p.MaxIOStallFraction
	if ioLimit == 0 {
		ioLimit = defaultMaxIOStallFraction
	}
	if r.PeakUnexplainedIOStallFraction != nil && *r.PeakUnexplainedIOStallFraction > ioLimit {
		r.Noise = append(r.Noise, "unexplained system I/O stall exceeded limit")
	}
	// Keep raw output even when the process failed. Validation cannot turn any
	// nonzero exit, timeout, or observer error into an accepted measurement.
	if j.Kind == "go" {
		r.ResultFile = filepath.Join(folder, "result.json")
	} else {
		r.ResultFile = stdoutPath
	}
	if r.Error != "" {
		return
	}
	if r.ExitCode == nil || *r.ExitCode != 0 {
		r.Error = "process did not exit successfully"
		return
	}
	if e = unchanged(p, j, artifacts); e != nil {
		r.Error = e.Error()
		return
	}
	data, e := os.ReadFile(r.ResultFile)
	if e != nil {
		r.Error = e.Error()
		return
	}
	if j.Kind == "go" {
		e = validateGo(j, data)
	} else {
		e = validateCPP(j, data)
	}
	if e != nil {
		r.Error = e.Error()
		return
	}
	if r.Perf != nil {
		data, e := os.ReadFile(r.Perf.File)
		if e != nil {
			r.Error = "perf output: " + e.Error()
			return
		}
		r.Perf.Events, e = parsePerf(data, j.PerfEvents)
		if e != nil {
			r.Error = e.Error()
			return
		}
	}
	r.Valid = true
	return
}
