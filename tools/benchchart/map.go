package main

import "strings"

// A benchmark name becomes {family, corpus, library}. The harness names
// sub-benchmarks by library (bench/decode_rows_test.go runs "ours", "sonic",
// "goccy", "stdlib", "jsoniter", "segmentio"; other files add fastjson, minio,
// gjson, sjson, easyjson, jsonv2) and sometimes by operation
// (BenchmarkCorpus/twitter/ours-Parse). The classifier reads the operation
// suffix first — it is the most reliable signal — then the parent prefix.
//
// THE CELL MUST BE UNIQUE PER BENCHMARK. `main.go`'s buildRows refuses to draw
// a cell two benchmarks write, because the bar would be whichever of them the
// runner happened to measure later. Everything below that looks like
// over-specification — the whole middle path as the corpus, the variant suffix
// kept, the per-parent corpus tags — exists to make that uniqueness hold
// rather than to make the labels pretty.

type row struct {
	Family  string
	Corpus  string
	Library string
}

var knownOps = map[string]string{
	"Parse":  "parse",
	"Scan":   "index",
	"Valid":  "validate",
	"Decode": "streaming",
	"Encode": "streaming",
	// Compact and Indent have no chart; "text" is not in main.go's
	// chartedFamilies, so a row whose VARIANT is one of them is classified
	// truthfully and drawn nowhere, which is the published figures' status
	// quo. BenchmarkTextOps names its op as a path SEGMENT, not a variant, and
	// the corpus keeps it (`twitter/Compact`); these two entries are here for
	// a future `ours-Compact` row.
	"Compact": "text",
	"Indent":  "text",
	// A LAZY PATH GET IS NOT A DOCUMENT OPERATION, and its MB/s is a number
	// the run never achieved: `gjson.Get(s, "meta.total")` stops at the first
	// match, and `b.SetBytes(len(data))` then divides the whole document by
	// 52.8 ns. That is the 22,155,773 MB/s row in compare-2026-08-22.json, and
	// it is not hypothetical either — the committed streaming-throughput.svg
	// has a Y axis that runs to 2e+07 because that bar won its cell, which
	// flattens every real throughput on the figure into the baseline.
	// Classified truthfully, drawn nowhere. bench/readme_test.go's jsonparser
	// row is the same operation and now carries the same suffix.
	"Get": "other",
}

// A library name here is an X-AXIS CATEGORY, and two rows mapping to the same
// one are one bar. `main.go` puts the library on the X axis
// (`p.NominalX(libOrder...)`) and the CORPUS in the legend
// (`p.Legend.Add(corpus, bar)`), on both renderers; this comment said "legend
// entry" until the round that checked it, which is the axis docs/wrong.md had
// already corrected for itself once and then wrote wrong three more times.
//
// `sonic-std` (sonic.ConfigStd, encoding/json-compatible) and `sonic`
// (sonic.Marshal, unsorted map keys) used to be ONE X category and therefore
// one bar, with the two configurations separated by nothing the reader could
// see and one of them winning on file order. A configuration is part of what
// the caller invokes, so it now qualifies the X category: `sonic` and
// `sonic-std` are two columns, as are `this` and `this-Fast`. See
// splitLibrary.
var knownLibraries = map[string]string{
	"ours":      "this",
	"sonic":     "sonic",
	"goccy":     "goccy",
	"stdlib":    "stdlib",
	"jsoniter":  "jsoniter",
	"segmentio": "segmentio",
	"fastjson":  "fastjson",
	"minio":     "minio",
	"gjson":     "gjson",
	"sjson":     "sjson",
	"easyjson":  "easyjson",
	"jsonv2":    "jsonv2",
	// buger/jsonparser, imported by bench/readme_test.go and missing from this
	// table, so its three rows were drawn in the shared `other` column of
	// streaming-throughput.svg — at 247,447 MB/s, next to a 22,155,773 MB/s
	// gjson bar. It is a real library with a real name.
	"jsonparser": "jsonparser",
}

