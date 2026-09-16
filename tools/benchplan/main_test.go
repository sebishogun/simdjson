package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A newly added or removed top-level benchmark must update the repeatable
// inventories. Dynamic child names are checked by benchsession when executed.
func TestInventoriesCoverBenchmarkFamilies(t *testing.T) {
	for _, suite := range []string{"root", "generated", "go"} {
		t.Run(suite, func(t *testing.T) {
			root := filepath.Join("..", "..")
			rows, err := readManifest(filepath.Join(root, "testdata", "bench", suite+"-manifest.txt"))
			if err != nil {
				t.Fatal(err)
			}
			parents := map[string]bool{}
			for _, row := range rows {
				name, _, _ := strings.Cut(row, "/")
				parents[name] = true
			}
			dir := root
			if suite == "go" {
				dir = filepath.Join(root, "bench")
			}
			if suite == "generated" {
				dir = filepath.Join(root, "internal", "gentest")
			}
			files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
			if err != nil {
				t.Fatal(err)
			}
			declared := map[string]bool{}
			for _, path := range files {
				f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
				if err != nil {
					t.Fatal(err)
				}
				for _, decl := range f.Decls {
					fn, ok := decl.(*ast.FuncDecl)
					if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Benchmark") {
						continue
					}
					name := fn.Name.Name
					if suite == "go" && (name == "BenchmarkCPPPeer" || name == "BenchmarkJSONv2Native") {
						continue
					}
					declared[name] = true
					if !parents[name] {
						t.Errorf("%s missing from %s inventory", name, suite)
					}
				}
			}
			for name := range parents {
				if !declared[name] {
					t.Errorf("stale inventory family %s", name)
				}
			}
		})
	}
}

func TestIndependentSamplesAndColdStart(t *testing.T) {
	o := options{suite: "go", samples: 8, cpus: 4, binary: "candidate", baselineBinary: "baseline", baselineCwd: "baseline-dir", baselineID: "v0.7.0", timeout: "5m", benchtime: "250ms"}
	for _, name := range []string{"BenchmarkMarshal/ours", "BenchmarkColdStart/ours"} {
		g := goGroup(o, name)
		if g.Mode != "compare" || len(g.Jobs) != 16 {
			t.Fatalf("incomplete comparison: %+v", g)
		}
		counts := map[string]int{}
		for _, j := range g.Jobs {
			if j.Count != 1 || j.Name != name || j.Env["GOMAXPROCS"] != "4" {
				t.Fatalf("not an independent, matched sample: %+v", j)
			}
			if strings.Contains(name, "Cold") && j.Benchtime != "1x" {
				t.Fatal("cold start would reuse compiled types")
			}
			counts[j.Variant]++
		}
		if counts["candidate"] != 8 || counts["baseline"] != 8 {
			t.Fatal(counts)
		}
	}
}

func TestManifestFailsClosed(t *testing.T) {
	for _, data := range []string{"", "# empty\n", "BenchmarkA\nBenchmarkA\n", "BenchmarkA injected flag\n", "not-a-benchmark\n"} {
		path := filepath.Join(t.TempDir(), "manifest.txt")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readManifest(path); err == nil {
			t.Fatalf("accepted %q", data)
		}
	}
}

func TestReferencesRequireIndependentValues(t *testing.T) {
	valid := `{"name":"twitter","bytes":631515,"nodes":13914,"kind":6,"checksum":"f3bb03553e411b4d","lookup":100}`
	output := []byte("=== RUN   TestCPPPeerReference\n    x_test.go:12: CPP_PEER_EXPECT " + valid + "\nPASS\n")
	refs, err := parseReferences(output)
	if err != nil || len(refs) != 1 || refs[0].Kind != 6 || refs[0].Lookup == nil || *refs[0].Lookup != 100 {
		t.Fatalf("%+v %v", refs, err)
	}
	for _, bad := range []string{
		"PASS\n",
		string(output) + string(output),
		strings.Replace(string(output), `"kind":6,`, "", 1),
		strings.Replace(string(output), "f3bb03553e411b4d", "zzzz03553e411b4d", 1),
		strings.Replace(string(output), `"nodes":13914`, `"nodes":0`, 1),
	} {
		if _, err := parseReferences([]byte(bad)); err == nil {
			t.Fatalf("accepted bad reference %q", bad)
		}
	}
}

func TestPrepareDoesNotExecuteMeasurements(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manifest := filepath.Join(dir, "rows.txt")
	out := filepath.Join(dir, "plan.json")
	if err = os.WriteFile(manifest, []byte("BenchmarkGateParse/twitter\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// These bytes can be hashed but cannot execute. Preparation must not run
	// a timing job; benchsession checks executable permissions before a session.
	binary := filepath.Join(dir, "test-binary")
	if err = os.WriteFile(binary, []byte("fixture, not executable\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := options{root: root, suite: "root", out: out, manifest: manifest, binary: binary, runner: binary, samples: 8, cpus: 2, seed: 1, filter: ".*", timeout: "1m", benchtime: "250ms"}
	if err = run(o); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var p plan
	if err = json.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Groups) != 1 || len(p.Groups[0].Jobs) != 8 || p.SourceIDs["candidate"] == "" {
		t.Fatalf("incomplete plan: %+v", p)
	}
	if resolve(filepath.Dir(out), p.Root) != root {
		t.Fatal("root resolved relative to wrong directory")
	}
	if p.ExpectedArtifacts[binary] == "" || len(p.Groups[0].Jobs[0].Inputs) == 0 {
		t.Fatal("prepared binaries/inputs are not pinned")
	}
	o.filter = "not-present"
	if err = run(o); err == nil {
		t.Fatal("empty selection was accepted")
	}
	for _, work := range []string{root, filepath.Dir(root)} {
		o.work = work
		if err = run(o); err == nil || !strings.Contains(err.Error(), "ancestor") {
			t.Fatalf("accepted source-erasing work directory %q: %v", work, err)
		}
	}
}
