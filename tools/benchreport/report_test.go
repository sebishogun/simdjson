package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func jsonBytes(t *testing.T, v any) []byte {
	t.Helper()
	data, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	return append(data, '\n')
}
func write(t *testing.T, root, name string, data []byte) {
	t.Helper()
	path := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
}
func writeJSON(t *testing.T, root, name string, v any) {
	t.Helper()
	write(t, root, name, jsonBytes(t, v))
}
func readJSON(t *testing.T, root, name string, v any) {
	t.Helper()
	data, e := os.ReadFile(filepath.Join(root, name))
	if e != nil {
		t.Fatal(e)
	}
	if e = decode(data, v); e != nil {
		t.Fatal(e)
	}
}
func ptr(v float64) *float64 { return &v }

// Every timing/counter value is invented fixture data. These tests execute no
// child process and neither build nor run a benchmark.
func fixtureSession(t *testing.T, retry bool) string {
	t.Helper()
	root := t.TempDir()
	goJob := job{Kind: "go", Name: "BenchmarkFixture/child", Variant: "base", Binary: "/binary", Cwd: "/source", Timeout: "3s", Count: 1, Benchtime: "1x"}
	jobs := []json.RawMessage{}
	for _, variant := range []string{"base", "candidate", "base", "candidate"} {
		j := goJob
		j.Variant = variant
		jobs = append(jobs, jsonBytes(t, j))
	}
	cppJob := job{Kind: "cpp", Name: "parse fixture", Variant: "cpp", Binary: "/binary", Cwd: "/source", Timeout: "3s", Count: 2, ExpectedIterations: 2, ExpectedVersion: "fixture-version", ExpectedChecksum: "0000000000000001", Args: []string{"--operation", "parse", "--file", "/fixture.json", "--samples", "2", "--iterations", "2", "--expect-nodes", "1", "--expect-checksum", "0000000000000001"}}
	p := plan{Version: 1, Root: "/source", Runner: "/binary", WaitTimeout: "2s", SampleInterval: "1s", Seed: 123, MaxAttempts: 2, MaxBackgroundCores: .5, MaxIOStallFraction: .05, Groups: []group{{Name: "Go fixture", Mode: "compare", Jobs: jobs}, {Name: "C++ fixture", Mode: "measure", Jobs: []json.RawMessage{jsonBytes(t, cppJob)}}}}
	original := fixtureOriginal(t, p)
	prov := provenance{Version: 1, PlanSHA256: hash(original), OriginalPlanPath: "/source/plan.json", Plan: p, Artifacts: map[string]artifact{"/binary": {SHA256: strings.Repeat("0", 64), Bytes: 1}, "/fixture.json": {SHA256: strings.Repeat("1", 64), Bytes: 2}}}
	write(t, root, "plan-original.json", original)
	writeJSON(t, root, "provenance.json", prov)
	for gi, g := range p.Groups {
		attempts := 1
		if retry && gi == 0 {
			attempts = 2
		}
		for number := 1; number <= attempts; number++ {
			a := attempt{Group: g.Name, Mode: g.Mode, Attempt: number, Status: "accepted", ExpectedJobs: len(g.Jobs)}
			if number < attempts {
				a.Status = "discarded"
			}
			for ji, rawJob := range g.Jobs {
				var j job
				if e := decode(rawJob, &j); e != nil {
					t.Fatal(e)
				}
				folder := fmt.Sprintf("group-%04d-attempt-%02d-job-%03d", gi, number, ji)
				jobPath := filepath.Join(folder, "job.json")
				a.Jobs = append(a.Jobs, jobPath)
				start := &host{UTC: time.Unix(10, 0).UTC(), Affinity: "0-1", Governor: map[string]string{"policy0": "performance"}}
				end := *start
				end.UTC = end.UTC.Add(time.Second)
				exit := 0
				r := jobRecord{Job: rawJob, Valid: true, ExitCode: &exit, Start: start, End: &end, TelemetrySamples: 1, IOObservedIntervals: 0, IOUnavailableIntervals: 1}
				if a.Status == "discarded" && ji == 0 {
					r.Noise = []string{"fixture external CPU"}
				}
				telemetry, e := json.Marshal(map[string]any{"host": end, "backgroundCores": 0, "ioUnavailable": true})
				if e != nil {
					t.Fatal(e)
				}
				write(t, root, filepath.Join(folder, "telemetry.jsonl"), append(telemetry, '\n'))
				write(t, root, filepath.Join(folder, "wait.jsonl"), []byte("{\"utc\":\"1970-01-01T00:00:09Z\",\"load\":[0.5,1.5,2]}\n"))
				if j.Kind == "go" {
					ns := []float64{100, 80, 110, 90}[ji]
					s := goSample{Iterations: 1, Ns: ns, Mbps: ptr(20), Bytes: ptr(8), Allocs: ptr(1), Raw: fmt.Sprintf("%s-2 1 %g ns/op 20 MB/s 8 B/op 1 allocs/op", j.Name, ns)}
					result := map[string]any{"requestedSamples": 1, "benchtime": "1x", "requireComplete": true, "benches": []any{map[string]any{"name": j.Name, "exitCode": 0, "nsMin": ns, "mbps": 20, "samples": []goSample{s}}}}
					r.ResultFile = filepath.Join(root, folder, "result.json")
					writeJSON(t, root, filepath.Join(folder, "result.json"), result)
				} else {
					var data bytes.Buffer
					for index := 1; index <= 2; index++ {
						ns := float64(40 + index*10)
						s := cppSample{Operation: "parse", File: "/fixture.json", Version: j.ExpectedVersion, Implementation: "fixture", Sample: uint64(index), Iterations: 2, Elapsed: int64(ns * 2), Ns: ns, Mbps: 2000 / ns, Bytes: 2, Warmup: 1, Nodes: 1, DocumentChecksum: j.ExpectedChecksum, Checksum: j.ExpectedChecksum, Sink: "0000000000000002"}
						line, e := json.Marshal(s)
						if e != nil {
							t.Fatal(e)
						}
						data.Write(line)
						data.WriteByte('\n')
					}
					r.ResultFile = filepath.Join(root, folder, "samples.jsonl")
					write(t, root, filepath.Join(folder, "samples.jsonl"), data.Bytes())
				}
				writeJSON(t, root, jobPath, r)
			}
			writeJSON(t, root, fmt.Sprintf("group-%04d-attempt-%02d.json", gi, number), a)
		}
	}
	s := summary{Version: 1, Status: "complete", ExpectedGroups: 2, CompletedGroups: 2, AcceptedGroups: 2}
	if retry {
		s.DiscardedAttempts = 1
	}
	writeJSON(t, root, "summary.json", s)
	return root
}

