package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestClassify pins the string mechanics on names the harness really builds
// (each is verifiable in the bench/ file named beside it, or in the committed
// snapshots). An earlier version asserted `BenchmarkCorpus/canada/goccy-Valid`
// and `BenchmarkWidgetGet/widget/ours` — names no b.Run call produces — and
// stayed green while real rows vanished from the figures.
func TestClassify(t *testing.T) {
	cases := []struct {
		name           string
		family, corpus string
		library        string
	}{
		{"BenchmarkUnmarshalCitmStruct/sonic", "unmarshal", "citm", "sonic"},
		{"BenchmarkUnmarshalCitmStruct/ours", "unmarshal", "citm", "this"},
		{"BenchmarkCorpus/twitter/ours-Parse", "parse", "twitter", "this"},
		{"BenchmarkCorpus/canada/gjson-Valid", "validate", "canada", "gjson"},
		{"BenchmarkCorpus/citm/fastjson", "parse", "citm", "fastjson"},
		{"BenchmarkStreamShapes/tweet-2KB/ours", "streaming", "tweet-2KB", "this"},
		{"BenchmarkMarshalStruct/ours", "marshal", "twitter", "this"},
		{"BenchmarkSMLMarshal/medium/ours", "marshal", "medium", "this"},
		{"BenchmarkShapeValid/twitter/ours", "validate", "twitter", "this"},
		{"BenchmarkWidgetGet/gjson", "other", "", "gjson"},
	}
	for _, c := range cases {
		got := classify(c.name)
		if got.Family != c.family || got.Corpus != c.corpus || got.Library != c.library {
			t.Errorf("classify(%q) = {%s, %s, %s}, want {%s, %s, %s}",
				c.name, got.Family, got.Corpus, got.Library,
				c.family, c.corpus, c.library)
		}
	}
}

func TestClassifyUnknownLibrary(t *testing.T) {
	got := classify("BenchmarkUnmarshalCitmStruct/somethingnew")
	if got.Library != "other" {
		t.Fatalf("unknown library = %q, want other", got.Library)
	}
}

// EVERY NAME THE HARNESS ACTUALLY BUILDS CLASSIFIES — TO THE RIGHT CELL.
//
// A benchmark that classifies as other/other is not drawn on any chart. That
// is silent: the figure regenerates, the bars are simply absent, and nothing
// says a row was dropped. It happened: renaming three benchmarks to
// `goccy-Valid-is-a-decode` made the split at the LAST `-` yield op "decode"
// and library "goccy-Valid-is-a", neither known, so the
// `BenchmarkSmall/*/goccy-Valid` bars vanished from
// `docs/figures/validate-throughput.svg`, which `README.md` embeds. The old
// table here asserted `BenchmarkCorpus/canada/goccy-Valid`, a name the harness
// does not produce, so it stayed green throughout.
//
// The first FIX had the same defect: its table asserted
// `BenchmarkSmall/d256/ours`, `BenchmarkScale/w512/fastjson` and
// `BenchmarkTextOps/tweet/...` — none of which the harness builds
// (BenchmarkSmall's names are tiny-64B..list-20KB and it has no bare `ours`
// row; BenchmarkScale's are 1MB..512MB and it has no fastjson row; the corpus
// is `twitter`, not `tweet`). A gate against fabricated names, made of
// fabricated names.
//
// THE NAMES BELOW ARE TAKEN FROM THE b.Run CALLS in the bench/ file named
// above each group. TestCommittedSnapshotClassifiesCleanly covers the names of
// a real measured run wholesale; this table exists for names newer than the
// committed snapshots (the -is-a-decode renames, Selectivity, Depth,
// DepthValid) and pins corpus as well as family and library — the first fix
// checked only family and library, so an op leaking into the corpus slot
// passed it.
func TestEveryHarnessBenchmarkNameClassifies(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		family, corpus, library string
	}{
		// small_test.go: names[] = tiny-64B, small-200B, config-2KB, list-20KB.
		{"BenchmarkSmall/tiny-64B/ours-Parse", "parse", "tiny-64B", "this"},
		{"BenchmarkSmall/config-2KB/fastjson", "parse", "config-2KB", "fastjson"},
		{"BenchmarkSmall/small-200B/minio", "parse", "small-200B", "minio"},
		// This line ASSERTS that `-is-a-decode` is stripped, which keeps the bar
		// and loses the disclosure: the goccy column of the published validate
		// figure is entirely goccyValidIsADecode. map.go says so at the
		// TrimSuffix, and docs/wrong.md carries it in the not-fixed list.
		{"BenchmarkSmall/list-20KB/goccy-Valid-is-a-decode", "validate", "list-20KB", "goccy"},
		{"BenchmarkSmall/tiny-64B/stdlib-Valid", "validate", "tiny-64B", "stdlib"},
		// scale_test.go: names are "1MB", "8MB", "16MB", "32MB", "64MB", "512MB".
		{"BenchmarkScale/1MB/goccy-Valid-is-a-decode", "validate", "1MB", "goccy"},
		{"BenchmarkScale/512MB/ours-Parse", "parse", "512MB", "this"},
		{"BenchmarkScale/8MB/ours-Scan", "index", "8MB", "this"},
		{"BenchmarkScale/64MB/stdlib-Valid", "validate", "64MB", "stdlib"},
		// text_test.go: op in the path, library last; goccy's last segment is
		// goccy-is-a-decode (no op suffix — the op is the path segment).
		// Family "text" for all rows is deliberate: the /Valid/ table
		// duplicates ShapeValid's cells with a different sonic config, and
		// Compact/Indent have no chart. See map.go.
		// The op segment is PART OF THE CORPUS. Skipping it, which an earlier
		// round did to stop "Valid" being read as the corpus, collapsed
		// Compact, Indent and Valid onto the shape: 96 rows into 24 cells.
		{"BenchmarkTextOps/twitter/Valid/goccy-is-a-decode", "text", "twitter/Valid", "goccy"},
		{"BenchmarkTextOps/twitter/Valid/ours", "text", "twitter/Valid", "this"},
		{"BenchmarkTextOps/twitter/Valid/sonic", "text", "twitter/Valid", "sonic"},
		{"BenchmarkTextOps/mesh/Compact/stdlib", "text", "mesh/Compact", "stdlib"},
		{"BenchmarkTextOps/gsoc-2018/Indent/ours", "text", "gsoc-2018/Indent", "this"},
		// shapes_test.go — the published validate figures' data.
		{"BenchmarkShapeValid/twitter/goccy", "validate", "twitter", "goccy"},
		{"BenchmarkShapeValid/mesh.pretty/ours", "validate", "mesh.pretty", "this"},
		{"BenchmarkShapeValid/canada/sonic", "validate", "canada", "sonic"},
		// corpus_test.go.
		{"BenchmarkCorpus/twitter/ours-Scan", "index", "twitter", "this"},
		{"BenchmarkCorpus/citm/goccy", "parse", "citm", "goccy"},
		// selectivity_test.go: Selectivity decodes into a struct, Depth
		// decodes to any — both unmarshal; DepthValid times Valid calls and
		// must NOT inherit Depth's family (prefix order in parentPrefixes).
		{"BenchmarkSelectivity/w128/ours", "unmarshal", "w128", "this"},
		{"BenchmarkSelectivity/w512/goccy", "unmarshal", "w512", "goccy"},
		{"BenchmarkDepth/d256/goccy", "unmarshal", "d256", "goccy"},
		{"BenchmarkDepthValid/d256/ours", "validate", "d256", "this"},
		{"BenchmarkDepthValid/d4/goccy", "validate", "d4", "goccy"},
		{"BenchmarkDepthValid/d16/stdlib", "validate", "d16", "stdlib"},
		// selectivity_test.go again: the array-nested twins. ArrayDepthValid
		// must not inherit ArrayDepth's family, and neither may fall through
		// to Depth's prefix.
		// ... and their corpus carries `array/`, because `d256` alone is the
		// same cell as BenchmarkDepth's `d256` — same depths, same libraries,
		// a different fixture, 32 colliding cells in compare-2026-08-22.json.
		{"BenchmarkArrayDepth/d256/ours", "unmarshal", "array/d256", "this"},
		{"BenchmarkArrayDepth/d4/stdlib", "unmarshal", "array/d4", "stdlib"},
		{"BenchmarkArrayDepthValid/d256/sonic", "validate", "array/d256", "sonic"},
		{"BenchmarkArrayDepthValid/d16/goccy", "validate", "array/d16", "goccy"},
		// decode_rows via ShapeDecodeMap — the decode-to-any precedent. `any/`
		// separates it from BenchmarkUnmarshalCitmStruct, which decodes the
		// same document into a STRUCT and is 2x faster for it.
		{"BenchmarkShapeDecodeMap/citm/sonic", "unmarshal", "any/citm", "sonic"},
		{"BenchmarkUnmarshalCitmStruct/sonic", "unmarshal", "citm", "sonic"},

		// THE LIBRARY IS NOT ALWAYS BEFORE THE DASH. maps_test.go prefixes it,
		// genrow_test.go puts two words after it, marshal_test.go's sonic row
		// puts three. All four were library `other` — one shared, unreadable
		// bar on marshal-*.svg — under the split at the last `-`.
		{"BenchmarkMarshalStructGenerated/ours-generated-MarshalTo", "marshal", "twitter", "this-generated-MarshalTo"},
		{"BenchmarkMarshalStruct/sonic-default-NOT-comparable", "marshal", "twitter", "sonic-default-NOT-comparable"},
		{"BenchmarkMarshalStruct/ours-Fast", "marshal", "twitter", "this-Fast"},
		{"BenchmarkMarshalStruct/ours-opts=none", "marshal", "twitter", "this-opts=none"},
		{"BenchmarkUnmarshalScanned/ours-Scan+Unmarshal", "unmarshal", "twitter", "this-Scan+Unmarshal"},

		// THE OPERATION MISMATCHES, each now its own corpus. The first pair is
		// the 2.82x: an indented marshal and a plain one shared {marshal, "",
		// stdlib} and the run order picked which was drawn.
		{"BenchmarkMarshalIndentRow/indent/stdlib", "marshal", "indent", "stdlib"},
		{"BenchmarkMarshalStruct/stdlib", "marshal", "twitter", "stdlib"},
		{"BenchmarkStreamDecode/decode/ours", "streaming", "decode", "this"},
		{"BenchmarkStreamEncode/encode/ours", "streaming", "encode", "this"},
		{"BenchmarkColdStartUnmarshal/coldstart/stdlib", "unmarshal", "coldstart", "stdlib"},
		{"BenchmarkUnmarshalStruct/stdlib", "unmarshal", "twitter", "stdlib"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := classify(tc.name)
			if got.Family == "other" || got.Library == "other" {
				t.Fatalf("classifies as family=%q library=%q -- an `other` row "+
					"is drawn on no chart, and nothing reports that it was "+
					"dropped", got.Family, got.Library)
			}
			if got.Family != tc.family {
				t.Errorf("family = %q, want %q", got.Family, tc.family)
			}
			if got.Corpus != tc.corpus {
				t.Errorf("corpus = %q, want %q", got.Corpus, tc.corpus)
			}
			if got.Library != tc.library {
				t.Errorf("library = %q, want %q", got.Library, tc.library)
			}
		})
	}
}

