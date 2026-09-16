package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

const helperRow = "BenchmarkGroup/row/ours"

// The subprocess emits fixed data only; it never runs a timed benchmark or
// loads a benchmark corpus. The CLI branch exercises the actual flag parser,
// subprocess launch, snapshot write, and final exit status.
func TestMain(m *testing.M) {
	if os.Getenv("SIMDJSON_BENCHRUNNER_TEST") == "1" {
		for _, arg := range os.Args[1:] {
			if strings.HasPrefix(arg, "-test.") {
				fakeBenchmarkProcess()
				os.Exit(0)
			}
		}
		flag.CommandLine = flag.NewFlagSet("benchrunner", flag.ExitOnError)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeBenchmarkProcess() {
	args := os.Args[1:]
	pattern := ""
	benchmem := false
	verbose := false
	for i, arg := range args {
		if arg == "-test.list" {
			if strings.HasPrefix(os.Getenv("SIMDJSON_BENCHRUNNER_SCENARIO"), "discovery-") {
				fmt.Println("BenchmarkGroup")
				return
			}
			// A manifest run must never execute discovery.
			fmt.Println("unexpected discovery")
			os.Exit(9)
		}
		if arg == "-test.bench" && i+1 < len(args) {
			pattern = args[i+1]
		}
		if arg == "-test.benchmem" {
			benchmem = true
		}
		if arg == "-test.v" {
			verbose = true
		}
	}
	if os.Getenv("SIMDJSON_BENCHRUNNER_SCENARIO") == "discovery-fail" {
		fmt.Printf("%s-1 1 20 ns/op\n", helperRow)
		os.Exit(7)
	}
	if os.Getenv("SIMDJSON_BENCHRUNNER_SCENARIO") == "discovery-skip" && !benchmem {
		fmt.Printf("%s-1 1 20 ns/op\n", helperRow)
		if verbose {
			fmt.Println("--- SKIP: BenchmarkGroup/skipped")
			fmt.Println("    bench_test.go:12: corpus is missing")
		}
		return
	}
	if os.Getenv("SIMDJSON_BENCHRUNNER_SCENARIO") == "discovery-output" && !benchmem {
		fmt.Print(os.Getenv("SIMDJSON_BENCHRUNNER_DISCOVERY_OUTPUT"))
		return
	}
	if !benchmem {
		fmt.Println("-test.benchmem missing")
		os.Exit(10)
	}
	if output := os.Getenv("SIMDJSON_BENCHRUNNER_OUTPUT"); output != "" {
		fmt.Print(output)
		return
	}
	for _, name := range []string{helperRow, "BenchmarkGroup/row/oursExtra", "BenchmarkGroup/rowExtra/ours"} {
		// Model Go's component-wise matching. The prefix-collision rows
		// deliberately expose the old whole-path anchoring bug.
		parts, patterns := strings.Split(name, "/"), strings.Split(pattern, "/")
		matched := len(parts) == len(patterns)
		for i := 0; matched && i < len(parts); i++ {
			matched, _ = regexp.MatchString(patterns[i], parts[i])
		}
		if matched {
			fmt.Printf("%s-1 5 30 ns/op 7 MB/s 9 B/op 1 allocs/op\n", name)
			fmt.Printf("%s-1 9 20 ns/op 11 MB/s 4 B/op 0 allocs/op\n", name)
		}
	}
	switch os.Getenv("SIMDJSON_BENCHRUNNER_SCENARIO") {
	case "nonzero":
		fmt.Println("failure after samples")
		os.Exit(7)
	case "timeout":
		time.Sleep(time.Hour)
	case "extra":
		fmt.Println("BenchmarkUnexpected-1 1 1 ns/op")
	}
}

func fakeCommand(scenario string) commandFunc {
	return func(ctx context.Context, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], args...)
		cmd.Env = append(os.Environ(), "SIMDJSON_BENCHRUNNER_TEST=1", "SIMDJSON_BENCHRUNNER_SCENARIO="+scenario)
		return cmd
	}
}

