package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"path/filepath"
)

func decodeStrict(data []byte, value any) error {
	if e := decode(data, value); e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(value)
}
func resolve(root, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(root, path)
}

// Reproduce only loadPlan's version-1 normalization and seeded order. This is
// intentionally pure: archives do not need their old checkout, input files,
// binaries, or PATH to exist. Verification must bind the saved bytes to every
// executed option, not merely validate two independently plausible plans.
func normalizedOriginal(data []byte, originalPath, discoveredPerf string) (plan, error) {
	var p plan
	if e := decodeStrict(data, &p); e != nil {
		return p, e
	}
	if p.Version != 1 || p.Root == "" || !filepath.IsAbs(originalPath) {
		return p, fmt.Errorf("invalid original plan version/root/path")
	}
	p.Root = resolve(filepath.Dir(originalPath), p.Root)
	if p.Runner != "" {
		p.Runner = resolve(p.Root, p.Runner)
	}
	if p.MaxIOStallFraction == 0 {
		p.MaxIOStallFraction = .05
	}
	pins := map[string]string{}
	for path, value := range p.ExpectedArtifacts {
		path = resolve(p.Root, path)
		if _, ok := pins[path]; ok {
			return p, fmt.Errorf("duplicate resolved original artifact")
		}
		pins[path] = value
	}
	p.ExpectedArtifacts = pins
	wantsPerf := false
	for gi := range p.Groups {
		g := &p.Groups[gi]
		if g.Mode == "" {
			g.Mode = "compare"
		}
		for ji, raw := range g.Jobs {
			var j job
			if e := decodeStrict(raw, &j); e != nil {
				return p, e
			}
			j.Binary = resolve(p.Root, j.Binary)
			j.Cwd = resolve(p.Root, j.Cwd)
			for i, path := range j.Inputs {
				j.Inputs[i] = resolve(p.Root, path)
			}
			for _, key := range []string{"SIMDJSON_CPP_PEER_FILE", "SIMDJSON_CPP_PEER_DIR"} {
				if value := j.Env[key]; value != "" {
					j.Env[key] = resolve(p.Root, value)
				}
			}
			if len(j.PerfEvents) > 0 {
				if len(j.PerfEvents) != 2 || !((j.PerfEvents[0] == "instructions:u" && j.PerfEvents[1] == "cycles:u") || (j.PerfEvents[1] == "instructions:u" && j.PerfEvents[0] == "cycles:u")) {
					return p, fmt.Errorf("invalid original perf events")
				}
				j.PerfEvents = []string{"instructions:u", "cycles:u"}
				wantsPerf = true
			}
			if j.Kind == "cpp" {
				if len(j.Args)%2 != 0 {
					return p, fmt.Errorf("invalid original C++ args")
				}
				for i := 0; i < len(j.Args); i += 2 {
					if j.Args[i] == "--file" {
						j.Args[i+1] = resolve(p.Root, j.Args[i+1])
					}
				}
			}
			encoded, e := json.Marshal(j)
			if e != nil {
				return p, e
			}
			g.Jobs[ji] = encoded
		}
	}
	if p.Perf != "" {
		p.Perf = resolve(p.Root, p.Perf)
	} else if wantsPerf {
		// PATH discovery is the sole host-derived normalization. Its selected
		// absolute path is recorded and independently bound to an artifact hash
		// and version for every accepted counter job.
		if !filepath.IsAbs(discoveredPerf) {
			return p, fmt.Errorf("missing discovered perf path")
		}
		p.Perf = discoveredPerf
	}
	r := rand.New(rand.NewPCG(p.Seed, p.Seed^0x9e3779b97f4a7c15))
	r.Shuffle(len(p.Groups), func(i, j int) { p.Groups[i], p.Groups[j] = p.Groups[j], p.Groups[i] })
	for i := range p.Groups {
		jobs := p.Groups[i].Jobs
		r.Shuffle(len(jobs), func(i, j int) { jobs[i], jobs[j] = jobs[j], jobs[i] })
	}
	return p, nil
}
func bindOriginalPlan(original []byte, originalPath string, current plan) error {
	want, e := normalizedOriginal(original, originalPath, current.Perf)
	if e != nil {
		return e
	}
	a, e := json.Marshal(want)
	if e != nil {
		return e
	}
	b, e := json.Marshal(current)
	if e != nil {
		return e
	}
	if !equalJSON(a, b) {
		return fmt.Errorf("normalized execution plan differs from preserved original plan")
	}
	return nil
}