// THE LIBRARY IS READ EVEN WHERE THE ROW IS NOT DRAWN.
//
// BenchmarkMarshalMap is routed to `other` — 72 rows the marshal figure cannot
// hold — so its names cannot go in the table above, which fatals on `other`.
// They are still the clearest case splitLibrary exists for: `unsorted-ours`
// puts the library LAST, and the old split at the final `-` read the library
// as "unsorted" and dropped 24 rows into one shared bar.
func TestTheLibraryIsReadFromEitherSideOfTheDash(t *testing.T) {
	for _, tc := range []struct{ name, library string }{
		{"BenchmarkMarshalMap/int/n=16/unsorted-ours", "this-unsorted"},
		{"BenchmarkMarshalMap/int/n=16/unsorted-sonic", "sonic-unsorted"},
		{"BenchmarkMarshalMap/int/n=16/sonic-std", "sonic-std"},
		{"BenchmarkMarshalMap/struct/n=64/ours", "this"},
		{"BenchmarkMarshalDecoded/apache_builds/sorted/sonic-std", "sonic-std"},
		{"BenchmarkStreamDecodeLong/field=64", "other"},
		{"BenchmarkMarshalMapAllocs", "other"},
	} {
		if got := classify(tc.name).Library; got != tc.library {
			t.Errorf("classify(%q).Library = %q, want %q", tc.name, got, tc.library)
		}
	}
}

// THE COMMITTED SNAPSHOTS ARE NAMES NOBODY CAN FABRICATE.
//
// docs/bench/compare-*.json is the output of a real measured run of the whole
// harness, and the committed figures were rendered from it. Classifying every
// name in it catches what a hand-written table cannot: a hand-written table
// asserts the names its author believed in, and twice now those names were
// wrong.
//
// snapshotNames returns each committed snapshot's benchmark names, in file
// order — which is the order the renderer resolves colliding cells in, so it
// is the order these gates have to read them in too.
func snapshotNames(t *testing.T) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for p, r := range snapshotRuns(t) {
		for _, b := range r.Benches {
			out[p] = append(out[p], b.Name)
		}
	}
	return out
}

// snapshotRuns is the same thing with the numbers still attached: the axis and
// winner gates need nsMin and the cell each row lands in, not just the name.
// It decodes into main.go's own `run`, so a change to the snapshot format
// reaches the gates and the renderer together.
func snapshotRuns(t *testing.T) map[string]run {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "docs", "bench", "compare-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no committed snapshot under docs/bench; this gate has nothing " +
			"to check against and must not pass vacuously")
	}
	sort.Strings(paths)
	out := map[string]run{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var r run
		if err := json.Unmarshal(data, &r); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if len(r.Benches) == 0 {
			t.Fatalf("%s: no benches; the snapshot format changed under this gate", p)
		}
		out[p] = r
	}
	return out
}

// noDeadSnapshotPins is the check every snapshot-keyed pin map needs and only
// one of them had.
//
// Four maps here are keyed by snapshot base name, and each test walks the
// snapshots that EXIST and asks for a pin. That direction catches a new
// snapshot with nothing pinned for it. The other direction — a pinned snapshot
// that is no longer in docs/bench — was checked in
// TestTheChartedAxesAreThePinnedOnes alone. Measured: moving
// `compare-2026-08-07.json` out of docs/bench fired that one test and left
// corpuslessCollisionWinners, corpuslessRatioOperationMismatches and
// ratioBaselineWinners holding entries that can never run again, silently. A
// pin that cannot fire reads exactly like a pin that passes.
func noDeadSnapshotPins[V any](t *testing.T, what string, m map[string]V) {
	t.Helper()
	have := map[string]bool{}
	for p := range snapshotRuns(t) {
		have[filepath.Base(p)] = true
	}
	for snap := range m {
		if !have[snap] {
			t.Errorf("%s pins %s and docs/bench has no such snapshot; the pin is "+
				"dead and everything it was holding is unheld", what, snap)
		}
	}
}

// chartedFamiliesUnderTest IS main.go's chartedFamilies, read from it.
//
// It used to be a hand-written map carrying the comment "is main.go's
// chartedFamilies", with nothing holding the two together — and map_test.go is
// package main, so there was never a reason to copy it. Measured on the
// hand-copy: adding "text" to main.go's slice makes `make bench-charts` write
// text-ratio.svg and text-throughput.svg, two NEW published figures built on 24
// colliding cells, and all four mapper tests stayed at RC=0. The reverse,
// deleting "streaming", leaves the committed streaming-*.svg frozen and no
// longer regenerated: also RC=0.
//
// Reading the real slice makes both directions red through the collision
// accounting — text collides and has no pinned count, streaming has a pinned
// count and stops being counted — and
// TestTheChartedFamiliesAreThePinnedOnes says so by name as well.
func chartedFamiliesUnderTest() map[string]bool {
	m := map[string]bool{}
	for _, f := range chartedFamilies {
		m[f] = true
	}
	return m
}

// chartedFamilyPins is the list of figures this repository publishes, one
// ratio SVG and one throughput SVG each, all ten embedded in README.md. This
// IS a second copy of chartedFamilies, deliberately: its whole job is to be
// red when the first one moves, and it names the files that appear or go stale
// when it does. Everything else in this file derives its scope from the real
// slice.
var chartedFamilyPins = []string{"parse", "validate", "unmarshal", "marshal", "streaming"}

func TestTheChartedFamiliesAreThePinnedOnes(t *testing.T) {
	if len(chartedFamilies) != len(chartedFamilyPins) {
		t.Fatalf("main.go draws %v; the pin is %v. Each added family writes two "+
			"new SVGs into docs/figures and each removed one leaves two committed "+
			"SVGs frozen and stale", chartedFamilies, chartedFamilyPins)
	}
	for i, f := range chartedFamilies {
		if f != chartedFamilyPins[i] {
			t.Fatalf("main.go draws %v; the pin is %v (the order is the display "+
				"order)", chartedFamilies, chartedFamilyPins)
		}
	}
	// A family with no title renders a chart whose heading is the empty
	// string, which is not a thing anybody notices in a diff of SVGs.
	for _, f := range chartedFamilies {
		if familyTitles[f] == "" {
			t.Errorf("%s is charted and familyTitles has no entry for it: "+
				"%s-ratio.svg would be published with an empty title", f, f)
		}
	}
}

