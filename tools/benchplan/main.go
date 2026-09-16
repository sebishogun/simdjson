// Command benchplan prepares versioned plans for benchsession. It does not
// measure performance. Corpora, executables, plans, and results stay in .bench.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type plan struct {
	Version            int               `json:"version"`
	Root               string            `json:"root"`
	Runner             string            `json:"runner"`
	Seed               uint64            `json:"seed"`
	WaitTimeout        string            `json:"waitTimeout"`
	SampleInterval     string            `json:"sampleInterval"`
	MaxAttempts        int               `json:"maxAttempts"`
	MaxBackgroundCores float64           `json:"maxBackgroundCores"`
	SourceIDs          map[string]string `json:"sourceIDs"`
	ExpectedArtifacts  map[string]string `json:"expectedArtifacts"`
	Groups             []group           `json:"groups"`
}
type group struct {
	Name string `json:"name"`
	Mode string `json:"mode"`
	Jobs []job  `json:"jobs"`
}
type job struct {
	Kind               string            `json:"kind"`
	Name               string            `json:"name"`
	Variant            string            `json:"variant"`
	Binary             string            `json:"binary"`
	Cwd                string            `json:"cwd"`
	Count              int               `json:"count"`
	Timeout            string            `json:"timeout"`
	Env                map[string]string `json:"env,omitempty"`
	Benchtime          string            `json:"benchtime,omitempty"`
	Args               []string          `json:"args,omitempty"`
	ExpectedIterations uint64            `json:"expectedIterations,omitempty"`
	ExpectedChecksum   string            `json:"expectedChecksum,omitempty"`
	ExpectedVersion    string            `json:"expectedVersion,omitempty"`
	Build              map[string]string `json:"build,omitempty"`
	Inputs             []string          `json:"inputs"`
}
type options struct {
	cppRepeatSet                                                                              bool
	cppRepeatCorpus                                                                           string
	cppRepeatBytes                                                                            uint64
	cppCompiler, cppFlags                                                                     string
	root, work, suite, out, manifest, binary, runner, baselineBinary, baselineCwd, baselineID string
	filter, benchtime, timeout, cppBinary, cppVersion, cppFile, cppName                       string
	samples, cpus                                                                             int
	seed, cppBytes                                                                            uint64
}
type reference struct {
	Name     string `json:"name"`
	Bytes    uint64 `json:"bytes"`
	Nodes    uint64 `json:"nodes"`
	Kind     uint8  `json:"kind"`
	Checksum string `json:"checksum"`
	Lookup   *int64 `json:"lookup,omitempty"`
}

