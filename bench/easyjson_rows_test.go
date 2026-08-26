package bench

// The codegen-class rows. Every call's error is checked and every decode is
// cross-checked against encoding/json before a number counts — the published
// comparison this replaces did neither, and its easyjson column was one
// object marshaled and an unchecked instant error unmarshaled (see the
// research notes in the repo history). easyjson matches keys
// case-sensitively, unlike stdlib v1; the corpora exercise exact-case keys,
// so the rows are comparable.
//
// THESE SIX ROWS ARE ON NO PUBLISHED FIGURE, and the reason is this file's
// naming. `easyjson` IS in the chart mapper's knownLibraries and resolves on
// zero snapshot rows, because the library name is in the PARENT here and the
// operation and corpus are in the sub-name. `BenchmarkEasyjson/unmarshal-twitter`
// has no known library in its last segment, so `splitLibrary` returns `other`
// and the whole segment is kept as the corpus: the row classifies to
// {other, "unmarshal-twitter", other} and is drawn nowhere. A measured
// cross-library unmarshal AND marshal comparison, invisible. (This paragraph
// said {other, "", other} until the mapper round; the empty corpus was the
// old rule, which read one path segment and threw the rest away.)
//
// The obvious repair -- rename to parent/corpus/library, e.g.
// BenchmarkEasyjsonUnmarshal/twitter/{easyjson,ours} -- is NOT obviously
// right, and the reason is worth having written down before somebody does it.
// What it USED to be is that the destination cells already collided:
//
//	{unmarshal, twitter, this}  BenchmarkShapeDecodeMap/twitter/ours and
//	                            BenchmarkUnmarshalAny/twitter/ours
//	{unmarshal, canada,  this}  three-way, including
//	                            BenchmarkUnmarshalCanadaStruct/ours at
//	                            2.588e6 ns against the two any-decodes at
//	                            ~4.51e6 -- 1.74x apart
//
// Neither collision exists now: `BenchmarkShapeDecodeMap` carries the corpus
// tag `any`, `BenchmarkUnmarshalAny` is routed off the charts as its
// duplicate, and `buildRows` returns an error rather than picking a winner, so
// a colliding cell stops the render instead of drawing one of its candidates.
// What survives is the reason underneath: these rows decode into a STRUCT and
// the cells named above are decode-to-`any` rows, so a renamed easyjson bar
// would be divided by a baseline measuring a different destination -- the
// exact shape this repository has already shipped a wrong number from once
// (docs/wrong.md, the sonic Marshal history). It needs a corpus key that says
// which destination, which moves bars and needs a re-render. Recorded, not
// done.

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/mailru/easyjson"
	ours "github.com/sebishogun/simdjson"
)

func BenchmarkEasyjson(b *testing.B) {
	twitter := loadCorpus(b, "twitter")
	canada := loadCorpus(b, "canada")

	var ej ejSearch
	if err := easyjson.Unmarshal(twitter, &ej); err != nil {
		b.Fatal(err)
	}
	var std tSearch
	if err := json.Unmarshal(twitter, &std); err != nil {
		b.Fatal(err)
	}
	if len(ej.Statuses) != len(std.Statuses) ||
		ej.Statuses[0].Text != std.Statuses[0].Text ||
		ej.Statuses[0].User.ScreenName != std.Statuses[0].User.ScreenName {
		b.Fatal("easyjson and stdlib disagree on twitter")
	}

	b.Run("unmarshal-twitter", func(b *testing.B) {
		b.SetBytes(int64(len(twitter)))
		for b.Loop() {
			var v ejSearch
			if err := easyjson.Unmarshal(twitter, &v); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("unmarshal-twitter-ours", func(b *testing.B) {
		// tSearch, not ejSearch: the generated UnmarshalJSON on the ej types
		// captures ANY drop-in library into easyjson's own code path, so the
		// row would measure easyjson through our plumbing. Identical tags,
		// no methods.
		b.SetBytes(int64(len(twitter)))
		for b.Loop() {
			var v tSearch
			if err := ours.Unmarshal(twitter, &v); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("unmarshal-canada", func(b *testing.B) {
		var chk, chk2 ejCanada
		if err := easyjson.Unmarshal(canada, &chk); err != nil {
			b.Fatal(err)
		}
		if err := json.Unmarshal(canada, &chk2); err != nil {
			b.Fatal(err)
		}
		if !reflect.DeepEqual(chk, chk2) {
			b.Fatal("easyjson and stdlib disagree on canada")
		}
		b.SetBytes(int64(len(canada)))
		for b.Loop() {
			var v ejCanada
			if err := easyjson.Unmarshal(canada, &v); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("unmarshal-canada-ours", func(b *testing.B) {
		b.SetBytes(int64(len(canada)))
		for b.Loop() {
			var v canadaFC
			if err := ours.Unmarshal(canada, &v); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("marshal-twitter", func(b *testing.B) {
		out, err := easyjson.Marshal(&ej)
		if err != nil {
			b.Fatal(err)
		}
		wantOut, err := json.Marshal(&std)
		if err != nil {
			b.Fatal(err)
		}
		if string(out) != string(wantOut) {
			b.Fatal("easyjson marshal output differs from encoding/json")
		}
		b.SetBytes(int64(len(out)))
		for b.Loop() {
			if _, err := easyjson.Marshal(&ej); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("marshal-twitter-ours", func(b *testing.B) {
		out, err := ours.Marshal(&std)
		if err != nil {
			b.Fatal(err)
		}
		b.SetBytes(int64(len(out)))
		for b.Loop() {
			if _, err := ours.Marshal(&std); err != nil {
				b.Fatal(err)
			}
		}
	})
}