// EVERY SNAPSHOT ROW LANDS IN A FAMILY SOMEBODY WROTE DOWN.
//
// This is the gate the previous version did not have. It filtered to
// `parse` and `validate` before checking anything, so three of the five
// charted families — unmarshal, marshal, streaming — and the whole `other`
// bucket were unchecked, and a row leaving a charted family was exactly as
// silent as the rename that started all of this. Measured: deleting
// {"BenchmarkReadme", "streaming"} from parentPrefixes moves 24 committed
// snapshot rows out of `streaming` into `other` — 21 charted cells, every
// n=100/n=1000/n=10000 series on streaming-throughput.svg and the fastjson,
// minio and gjson X-AXIS CATEGORIES on streaming-ratio.svg — and the four
// mapper tests all passed, RC=0. (A library is an X-axis category, not a
// legend entry: `p.NominalX(libOrder...)` against `p.Legend.Add(corpus, bar)`.
// This comment said "legend entries" until the round that checked it.)
//
// The pin is per top-level benchmark rather than per name, because that is
// the unit a chart is made of: a parent is a table, and moving a table
// between families is the event worth stopping for. `other` is pinned too,
// deliberately: a benchmark that is drawn nowhere should say so here rather
// than fall through to it.
//
// Both directions are checked. A name whose parent is absent fails (classify
// it on purpose), a name whose family is not in its parent's set fails, and a
// pinned (parent, family) pair that no snapshot row produces fails — so the
// table cannot rot into a list of families nothing reaches.
//
// THE SCOPE OF THIS TABLE AND OF EVERY GATE THAT READS IT.
//
// It is built from `docs/bench/compare-*.json`, which are FROZEN files. So
// every gate in this file is a gate on THE MAPPER: it sees an edit to map.go
// or main.go, and it sees an edit to `bench/` not at all. The benchmark names
// themselves live in bench/, and a change there reaches a published figure by
// way of the next `make bench-suite` with nothing in this file having looked.
// Three mutations proved it — a library token renamed inside a `b.Run`, a new
// three-library benchmark added, and a mapper relabel — all RC=0 at the time.
//
// The bench/ side is covered in harness_test.go, which harvests the names out
// of the source with go/parser rather than running the suite. The mapper's own
// blind spot — a row that stays in its pinned family while the LABEL under it
// changes — is covered by TestTheChartedAxesAreThePinnedOnes below.
var snapshotFamilies = map[string][]string{
	"BenchmarkAccessShape":        {"other"},
	"BenchmarkArrayDepth":         {"unmarshal"},
	"BenchmarkArrayDepthValid":    {"validate"},
	"BenchmarkColdStartUnmarshal": {"unmarshal"},
	"BenchmarkCorpus":             {"index", "parse", "validate"},
	"BenchmarkDepth":              {"unmarshal"},
	"BenchmarkDepthValid":         {"validate"},
	"BenchmarkEasyjson":           {"other"},
	"BenchmarkEquivalentWork":     {"other"},
	"BenchmarkEscapeScan":         {"other"},
	"BenchmarkGetField":           {"other"},
	"BenchmarkHandwritten":        {"other"},
	// MarshalDecoded and MarshalMap were {"marshal"}. They are 144 of the
	// marshal family's 183 cells and the 8x5-inch figure cannot draw them —
	// see the entry in map.go's parentPrefixes and docs/wrong.md.
	"BenchmarkMarshalDecoded":   {"other"},
	"BenchmarkMarshalIndentRow": {"marshal"},
	"BenchmarkMarshalMap":       {"other"},
	// One library, no sub-name at all: an allocation count drawn under a bar
	// labelled `other`, which is where a reader looks for a rival.
	"BenchmarkMarshalMapAllocs":       {"other"},
	"BenchmarkMarshalStruct":          {"marshal"},
	"BenchmarkMarshalStructGenerated": {"marshal"},
	"BenchmarkParallelTwitterStruct":  {"other"},
	// ours-Parse and ours-Scan carry op suffixes, and the two lazy path gets
	// (gjson-Get, jsonparser-Get) carry `Get`, so four families.
	"BenchmarkReadme":          {"index", "other", "parse", "streaming"},
	"BenchmarkRepeatedLookups": {"other"},
	"BenchmarkSMLMarshal":      {"marshal"},
	"BenchmarkSMLUnmarshal":    {"unmarshal"},
	"BenchmarkSelectivity":     {"unmarshal"},
	"BenchmarkSetPathRow":      {"other"},
	"BenchmarkShapeDecodeMap":  {"unmarshal"},
	"BenchmarkShapeValid":      {"validate"},
	"BenchmarkSmall":           {"parse", "validate"},
	"BenchmarkStreamDecode":    {"streaming"},
	// One library and a fixture-size sweep; not a comparison.
	"BenchmarkStreamDecodeLong": {"other"},
	"BenchmarkStreamEncode":     {"streaming"},
	"BenchmarkStreamShapes":     {"streaming"},
	"BenchmarkTextOps":          {"text"},
	// The duplicate of BenchmarkShapeDecodeMap: same twelve shapes, same four
	// libraries, same decode into `any`. 48 cells written twice.
	"BenchmarkUnmarshalAny":          {"other"},
	"BenchmarkUnmarshalCanadaStruct": {"unmarshal"},
	"BenchmarkUnmarshalCitmStruct":   {"unmarshal"},
	"BenchmarkUnmarshalFloatSlice":   {"unmarshal"},
	"BenchmarkUnmarshalScanned":      {"unmarshal"},
	"BenchmarkUnmarshalStruct":       {"unmarshal"},
	"BenchmarkValidUTF8":             {"other"},
	"BenchmarkWhy":                   {"other"},
	"BenchmarkWidgetGet":             {"other"},
}

func TestEverySnapshotRowLandsInThePinnedFamily(t *testing.T) {
	seen := map[[2]string]bool{}
	for p, names := range snapshotNames(t) {
		for _, name := range names {
			parent := name
			if i := strings.IndexByte(name, '/'); i >= 0 {
				parent = name[:i]
			}
			want, ok := snapshotFamilies[parent]
			if !ok {
				t.Errorf("%s: %s has no entry in snapshotFamilies. A new "+
					"benchmark is classified by whatever parentPrefixes "+
					"happens to match, or falls to `other` and is drawn on "+
					"nothing; say which here", p, parent)
				continue
			}
			fam := classify(name).Family
			found := false
			for _, w := range want {
				if w == fam {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: %s classifies into family %q; %s is pinned to %v. "+
					"A row that changes family leaves the figure it used to be "+
					"drawn on, and nothing else reports that", p, name, fam,
					parent, want)
				continue
			}
			seen[[2]string{parent, fam}] = true
		}
	}
	for parent, fams := range snapshotFamilies {
		for _, f := range fams {
			if !seen[[2]string{parent, f}] {
				t.Errorf("snapshotFamilies pins %s -> %q and no snapshot row "+
					"classifies that way. Either the mapper changed under this "+
					"gate or the pin is stale; both are worth stopping for",
					parent, f)
			}
		}
	}
}

// A CHARTED ROW WHOSE LIBRARY IS `other` IS A BAR NOBODY CAN READ, AND THERE
// ARE NONE LEFT.
//
// This map held 33 exemptions. 24 of them were `BenchmarkMarshalMap/<kind>/
// n=<N>/unsorted-<lib>` rows whose library is right there in the name and was
// lost because `classify` split at the LAST `-`: library "unsorted", which is
// not a known library, so `ours` and `sonic` were drawn together in the shared
// `other` column of marshal-*.svg. `sonic-default-NOT-comparable` and
// `ours-generated-MarshalTo` went the same way. splitLibrary reads all three
// shapes now.
//
// The rest were rows with no library segment because they measure one library:
// `BenchmarkStreamDecodeLong/field=64` and `BenchmarkMarshalMapAllocs` are
// `ours` and nothing else, and `BenchmarkReadme/n=100/jsonparser` was a
// library missing from knownLibraries. The first two are routed off the charts
// and the third is in the table.
//
// The map is kept, empty, because the gate below reads it: a new unreadable
// row is red, and the fix is to make the library readable rather than to add
// an entry here.
var chartedRowsWithNoLibrary = map[string]bool{}

// A CHARTED ROW WITH NO CORPUS IS A LEGEND SWATCH WITH NOTHING BESIDE IT, AND
// THERE ARE NONE LEFT.
//
// `p.Legend.Add(corpus, bar)` draws the empty string as a coloured square and
// no label: unmarshal-ratio.svg had 17 series and 16 readable labels,
// marshal-ratio.svg 10 and 9. On marshal the unlabelled one was the series
// carrying BenchmarkMarshalIndentRow divided by a plain BenchmarkMarshalStruct
// — the 2.82x, drawn as the tallest bar on the figure with no legend entry a
// reader could look up.
//
// The ten parents that used to be here either name their corpus through
// map.go's parentCorpusTags (twitter, indent, coldstart, decode, encode) or
// are no longer charted.
var chartedParentsWithNoCorpus = map[string]bool{}

// THE COLLISION COUNT IS ZERO IN EVERY CHARTED FAMILY, AND THIS MAP IS EMPTY
// BECAUSE THERE IS NOTHING LEFT TO EXCUSE.
//
// It was {unmarshal: 52, marshal: 32, streaming: 8} on compare-2026-08-08.json
// — 92 of 257 charted cells holding more than one benchmark, with the drawn
// one decided by file order under `-shuffle=on`. On the newer snapshot the
// same mapper produced 124 of 305. buildRows refuses to draw a colliding cell
// now, so a new collision stops the render instead of being counted here.
var pinnedCollisions = map[string]int{}

// Scope, stated exactly: every snapshot row is checked for a corpus that is
// really an operation and for the TextOps rule; every row in the five CHARTED
// families is checked for an unknown library and for a missing corpus against
// the pins above; parse and validate are additionally asserted collision-free,
// and unmarshal, marshal and streaming are held to their recorded collision
// counts.
func TestCommittedSnapshotClassifiesCleanly(t *testing.T) {
	charted := chartedFamiliesUnderTest()
	seenNoLibrary := map[string]bool{}
	seenNoCorpus := map[string]bool{}
	for p, names := range snapshotNames(t) {
		owner := map[[3]string]string{} // (family, corpus, library) -> first name
		collided := map[[3]string]bool{}
		collisions := map[string]int{}
		for _, name := range names {
			c := classify(name)
			// An operation is never a corpus. `BenchmarkTextOps/<shape>/Valid/
			// <lib>` once classified with corpus "Valid": twelve shapes
			// collapsed into one corpus key per library, each cell
			// overwriting the last.
			if _, isOp := knownOps[c.Corpus]; isOp {
				t.Errorf("%s: corpus %q is an operation; the real corpus is one "+
					"segment further up", name, c.Corpus)
			}
			// TextOps rows stay out of the charted families: the /Valid/
			// table duplicates ShapeValid (different sonic config), and the
			// published validate figures are ShapeValid's data.
			if strings.HasPrefix(name, "BenchmarkTextOps") && c.Family != "text" {
				t.Errorf("%s: family %q, want text — a TextOps row in a "+
					"charted family overwrites cells another benchmark owns",
					name, c.Family)
			}
			if !charted[c.Family] {
				continue
			}
			parent := name
			if i := strings.IndexByte(name, '/'); i >= 0 {
				parent = name[:i]
			}
			if c.Library == "other" {
				if !chartedRowsWithNoLibrary[name] {
					t.Errorf("%s: classifies to {%s, %q, other}; a charted row "+
						"with an unknown library is drawn under a shared `other` "+
						"bar nobody can read", name, c.Family, c.Corpus)
				}
				seenNoLibrary[name] = true
			} else if chartedRowsWithNoLibrary[name] {
				t.Errorf("%s: library is %q now, and it is still pinned in "+
					"chartedRowsWithNoLibrary. Remove the pin — a stale "+
					"exemption is a hole in the gate", name, c.Library)
			}
			if c.Corpus == "" {
				if !chartedParentsWithNoCorpus[parent] {
					t.Errorf("%s: classifies to {%s, \"\", %s}; a charted row with "+
						"no corpus shares one blank key with every other corpus-less "+
						"row in its family", name, c.Family, c.Library)
				}
				seenNoCorpus[parent] = true
			}
			key := [3]string{c.Family, c.Corpus, c.Library}
			if first, dup := owner[key]; dup {
				// Counted per CELL, not per excess row: a cell three
				// benchmarks write is one bar drawn from one of them.
				if !collided[key] {
					collided[key] = true
					collisions[c.Family]++
				}
				t.Errorf("%s and %s both classify to {%s, %s, %s}; one of the "+
					"two would be the bar, and which one is whichever the runner "+
					"measured later. buildRows refuses to draw it at all",
					first, name, c.Family, c.Corpus, c.Library)
			} else {
				owner[key] = name
			}
		}
		for fam, want := range pinnedCollisions {
			if got := collisions[fam]; got != want {
				t.Errorf("%s: the %s family has %d colliding cells, and %d are "+
					"recorded in docs/wrong.md. Every one of them is a bar drawn "+
					"from whichever row came later in the file", p, fam, got, want)
			}
		}
		for fam := range collisions {
			if _, pinned := pinnedCollisions[fam]; !pinned && fam != "parse" && fam != "validate" {
				t.Errorf("%s: the %s family collides and no count is pinned for it",
					p, fam)
			}
		}
	}
	for name := range chartedRowsWithNoLibrary {
		if !seenNoLibrary[name] {
			t.Errorf("chartedRowsWithNoLibrary pins %s and no snapshot row "+
				"classifies that way. Either it was renamed, or it left a "+
				"charted family — which is the silent deletion this file exists "+
				"to catch", name)
		}
	}
	// THE OTHER DIRECTION, which chartedParentsWithNoCorpus did not have while
	// its sibling above did. Measured on the version without it: adding a
	// parent that produces no rows at all — or adding `BenchmarkShapeValid`,
	// the source of the published validate figures — turns "every parse and
	// validate row names a corpus" off for that whole parent, and RC=0. A
	// stale exemption is a hole in the gate.
	for parent := range chartedParentsWithNoCorpus {
		if !seenNoCorpus[parent] {
			t.Errorf("chartedParentsWithNoCorpus pins %s and no charted snapshot "+
				"row from it has an empty corpus. Either it was renamed, or its "+
				"rows now name a corpus and the exemption is stale — and while it "+
				"is stale it excuses every corpus-less row that parent grows", parent)
		}
	}
}

