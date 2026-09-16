// Command benchinventory discovers actual Go benchmark leaf names without
// executing leaf bodies. It builds a verified source overlay, executes that
// instrumented binary, and fails if its inventory differs from the manifest.
// It never builds or executes an ordinary benchmark binary.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type options struct {
	root, suite, manifest, out string
	write                      bool
}
type packageInfo struct {
	Dir                                          string
	GoFiles, CgoFiles, TestGoFiles, XTestGoFiles []string
}
type audit struct {
	Version       int               `json:"version"`
	Suite         string            `json:"suite"`
	Experiment    string            `json:"goexperiment"`
	SourceSHA256  map[string]string `json:"sourceSHA256"`
	OverlaySHA256 map[string]string `json:"overlaySHA256"`
	Guards        []guard           `json:"guards"`
	Entries       []string          `json:"entries"`
	BuildCommand  []string          `json:"buildCommand"`
	RunCommand    []string          `json:"runCommand"`
	BinarySHA256  string            `json:"binarySHA256,omitempty"`
	LeafCount     int               `json:"leafCount"`
	SelectedCount int               `json:"selectedCount"`
	Status        string            `json:"status"`
}

func main() {
	var o options
	flag.StringVar(&o.root, "root", "..", "repository root")
	flag.StringVar(&o.suite, "suite", "root", "root, generated, go, or jsonv2")
	flag.StringVar(&o.manifest, "manifest", "", "manifest path relative to root; default testdata/bench/SUITE-manifest.txt")
	flag.StringVar(&o.out, "out", "", "artifact directory relative to root; default .bench/inventory/SUITE")
	flag.BoolVar(&o.write, "write", false, "explicitly replace the supplied manifest with discovered leaf names")
	flag.Parse()
	if flag.NArg() != 0 {
		fatal(fmt.Errorf("unexpected positional arguments"))
	}
	if err := run(o); err != nil {
		fatal(err)
	}
}
func fatal(err error) { fmt.Fprintln(os.Stderr, "benchinventory:", err); os.Exit(1) }
func resolve(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}
func sum(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }

