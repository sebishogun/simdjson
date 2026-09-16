package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func number(v float64) *float64 { return &v }
func integer(v int) *int        { return &v }
func fixtureGo(j job) goResult {
	s := goSample{Iterations: 1, Ns: 100, Mbps: number(20), Bytes: number(0), Allocs: number(0), Raw: j.Name + "-2 1 100 ns/op 20 MB/s 0 B/op 0 allocs/op"}
	samples := make([]goSample, j.Count)
	for i := range samples {
		samples[i] = s
	}
	return goResult{RequestedSamples: j.Count, Benchtime: j.Benchtime, RequireComplete: true, Benches: []goRow{{Name: j.Name, ExitCode: integer(0), NsMin: 100, Mbps: 20, Samples: samples}}}
}
func TestGoValidation(t *testing.T) {
	j := testPlan(t).Groups[0].Jobs[0]
	j.Count = 2
	cases := []struct {
		name string
		edit func(*goResult)
		good bool
	}{
		{"complete", func(*goResult) {}, true},
		{"partial", func(r *goResult) { r.Benches[0].Samples = r.Benches[0].Samples[:1] }, false},
		{"extra", func(r *goResult) { r.Benches[0].Samples = append(r.Benches[0].Samples, r.Benches[0].Samples[0]) }, false},
		{"missing allocations", func(r *goResult) { r.Benches[0].Samples[0].Allocs = nil }, false},
		{"garbage raw", func(r *goResult) { r.Benches[0].Samples[0].Raw = "garbage" }, false},
		{"raw name mismatch", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, "Fixture", "Other", 1)
		}, false},
		{"raw iteration mismatch", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, " 1 ", " 2 ", 1)
		}, false},
		{"raw timing mismatch", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, "100 ns/op", "99 ns/op", 1)
		}, false},
		{"raw throughput mismatch", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, "20 MB/s", "21 MB/s", 1)
		}, false},
		{"raw bytes mismatch", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.Replace(r.Benches[0].Samples[0].Raw, "0 B/op", "1 B/op", 1)
		}, false},
		{"raw allocations missing", func(r *goResult) {
			r.Benches[0].Samples[0].Raw = strings.TrimSuffix(r.Benches[0].Samples[0].Raw, " 0 allocs/op")
		}, false},
		{"raw dangling metric", func(r *goResult) { r.Benches[0].Samples[0].Raw += " 3" }, false},
		{"raw duplicate metric", func(r *goResult) { r.Benches[0].Samples[0].Raw += " 100 ns/op" }, false},
		{"raw malformed custom metric", func(r *goResult) { r.Benches[0].Samples[0].Raw += " NaN custom" }, false},
		{"missing bytes", func(r *goResult) { r.Benches[0].Samples[0].Bytes = nil }, false},
		{"wrong iterations", func(r *goResult) { r.Benches[0].Samples[0].Iterations = 2 }, false},
		{"bad minimum", func(r *goResult) { r.Benches[0].NsMin = 1 }, false},
		{"wrong name", func(r *goResult) { r.Benches[0].Name += "Sibling" }, false},
		{"not strict", func(r *goResult) { r.RequireComplete = false }, false},
		{"missing exit", func(r *goResult) { r.Benches[0].ExitCode = nil }, false},
		{"failed exit", func(r *goResult) { r.Benches[0].ExitCode = integer(1) }, false},
		{"process error", func(r *goResult) { r.Benches[0].ProcessError = "broken pipe" }, false},
		{"timeout", func(r *goResult) { r.Benches[0].TimedOut = true }, false},
		{"skipped", func(r *goResult) { r.Skipped = []json.RawMessage{json.RawMessage(`{"name":"child"}`)} }, false},
		{"no time", func(r *goResult) { r.Benches[0].Samples[0].Ns = 0 }, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			r := fixtureGo(j)
			tt.edit(&r)
			data, e := json.Marshal(r)
			if e != nil {
				t.Fatal(e)
			}
			if e = validateGo(j, data); (e == nil) != tt.good {
				t.Fatalf("error=%v, want good=%v", e, tt.good)
			}
		})
	}
}
func TestGoChecksum(t *testing.T) {
	j := testPlan(t).Groups[0].Jobs[0]
	j.ExpectedChecksum = "ffffffff00000001"
	r := fixtureGo(j)
	r.Benches[0].Samples[0].Raw += " 4294967295 checksum_hi 1 checksum_lo"
	data, _ := json.Marshal(r)
	if e := validateGo(j, data); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{" 4294967296 checksum_hi 1 checksum_lo", " 1 checksum_hi", " 1 checksum_hi 1 checksum_hi 1 checksum_lo", " 1.5 checksum_hi 1 checksum_lo", " NaN checksum_hi 1 checksum_lo", " -1 checksum_hi 1 checksum_lo"} {
		r.Benches[0].Samples[0].Raw = fixtureGo(j).Benches[0].Samples[0].Raw + bad
		data, _ := json.Marshal(r)
		if e := validateGo(j, data); e == nil {
			t.Fatalf("accepted checksum %q", bad)
		}
	}
	for _, value := range []struct{ raw, want string }{{"5.000", "0000000000000005"}, {"6.000", "0000000000000006"}, {"100.0", "0000000000000064"}, {"1.0", "0000000000000001"}, {"4294967295", "00000000ffffffff"}} {
		j.ExpectedChecksum = value.want
		r = fixtureGo(j)
		r.Benches[0].Samples[0].Raw += " 0.000 checksum_hi " + value.raw + " checksum_lo"
		data, _ := json.Marshal(r)
		if e := validateGo(j, data); e != nil {
			t.Fatalf("valid decimal checksum %s rejected: %v", value.raw, e)
		}
	}
}
func TestGoRawWithoutThroughput(t *testing.T) {
	j := testPlan(t).Groups[0].Jobs[0]
	r := fixtureGo(j)
	r.Benches[0].Mbps = 0
	r.Benches[0].Samples[0].Mbps = number(0)
	r.Benches[0].Samples[0].Raw = strings.ReplaceAll(r.Benches[0].Samples[0].Raw, " 20 MB/s", "")
	data, _ := json.Marshal(r)
	if e := validateGo(j, data); e != nil {
		t.Fatal(e)
	}
}
func fixtureCPPJob(t *testing.T) job {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fixture.json")
	if e := os.WriteFile(file, []byte(`{"x":1}`), 0600); e != nil {
		t.Fatal(e)
	}
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	return job{Kind: "cpp", Name: "consume/fixture", Variant: "cpp", Binary: binary, Cwd: filepath.Dir(file), Count: 2, Timeout: "3s", ExpectedIterations: 2, ExpectedChecksum: "0000000000000007", ExpectedVersion: "4.6.11", Args: []string{"--operation", "consume", "--file", file, "--iterations", "2", "--samples", "2", "--warmup", "0", "--expect-nodes", "2", "--expect-checksum", "0000000000000007"}}
}
func fixtureCPP(j job) []cppSample {
	args, _ := cppArgs(j.Args)
	st, _ := os.Stat(args["--file"])
	s := cppSample{Operation: "consume", File: args["--file"], Version: "4.6.11", Implementation: "fixture", Iterations: 2, Elapsed: 201, Ns: 100.5, Mbps: float64(st.Size()) * 1000 / 100.5, Bytes: st.Size(), Nodes: 2, DocumentChecksum: j.ExpectedChecksum, Checksum: j.ExpectedChecksum, Sink: "000000000000000e"}
	result := make([]cppSample, j.Count)
	for i := range result {
		s.Sample = uint64(i + 1)
		result[i] = s
	}
	return result
}
func cppJSON(samples []cppSample) []byte {
	var data []byte
	for _, s := range samples {
		b, e := json.Marshal(s)
		if e != nil {
			panic(e)
		}
		data = append(data, b...)
		data = append(data, '\n')
	}
	return data
}
func TestCPPValidation(t *testing.T) {
	j := fixtureCPPJob(t)
	cases := []struct {
		name string
		edit func([]cppSample) []cppSample
		good bool
	}{
		{"complete", func(s []cppSample) []cppSample { return s }, true},
		{"partial", func(s []cppSample) []cppSample { return s[:1] }, false},
		{"extra", func(s []cppSample) []cppSample { return append(s, s[0]) }, false},
		{"zero iterations", func(s []cppSample) []cppSample { s[0].Iterations = 0; return s }, false},
		{"inaccurate ns", func(s []cppSample) []cppSample { s[0].Ns = 100; return s }, false},
		{"wrong elapsed", func(s []cppSample) []cppSample { s[0].Elapsed = 0; return s }, false},
		{"wrong sample number", func(s []cppSample) []cppSample { s[1].Sample = 1; return s }, false},
		{"wrong checksum", func(s []cppSample) []cppSample { s[0].Checksum = "0000000000000008"; return s }, false},
		{"wrong sink", func(s []cppSample) []cppSample { s[0].Sink = "0000000000000007"; return s }, false},
		{"wrong version", func(s []cppSample) []cppSample { s[0].Version = "4.6.4"; return s }, false},
		{"changed implementation", func(s []cppSample) []cppSample { s[1].Implementation = "other"; return s }, false},
		{"wrong file", func(s []cppSample) []cppSample { s[0].File = "other"; return s }, false},
		{"wrong warmup", func(s []cppSample) []cppSample { s[0].Warmup = 1; return s }, false},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			e := validateCPP(j, cppJSON(tt.edit(fixtureCPP(j))))
			if (e == nil) != tt.good {
				t.Fatalf("error=%v, want good=%v", e, tt.good)
			}
		})
	}
	for _, suffix := range []string{"\n", "{\"operation\":", "unpaired output"} {
		data := append(cppJSON(fixtureCPP(j)), suffix...)
		if e := validateCPP(j, data); e == nil {
			t.Fatalf("accepted trailing %q", suffix)
		}
	}
}
func TestCPPPlanArguments(t *testing.T) {
	j := fixtureCPPJob(t)
	p := testPlan(t)
	p.Root = j.Cwd
	if e := validateJob(&p, &j); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{append(append([]string(nil), j.Args...), "--samples", "2"), {"--operation"}, {"--unknown", "x"}} {
		copy := j
		copy.Args = args
		if e := validateJob(&p, &copy); e == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	copy := j
	copy.ExpectedIterations = 3
	if e := validateJob(&p, &copy); e == nil {
		t.Fatal("mismatched expected iterations accepted")
	}
	if command := commandFor(p, j, "ignored"); strings.Join(command, " ") != fmt.Sprint(j.Binary, " ", strings.Join(j.Args, " ")) {
		t.Fatal("CPP command changed")
	}
}