// parentPrefixes maps a top-level benchmark prefix to the family its rows
// belong to, unless the operation suffix says otherwise.
var parentPrefixes = []struct{ prefix, family string }{
	{"BenchmarkUnmarshal", "unmarshal"},
	{"BenchmarkMarshal", "marshal"},
	{"BenchmarkStream", "streaming"},
	{"BenchmarkShapeValid", "validate"},
	{"BenchmarkShapeDecodeMap", "unmarshal"},
	{"BenchmarkColdStartUnmarshal", "unmarshal"},
	{"BenchmarkSMLUnmarshal", "unmarshal"},
	{"BenchmarkSMLMarshal", "marshal"},
	{"BenchmarkReadme", "streaming"},
	{"BenchmarkCorpus", "parse"},
	{"BenchmarkScale", "parse"},
	// BenchmarkSmall had no entry, so its rows fell to family "other" and were
	// never drawn. Its op suffix rescues the ones that have one; the bare rows
	// need this.
	{"BenchmarkSmall", "parse"},
	// TextOps rows go to "text" DELIBERATELY, all three ops. The /Valid/
	// table duplicates BenchmarkShapeValid — same corpora, same libraries,
	// and a different sonic configuration (sonic.Valid against
	// ConfigStd.Valid) — so routing it to "validate" writes a second value
	// into cells ShapeValid already owns and one of the two silently wins.
	// The published validate figures are ShapeValid's data and stay that way.
	{"BenchmarkText", "text"},
	// Selectivity decodes into a struct and Depth decodes to `any`; both are
	// unmarshal work (BenchmarkShapeDecodeMap sets the precedent for
	// decode-to-any). A first version said "parse", which would have drawn
	// decoders on the parse chart.
	{"BenchmarkSelectivity", "unmarshal"},
	// DepthValid and Depth overlap, and the longest match decides: classify
	// DepthValid by the Depth prefix and four validators land in the unmarshal
	// family, colliding with BenchmarkDepth's own d4..d256 cells, the later of
	// the two in the snapshot silently winning. This pair used to depend on
	// being written in this order; it no longer does.
	{"BenchmarkDepthValid", "validate"},
	{"BenchmarkDepth", "unmarshal"},
	// The array-nested twins of the two above: same depths, `[[[...1...]]]`
	// instead of `{"n":{"n":...}}`. They exist because the record quotes a
	// table built on that fixture and the fixture was not kept.
	{"BenchmarkArrayDepthValid", "validate"},
	{"BenchmarkArrayDepth", "unmarshal"},
	// A DUPLICATE, ROUTED OFF THE CHARTS ON PURPOSE.
	//
	// BenchmarkUnmarshalAny (bench/unmarshal_test.go:16) and
	// BenchmarkShapeDecodeMap (bench/shapes_test.go:47) decode the SAME twelve
	// shapes into `any` with the SAME four libraries. That is 48 charted cells
	// written twice, the largest single block of collisions in either
	// committed snapshot, and which of the pair was drawn was file order.
	//
	// ShapeDecodeMap is the one kept: it cross-checks every library's result
	// against encoding/json before timing, and it runs sonic under ConfigStd
	// like every other stdlib-compatible row in the suite, where UnmarshalAny
	// runs the default config. The rows are still measured and still in the
	// snapshot; they are not drawn twice.
	{"BenchmarkUnmarshalAny", "other"},
	// ONE LIBRARY EACH, so a cross-library ratio has nothing to divide.
	//
	// BenchmarkStreamDecodeLong (bench/streamlong_test.go:22) and
	// BenchmarkMarshalMapAllocs (bench/maps_test.go:152) call `ours` and
	// nothing else, and their sub-names are `field=64` and nothing at all — no
	// library segment, because there is only one library. They were drawn in
	// the shared `other` column, which is where a reader looks for a rival:
	// three bars of OUR stream decoder and one allocation count, on
	// streaming-throughput.svg and marshal-throughput.svg, under a label that
	// means "not this library". They are scaling and allocation studies and
	// they belong in the tables.
	{"BenchmarkStreamDecodeLong", "other"},
	{"BenchmarkMarshalMapAllocs", "other"},
	// TWO TABLES THE MARSHAL FIGURE CANNOT HOLD, and never held.
	//
	// BenchmarkMarshalMap (72 rows) and BenchmarkMarshalDecoded (72 rows)
	// marshal maps and decoded documents; BenchmarkMarshalStruct, SMLMarshal
	// and MarshalIndentRow marshal Go values. Four tables, 183 distinct cells,
	// one 8x5-inch grouped bar chart. Drawn honestly that is 41 legend series
	// against 18 x-axis categories and the bars come out a fifth of a
	// millimetre wide — rendered and looked at, not assumed.
	//
	// The published figure "fitted" only because the mapper collapsed them:
	// 36 MarshalDecoded rows into the two bars `sorted` and `unsorted`, 36
	// MarshalMap rows into four bars `n=4`..`n=256`, each bar the row the
	// shuffle put last. Routing them here removes six bars that stood for 144
	// measurements, and no bar that was ever its own measurement. The rows
	// stay in the snapshot and in the tables.
	//
	// What they are owed is their own figure pair, which is a new file in
	// docs/figures and a new README embed. Recorded in docs/wrong.md.
	{"BenchmarkMarshalMap", "other"},
	{"BenchmarkMarshalDecoded", "other"},
}

