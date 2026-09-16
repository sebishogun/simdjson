package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixtureFullWindows(t *testing.T) string {
	t.Helper()
	root := fixtureSession(t, false)
	var prov provenance
	readJSON(t, root, "provenance.json", &prov)
	prov.MonitoringPolicy = "full-interval-through-exit-v1"
	writeJSON(t, root, "provenance.json", prov)
	paths, e := filepath.Glob(filepath.Join(root, "group-*-job-*", "job.json"))
	if e != nil {
		t.Fatal(e)
	}
	for _, path := range paths {
		rel, e := filepath.Rel(root, path)
		if e != nil {
			t.Fatal(e)
		}
		var r jobRecord
		readJSON(t, root, rel, &r)
		r.Finished = r.Start.UTC.Add(30 * time.Millisecond)
		exit := *r.Start
		exit.UTC = r.Finished.Add(time.Millisecond)
		r.Exit = &exit
		r.MonitoringFinished = r.End.UTC.Add(time.Millisecond)
		r.PostExitMonitorNs = r.MonitoringFinished.Sub(r.Finished).Nanoseconds()
		writeJSON(t, root, rel, r)
		line, e := json.Marshal(map[string]any{"host": r.End, "windowStarted": r.Start.UTC, "postExit": true, "backgroundCores": 0, "ioUnavailable": true})
		if e != nil {
			t.Fatal(e)
		}
		write(t, root, filepath.Join(filepath.Dir(rel), "telemetry.jsonl"), append(line, '\n'))
	}
	return root
}

func TestFullMonitoringWindowMetadataIsVerifiedAndDisclosed(t *testing.T) {
	root := fixtureFullWindows(t)
	r, e := buildReport(root)
	if e != nil || !r.Complete || r.MonitoringPolicy != "full-interval-through-exit-v1" {
		t.Fatalf("new monitoring policy: %+v %v", r, e)
	}
	s := r.Groups[0].Variants[0].Samples[0]
	if s.Monitoring == nil || s.Monitoring.PostExitMonitorNs <= 0 || !s.Monitoring.MonitoringFinished.After(s.Monitoring.Finished) {
		t.Fatal("process/monitoring bounds omitted")
	}
	var text bytes.Buffer
	renderMarkdown(&text, r)
	if !strings.Contains(text.String(), "post-exit extension") {
		t.Fatal("conservative monitoring extension not disclosed")
	}
	for _, tc := range []struct {
		name string
		edit func(*testing.T, string)
	}{
		{"missing exit", func(t *testing.T, root string) { mutateJob(t, root, func(r *jobRecord) { r.Exit = nil }) }},
		{"wrong extension", func(t *testing.T, root string) { mutateJob(t, root, func(r *jobRecord) { r.PostExitMonitorNs = 1 }) }},
		{"wrong window start", func(t *testing.T, root string) {
			path := "group-0000-attempt-01-job-000/telemetry.jsonl"
			var row map[string]any
			readJSON(t, root, path, &row)
			row["windowStarted"] = "1970-01-01T00:00:10.001Z"
			data, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			write(t, root, path, data)
		}},
		{"missing post-exit marker", func(t *testing.T, root string) {
			path := "group-0000-attempt-01-job-000/telemetry.jsonl"
			var row map[string]any
			readJSON(t, root, path, &row)
			delete(row, "postExit")
			data, e := json.Marshal(row)
			if e != nil {
				t.Fatal(e)
			}
			write(t, root, path, data)
		}},
		{"short window", func(t *testing.T, root string) {
			mutateJob(t, root, func(r *jobRecord) {
				r.End.UTC = r.Start.UTC.Add(34 * time.Millisecond)
				r.MonitoringFinished = r.End.UTC.Add(time.Millisecond)
				r.PostExitMonitorNs = r.MonitoringFinished.Sub(r.Finished).Nanoseconds()
				data, e := json.Marshal(map[string]any{"host": r.End, "windowStarted": r.Start.UTC, "postExit": true, "backgroundCores": 0})
				if e != nil {
					t.Fatal(e)
				}
				write(t, root, "group-0000-attempt-01-job-000/telemetry.jsonl", data)
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureFullWindows(t)
			tc.edit(t, root)
			r, e := buildReport(root)
			if e == nil && r.Complete {
				t.Fatal("inconsistent full-window evidence certified")
			}
		})
	}
}

func TestKnownPartialIOStillRejectsAcceptedContamination(t *testing.T) {
	for _, tc := range []struct {
		name        string
		fraction    float64
		unavailable bool
		good        bool
	}{
		{"known material stall", .08, true, false}, {"known small lower bound", .04, true, true}, {"missing coverage mislabeled", .04, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureFullWindows(t)
			var r jobRecord
			readJSON(t, root, "group-0000-attempt-01-job-000/job.json", &r)
			line, e := json.Marshal(map[string]any{"host": r.End, "windowStarted": r.Start.UTC, "postExit": true, "backgroundCores": 0, "ioUnavailable": tc.unavailable, "ioStall": map[string]any{"someFraction": tc.fraction, "fullFraction": 0, "ownedBlocked": false, "lowerBound": true, "observedFrom": r.Start.UTC, "observedThrough": r.Exit.UTC}})
			if e != nil {
				t.Fatal(e)
			}
			write(t, root, "group-0000-attempt-01-job-000/telemetry.jsonl", line)
			got, e := buildReport(root)
			if e != nil || got.Complete != tc.good {
				t.Fatalf("partial I/O acceptance: complete=%v problems=%v err=%v", got.Complete, got.Problems, e)
			}
		})
	}
}