// The fixture keeps convenient execution positions for corruption tests;
// invert the seeded permutation to preserve a real original input ordering.
func fixtureOriginal(t *testing.T, p plan) []byte {
	t.Helper()
	r := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9e3779b97f4a7c15))
	permutation := func(n int) []int {
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		r.Shuffle(n, func(i, j int) { order[i], order[j] = order[j], order[i] })
		return order
	}
	groupOrder := permutation(len(p.Groups))
	original := p
	original.Groups = make([]group, len(p.Groups))
	for gi, g := range p.Groups {
		order := permutation(len(g.Jobs))
		jobs := make([]json.RawMessage, len(g.Jobs))
		for ji, raw := range g.Jobs {
			jobs[order[ji]] = raw
		}
		g.Jobs = jobs
		original.Groups[groupOrder[gi]] = g
	}
	return jsonBytes(t, original)
}

func TestCompleteSessionStatisticsReferencesAndExcludedAttempts(t *testing.T) {
	root := fixtureSession(t, true)
	r, e := buildReport(root)
	if e != nil || !r.Complete || len(r.Groups) != 2 || len(r.Excluded) != 1 || r.Excluded[0].Status != "discarded" {
		t.Fatalf("report: %+v %v", r, e)
	}
	v := r.Groups[0].Variants[0]
	if v.Count != 2 || v.ExpectedSamples != 2 || v.Ns != (stats{100, 105, 110}) || v.Bytes.Median != 8 || v.Allocs.Median != 1 || v.Samples[0].Index != 1 || !strings.Contains(v.Samples[0].Result, "attempt-02") {
		t.Fatalf("Go samples/stats: %+v", v)
	}
	cpp := r.Groups[1].Variants[0]
	if cpp.Ns != (stats{50, 55, 60}) || cpp.Bytes != nil || cpp.Allocs != nil || cpp.Samples[1].Index != 2 {
		t.Fatalf("C++ allocation/timing semantics: %+v", cpp)
	}
	var out, stderr bytes.Buffer
	if e := runCLI([]string{"-session", root, "-format", "markdown"}, &out, &stderr); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(out.String(), "**COMPLETE**") || !strings.Contains(out.String(), "discarded") || !strings.Contains(out.String(), "105") {
		t.Fatal("Markdown omitted report status/evidence")
	}
}

