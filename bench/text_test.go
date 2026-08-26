package bench

import (
	"bytes"
	stdjson "encoding/json"
	"testing"

	sonic "github.com/bytedance/sonic"
	ours "github.com/sebishogun/simdjson"
)

func BenchmarkTextOps(b *testing.B) {
	// The full shape corpus: Compact and Indent had only ever been measured
	// on the three classics, and five of this session's wins came from
	// shapes no table had measured.
	for _, name := range shapeNames {
		src := loadCorpus(b, name)
		b.Run(name+"/Valid/ours", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if !ours.Valid(src) {
					b.Fatal("invalid")
				}
			}
		})
		b.Run(name+"/Valid/stdlib", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if !stdjson.Valid(src) {
					b.Fatal("invalid")
				}
			}
		})
		// NAMED FOR WHAT IT MEASURES. `goccy.Valid` is a full DECODE --
		// go-json's Valid calls its decoder and throws the value away
		// (json.go:352) -- so this row is not comparable with the other three
		// libraries' validators, which walk the bytes. At depth 256 it is
		// 1,036 allocs/op and 98,360 B/op where ours, sonic and stdlib are all
		// 0/0.
		//
		// This table was missed when the other two were renamed: the rename
		// went to `scale_test.go` and `small_test.go` and the claim "every
		// goccy.Valid call in the harness now goes through
		// goccyValidIsADecode" was written while three of five still did not.
		//
		// The last segment is `goccy-is-a-decode`, not `goccy-Valid-is-a-decode`:
		// the op already sits in the path (`/Valid/`), and repeating it in the
		// last segment gives the chart mapper an op SUFFIX, which routes this
		// one row to the validate family while its three neighbours stay in
		// "text".
		//
		// It does NOT land in the ShapeValid cells the published validate
		// figures are made of, which is what this comment said. Classified
		// both ways: `BenchmarkShapeValid/twitter/goccy-Valid-is-a-decode` is
		// {validate, "twitter", goccy}, and this row under that spelling is
		// {validate, "twitter/Valid", goccy} -- the corpus is the whole path
		// between the parent and the library, so the op segment stays in it.
		// The damage is a different shape and no smaller: twelve NEW cells,
		// one per shape, each a lone goccy bar in a corpus no other library
		// and no `this` baseline is measured on. They would draw on
		// validate-throughput.svg as twelve extra columns and on
		// validate-ratio.svg not at all, since buildRatioPlot drops a corpus
		// with no `this` row.
		b.Run(name+"/Valid/goccy-is-a-decode", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if !goccyValidIsADecode(src) {
					b.Fatal("invalid")
				}
			}
		})
		b.Run(name+"/Valid/sonic", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if !sonic.Valid(src) {
					b.Fatal("invalid")
				}
			}
		})

		var buf bytes.Buffer
		b.Run(name+"/Compact/ours", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				buf.Reset()
				if err := ours.Compact(&buf, src); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(name+"/Compact/stdlib", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				buf.Reset()
				if err := stdjson.Compact(&buf, src); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(name+"/Indent/ours", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				buf.Reset()
				if err := ours.Indent(&buf, src, "", "  "); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(name+"/Indent/stdlib", func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				buf.Reset()
				if err := stdjson.Indent(&buf, src, "", "  "); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
