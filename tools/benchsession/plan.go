package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type plan struct {
	Version            int               `json:"version"`
	Root               string            `json:"root"`
	Runner             string            `json:"runner,omitempty"`
	Perf               string            `json:"perf,omitempty"`
	Seed               uint64            `json:"seed"`
	WaitTimeout        string            `json:"waitTimeout"`
	SampleInterval     string            `json:"sampleInterval"`
	MaxAttempts        int               `json:"maxAttempts"`
	MaxBackgroundCores float64           `json:"maxBackgroundCores"`
	MaxIOStallFraction float64           `json:"maxIOStallFraction"`
	SourceIDs          map[string]string `json:"sourceIDs,omitempty"`
	ExpectedArtifacts  map[string]string `json:"expectedArtifacts,omitempty"`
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
	// nil means conservatively verify every pin; an explicit [] means no
	// additional inputs beyond the binary, runner and direct environment input.
	Inputs     []string `json:"inputs"`
	PerfEvents []string `json:"perfEvents,omitempty"`
}

var hexChecksum = regexp.MustCompile(`^[0-9a-f]{16}$`)
var hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func decodeJSON(data []byte, value any, strict bool) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if strict {
		d.DisallowUnknownFields()
	}
	if err := d.Decode(value); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("extra JSON data: %v", err)
	}
	return nil
}
func resolve(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}
func positiveDuration(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid positive duration %q", value)
	}
	return d, nil
}
func regularExecutable(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 {
		return fmt.Errorf("not a regular executable: %s", path)
	}
	return nil
}
func loadPlan(path string) (plan, string, error) {
	var p plan
	data, err := os.ReadFile(path)
	if err != nil {
		return p, "", err
	}
	if err = decodeJSON(data, &p, true); err != nil {
		return p, "", err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return p, "", err
	}
	if p.Version != 1 || p.Root == "" || p.Seed == 0 || len(p.Groups) == 0 {
		return p, "", fmt.Errorf("version 1, root, nonzero seed and nonempty groups are required")
	}
	p.Root = resolve(filepath.Dir(absolute), p.Root)
	if st, err := os.Stat(p.Root); err != nil || !st.IsDir() {
		return p, "", fmt.Errorf("root is not an existing directory: %s", p.Root)
	}
	pins := make(map[string]string, len(p.ExpectedArtifacts))
	for path, h := range p.ExpectedArtifacts {
		if path == "" || !hexSHA256.MatchString(h) {
			return p, "", fmt.Errorf("expectedArtifacts requires nonempty paths and lowercase SHA256 values")
		}
		path = resolve(p.Root, path)
		if _, exists := pins[path]; exists {
			return p, "", fmt.Errorf("duplicate resolved expected artifact %s", path)
		}
		pins[path] = h
	}
	p.ExpectedArtifacts = pins
	if _, err = positiveDuration(p.WaitTimeout); err != nil {
		return p, "", err
	}
	interval, err := positiveDuration(p.SampleInterval)
	if err != nil || interval < 50*time.Millisecond || interval > time.Second {
		return p, "", fmt.Errorf("sampleInterval must be between 50ms and 1s")
	}
	if p.MaxAttempts < 1 || p.MaxAttempts > 10 || !finite(p.MaxBackgroundCores) || p.MaxBackgroundCores <= 0 || p.MaxBackgroundCores > 1 {
		return p, "", fmt.Errorf("maxAttempts must be 1..10 and maxBackgroundCores in (0,1]")
	}
	if p.MaxIOStallFraction == 0 {
		p.MaxIOStallFraction = defaultMaxIOStallFraction
	}
	if !finite(p.MaxIOStallFraction) || p.MaxIOStallFraction <= 0 || p.MaxIOStallFraction > 1 {
		return p, "", fmt.Errorf("maxIOStallFraction must be in (0,1]")
	}
	if p.Runner != "" {
		p.Runner = resolve(p.Root, p.Runner)
		if err = regularExecutable(p.Runner); err != nil {
			return p, "", err
		}
	}
	groups := map[string]bool{}
	wantsPerf := false
	for gi := range p.Groups {
		g := &p.Groups[gi]
		if g.Mode == "" {
			g.Mode = "compare"
		}
		if g.Mode != "measure" && g.Mode != "compare" {
			return p, "", fmt.Errorf("group mode must be measure or compare")
		}
		if strings.TrimSpace(g.Name) == "" || groups[g.Name] || len(g.Jobs) == 0 {
			return p, "", fmt.Errorf("groups need unique names and at least one job: %q", g.Name)
		}
		groups[g.Name] = true
		totals := map[string]int{}
		for ji := range g.Jobs {
			j := &g.Jobs[ji]
			if err = validateJob(&p, j); err != nil {
				return p, "", fmt.Errorf("group %q job %d: %w", g.Name, ji, err)
			}
			totals[j.Variant] += j.Count
			wantsPerf = wantsPerf || len(j.PerfEvents) > 0
			if ji > 0 && strings.Join(j.PerfEvents, ",") != strings.Join(g.Jobs[0].PerfEvents, ",") {
				return p, "", fmt.Errorf("group %q mixes perf event protocols", g.Name)
			}
		}
		if g.Mode == "compare" {
			if len(totals) < 2 {
				return p, "", fmt.Errorf("group %q must compare at least two variants", g.Name)
			}
			total := 0
			for _, n := range totals {
				if total != 0 && n != total {
					return p, "", fmt.Errorf("group %q has unequal variant sample counts", g.Name)
				}
				total = n
			}
		}
	}
	if p.Perf != "" {
		p.Perf = resolve(p.Root, p.Perf)
	} else if wantsPerf {
		p.Perf, err = exec.LookPath("perf")
		if err != nil {
			return p, "", fmt.Errorf("perf requested but unavailable: %w", err)
		}
		p.Perf, err = filepath.Abs(p.Perf)
		if err != nil {
			return p, "", err
		}
	}
	if p.Perf != "" {
		if err = regularExecutable(p.Perf); err != nil {
			return p, "", err
		}
	}
	return p, hashBytes(data), nil
}
func validateJob(p *plan, j *job) error {
	if len(j.PerfEvents) > 0 {
		if len(j.PerfEvents) != 2 || !((j.PerfEvents[0] == "instructions:u" && j.PerfEvents[1] == "cycles:u") || (j.PerfEvents[1] == "instructions:u" && j.PerfEvents[0] == "cycles:u")) {
			return fmt.Errorf("perfEvents must contain instructions:u and cycles:u exactly once")
		}
		// Canonicalize order so equivalent sets compare alike.
		j.PerfEvents = []string{"instructions:u", "cycles:u"}
		if j.Count != 1 || (j.Kind == "go" && !strings.HasSuffix(j.Benchtime, "x")) {
			return fmt.Errorf("perf jobs require count 1 and fixed iterations")
		}
	}
	if strings.TrimSpace(j.Name) == "" || strings.TrimSpace(j.Variant) == "" || j.Binary == "" || j.Cwd == "" || j.Count < 1 || j.Count > 1000 {
		return fmt.Errorf("name, variant, binary, cwd and count 1..1000 are required")
	}
	if _, err := positiveDuration(j.Timeout); err != nil {
		return err
	}
	j.Binary = resolve(p.Root, j.Binary)
	j.Cwd = resolve(p.Root, j.Cwd)
	seenInputs := map[string]bool{}
	for i, path := range j.Inputs {
		if path == "" {
			return fmt.Errorf("inputs must contain nonempty paths")
		}
		path = resolve(p.Root, path)
		if _, ok := p.ExpectedArtifacts[path]; !ok {
			return fmt.Errorf("input has no expectedArtifacts pin: %s", path)
		}
		if seenInputs[path] {
			return fmt.Errorf("duplicate input: %s", path)
		}
		seenInputs[path] = true
		j.Inputs[i] = path
	}
	if err := regularExecutable(j.Binary); err != nil {
		return err
	}
	if st, err := os.Stat(j.Cwd); err != nil || !st.IsDir() {
		return fmt.Errorf("cwd is not an existing directory")
	}
	for k, v := range j.Env {
		if !envName.MatchString(k) || strings.ContainsRune(v, 0) {
			return fmt.Errorf("invalid environment override %q", k)
		}
		if k == "PWD" {
			return fmt.Errorf("PWD is set from cwd, not env")
		}
		if (k == "SIMDJSON_CPP_PEER_FILE" || k == "SIMDJSON_CPP_PEER_DIR") && v != "" {
			j.Env[k] = resolve(p.Root, v)
		}
	}
	if j.ExpectedChecksum != "" && !hexChecksum.MatchString(j.ExpectedChecksum) {
		return fmt.Errorf("expectedChecksum must contain 16 lowercase hex digits")
	}
	switch j.Kind {
	case "go":
		if p.Runner == "" || !strings.HasPrefix(j.Name, "Benchmark") || len(strings.Fields(j.Name)) != 1 || strings.Contains(j.Name, "//") || strings.HasSuffix(j.Name, "/") || len(j.Args) != 0 {
			return fmt.Errorf("Go jobs require runner and one exact benchmark name, with no args")
		}
		if strings.HasSuffix(j.Benchtime, "x") {
			n, e := strconv.ParseUint(strings.TrimSuffix(j.Benchtime, "x"), 10, 64)
			if e != nil || n == 0 {
				return fmt.Errorf("invalid fixed benchtime")
			}
		} else if _, e := positiveDuration(j.Benchtime); e != nil {
			return e
		}
		n, e := strconv.Atoi(j.Env["GOMAXPROCS"])
		if e != nil || n < 1 {
			return fmt.Errorf("Go jobs require explicit positive env.GOMAXPROCS")
		}
		if strings.HasPrefix(j.Name, "BenchmarkCPPPeer/") && j.ExpectedChecksum == "" {
			return fmt.Errorf("Go C++ peer jobs require expectedChecksum")
		}
	case "cpp":
		if j.Benchtime != "" || j.ExpectedIterations == 0 || j.ExpectedChecksum == "" || j.ExpectedVersion == "" {
			return fmt.Errorf("C++ jobs require expectedIterations, expectedChecksum, expectedVersion, and no benchtime")
		}
		args, err := cppArgs(j.Args)
		if err != nil {
			return err
		}
		for _, key := range []string{"--operation", "--file", "--iterations", "--samples", "--expect-nodes", "--expect-checksum"} {
			if args[key] == "" {
				return fmt.Errorf("missing C++ argument %s", key)
			}
		}
		it, e := strconv.ParseUint(args["--iterations"], 10, 64)
		if e != nil || it != j.ExpectedIterations {
			return fmt.Errorf("C++ iterations disagree with expectedIterations")
		}
		count, e := strconv.Atoi(args["--samples"])
		if e != nil || count != j.Count {
			return fmt.Errorf("C++ --samples disagrees with count")
		}
		nodes, e := strconv.ParseUint(args["--expect-nodes"], 10, 64)
		if e != nil || nodes == 0 || !hexChecksum.MatchString(args["--expect-checksum"]) {
			return fmt.Errorf("invalid C++ expected nodes/checksum")
		}
		switch args["--operation"] {
		case "parse", "walk", "consume":
		case "lookup":
			if _, e := strconv.ParseInt(args["--expect-lookup"], 10, 64); e != nil {
				return fmt.Errorf("lookup requires signed --expect-lookup")
			}
		default:
			return fmt.Errorf("invalid C++ operation")
		}
		if v, ok := args["--warmup"]; ok {
			if _, e := strconv.ParseUint(v, 10, 32); e != nil {
				return fmt.Errorf("invalid C++ warmup")
			}
		}
		for i := 0; i < len(j.Args); i += 2 {
			if j.Args[i] == "--file" {
				j.Args[i+1] = resolve(p.Root, j.Args[i+1])
				if st, e := os.Stat(j.Args[i+1]); e != nil || !st.Mode().IsRegular() {
					return fmt.Errorf("C++ file is not readable regular input")
				}
			}
		}
	default:
		return fmt.Errorf("kind must be go or cpp")
	}
	return nil
}
func cppArgs(args []string) (map[string]string, error) {
	if len(args)%2 != 0 {
		return nil, fmt.Errorf("C++ args must be complete flag/value pairs")
	}
	allowed := map[string]bool{"--operation": true, "--file": true, "--iterations": true, "--samples": true, "--warmup": true, "--expect-nodes": true, "--expect-checksum": true, "--expect-lookup": true}
	result := map[string]string{}
	for i := 0; i < len(args); i += 2 {
		k, v := args[i], args[i+1]
		if !allowed[k] || v == "" || strings.ContainsRune(v, 0) {
			return nil, fmt.Errorf("invalid C++ argument %q", k)
		}
		if _, ok := result[k]; ok {
			return nil, fmt.Errorf("duplicate C++ argument %s", k)
		}
		result[k] = v
	}
	return result, nil
}
func ordered(p plan) plan {
	// Clone nested slices: recording execution order must not mutate the source plan.
	p.Groups = append([]group(nil), p.Groups...)
	r := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9e3779b97f4a7c15))
	r.Shuffle(len(p.Groups), func(i, j int) { p.Groups[i], p.Groups[j] = p.Groups[j], p.Groups[i] })
	for i := range p.Groups {
		p.Groups[i].Jobs = append([]job(nil), p.Groups[i].Jobs...)
		jobs := p.Groups[i].Jobs
		r.Shuffle(len(jobs), func(a, b int) { jobs[a], jobs[b] = jobs[b], jobs[a] })
	}
	return p
}
func hashBytes(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func finite(x float64) bool        { return !math.IsNaN(x) && !math.IsInf(x, 0) }