func run(o options) error {
	if o.suite != "root" && o.suite != "generated" && o.suite != "go" && o.suite != "jsonv2" {
		return fmt.Errorf("suite must be root, generated, go, or jsonv2")
	}
	if o.write && o.manifest == "" {
		return fmt.Errorf("-write requires an explicit -manifest")
	}
	root, err := filepath.Abs(o.root)
	if err != nil {
		return err
	}
	if o.out == "" {
		o.out = filepath.Join(".bench", "inventory", o.suite)
	}
	if o.manifest == "" {
		o.manifest = filepath.Join("testdata", "bench", o.suite+"-manifest.txt")
	}
	out, manifest := resolve(root, o.out), resolve(root, o.manifest)
	if err = os.MkdirAll(out, 0755); err != nil {
		return err
	}
	// Each invocation gets fresh paths. No prior instrumented or ordinary
	// executable is reused if discovery, verification, or compilation fails.
	session, err := os.MkdirTemp(out, "run-")
	if err != nil {
		return err
	}
	fmt.Printf("inventory artifacts: %s\n", session)
	cwd := root
	if o.suite == "generated" {
		cwd = filepath.Join(root, "internal", "gentest")
	} else if o.suite != "root" {
		cwd = filepath.Join(root, "bench")
	}
	experiment := ""
	if o.suite == "jsonv2" {
		experiment = "jsonv2"
	}
	env := commandEnv(experiment)
	list, err := command(cwd, env, 60*time.Second, "go", "list", "-json", ".")
	if e := os.WriteFile(filepath.Join(session, "list.log"), list, 0644); e != nil {
		return e
	}
	if err != nil {
		return fmt.Errorf("go list failed (see %s): %w", session, err)
	}
	var pkg packageInfo
	if err = json.Unmarshal(list, &pkg); err != nil {
		return err
	}
	if len(pkg.CgoFiles) > 0 {
		return fmt.Errorf("cgo target packages are unsupported")
	}
	files := map[string][]byte{}
	for _, name := range append(append(append([]string{}, pkg.GoFiles...), pkg.TestGoFiles...), pkg.XTestGoFiles...) {
		path := filepath.Join(pkg.Dir, name)
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		files[path] = data
	}
	inst, err := instrument(files, o.suite)
	if err != nil {
		return err
	}
	a := audit{Version: 1, Suite: o.suite, Experiment: experiment, SourceSHA256: map[string]string{}, OverlaySHA256: map[string]string{}, Guards: inst.Guards, Entries: inst.Entries, Status: "instrumented"}
	for path, data := range files {
		a.SourceSHA256[path] = sum(data)
	}
	overlay := struct{ Replace map[string]string }{Replace: map[string]string{}}
	for path, data := range inst.Files {
		dest := filepath.Join(session, "source", filepath.Base(path))
		if err = os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err = os.WriteFile(dest, data, 0644); err != nil {
			return err
		}
		overlay.Replace[path] = dest
		a.OverlaySHA256[dest] = sum(data)
	}
	overlayPath := filepath.Join(session, "overlay.json")
	if err = writeJSON(overlayPath, overlay); err != nil {
		return err
	}
	binary := filepath.Join(session, "inventory.test")
	a.BuildCommand = []string{"go", "test", "-c", "-vet=off", "-overlay", overlayPath, "-o", binary, "."}
	patterns := make([]string, len(inst.Entries))
	for i, name := range inst.Entries {
		patterns[i] = regexp.QuoteMeta(name)
	}
	a.RunCommand = []string{binary, "-test.run=^$", "-test.bench=^(" + strings.Join(patterns, "|") + ")$", "-test.benchtime=1x", "-test.count=1", "-test.v", "-test.timeout=120s"}
	if err = writeJSON(filepath.Join(session, "audit.json"), a); err != nil {
		return err
	}
	build, err := command(cwd, env, 120*time.Second, a.BuildCommand[0], a.BuildCommand[1:]...)
	if e := os.WriteFile(filepath.Join(session, "build.log"), build, 0644); e != nil {
		return e
	}
	if err != nil {
		return fmt.Errorf("instrumented build failed (see %s): %w", session, err)
	}
	if err = unchanged(a.SourceSHA256); err != nil {
		return err
	}
	if err = unchanged(a.OverlaySHA256); err != nil {
		return err
	}
	if err = unchangedPackage(cwd, env, pkg); err != nil {
		return err
	}
	binaryData, err := os.ReadFile(binary)
	if err != nil {
		return err
	}
	a.BinarySHA256 = sum(binaryData)
	output, err := command(cwd, env, 120*time.Second, a.RunCommand[0], a.RunCommand[1:]...)
	if e := os.WriteFile(filepath.Join(session, "discovery.log"), output, 0644); e != nil {
		return e
	}
	if err != nil {
		return fmt.Errorf("guarded discovery failed (see %s): %w", session, err)
	}
	if err = unchanged(a.SourceSHA256); err != nil {
		return err
	}
	if err = unchanged(a.OverlaySHA256); err != nil {
		return err
	}
	if err = unchangedPackage(cwd, env, pkg); err != nil {
		return err
	}
	if err = unchanged(map[string]string{binary: a.BinarySHA256}); err != nil {
		return err
	}
	rows, err := parseOutput(output, inst.Entries)
	if err != nil {
		return err
	}
	a.LeafCount = len(rows)
	selected := make([]string, 0, len(rows))
	for _, row := range rows {
		if selectRow(o.suite, row) {
			selected = append(selected, row)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("no selected inventory leaves")
	}
	a.SelectedCount = len(selected)
	a.Status = "discovered"
	if err = writeRows(filepath.Join(session, "discovered.txt"), selected); err != nil {
		return err
	}
	if err = writeJSON(filepath.Join(session, "audit.json"), a); err != nil {
		return err
	}
	if o.write {
		err = writeRows(manifest, selected)
	} else {
		var expected []string
		expected, err = readRows(manifest)
		if err == nil {
			err = compareRows(expected, selected)
		}
	}
	if err != nil {
		return err
	}
	a.Status = "matched"
	if o.write {
		a.Status = "refreshed"
	}
	if err = writeJSON(filepath.Join(session, "audit.json"), a); err != nil {
		return err
	}
	fmt.Printf("%s: %d leaves %s manifest; every leaf skipped before its body\n", o.suite, len(selected), a.Status)
	return nil
}

func commandEnv(experiment string) []string {
	var env []string
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if key != "GOEXPERIMENT" && key != "GOFLAGS" && key != "GOWORK" {
			env = append(env, v)
		}
	}
	return append(env, "GOEXPERIMENT="+experiment, "GOFLAGS=", "GOWORK=off")
}
func command(cwd string, env []string, timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	data, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return data, ctx.Err()
	}
	return data, err
}
func unchanged(hashes map[string]string) error {
	for path, want := range hashes {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if sum(data) != want {
			return fmt.Errorf("source or overlay changed during inventory: %s", path)
		}
	}
	return nil
}

