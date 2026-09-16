package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const validMeasuredLine = helperRow + "-1 1 20 ns/op 0 B/op 0 allocs/op\n"

func TestMeasuredSamplesRequireCompleteMetrics(t *testing.T) {
	for _, metrics := range []string{
		"20 ns/op",
		"20 ns/op 0 B/op",
		"20 ns/op 0 allocs/op",
		"20 ns/op 0 B/op 0 allocs/op 7",
		"20 ns/op 0 B/op 0 allocs/op MB/s",
		"20 ns/op 0 B/op 0 allocs/op 1 B/op",
		"20 ns/op 0 B/op 0 allocs/op 1 allocs/op",
		"20 ns/op 0 B/op 0 allocs/op 1 MB/s 2 MB/s",
		"20 ns/op 0 B/op 0 allocs/op MB/s orphan",
		"20 ns/op 0 B/op 0 allocs/op bad custom/op",
	} {
		line := helperRow + "-1 1 " + metrics
		if _, err := parseSample(line); err == nil {
			t.Errorf("incomplete or malformed measured sample accepted: %q", line)
		}
	}
}

func outputCommand(output string) commandFunc {
	return func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := fakeCommand("")(ctx, args...)
		cmd.Env = append(cmd.Env, "SIMDJSON_BENCHRUNNER_OUTPUT="+output)
		return cmd
	}
}

// Exercise the whole measured-output scanner before filtering. In particular,
// enough valid samples must not hide an additional malformed result record.
func TestMalformedOutputCannotProduceCompleteRun(t *testing.T) {
	valid := validMeasuredLine + validMeasuredLine
	for _, tc := range []struct {
		name, output string
		accepted     bool
	}{
		{"completeWithoutThroughput", valid, true},
		{"bareAnnouncements", "BenchmarkGroup\n" + helperRow + "\n" + valid, true},
		{"missingBytes", validMeasuredLine + helperRow + "-1 1 20 ns/op 0 allocs/op\n", false},
		{"missingAllocs", validMeasuredLine + helperRow + "-1 1 20 ns/op 0 B/op\n", false},
		{"danglingMetric", validMeasuredLine + helperRow + "-1 1 20 ns/op 0 B/op 0 allocs/op 7\n", false},
		{"malformedMetricPair", validMeasuredLine + helperRow + "-1 1 20 ns/op 0 B/op 0 allocs/op MB/s orphan\n", false},
		{"shortSameRow", valid + helperRow + "-1 10\n", false},
		{"shortOtherRow", valid + "BenchmarkOther-1 10\n", false},
		{"missingNsOtherRow", valid + "BenchmarkOther-1 10 8 B/op 0 allocs/op\n", false},
		{"invalidNsOtherRow", valid + "BenchmarkOther-1 10 invalid ns/op\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			command := outputCommand(tc.output)
			got := measureBenchmark(ctx, command, helperRow, 2, "1x")
			assertMeasuredValidity(t, got, tc.accepted)

			dir := t.TempDir()
			manifest, output := filepath.Join(dir, "rows.txt"), filepath.Join(dir, "out.json")
			if err := os.WriteFile(manifest, []byte(helperRow+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			cmd := command(ctx, "-bench-bin", os.Args[0], "-manifest", manifest,
				"-out", output, "-count", "2", "-benchtime", "1x", "-require-complete")
			out, err := cmd.CombinedOutput()
			wantExit := 1
			if tc.accepted {
				wantExit = 0
			}
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != wantExit {
				t.Fatalf("CLI exit: %v; output:\n%s", err, out)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot run
			if err := json.Unmarshal(data, &snapshot); err != nil || len(snapshot.Benches) != 1 {
				t.Fatalf("invalid saved snapshot: %s; %v", data, err)
			}
			assertMeasuredValidity(t, snapshot.Benches[0], tc.accepted)
		})
	}
}

func TestDiscoverySkipNamesAndReasons(t *testing.T) {
	out := []byte(`BenchmarkGroup
--- SKIP: BenchmarkGroup/noReason
BenchmarkGroup/skipped-1
--- SKIP: BenchmarkGroup/skipped-1
    bench_test.go:12: unavailable corpus
    try another fixture
BenchmarkGroup/works-1 1 20 ns/op
`)
	skipped, err := discoverySkips(out)
	if err != nil || len(skipped) != 2 {
		t.Fatalf("skips = %+v, %v", skipped, err)
	}
	if skipped[0].Name != "BenchmarkGroup/noReason" || skipped[0].Reason != "skipped during discovery" {
		t.Fatalf("skip without a log lost: %+v", skipped[0])
	}
	if skipped[1].Name != "BenchmarkGroup/skipped-1" ||
		!strings.Contains(skipped[1].Reason, "unavailable corpus") ||
		!strings.Contains(skipped[1].Reason, "try another fixture") ||
		strings.Contains(skipped[1].Reason, "ns/op") {
		t.Fatalf("skip name/reason corrupted: %+v", skipped[1])
	}
}

func assertMeasuredValidity(t *testing.T, got bench, accepted bool) {
	t.Helper()
	if got.ExitCode != 0 {
		t.Fatalf("helper process did not succeed: %+v", got)
	}
	if accepted {
		if got.Error != "" || got.NsMin != 20 || len(got.Samples) != 2 {
			t.Fatalf("valid complete samples rejected: %+v", got)
		}
	} else if got.Error == "" || got.NsMin != 0 || got.Mbps != 0 || got.Output == "" {
		t.Fatalf("malformed measured output accepted or diagnostics lost: %+v", got)
	}
}

func TestDiscoverySkipFailsCompletenessWithSuccessfulSibling(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	outPath := filepath.Join(t.TempDir(), "out.json")
	cmd := fakeCommand("discovery-skip")(ctx, "-bench-bin", os.Args[0], "-out", outPath,
		"-count", "2", "-benchtime", "1x", "-require-complete")
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
		t.Fatalf("CLI exit: %v; output:\n%s", err, out)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var got run
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Benches) != 1 || got.Benches[0].Name != helperRow || got.Benches[0].Error != "" {
		t.Fatalf("successful discovery sibling lost: %s", data)
	}
	if len(got.Skipped) != 1 || got.Skipped[0].Name != "BenchmarkGroup/skipped" ||
		!strings.Contains(got.Skipped[0].Reason, "corpus is missing") {
		t.Fatalf("discovery skip name/reason lost: %s", data)
	}
}
