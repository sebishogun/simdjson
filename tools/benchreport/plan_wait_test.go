package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOriginalPlanBindsExecutedMetadata(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*provenance)
	}{
		{"seed", func(p *provenance) { p.Plan.Seed++ }},
		{"load policy", func(p *provenance) { p.Plan.MaxBackgroundCores = .9 }},
		{"wait cap", func(p *provenance) { p.Plan.WaitTimeout = "1h" }},
		{"source identity", func(p *provenance) { p.Plan.SourceIDs = map[string]string{"base": "other-commit"} }},
		{"original root resolution", func(p *provenance) { p.Plan.Root = "/other-checkout" }},
		{"job count", func(p *provenance) { p.Plan.Groups[0].Jobs = append(p.Plan.Groups[0].Jobs, p.Plan.Groups[0].Jobs...) }},
		{"job option", func(p *provenance) {
			var j job
			json.Unmarshal(p.Plan.Groups[0].Jobs[0], &j)
			j.Timeout = "1h"
			p.Plan.Groups[0].Jobs[0], _ = json.Marshal(j)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureSession(t, false)
			var prov provenance
			readJSON(t, root, "provenance.json", &prov)
			tc.edit(&prov)
			writeJSON(t, root, "provenance.json", prov)
			r, e := buildReport(root)
			if e == nil && r.Complete {
				t.Fatal("changed execution plan certified against original bytes")
			}
			// Even diagnostics must expose the original-plan mismatch.
			if e == nil && !strings.Contains(strings.Join(r.Problems, ";"), "original plan") {
				t.Fatalf("binding error missing: %+v", r.Problems)
			}
		})
	}
}

func TestOriginalPlanPathDefaultsAndArchivedResolution(t *testing.T) {
	const original = `{"version":1,"root":"../checkout","runner":"bin/runner","seed":123,"waitTimeout":"2s","sampleInterval":"50ms","maxAttempts":2,"maxBackgroundCores":0.5,"expectedArtifacts":{"input.json":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},"groups":[{"name":"fixture","jobs":[{"kind":"cpp","name":"parse","variant":"cpp","binary":"bin/peer","cwd":"bench","count":1,"timeout":"3s","args":["--file","input.json"],"inputs":["input.json"],"env":{"SIMDJSON_CPP_PEER_FILE":"input.json","SIMDJSON_CPP_PEER_DIR":"corpus"},"perfEvents":["cycles:u","instructions:u"]}]}]}`
	p, e := normalizedOriginal([]byte(original), "/unavailable-old/plans/session.json", "/old/bin/perf")
	if e != nil {
		t.Fatal(e)
	}
	var j job
	if e = decode(p.Groups[0].Jobs[0], &j); e != nil {
		t.Fatal(e)
	}
	if p.Root != "/unavailable-old/checkout" || p.Runner != "/unavailable-old/checkout/bin/runner" || p.MaxIOStallFraction != .05 || p.Groups[0].Mode != "compare" || p.Perf != "/old/bin/perf" || j.Binary != "/unavailable-old/checkout/bin/peer" || j.Cwd != "/unavailable-old/checkout/bench" || j.Args[1] != "/unavailable-old/checkout/input.json" || j.Inputs[0] != j.Args[1] || j.Env["SIMDJSON_CPP_PEER_DIR"] != "/unavailable-old/checkout/corpus" || strings.Join(j.PerfEvents, ",") != "instructions:u,cycles:u" {
		t.Fatalf("normalization: %+v %+v", p, j)
	}
	if e = bindOriginalPlan([]byte(original), "/unavailable-old/plans/session.json", p); e != nil {
		t.Fatal(e)
	}
	// Absolute identities inside a moved archive remain valid; the old source
	// checkout and plan path are not read during report generation.
	root := fixtureSession(t, false)
	moved := filepath.Join(t.TempDir(), "archive")
	if e = os.Rename(root, moved); e != nil {
		t.Fatal(e)
	}
	r, e := buildReport(moved)
	if e != nil || !r.Complete {
		t.Fatalf("moved archive rejected: %+v %v", r.Problems, e)
	}
}

func TestAcceptedJobRequiresQuietStartEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		remove     bool
	}{
		{"missing", "", true}, {"empty", "", false},
		{"missing load", `{"utc":"1970-01-01T00:00:09Z"}`, false},
		{"short load", `{"utc":"1970-01-01T00:00:09Z","load":[0.5]}`, false},
		{"busy final", `{"utc":"1970-01-01T00:00:09Z","load":[1,0,0]}`, false},
		{"negative load", `{"utc":"1970-01-01T00:00:09Z","load":[0.5,-1,0]}`, false},
		{"nonfinite load", `{"utc":"1970-01-01T00:00:09Z","load":[NaN,0,0]}`, false},
		{"at process start", `{"utc":"1970-01-01T00:00:10Z","load":[0.5,0,0]}`, false},
		{"after process start", `{"utc":"1970-01-01T00:00:11Z","load":[0.5,0,0]}`, false},
		{"backwards time", "{\"utc\":\"1970-01-01T00:00:09Z\",\"load\":[2,0,0]}\n{\"utc\":\"1970-01-01T00:00:08Z\",\"load\":[0.5,0,0]}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixtureSession(t, false)
			path := "group-0000-attempt-01-job-000/wait.jsonl"
			if tc.remove {
				if e := os.Remove(filepath.Join(root, path)); e != nil {
					t.Fatal(e)
				}
			} else {
				write(t, root, path, []byte(tc.data))
			}
			r, e := buildReport(root)
			if e == nil && r.Complete {
				t.Fatal("unproven quiet start certified")
			}
			var out, stderr bytes.Buffer
			if e = runCLI([]string{"-session", root}, &out, &stderr); e == nil || out.Len() != 0 {
				t.Fatal("strict CLI certified unproven quiet start")
			}
		})
	}
	valid := []byte("{\"utc\":\"1970-01-01T00:00:08Z\",\"load\":[2,3,4]}\n{\"utc\":\"1970-01-01T00:00:09Z\",\"load\":[0.9,3,4]}\n")
	if _, e := validateQuietStart(valid, time.Unix(10, 0)); e != nil {
		t.Fatal(e)
	}
}