// legacyRowOps carries a bench/ RENAME BACKWARDS over the committed snapshots.
//
// A rename in bench/ only reaches names measured after it. The snapshots in
// docs/bench/ hold the old ones and are re-rendered every time a figure is
// regenerated, so a rename that fixes the next run leaves the two committed
// files classifying the old way — which is how a wrong bar survives its own
// fix. parentCorpusTags handles that for a whole parent; this handles it for
// one library's row inside a parent.
//
// The only entry is bench/readme_test.go's jsonparser row, now
// `n=%d/jsonparser-Get` because `jsonparser.GetFloat` is a lazy path lookup
// like `gjson-Get` beside it — it stops at the first match while SetBytes
// claims the whole document, and its 247,447 MB/s is a rate nothing ran at.
// TestEveryLegacyRowOpStillMatchesASnapshotRow goes red when no committed
// snapshot has the old name any more.
var legacyRowOps = map[[2]string]string{
	{"BenchmarkReadme", "jsonparser"}: "Get",
}

// parentCorpusTags names WHAT A PARENT MEASURES when its sub-benchmark names
// do not, and prefixes that to the corpus.
//
// It exists because two parents can produce identical sub-names over identical
// libraries while measuring different operations or different fixtures, and
// the drawn bar was then decided by file order:
//
//	BenchmarkMarshalIndentRow/stdlib   490,925 ns   an INDENTED marshal
//	BenchmarkMarshalStruct/stdlib      114,512 ns   a plain marshal
//
// Both were {marshal, "", stdlib}. On compare-2026-08-08.json the indented row
// won the stdlib, segmentio and sonic cells while the plain
// `MarshalStruct/ours-opts=both` won the `this` cell that divides them, and
// every one of those three bars was drawn 2.820x too tall — 140406/49790, the
// same factor on all three, which is what an operation mismatch in the
// denominator looks like. maxRatio came from that column, so the mismatch also
// set Y.Max for the whole figure.
//
// A tag is applied idempotently: if the first path segment already equals the
// tag the tag is not repeated. That is what lets bench/ ALSO carry the segment
// in the name (`BenchmarkMarshalIndentRow/indent/stdlib`) without the corpus
// becoming "indent/indent" — the committed snapshots hold the old names and
// the next run writes the new ones, and both must land in the same cell or the
// figures move for no measured reason.
var parentCorpusTags = map[string]string{
	// An indented marshal is not a plain one; 3.5x of work separates them.
	"BenchmarkMarshalIndentRow": "indent",
	// Decode and encode in one family, under one library name.
	"BenchmarkStreamDecode": "decode",
	"BenchmarkStreamEncode": "encode",
	// First-call cost against steady state: 118x apart on stdlib.
	"BenchmarkColdStartUnmarshal": "coldstart",
	// Decode-to-`any`, in a family whose title says "into struct". It shares
	// citm and canada with BenchmarkUnmarshalCitmStruct and
	// BenchmarkUnmarshalCanadaStruct, which decode into a struct and are 2x
	// faster for it.
	"BenchmarkShapeDecodeMap": "any",
	// `[[[...1...]]]` against `{"n":{"n":...}}` at the same depths: same
	// sub-names, same libraries, different fixture.
	"BenchmarkArrayDepth":      "array",
	"BenchmarkArrayDepthValid": "array",
	// THE CORPUS THAT WAS AN EMPTY LEGEND ENTRY.
	//
	// These four load twitter and say so nowhere in their names, so their rows
	// keyed on "" — and `p.Legend.Add("", bar)` draws a colour swatch with
	// nothing beside it. unmarshal-ratio.svg had 17 series and 16 readable
	// labels; marshal-ratio.svg 10 and 9. The unlabelled swatch was the series
	// carrying the worst collision on the figure.
	"BenchmarkMarshalStruct":          "twitter",
	"BenchmarkMarshalStructGenerated": "twitter", // genrow_test.go:21, twitter
	"BenchmarkUnmarshalStruct":        "twitter",
	"BenchmarkUnmarshalScanned":       "twitter",
	// Marshalling a DECODED document (`any`) is not marshalling a struct, and
	// both cover twitter. Without this they share the twitter legend entry
	// across two different operations.
	"BenchmarkMarshalDecoded": "decoded",
}