// THE ORDER OF parentPrefixes IS NOT ALLOWED TO MATTER.
//
// It used to. `HasPrefix` took the first match, so `BenchmarkDepthValid` was
// classified correctly only because somebody put its entry above
// `BenchmarkDepth`'s, and the failure mode for the next overlapping pair was
// four validators landing in the unmarshal family with nothing red. classify
// takes the LONGEST match now; this shuffles the slice into every rotation and
// demands the same answer for every name in the committed snapshots, which is
// the only proof that no remaining entry depends on where it sits.
func TestTheParentPrefixOrderDoesNotMatter(t *testing.T) {
	var names []string
	for _, ns := range snapshotNames(t) {
		names = append(names, ns...)
	}
	// The hand-written table's names too: they are the ones newer than the
	// snapshots, and DepthValid/Depth is exactly the overlapping pair.
	names = append(names,
		"BenchmarkDepthValid/d256/ours", "BenchmarkDepth/d256/goccy",
		"BenchmarkArrayDepthValid/d4/sonic", "BenchmarkArrayDepth/d4/stdlib",
		"BenchmarkTextOps/twitter/Valid/ours", "BenchmarkSmall/tiny-64B/minio")

	want := make([]row, len(names))
	for i, n := range names {
		want[i] = classify(n)
	}

	orig := append([]struct{ prefix, family string }(nil), parentPrefixes...)
	defer func() { parentPrefixes = orig }()
	for shift := 1; shift < len(orig); shift++ {
		rotated := make([]struct{ prefix, family string }, 0, len(orig))
		rotated = append(rotated, orig[shift:]...)
		rotated = append(rotated, orig[:shift]...)
		parentPrefixes = rotated
		for i, n := range names {
			if got := classify(n); got != want[i] {
				t.Fatalf("rotation by %d: classify(%q) = %+v, want %+v -- the "+
					"slice's order still decides a row's family", shift, n, got, want[i])
			}
		}
	}
}

// THE X AXIS AND THE LEGEND OF EVERY PUBLISHED FIGURE, PINNED BY NAME.
//
// The gates above check where a row LANDS. Nothing checked what the reader
// ends up looking at, and those are different things: a mapper edit can leave
// every row in its pinned family and still relabel the chart. Measured —
// map.go:45 `"jsoniter": "jsoniter"` changed to `"jsoniter": "jsonv2"`
// relabels 10 snapshot rows across marshal-*.svg and unmarshal-*.svg, and
// `jsoniter` is an X-axis label on the committed marshal-ratio.svg today. All
// four mapper tests passed. RC=0.
//
// main.go puts the LIBRARY on the X axis (p.NominalX(libOrder...)) and the
// CORPUS in the legend (p.Legend.Add(corpus, bar)). docs/wrong.md's previous
// entry has it the other way round in one sentence; a correction pointer is on
// that paragraph.
//
// The two charts of a family do not carry the same legend.
// buildThroughputPlot draws every corpus in the family; buildRatioPlot draws
// only the corpora where THIS library was measured, because there is no
// baseline otherwise. Both are pinned, and so is the consequence: on
// streaming-ratio.svg, `fastjson`, `gjson-Valid+Get` and `minio` are X-axis
// labels with no bars under them at all —
// their only streaming rows are BenchmarkReadme's n=100/n=1000/n=10000, where
// this library's own rows carry `-Parse` and `-Scan` suffixes and so land in
// parse and index instead.
//
// Both committed snapshots produce identical LABEL axes, so one table serves
// both, and that identity is asserted rather than assumed. The ratio chart's Y
// axis is a measured number and is pinned per snapshot; see `y` below.
//
// A LEGEND ENTRY NAMED "" IS A SWATCH WITH NOTHING BESIDE IT. Three of the
// legends pinned below start with the empty string, and it is a real series:
// main.go's `p.Legend.Add(corpus, bar)` is called once per corpus and the
// corpus is "" for every row whose benchmark name carries no corpus segment.
// unmarshal-ratio.svg has 17 series and 16 readable labels, marshal-ratio 10
// and 9, streaming-ratio 3 and 2 — and the unlabelled series is the one that
// carried the operation mismatches. Pinning "" keeps the series from
// vanishing; it does not make it visible to a reader.
//
// (This said "in TestEveryCorpuslessRatioBarNamesItsOperationMismatch below".
// No function of that name is defined anywhere in the tree: it was one of the
// three per-snapshot collision pins the round below deleted, and the forward
// reference to it went with the wrong half of that edit. The mention further
// down this file is in the past tense and names all three, which reads
// correctly; this one pointed at a test a reader would go looking for.)
// chartedAxis is EVERY LABEL AND EVERY AXIS END OF ONE FIGURE PAIR, for one
// snapshot.
//
// It used to share the four label lists across snapshots, on the reasoning
// that "a label is a name and both snapshots measured the same names". That
// held for exactly as long as the benchmark set did: compare-2026-08-22.json
// adds Depth, ArrayDepth and Selectivity, so validate gains eight corpora and
// unmarshal twelve, and the shared lists were red for a reason that was not a
// regression. Everything is per-snapshot now.
type chartedAxis struct {
	x                []string // library, the X-axis categories of both charts
	legendThroughput []string // corpus, the legend of <fam>-throughput.svg
	legendRatio      []string // corpus, the legend of <fam>-ratio.svg
	xWithNoRatioBar  []string // X labels the ratio chart draws nothing under

	// yMin and yMax are the ratio chart's LOG AXIS, exactly as buildRatioPlot
	// leaves it — which is what save() then draws.
	//
	// They are pinned because of the mutation that produced them. `main.go`'s
	// `ratioYFloor` 0.5 -> 0.2 compiles, is gofmt-clean, and left every gate in
	// this repository at RC=0 while moving 283 of 322 <path> elements across
	// four published figures — validate-ratio 94 of 107, parse-ratio 75 of 86,
	// marshal-ratio 84 of 95, streaming-ratio 30 of 34. Not one bar changes
	// value: the bottom of a log axis moves and every bar is redrawn at a new
	// height. Y.Max is maxRatio*1.15; Y.Min is min(ratioYFloor, the smallest
	// bar in the family), because the floor is assigned before p.Add(bar) and
	// gonum/plot@v0.17.0 plot.go:130 lowers it silently.
	yMin, yMax float64

	// tMin and tMax are the THROUGHPUT chart's LINEAR axis, and until this
	// round nothing pinned it at all — chartedAxis carried the ratio chart's
	// two numbers and the throughput chart's Y axis was unheld end to end.
	// That is half of why `buildThroughputPlot` plotting `c.ns` instead of
	// `c.mbps` was green: nanoseconds drawn under an axis labelled "MB/s
	// (higher is faster)" moved five figures and no pinned number.
	//
	// tMin is 0 on every family of every committed snapshot — gonum takes the
	// range from the data and a bar chart's data starts at zero — and tMax is
	// the fastest row in the family, so it is also the number the tallest bar
	// is drawn against. Read off the plot buildThroughputPlot returns, for the
	// same reason yMin/yMax are: recomputing the formula in the gate would
	// leave the gate green for any change to the formula.
	tMin, tMax float64

	// ratioSeriesWithNoBar and throughputSeriesWithNoBar are THE OTHER HALF OF
	// xWithNoRatioBar, and of TestNoChartedCellHasAnEmptyCorpus.
	//
	// Those two cover a swatch with no LABEL and an x category with nothing
	// under it. The third shape is a swatch WITH a label and no bar: a legend
	// entry naming a corpus every one of whose bars has zero height. On
	// parse-ratio.svg `n=100`, `n=1000` and `n=10000` are exactly that —
	// they have a `this` baseline and no rival, so every bar in the series is
	// at exactly 1.0 and a bar at 1.0 on an anchored chart has no height.
	// unmarshal-throughput.svg's `coldstart` WAS the same thing on the other
	// chart: the cold-start rows set no bytes, so every bar in that series was
	// 0 MB/s. Three coloured swatches naming three empty series on one figure
	// and a fourth on another, on all three snapshots.
	//
	// The THROUGHPUT half is no longer recorded — it is fixed.
	// `buildThroughputPlot` now leaves out a corpus no row of which has MB/s,
	// so `coldstart` is off unmarshal-throughput.svg on all three snapshots
	// and throughputSeriesWithNoBar is empty everywhere. What is left is the
	// RATIO half, which is a different thing: `n=100`, `n=1000` and `n=10000`
	// on parse-ratio.svg are series that WERE measured and come out at exactly
	// 1.0, and a bar at 1.0 on an anchored chart has no height. Dropping them
	// would drop a measured row; they are pinned, and README.md says out loud
	// that the three are there. A FOURTH is red, and so is a pin README.md
	// does not name — see TestEveryBarDrawsTheNumberInTheSnapshot. Measured:
	// dropping the five non-`this` parse/canada rows makes `canada` a fourth
	// empty swatch on parse-ratio.svg, and before this pin existed the whole
	// suite stayed at RC=0.
	ratioSeriesWithNoBar      []string
	throughputSeriesWithNoBar []string
}

