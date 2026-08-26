package bench

import (
	"encoding/json"
	"testing"

	sonic "github.com/bytedance/sonic"
	goccy "github.com/goccy/go-json"
	ours "github.com/sebishogun/simdjson"
	segjson "github.com/segmentio/encoding/json"
)

func BenchmarkMarshalIndentRow(b *testing.B) {
	data := loadCorpus(b, "twitter")
	var v tSearch
	if err := json.Unmarshal(data, &v); err != nil {
		b.Fatal(err)
	}
	want, err := json.MarshalIndent(&v, "", "  ")
	if err != nil {
		b.Fatal(err)
	}
	got, err := ours.MarshalIndent(&v, "", "  ")
	if err != nil {
		b.Fatal(err)
	}
	if string(got) != string(want) {
		b.Fatalf("outputs differ at %d vs %d bytes", len(got), len(want))
	}
	// `indent/` SAYS WHICH OPERATION THIS IS. Without it every row here is
	// `BenchmarkMarshalIndentRow/<lib>`, which the chart mapper reads as the
	// same cell as `BenchmarkMarshalStruct/<lib>` — a plain marshal — and one
	// of the two wins on run order. It drew stdlib at 9.6394x when the
	// like-for-like number is 3.4183x. See tools/benchchart/map.go.
	run := func(name string, f func() ([]byte, error)) {
		b.Run("indent/"+name, func(b *testing.B) {
			out, err := f()
			if err != nil {
				b.Fatal(err)
			}
			if string(out) != string(want) {
				b.Fatalf("%s differs from encoding/json", name)
			}
			b.SetBytes(int64(len(out)))
			for b.Loop() {
				if _, err := f(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	run("ours", func() ([]byte, error) { return ours.MarshalIndent(&v, "", "  ") })
	run("sonic", func() ([]byte, error) { return sonic.ConfigStd.MarshalIndent(&v, "", "  ") })
	run("goccy", func() ([]byte, error) { return goccy.MarshalIndent(&v, "", "  ") })
	run("segmentio", func() ([]byte, error) { return segjson.MarshalIndent(&v, "", "  ") })
	run("stdlib", func() ([]byte, error) { return json.MarshalIndent(&v, "", "  ") })
}
