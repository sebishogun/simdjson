package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testPlan(t *testing.T) plan {
	t.Helper()
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	j := job{Kind: "go", Name: "BenchmarkFixture/child", Variant: "base", Binary: binary, Cwd: ".", Count: 1, Timeout: "3s", Benchtime: "1x", Env: map[string]string{"GOMAXPROCS": "2"}}
	other := j
	other.Variant = "candidate"
	return plan{Version: 1, Root: ".", Runner: binary, Seed: 123, WaitTimeout: "2s", SampleInterval: "50ms", MaxAttempts: 2, MaxBackgroundCores: .5, SourceIDs: map[string]string{"base": "commit+dirty-hash"}, Groups: []group{{Name: "fixture", Mode: "compare", Jobs: []job{j, other}}}}
}
func writePlan(t *testing.T, p plan) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.json")
	if e := saveJSON(path, p); e != nil {
		t.Fatal(e)
	}
	return path
}
func TestPlanValidationAndResolution(t *testing.T) {
	cases := []struct {
		name string
		edit func(*plan)
		good bool
	}{
		{"comparison", func(*plan) {}, true},
		{"measure singleton", func(p *plan) { p.Groups[0].Mode = "measure"; p.Groups[0].Jobs = p.Groups[0].Jobs[:1] }, true},
		{"default compare", func(p *plan) { p.Groups[0].Mode = "" }, true},
		{"unpaired compare", func(p *plan) { p.Groups[0].Jobs = p.Groups[0].Jobs[:1] }, false},
		{"unbalanced", func(p *plan) { p.Groups[0].Jobs[1].Count = 2 }, false},
		{"bad mode", func(p *plan) { p.Groups[0].Mode = "skip" }, false},
		{"unknown version", func(p *plan) { p.Version = 2 }, false},
		{"unrecorded seed", func(p *plan) { p.Seed = 0 }, false},
		{"no timeout", func(p *plan) { p.Groups[0].Jobs[0].Timeout = "0s" }, false},
		{"no wait cap", func(p *plan) { p.WaitTimeout = "" }, false},
		{"bad sampling interval", func(p *plan) { p.SampleInterval = "1ns" }, false},
		{"unsafe noise threshold", func(p *plan) { p.MaxBackgroundCores = 2 }, false},
		{"unsafe I/O threshold", func(p *plan) { p.MaxIOStallFraction = 2 }, false},
		{"negative I/O threshold", func(p *plan) { p.MaxIOStallFraction = -.1 }, false},
		{"no retry bound", func(p *plan) { p.MaxAttempts = 0 }, false},
		{"duplicate groups", func(p *plan) { p.Groups = append(p.Groups, p.Groups[0]) }, false},
		{"missing executable", func(p *plan) { p.Runner = "nonexistent" }, false},
		{"extra arguments", func(p *plan) { p.Groups[0].Jobs[0].Args = []string{"--foo"} }, false},
		{"bad benchmark", func(p *plan) { p.Groups[0].Jobs[0].Name = "BenchmarkX\nBenchmarkY" }, false},
		{"no GOMAXPROCS", func(p *plan) { p.Groups[0].Jobs[0].Env = nil }, false},
		{"peer needs checksum", func(p *plan) { p.Groups[0].Jobs[0].Name = "BenchmarkCPPPeer/parse/twitter/ours" }, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			p := testPlan(t)
			tt.edit(&p)
			path := writePlan(t, p)
			got, h, e := loadPlan(path)
			if (e == nil) != tt.good {
				t.Fatalf("error = %v, want good %v", e, tt.good)
			}
			if e == nil {
				if got.MaxIOStallFraction != defaultMaxIOStallFraction {
					t.Fatal("I/O policy default not recorded")
				}
				if got.Root != filepath.Dir(path) || got.Groups[0].Jobs[0].Cwd != got.Root || len(h) != 64 {
					t.Fatalf("bad resolved plan: %+v", got)
				}
			}
		})
	}
}
func TestPlanRejectsUnknownAndTrailingJSON(t *testing.T) {
	path := writePlan(t, testPlan(t))
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][]byte{append(append([]byte(nil), data...), []byte("{}")...), bytes.Replace(data, []byte(`"version": 1`), []byte(`"version": 1, "typo": true`), 1)} {
		if e = os.WriteFile(path, bad, 0600); e != nil {
			t.Fatal(e)
		}
		if _, _, e = loadPlan(path); e == nil {
			t.Fatal("accepted malformed plan")
		}
	}
}
func TestSeededOrderPreservesSource(t *testing.T) {
	p := testPlan(t)
	for i := 0; i < 8; i++ {
		g := p.Groups[0]
		g.Name = string(rune('a' + i))
		p.Groups = append(p.Groups, g)
	}
	before, _ := json.Marshal(p)
	a, b := ordered(p), ordered(p)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed changed order")
	}
	after, _ := json.Marshal(p)
	if !bytes.Equal(before, after) {
		t.Fatal("mutated input plan")
	}
	p.Seed++
	if reflect.DeepEqual(a, ordered(p)) {
		t.Fatal("different seeds kept every position")
	}
}
func TestCLIDryRunAndHelp(t *testing.T) {
	path := writePlan(t, testPlan(t))
	var out, errOut bytes.Buffer
	if e := runCLI(context.Background(), []string{"-plan", path, "-dry-run"}, &out, &errOut); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(out.String(), `"command"`) || !strings.Contains(out.String(), `"sha256"`) {
		t.Fatal("dry-run omitted command/artifact identity")
	}
	if !strings.Contains(out.String(), `"originalPlanPath"`) || !strings.Contains(out.String(), path) {
		t.Fatal("original plan path missing from provenance")
	}
	entries, e := os.ReadDir(filepath.Dir(path))
	if e != nil {
		t.Fatal(e)
	}
	if len(entries) != 1 {
		t.Fatal("dry-run created output")
	}
	if e = runCLI(context.Background(), []string{"-help"}, &out, &errOut); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(errOut.String(), "only owned children") {
		t.Fatal("missing cleanup help")
	}
	if e = runCLI(context.Background(), []string{"-plan", path, "-unknown"}, &out, &errOut); e == nil {
		t.Fatal("unknown CLI flag accepted")
	}
}
func TestOutputNeverOverwrites(t *testing.T) {
	root := t.TempDir()
	path, e := makeOutput(root, "evidence", 1)
	if e != nil {
		t.Fatal(e)
	}
	if !filepath.IsAbs(path) {
		t.Fatal("output not resolved")
	}
	if _, e = makeOutput(root, "evidence", 1); e == nil {
		t.Fatal("overwrote existing evidence")
	}
}