// chartedAxes is family -> snapshot -> the figure that snapshot draws.
//
// WHAT MOVED WHEN THE MAPPER WAS FIXED, on compare-2026-08-08.json, the
// snapshot every committed figure was rendered from:
//
//	figure      x categories      ratio legend      Y.Max
//	parse       6 -> 6            10 -> 10          20.269 -> 20.269
//	validate    5 -> 5            12 -> 12          1185.9 -> 1185.9
//	unmarshal   6 -> 8            17 -> 20          6.600 -> 307.68
//	marshal     7 -> 17           10 -> 5           11.085 -> 3.931
//	streaming   8 -> 7             3 -> 4           3.371 -> 4.503
//
// parse and validate are unchanged: neither had a colliding cell. marshal's
// Y.Max fell from 11.085 to 3.931 because 9.6394x was an indented marshal
// divided by a plain one and both sides now have their own cell. unmarshal's
// ROSE from 6.600 to 307.68 for the same reason in the other direction: the
// cold-start rows were being divided into a warm baseline and drawing at
// 0.0084x, and sonic's first call really is 281x its steady state.
var chartedAxes = map[string]map[string]chartedAxis{
	"parse": {
		"compare-2026-08-07.json": {
			x:                []string{"fastjson", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			legendRatio:      []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			yMin:             0.2640796703296704, yMax: 20.17325641051951,
			tMin: 0, tMax: 3239.97,
			ratioSeriesWithNoBar: []string{"n=100", "n=1000", "n=10000"},
		},
		"compare-2026-08-08.json": {
			x:                []string{"fastjson", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			legendRatio:      []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			yMin:             0.2659090909090909, yMax: 20.26933219541263,
			tMin: 0, tMax: 3189.12,
			ratioSeriesWithNoBar: []string{"n=100", "n=1000", "n=10000"},
		},
		"compare-2026-08-22.json": {
			x:                []string{"fastjson", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			legendRatio:      []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			yMin:             0.22300413956238918, yMax: 19.91391496121204,
			tMin: 0, tMax: 3154.57,
			ratioSeriesWithNoBar: []string{"n=100", "n=1000", "n=10000"},
		},
		"compare-2026-08-23.json": {
			x:                []string{"fastjson", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			legendRatio:      []string{"canada", "citm", "config-2KB", "list-20KB", "n=100", "n=1000", "n=10000", "small-200B", "tiny-64B", "twitter"},
			yMin:             0.2600138121546961, yMax: 20.361843999341943,
			tMin: 0, tMax: 3246.67,
			ratioSeriesWithNoBar: []string{"n=100", "n=1000", "n=10000"},
		},
	},
	"validate": {
		"compare-2026-08-07.json": {
			x:                []string{"gjson", "goccy", "sonic", "stdlib", "this"},
			legendThroughput: []string{"apache_builds", "canada", "citm", "config-2KB", "github_events", "gsoc-2018", "instruments", "list-20KB", "marine_ik", "mesh", "mesh.pretty", "numbers", "small-200B", "tiny-64B", "twitter", "update-center"},
			legendRatio:      []string{"apache_builds", "canada", "citm", "github_events", "gsoc-2018", "instruments", "marine_ik", "mesh", "mesh.pretty", "numbers", "twitter", "update-center"},
			yMin:             0.5, yMax: 822.2649755682461,
			tMin: 0, tMax: 10817.82,
		},
		"compare-2026-08-08.json": {
			x:                []string{"gjson", "goccy", "sonic", "stdlib", "this"},
			legendThroughput: []string{"apache_builds", "canada", "citm", "config-2KB", "github_events", "gsoc-2018", "instruments", "list-20KB", "marine_ik", "mesh", "mesh.pretty", "numbers", "small-200B", "tiny-64B", "twitter", "update-center"},
			legendRatio:      []string{"apache_builds", "canada", "citm", "github_events", "gsoc-2018", "instruments", "marine_ik", "mesh", "mesh.pretty", "numbers", "twitter", "update-center"},
			yMin:             0.5, yMax: 1185.9092783522885,
			tMin: 0, tMax: 11448.36,
		},
		"compare-2026-08-22.json": {
			x:                []string{"gjson", "goccy", "sonic", "stdlib", "this"},
			legendThroughput: []string{"apache_builds", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "config-2KB", "d16", "d256", "d4", "d64", "github_events", "gsoc-2018", "instruments", "list-20KB", "marine_ik", "mesh", "mesh.pretty", "numbers", "small-200B", "tiny-64B", "twitter", "update-center"},
			legendRatio:      []string{"apache_builds", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "d16", "d256", "d4", "d64", "github_events", "gsoc-2018", "instruments", "marine_ik", "mesh", "mesh.pretty", "numbers", "twitter", "update-center"},
			yMin:             0.25297113752122247, yMax: 1121.4411722821212,
			tMin: 0, tMax: 11615.42,
		},
		"compare-2026-08-23.json": {
			x:                []string{"gjson", "goccy", "sonic", "stdlib", "this"},
			legendThroughput: []string{"apache_builds", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "config-2KB", "d16", "d256", "d4", "d64", "github_events", "gsoc-2018", "instruments", "list-20KB", "marine_ik", "mesh", "mesh.pretty", "numbers", "small-200B", "tiny-64B", "twitter", "update-center"},
			legendRatio:      []string{"apache_builds", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "d16", "d256", "d4", "d64", "github_events", "gsoc-2018", "instruments", "marine_ik", "mesh", "mesh.pretty", "numbers", "twitter", "update-center"},
			yMin:             0.25514403292181065, yMax: 1092.1856431263197,
			tMin: 0, tMax: 11731.39,
		},
	},
	"unmarshal": {
		"compare-2026-08-07.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "stdlib", "this", "this-Parse+Unmarshal", "this-Scan+Unmarshal"},
			legendThroughput: []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "canada", "citm", "floatslice", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "canada", "citm", "coldstart", "floatslice", "large", "medium", "small", "twitter"},
			yMin:             0.4742063492063492, yMax: 305.69527472527466,
			tMin: 0, tMax: 2864.86,
		},
		"compare-2026-08-08.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "stdlib", "this", "this-Parse+Unmarshal", "this-Scan+Unmarshal"},
			legendThroughput: []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "canada", "citm", "floatslice", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "canada", "citm", "coldstart", "floatslice", "large", "medium", "small", "twitter"},
			yMin:             0.4828248858995916, yMax: 307.68151326053044,
			tMin: 0, tMax: 2647.66,
		},
		"compare-2026-08-22.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "stdlib", "this", "this-Parse+Unmarshal", "this-Scan+Unmarshal"},
			legendThroughput: []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "d16", "d256", "d4", "d64", "floatslice", "large", "medium", "small", "twitter", "w128", "w32", "w512", "w8"},
			legendRatio:      []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "coldstart", "d16", "d256", "d4", "d64", "floatslice", "large", "medium", "small", "twitter", "w128", "w32", "w512", "w8"},
			yMin:             0.4441465594280607, yMax: 323.3898278061224,
			tMin: 0, tMax: 2199.05,
		},
		"compare-2026-08-23.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "stdlib", "this", "this-Parse+Unmarshal", "this-Scan+Unmarshal"},
			legendThroughput: []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "d16", "d256", "d4", "d64", "floatslice", "large", "medium", "small", "twitter", "w128", "w32", "w512", "w8"},
			legendRatio:      []string{"any/apache_builds", "any/canada", "any/citm", "any/github_events", "any/gsoc-2018", "any/instruments", "any/marine_ik", "any/mesh", "any/mesh.pretty", "any/numbers", "any/twitter", "any/update-center", "array/d16", "array/d256", "array/d4", "array/d64", "canada", "citm", "coldstart", "d16", "d256", "d4", "d64", "floatslice", "large", "medium", "small", "twitter", "w128", "w32", "w512", "w8"},
			yMin:             0.4547511312217194, yMax: 355.14094672426205,
			tMin: 0, tMax: 2792.84,
		},
	},
	"marshal": {
		"compare-2026-08-07.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "sonic-default-NOT-comparable", "sonic-std", "stdlib", "this", "this-Fast", "this-MarshalTo", "this-Std.Marshal", "this-generated", "this-generated-MarshalTo", "this-opts=both", "this-opts=html", "this-opts=none", "this-opts=validate"},
			legendThroughput: []string{"indent", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"indent", "large", "medium", "small", "twitter"},
			yMin:             0.49682508095591293, yMax: 4.1436868128937885,
			tMin: 0, tMax: 4270.51,
		},
		"compare-2026-08-08.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "sonic-default-NOT-comparable", "sonic-std", "stdlib", "this", "this-Fast", "this-MarshalTo", "this-Std.Marshal", "this-generated", "this-generated-MarshalTo", "this-opts=both", "this-opts=html", "this-opts=none", "this-opts=validate"},
			legendThroughput: []string{"indent", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"indent", "large", "medium", "small", "twitter"},
			yMin:             0.3822527876076651, yMax: 3.9309972508297366,
			tMin: 0, tMax: 5121.57,
		},
		"compare-2026-08-22.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "sonic-default-NOT-comparable", "sonic-std", "stdlib", "this", "this-Fast", "this-MarshalTo", "this-Std.Marshal", "this-generated", "this-generated-MarshalTo", "this-opts=both", "this-opts=html", "this-opts=none", "this-opts=validate"},
			legendThroughput: []string{"indent", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"indent", "large", "medium", "small", "twitter"},
			yMin:             0.3777694206903317, yMax: 3.2950101844880613,
			tMin: 0, tMax: 5076.23,
		},
		"compare-2026-08-23.json": {
			x:                []string{"goccy", "jsoniter", "segmentio", "sonic", "sonic-default-NOT-comparable", "sonic-std", "stdlib", "this", "this-Fast", "this-MarshalTo", "this-Std.Marshal", "this-generated", "this-generated-MarshalTo", "this-opts=both", "this-opts=html", "this-opts=none", "this-opts=validate"},
			legendThroughput: []string{"indent", "large", "medium", "small", "twitter"},
			legendRatio:      []string{"indent", "large", "medium", "small", "twitter"},
			yMin:             0.4454893240110811, yMax: 4.239245964252678,
			tMin: 0, tMax: 4961.5,
		},
	},
	"streaming": {
		"compare-2026-08-07.json": {
			x:                []string{"fastjson", "gjson-Valid+Get", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"batch-50KB", "decode", "encode", "n=100", "n=1000", "n=10000", "tweet-2KB"},
			legendRatio:      []string{"batch-50KB", "decode", "encode", "tweet-2KB"},
			xWithNoRatioBar:  []string{"fastjson", "gjson-Valid+Get", "minio"},
			yMin:             0.5, yMax: 4.552740337234532,
			tMin: 0, tMax: 1698.65,
		},
		"compare-2026-08-08.json": {
			x:                []string{"fastjson", "gjson-Valid+Get", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"batch-50KB", "decode", "encode", "n=100", "n=1000", "n=10000", "tweet-2KB"},
			legendRatio:      []string{"batch-50KB", "decode", "encode", "tweet-2KB"},
			xWithNoRatioBar:  []string{"fastjson", "gjson-Valid+Get", "minio"},
			yMin:             0.5, yMax: 4.503252874299781,
			tMin: 0, tMax: 1581.67,
		},
		"compare-2026-08-22.json": {
			x:                []string{"fastjson", "gjson-Valid+Get", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"batch-50KB", "decode", "encode", "n=100", "n=1000", "n=10000", "tweet-2KB"},
			legendRatio:      []string{"batch-50KB", "decode", "encode", "tweet-2KB"},
			xWithNoRatioBar:  []string{"fastjson", "gjson-Valid+Get", "minio"},
			yMin:             0.5, yMax: 4.508058581735606,
			tMin: 0, tMax: 1763.27,
		},
		"compare-2026-08-23.json": {
			x:                []string{"fastjson", "gjson-Valid+Get", "goccy", "minio", "sonic", "stdlib", "this"},
			legendThroughput: []string{"batch-50KB", "decode", "encode", "n=100", "n=1000", "n=10000", "tweet-2KB"},
			legendRatio:      []string{"batch-50KB", "decode", "encode", "tweet-2KB"},
			xWithNoRatioBar:  []string{"fastjson", "gjson-Valid+Get", "minio"},
			yMin:             0.5, yMax: 4.63570457157107,
			tMin: 0, tMax: 1788.38,
		},
	},
}

