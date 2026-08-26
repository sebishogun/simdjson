package bench

// Two shapes the tables never measured: SELECTIVITY and DEPTH.
//
// Real callers decode a few fields out of many: an API returns eighty fields
// and the struct declares eight, so a large part of the cost is SKIPPING --
// walking a value to find where it ends and storing nothing.
//
// Six existing rows already REACH that path, which an earlier version of this
// comment denied. A `panic` planted in decoder.go's `case !found:` fires from
// BenchmarkUnmarshalCitmStruct (10,329 keys skipped per decode),
// BenchmarkUnmarshalStruct and BenchmarkUnmarshalScanned on twitter (~3,978),
// BenchmarkSMLUnmarshal at medium and large, BenchmarkParallelTwitterStruct,
// and the unmarshal-twitter-ours row. What none of them do is VARY it: each is
// one document with one destination, so the skip is a fixed fraction of a fixed
// row and no table shows what happens as that fraction moves. (The corpus sweep
// genuinely cannot reach it -- it decodes to `any`, which wants every field.)
//
// So this is a controlled sweep, not a first measurement: selectivity is the
// only axis that varies, and the skipped values are chosen adversarially.
//
// Selectivity is swept by holding the destination struct at eight fields and
// widening the document underneath it: 8 (nothing skipped) to 512 (98% of the
// document skipped). The skipped fields cycle through the four shapes a
// skipper has to handle differently -- escaped string, number, array, nested
// object -- because a skipper that special-cases only flat scalars would look
// good on a document that only has them.
//
// Depth is swept separately because it is the other axis a structural index
// prices differently from a recursive descent: the index is flat and depth
// costs it nothing, while a descent pays a stack frame per level.
//
// BenchmarkSelectivity cross-checks every library's decoded struct against
// stdlib's before timing, because a skip that silently drops a wanted field is
// fast and wrong. BenchmarkDepth compares with reflect.DeepEqual -- its
// destination is `any`, which is not comparable with ==, and for a while it
// only checked that the error was nil, which any wrong answer also satisfies.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	sonic "github.com/bytedance/sonic"
	goccy "github.com/goccy/go-json"
	ours "github.com/sebishogun/simdjson"
)

// selNarrow is the destination for every selectivity row: eight fields, always
// f0..f7, whatever the document's width.
type selNarrow struct {
	F0 string `json:"f0"`
	F1 int64  `json:"f1"`
	F2 bool   `json:"f2"`
	F3 string `json:"f3"`
	F4 int64  `json:"f4"`
	F5 bool   `json:"f5"`
	F6 string `json:"f6"`
	F7 int64  `json:"f7"`
}

// selDoc builds an object of n fields named f0..f(n-1).
//
// The first eight are the ones selNarrow declares, in its types. The rest are
// the skip work, cycling through the four shapes that a value-skipper has to
// treat differently. The escaped string is deliberate: a skipper that scans for
// the closing quote without honouring backslashes ends the string early, and a
// document with no escapes never catches it.
func selDoc(n int) []byte {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:", fmt.Sprintf("f%d", i))
		switch {
		case i < 8:
			// Period 3, matching selNarrow's own string/int64/bool cycle.
			switch i % 3 {
			case 0:
				fmt.Fprintf(&b, "%q", fmt.Sprintf("value-%d", i))
			case 1:
				fmt.Fprintf(&b, "%d", i*1000+7)
			case 2:
				b.WriteString("true")
			}
		default:
			switch i % 4 {
			case 0:
				fmt.Fprintf(&b, "%q", fmt.Sprintf("sk\\\"ip\\n%d", i))
			case 1:
				fmt.Fprintf(&b, "%d.%d", i, i)
			case 2:
				fmt.Fprintf(&b, "[%d,%d,%d,%d]", i, i+1, i+2, i+3)
			case 3:
				fmt.Fprintf(&b, `{"a":%d,"b":"x%d","c":[true,null]}`, i, i)
			}
		}
	}
	b.WriteByte('}')
	return []byte(b.String())
}

var selWidths = []int{8, 32, 128, 512}

type unmarshaler struct {
	lib string
	f   func([]byte, any) error
}

var unmarshalers = []unmarshaler{
	{"ours", func(d []byte, v any) error { return ours.Unmarshal(d, v) }},
	{"sonic", func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }},
	{"goccy", func(d []byte, v any) error { return goccy.Unmarshal(d, v) }},
	{"stdlib", func(d []byte, v any) error { return json.Unmarshal(d, v) }},
}

