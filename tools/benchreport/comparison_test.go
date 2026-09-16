package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixtureComparisonSession builds a complete comparison-policy session:
// one comparison-level quiet proof and monitor span, jobs with only per-job
// telemetry (no per-job wait file). All timings are invented fixture data.
func fixtureComparisonSession(t *testing.T) string {
	return fixtureComparisonAttempts(t, 1)
}

// fixtureComparisonAttempts builds a comparison-policy session where every
// earlier attempt is discarded. A discarded attempt carries a monitor
// observation gap larger than the reporter's window bound to model scheduler
// starvation while the host was busy; it must not refuse the session.
func fixtureComparisonAttempts(t *testing.T, attempts int) string {
	t.Helper()
	root := t.TempDir()
	goJob := job{Kind: "go", Name: "BenchmarkFixture/child", Variant: "base", Binary: "/binary", Cwd: "/source", Timeout: "3s", Count: 1, Benchtime: "1x"}
	jobs := []json.RawMessage{}
	for _, variant := range []string{"base", "candidate", "base", "candidate"} {
		j := goJob
		j.Variant = variant
		jobs = append(jobs, jsonBytes(t, j))
	}
	p := plan{Version: 1, Root: "/source", Runner: "/binary", WaitTimeout: "20m", SampleInterval: "1s", Seed: 123, MaxAttempts: 2, MaxBackgroundCores: .5, MaxIOStallFraction: .05, Groups: []group{{Name: "fixture", Mode: "compare", Jobs: jobs}}}
	original := fixtureOriginal(t, p)
	prov := provenance{QuietPolicy: comparisonQuietPolicy, MonitoringPolicy: "full-interval-through-exit-v1", Version: 1, PlanSHA256: hash(original), OriginalPlanPath: "/source/plan.json", Plan: p, Artifacts: map[string]artifact{"/binary": {SHA256: strings.Repeat("0", 64), Bytes: 1}}}
	write(t, root, "plan-original.json", original)
	writeJSON(t, root, "provenance.json", prov)

	base := time.Unix(1000, 0).UTC()
	gov := map[string]string{"policy0": "performance"}
	affinity := "0-1"
	cleanIO := map[string]any{"someFraction": .01, "fullFraction": 0, "ownedBlocked": false}
	for n := 1; n <= attempts; n++ {
		discarded := n < attempts
		start := base.Add(time.Duration(n-1) * time.Hour)
		mid := start.Add(8 * time.Second)
		end := start.Add(16 * time.Second)
		if discarded {
			mid = start.Add(50 * time.Second)
			end = start.Add(58 * time.Second)
		}
		monitorStart := host{UTC: start, Affinity: affinity, Governor: gov}
		monitorMid := host{UTC: mid, Affinity: affinity, Governor: gov}
		monitorEnd := host{UTC: end, Affinity: affinity, Governor: gov}
		folder := fmt.Sprintf("group-0000-attempt-%02d", n)
		record := comparisonRecord{
			Policy:    comparisonQuietPolicy,
			WaitFile:  filepath.Join(root, folder+"-monitor", "wait.jsonl"),
			TraceFile: filepath.Join(root, folder+"-monitor", "telemetry.jsonl"),
			Start:     &monitorStart, End: &monitorEnd, Finished: monitorEnd.UTC.Add(time.Second), TelemetrySamples: 2, IOObservedIntervals: 2,
		}
		a := attempt{Group: "fixture", Mode: "compare", Attempt: n, Status: "accepted", ExpectedJobs: len(jobs), Monitoring: &record}
		if discarded {
			a.Status = "discarded"
			record.Noise = []string{"sampled comparison external CPU exceeded limit"}
			record.PeakBackground = .9
		}
		write(t, root, filepath.Join(folder+"-monitor", "wait.jsonl"), []byte(fmt.Sprintf("{\"utc\":%q,\"load\":[0.5,1,2]}\n", start.Add(-2*time.Second).Format(time.RFC3339))))
		var trace bytes.Buffer
		for _, row := range []map[string]any{
			{"windowStarted": monitorStart.UTC, "host": monitorMid, "backgroundCores": 0, "ioStall": cleanIO},
			{"windowStarted": monitorMid.UTC, "host": monitorEnd, "backgroundCores": 0, "ioStall": cleanIO},
		} {
			line, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			trace.Write(line)
			trace.WriteByte('\n')
		}
		write(t, root, filepath.Join(folder+"-monitor", "telemetry.jsonl"), trace.Bytes())

		for ji, rawJob := range jobs {
			var j job
			if e := decode(rawJob, &j); e != nil {
				t.Fatal(e)
			}
			jobFolder := fmt.Sprintf("%s-job-%03d", folder, ji)
			jobStart := start.Add(time.Second + time.Duration(ji)*2*time.Second)
			finished := jobStart.Add(30 * time.Millisecond)
			exit := host{UTC: jobStart.Add(31 * time.Millisecond), Affinity: affinity, Governor: gov}
			jobEnd := host{UTC: jobStart.Add(1200 * time.Millisecond), Affinity: affinity, Governor: gov}
			monitoringFinished := jobStart.Add(1201 * time.Millisecond)
			code := 0
			r := jobRecord{Job: rawJob, Valid: true, ExitCode: &code, Start: &host{UTC: jobStart, Affinity: affinity, Governor: gov}, End: &jobEnd, Exit: &exit, Finished: finished, MonitoringFinished: monitoringFinished, PostExitMonitorNs: monitoringFinished.Sub(finished).Nanoseconds(), TelemetrySamples: 1, IOObservedIntervals: 0, IOUnavailableIntervals: 1}
			line, e := json.Marshal(map[string]any{"windowStarted": jobStart, "postExit": true, "host": jobEnd, "backgroundCores": 0, "ioUnavailable": true})
			if e != nil {
				t.Fatal(e)
			}
			write(t, root, filepath.Join(jobFolder, "telemetry.jsonl"), append(line, '\n'))
			s := goSample{Iterations: 1, Ns: 100 + float64(ji), Mbps: ptr(20), Bytes: ptr(8), Allocs: ptr(1), Raw: fmt.Sprintf("%s-2 1 %g ns/op 20 MB/s 8 B/op 1 allocs/op", j.Name, 100+float64(ji))}
			result := map[string]any{"requestedSamples": 1, "benchtime": "1x", "requireComplete": true, "benches": []any{map[string]any{"name": j.Name, "exitCode": 0, "nsMin": 100 + float64(ji), "mbps": 20, "samples": []goSample{s}}}}
			r.ResultFile = filepath.Join(root, jobFolder, "result.json")
			writeJSON(t, root, filepath.Join(jobFolder, "result.json"), result)
			jobPath := filepath.Join(jobFolder, "job.json")
			a.Jobs = append(a.Jobs, jobPath)
			writeJSON(t, root, jobPath, r)
		}
		writeJSON(t, root, folder+".json", a)
	}
	s := summary{Version: 1, Status: "complete", ExpectedGroups: 1, CompletedGroups: 1, AcceptedGroups: 1}
	if attempts > 1 {
		s.DiscardedAttempts = attempts - 1
	}
	writeJSON(t, root, "summary.json", s)
	return root
}