func TestMeasureRequiresSuccessfulCompleteProcess(t *testing.T) {
	for _, tc := range []struct {
		name, scenario, row, wantError string
		count, exit                    int
		timedOut                       bool
	}{
		{"complete", "", helperRow, "", 2, 0, false},
		{"partial", "", helperRow, "got 2 samples, want exactly 3", 3, 0, false},
		{"tooMany", "", helperRow, "got 2 samples, want exactly 1", 1, 0, false},
		{"nonzero", "nonzero", helperRow, "exit status 7", 2, 7, false},
		{"timeout", "timeout", helperRow, "row timed out", 2, -1, true},
		{"missing", "", "BenchmarkMissing/row/ours", "got 0 samples", 2, 0, false},
		{"sibling", "extra", helperRow, "unexpected benchmark result", 2, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limit := 10 * time.Second
			if tc.timedOut {
				limit = time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			r := measureBenchmark(ctx, fakeCommand(tc.scenario), tc.row, tc.count, "1x")
			if r.ExitCode != tc.exit || r.TimedOut != tc.timedOut {
				t.Fatalf("process metadata: %+v", r)
			}
			if tc.wantError == "" {
				if r.Error != "" || r.NsMin != 20 || r.Mbps != 11 {
					t.Fatalf("accepted result: %+v", r)
				}
			} else if !strings.Contains(r.Error, tc.wantError) || r.NsMin != 0 || r.Mbps != 0 {
				t.Fatalf("want error %q and no accepted minimum: %+v", tc.wantError, r)
			}
			if tc.row == helperRow {
				if len(r.Samples) != 2 || r.Samples[0].Ns != 30 || r.Samples[1].Ns != 20 ||
					r.Samples[0].BytesPerOp != 9 || r.Samples[1].AllocsPerOp != 0 ||
					r.Samples[0].Iterations != 5 || !strings.Contains(r.Samples[1].Raw, "11 MB/s") {
					t.Fatalf("raw samples lost: %+v", r)
				}
			}
			if tc.exit != 0 && (r.ProcessError == "" || r.Output == "") {
				t.Fatalf("failed process diagnostics lost: %+v", r)
			}
		})
	}
}

func TestMeasureStartFailure(t *testing.T) {
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, filepath.Join(t.TempDir(), "missing-binary"), args...)
	}
	r := measureBenchmark(context.Background(), command, helperRow, 2, "1x")
	if r.Error == "" || r.ProcessError == "" || r.ExitCode != -1 || r.NsMin != 0 {
		t.Fatalf("start failure accepted or lost: %+v", r)
	}
}

func TestDiscoveryRejectsOutputFromFailedProcess(t *testing.T) {
	names, skipped := discover(fakeCommand("discovery-fail"), 10, false)
	if len(names) != 0 || len(skipped) != 1 || skipped[0].Name != "BenchmarkGroup" ||
		!strings.Contains(skipped[0].Reason, "exit status 7") {
		t.Fatalf("failed discovery used partial inventory: names %v, skipped %+v", names, skipped)
	}
}

func TestDiscoveryMalformedSiblingFailsCompleteness(t *testing.T) {
	const sibling = "BenchmarkGroup/missing-1"
	for _, tc := range []struct {
		name, result string
	}{
		{"invalidNs", sibling + " 1 invalid ns/op"},
		{"missingNs", sibling + " 1 8 B/op 0 allocs/op"},
		{"short", sibling + " 1"},
		{"unpairedMetric", sibling + " 1 20 ns/op 7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			outPath := filepath.Join(t.TempDir(), "out.json")
			cmd := fakeCommand("discovery-output")(ctx, "-bench-bin", os.Args[0], "-out", outPath,
				"-count", "2", "-benchtime", "1x", "-require-complete", "-bench", "^"+helperRow+"$")
			// A malformed sibling outside the measurement filter must still
			// make discovery incomplete, even when another child is valid.
			output := "BenchmarkGroup\n" + helperRow + "\n" + helperRow + "-1 1 20 ns/op\n" + tc.result + "\n"
			cmd.Env = append(cmd.Env, "SIMDJSON_BENCHRUNNER_DISCOVERY_OUTPUT="+output)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 {
				t.Fatalf("CLI exit: %v; output:\n%s", err, out)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("incomplete snapshot was not saved: %v\n%s", err, out)
			}
			var got run
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if len(got.Benches) != 0 || len(got.Skipped) != 1 || got.Skipped[0].Name != "BenchmarkGroup" ||
				!strings.Contains(got.Skipped[0].Reason, "discovery output:") ||
				!strings.Contains(got.Skipped[0].Reason, tc.result) {
				t.Fatalf("malformed discovery sibling lost or accepted: %s", data)
			}
		})
	}
}