// splitLibrary reads the library out of a benchmark's last path segment and
// returns everything else in it as the VARIANT.
//
// The old rule was `strings.LastIndexByte(last, '-')`, library before the dash
// and operation after it. It got three shapes wrong, all of them silently:
//
//	unsorted-ours                     library "unsorted" -> `other`
//	ours-generated-MarshalTo          library "ours-generated" -> `other`
//	sonic-default-NOT-comparable      library "sonic-default-NOT" -> `other`
//
// 24 of the 26 rows in the `other` X category on marshal-*.svg were
// `unsorted-<lib>` rows whose library is right there in the name. Three passes,
// in order, because each later one is looser than the one before:
//
//  1. the whole segment (`goccy-decode` can be its own X category);
//  2. the longest dash-prefix (`sonic-std` -> sonic, variant `std`);
//  3. any dash-separated field (`unsorted-ours` -> this, variant `unsorted`).
//
// The variant is what the old rule threw away, and throwing it away is what
// made nine measurements of `ours` under different option sets one bar.
func splitLibrary(seg string) (lib, variant string) {
	if l, ok := knownLibraries[seg]; ok {
		return l, ""
	}
	fields := strings.Split(seg, "-")
	// Longest dash-prefix. A library whose own name contains a dash has to be
	// matched before its first field is, or `goccy-decode-Valid` reads as
	// goccy with the variant `decode-Valid` and loses the op.
	//
	// THIS PASS IS DEFENSIVE AND CURRENTLY UNEXERCISED. No key in
	// knownLibraries contains a dash, so `strings.Join(fields[:n], "-")` for
	// n>1 can never match and the loop only ever succeeds at n=1, which is
	// what the pass below would have done anyway. Measured: reversing it to
	// shortest-first compiles, every gate stays green and 0 of the 10 SVGs
	// differ. It is here for the first `go-json`-style name added to the
	// table, which would otherwise be read as library `go` with the variant
	// `json`; delete it and that name breaks silently.
	for n := len(fields) - 1; n >= 1; n-- {
		if l, ok := knownLibraries[strings.Join(fields[:n], "-")]; ok {
			return l, strings.Join(fields[n:], "-")
		}
	}
	// Any field. The library is not always first: maps_test.go writes
	// `unsorted-ours`.
	for i, f := range fields {
		if l, ok := knownLibraries[f]; ok {
			rest := append(append([]string{}, fields[:i]...), fields[i+1:]...)
			return l, strings.Join(rest, "-")
		}
	}
	return "other", seg
}