func TestTheChartedAxesAreThePinnedOnes(t *testing.T) {
	eq := func(t *testing.T, what, snap, fam string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %s-*.svg %s = %q, pinned %q", snap, fam, what, got, want)
			return
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: %s-*.svg %s = %q, pinned %q — the figure's own "+
					"labels moved", snap, fam, what, got, want)
				return
			}
		}
	}
	for p, r := range snapshotRuns(t) {
		snap := filepath.Base(p)
		rows, _, err := buildRows(r.Benches)
		if err != nil {
			t.Errorf("%s: %v", snap, err)
			continue
		}
		for _, fam := range chartedFamilies {
			perSnap, ok := chartedAxes[fam]
			if !ok {
				t.Errorf("%s is charted and chartedAxes has no entry for it", fam)
				continue
			}
			want, ok := perSnap[snap]
			if !ok {
				t.Errorf("%s: %s-*.svg has no pinned axis for this snapshot. A "+
					"new snapshot brings a new label set at both ends and a new "+
					"Y axis; write them down", snap, fam)
				continue
			}
			fm := rows[fam]
			libs := map[string]bool{}
			var ratioCorpora []string
			for c, cm := range fm {
				if _, hasBaseline := cm["this"]; hasBaseline {
					ratioCorpora = append(ratioCorpora, c)
				}
				for l := range cm {
					libs[l] = true
				}
			}
			var x []string
			for l := range libs {
				x = append(x, l)
			}
			sort.Strings(x)
			sort.Strings(ratioCorpora)
			// The throughput legend is the set buildThroughputPlot DRAWS, not
			// every corpus in the family: a corpus no row of which has MB/s is
			// left out, because a series of zero-height bars is a named swatch
			// with nothing under it. Sharing the split with the renderer is
			// deliberate — the pin below is the independent side, and a gate
			// carrying its own copy of the rule would agree with a wrong one.
			allCorpora, _ := throughputCorpora(fm)
			eq(t, "X axis", snap, fam, x, want.x)
			eq(t, "throughput legend", snap, fam, allCorpora, want.legendThroughput)
			eq(t, "ratio legend", snap, fam, ratioCorpora, want.legendRatio)

			var empty []string
			for _, lib := range x {
				drawn := false
				for _, c := range ratioCorpora {
					if _, ok := fm[c][lib]; ok {
						drawn = true
						break
					}
				}
				if !drawn {
					empty = append(empty, lib)
				}
			}
			pinned := want.xWithNoRatioBar
			if pinned == nil {
				pinned = []string{}
			}
			if empty == nil {
				empty = []string{}
			}
			eq(t, "X labels with no ratio bar", snap, fam, empty, pinned)

			// THE Y AXIS, READ OFF THE PLOT THE RENDERER BUILDS.
			//
			// Not recomputed here: buildRatioPlot is the function p.Save is
			// handed, so this reads the same two numbers the SVG is drawn
			// with, including gonum's silent lowering of Y.Min under
			// ratioYFloor. Recomputing the formula in the gate would leave the
			// gate green for any change to the formula.
			pl, err := buildRatioPlot(fam, fm, "the-pinned-axis-gate")
			if err != nil {
				t.Errorf("%s: %s-ratio.svg: buildRatioPlot: %v", snap, fam, err)
				continue
			}
			if pl == nil {
				t.Errorf("%s: %s-ratio.svg is a published figure and "+
					"buildRatioPlot drew nothing for it", snap, fam)
				continue
			}
			gotY := [2]float64{pl.Y.Min, pl.Y.Max}
			wantY := [2]float64{want.yMin, want.yMax}
			if gotY != wantY {
				t.Errorf("%s: %s-ratio.svg Y axis = [%v, %v], pinned [%v, %v] — "+
					"the axis moved. Y.Min is min(ratioYFloor=%v, the smallest "+
					"bar) and Y.Max is maxRatio*1.15; on a log scale either end "+
					"moving redraws every bar in the figure at a new height "+
					"without any bar changing value",
					snap, fam, gotY[0], gotY[1], wantY[0], wantY[1], ratioYFloor)
			}

			// AND THE THROUGHPUT CHART'S AXIS, WHICH NOTHING HELD AT ALL.
			// gonum takes both ends from the data, so tMax is the fastest row
			// in the family and the tallest bar is drawn against it. An axis
			// nothing pins is an axis a change can relabel: `c.ns` in place of
			// `c.mbps` puts nanoseconds under "MB/s (higher is faster)".
			tp, err := buildThroughputPlot(fam, fm, "the-pinned-axis-gate")
			if err != nil {
				t.Errorf("%s: %s-throughput.svg: buildThroughputPlot: %v", snap, fam, err)
				continue
			}
			gotT := [2]float64{tp.Y.Min, tp.Y.Max}
			wantT := [2]float64{want.tMin, want.tMax}
			if gotT != wantT {
				t.Errorf("%s: %s-throughput.svg Y axis = [%v, %v], pinned "+
					"[%v, %v]. Both ends come from the data: the top of this "+
					"axis is the fastest MB/s in the family and every bar is "+
					"drawn as a fraction of it",
					snap, fam, gotT[0], gotT[1], wantT[0], wantT[1])
			}

			// THE LEGEND ENTRIES WITH A LABEL AND NO BAR.
			// TestNoChartedCellHasAnEmptyCorpus covers a swatch with no label
			// and this covers the other half of the pair. A ratio series is
			// empty when every library on that corpus is exactly the baseline;
			// a throughput series is empty when no row in it set bytes.
			var ratioEmpty, throughEmpty []string
			for _, c := range allCorpora {
				drawn := false
				for _, v := range fm[c] {
					if v.mbps != 0 {
						drawn = true
						break
					}
				}
				if !drawn {
					throughEmpty = append(throughEmpty, c)
				}
			}
			for _, c := range ratioCorpora {
				drawn := false
				for _, v := range fm[c] {
					if v.ns != fm[c]["this"].ns {
						drawn = true
						break
					}
				}
				if !drawn {
					ratioEmpty = append(ratioEmpty, c)
				}
			}
			eqEmpty := func(what string, got, pinned []string) {
				if got == nil {
					got = []string{}
				}
				if pinned == nil {
					pinned = []string{}
				}
				eq(t, what, snap, fam, got, pinned)
			}
			eqEmpty("ratio legend entries with no bar", ratioEmpty, want.ratioSeriesWithNoBar)
			eqEmpty("throughput legend entries with no bar", throughEmpty, want.throughputSeriesWithNoBar)
		}
	}
	// A pinned snapshot key that names no committed snapshot is a pin that can
	// never fire, and a whole figure nothing is holding.
	for fam, a := range chartedAxes {
		noDeadSnapshotPins(t, fmt.Sprintf("chartedAxes[%q]", fam), a)
	}
}