func TestDiscoveryAllowsOptionalAllocationMetrics(t *testing.T) {
	for _, metrics := range []string{
		"20 ns/op",
		"20 ns/op 8 MB/s",
		"20 ns/op 8 B/op 1 allocs/op",
		"20 ns/op 8 MB/s 8 B/op 1 allocs/op 4 custom/op",
	} {
		out := []byte("BenchmarkGroup\n" + helperRow + "\n" + helperRow + "-1 1 " + metrics + "\n")
		times, err := parseDiscoveryTimes(out)
		if err != nil || len(times) != 1 || times[helperRow] != 20 {
			t.Errorf("valid discovery metrics %q rejected: %v, %v", metrics, times, err)
		}
	}
}

func TestExactBenchmarkPattern(t *testing.T) {
	got := exactBenchmarkPattern("BenchmarkGroup/size=1.0/ours+reuse")
	want := `^BenchmarkGroup$/^size=1\.0$/^ours\+reuse$`
	if got != want {
		t.Fatalf("pattern = %q, want %q", got, want)
	}
}

func TestManifestCLICompletenessAndSavedOutput(t *testing.T) {
	for _, tc := range []struct {
		name, second, scenario          string
		args                            []string
		wantExit, good, failed, skipped int
	}{
		{"complete", "BenchmarkGroup/rowExtra/ours", "", []string{"-require-complete"}, 0, 2, 0, 0},
		{"missing", "BenchmarkMissing/row/ours", "", []string{"-require-complete"}, 1, 1, 1, 0},
		{"failed", "", "nonzero", []string{"-require-complete"}, 1, 0, 1, 0},
		{"filtered", "BenchmarkGroup/rowExtra/ours", "", []string{"-require-complete", "-bench", "^BenchmarkGroup/row/"}, 1, 1, 0, 1},
		{"emptyRun", "", "", []string{"-require-complete", "-bench", "^Nothing$"}, 1, 0, 0, 1},
		{"nonStrict", "BenchmarkMissing/row/ours", "", nil, 0, 1, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			manifest, outPath := filepath.Join(dir, "rows.txt"), filepath.Join(dir, "run.json")
			if err := os.WriteFile(manifest, []byte(helperRow+"\n"+tc.second+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"-bench-bin", os.Args[0], "-manifest", manifest, "-out", outPath, "-count", "2", "-shuffle-seed", "7", "-benchtime", "1x"}
			args = append(args, tc.args...)
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := fakeCommand(tc.scenario)(ctx, args...)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.wantExit {
				t.Fatalf("exit: %v; output:\n%s", err, out)
			}
			if strings.Contains(string(out), "listing benchmarks") {
				t.Fatalf("manifest triggered discovery:\n%s", out)
			}
			data, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("snapshot was not saved: %v\n%s", err, out)
			}
			var got run
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if countResults(got.Benches) != tc.good || len(got.Benches)-tc.good != tc.failed || len(got.Skipped) != tc.skipped {
				t.Fatalf("snapshot completeness: %s", data)
			}
			if got.Seed != 7 || got.RequestedSamples != 2 || got.Benchtime != "1x" {
				t.Fatalf("measurement settings lost: %s", data)
			}
			// Existing consumers still decode the old fields and get only
			// accepted minima. Additional raw data must not change them.
			var legacy struct {
				Benches []struct {
					Name  string  `json:"name"`
					NsMin float64 `json:"nsMin"`
					Mbps  float64 `json:"mbps"`
					Error string  `json:"error"`
				} `json:"benches"`
			}
			if err := json.Unmarshal(data, &legacy); err != nil {
				t.Fatal(err)
			}
			for i, old := range legacy.Benches {
				b := got.Benches[i]
				if old.Name != b.Name || old.NsMin != b.NsMin || old.Mbps != b.Mbps || old.Error != b.Error {
					t.Fatalf("legacy result changed: %+v versus %+v", old, b)
				}
			}
		})
	}
}

func TestManifestValidation(t *testing.T) {
	names, err := parseManifest([]byte("# inventory\nBenchmarkZ/ours\r\n\nBenchmarkA/ours\n"))
	if err != nil || !reflect.DeepEqual(names, []string{"BenchmarkA/ours", "BenchmarkZ/ours"}) {
		t.Fatalf("manifest = %v, %v", names, err)
	}
	for _, input := range []string{"", "# empty\n", "BenchmarkA\nBenchmarkA\n", "TestA\n", "BenchmarkA 1 ns/op\n", "BenchmarkA//ours\n", "BenchmarkA/\n"} {
		if _, err := parseManifest([]byte(input)); err == nil {
			t.Errorf("invalid manifest accepted: %q", input)
		}
	}
}
