package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const fixture = `package fixture
import "testing"
func setup(tb testing.TB) []string { tb.Helper(); return []string{"first", "second"} }
func benchAll(b *testing.B) {
    run := func(name string) {
        b.Run(name, func(b *testing.B) { panic("leaf body executed") })
    }
    for _, name := range setup(b) { run(name) }
}
func namedLeaf(b *testing.B) { for b.Loop() { panic("named leaf body executed") } }
func BenchmarkDelegated(b *testing.B) { benchAll(b) }
func BenchmarkNested(b *testing.B) {
    b.Run("parent", func(b *testing.B) { b.Run("named", namedLeaf) })
}
func BenchmarkPlain(b *testing.B) { panic("plain leaf body executed") }
func BenchmarkParallel(b *testing.B) {
    b.RunParallel(func(pb *testing.PB){ for pb.Next(){ b.Fatal("parallel body executed") } })
}
`

// Every synthetic leaf panics if the guard is missing. No uninstrumented
// benchmark executable is ever run, even by these integration tests.
func discoverFixture(t *testing.T, src string) ([]string, *instrumented) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fixture_test.go")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module inventoryfixture\n\ngo 1.26\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	inst, err := instrument(map[string][]byte{path: []byte(src)}, "root")
	if err != nil {
		t.Fatal(err)
	}
	// Keep overlay copies outside the package so they cannot become ordinary
	// source files during the compile.
	overlayDir := t.TempDir()
	overlayFile := filepath.Join(overlayDir, "fixture_test.go")
	if err = os.WriteFile(overlayFile, inst.Files[path], 0644); err != nil {
		t.Fatal(err)
	}
	overlayJSON := filepath.Join(overlayDir, "overlay.json")
	if err = writeJSON(overlayJSON, struct{ Replace map[string]string }{map[string]string{path: overlayFile}}); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "inventory.test")
	out, err := command(dir, commandEnv(""), 30*time.Second, "go", "test", "-c", "-vet=off", "-overlay", overlayJSON, "-o", binary, ".")
	if err != nil {
		t.Fatalf("instrumented compile: %v\n%s", err, out)
	}
	out, err = command(dir, commandEnv(""), 10*time.Second, binary, "-test.run=^$", "-test.bench=.", "-test.benchtime=1x", "-test.count=1", "-test.cpu=1", "-test.v", "-test.timeout=10s")
	if err != nil {
		t.Fatalf("guarded run: %v\n%s", err, out)
	}
	rows, err := parseOutput(out, inst.Entries)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, out)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, []byte(src)) {
		t.Fatal("instrumentation changed ordinary source")
	}
	return rows, inst
}

func TestGuardedDiscovery(t *testing.T) {
	rows, inst := discoverFixture(t, fixture)
	want := []string{"BenchmarkDelegated/first", "BenchmarkDelegated/second", "BenchmarkNested/parent/named", "BenchmarkParallel", "BenchmarkPlain"}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows=%q want=%q", rows, want)
	}
	leaves, parents := 0, 0
	for _, g := range inst.Guards {
		if g.Mode == "leaf-skip" {
			leaves++
		} else {
			parents++
		}
	}
	if leaves != 4 || parents != 3 {
		t.Fatalf("guard sites: leaves=%d parents=%d", leaves, parents)
	}
}

func TestChildAdditionAndRemoval(t *testing.T) {
	before, _ := discoverFixture(t, fixture)
	after, _ := discoverFixture(t, strings.Replace(fixture, `"first", "second"`, `"first", "third"`, 1))
	err := compareRows(before, after)
	if err == nil || !strings.Contains(err.Error(), `removed=["BenchmarkDelegated/second"]`) || !strings.Contains(err.Error(), `added=["BenchmarkDelegated/third"]`) {
		t.Fatalf("mismatch=%v", err)
	}
	if err = compareRows(after, after); err != nil {
		t.Fatal(err)
	}
}