func mutateJob(t *testing.T, root string, fn func(*jobRecord)) {
	t.Helper()
	name := "group-0000-attempt-01-job-000/job.json"
	var r jobRecord
	readJSON(t, root, name, &r)
	fn(&r)
	writeJSON(t, root, name, r)
}
func mutateGo(t *testing.T, root string, fn func(*goResult)) {
	t.Helper()
	name := "group-0000-attempt-01-job-000/result.json"
	var r goResult
	readJSON(t, root, name, &r)
	fn(&r)
	writeJSON(t, root, name, r)
}
func TestReportRejectsIncompleteOrCorruptedAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*testing.T, string)
	}{
		{"missing group", func(t *testing.T, r string) { os.Remove(filepath.Join(r, "group-0001-attempt-01.json")) }},
		{"missing sample", func(t *testing.T, r string) { mutateGo(t, r, func(v *goResult) { v.Benches[0].Samples = nil }) }},
		{"extra sample", func(t *testing.T, r string) {
			mutateGo(t, r, func(v *goResult) { v.Benches[0].Samples = append(v.Benches[0].Samples, v.Benches[0].Samples[0]) })
		}},
		{"raw malformed", func(t *testing.T, r string) {
			mutateGo(t, r, func(v *goResult) { v.Benches[0].Samples[0].Raw = "garbage" })
		}},
		{"raw missing alloc", func(t *testing.T, r string) {
			mutateGo(t, r, func(v *goResult) { v.Benches[0].Samples[0].Raw = "BenchmarkFixture/child-2 1 100 ns/op 20 MB/s 8 B/op" })
		}},
		{"raw nonfinite", func(t *testing.T, r string) {
			mutateGo(t, r, func(v *goResult) {
				v.Benches[0].Samples[0].Raw = strings.Replace(v.Benches[0].Samples[0].Raw, "100 ns/op", "NaN ns/op", 1)
			})
		}},
		{"raw mismatch", func(t *testing.T, r string) { mutateGo(t, r, func(v *goResult) { v.Benches[0].Samples[0].Ns = 10 }) }},
		{"accepted noise", func(t *testing.T, r string) {
			mutateJob(t, r, func(v *jobRecord) { v.Noise = []string{"external task"} })
		}},
		{"accepted failure", func(t *testing.T, r string) { mutateJob(t, r, func(v *jobRecord) { n := 7; v.ExitCode = &n }) }},
		{"accepted CPU", func(t *testing.T, r string) { mutateJob(t, r, func(v *jobRecord) { v.MeanBackground = .6 }) }},
		{"accepted PSI", func(t *testing.T, r string) { mutateJob(t, r, func(v *jobRecord) { v.PeakUnexplainedIO = ptr(.06) }) }},
		{"wrong variant", func(t *testing.T, r string) {
			mutateJob(t, r, func(v *jobRecord) { v.Job = bytes.Replace(v.Job, []byte(`"base"`), []byte(`"imposter"`), 1) })
		}},
		{"duplicate job ref", func(t *testing.T, r string) {
			var a attempt
			name := "group-0000-attempt-01.json"
			readJSON(t, r, name, &a)
			a.Jobs[1] = a.Jobs[0]
			writeJSON(t, r, name, a)
		}},
		{"CPP duplicate index", func(t *testing.T, r string) {
			name := "group-0001-attempt-01-job-000/samples.jsonl"
			data, e := os.ReadFile(filepath.Join(r, name))
			if e != nil {
				t.Fatal(e)
			}
			write(t, r, name, bytes.Replace(data, []byte(`"sample":2`), []byte(`"sample":1`), 1))
		}},
		{"original plan changed", func(t *testing.T, r string) { write(t, r, "plan-original.json", []byte("{}")) }},
		{"foreign session", func(t *testing.T, r string) {
			mutateJob(t, r, func(v *jobRecord) {
				v.ResultFile = filepath.Join("/other-session", "group-0000-attempt-01-job-000", "result.json")
			})
		}},
		{"raw duplicate JSON key", func(t *testing.T, r string) {
			name := "group-0000-attempt-01-job-000/result.json"
			data, e := os.ReadFile(filepath.Join(r, name))
			if e != nil {
				t.Fatal(e)
			}
			write(t, r, name, bytes.Replace(data, []byte(`"requestedSamples": 1`), []byte(`"requestedSamples": 1, "requestedSamples": 1`), 1))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureSession(t, false)
			tc.edit(t, root)
			r, e := buildReport(root)
			if e == nil && r.Complete {
				t.Fatal("corruption certified")
			}
			var out, errOut bytes.Buffer
			if e = runCLI([]string{"-session", root}, &out, &errOut); e == nil || out.Len() != 0 {
				t.Fatal("strict CLI emitted certified output")
			}
			if e = runCLI([]string{"-session", root, "-partial", "-format", "json"}, &out, &errOut); e == nil {
				t.Fatal("partial CLI returned success")
			}
			if out.Len() == 0 || !strings.Contains(out.String(), `"complete": false`) {
				t.Fatal("partial diagnostic missing")
			}
		})
	}
}