// THE FLOOR THE FIGURES ARE DRAWN WITH, NAMED ONCE.
//
// The ten pinned ratioYAxis values above are the gate; this is the message
// that says what happened. Six of those ten yMin values ARE this constant, so
// a change to it turns nine of the ten pins red with a diff of two floats and
// no explanation. Written down here so the explanation arrives with them.
func TestTheRatioFloorIsTheOneTheFiguresWereDrawnWith(t *testing.T) {
	const drawnWith = 0.5
	if ratioYFloor != drawnWith {
		t.Errorf("main.go's ratioYFloor is %v; docs/figures/*-ratio.svg were "+
			"rendered with %v. Every ratio figure's log axis restretches when "+
			"this moves — measured at 0.2: 283 of 322 <path> elements across "+
			"four published figures, with no bar changing value. Changing it "+
			"means re-rendering and saying so in docs/wrong.md",
			ratioYFloor, drawnWith)
	}
}

// THE COLLISIONS ARE GONE, AND THIS IS THE GATE THAT KEEPS THEM GONE.
//
// Three tests used to stand here — TestTheWinnerOfEveryCorpuslessCollidingCell
// IsPinned, TestEveryCorpuslessRatioBarNamesItsOperationMismatch and
// TestEveryCollidingRatioBaselineIsPinned. Each held a per-snapshot map of
// WHICH benchmark a colliding bar happened to be drawn from, because buildRows
// was last-write-wins over a shuffled snapshot and the answer was a coin toss
// taken at measurement time. What they measured, on the two snapshots the
// published figures were rendered from:
//
//	92 of 257 charted cells held more than one benchmark
//	51 of those 92 changed winner between the two snapshots, no code change
//	21 of the 30 ratio BASELINES collided; 9 changed benchmark between them
//	worst spread inside one cell: 13,593x at {streaming, "n=10000", gjson}
//
// and the bar a reader actually saw:
//
//	library     drawn    numerator                             like-for-like  overstated
//	stdlib      9.6394x  BenchmarkMarshalIndentRow/stdlib      3.4183x        2.820x
//	segmentio   9.4447x  BenchmarkMarshalIndentRow/segmentio   3.3492x        2.820x
//	sonic       7.7818x  BenchmarkMarshalIndentRow/sonic       2.7596x        2.820x
//
// an INDENTED marshal over a PLAIN one, 140406/49790 = 2.820 in all three
// because it is one denominator; 9.6394x was also maxRatio, so it set Y.Max
// for the whole of marshal-ratio.svg. streaming-ratio.svg had a decode over an
// encode at 2.3271x, and unmarshal-ratio.svg had a cold start over a warm one
// at 0.0084x, which is the figure saying stdlib unmarshals 118x faster than
// this library.
//
// buildRows now returns an error instead of picking, so the pins have nothing
// to hold: a colliding cell stops the render rather than drawing one of its
// candidates. The numbers above are kept here because they are what this test
// is for, and docs/wrong.md carries the entry.
func TestNoChartedCellHoldsMoreThanOneBenchmark(t *testing.T) {
	for p, r := range snapshotRuns(t) {
		if _, _, err := buildRows(r.Benches); err != nil {
			t.Errorf("%s: %v", filepath.Base(p), err)
		}
	}
}

// AND RED IS REACHABLE. A gate that has nothing left to catch passes exactly
// like a gate that cannot fire, and the test above is now the second kind
// unless something proves otherwise.
//
// The pair below is the real hazard, not an invented one: `map.go`'s
// parentCorpusTags deliberately classify the OLD name and the RENAMED name to
// the same cell, so that re-rendering a committed snapshot does not move a bar
// for want of a rename. A snapshot measured DURING a rename would hold both,
// and that is a duplicate the reader must not be shown one half of.
func TestBuildRowsRefusesTwoBenchmarksInOneChartedCell(t *testing.T) {
	old, renamed := "BenchmarkShapeDecodeMap/citm/ours", "BenchmarkShapeDecodeMap/any/citm/ours"
	if a, b := classify(old), classify(renamed); a != b {
		t.Fatalf("this probe assumes %s and %s share a cell; they are %v and %v",
			old, renamed, a, b)
	}
	_, _, err := buildRows([]bench{{Name: old, NsMin: 2311706}, {Name: renamed, NsMin: 7}})
	if err == nil {
		t.Fatal("buildRows drew a cell two benchmarks wrote and said nothing")
	}
	for _, want := range []string{old, renamed, "unmarshal"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %q: %v", want, err)
		}
	}

	// ... and it does NOT refuse in a family nothing is drawn from. `other` is
	// the bucket for rows that are not comparable with anything, and two of
	// them sharing a key costs the reader nothing.
	if _, _, err := buildRows([]bench{
		{Name: "BenchmarkUnmarshalAny/citm/ours", NsMin: 1},
		{Name: "BenchmarkParallelTwitterStruct/ours", NsMin: 2},
		{Name: "BenchmarkGetField/n=1000/gjson", NsMin: 3},
		{Name: "BenchmarkReadme/n=1000/gjson-Get", NsMin: 4},
	}); err != nil {
		t.Errorf("uncharted families are not drawn and must not stop a render: %v", err)
	}
}

// renamedBenchRows are the bench/ renames this round made, old name against
// new, and the property is that THEY LAND IN THE SAME CELL.
//
// A rename only reaches names measured after it, and every committed snapshot
// holds the old ones. Without map.go's parentCorpusTags the rename would fix
// the next run and leave two published figures still drawing the old cell —
// which is how a wrong bar survives its own fix. With them, the two forms are
// interchangeable and the figures do not move on the day the rename lands.
var renamedBenchRows = [][2]string{
	{"BenchmarkMarshalIndentRow/ours", "BenchmarkMarshalIndentRow/indent/ours"},
	{"BenchmarkMarshalIndentRow/stdlib", "BenchmarkMarshalIndentRow/indent/stdlib"},
	{"BenchmarkStreamDecode/ours", "BenchmarkStreamDecode/decode/ours"},
	{"BenchmarkStreamEncode/sonic", "BenchmarkStreamEncode/encode/sonic"},
	{"BenchmarkColdStartUnmarshal/goccy", "BenchmarkColdStartUnmarshal/coldstart/goccy"},
	{"BenchmarkReadme/n=100/jsonparser", "BenchmarkReadme/n=100/jsonparser-Get"},
	// Not renamed in bench/ — the parent name already says "DecodeMap" — but
	// the tag has to be idempotent for the day it is.
	{"BenchmarkShapeDecodeMap/citm/ours", "BenchmarkShapeDecodeMap/any/citm/ours"},
}

func TestEveryRenamedBenchRowLandsWhereTheOldNameDid(t *testing.T) {
	inSnapshot := map[string]bool{}
	for _, names := range snapshotNames(t) {
		for _, n := range names {
			inSnapshot[n] = true
		}
	}
	for _, pair := range renamedBenchRows {
		got, want := classify(pair[1]), classify(pair[0])
		if got != want {
			t.Errorf("%s classifies to %v and the name it replaced, %s, to %v. "+
				"Re-rendering a committed snapshot would move that bar for no "+
				"measured reason", pair[1], got, pair[0], want)
		}
		if !inSnapshot[pair[0]] {
			t.Errorf("%s is pinned as a name a committed snapshot holds and no "+
				"snapshot has it. Either the snapshots were replaced — drop the "+
				"pair — or the old name was never what this claims", pair[0])
		}
	}
}

// legacyRowOps is a rename carried backwards for ONE row, and it dies the day
// no committed snapshot needs it.
func TestEveryLegacyRowOpStillMatchesASnapshotRow(t *testing.T) {
	used := map[[2]string]bool{}
	for _, names := range snapshotNames(t) {
		for _, n := range names {
			segs := strings.Split(strings.TrimPrefix(n, "Benchmark"), "/")
			if len(segs) < 2 {
				continue
			}
			lib, variant := splitLibrary(segs[len(segs)-1])
			if variant == "" {
				used[[2]string{"Benchmark" + segs[0], lib}] = true
			}
		}
	}
	for k := range legacyRowOps {
		if !used[k] {
			t.Errorf("legacyRowOps carries %v and no committed snapshot has a "+
				"row it applies to. The snapshots have moved past the rename; "+
				"drop the entry rather than leaving a rule nothing exercises", k)
		}
	}
}

// A CHARTED SERIES WITH AN EMPTY CORPUS DRAWS A COLOUR SWATCH AND NO LABEL.
//
// `p.Legend.Add(corpus, bar)` with corpus "" is a legend entry the reader
// cannot read: unmarshal-ratio.svg had 17 series and 16 readable labels,
// marshal-ratio.svg 10 and 9, and on marshal the unlabelled one was the series
// carrying BenchmarkMarshalIndentRow over a plain BenchmarkMarshalStruct — the
// 2.82x. Four parents load twitter and say so nowhere in their names; they now
// carry it through parentCorpusTags.
func TestNoChartedCellHasAnEmptyCorpus(t *testing.T) {
	charted := chartedFamiliesUnderTest()
	for p, names := range snapshotNames(t) {
		for _, n := range names {
			c := classify(n)
			if charted[c.Family] && c.Corpus == "" {
				t.Errorf("%s: %s is drawn on %s-*.svg with no corpus, so its "+
					"legend entry is a swatch with nothing beside it. Give the "+
					"parent a corpus tag in map.go", filepath.Base(p), n, c.Family)
			}
		}
	}
}