func TestUnsupportedDelegationFailsBeforeBuild(t *testing.T) {
	cases := map[string]string{
		"unknown helper":             `func BenchmarkX(b *testing.B) { unknown(b) }`,
		"dynamic callback":           `func BenchmarkX(b *testing.B) { var f func(*testing.B); b.Run("child", f) }`,
		"method value":               `func BenchmarkX(b *testing.B) { run := b.Run; run("child", func(b *testing.B){}) }`,
		"alias":                      `func BenchmarkX(b *testing.B) { alias := b; alias.Run("child", func(b *testing.B){}) }`,
		"mixed timing":               `func BenchmarkX(b *testing.B) { b.Run("child", func(b *testing.B){}); for b.Loop() {} }`,
		"timed helper under parent":  `func work(b *testing.B){for i:=0;i<b.N;i++{}}; func BenchmarkX(b *testing.B) { b.Run("child", func(b *testing.B){}); work(b) }`,
		"escaped closure":            `func BenchmarkX(b *testing.B) { async(func(){b.Run("child", func(b *testing.B){})}) }`,
		"reassigned closure":         `func BenchmarkX(b *testing.B) { run:=func(){b.Run("child",func(b *testing.B){})}; run=func(){}; run() }`,
		"callback through parameter": `func delegate(b *testing.B,f func(*testing.B)){f(b)};func BenchmarkX(b *testing.B){delegate(b,func(b *testing.B){b.Run("child",func(b *testing.B){})})}`,
		"custom test main":           `func TestMain(m *testing.M){m.Run()};func BenchmarkX(b *testing.B){}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := instrument(map[string][]byte{"fixture_test.go": []byte("package fixture\nimport \"testing\"\n" + body)}, "root")
			if err == nil {
				t.Fatal("accepted ambiguous benchmark delegation")
			}
		})
	}
}

func TestJSONv2Selection(t *testing.T) {
	for _, row := range []string{"BenchmarkScale/1MB/stdlib-Valid", "BenchmarkSmall/tiny-64B/stdlib-Valid", "BenchmarkJSONv2Native/unmarshal-twitter-struct", "BenchmarkNested/stdlib/child"} {
		if !selectRow("jsonv2", row) {
			t.Fatalf("missing %s", row)
		}
	}
	for _, row := range []string{"BenchmarkSmall/tiny-64B/ours", "BenchmarkOther/notstdlib", "BenchmarkCPPPeer/parse/twitter/ours"} {
		if selectRow("jsonv2", row) {
			t.Fatalf("unexpected %s", row)
		}
	}
	if selectRow("go", "BenchmarkCPPPeer/parse/twitter/ours") {
		t.Fatal("C++ peer included in Go suite")
	}
}

func TestParseOutputRejectsIncompleteDiscovery(t *testing.T) {
	valid := "BenchmarkX\nBenchmarkX/leaf\n    fixture_test.go:1: BENCH_INVENTORY BenchmarkX/leaf\n--- SKIP: BenchmarkX/leaf (0.00s)\nPASS\n"
	if _, err := parseOutput([]byte(valid), []string{"BenchmarkX"}); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"measurement":      valid + "BenchmarkX/leaf 1 42 ns/op\n",
		"unguarded skip":   valid + "--- SKIP: BenchmarkX/missing (0.00s)\n",
		"empty parent":     valid + "BenchmarkX/empty\n",
		"missing skip":     strings.Replace(valid, "--- SKIP: BenchmarkX/leaf (0.00s)\n", "", 1),
		"no PASS":          strings.Replace(valid, "PASS\n", "", 1),
		"duplicate marker": valid + "    f.go:1: BENCH_INVENTORY BenchmarkX/leaf\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseOutput([]byte(data), []string{"BenchmarkX"}); err == nil {
				t.Fatal("accepted incomplete discovery")
			}
		})
	}
	if _, err := parseOutput([]byte(valid), []string{"BenchmarkX", "BenchmarkMissing"}); err == nil {
		t.Fatal("accepted missing entry")
	}
}

func TestRefreshRequiresExplicitManifest(t *testing.T) {
	if err := run(options{suite: "root", write: true}); err == nil {
		t.Fatal("implicit refresh accepted")
	}
}

func TestVerifyEmittedGuards(t *testing.T) {
	valid := []byte(`package p; import "testing"; func BenchmarkX(b *testing.B){b.Skip("BENCH_INVENTORY "+b.Name());panic("body")}`)
	if err := verifyGuards("x_test.go", valid, 1, map[int]guardSpec{0: {"b", false}}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{
		bytes.Replace(valid, []byte("b.Skip"), []byte("b.Log"), 1),
		bytes.Replace(valid, []byte("BENCH_INVENTORY "), []byte("wrong marker "), 1),
		bytes.Replace(valid, []byte(`{b.Skip`), []byte(`{panic("unguarded");b.Skip`), 1),
	} {
		if err := verifyGuards("x_test.go", invalid, 1, map[int]guardSpec{0: {"b", false}}); err == nil {
			t.Fatal("unverified emitted source accepted")
		}
	}
}

func TestCrossFileHelperAndTestingAlias(t *testing.T) {
	files := map[string][]byte{
		"entry_test.go":  []byte(`package p;import "testing";func BenchmarkX(b *testing.B){delegate(b)}`),
		"helper_test.go": []byte(`package p;import t "testing";func delegate(b *t.B){b.Run("child",func(b *t.B){panic("body")})}`),
	}
	inst, err := instrument(files, "root")
	if err != nil {
		t.Fatal(err)
	}
	if len(inst.Guards) != 2 || len(inst.Files) != 2 {
		t.Fatalf("incomplete cross-file guards: %+v", inst.Guards)
	}
}

func TestActiveSourceSetAdditionFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module inventoryfixture\n\ngo 1.26\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package p\n"), 0644); err != nil {
		t.Fatal(err)
	}
	expected := packageInfo{Dir: dir, GoFiles: []string{"x.go"}}
	if err := unchangedPackage(dir, commandEnv(""), expected); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new_test.go"), []byte("package p\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := unchangedPackage(dir, commandEnv(""), expected); err == nil {
		t.Fatal("new uninstrumented test source was not detected")
	}
}