func TestFailedAttemptIsListedAndNeverAggregated(t *testing.T) {
	root := fixtureSession(t, false)
	name := "group-0000-attempt-01.json"
	var a attempt
	readJSON(t, root, name, &a)
	a.Status = "failed"
	a.Error = "synthetic process failure"
	writeJSON(t, root, name, a)
	r, e := buildReport(root)
	if e != nil || r.Complete || len(r.Groups) != 1 || len(r.Excluded) != 1 || r.Excluded[0].Status != "failed" {
		t.Fatalf("failed group laundered: %+v %v", r, e)
	}
}

func TestReportOutputAndReadsCannotOverwriteOrEscapeEvidence(t *testing.T) {
	root := fixtureSession(t, false)
	var out, stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "report.json")
	if e := runCLI([]string{"-session", root, "-format", "json", "-out", path}, &out, &stderr); e != nil {
		t.Fatal(e)
	}
	if e := runCLI([]string{"-session", root, "-out", path}, &out, &stderr); e == nil {
		t.Fatal("overwrote report")
	}
	if e := runCLI([]string{"-session", root, "-out", filepath.Join(root, "new.md")}, &out, &stderr); e == nil {
		t.Fatal("wrote into evidence")
	}
	file := filepath.Join(root, "group-0000-attempt-01-job-000", "result.json")
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	outside := filepath.Join(t.TempDir(), "result.json")
	if e = os.WriteFile(outside, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(file); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(outside, file); e != nil {
		t.Fatal(e)
	}
	r, e := buildReport(root)
	if e == nil && r.Complete {
		t.Fatal("followed outside evidence symlink")
	}
}

func TestPerfRawAndParsedCounterConsistency(t *testing.T) {
	raw := "10,,instructions:u,1000,100.00,,\n5,,cycles:u,1000,50.00,,\n"
	r := perfRecord{Scope: "whole command", Events: map[string]perfEvent{"instructions:u": {10, 1000, 100, "10,,instructions:u,1000,100.00,,"}, "cycles:u": {5, 1000, 50, "5,,cycles:u,1000,50.00,,"}}}
	events := []string{"instructions:u", "cycles:u"}
	if e := checkPerf([]byte(raw), &r, events); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(raw, "10,", "<not counted>,", 1), raw + raw, strings.Split(raw, "5,,")[0]} {
		if e := checkPerf([]byte(bad), &r, events); e == nil {
			t.Fatal("invalid counter evidence accepted")
		}
	}
	e := r.Events["cycles:u"]
	e.Count = 100
	r.Events["cycles:u"] = e
	if err := checkPerf([]byte(raw), &r, events); err == nil {
		t.Fatal("counter mismatch accepted")
	}
}