func main() {
	var o options
	flag.StringVar(&o.root, "root", "..", "repository root (paths below are relative to it)")
	flag.StringVar(&o.work, "work", ".bench", "preparation directory, relative to root")
	flag.StringVar(&o.suite, "suite", "root", "root, generated, go, or cpp")
	flag.StringVar(&o.out, "out", "", "plan path; default .bench/plans/SUITE.json")
	flag.StringVar(&o.manifest, "manifest", "", "exact row inventory; default testdata/bench/SUITE-manifest.txt")
	flag.StringVar(&o.binary, "binary", "", "Go test binary; default .bench/bin/root.test or comparison.test")
	flag.StringVar(&o.runner, "runner", "", "compiled Go benchmark runner; default WORK/bin/benchrunner")
	flag.StringVar(&o.baselineBinary, "baseline-bin", "", "optional matched baseline test binary for an interleaved A/B")
	flag.StringVar(&o.baselineCwd, "baseline-cwd", "", "baseline working directory (required with -baseline-bin)")
	flag.StringVar(&o.baselineID, "baseline-id", "", "baseline source identity (required with -baseline-bin)")
	flag.StringVar(&o.filter, "filter", ".*", "regular expression selecting complete row names")
	flag.StringVar(&o.benchtime, "benchtime", "250ms", "Go duration per sample; cold-start rows always use 1x")
	flag.StringVar(&o.timeout, "timeout", "5m", "hard timeout per benchmark process")
	flag.StringVar(&o.cppBinary, "cpp-bin", "", "C++ executable; default WORK/cpp/baseline-VERSION")
	flag.StringVar(&o.cppVersion, "cpp-version", "4.6.11", "required C++ version")
	flag.StringVar(&o.cppCompiler, "cpp-compiler", "", "C++ compiler used by preparation (recorded metadata)")
	flag.StringVar(&o.cppFlags, "cpp-flags", "", "C++ build flags used by preparation (recorded metadata)")
	flag.StringVar(&o.cppFile, "cpp-file", "", "optional shared JSON input instead of the twelve vendored corpora")
	flag.StringVar(&o.cppRepeatCorpus, "cpp-repeat-corpus", "", "repeat whole vendored canada or twitter documents into a shared JSON array")
	flag.Uint64Var(&o.cppRepeatBytes, "cpp-repeat-bytes", 0, "minimum generated array bytes; requires -cpp-repeat-corpus, actual size must stay below 2 GiB")
	flag.StringVar(&o.cppName, "cpp-name", "external", "shared case name; repeated inputs default to repeat-CORPUS-BYTES (letters, digits, dot, underscore, dash)")
	flag.Uint64Var(&o.cppBytes, "cpp-bytes", 1<<30, "bytes processed per C++/Go sample, rounded up to whole documents")
	flag.IntVar(&o.samples, "samples", 8, "independent processes per row and variant")
	flag.IntVar(&o.cpus, "cpus", runtime.NumCPU(), "Go GOMAXPROCS, recorded explicitly")
	flag.Uint64Var(&o.seed, "seed", 20260914, "reproducible nonzero execution-order seed")
	flag.Parse()
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "cpp-repeat-corpus" || f.Name == "cpp-repeat-bytes" {
			o.cppRepeatSet = true
		}
	})
	if flag.NArg() != 0 {
		fatal(fmt.Errorf("unexpected positional arguments"))
	}
	if err := run(o); err != nil {
		fatal(err)
	}
}
func fatal(err error) { fmt.Fprintln(os.Stderr, "benchplan:", err); os.Exit(1) }
func resolve(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}
func duration(value string) bool { d, e := time.ParseDuration(value); return e == nil && d > 0 }
func run(o options) error {
	root, err := filepath.Abs(o.root)
	if err != nil {
		return err
	}
	o.root = root
	if o.work == "" {
		o.work = ".bench"
	}
	o.work = resolve(root, o.work)
	if rel, e := filepath.Rel(o.work, root); e != nil || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return fmt.Errorf("work directory must not be the repository or its ancestor")
	}
	if o.samples < 1 || o.samples > 1000 || o.cpus < 1 || o.seed == 0 || !duration(o.timeout) {
		return fmt.Errorf("positive samples (1..1000), cpus, seed, and timeout required")
	}
	if !duration(o.benchtime) {
		n, e := strconv.ParseUint(strings.TrimSuffix(o.benchtime, "x"), 10, 64)
		if !strings.HasSuffix(o.benchtime, "x") || e != nil || n == 0 {
			return fmt.Errorf("invalid benchtime")
		}
	}
	filter, err := regexp.Compile(o.filter)
	if err != nil {
		return err
	}
	if o.suite != "root" && o.suite != "generated" && o.suite != "go" && o.suite != "cpp" {
		return fmt.Errorf("suite must be root, generated, go, or cpp")
	}
	if err = validateCPPRepeatOptions(o); err != nil {
		return err
	}
	if o.baselineBinary != "" && (o.baselineCwd == "" || o.baselineID == "") {
		return fmt.Errorf("baseline requires -baseline-cwd and -baseline-id")
	}
	if o.suite == "cpp" && o.baselineBinary != "" {
		return fmt.Errorf("C++ suite already compares Go and C++; use a separate Go A/B plan")
	}
	if o.binary == "" {
		o.binary = filepath.Join(o.work, "bin", "comparison.test")
		if o.suite == "root" {
			o.binary = filepath.Join(o.work, "bin", "root.test")
		}
		if o.suite == "generated" {
			o.binary = filepath.Join(o.work, "bin", "generated.test")
		}
	}
	if o.runner == "" {
		o.runner = filepath.Join(o.work, "bin", "benchrunner")
	}
	if o.cppBinary == "" {
		o.cppBinary = filepath.Join(o.work, "cpp", "baseline-"+o.cppVersion)
	}
	if o.out == "" {
		o.out = filepath.Join(o.work, "plans", o.suite+".json")
	}
	if o.manifest == "" {
		o.manifest = "testdata/bench/" + o.suite + "-manifest.txt"
	}
	id, err := sourceID(root, o.work)
	if err != nil {
		return err
	}
	p := plan{Version: 1, Runner: o.runner, Seed: o.seed, WaitTimeout: "20m", SampleInterval: "250ms", MaxAttempts: 3, MaxBackgroundCores: 0.5, SourceIDs: map[string]string{"candidate": id}, ExpectedArtifacts: map[string]string{}}
	if o.suite == "cpp" {
		if err = cppGroups(&p, o, filter); err != nil {
			return err
		}
	} else {
		rows, e := readManifest(resolve(root, o.manifest))
		if e != nil {
			return e
		}
		for _, row := range rows {
			if filter.MatchString(row) {
				p.Groups = append(p.Groups, goGroup(o, row))
			}
		}
		if o.baselineBinary != "" {
			p.SourceIDs["baseline"] = o.baselineID
		}
		if o.suite == "go" {
			if err = prepareGoInputs(&p, o); err != nil {
				return err
			}
		}
	}
	if len(p.Groups) == 0 {
		return fmt.Errorf("no matching cases")
	}
	for gi := range p.Groups {
		for ji := range p.Groups[gi].Jobs {
			j := &p.Groups[gi].Jobs[ji]
			if err = pin(&p, root, j.Binary); err != nil {
				return err
			}
			if o.suite != "cpp" {
				source := resolve(root, j.Cwd)
				if o.suite == "go" {
					source = filepath.Dir(source)
				}
				if o.suite == "generated" {
					source = filepath.Dir(filepath.Dir(source))
				}
				corpora, e := filepath.Glob(filepath.Join(source, "testdata", "bench", "corpus", "*.json.gz"))
				if e != nil {
					return e
				}
				if len(corpora) == 0 {
					return fmt.Errorf("no corpora for %s", j.Variant)
				}
				for _, path := range corpora {
					if err = pin(&p, root, path); err != nil {
						return err
					}
					j.Inputs = append(j.Inputs, path)
				}
			}
		}
	}
	if err = pin(&p, root, o.runner); err != nil {
		return err
	}
	out := resolve(root, o.out)
	p.Root, err = filepath.Rel(filepath.Dir(out), root)
	if err != nil {
		return err
	}
	if err = writeJSON(out, p); err != nil {
		return err
	}
	fmt.Printf("prepared %s: %d cases, %d samples per variant; no measurements run\n", out, len(p.Groups), o.samples)
	return nil
}
func readManifest(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []string
	seen := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "Benchmark") || len(strings.Fields(line)) != 1 || seen[line] {
			return nil, fmt.Errorf("invalid or duplicate row %q", line)
		}
		seen[line] = true
		rows = append(rows, line)
	}
	if err = s.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty inventory")
	}
	sort.Strings(rows)
	return rows, nil
}
func goGroup(o options, row string) group {
	cwd := "."
	if o.suite == "go" {
		cwd = "bench"
	}
	if o.suite == "generated" {
		cwd = "internal/gentest"
	}
	bt := o.benchtime
	if strings.HasPrefix(row, "BenchmarkCold") {
		bt = "1x"
	}
	g := group{Name: row, Mode: "measure"}
	for range o.samples {
		g.Jobs = append(g.Jobs, job{Kind: "go", Name: row, Variant: "candidate", Binary: o.binary, Cwd: cwd, Count: 1, Timeout: o.timeout, Benchtime: bt, Env: map[string]string{"GOMAXPROCS": strconv.Itoa(o.cpus)}})
		if o.baselineBinary != "" {
			g.Mode = "compare"
			g.Jobs = append(g.Jobs, job{Kind: "go", Name: row, Variant: "baseline", Binary: o.baselineBinary, Cwd: o.baselineCwd, Count: 1, Timeout: o.timeout, Benchtime: bt, Env: map[string]string{"GOMAXPROCS": strconv.Itoa(o.cpus)}})
		}
	}
	return g
}
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".plan-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
func sourceID(root, work string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	git := func(args ...string) ([]byte, error) {
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = root
		return c.Output()
	}
	head, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	paths, err := git("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return "", err
	}
	names := strings.Split(strings.TrimRight(string(paths), "\x00"), "\x00")
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		if name == "" {
			continue
		}
		if rel, e := filepath.Rel(work, filepath.Join(root, name)); e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		fmt.Fprintf(h, "%d:%s\x00", len(name), name)
		st, e := os.Lstat(filepath.Join(root, name))
		if os.IsNotExist(e) {
			io.WriteString(h, "deleted\x00")
			continue
		}
		if e != nil {
			return "", e
		}
		fmt.Fprintf(h, "%s\x00", st.Mode())
		if st.Mode()&os.ModeSymlink != 0 {
			target, e := os.Readlink(filepath.Join(root, name))
			if e != nil {
				return "", e
			}
			fmt.Fprintf(h, "link:%s\x00", target)
			continue
		}
		if !st.Mode().IsRegular() {
			return "", fmt.Errorf("unsupported source file %s", name)
		}
		f, e := os.Open(filepath.Join(root, name))
		if e != nil {
			return "", e
		}
		digest := sha256.New()
		_, e = io.Copy(digest, f)
		closeErr := f.Close()
		if e != nil {
			return "", e
		}
		if closeErr != nil {
			return "", closeErr
		}
		h.Write(digest.Sum(nil))
	}
	return strings.TrimSpace(string(head)) + " tree-sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
