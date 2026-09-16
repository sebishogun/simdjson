package main

import (
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"time"
)

type artifact struct {
	SHA256   string           `json:"sha256"`
	Bytes    int64            `json:"bytes"`
	Modified time.Time        `json:"modified"`
	GoBuild  *debug.BuildInfo `json:"goBuild,omitempty"`
}
type provenance struct {
	QuietPolicy      string              `json:"quietPolicy"`
	MonitoringPolicy string              `json:"monitoringPolicy"`
	Version          int                 `json:"version"`
	Started          time.Time           `json:"started"`
	PlanSHA256       string              `json:"planSHA256"`
	OriginalPlanPath string              `json:"originalPlanPath,omitempty"`
	Plan             plan                `json:"plan"`
	Go               string              `json:"go"`
	OS               string              `json:"os"`
	Arch             string              `json:"arch"`
	Hostname         string              `json:"hostname"`
	CPU              string              `json:"cpu"`
	Kernel           string              `json:"kernel"`
	Controller       *debug.BuildInfo    `json:"controller,omitempty"`
	Artifacts        map[string]artifact `json:"artifacts"`
	PerfVersion      string              `json:"perfVersion,omitempty"`
}

func collectProvenance(p plan, planHash string) (provenance, error) {
	r := provenance{Version: 1, QuietPolicy: comparisonQuietPolicy, MonitoringPolicy: "full-interval-through-exit-v1", Started: time.Now().UTC(), PlanSHA256: planHash, Plan: p, Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, Artifacts: map[string]artifact{}}
	r.Hostname, _ = os.Hostname()
	r.Controller, _ = debug.ReadBuildInfo()
	if data, e := os.ReadFile("/proc/cpuinfo"); e == nil {
		r.CPU = string(data)
	}
	if data, e := os.ReadFile("/proc/version"); e == nil {
		r.Kernel = string(data)
	}
	paths := map[string]bool{}
	if p.Runner != "" {
		paths[p.Runner] = true
	}
	if p.Perf != "" {
		paths[p.Perf] = true
	}
	if self, e := os.Executable(); e == nil {
		paths[self] = true
	}
	for _, g := range p.Groups {
		for _, j := range g.Jobs {
			paths[j.Binary] = true
			if j.Kind == "cpp" {
				args, _ := cppArgs(j.Args)
				paths[args["--file"]] = false
			}
			if f := j.Env["SIMDJSON_CPP_PEER_FILE"]; f != "" {
				paths[f] = false
			}
		}
	}
	for path := range p.ExpectedArtifacts {
		if _, exists := paths[path]; !exists {
			paths[path] = false
		}
	}
	for path, binary := range paths {
		a, e := hashArtifact(path)
		if e != nil {
			return r, e
		}
		if want, ok := p.ExpectedArtifacts[path]; ok && want != a.SHA256 {
			return r, fmt.Errorf("expected artifact SHA256 mismatch: %s", path)
		}
		if binary {
			a.GoBuild, _ = buildinfo.ReadFile(path)
		}
		r.Artifacts[path] = a
	}
	return r, nil
}
func hashArtifact(path string) (artifact, error) {
	var result artifact
	beforePath, e := os.Stat(path)
	if e != nil {
		return result, e
	}
	if !beforePath.Mode().IsRegular() {
		return result, fmt.Errorf("artifact is not a regular file: %s", path)
	}
	file, e := os.Open(path)
	if e != nil {
		return result, e
	}
	defer file.Close()
	before, e := file.Stat()
	if e != nil {
		return result, e
	}
	if !sameFileState(beforePath, before) {
		return result, fmt.Errorf("artifact replaced before hashing: %s", path)
	}
	h := sha256.New()
	n, e := io.Copy(h, file)
	if e != nil {
		return result, e
	}
	after, e := file.Stat()
	if e != nil {
		return result, e
	}
	afterPath, e := os.Stat(path)
	if e != nil {
		return result, e
	}
	if n != before.Size() || !sameFileState(before, after) || !sameFileState(after, afterPath) {
		return result, fmt.Errorf("artifact changed while hashing: %s", path)
	}
	return artifact{SHA256: hex.EncodeToString(h.Sum(nil)), Bytes: after.Size(), Modified: after.ModTime()}, nil
}
func sameFileState(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && a.Mode() == b.Mode() && sameChangeTime(a, b)
}
func saveJSON(path string, value any) error {
	data, e := json.MarshalIndent(value, "", "  ")
	if e != nil {
		return e
	}
	data = append(data, '\n')
	temporary := path + ".partial"
	if e = os.WriteFile(temporary, data, 0600); e != nil {
		return e
	}
	return os.Rename(temporary, path)
}
func makeOutput(root, path string, seed uint64) (string, error) {
	if path == "" {
		path = filepath.Join(root, ".bench", "sessions", fmt.Sprintf("%s-seed%d", time.Now().UTC().Format("20060102T150405.000000000Z"), seed))
	} else {
		path = resolve(root, path)
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return "", e
	}
	if e := os.Mkdir(path, 0700); e != nil {
		return "", fmt.Errorf("output must be new: %w", e)
	}
	return path, nil
}
func effectiveEnv(j job) []string {
	// Inherited runtime knobs (GODEBUG, GOFLAGS, loader overrides, etc.) can
	// silently change the experiment. Only this small execution environment is
	// inherited; all benchmark-affecting overrides must be explicit in the plan.
	values := map[string]string{}
	for _, k := range []string{"PATH", "HOME", "LANG", "LC_ALL", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			values[k] = v
		}
	}
	for k, v := range j.Env {
		values[k] = v
	}
	if len(j.PerfEvents) > 0 {
		// Stable CSV decimals and no inherited perf configuration/metric hooks.
		values["LC_ALL"] = "C"
		values["PERF_CONFIG"] = "/dev/null"
	}
	values["PWD"] = j.Cwd
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	result := make([]string, 0, len(names))
	for _, k := range names {
		result = append(result, k+"="+values[k])
	}
	return result
}