func BenchmarkSelectivity(b *testing.B) {
	for _, n := range selWidths {
		data := selDoc(n)
		var want selNarrow
		if err := json.Unmarshal(data, &want); err != nil {
			b.Fatalf("width %d: %v", n, err)
		}
		// The eight wanted fields must survive every width, or the row is
		// timing a skipper that ate them.
		if want.F0 == "" || want.F7 == 0 || !want.F2 {
			b.Fatalf("width %d: stdlib itself decoded nothing: %+v", n, want)
		}
		for _, l := range unmarshalers {
			var got selNarrow
			if err := l.f(data, &got); err != nil {
				b.Fatalf("%s width %d: %v", l.lib, n, err)
			}
			if got != want {
				b.Fatalf("%s width %d: %+v != %+v", l.lib, n, got, want)
			}
			b.Run(fmt.Sprintf("w%d/%s", n, l.lib), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for b.Loop() {
					var v selNarrow
					if err := l.f(data, &v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// depthDoc nests one object d levels deep with a scalar at the bottom.
//
// Total bytes stay small and nearly constant per level, so a row that grows
// faster than linearly in d is paying for the nesting itself rather than for
// the input.
func depthDoc(d int) []byte {
	var b strings.Builder
	for i := 0; i < d; i++ {
		b.WriteString(`{"n":`)
	}
	b.WriteString(`{"v":1}`)
	for i := 0; i < d; i++ {
		b.WriteByte('}')
	}
	return []byte(b.String())
}

var depths = []int{4, 16, 64, 256}

func BenchmarkDepth(b *testing.B) {
	for _, d := range depths {
		data := depthDoc(d)
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			b.Fatalf("depth %d: %v", d, err)
		}
		for _, l := range unmarshalers {
			var got any
			if err := l.f(data, &got); err != nil {
				b.Fatalf("%s depth %d: %v", l.lib, d, err)
			}
			if !reflect.DeepEqual(got, want) {
				b.Fatalf("%s depth %d decoded a different document than "+
					"encoding/json", l.lib, d)
			}
			b.Run(fmt.Sprintf("d%d/%s", d, l.lib), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for b.Loop() {
					var v any
					if err := l.f(data, &v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// The depth row that measures what the depth axis is FOR.
//
// BenchmarkDepth decodes to `any`, and at d256 that is 519 allocations and
// 89,072 B for a 1,543-byte document (`depthDoc(256)`, asserted below; the
// figure was written as "1.8 KB" and no fixture produces that): all four
// libraries converge on the allocator and
// `ours` and `stdlib` land within 3% of each other. It measures map
// construction per level, not the thing the comment at the top of this file
// claims -- "the index is flat and depth costs it nothing, while a descent pays
// a stack frame per level". Kept, because decode-to-any at depth is a real
// shape and a flat ratio is only known to be flat while something measures it.
//
// This is the row that isolates the axis: `Valid` allocates nothing and does
// nothing but walk, so a library whose cost grows with nesting shows it here
// with no allocator in the way.
func BenchmarkDepthValid(b *testing.B) {
	for _, d := range depths {
		data := depthDoc(d)
		if !json.Valid(data) {
			b.Fatalf("depth %d: the fixture is not valid JSON", d)
		}
		for _, l := range []struct {
			lib string
			f   func([]byte) bool
		}{
			{"ours", ours.Valid},
			{"sonic", func(d []byte) bool { return sonic.ConfigStd.Valid(d) }},
			{"goccy", goccyValidIsADecode}, // see goccyvalid_test.go: this is a decode
			{"stdlib", json.Valid},
		} {
			if !l.f(data) {
				b.Fatalf("%s called depth %d invalid", l.lib, d)
			}
			b.Run(fmt.Sprintf("d%d/%s", d, l.lib), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for b.Loop() {
					if !l.f(data) {
						b.Fatal("invalid")
					}
				}
			})
		}
	}
}

// EVERY LIBRARY DECODES THE SAME EIGHT FIELDS AT EVERY WIDTH.
//
// This check lives inside `BenchmarkSelectivity` too, and there it only runs
// under `-bench` -- so `go test ./bench/` proved nothing about it, and a
// library that started eating the wanted fields would be caught only by
// whoever next ran the benchmarks.
//
// It is the check that makes the timings mean anything: the whole point of the
// sweep is that the eight named fields survive while the surrounding width
// grows, so a decoder that dropped them would look fast for the wrong reason.
func TestEveryLibraryDecodesTheSameFieldsAtEveryWidth(t *testing.T) {
	for _, n := range selWidths {
		data := selDoc(n)
		var want selNarrow
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatalf("width %d: %v", n, err)
		}
		if want.F0 == "" || want.F7 == 0 || !want.F2 {
			t.Fatalf("width %d: stdlib itself decoded nothing: %+v", n, want)
		}
		for _, l := range unmarshalers {
			var got selNarrow
			if err := l.f(data, &got); err != nil {
				t.Errorf("%s width %d: %v", l.lib, n, err)
				continue
			}
			if got != want {
				t.Errorf("%s width %d decoded %+v, stdlib decoded %+v. The "+
					"sweep times a decoder that keeps the eight wanted fields "+
					"while the width around them grows; one that drops them is "+
					"fast for the wrong reason", l.lib, n, got, want)
			}
		}
	}
}

// THE ARRAY-NESTED DEPTH FIXTURE, WHICH THE RECORD QUOTED AND THE TREE DID NOT
// HAVE.
//
// `docs/wrong.md` ("The router that reads a bracket as a number") and roadmap
// candidate 8 both quote a four-row cross-library table measured on
// `[[[...1...]]]` at the same depths as `depthDoc` -- 2x slower than stdlib,
// 3.6x slower than sonic, 6.34 ns/byte against 0.98 on the object form. The
// object fixture is committed; the array one was built by hand and thrown
// away, so the table could not be re-run. That is the same defect the round
// before this one wrote down as a lesson: a cross-library table worth citing
// is worth committing.
//
// Nothing here is a claim about speed. It is the fixture and the two rows that
// produce the table, so the next person to want the numbers runs a benchmark
// instead of rebuilding the document from a paragraph.
//
// The mechanism the table is about: `numberDense` (valid.go) counts
// "0123456789.+-eE,[]", so a document made only of brackets scores 100%
// number-ish and is routed away from the fused `JSONValid` kernel into the
// staged pipeline. `depthDoc` contains no bracket and is not number-dense at
// any depth; `arrDoc` is number-dense at every depth.
func arrDoc(d int) []byte {
	var b strings.Builder
	b.Grow(2*d + 1)
	for i := 0; i < d; i++ {
		b.WriteByte('[')
	}
	b.WriteByte('1')
	for i := 0; i < d; i++ {
		b.WriteByte(']')
	}
	return []byte(b.String())
}

// The two fixtures' sizes are load-bearing: every per-byte figure the record
// quotes is a measured ns divided by one of them, so a fixture that changed
// size would silently move numbers written down elsewhere.
func TestTheDepthFixturesAreTheSizesTheRecordQuotes(t *testing.T) {
	for _, c := range []struct {
		what string
		got  int
		want int
	}{
		{"depthDoc(256)", len(depthDoc(256)), 1543},
		{"arrDoc(256)", len(arrDoc(256)), 513},
	} {
		if c.got != c.want {
			t.Errorf("%s is %d bytes, and docs/wrong.md divides by %d. "+
				"Per-byte figures quoted there (0.98 ns on the object form, "+
				"6.34 on the array one) are derived from these sizes",
				c.what, c.got, c.want)
		}
	}
	for _, d := range depths {
		data := arrDoc(d)
		if !json.Valid(data) {
			t.Errorf("arrDoc(%d) is not valid JSON", d)
			continue
		}
		if got, want := len(data), 2*d+1; got != want {
			t.Errorf("arrDoc(%d) is %d bytes, want %d", d, got, want)
		}
		// The cross-library agreement check lives HERE, not inside
		// BenchmarkArrayDepth, because a check inside a benchmark body runs
		// only under -bench: that is how BenchmarkSelectivity's own check
		// came to prove nothing under `go test ./...` (docs/wrong.md).
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatalf("depth %d: %v", d, err)
		}
		for _, l := range unmarshalers {
			var got any
			if err := l.f(data, &got); err != nil {
				t.Errorf("%s depth %d: %v", l.lib, d, err)
				continue
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s decoded arrDoc(%d) differently from encoding/json",
					l.lib, d)
			}
		}
		for _, l := range []struct {
			lib string
			f   func([]byte) bool
		}{
			{"ours", ours.Valid},
			{"sonic", func(d []byte) bool { return sonic.ConfigStd.Valid(d) }},
			{"goccy", goccyValidIsADecode},
			{"stdlib", json.Valid},
		} {
			if !l.f(data) {
				t.Errorf("%s calls arrDoc(%d) invalid", l.lib, d)
			}
		}
	}
}

func BenchmarkArrayDepth(b *testing.B) {
	for _, d := range depths {
		data := arrDoc(d)
		var want any
		if err := json.Unmarshal(data, &want); err != nil {
			b.Fatalf("depth %d: %v", d, err)
		}
		for _, l := range unmarshalers {
			var got any
			if err := l.f(data, &got); err != nil {
				b.Fatalf("%s depth %d: %v", l.lib, d, err)
			}
			if !reflect.DeepEqual(got, want) {
				b.Fatalf("%s depth %d decoded a different document than "+
					"encoding/json", l.lib, d)
			}
			b.Run(fmt.Sprintf("d%d/%s", d, l.lib), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for b.Loop() {
					var v any
					if err := l.f(data, &v); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// The row the record's table is: `Valid` on the array form, against the same
// four libraries as BenchmarkDepthValid on the object form.
func BenchmarkArrayDepthValid(b *testing.B) {
	for _, d := range depths {
		data := arrDoc(d)
		if !json.Valid(data) {
			b.Fatalf("depth %d: the fixture is not valid JSON", d)
		}
		for _, l := range []struct {
			lib string
			f   func([]byte) bool
		}{
			{"ours", ours.Valid},
			{"sonic", func(d []byte) bool { return sonic.ConfigStd.Valid(d) }},
			{"goccy", goccyValidIsADecode}, // see goccyvalid_test.go: this is a decode
			{"stdlib", json.Valid},
		} {
			if !l.f(data) {
				b.Fatalf("%s called depth %d invalid", l.lib, d)
			}
			b.Run(fmt.Sprintf("d%d/%s", d, l.lib), func(b *testing.B) {
				b.SetBytes(int64(len(data)))
				b.ReportAllocs()
				for b.Loop() {
					if !l.f(data) {
						b.Fatal("invalid")
					}
				}
			})
		}
	}
}