func classify(name string) row {
	rest := strings.TrimPrefix(name, "Benchmark")
	segs := strings.Split(rest, "/")

	// The library slot is the last path segment, and only when there IS one:
	// `BenchmarkMarshalMapAllocs` has no sub-benchmark, and reading its own
	// name as a library slot would make "MarshalMapAllocs" a corpus.
	lib, variant := "other", ""
	if len(segs) >= 2 {
		last := segs[len(segs)-1]

		// `-is-a-decode` NAMES WHAT A ROW MEASURES, and is stripped before the
		// library split.
		//
		// `goccy-Valid-is-a-decode` exists because go-json's `Valid` runs its
		// decoder and throws the value away, so that row is not comparable
		// with the other libraries' validators. The name says so. Without this
		// strip the split gives library `goccy` and variant
		// `Valid-is-a-decode`, which is not a known op, so the row keeps its
		// parent's family (`BenchmarkSmall` -> parse) and a validator is drawn
		// on the parse chart. The version before this one split at the last
		// `-`, got library `goccy-Valid-is-a`, and silently DELETED the
		// `BenchmarkSmall/*/goccy-Valid` bars from
		// docs/figures/validate-throughput.svg, which README.md embeds.
		//
		// A rename must not delete a row from a published figure. See
		// TestEveryHarnessBenchmarkNameClassifies.
		//
		// The disclosure the strip removes is restored on the FIGURE, not
		// here: main.go's familyXLabels puts it under the x axis of both
		// validate charts, because every goccy row in that family goes through
		// bench/goccyvalid_test.go's goccyValidIsADecode and an SVG travels on
		// its own once anyone links to it. Putting it in the corpus key
		// instead would split the goccy column off from the shapes every other
		// library shares, which is a worse chart for the same fact.
		last = strings.TrimSuffix(last, "-is-a-decode")

		lib, variant = splitLibrary(last)
		if variant == "" {
			if op, ok := legacyRowOps[[2]string{"Benchmark" + segs[0], lib}]; ok {
				variant = op
			}
		}
	}

	// THE CORPUS IS THE WHOLE PATH BETWEEN THE PARENT AND THE LIBRARY.
	//
	// It used to be `segs[len-2]` alone, one segment, everything above it
	// discarded — so `BenchmarkMarshalMap/int/n=16/ours` and
	// `BenchmarkMarshalMap/struct/n=16/ours` were one bar, and 30 of the 92
	// colliding charted cells in compare-2026-08-08.json were that.
	//
	// AN OPERATION SEGMENT IS KEPT, because the whole path is the key.
	// `BenchmarkTextOps/twitter/Valid/ours` names the op as a path segment.
	// Reading only `segs[len-2]` made the op the corpus, so every shape's
	// /Valid/ row collapsed into one key per library — 48 rows into 4 cells —
	// and the fix at the time was to skip op segments, which collapsed the
	// three ops instead: Compact, Indent and Valid all keyed on the shape, 96
	// rows into 24 cells, still one silent winner each. With the full path as
	// the key the corpus is `twitter/Valid` and all three are distinct.
	tag := parentCorpusTags["Benchmark"+segs[0]]
	var parts []string
	if tag != "" {
		parts = append(parts, tag)
	}
	mid := segs[1:max(len(segs)-1, 1)]
	if tag != "" && len(mid) > 0 && mid[0] == tag {
		mid = mid[1:] // the name already carries the tag; do not repeat it
	}
	// A PATH SEGMENT STAYS IN THE CORPUS EVEN WHEN IT NAMES A CONFIGURATION.
	// `MarshalDecoded/twitter/sorted/ours` sweeps map-key ordering, and moving
	// `sorted` to the x axis (`this-sorted`, `stdlib-sorted`) was measured and
	// reverted: the ratio chart divides each corpus by the `this` cell of that
	// corpus, corpus `decoded/twitter` then has no plain `this` at all, and
	// buildRatioPlot drops a corpus with no baseline — 72 measured rows
	// vanished from marshal-ratio.svg with nothing to say they had.
	parts = append(parts, mid...)
	corpus := strings.Join(parts, "/")

	// The variant qualifies the LIBRARY, not the corpus: `ours-Fast`,
	// `ours-opts=none`, `sonic-std`, `unsorted-ours` are eight ways of calling
	// two libraries, and folding them into the corpus would put eight legend
	// entries on a chart whose x axis is the thing that actually differs.
	// `ours-Parse` is not one of them — a known op selects the FAMILY and is
	// consumed there.
	//
	// A row whose library could not be read keeps its whole last segment in the
	// corpus instead: `BenchmarkStreamDecodeLong/field=64` names a fixture, not
	// a library, and `other-field=64` would be an x-axis category of one.
	if variant != "" && knownOps[variant] == "" {
		if lib == "other" {
			if corpus == "" {
				corpus = variant
			} else {
				corpus += "/" + variant
			}
		} else {
			lib += "-" + variant
		}
	}

	// Corpus names in the parent itself: BenchmarkUnmarshalCitmStruct.
	//
	// THE LONGEST MATCHING PREFIX WINS, not the first one in the slice. This
	// used to take the first match, so `BenchmarkDepthValid` only reached its
	// own entry because that entry was hand-placed above `BenchmarkDepth`, and
	// every future overlapping pair would need the same hand placement with a
	// silent wrong answer as the failure mode. Longest-match makes the slice's
	// order irrelevant; TestTheParentPrefixOrderDoesNotMatter shuffles it and
	// demands the same classification for every committed snapshot name.
	fam, best := "", 0
	for _, p := range parentPrefixes {
		if len(p.prefix) > best && strings.HasPrefix(name, p.prefix) {
			fam, best = p.family, len(p.prefix)
		}
	}
	// Only the VARIANT op moves a row between families. An earlier fix also
	// scanned path segments for ops, so `BenchmarkTextOps/<shape>/Valid/<lib>`
	// went to "validate" — where it collides with the ShapeValid cells the
	// published figures are made of (and with corpus "Valid", see above). An
	// op in a path segment names the sub-table; the parent prefix decides
	// where the whole table belongs. TestCommittedSnapshotClassifiesCleanly
	// is red under the scanning version.
	if c, ok := knownOps[variant]; ok {
		fam = c
	}
	if fam == "" {
		fam = "other"
	}
	if corpus == "" {
		for _, c := range []string{"Twitter", "Citm", "Canada", "FloatSlice", "Small", "Medium", "Large"} {
			if strings.Contains(segs[0], c) {
				corpus = strings.ToLower(c)
				break
			}
		}
	}
	return row{Family: fam, Corpus: corpus, Library: lib}
}
