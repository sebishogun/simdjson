package main

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("SIMDJSON_BENCHCHECK_CLI_TEST") == "1" {
		flag.CommandLine = flag.NewFlagSet("benchcheck", flag.ExitOnError)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestMaxLoadCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samples.txt")
	if err := os.WriteFile(path, []byte("BenchmarkGateParse-1 1 100 ns/op\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, maxLoad, output string
		exit                  int
	}{
		{"accept", "1000000000", "1 benchmarks compared", 0},
		{"reject", "-1", "above -1.00", 2},
		{"invalid", "bad", "invalid value", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "reject" {
				if _, err := os.ReadFile("/proc/loadavg"); err != nil {
					t.Skip("load rejection requires Linux /proc/loadavg")
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-maxload", tc.maxLoad, "-baseline", path, path)
			cmd.Env = append(os.Environ(), "SIMDJSON_BENCHCHECK_CLI_TEST=1")
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit {
				t.Fatalf("exit: %v; output:\n%s", err, out)
			}
			if !strings.Contains(string(out), tc.output) {
				t.Fatalf("output missing %q:\n%s", tc.output, out)
			}
		})
	}
}
