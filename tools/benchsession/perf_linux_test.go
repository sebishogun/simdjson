//go:build linux

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func helperPerf() int {
	args := os.Args[1:]
	output, separator := "", -1
	for i, arg := range args {
		if arg == "-o" && i+1 < len(args) {
			output = args[i+1]
		}
		if arg == "--" {
			separator = i
			break
		}
	}
	if output == "" || separator < 0 || separator+1 >= len(args) {
		return 2
	}
	cmd := exec.Command(args[separator+1], args[separator+2:]...)
	cmd.Env = os.Environ()
	for i, value := range cmd.Env {
		if strings.HasPrefix(value, "BENCHSESSION_HELPER=") {
			cmd.Env[i] = "BENCHSESSION_HELPER=runner"
		}
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	e := cmd.Run()
	data := fixturePerf
	switch os.Getenv("BENCHSESSION_PERF_FIXTURE") {
	case "unavailable":
		data = strings.Replace(data, "100000,", "<not counted>,", 1)
	case "missing":
		data = strings.Split(data, "50000")[0]
	case "duplicate":
		data += data
	}
	if os.WriteFile(output, []byte(data), 0600) != nil {
		return 3
	}
	if e != nil || os.Getenv("BENCHSESSION_PERF_FIXTURE") == "exit" {
		return 7
	}
	return 0
}

func TestPerfSubprocessPreservesRawAndRejectsUnavailable(t *testing.T) {
	for _, mode := range []string{"valid", "unavailable", "missing", "duplicate", "exit", "child-exit"} {
		t.Run(mode, func(t *testing.T) {
			p := testPlan(t)
			p.Root = t.TempDir()
			p.Perf = p.Runner
			j := p.Groups[0].Jobs[0]
			j.Cwd = p.Root
			j.PerfEvents = []string{"instructions:u", "cycles:u"}
			j.Env = map[string]string{"GOMAXPROCS": "2", "BENCHSESSION_HELPER": "perf", "BENCHSESSION_PERF_FIXTURE": mode, "GORACE": "atexit_sleep_ms=0"}
			if mode == "child-exit" {
				j.Env["BENCHSESSION_FIXTURE"] = "exit"
			}
			p.Groups[0].Jobs = []job{j}
			prov, e := collectProvenance(p, "fixture")
			if e != nil {
				t.Fatal(e)
			}
			if _, ok := prov.Artifacts[p.Perf]; !ok {
				t.Fatal("perf executable identity omitted")
			}
			folder := t.TempDir()
			r := measureJob(context.Background(), p, j, folder, &fakeObserver{}, prov.Artifacts)
			if r.Valid != (mode == "valid") {
				t.Fatalf("perf acceptance: %+v", r)
			}
			if r.Perf == nil || r.Perf.Scope == "" || r.Command[0] != p.Perf {
				t.Fatal("perf command/scope omitted")
			}
			if data, e := os.ReadFile(r.Perf.File); e != nil || len(data) == 0 {
				t.Fatal("raw counter evidence missing")
			}
			if mode == "valid" && len(r.Perf.Events) != 2 {
				t.Fatal("validated counter events missing")
			}
			if env := strings.Join(r.Environment, "\n"); !strings.Contains(env, "LC_ALL=C") || !strings.Contains(env, "PERF_CONFIG=/dev/null") {
				t.Fatal("uncontrolled perf environment")
			}
		})
	}
}

func TestPerfVersionIsBoundedAndRecorded(t *testing.T) {
	p := testPlan(t)
	p.Perf = p.Runner
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	if e = preparePerf(context.Background(), p, &prov); e != nil || prov.PerfVersion != "perf version fixture" {
		t.Fatalf("version identity: %q %v", prov.PerfVersion, e)
	}
	path := filepath.Join(t.TempDir(), "blocked-version")
	if e = os.WriteFile(path, []byte("#!/bin/sh\nexec sleep 60\n"), 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, e = perfVersion(ctx, path); e == nil {
		t.Fatal("canceled version process accepted")
	}
}

func TestPerfExecutableChangeFailsBeforeJob(t *testing.T) {
	p := testPlan(t)
	p.Perf = filepath.Join(t.TempDir(), "perf")
	if e := os.WriteFile(p.Perf, []byte("#!/bin/sh\nexit 0\n"), 0700); e != nil {
		t.Fatal(e)
	}
	j := p.Groups[0].Jobs[0]
	j.PerfEvents = []string{"instructions:u", "cycles:u"}
	j.Inputs = []string{} // The executable is checked even with explicit no inputs.
	p.Groups[0].Jobs = []job{j}
	prov, e := collectProvenance(p, "fixture")
	if e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(p.Perf)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p.Perf, []byte("#!/bin/sh\nexit 1\n"), 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(p.Perf, st.ModTime(), st.ModTime()); e != nil {
		t.Fatal(e)
	}
	if e = unchanged(p, j, prov.Artifacts); e == nil {
		t.Fatal("changed perf executable accepted with restored size/mtime")
	}
}