func mutateAttempt(t *testing.T, root string, fn func(*attempt)) {
	t.Helper()
	var a attempt
	readJSON(t, root, "group-0000-attempt-01.json", &a)
	fn(&a)
	writeJSON(t, root, "group-0000-attempt-01.json", a)
}

func mutateComparisonTrace(t *testing.T, root string, fn func([]map[string]any) []map[string]any) {
	t.Helper()
	path := "group-0000-attempt-01-monitor/telemetry.jsonl"
	data, e := os.ReadFile(filepath.Join(root, path))
	if e != nil {
		t.Fatal(e)
	}
	rows := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row map[string]any
		if e := decode([]byte(line), &row); e != nil {
			t.Fatal(e)
		}
		rows = append(rows, row)
	}
	rows = fn(rows)
	var out bytes.Buffer
	for _, row := range rows {
		line, e := json.Marshal(row)
		if e != nil {
			t.Fatal(e)
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	write(t, root, path, out.Bytes())
}

// shiftJobWindows moves a job record and its per-job telemetry together, so
// the job stays internally consistent and only the comparison span can catch
// the displacement.
func shiftJobWindows(t *testing.T, root, folder string, shift time.Duration) {
	t.Helper()
	path := "group-0000-attempt-01-job-" + folder + "/job.json"
	var rec jobRecord
	readJSON(t, root, path, &rec)
	for _, v := range []*host{rec.Start, rec.End, rec.Exit} {
		v.UTC = v.UTC.Add(shift)
	}
	rec.Finished = rec.Finished.Add(shift)
	rec.MonitoringFinished = rec.MonitoringFinished.Add(shift)
	writeJSON(t, root, path, rec)

	telemetry := "group-0000-attempt-01-job-" + folder + "/telemetry.jsonl"
	data, e := os.ReadFile(filepath.Join(root, telemetry))
	if e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row map[string]any
		if e := decode([]byte(line), &row); e != nil {
			t.Fatal(e)
		}
		for _, key := range []string{"windowStarted"} {
			ts, e := time.Parse(time.RFC3339Nano, row[key].(string))
			if e != nil {
				t.Fatal(e)
			}
			row[key] = ts.Add(shift).Format(time.RFC3339Nano)
		}
		hostRow := row["host"].(map[string]any)
		ts, e := time.Parse(time.RFC3339Nano, hostRow["utc"].(string))
		if e != nil {
			t.Fatal(e)
		}
		hostRow["utc"] = ts.Add(shift).Format(time.RFC3339Nano)
		line, e := json.Marshal(row)
		if e != nil {
			t.Fatal(e)
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	write(t, root, telemetry, out.Bytes())
}

func TestComparisonSessionCertifiesWithMonitorEvidence(t *testing.T) {
	root := fixtureComparisonSession(t)
	r, e := buildReport(root)
	if e != nil || !r.Complete || r.QuietPolicy != comparisonQuietPolicy {
		t.Fatalf("comparison session rejected: %+v %v", r.Problems, e)
	}
	var text bytes.Buffer
	renderMarkdown(&text, r)
	if !strings.Contains(text.String(), "comparison-level") {
		t.Fatal("comparison quiet proof not disclosed")
	}
}

func TestDiscardedAttemptMonitorGapDoesNotUncertify(t *testing.T) {
	root := fixtureComparisonAttempts(t, 2)
	r, e := buildReport(root)
	if e != nil || !r.Complete || len(r.Excluded) != 1 || r.Excluded[0].Status != "discarded" {
		t.Fatalf("discarded attempt with a monitor gap blocked certification: %+v %v", r.Problems, e)
	}
}

func TestOwnedStallWithTaskEvidenceAccepted(t *testing.T) {
	root := fixtureComparisonSession(t)
	mutateComparisonTrace(t, root, func(rows []map[string]any) []map[string]any {
		rows[0]["ioStall"] = map[string]any{"someFraction": .09, "fullFraction": .01, "ownedBlocked": true}
		rows[0]["ownedBlockedTasks"] = []any{map[string]any{"pid": 11, "tid": 11, "name": "benchmark worker"}}
		return rows
	})
	job := "group-0000-attempt-01-job-000"
	path := job + "/job.json"
	var rec jobRecord
	readJSON(t, root, path, &rec)
	rec.IOObservedIntervals, rec.IOUnavailableIntervals = 1, 0
	writeJSON(t, root, path, rec)
	tpath := job + "/telemetry.jsonl"
	var row map[string]any
	readJSON(t, root, tpath, &row)
	delete(row, "ioUnavailable")
	row["ioStall"] = map[string]any{"someFraction": .09, "fullFraction": .01, "ownedBlocked": true}
	row["ownedBlockedTasks"] = []any{map[string]any{"pid": 11, "tid": 11, "name": "benchmark worker"}}
	line, e := json.Marshal(row)
	if e != nil {
		t.Fatal(e)
	}
	write(t, root, tpath, append(line, '\n'))
	r, e := buildReport(root)
	if e != nil || !r.Complete {
		t.Fatalf("owned stall with task evidence rejected: %+v %v", r.Problems, e)
	}
}

// The 0.5-core limit applies to whole-attempt means. A single busy window
// from the desktop or the tool driving the run is recorded and disclosed, and
// must not discard an otherwise quiet comparison.
func TestSingleWindowCPUBurstDisclosedNotFatal(t *testing.T) {
	root := fixtureComparisonSession(t)
	mutateComparisonTrace(t, root, func(rows []map[string]any) []map[string]any {
		rows[1]["backgroundCores"] = .9
		return rows
	})
	mutateAttempt(t, root, func(a *attempt) { a.Monitoring.PeakBackground = .9 })
	path := "group-0000-attempt-01-job-000/job.json"
	var rec jobRecord
	readJSON(t, root, path, &rec)
	rec.PeakBackground = .9
	writeJSON(t, root, path, rec)
	r, e := buildReport(root)
	if e != nil || !r.Complete {
		t.Fatalf("single-window burst rejected: %+v %v", r.Problems, e)
	}
	if r.PeakBackgroundCores != .9 || r.MeanBackgroundCores != 0 || r.MaxBackgroundCores != .5 {
		t.Fatalf("burst not disclosed: peak=%g mean=%g limit=%g", r.PeakBackgroundCores, r.MeanBackgroundCores, r.MaxBackgroundCores)
	}
	var text bytes.Buffer
	renderMarkdown(&text, r)
	if !strings.Contains(text.String(), "largest single-window peak") {
		t.Fatal("markdown does not disclose recorded peaks")
	}
}

func TestComparisonEvidenceCorruptionRejected(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*testing.T, string)
	}{
		{"missing monitor record", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring = nil })
		}},
		{"wrong monitor policy", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.Policy = "per-job-v1" })
		}},
		{"monitor failure", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.Error = "observation failed" })
		}},
		{"monitor noise", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.Noise = []string{"external CPU"} })
		}},
		{"missing quiet wait", func(t *testing.T, r string) {
			os.Remove(filepath.Join(r, "group-0000-attempt-01-monitor", "wait.jsonl"))
		}},
		{"busy quiet wait", func(t *testing.T, r string) {
			write(t, r, "group-0000-attempt-01-monitor/wait.jsonl", []byte("{\"utc\":\"1970-01-01T00:16:38Z\",\"load\":[1,1,2]}\n"))
		}},
		{"quiet wait after start", func(t *testing.T, r string) {
			write(t, r, "group-0000-attempt-01-monitor/wait.jsonl", []byte("{\"utc\":\"1970-01-01T00:16:41Z\",\"load\":[0.5,1,2]}\n"))
		}},
		{"monitor telemetry external waiter", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[0]["externalIOWaiters"] = []any{map[string]any{"pid": 5, "name": "foreign"}}
				return rows
			})
		}},
		{"monitor telemetry I/O", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[0]["ioStall"] = map[string]any{"someFraction": .08, "fullFraction": 0, "ownedBlocked": false}
				return rows
			})
		}},
		{"monitor telemetry gap", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[1]["windowStarted"] = "1970-01-01T00:16:43Z"
				return rows
			})
		}},
		{"monitor telemetry missing row", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any { return rows[:1] })
		}},
		{"monitor telemetry affinity change", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[1]["host"].(map[string]any)["affinity"] = "0-3"
				return rows
			})
		}},
		{"monitor mean CPU", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.MeanBackground = .9 })
		}},
		{"monitor record I/O peak", func(t *testing.T, r string) {
			v := .08
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.PeakUnexplainedIO = &v })
		}},
		{"job starts before monitor", func(t *testing.T, r string) { shiftJobWindows(t, r, "000", -2*time.Second) }},
		{"job ends after monitor", func(t *testing.T, r string) { shiftJobWindows(t, r, "003", 8*time.Second) }},
		{"job telemetry without I/O evidence", func(t *testing.T, r string) {
			path := "group-0000-attempt-01-job-000/telemetry.jsonl"
			var row map[string]any
			readJSON(t, r, path, &row)
			delete(row, "ioUnavailable")
			line, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			write(t, r, path, append(line, '\n'))
		}},
		{"job I/O counter mismatch", func(t *testing.T, r string) {
			path := "group-0000-attempt-01-job-000/job.json"
			var rec jobRecord
			readJSON(t, r, path, &rec)
			rec.IOObservedIntervals = 1
			writeJSON(t, r, path, rec)
		}},
		{"collapsed job window", func(t *testing.T, r string) {
			path := "group-0000-attempt-01-job-000/job.json"
			var rec jobRecord
			readJSON(t, r, path, &rec)
			rec.End.UTC = rec.Start.UTC.Add(14 * time.Second)
			rec.MonitoringFinished = rec.End.UTC.Add(time.Millisecond)
			rec.PostExitMonitorNs = rec.MonitoringFinished.Sub(rec.Finished).Nanoseconds()
			writeJSON(t, r, path, rec)
			tpath := "group-0000-attempt-01-job-000/telemetry.jsonl"
			var row map[string]any
			readJSON(t, r, tpath, &row)
			row["host"].(map[string]any)["utc"] = rec.End.UTC.Format(time.RFC3339Nano)
			line, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			write(t, r, tpath, append(line, '\n'))
		}},
		{"monitor row without I/O evidence", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				delete(rows[0], "ioStall")
				return rows
			})
		}},
		{"owned stall without task evidence", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[0]["ioStall"] = map[string]any{"someFraction": .04, "fullFraction": 0, "ownedBlocked": true}
				return rows
			})
		}},
		{"comparison I/O counter mismatch", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) { a.Monitoring.IOObservedIntervals = 1 })
		}},
		{"collapsed monitor window", func(t *testing.T, r string) {
			mutateComparisonTrace(t, r, func(rows []map[string]any) []map[string]any {
				rows[0]["host"] = rows[1]["host"]
				return rows[:1]
			})
			mutateAttempt(t, r, func(a *attempt) {
				a.Monitoring.TelemetrySamples = 1
				a.Monitoring.IOObservedIntervals = 1
			})
		}},
		{"stale quiet proof", func(t *testing.T, r string) {
			write(t, r, "group-0000-attempt-01-monitor/wait.jsonl", []byte("{\"utc\":\"1970-01-01T00:00:00Z\",\"load\":[0.5,1,2]}\n"))
		}},
		{"monitor path points elsewhere", func(t *testing.T, r string) {
			mutateAttempt(t, r, func(a *attempt) {
				a.Monitoring.TraceFile = strings.Replace(a.Monitoring.TraceFile, "attempt-01-monitor", "attempt-02-monitor", 1)
			})
		}},
		{"unknown quiet policy", func(t *testing.T, r string) {
			var p provenance
			readJSON(t, r, "provenance.json", &p)
			p.QuietPolicy = "something-else"
			writeJSON(t, r, "provenance.json", p)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureComparisonSession(t)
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

// Relabeling legacy per-job evidence as comparison policy must fail: there is
// no comparison monitor record for any attempt.
func TestLegacyEvidenceRelabeledAsComparisonRejected(t *testing.T) {
	root := fixtureSession(t, false)
	var prov provenance
	readJSON(t, root, "provenance.json", &prov)
	prov.QuietPolicy = comparisonQuietPolicy
	writeJSON(t, root, "provenance.json", prov)
	r, e := buildReport(root)
	if e == nil && r.Complete {
		t.Fatal("legacy per-job evidence certified as comparison policy")
	}
}

func TestLegacyPerJobQuietPolicyStillCertifies(t *testing.T) {
	root := fixtureSession(t, false)
	r, e := buildReport(root)
	if e != nil || !r.Complete || r.QuietPolicy != "" {
		t.Fatalf("legacy session no longer certified: %+v %v", r.Problems, e)
	}
	var prov provenance
	readJSON(t, root, "provenance.json", &prov)
	if prov.QuietPolicy != "" {
		t.Fatal("legacy fixture unexpectedly declares a quiet policy")
	}
}