func unchangedPackage(cwd string, env []string, expected packageInfo) error {
	// Content checks alone miss a new source file added between go list and
	// compilation. Recheck the active file set before any executable can run.
	data, err := command(cwd, env, 60*time.Second, "go", "list", "-json", ".")
	if err != nil {
		return fmt.Errorf("recheck active package files: %w", err)
	}
	var actual packageInfo
	if err = json.Unmarshal(data, &actual); err != nil {
		return err
	}
	want, _ := json.Marshal(expected)
	got, _ := json.Marshal(actual)
	if !bytes.Equal(want, got) {
		return fmt.Errorf("active source file inventory changed during preparation: %s", cwd)
	}
	return nil
}
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}
func writeRows(path string, rows []string) error {
	// Replacement is atomic, including an explicitly requested manifest refresh.
	f, err := os.CreateTemp(filepath.Dir(path), ".inventory-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if _, err = f.WriteString(strings.Join(rows, "\n") + "\n"); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
func readRows(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []string
	seen := map[string]bool{}
	scan := bufio.NewScanner(bytes.NewReader(data))
	for scan.Scan() {
		row := strings.TrimSpace(scan.Text())
		if row == "" || strings.HasPrefix(row, "#") {
			continue
		}
		if !strings.HasPrefix(row, "Benchmark") || len(strings.Fields(row)) != 1 || seen[row] {
			return nil, fmt.Errorf("invalid or duplicate manifest row %q", row)
		}
		rows = append(rows, row)
		seen[row] = true
	}
	if err = scan.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty manifest")
	}
	sort.Strings(rows)
	return rows, nil
}
func compareRows(expected, actual []string) error {
	want, got := map[string]bool{}, map[string]bool{}
	for _, s := range expected {
		want[s] = true
	}
	for _, s := range actual {
		got[s] = true
	}
	var missing, added []string
	for s := range want {
		if !got[s] {
			missing = append(missing, s)
		}
	}
	for s := range got {
		if !want[s] {
			added = append(added, s)
		}
	}
	sort.Strings(missing)
	sort.Strings(added)
	if len(missing)+len(added) > 0 {
		return fmt.Errorf("inventory mismatch: removed=%q added=%q; review changes, then explicitly refresh with -write", missing, added)
	}
	return nil
}

func parseOutput(output []byte, entries []string) ([]string, error) {
	entrySet := map[string]bool{}
	for _, s := range entries {
		entrySet[s] = true
	}
	marked, skipped, started := map[string]bool{}, map[string]bool{}, map[string]bool{}
	passed := false
	scan := bufio.NewScanner(bytes.NewReader(output))
	scan.Buffer(make([]byte, 4096), 4<<20)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if strings.Contains(line, "ns/op") || strings.HasPrefix(line, "--- FAIL:") || strings.HasPrefix(line, "FAIL") {
			return nil, fmt.Errorf("discovery emitted a measurement or failure: %s", line)
		}
		if line == "PASS" {
			passed = true
		}
		if strings.HasPrefix(line, "Benchmark") {
			if len(strings.Fields(line)) != 1 {
				return nil, fmt.Errorf("unexpected benchmark output: %s", line)
			}
			started[line] = true
		}
		if idx := strings.Index(line, leafMarker); idx >= 0 {
			name := line[idx+len(leafMarker):]
			if !entrySet[strings.Split(name, "/")[0]] || len(strings.Fields(name)) != 1 || marked[name] {
				return nil, fmt.Errorf("invalid or duplicate leaf marker %q", name)
			}
			marked[name] = true
		}
		if strings.HasPrefix(line, "--- SKIP: ") {
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "--- SKIP: "), " ")
			if skipped[name] {
				return nil, fmt.Errorf("duplicate skip %s", name)
			}
			skipped[name] = true
		}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if !passed || len(marked) == 0 {
		return nil, fmt.Errorf("missing PASS or inventory markers")
	}
	for name := range skipped {
		if !marked[name] {
			return nil, fmt.Errorf("unguarded skip %s", name)
		}
	}
	for name := range marked {
		if !skipped[name] || !started[name] {
			return nil, fmt.Errorf("leaf %s lacks matching start and skip", name)
		}
	}
	for name := range started {
		if marked[name] {
			continue
		}
		hasChild := false
		for leaf := range marked {
			if strings.HasPrefix(leaf, name+"/") {
				hasChild = true
				break
			}
		}
		if !hasChild {
			return nil, fmt.Errorf("benchmark %s produced no guarded leaf", name)
		}
	}
	for name := range entrySet {
		if !started[name] {
			return nil, fmt.Errorf("entry %s was not discovered", name)
		}
	}
	rows := make([]string, 0, len(marked))
	for s := range marked {
		rows = append(rows, s)
	}
	sort.Strings(rows)
	return rows, nil
}