// throughputOnlyCells IS EVERY CHARTED CELL DRAWN ON A THROUGHPUT FIGURE AND
// ON NO RATIO FIGURE, and nothing counted them.
//
// A corpus with no `this` row has no baseline, so `buildRatioPlot` leaves it
// out and `buildThroughputPlot` draws it anyway. The reader sees a bar on one
// figure of a pair and nothing on the other, with no mark on either saying
// which rows are missing or why. README.md carries a blockquote for the
// eighteen streaming ones; the eight validate ones are on the four
// BenchmarkSmall corpora where only goccy and stdlib were measured.
//
// `xWithNoRatioBar` is NOT this check. It is per X CATEGORY — a library with
// nothing anywhere on the ratio chart — and it is pinned for `streaming`
// alone. A 27th cell on a corpus that already has one moves neither it nor
// `legendThroughput` nor `legendRatio`. Measured: adding
// `BenchmarkSmall/config-2KB/sonic-Valid` to compare-2026-08-22.json
// classifies {validate, config-2KB, sonic}, draws it on
// validate-throughput.svg, leaves it off validate-ratio.svg, and the whole
// suite stayed at RC=0 across three runs.
//
// One list, not one per snapshot: the set is IDENTICAL on all three committed
// snapshots, which is itself worth holding — it says the gap is a property of
// what the harness measures and not of any one run.
var throughputOnlyCells = []string{
	"streaming|n=100|fastjson",
	"streaming|n=100|gjson-Valid+Get",
	"streaming|n=100|goccy",
	"streaming|n=100|minio",
	"streaming|n=100|sonic",
	"streaming|n=100|stdlib",
	"streaming|n=1000|fastjson",
	"streaming|n=1000|gjson-Valid+Get",
	"streaming|n=1000|goccy",
	"streaming|n=1000|minio",
	"streaming|n=1000|sonic",
	"streaming|n=1000|stdlib",
	"streaming|n=10000|fastjson",
	"streaming|n=10000|gjson-Valid+Get",
	"streaming|n=10000|goccy",
	"streaming|n=10000|minio",
	"streaming|n=10000|sonic",
	"streaming|n=10000|stdlib",
	"validate|config-2KB|goccy",
	"validate|config-2KB|stdlib",
	"validate|list-20KB|goccy",
	"validate|list-20KB|stdlib",
	"validate|small-200B|goccy",
	"validate|small-200B|stdlib",
	"validate|tiny-64B|goccy",
	"validate|tiny-64B|stdlib",
}

// throughputOnlyIn is the set for one snapshot: every charted cell whose
// corpus has no `this` row, keyed "family|corpus|library".
func throughputOnlyIn(t *testing.T, r run) map[string]bool {
	t.Helper()
	rows, _, err := buildRows(r.Benches)
	if err != nil {
		t.Fatalf("buildRows: %v", err)
	}
	out := map[string]bool{}
	for _, fam := range chartedFamilies {
		for corpus, cm := range rows[fam] {
			if _, hasBaseline := cm["this"]; hasBaseline {
				continue
			}
			for lib := range cm {
				out[fam+"|"+corpus+"|"+lib] = true
			}
		}
	}
	return out
}

// throughputOnlyComplaints is the comparison itself, returned rather than
// reported, so that the gate can run it on a snapshot it EXPECTS to fail and
// check that it does.
func throughputOnlyComplaints(pinned, got map[string]bool) []string {
	var out []string
	for key := range got {
		if !pinned[key] {
			out = append(out, "unpinned "+key)
		}
	}
	for key := range pinned {
		if !got[key] {
			out = append(out, "dead pin "+key)
		}
	}
	sort.Strings(out)
	return out
}

func TestEveryThroughputOnlyCellIsPinned(t *testing.T) {
	pinned := map[string]bool{}
	for _, c := range throughputOnlyCells {
		if pinned[c] {
			t.Errorf("throughputOnlyCells lists %s twice", c)
		}
		pinned[c] = true
	}
	seen := map[string]int{}
	snaps := 0
	for p, r := range snapshotRuns(t) {
		snap := filepath.Base(p)
		got := throughputOnlyIn(t, r)
		snaps++
		for key := range got {
			seen[key]++
		}
		for _, c := range throughputOnlyComplaints(pinned, got) {
			t.Errorf("%s: %s. A cell with no `this` row is drawn on "+
				"<family>-throughput.svg and left off <family>-ratio.svg, and "+
				"a reader sees a bar on one figure of a pair and nothing on "+
				"the other. Give the corpus a `this` row, or write the cell "+
				"down in throughputOnlyCells and say so in README.md", snap, c)
		}
	}
	if snaps == 0 {
		t.Fatal("no snapshot was read; this gate passed over nothing")
	}
	for key, n := range seen {
		if n != snaps {
			t.Errorf("%s is a throughput-only cell on %d of the %d committed "+
				"snapshots. The set has been identical on all of them, which is "+
				"what says the gap is in what the harness measures rather than "+
				"in one run", key, n, snaps)
		}
	}
	if !t.Failed() {
		t.Logf("%d cells on a throughput figure and on no ratio figure, the same "+
			"set on all %d snapshots", len(pinned), snaps)
	}

	// AND RED IS REACHABLE, which is the half that was missing.
	//
	// A 27th cell on a corpus that already has one moves nothing else: the x
	// categories are the same, both legends are the same, and `xWithNoRatioBar`
	// is per x category and pinned for `streaming` alone, so the eight validate
	// cells were never held by it either. Measured before this gate existed:
	// adding this row to compare-2026-08-22.json drew it on
	// validate-throughput.svg, left it off validate-ratio.svg, and the whole
	// suite came back RC=0 three runs running.
	const newRow = "BenchmarkSmall/config-2KB/sonic-Valid"
	const newCell = "validate|config-2KB|sonic"
	if pinned[newCell] {
		t.Fatalf("%s is already pinned; this probe needs a cell that is not", newCell)
	}
	probe := pickSnapshot(t, "compare-2026-08-22.json")
	probe.Benches = append(append([]bench(nil), probe.Benches...),
		bench{Name: newRow, NsMin: 1234, Mbps: 567})
	got := throughputOnlyComplaints(pinned, throughputOnlyIn(t, probe))
	if len(got) != 1 || got[0] != "unpinned "+newCell {
		t.Errorf("adding %s to the snapshot produced the complaints %q; it has "+
			"to produce exactly [\"unpinned %s\"]. This gate's failure is no "+
			"longer reachable and it is passing over nothing",
			newRow, got, newCell)
	}
}

// EVERY LIBRARY NAME IN knownLibraries, AND THE X CATEGORY IT DRAWS UNDER.
//
// knownLibraries maps a benchmark-name segment to an X-AXIS CATEGORY, and the
// position along x is what says which library a bar belongs to. Nothing read
// the mapping. Measured: swap the VALUES of two entries —
//
//	"jsoniter":  "segmentio",
//	"segmentio": "jsoniter",
//
// — and every gate in this repository is RC=0, twice, while marshal-ratio.svg,
// marshal-throughput.svg, unmarshal-ratio.svg and unmarshal-throughput.svg all
// draw jsoniter's bars under segmentio's tick and back. Two reasons, both of
// them the same shape: `chartedAxes.x` pins the SET of x labels and the set is
// sorted, so a permutation of the values is invariant under it; and TestClassify
// pinned ten names, none of them a jsoniter or a segmentio row. The control
// says the hole is specific: the same swap on `parentCorpusTags` IS red,
// because those values are corpus names and the corpus is pinned per cell.
//
// THE CENSUS COMES FROM THE SOURCE. The pin below is checked in both
// directions against knownLibraries itself — every key of the map has a pin,
// every pin names a key — so a library added to map.go without a pin is red
// here rather than covered by a count taken from the pin list. And the value
// is read back THROUGH classify, not out of the map, so splitLibrary's
// longest-match walk is on the path too.
var knownLibraryXCategories = map[string]string{
	"ours":       "this",
	"sonic":      "sonic",
	"goccy":      "goccy",
	"stdlib":     "stdlib",
	"jsoniter":   "jsoniter",
	"segmentio":  "segmentio",
	"fastjson":   "fastjson",
	"minio":      "minio",
	"gjson":      "gjson",
	"sjson":      "sjson",
	"easyjson":   "easyjson",
	"jsonv2":     "jsonv2",
	"jsonparser": "jsonparser",
}

func TestEveryKnownLibraryDrawsUnderTheXCategoryItIsPinnedTo(t *testing.T) {
	for seg := range knownLibraries {
		if _, ok := knownLibraryXCategories[seg]; !ok {
			t.Errorf("map.go's knownLibraries carries %q and nothing pins which x "+
				"category it draws under. A library whose column is decided by an "+
				"unread map is a bar under whichever tick the map happens to say",
				seg)
		}
	}
	for seg, want := range knownLibraryXCategories {
		if _, ok := knownLibraries[seg]; !ok {
			t.Errorf("%q is pinned to the x category %q and map.go's "+
				"knownLibraries has no such entry; the pin is dead", seg, want)
			continue
		}
		// Through classify, on a name shaped like the harness's own, so
		// splitLibrary's longest-match walk is exercised rather than the map
		// read directly.
		name := "BenchmarkShapeValid/twitter/" + seg
		if got := classify(name).Library; got != want {
			t.Errorf("classify(%q).Library = %q, pinned %q — the bar for %s "+
				"lands under a different x tick than the one it is labelled with",
				name, got, want, seg)
		}
	}
	if len(knownLibraries) != len(knownLibraryXCategories) {
		t.Errorf("map.go's knownLibraries has %d entries and %d are pinned",
			len(knownLibraries), len(knownLibraryXCategories))
	}
	if !t.Failed() {
		t.Logf("%d library segments in map.go, %d pinned x categories, all agreeing "+
			"through classify", len(knownLibraries), len(knownLibraryXCategories))
	}
}
