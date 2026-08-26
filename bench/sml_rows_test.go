package bench

// The Small/Medium/Large rows: the fixtures every Go JSON README descends
// from, run under this harness's protocol — stdlib-compatible configurations
// only, outputs cross-checked against encoding/json before any number
// counts, allocations reported. Published tables for these fixtures often
// use lossy configs (jsoniter ConfigFastest, sonic default); those numbers
// are not comparable with these and the difference is deliberate.

import (
	"encoding/json"
	"reflect"
	"testing"

	sonic "github.com/bytedance/sonic"
	goccy "github.com/goccy/go-json"
	ours "github.com/sebishogun/simdjson"
	segjson "github.com/segmentio/encoding/json"
)

func smlCases() []struct {
	name string
	data []byte
	mk   func() any
} {
	return []struct {
		name string
		data []byte
		mk   func() any
	}{
		{"small", smallFixture, func() any { return &SmallPayload{} }},
		{"medium", mediumFixture, func() any { return &MediumPayload{} }},
		{"large", largeFixture, func() any { return &LargePayload{} }},
	}
}

func BenchmarkSMLUnmarshal(b *testing.B) {
	libs := []struct {
		name string
		f    func([]byte, any) error
	}{
		{"ours", func(d []byte, v any) error { return ours.Unmarshal(d, v) }},
		{"sonic", func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }},
		{"goccy", func(d []byte, v any) error { return goccy.Unmarshal(d, v) }},
		{"segmentio", func(d []byte, v any) error { return segjson.Unmarshal(d, v) }},
		{"jsoniter", func(d []byte, v any) error { return jsoniterStd.Unmarshal(d, v) }},
		{"stdlib", func(d []byte, v any) error { return json.Unmarshal(d, v) }},
	}
	for _, c := range smlCases() {
		want := c.mk()
		if err := json.Unmarshal(c.data, want); err != nil {
			b.Fatal(err)
		}
		for _, l := range libs {
			got := c.mk()
			if err := l.f(c.data, got); err != nil {
				b.Fatalf("%s/%s: %v", c.name, l.name, err)
			}
			if !reflect.DeepEqual(got, want) {
				b.Fatalf("%s/%s: decode disagrees with encoding/json", c.name, l.name)
			}
			b.Run(c.name+"/"+l.name, func(b *testing.B) {
				b.SetBytes(int64(len(c.data)))
				b.ReportAllocs()
				for b.Loop() {
					v := c.mk()
					if err := l.f(c.data, v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkSMLMarshal(b *testing.B) {
	libs := []struct {
		name string
		f    func(any) ([]byte, error)
	}{
		{"ours", func(v any) ([]byte, error) { return ours.Marshal(v) }},
		{"sonic", func(v any) ([]byte, error) { return sonic.ConfigStd.Marshal(v) }},
		{"goccy", func(v any) ([]byte, error) { return goccy.Marshal(v) }},
		{"segmentio", func(v any) ([]byte, error) { return segjson.Marshal(v) }},
		{"jsoniter", func(v any) ([]byte, error) { return jsoniterStd.Marshal(v) }},
		{"stdlib", func(v any) ([]byte, error) { return json.Marshal(v) }},
	}
	for _, c := range smlCases() {
		v := c.mk()
		if err := json.Unmarshal(c.data, v); err != nil {
			b.Fatal(err)
		}
		want, err := json.Marshal(v)
		if err != nil {
			b.Fatal(err)
		}
		for _, l := range libs {
			out, err := l.f(v)
			if err != nil {
				b.Fatalf("%s/%s: %v", c.name, l.name, err)
			}
			if string(out) != string(want) {
				b.Fatalf("%s/%s: output differs from encoding/json", c.name, l.name)
			}
			b.Run(c.name+"/"+l.name, func(b *testing.B) {
				b.SetBytes(int64(len(want)))
				b.ReportAllocs()
				for b.Loop() {
					if _, err := l.f(v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// THE MARSHAL DIVISOR IS THE RE-ENCODED OUTPUT, AND ITS SIZE IS THE PAYLOAD
// STRUCT'S SHAPE.
//
// `BenchmarkSMLMarshal` divides by `len(want)` — the bytes encoding/json
// produces from the decoded fixture — and that is correct behaviour: a marshal
// benchmark measures the encoder over the document the encoder writes, not
// over the one the fixture happens to hold. It is also a SECOND DIVISOR that
// nothing pinned. 134, 186 and 2616 are the three numbers, and none of them is
// a property of the fixture files: they are properties of `SmallPayload`,
// `MediumPayload` and `LargePayload` in sml_fixtures.go, which decide which
// fields survive a decode/encode round trip.
//
// Adding one emitted field to `SmallPayload` takes 134 to 180 — every `small`
// marshal bar on marshal-throughput.svg up about 34% — with every gate in
// tools/benchchart green, because the SOURCE still says `int64(len(want))` and
// no snapshot pin reads a marshal row. The check has to live here, where the
// number can be computed.
//
// The precedent is one file over: selectivity_test.go's
// TestTheDepthFixturesAreTheSizesTheRecordQuotes pins `len(depthDoc(256)) ==
// 1543` for exactly the same reason, and for exactly the same class of
// fixture-shaped divisor.
func TestTheSMLMarshalDivisorsAreTheSizesTheGatesQuote(t *testing.T) {
	want := map[string]int{"small": 134, "medium": 186, "large": 2616}
	seen := map[string]bool{}
	for _, c := range smlCases() {
		v := c.mk()
		if err := json.Unmarshal(c.data, v); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		seen[c.name] = true
		w, ok := want[c.name]
		if !ok {
			t.Errorf("smlCases has a %q row and this gate does not pin the "+
				"size BenchmarkSMLMarshal divides by for it", c.name)
			continue
		}
		if len(out) != w {
			t.Errorf("BenchmarkSMLMarshal/%s divides by len(want) = %d and "+
				"this gate pins %d. The payload struct's shape decides that "+
				"number, so a field added to or removed from the %s payload "+
				"struct in sml_fixtures.go moves every %s marshal bar on "+
				"marshal-throughput.svg with the benchmark source untouched",
				c.name, len(out), w, c.name, c.name)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("this gate pins the marshal divisor for %q and smlCases "+
				"no longer has that row; its bars are gone from the figure", name)
		}
	}
}