func exportCorpora(root, work string) (string, error) {
	dir := filepath.Join(work, "corpus")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	paths, err := filepath.Glob(filepath.Join(root, "testdata", "bench", "corpus", "*.json.gz"))
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("no vendored corpora")
	}
	for _, path := range paths {
		f, e := os.Open(path)
		if e != nil {
			return "", e
		}
		gz, e := gzip.NewReader(f)
		if e != nil {
			f.Close()
			return "", e
		}
		out, e := os.CreateTemp(dir, ".corpus-*")
		if e != nil {
			gz.Close()
			f.Close()
			return "", e
		}
		_, copyErr := io.Copy(out, gz)
		gzErr := gz.Close()
		inErr := f.Close()
		outErr := out.Close()
		for _, e = range []error{copyErr, gzErr, inErr, outErr} {
			if e != nil {
				os.Remove(out.Name())
				return "", e
			}
		}
		if e = os.Rename(out.Name(), filepath.Join(dir, strings.TrimSuffix(filepath.Base(path), ".gz"))); e != nil {
			os.Remove(out.Name())
			return "", e
		}
	}
	return dir, nil
}
func parseReferences(output []byte) ([]reference, error) {
	var refs []reference
	seen := map[string]bool{}
	s := bufio.NewScanner(bytes.NewReader(output))
	for s.Scan() {
		_, data, ok := strings.Cut(s.Text(), "CPP_PEER_EXPECT ")
		if !ok {
			continue
		}
		var r reference
		if err := json.Unmarshal([]byte(data), &r); err != nil {
			return nil, err
		}
		if r.Name == "" || seen[r.Name] || r.Bytes == 0 || r.Nodes == 0 || r.Kind < 1 || r.Kind > 6 || len(r.Checksum) != 16 {
			return nil, fmt.Errorf("invalid reference for %q", r.Name)
		}
		if _, err := strconv.ParseUint(r.Checksum, 16, 64); err != nil {
			return nil, err
		}
		seen[r.Name] = true
		refs = append(refs, r)
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("reference test emitted no cases")
	}
	return refs, nil
}
func cppGroups(p *plan, o options, filter *regexp.Regexp) error {
	if err := validateCPPRepeatOptions(o); err != nil {
		return err
	}
	if o.cppBytes == 0 || o.cppVersion == "" {
		return fmt.Errorf("positive cpp-bytes and cpp-version required")
	}
	var generated *repeatedCPPInput
	if o.cppRepeatCorpus != "" {
		var err error
		generated, err = prepareCPPRepeat(p, &o)
		if err != nil {
			return err
		}
	}
	build := map[string]string{}
	if o.cppCompiler != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		version, e := exec.CommandContext(ctx, o.cppCompiler, "--version").CombinedOutput()
		cancel()
		if e != nil {
			return fmt.Errorf("C++ compiler metadata: %w", e)
		}
		build["compiler"] = o.cppCompiler
		build["compilerVersion"] = strings.TrimSpace(string(version))
		build["flags"] = o.cppFlags
	}
	env := map[string]string{"GOMAXPROCS": strconv.Itoa(o.cpus), "SIMDJSON_CPP_PEER_WARMUP": "1", "SIMDJSON_CPP_PEER_FILE": "", "SIMDJSON_CPP_PEER_DIR": "", "SIMDJSON_CPP_PEER_NAME": ""}
	dir := ""
	var err error
	if o.cppFile != "" {
		if !regexp.MustCompile(`^[A-Za-z0-9_.-]+$`).MatchString(o.cppName) {
			return fmt.Errorf("invalid external case name")
		}
		env["SIMDJSON_CPP_PEER_FILE"] = resolve(o.root, o.cppFile)
		env["SIMDJSON_CPP_PEER_NAME"] = o.cppName
		if err := validateCPPInputSize(env["SIMDJSON_CPP_PEER_FILE"]); err != nil {
			return err
		}
	} else {
		dir, err = exportCorpora(o.root, o.work)
		if err != nil {
			return err
		}
		env["SIMDJSON_CPP_PEER_DIR"] = dir
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, resolve(o.root, o.binary), "-test.run", "^TestCPPPeerReference$", "-test.v", "-test.count", "1", "-test.timeout", "4m")
	c.Dir = filepath.Join(o.root, "bench")
	c.Env = append(os.Environ(), "PWD="+c.Dir, "SIMDJSON_CPP_PEER_FILE=", "SIMDJSON_CPP_PEER_DIR=", "SIMDJSON_CPP_PEER_NAME=")
	for key, value := range env {
		c.Env = append(c.Env, key+"="+value)
	}
	output, err := c.CombinedOutput()
	log := filepath.Join(o.work, "references", "cpp-"+o.cppName+".log")
	if e := os.MkdirAll(filepath.Dir(log), 0755); e != nil {
		return e
	}
	if e := os.WriteFile(log, output, 0644); e != nil {
		return e
	}
	if err != nil {
		return fmt.Errorf("C++ input reference failed: %w (see %s)", err, log)
	}
	refs, err := parseReferences(output)
	if err != nil {
		return err
	}
	if o.cppFile == "" && len(refs) != 12 {
		return fmt.Errorf("expected twelve vendored reference cases, got %d", len(refs))
	}
	if o.cppFile != "" && (len(refs) != 1 || refs[0].Name != o.cppName) {
		return fmt.Errorf("external reference name mismatch")
	}
	for _, r := range refs {
		path := env["SIMDJSON_CPP_PEER_FILE"]
		if path == "" {
			path = filepath.Join(dir, r.Name+".json")
		}
		h, size, e := cppInputIdentity(path)
		if e != nil {
			return e
		}
		if size != r.Bytes {
			return fmt.Errorf("input size changed")
		}
		if generated != nil && (size != generated.ActualBytes || h != generated.SHA256 || r.Kind != 5 || r.Lookup != nil) {
			return fmt.Errorf("generated array identity or reference changed")
		}
		p.SourceIDs["input/"+r.Name] = "sha256:" + h
		p.ExpectedArtifacts[path] = h
		iterations := o.cppBytes / r.Bytes
		if o.cppBytes%r.Bytes != 0 {
			iterations++
		}
		if iterations < 1 {
			iterations = 1
		}
		for _, op := range []string{"parse", "walk", "consume", "lookup"} {
			if op == "lookup" && r.Lookup == nil {
				continue
			}
			name := "BenchmarkCPPPeer/" + op + "/" + r.Name + "/ours"
			if !filter.MatchString(name) {
				continue
			}
			checksum := uint64(r.Kind)
			switch op {
			case "walk":
				checksum = r.Nodes
			case "consume":
				checksum, _ = strconv.ParseUint(r.Checksum, 16, 64)
			case "lookup":
				checksum = uint64(*r.Lookup)
			}
			expected := fmt.Sprintf("%016x", checksum)
			args := []string{"--operation", op, "--file", path, "--iterations", strconv.FormatUint(iterations, 10), "--samples", "1", "--warmup", "1", "--expect-nodes", strconv.FormatUint(r.Nodes, 10), "--expect-checksum", r.Checksum}
			if op == "lookup" {
				args = append(args, "--expect-lookup", strconv.FormatInt(*r.Lookup, 10))
			}
			g := group{Name: op + "/" + r.Name, Mode: "compare"}
			for range o.samples {
				g.Jobs = append(g.Jobs, job{Kind: "go", Name: name, Variant: "go", Binary: o.binary, Cwd: "bench", Count: 1, Timeout: o.timeout, Benchtime: strconv.FormatUint(iterations, 10) + "x", Env: env, ExpectedChecksum: expected, Inputs: []string{path}})
				g.Jobs = append(g.Jobs, job{Kind: "cpp", Name: op + "/" + r.Name, Variant: "cpp", Binary: o.cppBinary, Cwd: ".", Count: 1, Timeout: o.timeout, Args: args, ExpectedIterations: iterations, ExpectedChecksum: expected, ExpectedVersion: o.cppVersion, Inputs: []string{path}, Build: build})
			}
			p.Groups = append(p.Groups, g)
		}
	}
	return nil
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func pin(p *plan, root, path string) error {
	path = resolve(root, path)
	if _, ok := p.ExpectedArtifacts[path]; ok {
		return nil
	}
	h, err := fileHash(path)
	if err != nil {
		return err
	}
	p.ExpectedArtifacts[path] = h
	return nil
}
func prepareGoInputs(p *plan, o options) error {
	hasScale := false
	for _, g := range p.Groups {
		hasScale = hasScale || strings.HasPrefix(g.Name, "BenchmarkScale/")
	}
	if !hasScale {
		return nil
	}
	dir := filepath.Join(o.work, "scale")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, resolve(o.root, o.binary), "-test.run", "^TestPrepareBenchmarkInputs$", "-test.v", "-test.count", "1", "-test.timeout", "4m")
	c.Dir = filepath.Join(o.root, "bench")
	c.Env = append(os.Environ(), "PWD="+c.Dir, "SIMDJSON_BENCH_PREPARE_INPUTS=1", "SIMDJSON_BENCH_SCALE_DIR="+dir)
	output, err := c.CombinedOutput()
	log := filepath.Join(o.work, "references", "go-inputs.log")
	if e := os.MkdirAll(filepath.Dir(log), 0755); e != nil {
		return e
	}
	if e := os.WriteFile(log, output, 0644); e != nil {
		return e
	}
	if err != nil {
		return fmt.Errorf("Go input preparation failed: %w (see %s)", err, log)
	}
	var paths []string
	seen := map[string]bool{}
	s := bufio.NewScanner(bytes.NewReader(output))
	for s.Scan() {
		_, data, ok := strings.Cut(s.Text(), "BENCH_INPUT ")
		if !ok {
			continue
		}
		var in struct {
			Path   string `json:"path"`
			Bytes  int64  `json:"bytes"`
			SHA256 string `json:"sha256"`
		}
		if err = json.Unmarshal([]byte(data), &in); err != nil {
			return err
		}
		if filepath.Dir(in.Path) != dir || in.Bytes <= 0 || len(in.SHA256) != 64 || seen[in.Path] {
			return fmt.Errorf("invalid prepared input record")
		}
		h, e := fileHash(in.Path)
		if e != nil {
			return e
		}
		st, e := os.Stat(in.Path)
		if e != nil {
			return e
		}
		if h != in.SHA256 || st.Size() != in.Bytes {
			return fmt.Errorf("prepared input changed: %s", in.Path)
		}
		p.ExpectedArtifacts[in.Path] = h
		paths = append(paths, in.Path)
		seen[in.Path] = true
	}
	if err = s.Err(); err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("Go input preparation emitted no fixtures")
	}
	for gi := range p.Groups {
		if !strings.HasPrefix(p.Groups[gi].Name, "BenchmarkScale/") {
			continue
		}
		for ji := range p.Groups[gi].Jobs {
			j := &p.Groups[gi].Jobs[ji]
			j.Env["SIMDJSON_BENCH_SCALE_DIR"] = dir
			j.Inputs = append(j.Inputs, paths...)
		}
	}
	return nil
}
