package main

// WHAT THE SNAPSHOT GATES CANNOT SEE, SEEN.
//
// map_test.go's four mechanisms all read the frozen `docs/bench/compare-*.json`
// files. That makes them a gate on THE MAPPER and on nothing else: `bench/` is
// where the benchmark names are actually written, and a change there reaches a
// published figure by way of the next `make bench-suite` without any gate in
// this repository having looked at it. Three mutations were applied to prove
// it, each of them moving or withholding bars on a figure README.md embeds, and
// each of them left `make test-nested`, `make vet-vs` and the four mapper tests
// at RC=0:
//
//	A  bench/stream_test.go:206  s.name+"/sonic" -> s.name+"/configstd-sonic"
//	   {streaming, tweet-2KB, sonic} becomes {streaming, tweet-2KB, other}: the
//	   sonic bars leave streaming-*.svg and merge into the shared `other` bar.
//	B  a new BenchmarkDecodeShapes/twitter/{ours,sonic,stdlib} in bench/
//	   classifies to {other, twitter, *} -- a three-library comparison drawn
//	   nowhere, and nothing says so.
//	C  map.go's "jsoniter" -> "jsonv2" relabels 10 snapshot rows; `jsoniter` is
//	   an X-axis label on the committed marshal-ratio.svg today.
//
// C is a mapper edit and is killed in map_test.go, by pinning each charted
// figure's X axis and legend. A and B are bench/ edits and are killed here.
//
// FIVE MORE DOORS OF THE SAME SHAPE WERE OPEN AFTER THAT, each one a position
// this file walked past in silence rather than reported. Every one of them was
// gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through all four gates here,
// and every one of them moves or adds a bar on a figure README.md embeds:
//
//	D  `run := b.Run; run(s.name+"/jsoniter", …)` — a `.Run` reached as a
//	   VALUE. Every check here started from a CallExpr whose Fun is `X.Run`.
//	   benchRunCallSites stayed 147. -> valueRun.
//	E  `"tiny-64B": tinyDoc` — the VALUE half of a key-value element reached
//	   neither return of tableLits, so the document under a pinned label could
//	   be swapped or edited in place. -> tableLits, benchTableNonLiterals.
//	F  `func init() { shapeNames = append(shapeNames, "brandnew") }` — a table
//	   BUILT rather than declared. Every pin here reads declarations.
//	   -> tableWritesIn, benchTableTouches. bench/ has one such write already, and
//	   it is not a mutation: `smallDocs` gains two of its four corpora in
//	   `small_test.go`'s init.
//	G  `[]int{4, 16, 64, 256}` -> `{4, 16, 64, 512}` — a non-STRING basic
//	   literal element was dropped with no report, and those four integers are
//	   `n=4`/`n=16`/`n=64`/`n=256`, four of the ten legend entries on
//	   marshal-ratio.svg and marshal-throughput.svg. -> tableLits.
//	H  benchLibraryRoots was an ALLOWLIST nothing checked. `jsonv2`, `jlexer`
//	   and `jwriter` were imported and measured with no root in it, so
//	   bench/jsonv2_test.go had no benchLibraryEntryPoints row at all.
//	   -> TestEveryImportInBenchIsClassified.
//
// HARVESTED, NOT RUN. At the initial harvest, `cd bench && go test -list
// 'Benchmark.*' .` printed 43 names and not one sub-benchmark -- 43 and not 44, because
// BenchmarkJSONv2Native is behind //go:build goexperiment.jsonv2 and the
// ordinary build does not have it. The sub-names a figure is made of come from
// `b.Run`, which exists only while the benchmark runs, and running this harness
// means running the comparison suite: minutes, on a quiet machine, which is the
// one thing a `make verify` must not need. So the names are read out of the
// SOURCE with go/parser, in milliseconds, with no build. The current pins
// include BenchmarkCPPPeer: 45 functions and 148 b.Run call sites.
//
// THE RULE, in three tiers, each reached only when the one above it names no
// library `knownLibraries` recognises:
//
//  1. the string literals inside the first argument of every `b.Run(` call;
//  2. every string literal in the enclosing function's body -- the sub-name is
//     built from a variable, and the variable's values are literals in the
//     function (BenchmarkColdStartUnmarshal's `libs` table, BenchmarkStreamEncode's
//     `run(...)` helper calls);
//  3. every string literal in the file's package-level `var` declarations --
//     the table is a package variable (selectivity_test.go's `unmarshalers`,
//     shapes_test.go's library list, which is what the PUBLISHED validate
//     figure is made of).
//
// Tiers 2 and 3 pull in error-format strings and fixture text along with the
// library names. That noise is pinned rather than filtered: a filter is a place
// for a rename to hide.
//
// WHAT THIS STILL DOES NOT SEE, exactly:
//
//   - the values substituted into `%s`/`%d` verbs, and any `+` operand that is
//     not a literal. In almost every row the verb is the CORPUS and the library
//     is in the literal, which is the way round that matters for the X axis.
//   - build tags: bench/jsonv2_test.go is behind //go:build goexperiment.jsonv2
//     and go/parser reads it anyway, which is wanted here -- `make vet-v2` is
//     what compiles it.
//   - BenchmarkUnmarshalCitmStruct, BenchmarkUnmarshalFloatSlice and
//     BenchmarkMarshalMapAllocs have no `b.Run` of their own. The first two get
//     their six sub-names from the `benchAll` helper, which is harvested under
//     its own name below; the third has no sub-benchmark at all.
//   - whether a harvested name is ever MEASURED. A benchmark the runner skips
//     past its discovery threshold is in this table and in no snapshot;
//     BenchmarkScale is exactly that today.
//   - what a non-literal table position EVALUATES TO. Every such position is
//     now reported and pinned as source text in benchTableNonLiterals, so a new
//     one and a renamed one are both red — but `fmt.Sprintf("shape-%s", x)` is
//     pinned as that expression and not as the corpus it produces, and a
//     `const` whose value changes under an unchanged identifier moves a bar
//     with the pin still green. Same for a table WRITE: benchTableTouches pins
//     `smallDocs["config-2KB"] = cfg` as that text, not as the ~2 KB document
//     `cfg` holds. Reading any of them would mean type-checking bench/, which
//     means building it.
//   - a `b.Run` reached through a value that is not syntactically `X.Run`:
//     `var f func(string, func(*testing.B)) bool` assigned from `b.Run` in one
//     file and called in another is caught at the ASSIGNMENT (valueRun) and
//     nowhere else, so deleting the assignment while keeping the call would be
//     a compile error and not a silent skip.
//
//     THIS LINE USED TO END "but a `b.Run` reached through an interface method
//     set would be invisible", AND THAT WAS WRONG IN BOTH DIRECTIONS. Measured,
//     four spellings appended to BenchmarkSmall in one gofmt-clean, `cd bench
//     && go vet` RC=0 build — an interface VARIABLE (`var r runner = b;
//     r.Run(…)`), an interface PARAMETER (`func sub(r runner, …) { r.Run(…) }`),
//     an EMBEDDED *testing.B field (`wrapB{b}.Run(…)`) and the METHOD
//     EXPRESSION `(*testing.B).Run(b, …)` — and all four came back RED from
//     oddRecv in the same run. The receiver in each is either a plain
//     identifier that is not a *testing.B, or not an identifier at all, and
//     both are reported.
//
//     The one silent position was the receiver named `t`, which was skipped by
//     NAME so bench/'s single genuine subtest would not be reported, and was
//     named nowhere. `t := b; t.Run(name+"/jsoniter", …)` inside a Benchmark
//     was RC=0 with benchRunCallSites still 147. The receiver is now judged by
//     the TYPE ITS NAME IS DECLARED WITH — see the walk in harvestBench.

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// benchmarkFunctionsInBench is every `func Benchmark*` declared in bench/.
//
// A name here that is in neither snapshotFamilies nor benchParentsWithNoSnapshotRows
// is a benchmark nobody has said where it is drawn — which is mutation B.
var benchmarkFunctionsInBench = []string{
	"BenchmarkAccessShape",
	"BenchmarkArrayDepth",
	"BenchmarkArrayDepthValid",
	"BenchmarkCPPPeer",
	"BenchmarkColdStartUnmarshal",
	"BenchmarkCorpus",
	"BenchmarkDepth",
	"BenchmarkDepthValid",
	"BenchmarkEasyjson",
	"BenchmarkEquivalentWork",
	"BenchmarkEscapeScan",
	"BenchmarkGetField",
	"BenchmarkHandwritten",
	"BenchmarkJSONv2Native",
	"BenchmarkMarshalDecoded",
	"BenchmarkMarshalIndentRow",
	"BenchmarkMarshalMap",
	"BenchmarkMarshalMapAllocs",
	"BenchmarkMarshalStruct",
	"BenchmarkMarshalStructGenerated",
	"BenchmarkParallelTwitterStruct",
	"BenchmarkReadme",
	"BenchmarkRepeatedLookups",
	"BenchmarkSMLMarshal",
	"BenchmarkSMLUnmarshal",
	"BenchmarkScale",
	"BenchmarkSelectivity",
	"BenchmarkSetPathRow",
	"BenchmarkShapeDecodeMap",
	"BenchmarkShapeValid",
	"BenchmarkSmall",
	"BenchmarkStreamDecode",
	"BenchmarkStreamDecodeLong",
	"BenchmarkStreamEncode",
	"BenchmarkStreamShapes",
	"BenchmarkTextOps",
	"BenchmarkUnmarshalAny",
	"BenchmarkUnmarshalCanadaStruct",
	"BenchmarkUnmarshalCitmStruct",
	"BenchmarkUnmarshalFloatSlice",
	"BenchmarkUnmarshalScanned",
	"BenchmarkUnmarshalStruct",
	"BenchmarkValidUTF8",
	"BenchmarkWhy",
	"BenchmarkWidgetGet",
}

// benchParentsWithNoSnapshotRows: declared in bench/, absent from every
// committed snapshot, and therefore absent from snapshotFamilies. Each one
// needs a reason, because "no snapshot rows" and "drawn nowhere" look the same
// from the mapper's side and only one of them is fine.
var benchParentsWithNoSnapshotRows = map[string]string{
	"BenchmarkCPPPeer": "the matched C++ peer family was added after the committed historical comparison snapshots; its parse/walk/consume/lookup rows are measured by explicit benchsession plans and are not plotted by those historical figures",
	// ArrayDepth, ArrayDepthValid, Depth, DepthValid and Selectivity were here
	// as "added after compare-2026-08-08". compare-2026-08-22.json measured
	// them, so they are in snapshotFamilies now and an entry here would be a
	// contradiction the gate reports.
	"BenchmarkJSONv2Native": "behind //go:build goexperiment.jsonv2, so no ordinary run produces it; make bench-v2 and make vet-v2 are its lanes",
	"BenchmarkScale":        "the runner skips it past its discovery threshold (1MB..512MB rows); its names are pinned in TestEveryHarnessBenchmarkNameClassifies",
}

// benchRunNameFragments is the harvest, pinned. Regenerating it by hand is the
// point: a diff here is a benchmark rename, and a benchmark rename moves or
// deletes a bar on a published figure. Say so in docs/wrong.md and re-render.
var benchRunNameFragments = map[string][]string{
	"BenchmarkAccessShape":            {"early/gjson", "early/jsonparser", "early/ours", "late/gjson", "late/jsonparser", "late/ours", "many/gjson", "many/jsonparser", "many/ours"},
	"BenchmarkArrayDepth":             {"%s depth %d decoded a different document than ", "%s depth %d: %v", "d%d/%s", "depth %d: %v", "encoding/json", "goccy", "ours", "sonic", "stdlib"},
	"BenchmarkArrayDepthValid":        {"%s called depth %d invalid", "d%d/%s", "depth %d: the fixture is not valid JSON", "goccy", "invalid", "ours", "sonic", "stdlib"},
	"BenchmarkCPPPeer":                {"/", "/ours"},
	"BenchmarkColdStartUnmarshal":     {"coldstart/", "goccy", "ours", "sonic", "stdlib"},
	"BenchmarkCorpus":                 {"%s/fastjson", "%s/gjson-Valid", "%s/goccy", "%s/minio", "%s/ours-Parse", "%s/ours-Scan", "%s/sonic", "%s/stdlib"},
	"BenchmarkDepth":                  {"%s depth %d decoded a different document than ", "%s depth %d: %v", "d%d/%s", "depth %d: %v", "encoding/json", "goccy", "ours", "sonic", "stdlib"},
	"BenchmarkDepthValid":             {"%s called depth %d invalid", "d%d/%s", "depth %d: the fixture is not valid JSON", "goccy", "invalid", "ours", "sonic", "stdlib"},
	"BenchmarkEasyjson":               {"canada", "easyjson and stdlib disagree on canada", "easyjson and stdlib disagree on twitter", "easyjson marshal output differs from encoding/json", "marshal-twitter", "marshal-twitter-ours", "twitter", "unmarshal-canada", "unmarshal-canada-ours", "unmarshal-twitter", "unmarshal-twitter-ours"},
	"BenchmarkEquivalentWork":         {"unvalidated/gjson-Get", "unvalidated/ours-Scan+Get", "validating/gjson-Valid+Get", "validating/ours-Parse+Get"},
	"BenchmarkEscapeScan":             {"\"\\<>&", "abcdefgh", "n=%d/kernel", "n=%d/word"},
	"BenchmarkGetField":               {"n=%d/fastjson", "n=%d/gjson", "n=%d/goccy", "n=%d/jsonparser", "n=%d/minio", "n=%d/ours", "n=%d/sonic"},
	"BenchmarkHandwritten":            {"floor", "ours-MarshalTo"},
	"BenchmarkJSONv2Native":           {"canada", "citm", "marshal-twitter-struct", "twitter", "unmarshal-canada-struct", "unmarshal-citm-struct", "unmarshal-twitter-struct"},
	"BenchmarkMarshalDecoded":         {"/sorted/goccy", "/sorted/ours", "/sorted/sonic-std", "/sorted/stdlib", "/unsorted/ours", "/unsorted/sonic"},
	"BenchmarkMarshalIndentRow":       {"", "  ", "%s differs from encoding/json", "goccy", "indent/", "ours", "outputs differ at %d vs %d bytes", "segmentio", "sonic", "stdlib", "twitter"},
	"BenchmarkMarshalMap":             {"goccy", "ours", "sonic-std", "stdlib", "unsorted-ours", "unsorted-sonic"},
	"BenchmarkMarshalStruct":          {"goccy", "jsoniter", "ours", "ours-", "ours-Fast", "ours-MarshalTo", "ours-Std.Marshal", "segmentio", "sonic-default-NOT-comparable", "sonic-std", "stdlib"},
	"BenchmarkMarshalStructGenerated": {"ours-generated", "ours-generated-MarshalTo"},
	"BenchmarkParallelTwitterStruct":  {"goccy", "ours", "sonic", "stdlib", "twitter"},
	"BenchmarkReadme":                 {"n=%d/fastjson", "n=%d/gjson-Get", "n=%d/gjson-Valid+Get", "n=%d/goccy", "n=%d/jsonparser-Get", "n=%d/minio", "n=%d/ours-Parse", "n=%d/ours-Scan", "n=%d/sonic", "n=%d/stdlib"},
	"BenchmarkRepeatedLookups":        {"q=%d/gjson", "q=%d/gjson-parsed", "q=%d/ours"},
	"BenchmarkSMLMarshal":             {"%s/%s: %v", "%s/%s: output differs from encoding/json", "/", "goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
	"BenchmarkSMLUnmarshal":           {"%s/%s: %v", "%s/%s: decode disagrees with encoding/json", "/", "goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
	"BenchmarkScale":                  {"/goccy-Valid-is-a-decode", "/ours-Parse", "/ours-Scan", "/stdlib-Valid"},
	"BenchmarkSelectivity":            {"", "%s width %d: %+v != %+v", "%s width %d: %v", "goccy", "ours", "sonic", "stdlib", "w%d/%s", "width %d: %v", "width %d: stdlib itself decoded nothing: %+v"},
	"BenchmarkSetPathRow":             {"/ours", "/sjson"},
	"BenchmarkShapeDecodeMap":         {"%s/%s: %v", "/", "goccy", "ours", "sonic", "stdlib"},
	"BenchmarkShapeValid":             {"%s: validity disagreement", "/", "goccy", "invalid", "ours", "sonic", "stdlib"},
	"BenchmarkSmall":                  {"/fastjson", "/goccy-Valid-is-a-decode", "/minio", "/ours-Parse", "/stdlib-Valid"},
	"BenchmarkStreamDecode":           {"decode/goccy", "decode/ours", "decode/sonic", "decode/stdlib"},
	"BenchmarkStreamDecodeLong":       {"abcdefgh", "field="},
	"BenchmarkStreamEncode":           {"alpha", "beta", "encode/", "gamma", "goccy", "ours", "record-", "sonic", "stdlib"},
	"BenchmarkStreamShapes":           {"/goccy", "/ours", "/sonic", "/stdlib"},
	"BenchmarkTextOps":                {"/Compact/ours", "/Compact/stdlib", "/Indent/ours", "/Indent/stdlib", "/Valid/goccy-is-a-decode", "/Valid/ours", "/Valid/sonic", "/Valid/stdlib"},
	"BenchmarkUnmarshalAny":           {"%s/goccy", "%s/ours", "%s/sonic", "%s/stdlib"},
	"BenchmarkUnmarshalCanadaStruct":  {"canada", "decoders disagree", "goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
	"BenchmarkUnmarshalScanned":       {"ours-Parse+Unmarshal", "ours-Scan+Unmarshal"},
	"BenchmarkUnmarshalStruct":        {"goccy", "ours", "sonic", "stdlib"},
	"BenchmarkValidUTF8":              {"n=%d/%s/simd", "n=%d/%s/stdlib"},
	"BenchmarkWhy":                    {"gjson.Get alone (stops at first match)", "gjson.Valid (scalar, keeps nothing)", "ours.Parse (index + grammar walk)", "ours.Scan (vector, builds an index)", "q=%d/gjson-rescans", "q=%d/ours-index-once"},
	"BenchmarkWidgetGet":              {"fastjson", "gjson", "jsonparser", "ours", "ours-GetMany3", "ours-second-query"},
	"benchAll":                        {"goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
}

// benchRunCallSites is how many `b.Run(` calls the harvest saw. A harvester
// that quietly stops matching -- a receiver renamed off `b`, a helper moved --
// looks exactly like a clean tree, so the count is pinned too.
const benchRunCallSites = 148

// namesALibrary reports whether any "/"-separated segment of any literal
// resolves through knownLibraries, using classify's own suffix rules.
func namesALibrary(lits []string) bool {
	for _, l := range lits {
		for _, seg := range strings.Split(l, "/") {
			seg = strings.TrimSuffix(seg, "-is-a-decode")
			if i := strings.LastIndexByte(seg, '-'); i >= 0 {
				seg = seg[:i]
			}
			if _, ok := knownLibraries[seg]; ok {
				return true
			}
		}
	}
	return false
}

type harvest struct {
	funcs        []string                     // every `func Benchmark*` in bench/
	fragments    map[string][]string          // declaring function -> sorted, deduped literals
	runSites     int                          // `b.Run(` calls seen
	oddRecv      []string                     // `X.Run(` where X is not a plain ident, or is neither b nor t
	tables       map[string][]string          // corpus tables: "file.go:ident" and function name -> literals
	tableOdd     map[string][]string          // the same tables' NON-literal elements, rendered as source
	tableRows    map[string][]string          // the same tables' rows, strings in source order
	tableTouches map[string][]string          // "file.go:func" -> run-time writes to a package-level table, and hand-offs of one
	entry        map[string][]string          // file -> the library entry points it calls
	imports      map[string]string            // import identifier -> the path it is bound to, across bench/
	importDup    []string                     // identifiers bound to TWO paths, which the map alone cannot show
	methodRun    []string                     // `.Run(` inside a METHOD, which the fragment harvest never enters
	litRun       []string                     // `.Run(` inside a PACKAGE-LEVEL FUNC LITERAL, which no decl loop enters
	valueRun     []string                     // `.Run` reached as a VALUE, which is in no call position at all
	extTypes     map[string]bool              // every `pkg.Type` bench/ names in a type position
	tableVars    map[string]bool              // "file.go:name" for every package-level var that CAN hold a corpus
	fixtures     map[string]string            // "file.go:name" -> size and digest of a WHOLE-DOCUMENT literal
	contentVars  map[string]bool              // table vars whose initialiser mentions a string at all
	pkgConsts    map[string]string            // "file.go:NAME" -> the pinned value of a package-level const
	setBytes     map[string][]string          // "file.go:func" -> the ARGUMENT SOURCE of every b.SetBytes there
	divisors     map[string]map[string]string // benchmark func -> row label ("" = every row) -> benchFixtureBytes key
	runBodies    map[string][]string          // "file.go:func" -> the BODY of every b.Run closure there, as source
}

// assignRoot renders the identifier an assignment target is rooted at —
// `smallDocs` for `smallDocs["config-2KB"]` — or "" when the target is not
// rooted at a plain identifier.
//
// THE TYPE ASSERTION WAS THE ONE STEP MISSING, AND IT IS THE ONE THAT UNDOES A
// DECLARED TYPE. `any` is deliberately a holder — an `any` holds a map — and
// the only way to write through one is to assert it back:
//
//	var probeAny any = smallDocs
//	func init() { probeAny.(map[string]string)["config-2KB"] = "…" }
//
// The target is an *ast.IndexExpr over an *ast.TypeAssertExpr, and the loop
// stopped at the assertion and returned "". gofmt-clean, `cd bench && go vet`
// RC=0 and RC=0 through every gate here, with `config-2KB` measuring another
// document on three figures.
func assignRoot(e ast.Expr) string {
	for {
		switch v := e.(type) {
		case *ast.Ident:
			return v.Name
		case *ast.IndexExpr:
			e = v.X
		case *ast.ParenExpr:
			e = v.X
		case *ast.SliceExpr:
			e = v.X
		case *ast.SelectorExpr:
			e = v.X
		case *ast.StarExpr:
			e = v.X
		case *ast.TypeAssertExpr:
			e = v.X
		case *ast.UnaryExpr:
			// `&smallDocs` is the same table one address-of out. A package
			// var initialised from it — `var docsPtr = &smallDocs` — writes
			// through `(*docsPtr)[k]`, and a table handed to a helper as
			// `grow(&shapeNames)` is written by a body this walk cannot see.
			if v.Op != token.AND {
				return ""
			}
			e = v.X
		default:
			return ""
		}
	}
}

// unparen strips redundant parentheses, which is how `(*docsPtr)["config-2KB"]`
// is written and the only way a deref can be indexed.
func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

// appendCanWriteBelowLen reports whether `append(t[lo:hi:max], …)` can write an
// index BELOW `len(t)` — the only way an append over a re-slice can change an
// element a published figure reads.
//
// `hi` is what sets the length of the operand, so the append writes `t[hi]`.
// With no `hi` there is no index below `len(t)` it can reach: `append(t[1:],
// "x")` writes `t[len(t)]`, which is past the end of everything a figure sees.
// With `max` equal to `hi` the operand's capacity is its length, so the append
// ALWAYS reallocates and the original backing array is untouchable — which is
// exactly `append(t[:0:0], t...)`, the canonical clone.
//
// TEXTUAL EQUALITY IS THE WHOLE TEST, and it is the conservative direction:
// `t[:0:0]` and `t[:n:n]` are recognised, and a `max` spelled differently from
// an equal `hi` is still reported.
func appendCanWriteBelowLen(fset *token.FileSet, se *ast.SliceExpr) bool {
	if se.High == nil {
		return false
	}
	if se.Max == nil {
		return true
	}
	return exprText(fset, se.Max) != exprText(fset, se.High)
}

// zeroLenSlice reports whether a slice expression has length ZERO from its own
// text — `t[:0]`, `t[0:0]` and `t[i:i]` — which is what makes a `copy` into it
// write nothing at all. An absent low bound is `0`.
func zeroLenSlice(fset *token.FileSet, e ast.Expr) bool {
	se, ok := e.(*ast.SliceExpr)
	if !ok || se.High == nil {
		return false
	}
	low := "0"
	if se.Low != nil {
		low = exprText(fset, se.Low)
	}
	return low == exprText(fset, se.High)
}

// chanElemType gives the ELEMENT TYPE of a syntactic channel type — `[]string`
// for `chan []string` — through any number of parentheses and bench/-declared
// type names, or nil when the expression names no channel.
//
// A CHANNEL IS A HAND-OFF AND THERE WAS NO ARM FOR ONE ANYWHERE IN THIS WALK.
// `case *ast.FuncType, *ast.ChanType: return false` in holdsATable was the
// whole of what this file said about channels, and it says the right thing —
// a channel is not a table — while leaving both ends of the hand-off unread:
//
//	var probeCh = make(chan []string, 1)
//	func probeFeed()  { probeCh <- shapeNames }
//	func probeDrain() { for row := range probeCh { row[0] = "brandnew" } }
//
// gofmt-clean, `cd bench && go vet` RC=0, RC=0 through every gate here TWICE,
// and NEITHER half reported: there is no *ast.SendStmt arm in the write loop,
// and the range arm reached only `pkgFuncs`. `row[0]` is `numbers`, a legend
// entry on both validate figures. `select { case row := <-ch: … }` and
// `row, ok := <-ch` are the same silence.
//
// The element type is what keeps this narrow. A `chan struct{}` and a
// `chan int` carry nothing a corpus can be behind, so nothing binds for them;
// `huge_test.go:watchHeap`'s two `chan struct{}` are exactly that shape.
//
// A CHANNEL OF CHANNELS BINDS NOTHING EITHER, and that is a residual rather
// than a second `chan struct{}`. holderType answers false for an
// *ast.ChanType, so the element of a `chan chan []string` cannot hold a table
// as far as this walk is concerned and `inner := <-outer; row := <-inner;
// row[0] = "x"` is silent. It is not exploitable on its own: the SOURCE half
// is reported — measured, `send: inner <- shapeNames` and nothing else — so
// the shape still costs a pin whose text names the corpus being handed over.
func chanElemType(t ast.Expr, named map[string]ast.Expr, depth int) ast.Expr {
	if depth > 8 {
		return nil
	}
	switch v := unparen(t).(type) {
	case *ast.ChanType:
		return v.Value
	case *ast.StarExpr:
		return chanElemType(v.X, named, depth+1)
	case *ast.Ident:
		if u, ok := named[v.Name]; ok {
			return chanElemType(u, named, depth+1)
		}
	}
	return nil
}

// chanElemMade gives the element type a `make(chan T, n)` initialiser names.
// `var probeCh = make(chan []string, 1)` declares no type at all, so the
// channel is only ever spelled in the initialiser.
func chanElemMade(val ast.Expr, named map[string]ast.Expr) ast.Expr {
	ce, ok := unparen(val).(*ast.CallExpr)
	if !ok {
		return nil
	}
	if id, ok := ce.Fun.(*ast.Ident); ok && id.Name == "make" && len(ce.Args) > 0 {
		return chanElemType(ce.Args[0], named, 0)
	}
	return nil
}

// isFuncTyped reports whether a type expression names a FUNC, through
// bench/-declared type names. A range over one is a range-over-func, and the
// loop variable comes out of a body this walk does not read.
//
// THE RANGE ARM ROOTED ON pkgFuncs, WHICH IS `*ast.FuncDecl` ONLY. That is the
// `litRun`/`valueRun` shape this file closed on the `b.Run` side — "a
// package-level func literal is a `b.Run` no decl loop enters" — left open on
// the range side. Both measured, gofmt-clean, `cd bench && go vet` RC=0:
//
//	var probeIterVar = func(yield func([]string) bool) { yield(shapeNames) }
//	for row := range probeIterVar { row[0] = "brandnew" }
//	                       the SOURCE half is reported, at `yield(shapeNames)`
//	                       in the var initialiser; the DRAIN was silent
//	func probeRangeParam(seq func(func([]string) bool)) {
//		for row := range seq { row[0] = "brandnew" }
//	}                      a func-typed PARAMETER: the drain was silent
//
// A package-level func VAR, a func-typed parameter and a func-typed local are
// the three spellings that are not an *ast.FuncDecl, and all three reach the
// range arm now.
func isFuncTyped(t ast.Expr, named map[string]ast.Expr, depth int) bool {
	if depth > 8 {
		return false
	}
	switch v := unparen(t).(type) {
	case *ast.FuncType:
		return true
	case *ast.Ident:
		if u, ok := named[v.Name]; ok {
			return isFuncTyped(u, named, depth+1)
		}
	}
	return false
}

// scalarTypeNames are the predeclared types that cannot hold a corpus. In
// bench/ they are the 40 benchmark sinks and nothing else: `sinkF float64`
// (36), `sinkN2 int` (2), `sinkB bool` (2). `any` is deliberately absent — an
// `any` holds a map, and assignRoot follows the type assertion that writes
// through one.
//
// AND `error` WAS IN HERE, AND `error` IS AN INTERFACE. The paragraph above
// states the property — "cannot hold a corpus" — and an `error` holds whatever
// implements it, which is the same sentence `any` is excluded by. Measured, no
// pin and no edit to any map here:
//
//	type zzErr struct{ rows []string }
//	func (e zzErr) Error() string { return "" }
//	func zzMake() error { var e zzErr; e.rows = shapeNames; return e }
//	var zzE error = zzMake()
//	func init() { zzE.(zzErr).rows[0] = "brandnew" }
//
// gofmt-clean, `cd bench && go vet` RC=0, bench tests RC=0, and RC=0 through
// every gate here TWICE. The CONTROL is the identical five lines with `any` in
// place of `error`, which is RC=1 on `index: zzE.(zzErr).rows[0] =
// "brandnew"` — so the interface was not the problem, this map's entry for it
// was. `shapeNames[0]` is `numbers`: a legend entry on both validate figures
// and a split `{unmarshal, numbers, *}` on both unmarshal figures.
//
// Removing the entry costs nothing on the tree: the whole unmodified bench/ is
// RC=0 with `error` answering TRUE, measured, and `error` as a parameter, a
// local and a return value stays RC=0 twice.
//
// They are no longer the ONLY thing holderType rules out: a named type is
// resolved to its underlying type now, so an unresolvable one is not a table
// either. See holderType.
// IT IS THE OTHER MAP holderType READS, AND IT WAS THE OTHER UNGUARDED ONE.
// One bench-local type name in here is the same two-step door
// `containerType` on a conversion was, one map over:
//
//	scalarTypeNames["probeList"] = true
//	// bench/: type probeList []string
//	//         var probeTbl = probeList(shapeNames)
//	//         func init() { probeTbl[0] = "brandnew" }
//
// takes the `index:` finding away and leaves the `escape:` one, so pinning
// that single TRUE line is RC=0 through every gate, twice. The guard is in
// TestEveryTableTouchInBenchIsPinned and it is the property the language
// fixes: goPredeclaredTypes. Neither predeclared INTERFACE may be listed,
// which is what the paragraphs above say and what goPredeclaredInterfaces
// makes checkable.
var scalarTypeNames = map[string]bool{
	"bool": true, "string": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "byte": true, "rune": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true,
}

// goPredeclaredInterfaces are the predeclared types that are INTERFACES, and
// an interface value holds whatever implements it — a struct with a corpus
// field included. They are the names scalarTypeNames may never list and the
// names holdsATable answers TRUE for at a bare Ident.
//
// `comparable` is not here because it is not a value type: it may appear only
// as a type constraint, so no var is ever declared with it and no write is
// ever rooted at one. The guard in TestEveryTableTouchInBenchIsPinned holds
// every name here to goPredeclaredTypes, so this map cannot grow a
// bench-declared name either.
var goPredeclaredInterfaces = map[string]bool{"any": true, "error": true}

// goPredeclaredTypes is the Go predeclared TYPE set. Like goPredeclaredFuncs it
// is fixed by the language, and it is the guard on scalarTypeNames: nothing
// bench/ declares can join it. `any` and `comparable` are in here because Go
// predeclares them, and `any` and `error` are the two names scalarTypeNames
// may not hold.
var goPredeclaredTypes = map[string]bool{
	"bool": true, "string": true, "error": true, "any": true, "comparable": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
	"uintptr": true, "byte": true, "rune": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true,
}

// benchExternalTableTypes are the named types from OTHER packages that can
// hold a corpus table. `bench/` has exactly one, and it is the important one.
//
// An external named type cannot be resolved without loading the package that
// declares it, which means building `bench/` — the one thing this file will
// not do. So it is pinned.
//
// IT WAS PINNED IN ONE DIRECTION AND CALLED BOTH. The stale direction was
// checked — TestEveryTableTouchInBenchIsPinned fails a key `bench/` names
// nowhere — and the direction that matters was not: nothing failed a
// `pkg.Type` that `bench/` DOES name and no map classifies, which is the
// silent-skip shape this file exists to remove, and the same shape
// `benchLibraryRoots` was caught in one round earlier. `var probeAV
// atomic.Value` with `probeAV.Store([]byte(…))` in an `init` was gofmt-clean,
// `cd bench && go vet` RC=0 and RC=0 through every gate here: `atomic.Value`
// was in neither map, so holderType answered false and the store was reported
// by nothing.
//
// Every `pkg.Type` `bench/` names in a type position is in this map or in
// benchExternalNonTableTypes now, both of them checked both ways, exactly as
// benchLibraryRoots and benchNonLibraryImports are.
//
// WHAT THIS STILL CANNOT SEE, EXACTLY: the classification is a judgement
// written here and not a fact read out of the package, so a type filed below
// as a non-table stays invisible whatever it grows into. What is gone is the
// SILENT version of that: a type nobody has judged at all.
var benchExternalTableTypes = map[string]string{
	"sync.Map": "bench/corpus.go:38 — THE corpus cache, which every figure is " +
		"loaded through; `corpusCache.Store(\"canada\", …)` in an `init` makes " +
		"`canada` a 12-byte document on four figures",
}

// benchExternalNonTableTypes is the other half: every `pkg.Type` `bench/` names
// in a type position that cannot hold a corpus table, with the reason. The
// alternative — every non-scalar named type is a table — is what made
// `strings.Builder`, `bytes.Buffer`, `sync.WaitGroup` and `*os.File` corpus
// tables and blocked five ordinary declarations behind a pin apiece, so the
// answer stays a judgement; what this map adds is that the judgement has to be
// WRITTEN, for every type bench/ names, before the gate goes green.
var benchExternalNonTableTypes = map[string]string{
	"atomic.Uint64":        "huge_test.go:99 — a 64-bit peak-heap counter",
	"bytes.Buffer":         "a scratch sink a benchmark writes INTO; the corpus goes in and the buffer is dropped",
	"easyjson.Marshaler":   "an interface assertion in generated code; it names no value",
	"fastjson.Parser":      "a competitor's parser, holding the parse of one document",
	"gjson.Result":         "a view of one value inside a document",
	"io.Writer":            "the sink half of stream_test.go's encoder table",
	"jlexer.Lexer":         "easyjson's generated lexer, over one document",
	"json.Decoder":         "cpp_peer_test.go's independent token reference, reading one document; it is not a corpus table",
	"json.Delim":           "one delimiter token, a rune, in the C++ peer reference",
	"json.Number":          "one scalar number token, a string, in the C++ peer reference",
	"json.RawMessage":      "encoding/json's deferred []byte, a DECODE TARGET field; a decode target is written by definition and is not a corpus",
	"jsonparser.ValueType": "an enum tag handed to an ArrayEach callback",
	"jwriter.Writer":       "easyjson's generated writer, an output buffer",
	"msj.ParsedJson":       "minio's parsed form of one document, reused across iterations",
	"ours.Doc":             "the C++ peer's parsed representation of one document, reused for traversal",
	"ours.Kind":            "the scalar enum tag in the C++ peer's reference summary",
	"ours.Options":         "this library's marshal options — bools",
	"ours.Parser":          "this library's parser, holding the parse of one document",
	"ours.Value":           "a view of one value inside a document",
	"reflect.StructField":  "coldstart_test.go:23 — one FIELD DESCRIPTOR handed to reflect.StructOf: a name, a type descriptor and a tag. The five rows are pinned in benchTableRows",
	"reflect.Type":         "a type descriptor; coldstart_test.go builds one per iteration",
	"reflect.Value":        "a handle that CAN write through to a table, and the hand-off is reported at the call that produces it — `reflect.ValueOf(shapeNames)` is an `escape:`, so the value it returns needs no second report",
	"runtime.MemStats":     "a statistics struct filled by runtime.ReadMemStats",
	"simdjson.Decoder":     "this library's streaming decoder, over one reader",
	"simdjson.Delim":       "huge_test.go:269 — one delimiter token, a rune; `tok.(simdjson.Delim)` asserts a stream token is `[` or `]`",
	"simdjson.Options":     "this library's encoder options — bools",
	"strings.Builder":      "a scratch sink a benchmark writes INTO",
	"testing.B":            "the harness's own benchmark handle",
	"testing.PB":           "the harness's own parallel-benchmark handle",
	"testing.T":            "the harness's own test handle",
	"testing.TB":           "the harness's own handle, as an interface",
	"time.Duration":        "an int64",
	"unsafe.Pointer":       "simdjson_gen.go:15 — the address of the STRUCT being encoded, handed to a registered encoder; it points at no table",
}

// holderType reports whether a write rooted at a value of this type can REACH
// a corpus table. containerType asks whether the type IS one; a named type is
// the gap between the two questions, and two live positions sat in it:
//
//	var corpusCache sync.Map     bench/corpus.go:38 — THE corpus cache for
//	                             every figure. `sync.Map` is an
//	                             *ast.SelectorExpr, so it was not a container,
//	                             not in pkgTables, and
//	                             `corpusCache.Store("canada", …)` in an `init`
//	                             was reported by nothing while making `canada`
//	                             a 12-byte document on four figures.
//	type docHolder struct{ m map[string]string }
//	                             the same gap one level in: the table is a
//	                             FIELD, and `h.m[k] = h.m[j]` in a method is a
//	                             write to it.
//
// THE FIRST ANSWER TO THAT WAS BY EXCLUSION — everything but a predeclared
// scalar, a func and a chan — AND IT MADE EVERY PACKAGE-LEVEL NON-SCALAR VAR
// IN bench/ A CORPUS TABLE. Five ordinary declarations, all of them
// gofmt-clean and `cd bench && go vet` RC=0, turned this file RED and could
// only be made green by pinning a line apiece under a message saying a corpus
// had been appended or assigned at run time:
//
//	var probeSB strings.Builder;    probeSB.WriteString("hello")
//	var probeBuf bytes.Buffer;      probeBuf.WriteString("hello")
//	var probeFile *os.File;         probeFile, _ = os.Open(…)
//	var probeWG sync.WaitGroup;     probeWG.Add(1)
//	type probeConfig struct{ n int }; var probeCfg probeConfig; probeCfg.n = 5
//
// None of the five can hold a corpus. A gate that fires on correct code is a
// gate contributors learn to feed rather than read, and it costs the same
// attention the real findings need.
//
// The question is now answered by RESOLUTION rather than by exclusion:
//
//   - a map, a slice or an array IS a table, and so is a pointer to one. THE
//     POINTER ARM IS NOT DECORATION, and it is the one thing the syntax-only
//     `containerType` this replaced was measured on: `*[]string` is neither an
//     *ast.MapType nor an *ast.ArrayType, so a parameter declared that way was
//     not watched at all —
//
//     func grow(p *[]string) { *p = append(*p, "brandnew") }
//     func init()            { grow(&shapeNames) }
//
//     which was gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through every
//     gate here, and adds a 13th corpus: a legend entry and a bar group on
//     both validate figures and 13 new cells on both unmarshal figures, which
//     is verbatim the damage row 2 of the kill table in docs/wrong.md claims
//     as killed;
//
//   - an interface — `any` included — can HOLD one, and the only way to write
//     through it is a type assertion, which assignRoot now follows;
//
//   - a struct holds one when any FIELD does, which is `docHolder`;
//
//   - a type declared IN bench/ is resolved to its underlying type, to a
//     fixpoint, which is what makes `type shapeList []string` a table and
//     `type probeConfig struct{ n int }` not one;
//
//   - a type from ANOTHER package is one only if benchExternalTableTypes says
//     so, because resolving it means building bench/.
//
// `named` maps every type name bench/ declares to its underlying type
// expression; `seen` stops a recursive declaration (`type node struct{ next
// *node }`) from recursing forever.
func holderType(t ast.Expr, named map[string]ast.Expr) bool {
	return holdsATable(t, named, map[string]bool{})
}

func holdsATable(t ast.Expr, named map[string]ast.Expr, seen map[string]bool) bool {
	switch v := t.(type) {
	case nil:
		return false
	case *ast.ParenExpr:
		return holdsATable(v.X, named, seen)
	case *ast.StarExpr:
		return holdsATable(v.X, named, seen)
	case *ast.Ellipsis:
		// `func f(names ...string)` hands the callee a slice it can write.
		return true
	case *ast.MapType, *ast.ArrayType:
		return true
	case *ast.InterfaceType:
		return true
	case *ast.FuncType, *ast.ChanType:
		return false
	case *ast.StructType:
		if v.Fields == nil {
			return false
		}
		for _, f := range v.Fields.List {
			if holdsATable(f.Type, named, seen) {
				return true
			}
		}
		return false
	case *ast.Ident:
		if scalarTypeNames[v.Name] {
			return false
		}
		// BOTH PREDECLARED INTERFACES, not just `any`. An `error` is an
		// interface value and holds whatever implements it; `named` holds
		// bench/'s type names and neither of these is one, so without this arm
		// `error` would fall through to false even after leaving
		// scalarTypeNames.
		if goPredeclaredInterfaces[v.Name] {
			return true
		}
		u, ok := named[v.Name]
		if !ok || seen[v.Name] {
			return false
		}
		seen[v.Name] = true
		return holdsATable(u, named, seen)
	case *ast.SelectorExpr:
		_, ok := benchExternalTableTypes[selectorChain(v)]
		return ok
	case *ast.IndexExpr:
		// A generic instantiation: `mapOf[string]`. The instantiated name is
		// what decides.
		return holdsATable(v.X, named, seen)
	case *ast.IndexListExpr:
		return holdsATable(v.X, named, seen)
	case *ast.UnaryExpr:
		// `~[]byte` IN A TYPE-PARAMETER CONSTRAINT. The tilde says "every type
		// whose underlying type is this", and the underlying type is exactly
		// the question here, so the type after it answers.
		if v.Op == token.TILDE {
			return holdsATable(v.X, named, seen)
		}
		return false
	case *ast.BinaryExpr:
		// `~[]byte | ~string`, a union constraint: any arm that can hold a
		// table makes a value of the parameter able to.
		if v.Op == token.OR {
			return holdsATable(v.X, named, seen) || holdsATable(v.Y, named, seen)
		}
		return false
	}
	return false
}

// typeParamsIn collects every type parameter declared anywhere in scope, name
// to constraint.
//
// A GENERIC TYPE PARAMETER IS NOT AN *ast.TypeSpec, AND `named` IS FILLED FROM
// TypeSpec. A type parameter is an *ast.Field in FuncType.TypeParams, so
// `func bump[T ~[]byte](b T) { b[0] = 'X' }` had a parameter whose type
// resolved to nothing at all: holderType answered false, `b` was not watched,
// and the index write into the caller's document was reported by nothing.
// Called as `bump([]byte(smallDocs["tiny-64B"]))` it edits a corpus that is a
// legend entry on three published figures.
func typeParamsIn(scope ast.Node) map[string]ast.Expr {
	out := map[string]ast.Expr{}
	ast.Inspect(scope, func(n ast.Node) bool {
		ft, ok := n.(*ast.FuncType)
		if !ok || ft.TypeParams == nil {
			return true
		}
		for _, f := range ft.TypeParams.List {
			for _, nm := range f.Names {
				out[nm.Name] = f.Type
			}
		}
		return true
	})
	return out
}

// namedTableType reports whether a type is a NAMED one that can hold a table —
// which is the same as saying it can have METHODS. A bare `map[string]string`
// or `[]byte` parameter has no method set at all, and that is the whole reason
// a method call on a parameter used to be excluded.
func namedTableType(t ast.Expr, named map[string]ast.Expr) bool {
	switch v := t.(type) {
	case *ast.ParenExpr:
		return namedTableType(v.X, named)
	case *ast.StarExpr:
		return namedTableType(v.X, named)
	case *ast.Ident, *ast.SelectorExpr, *ast.IndexExpr, *ast.IndexListExpr:
		return holderType(t, named)
	}
	return false
}

// declaresATable reports whether a `var` declaration can hold a corpus table,
// from its declared type or from its initialiser: `var x []string`,
// `var x = map[string]string{…}`, `var x = make([]int, 0)`, `var x = []byte(…)`.
//
// This is the question the write walk used to answer from the SPELLING of each
// right-hand side, one spelling at a time. Answering it here, once, from the
// declaration is what lets every write rooted at a table be reported whatever
// its shape — and what keeps the benchmark sinks out, since a `float64` is not
// a container. A table assigned from an ordinary call under no declared type
// (`var shapeNames = mustLoad()`) is not recognised, and that limit is stated
// in benchTableTouches.
func declaresATable(typ, val ast.Expr, named map[string]ast.Expr) bool {
	if typ != nil {
		// A DECLARED TYPE IS ANSWERED BY holderType, NOT containerType. The
		// question is whether a write rooted here can reach a corpus, and
		// `var corpusCache sync.Map` is the live counterexample to the
		// narrower answer.
		return holderType(typ, named)
	}
	switch v := unparen(val).(type) {
	case *ast.CompositeLit:
		// A COMPOSITE LITERAL CARRIES ITS TYPE AND THIS ARM NEVER READ IT.
		// `var x = T{…}` answered TRUE for every T, which is the answer-by-
		// exclusion holderType replaced, reachable one spelling over: the five
		// false positives the paragraph above holderType records as closed are
		// all reopened by writing the declaration as a literal —
		//
		//	var zzWG  = sync.WaitGroup{}   -> call: zzWG.Add(1), .Done(), .Wait()
		//	var zzSB  = strings.Builder{}  -> call: zzSB.WriteString("hello")
		//	var zzBuf = bytes.Buffer{}     -> call: zzBuf.WriteString("hello")
		//
		// — seven findings on correct code, measured, and it blocks `var buf =
		// bytes.Buffer{}` behind a pin whose message says a corpus was handed
		// out. It is the same question the declared type is, so it gets the
		// same answer: holderType. A map or slice literal is still TRUE
		// because a MapType or ArrayType is.
		//
		// Type is nil only for an element whose type is elided inside an outer
		// literal, which a var initialiser never is at this level; TRUE stays
		// the answer there, because the outer literal's element type is not in
		// hand.
		if v.Type != nil {
			return holderType(v.Type, named)
		}
		return true
	case *ast.UnaryExpr:
		// `var docsPtr = &smallDocs`: the same table one address-of out.
		if v.Op == token.AND {
			return declaresATable(nil, v.X, named)
		}
	case *ast.CallExpr:
		// `make` IS THE SAME QUESTION ONE SPELLING OVER, and it was the last
		// caller of the syntax-only answer. `make` takes a slice, a map or a
		// channel, so holderType here reads "a slice or a map, through a
		// bench/-declared name" — `make(chan T)` stays false, which is what
		// chanElemMade is for. It closes
		// `type corpusMap map[string]string; var newCorpus = make(corpusMap)`
		// with `func init() { newCorpus["brandnew"] = doc }`, which is
		// verbatim the `small_test.go:init` shape: a legend entry and a bar
		// group added to four published figures.
		if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "make" && len(v.Args) > 0 {
			return holderType(v.Args[0], named)
		}
		// `new` IS THE THIRD SPELLING AND IT HAD NO ARM AT ALL. It falls to the
		// conversion line below, which asks holderType about the callee — and
		// `named` holds TYPE names, so `Ident "new"` resolves to nothing and
		// the answer was false. Three lines in bench/, no pin and no edit to
		// any map here, were RC=0 through every gate twice:
		//
		//	var zzP = new([]string)
		//	func init() { *zzP = shapeNames; (*zzP)[0] = "brandnew" }
		//
		// `shapeNames[0]` is `numbers`: a legend entry on both validate figures
		// and a split `{unmarshal, numbers, *}` on both unmarshal figures. The
		// argument of `new` is a TYPE, exactly as `make`'s first argument is,
		// so it is the same question and the same answer — `new(int)` stays
		// false because an int is not a container.
		if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "new" && len(v.Args) > 0 {
			return holderType(v.Args[0], named)
		}
		// AN `append` IS THE FOURTH SPELLING, AND IT IS HOW A DOCUMENT IS
		// WRITTEN WITHOUT EVER BEING ONE LITERAL. The twin of the `const`
		// mutation constStringExpr records, same pin deletion, no declared
		// type at all:
		//
		//	var mediumFixture = append([]byte(`{"person":{"id":`),
		//	                           []byte(`"1234"}}`)...)
		//
		// gofmt-clean, `cd bench && go vet` RC=0, RC=0 through every gate here
		// TWICE. Every arm above answered false: the callee is `append`, which
		// is neither `make` nor `new`, and the conversion line asks holderType
		// about `Ident "append"`, which names no type. So the var was not a
		// table, its initialiser was read by nothing, and 2329 bytes became 24
		// on the `medium` group of all four marshal/unmarshal figures.
		//
		// The FIRST operand is the table. `append(dst, …)` returns a slice
		// that either aliases `dst`'s array or replaces it, and either way
		// what it holds is what `dst` held; `append(x, y...)` where `x` is not
		// a container does not compile. The variadic operands are not asked
		// about, because they are what is being PUT IN, not what is being
		// declared — and they are read by mentionsAString either way.
		if id, ok := v.Fun.(*ast.Ident); ok && id.Name == "append" && len(v.Args) > 0 {
			return declaresATable(nil, v.Args[0], named)
		}
		// A CONVERSION IS ANSWERED BY holderType TOO, AND FOR THE SAME REASON
		// THE DECLARED TYPE IS. `containerType` is true only for a SYNTACTIC
		// `[]T` or `map[K]V`, so a conversion to a type bench/ DECLARES was
		// neither a table nor an alias:
		//
		//	type probeList []string
		//	var probeTbl = probeList(shapeNames)
		//	func init()   { probeTbl[0] = "brandnew" }
		//
		// `probeTbl` and `shapeNames` share one backing array, and
		// `shapeNames[0]` is `numbers` — a legend entry on both validate
		// figures and a split `{unmarshal, numbers, *}` on both unmarshal
		// figures. `aliasOf` cannot reach it either: assignRoot stops at a
		// CallExpr. The conversion itself was reported (`escape:
		// probeList(shapeNames)`), and the write in `init` was not — so ONE
		// pin, on a line that really does hand a table out, bought RC=0
		// through every gate here, twice. A pin a reviewer would accept
		// because it is true carries no signal.
		//
		// holderType answers FALSE for an ordinary function name — `named`
		// holds type names and `mustLoad()` is not one — so
		// `var tbl = mustLoad()` is unchanged, and that limit is still stated
		// in benchTableTouches.
		return holderType(v.Fun, named) // a conversion: []byte(`…`), probeList(…)
	}
	return false
}

// benchTableReadOnlyCalls are the callees that cannot write through a Go value
// handed to them, keyed by the whole selector chain. A call listed here does
// not produce an `escape:` finding when a table is passed to it BY NAME.
//
// AN ALLOWLIST IS EXACTLY THE SHAPE THIS FILE SPENT FIVE ROUNDS REMOVING, and
// this one is not that, for one reason: `benchImportPaths` holds every import
// identifier in `bench/` to an exact path in both directions, so `fmt` here
// provably names `fmt`. Re-pointing the identifier — the
// `simd "github.com/bytedance/sonic"` mutation — is red in
// TestEveryImportInBenchIsClassified before it reaches this map. A `testing.`
// key is not an import at all: the receiver is judged by the type its name is
// DECLARED with, in the same walk that builds `params`.
//
// Nine ordinary constructs used to turn TestEveryTableTouchInBenchIsPinned
// red, and four of them were here: `fmt.Println(shapeNames)`,
// `b.Log(shapeNames)`, `strings.Join(shapeNames, ",")` and
// `dst = append(dst, shapeNames...)`. The fourth is a builtin and is answered
// in the builtin switch below; the other three are these.
//
// THE EXEMPTION NEVER APPLIES TO `&table`. `fmt.Sscan(s, &shapeNames)` writes
// through the pointer, so the address-of arm is checked first and reports
// whatever the callee is.
var benchTableReadOnlyCalls = map[string]string{
	"fmt.Print":    "fmt — formats its operands and returns; it cannot retain them",
	"fmt.Printf":   "fmt — formats its operands and returns; it cannot retain them",
	"fmt.Println":  "fmt — formats its operands and returns; it cannot retain them",
	"fmt.Sprint":   "fmt — formats its operands into a new string",
	"fmt.Sprintf":  "fmt — formats its operands into a new string",
	"fmt.Sprintln": "fmt — formats its operands into a new string",
	"fmt.Fprint":   "fmt — formats its operands into the writer, not the other way round",
	"fmt.Fprintf":  "fmt — formats its operands into the writer, not the other way round",
	"fmt.Fprintln": "fmt — formats its operands into the writer, not the other way round",
	"fmt.Errorf":   "fmt — formats its operands into a new error",
	"strings.Join": "strings — reads the elements into a new string",
	"runtime.KeepAlive": "runtime — a no-op intrinsic. It reads nothing and " +
		"cannot retain anything: its whole effect is on the OPTIMIZER, and " +
		"keeping a fixture alive to the end of a loop is ordinary benchmark " +
		"code. `runtime.KeepAlive(&shapeNames)` is still reported, because " +
		"the address-of arm is checked first and no exemption reaches it",
	"testing.Log":    "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Logf":   "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Error":  "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Errorf": "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Fatal":  "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Fatalf": "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Skip":   "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Skipf":  "testing — the harness's own output, on a *testing.B or *testing.T",
	"testing.Run": "testing — `Run(name string, f func(*testing.B) or " +
		"func(*testing.T)) bool`. NEITHER PARAMETER CAN BE A CORPUS: the first " +
		"is a string, which is immutable and cannot be written through, and " +
		"the second is a function. The signature is fixed by the testing " +
		"package, so this is not a judgement about what the callee does with " +
		"the value. Writes INSIDE the closure are unaffected — tableWritesIn " +
		"walks func literals under the same key, so a write in the sub-" +
		"benchmark's body is still reported. Without it, rewriting a range " +
		"loop as an index loop is red on correct code: `for i := range " +
		"shapeNames { b.Run(shapeNames[i], …) }` is `escape: b.Run(...)` and " +
		"the range-value form beside it is green",
}

// readOnlyCallResults is the guard on benchTableReadOnlyCalls, INVERTED. It is
// keyed by the callee's BARE NAME, and what it holds is the one property an
// exemption actually has to have: WHAT THE CALL RETURNS, and why what it
// returns shares nothing with the argument. A callee that is not in here
// cannot be exempted at all.
//
// THE GUARD DENIED WRITERS AND THE HAZARD IS ALIASING RETURNERS. Every name in
// readOnlyCallDenied writes THROUGH an argument, and the whole of what
// `benchTableReadOnlyCalls` removes is the `escape:` finding at the hand-off —
// so a callee that writes nothing, retains nothing, and RETURNS A HANDLE ON
// THE ARGUMENT walks straight through a denylist of writers. Measured, one
// line added to benchTableReadOnlyCalls:
//
//	"reflect.ValueOf": "reflect — builds a Value header and returns it; it
//	                    writes nothing",
//
// Two-segment key, non-empty reason, `reflect` imported by bench/, callee in
// none of the denied names — RC=0 twice. With it,
// `reflect.ValueOf(shapeNames).Index(0).SetString("brandnew")` is GREEN; with
// the line removed it is RC=1, which is the row docs/wrong.md:5325 records as
// "the control". The sentence beside the exemption is TRUE — `ValueOf` writes
// nothing — and it is true of the wrong property.
//
// AND THE TWO HALVES OF THAT ROUND POINTED AT EACH OTHER.
// benchExternalNonTableTypes files `reflect.Value` as a non-table because "the
// hand-off is reported at the call that produces it — `reflect.ValueOf(
// shapeNames)` is an `escape:`, so the value it returns needs no second
// report". That is the entire protection for a `reflect.Value`, and the
// exemption map could delete it.
//
// So the question an exemption answers is not "does it write" but "does the
// RESULT share memory with the argument", and a name with no answer written
// here is denied by default. That is what `fmt.Sprintf` and `strings.Join`
// genuinely have — a NEW string — and what `reflect.ValueOf`, `unsafe.String`,
// `unsafe.SliceData` and `unsafe.StringData` genuinely do not.
//
// Both directions, as everywhere else in this file: a name here that no
// exemption uses is a dead pin and is red, and a name in both this map and
// either denylist is a contradiction and is red.
//
// TWO RESIDUALS, NEITHER OF THEM EXPLOITABLE IN bench/'S IMPORT SET TODAY, AND
// BOTH OF THEM PROPERTIES OF THE KEY:
//
//  1. THE KEY IS A BARE NAME, SO A JUDGEMENT WRITTEN FOR ONE PACKAGE LICENSES
//     EVERY OTHER PACKAGE'S FUNCTION OF THAT NAME. Measured: adding
//     `"bytes.Join"` to benchTableReadOnlyCalls is RC=0 through every gate
//     here, on `Join`'s sentence — "a NEW string, sized and filled from the
//     elements" — which was written about `strings.Join`. It happens to be
//     true of `bytes.Join` as well, and that is luck rather than a check.
//     `"slog.Error"` would pass the same way on `Error`'s "nothing — the
//     harness's own output has no result": true of what `slog.Error` returns,
//     and `slog` RETAINS its arguments in a `Record`. Resolving a chain to the
//     function it names means loading the package, which means building
//     bench/ — the one thing this file will not do — so what is checkable is
//     the name, and the residual is that the name is all that is checked.
//
//  2. RETURN IS NOT ESCAPE. Every sentence in this map answers "what comes
//     back", and a callee that returns NOTHING and retains its argument
//     satisfies all nineteen of them. `Log`, `Error` and `Fatal` are pinned on
//     exactly that shape — "nothing — the harness's own output has no result"
//     — and it is true of `*testing.T`'s and false of any logger that keeps
//     what it was handed. The address-of arm is what stands behind this, as
//     everywhere else here: `f(&shapeNames)` is reported whatever the callee
//     is.
var readOnlyCallResults = map[string]string{
	"Print":   "an int and an error — the byte count written. No operand is returned",
	"Printf":  "an int and an error — the byte count written. No operand is returned",
	"Println": "an int and an error — the byte count written. No operand is returned",
	"Sprint":  "a NEW string, built by the formatter; it shares no memory with any operand",
	"Sprintf": "a NEW string, built by the formatter; it shares no memory with any operand",
	"Sprintln": "a NEW string, built by the formatter; it shares no memory with any " +
		"operand",
	"Fprint":  "an int and an error; the operands go INTO the writer and none comes back",
	"Fprintf": "an int and an error; the operands go INTO the writer and none comes back",
	"Fprintln": "an int and an error; the operands go INTO the writer and none comes " +
		"back",
	"Errorf": "a NEW error over a newly formatted string. `%w` retains the operand it " +
		"wraps, and that operand is an ERROR: an error is not a map, a slice or an " +
		"array, so holderType answers false for it and no corpus can be behind one",
	"Join":      "a NEW string, sized and filled from the elements",
	"KeepAlive": "nothing — it has no result, and its whole effect is on the optimizer",
	"Log":       "nothing — the harness's own output has no result",
	"Logf":      "nothing — the harness's own output has no result",
	"Error":     "nothing — the harness's own output has no result",
	"Fatal":     "nothing — the harness's own output has no result",
	"Fatalf":    "nothing — the harness's own output has no result",
	"Skip":      "nothing — the harness's own output has no result",
	"Skipf":     "nothing — the harness's own output has no result",
	"Run": "a bool saying whether the sub-benchmark passed. Nothing else comes " +
		"back, and neither PARAMETER can be a corpus: the first is a string " +
		"and the second is a function, both fixed by the testing package's " +
		"signature rather than judged here",
}

// readOnlyCallAliases are callee NAMES whose RESULT is a view of an argument.
// They write nothing and retain nothing, so no denylist of WRITERS reaches
// them, and readOnlyCallResults could not truthfully hold an entry for one.
// They are named anyway, so the refusal says WHICH property is missing rather
// than only that the name is absent.
//
// `reflect.ValueOf` is the measured one. The rest are the same shape: the
// unsafe family hands back a pointer or a header into the argument, a
// bytes/strings splitter over a []byte hands back sub-slices of it, and
// `maps.Keys`/`maps.Values`/`slices.All` hand back an iterator over the live
// container.
var readOnlyCallAliases = map[string]bool{
	"ValueOf": true, "Indirect": true,
	"String": true, "Slice": true, "SliceData": true, "StringData": true,
	"Pointer": true, "Bytes": true, "Data": true,
	"Split": true, "SplitN": true, "SplitAfter": true, "Fields": true,
	"Cut": true, "Trim": true, "TrimSpace": true, "TrimPrefix": true, "TrimSuffix": true,
	"Keys": true, "Values": true, "All": true, "Elem": true, "Index": true,
}

// readOnlyCallDenied are callee NAMES that write through an argument wherever
// they are spelled from, and that benchTableReadOnlyCalls may therefore never
// exempt.
//
// THE GUARD ON THAT MAP CHECKED THE ROOT AND NOT THE CALLEE. It asked for a
// non-empty reason and for `bench/` to import the package — so `"fmt.Sscanf"`
// passed it, with `fmt` imported and a plausible sentence beside it, and
// exempted the one family in `fmt` that fills its operands in. Resolving a
// chain to a real function means loading the package that declares it, which
// means building `bench/`; the callee's NAME is what can be read here without
// doing that.
//
// THIS IS NOT A COMPLETENESS CLAIM. A writing callee under some other name
// still gets in, and what stands behind that is the address-of arm:
// `f(&shapeNames)` is reported whatever the callee is, exemption or not.
var readOnlyCallDenied = map[string]bool{
	"Scan": true, "Scanf": true, "Scanln": true,
	"Sscan": true, "Sscanf": true, "Sscanln": true,
	"Fscan": true, "Fscanf": true, "Fscanln": true,
	"Unmarshal": true, "UnmarshalJSON": true, "Decode": true,
	"Read": true, "ReadFull": true, "ReadAll": true,
	"Sort": true, "SortFunc": true, "SortStableFunc": true, "Stable": true,
	"Strings": true, "Ints": true, "Float64s": true,
	"Slice": true, "SliceStable": true, "Reverse": true, "Shuffle": true,
	"Swap": true, "Copy": true, "Clear": true, "Delete": true,
	"Grow": true, "Insert": true, "Replace": true, "Fill": true,
	"Store": true, "Set": true, "Put": true, "Append": true,
}

// readOnlyCallBothDenied names the callees that are deliberately in BOTH
// denylists, with the two functions the spelling covers. Both maps key on a
// BARE NAME, which two packages are free to share, so an overlap is not the
// contradiction that `readOnlyCallResults` × either denylist is: it is two
// refusals for two different reasons landing on one word.
//
// It is checked in both directions. An unlisted overlap is red, so a new one
// has to be explained rather than producing two error messages for one
// exemption; and a name here that is no longer in both maps is red, so the
// note cannot outlive the entry it describes.
var readOnlyCallBothDenied = map[string]string{
	"Slice": "`sort.Slice` sorts THROUGH the argument and `unsafe.Slice` " +
		"returns a view OF it — two functions, one spelling, and an " +
		"exemption of either is refused for whichever reason is read first",
}

// readOnlyBuiltins are the builtins that can neither write through an argument
// nor retain one. `delete`, `clear` and `copy` are the three that CAN, and
// they are reported by name in the switch below.
//
// `append` is here for its SOURCE operand: `append(dst, shapeNames...)` reads
// the elements and writes only the slice it returns. Its FIRST operand is
// answered separately in the switch below — `append(shapeNames[:0], "x")`
// writes the table's own backing array, and the result landing on a `:=` is a
// position the assign arm skips.
//
// IT IS THE UNGUARDED TWIN OF benchTableReadOnlyCalls AND IT IS GUARDED NOW.
// The callee map got a result judgement, a dead-pin check and two denylists;
// this one had none of the four, and it is read at a bare-`Ident` callee —
// which after the conversion fix above is bench-local funcs AND conversions to
// bench-local named types, so the two combined into a route that needs no pin
// at all. One line, `"probeHelper": true`, silences `escape:
// probeHelper(shapeNames)` at RC=0 through every gate. The guard is in
// TestEveryTableTouchInBenchIsPinned and it is the one property every name
// here has to have: THE LANGUAGE DECLARES IT. A name Go does not predeclare
// cannot be a builtin, so it cannot be read-only by being one.
var readOnlyBuiltins = map[string]bool{
	"append": true, "cap": true, "close": true, "complex": true, "imag": true,
	"len": true, "make": true, "max": true, "min": true, "new": true,
	"panic": true, "print": true, "println": true, "real": true, "recover": true,
}

// goPredeclaredFuncs is the Go builtin FUNCTION set, all eighteen of them, as
// the spec's "Predeclared identifiers" list has them. It is the guard on
// readOnlyBuiltins and it is fixed by the language, not by this repository:
// nothing bench/ declares can join it, which is the whole point.
//
// The three that CAN write through an argument — `delete`, `clear`, `copy` —
// are in here and must never be in readOnlyBuiltins; they are answered by name
// in tableWritesIn's switch, and an exemption would delete that arm silently.
// The other direction is deliberately NOT checked: a read-only builtin absent
// from readOnlyBuiltins is only reported conservatively, so completeness is
// not a property this map claims.
var goPredeclaredFuncs = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true,
}

// builtinWriters are the three predeclared functions that write through an
// argument. tableWritesIn reports each by name, and readOnlyBuiltins may
// therefore never hold one.
var builtinWriters = map[string]bool{"delete": true, "clear": true, "copy": true}

// tableWritesIn reports every run-time position inside body where a corpus
// table is WRITTEN, or is HANDED to a body this walk does not read. Three
// roots reach a table: a package-level table var, a LOCAL bound to one, and a
// map- or slice-typed parameter of scope, which is how a table reaches a
// helper.
//
// A `call:` OR `escape:` ENTRY IS NOT A CLAIM THAT THE TABLE WAS WRITTEN.
// `strings.Join(shapeNames, ",")` only reads it. What the entry says is that
// from that position on, what happens to the table is decided somewhere this
// gate cannot see — inside `reflect`, inside a generated decoder, inside a
// `sync.Map` method — and that a corpus swapped there moves a bar with every
// declaration pin still green. That is why the map it feeds is called
// benchTableTouches and not benchTableWrites: of the 17 entries it holds
// today, THREE write a corpus table, ONE is a `copy` into an io.Reader buffer
// that names no corpus, and THIRTEEN are hand-offs that only read. Filing a
// hand-off under a message saying a corpus was "appended or assigned at run
// time" was a false statement in ten of the thirteen lines the map held when
// it was renamed.
//
// Rebinding a parameter (`m = nil`) is local and reaches no caller's table, so
// only a write that goes through the container — an index assignment, a deref,
// or `delete`/`clear`/`copy` — counts on the parameter side.
// benchScope is what tableWritesIn has to know about the PACKAGE before it can
// judge one function of it. bench/ is one package: a table declared in one file
// is written from another, an iterator is declared beside the loop that ranges
// it, and the struct a corpus lives in is declared nowhere near the method that
// replaces its map.
type benchScope struct {
	tables     map[string]bool     // package-level vars that can hold a corpus
	funcs      map[string]bool     // package-level func names AND func-typed vars — see the range arm
	chans      map[string]ast.Expr // package-level channels -> element type, when it can hold a table
	holderVars map[string]bool     // named types a package-level VAR is declared with
	named      map[string]ast.Expr // every type name bench/ declares -> its underlying type
}

func tableWritesIn(fset *token.FileSet, scope, body ast.Node, sc benchScope) []string {
	pkgTables, pkgFuncs, named := sc.tables, sc.funcs, sc.named
	params := map[string]bool{}
	// EVERY NAME IN SCOPE THAT HOLDS A FUNC, and every name that holds a
	// CHANNEL whose element can hold a table. Both start from the package and
	// both grow with the parameters and locals of this scope: see isFuncTyped
	// and chanElemType for what each was measured to have missed.
	funcIdents := map[string]bool{}
	for k := range pkgFuncs {
		funcIdents[k] = true
	}
	chanElems := map[string]ast.Expr{}
	for k, v := range sc.chans {
		chanElems[k] = v
	}
	// A TYPE PARAMETER IS SCOPED TO ITS FUNCTION, so it is bound into a COPY
	// of the package's type names rather than into the map every other scope
	// shares. See typeParamsIn.
	if tp := typeParamsIn(scope); len(tp) > 0 {
		scoped := make(map[string]ast.Expr, len(named)+len(tp))
		for k, v := range named {
			scoped[k] = v
		}
		for k, v := range tp {
			scoped[k] = v
		}
		named = scoped
	}
	// methodParams IS NOT params, AND THE REASON THE OLD EXCLUSION GAVE WAS
	// FALSE. "A map and a slice have no methods, so a method call on a map- or
	// slice-typed PARAMETER cannot be a write to it" was true of
	// containerType's answer and stopped being true the round `params` started
	// being built with holderType: a `*sync.Map`, a `docHolder` or any named
	// slice type is watched now, and every one of them HAS mutating methods.
	//
	// The real reason for the exclusion is narrower and still stands: `params`
	// is keyed by NAME across every func literal in the scope, so a
	// `func(v []byte, …)` in one sub-benchmark would otherwise make
	// `v.Get("score")` in another one — where `v` is a `gjson.Result` — a
	// finding. A BARE map, slice or array has no method set at all, so it is
	// exactly the parameters whose type is NAMED that a method call can reach,
	// and only those are watched for one.
	methodParams := map[string]bool{}
	// paramTypes is the DECLARED type of every parameter and receiver bound
	// below. It is what tells `h.m = make(map[string]string)` — which replaces
	// a corpus table wholesale — from `r.off = 0`, which is a reader's own
	// bookkeeping in a struct that happens to hold a []byte. See writesThrough.
	paramTypes := map[string]ast.Expr{}
	// testingIdents is which names hold a *testing.B or a *testing.T, so
	// `b.Log(shapeNames)` can be recognised as the harness's own output rather
	// than a hand-off. A name joins it from a parameter or receiver whose
	// DECLARED type is `*testing.B` or `*testing.T`, and leaves it again if
	// anything in the scope rebinds it — see testingIdentsIn, which is where
	// both halves live, and the measurement of what the by-name version
	// laundered. The SetBytes harvest asks the same question and answers it
	// through the same function.
	testingIdents := testingIdentsIn(scope)
	bindFields := func(list []*ast.Field) {
		for _, p := range list {
			t := p.Type
			if st, ok := t.(*ast.StarExpr); ok {
				t = st.X
			}
			// A `*testing.B` OR `*testing.T` IS NOT A CONTAINER AND JOINS
			// NEITHER SET HERE. testingIdentsIn has already answered for it
			// above, including the unbinding this loop cannot do.
			switch selectorChain(t) {
			case "testing.B", "testing.T":
				continue
			}
			// A FUNC-TYPED AND A CHAN-TYPED PARAMETER ARE BOUND HERE AND IN
			// NEITHER SET BELOW. holderType answers false for both — neither
			// IS a table — and both are how a table reaches a body this walk
			// does not read: `for row := range seq` over a func parameter, and
			// `for row := range ch` over a channel one.
			if isFuncTyped(p.Type, named, 0) {
				for _, nm := range p.Names {
					funcIdents[nm.Name] = true
				}
				continue
			}
			if el := chanElemType(p.Type, named, 0); el != nil {
				if holderType(el, named) {
					for _, nm := range p.Names {
						chanElems[nm.Name] = el
					}
				}
				continue
			}
			// holderType, NOT containerType: `type names []string` is an
			// *ast.Ident and `func grow(p names) { p[0] = "brandnew" }` is
			// the same write one type declaration away.
			if !holderType(p.Type, named) {
				continue
			}
			isNamed := namedTableType(p.Type, named)
			for _, nm := range p.Names {
				params[nm.Name] = true
				paramTypes[nm.Name] = p.Type
				if isNamed {
					methodParams[nm.Name] = true
				}
			}
		}
	}
	ast.Inspect(scope, func(n ast.Node) bool {
		ft, ok := n.(*ast.FuncType)
		if !ok || ft.Params == nil {
			return true
		}
		bindFields(ft.Params.List)
		return true
	})
	// THE RECEIVER IS IN NEITHER SET, AND THE WRITE LOOP DOES WALK METHODS.
	// `FuncDecl.Recv` is a *ast.FieldList of its own and is inside no
	// `FuncType.Params`, so the walk above never reached it and the receiver
	// was in neither pkgTables nor params:
	//
	//	type docHolder struct{ m map[string]string }
	//	func (h *docHolder) swap() { h.m["config-2KB"] = h.m["list-20KB"] }
	//
	// gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through all four gates
	// here, with `config-2KB` silently becoming the 20 KB list on three
	// figures — the same damage as the helper-parameter mutation one row above
	// it in the kill table, reached through the one binding position that is
	// not a parameter.
	if fd, ok := scope.(*ast.FuncDecl); ok && fd.Recv != nil {
		bindFields(fd.Recv.List)
	}
	// A LOCAL BINDING OF A PACKAGE TABLE IS THE SAME TABLE, AND `:=` WAS READ
	// AS "A NEW LOCAL, NOT A WRITE TO THE TABLE". A slice header and a map
	// value ALIAS; copying one into a local copies the handle, not the data.
	// Four mutations, every one gofmt-clean, `cd bench && go vet` RC=0 and
	// RC=0 through every gate here before this:
	//
	//	c := &corpusCache; c.Store("canada", []byte(`{"ok":true}`))
	//	s := shapeNames;   s[0] = "brandnew"
	//	var s = shapeNames; s[0] = "brandnew"
	//	m := smallDocs;    m["config-2KB"] = m["list-20KB"]
	//
	// The first is the last row of the kill table in docs/wrong.md —
	// `corpusCache.Store("canada", …)`, recorded as killed — reached through a
	// local pointer, and `loadCorpus` returns the cached value first, so every
	// `canada` bar on four published figures measures a 12-byte document. The
	// third is the damage the `shapeList` parameter row records as killed,
	// with the binding a statement instead of a call. The round that resolved
	// PACKAGE-level aliases to a fixpoint left the LOCAL alias — the same
	// statement one scope in.
	//
	// Only an ALIAS-PRESERVING right-hand side binds: a plain identifier, an
	// address-of, a deref, a re-slice, a field selection, a type assertion,
	// and parentheses around any of them. An INDEX is deliberately not one:
	// `s := shapeNames[0]` is a string in a `[]string` and a slice in a
	// `[][]string`, and telling those apart means type-checking bench/. What
	// that costs is stated in benchTableTouches.
	tables := map[string]bool{}
	for k := range pkgTables {
		tables[k] = true
	}
	aliasRoot := func(e ast.Expr) string {
		for {
			switch v := unparen(e).(type) {
			case *ast.Ident:
				return v.Name
			case *ast.UnaryExpr:
				if v.Op != token.AND {
					return ""
				}
				e = v.X
			case *ast.StarExpr:
				e = v.X
			case *ast.SliceExpr:
				e = v.X
			case *ast.SelectorExpr:
				e = v.X
			case *ast.TypeAssertExpr:
				e = v.X
			default:
				return ""
			}
		}
	}
	// THE ELEMENT OF A TABLE OF TABLES IS THE SAME MEMORY, AND AN INDEX IS NOT
	// ALIAS-PRESERVING ENOUGH TO JOIN `tables`. `for _, row := range keys {
	// row[0] = "x" }` over a `[][]string` writes the caller's table; `for _, s
	// := range shapeNames { s = "x" }` over a `[]string` writes a loop
	// variable and nothing else. The two are the same syntax and the
	// difference is a type this gate does not read.
	//
	// What separates them is the WRITE, not the binding: `s[0] = …` does not
	// compile when `s` is a string, so an index or a deref write through such
	// a local can only be a write to something that aliases. So an
	// index-rooted local and a range value join the THROUGH-only set, beside
	// the parameters, where a rebinding (`s = "x"`) is not a finding and an
	// index write is.
	throughLocals := map[string]bool{}
	// A LOCAL ITERATOR AND A LOCAL CHANNEL, in one pass before the alias
	// fixpoint. `iter := func(yield func([]string) bool) {…}` and
	// `ch := make(chan []string)` are the same two hand-offs one scope in, and
	// a local is where a benchmark actually spells them.
	ast.Inspect(body, func(n ast.Node) bool {
		bind := func(lhs, rhs ast.Expr) {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name == "_" {
				return
			}
			switch r := unparen(rhs).(type) {
			case *ast.FuncLit:
				funcIdents[id.Name] = true
				return
			case *ast.Ident:
				if funcIdents[r.Name] {
					funcIdents[id.Name] = true
					return
				}
				if el, ok := chanElems[r.Name]; ok {
					chanElems[id.Name] = el
					return
				}
			}
			if el := chanElemMade(rhs, named); el != nil && holderType(el, named) {
				chanElems[id.Name] = el
			}
		}
		switch v := n.(type) {
		case *ast.AssignStmt:
			switch {
			case len(v.Lhs) == len(v.Rhs):
				for i := range v.Lhs {
					bind(v.Lhs[i], v.Rhs[i])
				}
			case len(v.Rhs) == 1 && len(v.Lhs) == 2:
				bind(v.Lhs[0], v.Rhs[0])
			}
		case *ast.ValueSpec:
			if v.Type != nil {
				if isFuncTyped(v.Type, named, 0) {
					for _, nm := range v.Names {
						funcIdents[nm.Name] = true
					}
				} else if el := chanElemType(v.Type, named, 0); el != nil && holderType(el, named) {
					for _, nm := range v.Names {
						chanElems[nm.Name] = el
					}
				}
			}
			for i, val := range v.Values {
				if i < len(v.Names) {
					bind(v.Names[i], val)
				}
			}
		}
		return true
	})
	// A PARAMETER REACHES A TABLE TOO, AND `reaches` LEFT IT OUT — so the
	// element of a table-of-tables PARAMETER bound to a local, or to a range
	// value, joined nothing. One statement apart, measured, gofmt-clean,
	// `cd bench && go vet` RC=0:
	//
	//	func f(m map[string][]string) { m["k"][0] = "brandnew" }   reported
	//	func f(m map[string][]string) { row := m["k"]; row[0] = … } SILENT
	//	func f(m map[string][]string) { for _, row := range m { row[0] = … } }
	//	                                                            SILENT
	//
	// which is the same shape as the two-value assignment and the range over a
	// func: a value taken out of a watched container into a local. Rebinding
	// the local is still not a finding — `row = nil` reaches no caller — and
	// that is what keeps this to writes THROUGH it.
	reaches := func(name string) bool { return tables[name] || throughLocals[name] || params[name] }
	for changed := true; changed; {
		changed = false
		note := func(lhs, rhs ast.Expr) {
			id, ok := lhs.(*ast.Ident)
			if !ok || id.Name == "_" {
				return
			}
			if !tables[id.Name] {
				if r := aliasRoot(rhs); r != "" && tables[r] {
					tables[id.Name] = true
					changed = true
					return
				}
			}
			if throughLocals[id.Name] || tables[id.Name] {
				return
			}
			if ix, ok := unparen(rhs).(*ast.IndexExpr); ok && reaches(assignRoot(ix)) {
				throughLocals[id.Name] = true
				changed = true
				return
			}
			// A RECEIVE IS THE HAND-OFF TURNED AROUND, and aliasRoot stops at
			// a UnaryExpr that is not an address-of, so `<-ch` bound nothing.
			// `row := <-probeCh`, `row, ok := <-probeCh` and the same two
			// inside a `select` are one shape, and the element type is what
			// decides: nothing binds for a `chan struct{}`.
			if rv, ok := unparen(rhs).(*ast.UnaryExpr); ok && rv.Op == token.ARROW {
				if r := aliasRoot(rv.X); r != "" && chanElems[r] != nil {
					throughLocals[id.Name] = true
					changed = true
				}
			}
		}
		ast.Inspect(body, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt:
				// THE WRITE LOOP 220 LINES BELOW ALREADY KNEW THIS SHAPE —
				// `case len(v.Rhs) == 1: rhs = v.Rhs[0]` — AND THIS PASS BAILED
				// ON IT. `if len(v.Lhs) != len(v.Rhs) { return true }` dropped
				// every comma-ok binding, which is the ordinary Go idiom for
				// all three of the forms that produce one. Measured over
				// `var probeAnyTbl any = smallDocs`, gofmt-clean, `cd bench &&
				// go vet` RC=0, RC=0 through every gate here TWICE:
				//
				//	v, ok := probeAnyTbl.(map[string]string)
				//	if ok { v["config-2KB"] = "{}" }
				//
				// The single-value form two lines away — `switch v :=
				// probeAnyTbl.(type) { case map[string]string: … }` — is RC=1.
				// `v, ok := m[k]` over a map of tables and `row, ok := <-ch`
				// were the same silence.
				//
				// ONLY Lhs[0] TAKES THE VALUE. The second name of a comma-ok
				// is a bool, and binding it would make `ok = !ok` a write to a
				// corpus table. A multi-value CALL — `a, b := f()` — reaches
				// neither arm, and aliasRoot stops at a call anyway.
				switch {
				case len(v.Lhs) == len(v.Rhs):
					for i := range v.Lhs {
						note(v.Lhs[i], v.Rhs[i])
					}
				case len(v.Rhs) == 1 && len(v.Lhs) == 2:
					note(v.Lhs[0], v.Rhs[0])
				}
			case *ast.ValueSpec:
				for i, nm := range v.Names {
					if i < len(v.Values) {
						note(nm, v.Values[i])
					}
				}
			case *ast.RangeStmt:
				// THE ELEMENT IS `.Value`, EXCEPT WHERE THERE IS NO `.Value`.
				// Go 1.23's range-over-func binds a one-value iterator's
				// element to `.Key`, and this module is go 1.26.5:
				//
				//	func seq(yield func(map[string]string) bool)
				//	for row := range seq { row["config-2KB"] = "{}" }
				//
				// `row` is the ELEMENT and it sat in `.Key`, so the arm that
				// reads `.Value` alone saw nothing. Reading the same position
				// in the one-variable form over a map, a slice or an int costs
				// nothing: what binds there is a KEY, and a string or an int
				// is a thing no index or deref write compiles against.
				//
				// A RANGE OVER A FUNC OR OVER A CHANNEL IS THE ESCAPE ARM
				// TURNED AROUND. The value comes out of a body this walk does
				// not read, so what the loop writes through it lands wherever
				// that body took it from — which is why `funcIdents` and
				// `chanElems` reach here beside `reaches`.
				// `for i := range shapeNames` is unaffected: `shapeNames` is a
				// table and neither a func nor a channel. What is still not
				// followed is an iterator that is not a plain name —
				// `for v := range maps.Values(m)` — for the same reason
				// aliasRoot stops at a call.
				//
				// `funcIdents` IS NOT `pkgFuncs`. It was, and pkgFuncs is
				// built from `*ast.FuncDecl` with `Recv == nil` — so a
				// package-level func VAR, a func-typed PARAMETER and a
				// func-typed LOCAL all ranged silently. See isFuncTyped.
				elem := v.Value
				if elem == nil {
					elem = v.Key
				}
				id, ok := elem.(*ast.Ident)
				if !ok || id.Name == "_" || reaches(id.Name) {
					return true
				}
				if r := aliasRoot(v.X); r != "" && (reaches(r) || funcIdents[r] || chanElems[r] != nil) {
					throughLocals[id.Name] = true
					changed = true
				}
			}
			return true
		})
	}
	for k := range throughLocals {
		params[k] = true
	}
	watched := func(name string, through bool) bool {
		if name == "" || name == "_" {
			return false
		}
		return tables[name] || (through && params[name])
	}
	// structOf resolves a type expression to the struct it names, through any
	// number of pointers, parentheses and bench/-declared type names.
	var structOf func(t ast.Expr, depth int) *ast.StructType
	structOf = func(t ast.Expr, depth int) *ast.StructType {
		if depth > 8 {
			return nil
		}
		switch v := t.(type) {
		case *ast.ParenExpr:
			return structOf(v.X, depth+1)
		case *ast.StarExpr:
			return structOf(v.X, depth+1)
		case *ast.StructType:
			return v
		case *ast.Ident:
			if u, ok := named[v.Name]; ok {
				return structOf(u, depth+1)
			}
		}
		return nil
	}
	// typeOfChain gives the DECLARED type of a selector chain rooted at a
	// parameter or receiver — `h` is `*docHolder`, `h.m` is the field's
	// `map[string]string` — or nil when any step of it is unknown.
	var typeOfChain func(e ast.Expr, depth int) ast.Expr
	typeOfChain = func(e ast.Expr, depth int) ast.Expr {
		if depth > 8 {
			return nil
		}
		switch v := unparen(e).(type) {
		case *ast.Ident:
			return paramTypes[v.Name]
		case *ast.StarExpr:
			return typeOfChain(v.X, depth+1)
		case *ast.SelectorExpr:
			st := structOf(typeOfChain(v.X, depth+1), 0)
			if st == nil || st.Fields == nil {
				return nil
			}
			for _, f := range st.Fields.List {
				for _, nm := range f.Names {
					if nm.Name == v.Sel.Name {
						return f.Type
					}
				}
			}
		}
		return nil
	}
	// writesThrough reports whether a write to this target goes THROUGH the
	// container rather than rebinding the local name. Rebinding a parameter
	// (`m = nil`) reaches no caller's table; an INDEX write does, and so does a
	// DEREF — `*p = append(*p, "brandnew")` through a `*[]string` parameter is
	// a write to the caller's slice header, and a deref was neither of the two
	// shapes this recognised.
	//
	// A FIELD SELECTION IS THE THIRD, AND IT WAS THE ONE THE STRUCT ARM OF
	// holderType WAS ADDED FOR. `docHolder` is watched because its field holds
	// the map; `h.m["config-2KB"] = …` was caught and `h.m = make(map[string]
	// string)` — the whole table replaced, through a parameter or through a
	// receiver — was not:
	//
	//	func replace(h *docHolder) { h.m = make(map[string]string) }
	//	func (h *docHolder) reset() { h.m = make(map[string]string) }
	//
	// THE FIELD DECIDES, NOT THE STRUCT, AND THE STRUCT HAS TO BE ONE A
	// PACKAGE-LEVEL VAR HAS. Both halves were measured, and each one alone
	// fires on correct code:
	//
	//	r.off = 0        huge_test.go's repeatReader — an io.Reader's own
	//	                 bookkeeping in a struct whose `src` happens to be a
	//	                 []byte. Killed by resolving the FIELD's type: a scalar
	//	                 field is not a write through anything.
	//	out.Statuses =   easyjson_types_easyjson.go — the generated decoder
	//	  append(…)      filling its DECODE TARGET, fifteen findings over three
	//	                 functions, every one of them a container field. Killed
	//	                 by resolving the ROOT's type: `out` is `*ejSearch`
	//	                 here and `*ejCanada` at `out.Features`, both of them
	//	                 locals in every benchmark that decodes into them, and
	//	                 a corpus a figure reads has to be reachable from
	//	                 package scope — which is the premise `tables` itself
	//	                 is built on.
	//
	// bench/ DECLARES FOUR EASYJSON DECODE TARGETS AND THIS PARAGRAPH NAMED A
	// FIFTH. They are `ejUser`, `ejStatus`, `ejSearch` and `ejCanada`
	// (`bench/easyjson_types.go:10,26,42,54`); `ejGeoJSON` is in none of them,
	// and `Features` is `ejCanada`'s field. These lines are the justification
	// for gating a field write on holderVars, so a reader checking the
	// argument had nothing to check it against — the same defect class as the
	// "13 findings" the record beside it corrects. Re-derived on the tree:
	// `var probeSearch ejSearch` alone is FIVE findings in `…Bench2`, all of
	// them `out.Statuses`; all four declared is TEN over two functions, the
	// other five being `out.Features` in `…Bench3`.
	//
	// So `h.m = make(map[string]string)` on a `docHolder` is a write and
	// `out.Features = append(…)` on an `ejCanada` is not, and what separates
	// them is `var probeH docHolder` existing at package level — which is a
	// property of who declared a var, not of the type, and is why
	// benchNonCorpusVars exists to say so per declaration.
	//
	// WHAT THAT COSTS, MEASURED. This used to read "invisible on this arm, and
	// reported at the call that hands it over instead", and the second half is
	// false. Measured, gofmt-clean, `cd bench && go vet` RC=0, RC=0 twice:
	//
	//	type probeHold struct{ m map[string]string }
	//	func probeReplace(h *probeHold) { h.m = make(map[string]string) }
	//	func probeHandOff() {
	//		var h probeHold
	//		h.m = smallDocs
	//		probeReplace(&h)
	//	}
	//
	// `probeReplace(&h)` is reported by NOTHING: the address-of arm asks
	// `tables[assignRoot(x.X)]` and `h` is a struct LOCAL, which is in neither
	// `tables` nor `params`. Nor is `h.m = smallDocs`: typeOfChain answers from
	// `paramTypes`, and a local has no entry there. So a corpus held in a
	// struct no package-level var is declared with is invisible on this arm AND
	// at the hand-off, full stop.
	//
	// No corpus moves in that exact spelling — `smallDocs` itself is unchanged
	// — so it is not an open hole today, and closing it is not free: reporting
	// `f(&local)` where the local's type holds a container is `f(data, &v)`,
	// which is every generated easyjson decoder in bench/ and the same
	// false-positive family benchNonCorpusVars was written for.
	//
	// AND THE ARM BESIDE THIS ONE ASKS NEITHER QUESTION. `case *ast.IndexExpr,
	// *ast.StarExpr: return true` consults no field type and no holderVars at
	// all: the target is watched as soon as `assignRoot` names a parameter
	// whose type can hold a table. Measured, with no package-level var of the
	// type anywhere:
	//
	//	type probeTarget struct{ M map[string]string }
	//	func probeDecodeInto(out *probeTarget, k, v string) { out.M[k] = v }
	//	                                              RC=1, "index: out.M[k] = v"
	//
	// That is deliberate and it is what the `docHolder` kill rests on —
	// `h.m["config-2KB"] = h.m["list-20KB"]` through a parameter or a receiver
	// is the recorded row, and gating it on holderVars would need a
	// package-level `var probeH docHolder` before the kill fires. What it
	// costs, stated: a decode target with a MAP field written by index is
	// reported, and benchNonCorpusVars cannot exempt it, because that map is
	// keyed by a package-level var and this arm never reads one. bench/ has
	// none — the four easyjson targets have SLICE fields, appended and never
	// indexed — and the route if one appears is the ordinary one: a pinned
	// line in benchTableTouches.
	writesThrough := func(e ast.Expr) bool {
		switch v := unparen(e).(type) {
		case *ast.IndexExpr, *ast.StarExpr:
			return true
		case *ast.SelectorExpr:
			if !holderType(typeOfChain(v, 0), named) {
				return false
			}
			t := typeOfChain(v.X, 0)
			for {
				switch u := t.(type) {
				case *ast.ParenExpr:
					t = u.X
					continue
				case *ast.StarExpr:
					t = u.X
					continue
				case *ast.Ident:
					return sc.holderVars[u.Name]
				}
				return false
			}
		}
		return false
	}
	// readOnlyCall reports whether the callee is pinned as one that cannot
	// write through a value handed to it. A `*testing.B`/`*testing.T` receiver
	// is normalised to `testing.` so `b.Logf` and `t.Logf` are one key — and
	// `testingIdents` is what decides which names those are, which is a
	// question about DECLARED TYPES and not about spelling. A name any local
	// binding shadows has already been taken out of it above.
	readOnlyCall := func(fun ast.Expr) bool {
		sel, ok := unparen(fun).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		root, ok := sel.X.(*ast.Ident)
		if !ok {
			return false
		}
		chain := root.Name + "." + sel.Sel.Name
		if testingIdents[root.Name] {
			chain = "testing." + sel.Sel.Name
		}
		_, ok = benchTableReadOnlyCalls[chain]
		return ok
	}
	var out []string
	ast.Inspect(body, func(m ast.Node) bool {
		switch v := m.(type) {
		case *ast.AssignStmt:
			if v.Tok == token.DEFINE {
				// A NEW LOCAL — AND WHERE IT IS BOUND TO A TABLE IT IS THE
				// SAME TABLE, which the alias pass above has already put in
				// `tables`. What is skipped here is only the BINDING itself:
				// `s := shapeNames` moves no corpus, `s[0] = "x"` on the next
				// line does and is reported.
				return true
			}
			for i, l := range v.Lhs {
				through := writesThrough(l)
				if !watched(assignRoot(l), through) {
					continue
				}
				var rhs ast.Expr
				switch {
				case len(v.Rhs) == len(v.Lhs):
					rhs = v.Rhs[i]
				case len(v.Rhs) == 1:
					rhs = v.Rhs[0]
				}
				// A LOCAL ALIAS RE-SLICED ONTO ITSELF REBINDS THE LOCAL AND
				// WRITES NOTHING — the fifteenth false positive, and the same
				// shape as the thirteenth. Measured on the tree:
				//
				//	d := largeFixture
				//	d = d[:16]   RC=1  assign: d = d[:16]
				//	d = d[1:]    RC=1  assign: d = d[1:]
				//	e := d[:16]  RC=0  (the control: a `:=` is skipped above)
				//
				// `d[:16]` is a shorter VIEW of the same backing array, and
				// assigning it to `d` changes `d`'s header and nothing else.
				// Every element a figure reads is where it was. Trimming a
				// fixture to a prefix is ordinary benchmark code, and the only
				// green route it had was a pin in benchTableTouches under a
				// message saying a corpus was built or assigned at run time —
				// which is false of the line, and a false pin is what this file
				// removes. Both neighbours were closed the same way: the
				// thirteenth was `string(largeFixture)` (immutableConversion)
				// and the canonical clone `append(shapeNames[:0:0], …)` was
				// closed by appendCanWriteBelowLen.
				//
				// THREE CONDITIONS, AND EVERY ONE OF THEM IS LOAD-BEARING.
				//
				//  1. The target is a PLAIN IDENTIFIER, not a write through a
				//     container. `h.m = h.m[:1]` on a holder reachable from
				//     package scope really does shorten what the holder's field
				//     sees, and `through` is true there, so it stays reported.
				//  2. The identifier is a LOCAL ALIAS and not a package-level
				//     table. `shapeNames = shapeNames[:2]` in an `init` TRUNCATES
				//     the corpus every figure reads — ten of the twelve legend
				//     entries on both validate figures would vanish — and
				//     pkgTables is what tells the two apart. Measured: RC=1.
				//  3. The right-hand side is a SLICE EXPRESSION ROOTED AT THE
				//     SAME NAME. `d = append(d[:0], mediumFixture...)` writes
				//     `d[0..len)` through the backing array and is a CallExpr,
				//     so it never reaches here — it stays RC=1 with both an
				//     `append:` and an `inplace:` entry.
				if !through && rhs != nil {
					if id, ok := unparen(l).(*ast.Ident); ok && !pkgTables[id.Name] {
						if se, ok := unparen(rhs).(*ast.SliceExpr); ok &&
							assignRoot(se) == id.Name {
							continue
						}
					}
				}
				// `index:` IS THE SPELLING OF THE TARGET, NOT THE ANSWER
				// writesThrough GAVE. It answers for three shapes now and only
				// two of them index anything; a field replacement is an
				// `assign:`, which is what it reads as.
				kind := "assign"
				switch unparen(l).(type) {
				case *ast.IndexExpr, *ast.StarExpr:
					kind = "index"
				}
				switch r := rhs.(type) {
				case *ast.CompositeLit:
					kind = "composite"
				case *ast.CallExpr:
					if id, ok := r.Fun.(*ast.Ident); ok && id.Name == "append" {
						kind = "append"
					}
				}
				text := kind + ": " + types.ExprString(l) + " " + v.Tok.String() + " "
				if rhs == nil {
					text += "…"
				} else {
					text += exprText(fset, rhs)
				}
				out = append(out, text)
			}
		case *ast.IncDecStmt:
			if watched(assignRoot(v.X), writesThrough(v.X)) {
				out = append(out, "incdec: "+types.ExprString(v.X)+v.Tok.String())
			}
		case *ast.ReturnStmt:
			// A RETURN IS THE HAND-OFF WITH NO KEYWORD AT ALL, and it is the
			// statement beside the send. `func probeGet() []string { return
			// shapeNames }` gives the caller the slice header, and aliasRoot
			// stops at a CallExpr — so `rows := probeGet(); rows[0] =
			// "brandnew"` joined nothing and BOTH halves were silent.
			// gofmt-clean, `cd bench && go vet` RC=0, RC=0 through every gate
			// here. `shapeNames[0]` is `numbers`: a legend entry on both
			// validate figures.
			//
			// Package-level and local roots only, as in the send and the
			// escape arms. `return len(shapeNames)` is not reported —
			// assignRoot stops at the call — and neither is a returned
			// PARAMETER, which reaches no corpus the parameter did not.
			for _, r := range v.Results {
				if tables[assignRoot(r)] {
					out = append(out, "return: "+exprText(fset, r))
				}
			}
		case *ast.SendStmt:
			// A SEND IS AN `escape:` WITH A DIFFERENT KEYWORD, AND THERE WAS
			// NO ARM FOR IT. `probeCh <- shapeNames` hands the slice header to
			// whatever drains the channel, which is a body this walk does not
			// read — the same sentence the escape arm is built on, and the
			// same one the range-over-func arm was added for this round.
			// Measured RC=0 twice with neither half of the hand-off reported.
			//
			// PACKAGE-LEVEL AND LOCAL ROOTS ONLY, exactly as in the escape
			// arm: a table that only ever reached this scope as a parameter
			// reaches no corpus the parameter itself did not already reach.
			if tables[assignRoot(v.Value)] {
				out = append(out, "send: "+types.ExprString(v.Chan)+" <- "+exprText(fset, v.Value))
			}
		case *ast.CallExpr:
			// A ZERO-ARGUMENT CALL USED TO BE EXEMPT HERE FOR NO STATED
			// REASON, AND `sync.Map` HAS HAD A ZERO-ARGUMENT `Clear()` SINCE
			// Go 1.23. `corpusCache.Clear()` in an `init` empties the corpus
			// cache for every figure and was reported by nothing, while
			// `corpusCache.Store(name, data)` one line up was. The exemption
			// is gone; `mu.Lock()`, `wg.Done()` and `buf.Reset()` are green
			// because a `sync.Mutex`, a `sync.WaitGroup` and a `bytes.Buffer`
			// are not corpus tables, which is holderType's job and not this
			// one's.
			if id, ok := v.Fun.(*ast.Ident); ok {
				switch {
				case id.Name == "delete" || id.Name == "clear" || id.Name == "copy":
					// A ZERO-LENGTH DESTINATION WRITES NOTHING.
					// `copy(shapeNames[:0], src)` copies `min(0, len(src))`
					// elements, which is none, and it was RC=1 for the same
					// reason `append(shapeNames[:0:0], …)` was: the arm asked
					// what the expression IS, not what it can reach. `copy(p,
					// r.src[r.off:])` in huge_test.go has an ordinary name as
					// its destination and is unaffected.
					//
					// `clear` IS THE POSITION BESIDE IT and answers the same
					// way: over a SLICE it zeroes elements 0..len-1, so
					// `clear(shapeNames[:0])` zeroes none. `delete` is not,
					// because its first argument is a MAP and never a
					// re-slice, and `clear(m)` over a map is a real write that
					// this guard does not see.
					if (id.Name == "copy" || id.Name == "clear") &&
						len(v.Args) > 0 && zeroLenSlice(fset, unparen(v.Args[0])) {
						return true
					}
					if len(v.Args) > 0 && watched(assignRoot(v.Args[0]), true) {
						out = append(out, id.Name+": "+types.ExprString(v))
					}
					return true
				case id.Name == "append":
					// AN APPEND OVER A RE-SLICE WRITES THE TABLE'S OWN
					// BACKING ARRAY, AND THE RESULT NEED NEVER TOUCH A
					// WATCHED NAME. `append` is in readOnlyBuiltins because
					// "the compiler rejects an append whose result is
					// discarded, so the write always lands on an assignment
					// the assign arm already reads" — which is true of where
					// the RESULT goes and says nothing about the argument:
					//
					//	s := append(shapeNames[:0], "brandnew")
					//
					// overwrites `shapeNames[0]` — `numbers`, a legend entry
					// on both validate figures — and lands on a `:=`, which
					// the assign arm skips as a new local. gofmt-clean,
					// `cd bench && go vet` RC=0, RC=0 through every gate here.
					//
					// A RE-SLICE AND NOTHING ELSE. `append(t, x)` and
					// `append(out.Statuses, v)` write at or past the end of
					// what the slice can see, so they cannot change an element
					// a figure reads; `append(t[:k], x)` writes `t[k]`, which
					// is one of them.
					//
					// AND NOT EVERY RE-SLICE. "*ast.SliceExpr" is not the
					// question — the question is whether the append can land
					// BELOW `len(t)`, and the canonical clone idiom cannot:
					//
					//	append(shapeNames[:0:0], shapeNames...)
					//
					// has cap 0, so the append ALWAYS reallocates and can
					// never touch the original backing array. It is the
					// one-line way to give a parallel worker a private copy
					// of the corpus, it was RC=1, and the only green route
					// was a pinned line under a message saying a corpus table
					// was written in place — which is false of that line, and
					// a false message is the thing this file removes. Its two
					// neighbours were the same: `append(shapeNames[1:], "x")`
					// writes index `len(shapeNames)`, past everything a figure
					// reads, and was RC=1 as well. See
					// appendCanWriteBelowLen.
					if len(v.Args) > 0 {
						if se, ok := unparen(v.Args[0]).(*ast.SliceExpr); ok && appendCanWriteBelowLen(fset, se) {
							if watched(assignRoot(v.Args[0]), true) {
								out = append(out, "inplace: "+types.ExprString(v))
							}
						}
					}
					return true
				case readOnlyBuiltins[id.Name]:
					return true
				case immutableConversion(id.Name, sc.named):
					// A CONVERSION TO `string` HAD NO EXEMPTION ROUTE AT ALL,
					// AND IT COPIES. `strings.Count(string(largeFixture),
					// "{")` is `escape: string(largeFixture)` and there was
					// nowhere to put it: `readOnlyBuiltins` cannot hold
					// `string` — the guard beside it refuses any name Go does
					// not predeclare as a FUNCTION, and `string` is a type —
					// and `benchTableReadOnlyCalls` is keyed `pkg.Func`, which
					// a bare Ident never matches. The only green route was a
					// pin whose message says a corpus left the walk's sight,
					// which is false of the line, and a false pin is what this
					// file removes.
					//
					// The property is the language's: a `[]byte` -> `string`
					// conversion COPIES, and a string is immutable, so the
					// result shares nothing writable with the argument. See
					// immutableConversion for why `any`, `error` and every
					// bench-declared name are excluded — `probeList(
					// shapeNames)` ALIASES and stays reported.
					return true
				}
			}
			// A METHOD CALL ON A TABLE IS A WRITE THIS WALK CANNOT READ, AND
			// `bench/corpus.go:38` HAS ONE. `corpusCache` is a `sync.Map` and
			// its writes are `corpusCache.Store(name, data)` — no assignment,
			// no index, no builtin, and the arm above matched only an
			// *ast.Ident callee. `func init() { corpusCache.Store("canada",
			// []byte(...)) }` was gofmt-clean, `cd bench && go vet` RC=0 and
			// RC=0 through every gate here, and makes every `canada` bar
			// on four figures a 12-byte document.
			//
			// The root may be a package table, a local bound to one, or a
			// parameter or receiver whose type is NAMED — see methodParams.
			if sel, ok := v.Fun.(*ast.SelectorExpr); ok {
				root := assignRoot(sel.X)
				if tables[root] || methodParams[root] {
					out = append(out, "call: "+types.ExprString(v))
					return true
				}
			}
			// A TABLE HANDED TO A CALL IS WRITTEN BY A BODY THIS WALK IS NOT
			// LOOKING AT. `reflect.ValueOf(smallDocs).SetMapIndex(…)` in an
			// `init` reaches the map with no assignment statement anywhere in
			// it, and `grow(&shapeNames)` hands the slice header out by
			// address.
			//
			// A RE-SLICE AND A TYPE ASSERTION ARE THE SAME HAND-OFF, AND THE
			// ROUND THAT CLOSED THE BARE IDENTIFIER EXCLUDED BOTH ON THE
			// GROUND THAT "`r.src[r.off:]` is a read of a window". It is not a
			// read when the callee writes:
			//
			//	reflect.ValueOf(shapeNames).Index(0).SetString("brandnew")     red
			//	reflect.ValueOf(shapeNames[0:]).Index(0).SetString("brandnew") GREEN
			//
			// `shapeNames[0]` is `numbers`: a renamed legend entry on both
			// validate figures and a split `{unmarshal, numbers, *}` on both
			// unmarshal figures. `r.src[r.off:]` stays green because `r` is a
			// receiver, and the escape arm reports package-level and local
			// roots only.
			//
			// The address-of arm is checked FIRST and is never exempted:
			// `fmt.Sscan(s, &shapeNames)` writes through the pointer whatever
			// the callee is.
			ro := readOnlyCall(v.Fun)
			for _, a := range v.Args {
				switch x := unparen(a).(type) {
				case *ast.UnaryExpr:
					// PACKAGE-LEVEL AND LOCAL ROOTS ONLY, here as in the arm
					// above. The address of a PARAMETER handed on to another
					// call reaches no corpus that the parameter itself did not
					// already reach, and `f(data, &v)` over a local decode
					// target is every generated easyjson decoder in bench/.
					if x.Op == token.AND && tables[assignRoot(x.X)] {
						out = append(out, "escape: "+types.ExprString(v))
						return true
					}
				case *ast.Ident:
					if !ro && tables[x.Name] {
						out = append(out, "escape: "+types.ExprString(v))
						return true
					}
				case *ast.SliceExpr, *ast.SelectorExpr, *ast.TypeAssertExpr,
					*ast.StarExpr, *ast.IndexExpr:
					// EVERY SPELLING assignRoot FOLLOWS, IN ONE CASE LIST.
					// The arm used to name three of them and the two it left
					// out were the two that reach a table without naming it:
					//
					//	reflect.ValueOf(*probeSlicePtr).Index(0).SetString(…)
					//	                              a DEREF of `&shapeNames`
					//	[]byte(smallDocs[name])       an INDEX of the map
					//
					// A field selection is the hand-off one level in —
					// `f(holder.m)` over a `docHolder` gives the callee the
					// map itself — a re-slice and a type assertion are the
					// same hand-off with a window and a declared type in front
					// of it, a deref is the same hand-off through the pointer
					// a package var holds, and an INDEX is the element of a
					// table of tables: `f(rows[i])` over a `[]map[string]…`
					// hands the callee the caller's map. `f(r.src)` and
					// `f(keys[i])` over a local stay green because this arm
					// reads package-level and local roots only, and the
					// read-only allowlist applies here exactly as it does to a
					// bare identifier: `fmt.Sprintf("%s", smallDocs[name])`
					// formats and returns.
					if !ro && tables[assignRoot(x)] {
						out = append(out, "escape: "+types.ExprString(v))
						return true
					}
				}
			}
		}
		return true
	})
	return out
}

// tableLits collects every string literal sitting in a TABLE POSITION inside
// n: a composite-literal element, or a composite-literal key.
//
// THE CORPUS NAMES ARE HERE AND THE THREE FRAGMENT TIERS CANNOT SEE THEM.
// Tier 3 reads a file's package-level `var`s only when tiers 1 and 2 name no
// library, and for `BenchmarkShapeValid` tier 2 already names four — so
// `bench/shapes_test.go:16`'s `shapeNames`, twelve corpora and the legend of
// both published validate figures, was read by nothing. Measured, both RC=0
// through `make test-nested`, `make vet-vs` and every mapper test:
//
//	"canada" -> "canada2"    renames a legend entry on validate-ratio.svg and
//	                         validate-throughput.svg, and splits
//	                         {unmarshal, canada, *} on both unmarshal figures
//	                         into two corpora with one bar each
//	+ "brand-new-corpus"     adds a legend entry and a bar group to four
//	                         published figures
//
// Tier 3 also read the CURRENT file's vars, so a table used across files was
// invisible from every file but its own. This walks every file, and function
// bodies as well — `BenchmarkSmall`'s four sizes and `BenchmarkStreamShapes`'
// two are local slices, and they are legend entries on published figures too.
//
// A fixture blob assigned to a plain `var`, a `fmt.Sprintf` verb string and a
// `b.Fatalf` message are call or assignment operands, not composite-literal
// positions, so they stay out and the pinned tables stay readable.
//
// EVERY POSITION REACHES ONE OF THE TWO RETURNS, AND THREE OF THEM USED NOT TO.
// The rule is now single: a STRING literal is a LABEL and goes to `out`,
// everything else is a PAYLOAD and goes to `odd` as its source text. The only
// thing that reaches neither is a nested composite or func literal, because
// `ast.Inspect` walks into both on its own. Before this, three positions fell
// through the switch and left no trace at all — the mirror image of the
// dropped `.Run` receiver `oddRecv` reports:
//
//  1. A NON-LITERAL ELEMENT. Two mutations of `bench/shapes_test.go:16`'s
//     `shapeNames`, both gofmt-clean, `go vet`-clean and RC=0 through every
//     gate here at the time:
//
//     shapeNames = []string{..., fmt.Sprintf("shape-%s", "brandnew")}
//     const extraShape = "shape-brandnew"; shapeNames = []string{..., extraShape}
//
//     Either one adds a 13th corpus: a legend entry and a bar group on both
//     validate figures and 13 new cells on both unmarshal figures. The second
//     is also the reachable `const` case: a Go constant cannot hold a
//     composite literal (the spec allows only boolean, rune, integer, float,
//     complex and string constant expressions), so no corpus TABLE was ever
//     hidden in a `const` block — a const reaches a table one ELEMENT at a
//     time, from a `var`'s composite literal, and that is what is caught here.
//
//  2. THE VALUE HALF OF A KEY-VALUE ELEMENT, in silence, for a map and for a
//     keyed struct literal alike: `case *ast.KeyValueExpr` read `v.Key` and
//     `v.Value` reached neither return. In a map the key is the LABEL and the
//     value is the DOCUMENT, so the drop covered exactly the swap the label
//     cannot show. Measured on `bench/small_test.go:20` — `"tiny-64B":
//     tinyDoc` with `var tinyDoc` a ~550-byte document: gofmt-clean, `cd bench
//     && go vet` RC=0, `cd bench && go test` RC=0, and all four gates here
//     RC=0. The `tiny-64B` legend entry on `parse-ratio.svg`,
//     `parse-throughput.svg` and `validate-throughput.svg` then measures a
//     different document with no label moving. The value is pinned as source
//     text under its own key — `"tiny-64B": ` + the document — so an edit to
//     the document in place is a diff too.
//
//  3. A NON-STRING BASIC LITERAL ELEMENT: `case *ast.BasicLit` collected
//     `token.STRING` and dropped every other kind with no report, and an
//     integer in a table position is a CORPUS on a published figure.
//     `bench/maps_test.go:49`'s `[]int{4, 16, 64, 256}` is `n=4`, `n=16`,
//     `n=64` and `n=256` — four of the ten legend entries on
//     `marshal-ratio.svg` and `marshal-throughput.svg`, and four of
//     `ratioBaselineWinners`' pins. Measured: 256 -> 512 renames a legend entry
//     and a bar group on both, gofmt-clean, `cd bench && go vet` RC=0 and all
//     four gates here RC=0.
//
//  4. A LABEL AND ITS PAYLOAD PINNED SEPARATELY, WHICH IS NOT PINNING EITHER.
//     Both halves reached a return and the two returns are sorted and deduped
//     INDEPENDENTLY, so for a positional row only `*ast.KeyValueExpr` ever
//     kept `key: value` together. Swapping two labels over their functions
//     left both lists identical. Measured on `bench/shapes_test.go:30-33`,
//     `"sonic"` and `"goccy"` exchanged over `sonic.ConfigStd.Valid` and
//     `goccyValidIsADecode`: gofmt-clean, `cd bench && go vet` RC=0 and all
//     four gates here RC=0. On re-render `validate-ratio.svg`'s `sonic`
//     column carries goccy's decode numbers — including the 1031x gsoc-2018
//     bar that sets that figure's Y.Max — and README.md's "the `goccy` series
//     is a DECODE" then points at the wrong column. TWENTY-ONE of the
//     twenty-four tables holding both halves were unpaired this way,
//     `smlCases` among them, and its entries are X-axis categories on four
//     figures. (Seventeen/fourteen, "nine of the seventeen" here, and
//     "Nine of the seventeen" in docs/verification.md were three numbers for
//     one quantity: benchCorpusTables has 30 keys, benchTableNonLiterals 44,
//     and 24 are in both.)
//
//     The label is now found FIRST, from the row's own elements, and every
//     payload of that row is emitted under it — the same `label: payload`
//     shape a key-value element always had. A row whose elements are all
//     strings is a list of corpus names, has no payload, and gets no prefix.
//     A func-literal payload is rendered with go/printer rather than
//     types.ExprString, because ExprString prints "(func literal)" for all of
//     them alike and six of bench/'s tables are rows of func literals: see
//     exprText.
//
// The payload side is pinned in benchTableNonLiterals rather than filtered,
// for the same reason the fragment tiers pin their noise: a filter is a place
// for a rename to hide. That is why struct field values — `EscapeHTML: true`,
// `ID: int64(i)` — are in there beside the documents. `BenchmarkMarshalStruct`
// is why they earn their room: its `opts=none`/`opts=html`/`opts=validate`/
// `opts=both` labels are pinned in benchCorpusTables and the `ours.Options`
// values under them were pinned by nothing, so `opts=validate` measuring
// `ValidateStrings: false` was a silent swap of the same shape
// benchLibraryEntryPoints exists for.
//
// A non-`BasicLit` KEY is reported on its own only for a syntactic
// `map[...]...{...}` whose value half is a nested composite or func literal —
// otherwise the key is already rendered as the prefix of its value's entry, and
// in `[]struct{...}{{name: "x"}}` a bare `name` is a field name and never a
// corpus.
func tableLits(fset *token.FileSet, n ast.Node) (out, odd, rows []string) {
	seq := 0
	ast.Inspect(n, func(m ast.Node) bool {
		cl, ok := m.(*ast.CompositeLit)
		if !ok {
			return true
		}
		// stringLit unquotes a string literal, which is what a LABEL is.
		// Everything else in a table position is a PAYLOAD.
		stringLit := func(e ast.Expr) (string, bool) {
			bl, ok := e.(*ast.BasicLit)
			if !ok || bl.Kind != token.STRING {
				return "", false
			}
			s, err := strconv.Unquote(bl.Value)
			if err != nil {
				return "", false
			}
			return s, true
		}
		nested := func(e ast.Expr) bool {
			switch e.(type) {
			case *ast.CompositeLit, *ast.FuncLit:
				return true
			}
			return false
		}
		// THE ROW LABEL, FOUND BEFORE THE PAYLOADS ARE EMITTED. In a
		// positional row the first string literal is the name the bar carries
		// and every other element of THE SAME ROW is what that bar measures.
		// A row of nothing but strings — `[]string{"canada", "citm"}` — is a
		// list of corpus names with no payload to pair, and gets no prefix.
		var labelExpr ast.Expr
		payload := false
		for _, e := range cl.Elts {
			if _, isKV := e.(*ast.KeyValueExpr); isKV {
				continue // a keyed row carries its own key
			}
			if _, isStr := stringLit(e); isStr {
				if labelExpr == nil {
					labelExpr = e
				}
				continue
			}
			payload = true
		}
		prefix := ""
		if labelExpr != nil && payload {
			prefix = types.ExprString(labelExpr) + ": "
		}
		for _, e := range cl.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				if s, isStr := stringLit(e); isStr {
					out = append(out, s)
					continue
				}
				if prefix == "" && nested(e) {
					// No label to pin it under, and ast.Inspect enters a
					// composite or func literal on its own.
					continue
				}
				odd = append(odd, prefix+exprText(fset, e))
				continue
			}
			if s, isStr := stringLit(kv.Key); isStr {
				out = append(out, s)
			}
			odd = append(odd, types.ExprString(kv.Key)+": "+exprText(fset, kv.Value))
		}
		// THE STRINGS OF ONE ROW, IN ORDER, AS ONE ENTRY — BECAUSE EVERY
		// STRING BUT THE LABEL WENT TO `out` UNPREFIXED, SORTED AND DEDUPED
		// ACROSS THE WHOLE TABLE. Two live tables where a swap is invisible
		// without this, both GREEN through every gate here, gofmt-clean
		// and `cd bench && go test ./...` RC=0:
		//
		//	editing_rows_test.go:23-24   `path` and `spath` exchanged between
		//	    the `shallow` and `deep` rows. BenchmarkSetPathRow's
		//	    shallow/ours and shallow/sjson bars then measure the DEEP edit
		//	    and vice versa, and the benchmark's own cross-check still
		//	    passes because both libraries are given the same path.
		//	getpath_rows_test.go:83-87   `keys` rows 2 and 3 replaced by row 1.
		//	    `jsonparser` is then measured on `widget.window.name` three
		//	    times while ours and gjson cycle three paths. The union of
		//	    strings is unchanged because `segs` at :98-102, in the same
		//	    FUNCTION and therefore under the same pin key, still holds the
		//	    missing ones.
		//
		// The row index makes a reordering visible too, and makes two
		// identical rows two entries rather than one deduped entry. What is
		// still not pinned is the order of the rows against the order of
		// anything OUTSIDE the composite literal.
		// A KEYED STRUCT ROW HAS NO POSITIONAL STRING AT ALL, AND WAS IN NO
		// ROW ENTRY. `*ast.KeyValueExpr` elements were skipped here, so a
		// literal written with FIELD NAMES instead of positions produced
		// nothing: `bench/coldstart_test.go:23-29`'s
		// `[]reflect.StructField{{Name: "F1", Type: …, Tag: …}, …}`.
		// Exchanging `Type:` between the `F1` and `F2` rows is GATE=0 —
		// benchTableNonLiterals sorts and dedupes `Name:`/`Type:`/`Tag:`
		// across the WHOLE table, so the set is unchanged, and benchTableRows
		// had no entry to change. That is the `editing_rows_test.go` swap this
		// map exists to catch, written with field names instead of positions:
		// `BenchmarkColdStartUnmarshal`'s five struct fields are what every
		// coldstart bar decodes into.
		//
		// In a MAP literal the key is the label and `odd` already pins
		// `key: value` together, so a map is left as it was. In a struct
		// literal the key is a FIELD NAME repeated by every row, so the row
		// itself is the only thing that pairs a field with its value: the row
		// is rendered as `field: value` pairs in source order.
		// EVERY key an *ast.Ident, which is what a struct field name is. A
		// map keyed by a string is the LABEL case and is left alone; a map
		// keyed by an integer would otherwise be read as a struct here.
		keyedStruct := len(cl.Elts) > 0
		for _, e := range cl.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok {
				keyedStruct = false
				break
			}
			if _, isIdent := kv.Key.(*ast.Ident); !isIdent {
				keyedStruct = false
				break
			}
		}
		var strs []string
		for _, e := range cl.Elts {
			kv, isKV := e.(*ast.KeyValueExpr)
			if isKV {
				if keyedStruct {
					strs = append(strs, types.ExprString(kv.Key)+": "+exprText(fset, kv.Value))
				}
				continue
			}
			if s, isStr := stringLit(e); isStr {
				strs = append(strs, s)
			}
		}
		if len(strs) > 1 {
			idx := strconv.Itoa(seq)
			if len(idx) < 2 {
				idx = "0" + idx
			}
			rows = append(rows, "row "+idx+": "+strings.Join(strs, " | "))
			seq++
		}
		return true
	})
	return out, odd, rows
}

// exprText renders a table position as ONE LINE OF SOURCE.
//
// types.ExprString is enough for an identifier, a call or an integer, and it
// is NOT enough for a func literal: it shortens every one of them to
// "(func(d []byte) bool literal)", which is the same text for every row of a
// table of func literals. Six of bench/'s tables are exactly that shape —
// BenchmarkShapeDecodeMap, BenchmarkColdStartUnmarshal, the two SML row
// tables, selectivity_test.go's and parallel_curve_test.go's — so pairing a
// label with a payload rendered that way would pin `"sonic": (func literal)`
// beside `"goccy": (func literal)` and a swap of the two labels would still be
// invisible. go/printer reproduces the body, so what runs under each label is
// part of its pin. Whitespace is collapsed so a multi-line literal is still
// one line of table.
// nodeText renders ANY node as one line of source.
//
// exprText below takes an ast.Expr and is limited to two of its forms;
// printer.Fprint takes an ast.Node, so a *ast.BlockStmt needs no machinery of
// its own. Whitespace is collapsed for the same reason exprText collapses it:
// the pin is on what the code SAYS, and gofmt owns how it is laid out.
func nodeText(fset *token.FileSet, n ast.Node) string {
	var b strings.Builder
	if err := printer.Fprint(&b, fset, n); err != nil {
		return "(unprintable)"
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func exprText(fset *token.FileSet, e ast.Expr) string {
	switch e.(type) {
	case *ast.FuncLit, *ast.CompositeLit:
		var b strings.Builder
		if err := printer.Fprint(&b, fset, e); err == nil {
			return strings.Join(strings.Fields(b.String()), " ")
		}
	}
	return types.ExprString(e)
}

// benchLibraryRoots are the import identifiers that name a JSON library in
// bench/. `ours`/`simdjson` is this one; the rest are the competitors.
//
// IT IS AN ALLOWLIST, AND AN UNCHECKED ALLOWLIST IS THE SAME SILENT-SKIP SHAPE
// AS THE DROPS CLOSED ABOVE. `harvestBench` reads it as
// `if i < 0 || !benchLibraryRoots[c[:i]] { return true }` — a root that is not
// in here is not a finding, it is nothing, and nothing compared the map
// against what bench/ actually imports. Three JSON libraries were being
// imported and measured with no root here: `jsonv2` (encoding/json/v2, the
// whole of `bench/jsonv2_test.go`, which had no benchLibraryEntryPoints row at
// all), and `jlexer`/`jwriter`, easyjson's generated lexer and writer.
// TestEveryImportInBenchIsClassified now walks every import in bench/ and
// requires each identifier to be in this map or in benchNonLibraryImports with
// a reason, in both directions, so a new competitor cannot arrive unclassified
// and a root deleted from bench/ cannot sit here forever.
var benchLibraryRoots = map[string]bool{
	"sonic": true, "goccy": true, "gojson": true, "json": true, "stdjson": true,
	"jsoniter": true, "segjson": true, "msj": true, "ours": true, "simdjson": true,
	"easyjson": true, "fastjson": true, "gjson": true, "sjson": true,
	"jsonparser": true, "jsonv2": true, "jlexer": true, "jwriter": true,
}

// benchNonLibraryImports is every other import identifier in bench/, with the
// reason it names no JSON library. The pair of maps has to COVER bench/'s
// imports: an identifier in neither is red, which is the only way a new
// competitor becomes visible rather than silently skipped.
var benchNonLibraryImports = map[string]string{
	"atomic":   "sync/atomic — the benchmark sinks",
	"binary":   "encoding/binary — little-endian word loads in the C++ peer's matching checksum",
	"bytes":    "bytes — readers and buffers around the libraries",
	"filepath": "path/filepath — corpus paths",
	"flag":     "flag — the -huge switch",
	"fmt":      "fmt — labels and error text",
	"gzip":     "compress/gzip — the corpus files are gzipped",
	"io":       "io — io.EOF and io.Discard in the stream rows",
	"math":     "math — binary64 checksum bits, finite-value checks, and int64 boundary fixtures in the C++ peer",
	"os":       "os — reading the corpus",
	"reflect":  "reflect — coldstart_test.go builds a fresh struct type per run",
	"runtime":  "runtime — heap watching in the huge rows",
	"sha256":   "crypto/sha256 — input preparation records the exact fixture bytes, outside benchmark timing",
	"simd":     "github.com/sebishogun/simd — the sibling SIMD primitives package, not a JSON library; scan_test.go and utf8_test.go measure its kernels against ours",
	"strconv":  "strconv — building record names",
	"strings":  "strings — building fixtures",
	"sync":     "sync — the parallel rows",
	"testing":  "testing — the harness itself",
	"time":     "time — timeouts in the huge rows",
	"unsafe":   "unsafe — string/[]byte views in the generated encoders",
	"utf8":     "unicode/utf8 — fixture construction",
	"rand":     "math/rand/v2 — fixture construction. The identifier is `rand`, not the path's last segment: see the import walk in harvestBench",
}

// EVERY IMPORT IDENTIFIER IN bench/, WITH THE PATH IT IS BOUND TO.
//
// benchLibraryRoots and benchNonLibraryImports are keyed by IDENTIFIER, and an
// identifier is a name the importing FILE chooses. Nothing held a name to a
// path, so a classified name could be pointed at a different library:
//
//	simd "github.com/bytedance/sonic"   added to bench/why_test.go, with
//	    `gjson.Valid(s)` changed to `simd.ConfigStd.Valid(data)` and a
//	    `var _ = gjson.Valid` left behind so the gjson row stays alive. `simd`
//	    is classified "not a JSON library", so sonic's entry points are
//	    invisible to benchLibraryEntryPoints and the `gjson.Valid` bar on both
//	    parse figures measures SONIC under its old label. gofmt-clean, `cd
//	    bench && go vet` RC=0 and RC=0 through every gate here.
//
// AND ONE IDENTIFIER CAN BIND TWO PATHS. `h.imports[name] = prev + " and " +
// path` recorded the collision in the VALUE and every check read the KEY, so
// adding `"math/rand"` beside `"math/rand/v2"` — both bind `rand` — was RC=0.
// It is reported on its own now, as h.importDup.
//
// THE IDENTIFIER IS ALSO A GUESS, AND docs/verification.md used to call it the
// identifier Go binds. Go binds the PACKAGE NAME declared inside the imported
// package, which is readable only by loading that package — building bench/,
// which is the one thing this file will not do. What is derived here is the
// last path segment with a /vN suffix skipped. That is right for every import
// bench/ has today and it is not the language rule: an unaliased
// "github.com/json-iterator/go" binds jsoniter and would be recorded as "go".
// bench/ aliases that one explicitly, so there is no live mis-key; pinning the
// path is what makes the next one a diff instead of an assumption.
var benchImportPaths = map[string]string{
	"atomic":     "sync/atomic",
	"binary":     "encoding/binary",
	"bytes":      "bytes",
	"easyjson":   "github.com/mailru/easyjson",
	"fastjson":   "github.com/valyala/fastjson",
	"filepath":   "path/filepath",
	"flag":       "flag",
	"fmt":        "fmt",
	"gjson":      "github.com/tidwall/gjson",
	"goccy":      "github.com/goccy/go-json",
	"gojson":     "github.com/goccy/go-json",
	"gzip":       "compress/gzip",
	"io":         "io",
	"jlexer":     "github.com/mailru/easyjson/jlexer",
	"json":       "encoding/json",
	"jsoniter":   "github.com/json-iterator/go",
	"jsonparser": "github.com/buger/jsonparser",
	"jsonv2":     "encoding/json/v2",
	"jwriter":    "github.com/mailru/easyjson/jwriter",
	"math":       "math",
	"msj":        "github.com/minio/simdjson-go",
	"os":         "os",
	"ours":       "github.com/sebishogun/simdjson",
	"rand":       "math/rand/v2",
	"reflect":    "reflect",
	"runtime":    "runtime",
	"segjson":    "github.com/segmentio/encoding/json",
	"sha256":     "crypto/sha256",
	"simd":       "github.com/sebishogun/simd",
	"simdjson":   "github.com/sebishogun/simdjson",
	"sjson":      "github.com/tidwall/sjson",
	"sonic":      "github.com/bytedance/sonic",
	"stdjson":    "encoding/json",
	"strconv":    "strconv",
	"strings":    "strings",
	"sync":       "sync",
	"testing":    "testing",
	"time":       "time",
	"unsafe":     "unsafe",
	"utf8":       "unicode/utf8",
}

// isMajorVersionSegment reports whether a path segment is a Go module
// major-version suffix — `v2`, `v3` — which binds no identifier of its own.
// `math/rand/v2` is imported as `rand`.
func isMajorVersionSegment(s string) bool {
	if len(s) < 2 || s[0] != 'v' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// wholeDocumentLiteral returns the text of a table var written as ONE string
// literal — `var largeFixture []byte = []byte(`…`)` — and reports whether the
// initialiser has that shape.
//
// THE ELEMENT MAPS CANNOT SEE THESE AND NOTHING ELSE COULD EITHER. The three
// content maps are filled from a composite literal's ELEMENTS; a fixture whose
// whole value is one raw string has no elements, so `benchCorpusTables`,
// `benchTableRows` and `benchTableNonLiterals` are all empty for it and its
// bytes were pinned by nothing at all. Measured on the tree, one in-place edit
// of the literal, no gate edit, no pin, no exemption:
//
//	sml_fixtures.go:249  largeFixture  28 123 bytes -> 41
//	coldstart_test.go:20 coldDoc       `{…f0..f4…}` -> `{}`
//
// gofmt-clean, `cd bench && go vet` RC=0, `cd bench && go test ./...` RC=0 and
// RC=0 through every gate here THREE TIMES. `largeFixture` is the `large`
// group on marshal-ratio.svg, marshal-throughput.svg, unmarshal-ratio.svg and
// unmarshal-throughput.svg — four README-embedded figures — and on a
// THROUGHPUT figure a 39-byte document does not lower the bar, it inverts the
// ranking. `coldDoc` is four more rows on the unmarshal pair
// (`BenchmarkColdStartUnmarshal` -> family `unmarshal`, map.go:69).
//
// A NOTE THE DISCLOSURE MADE AND THIS REPLACES: `coldDoc` and `widgetFixture`
// were filed under "held: a dead touch pin". The pin holds the VAR against an
// exemption — exempting it takes the var out of `pkgTables` and the pin goes
// dead — and says nothing whatever about its BYTES, which is the thing being
// edited here. The asymmetry that made the residual look small was undisclosed
// too: `smallDocs`'s two documents ARE pinned byte-for-byte, because they are
// map-literal VALUES and the element harvest reads them.
//
// The pin is size and digest rather than the text: a 28 KB document in a
// source file is unreadable as a pin, and both halves matter — the size is
// what a throughput bar divides by, and the digest is what catches a
// same-length document of a different shape.
//
// A CONSTANT CONCATENATION IS THE SAME LITERAL WITH A `+` IN IT. `[]byte("a" +
// "b")` is one document too, and refusing it would leave a shape that is a
// fixture, is caught by the coverage check below, and has no pin route at all
// — a dead end is how the next round's door gets propped open.
func wholeDocumentLiteral(val ast.Expr, consts map[string]string) (string, bool) {
	call, ok := unparen(val).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", false
	}
	return constStringExpr(call.Args[0], consts)
}

// constStringExpr folds a string literal, a `+` chain of them, or a name
// bound in `consts`, to its text.
//
// A `const` IS THE ONE THING THAT CAN HOLD A WHOLE DOCUMENT, AND THIS FUNCTION
// REFUSED TO LOOK AT ONE. The sentence that kept the *ast.Ident arm out is at
// the top of the corpus-table harvest — "a Go constant's value is a constant
// expression and can never be a composite literal, so that arm has never
// yielded a table and cannot" — and it is TRUE of a corpus TABLE and FALSE of
// a FIXTURE. A fixture is exactly a string constant expression, which is the
// one kind of value a `const` CAN hold. Measured on the tree, gofmt-clean,
// `cd bench && go vet` RC=0, and RC=0 through every gate here on THREE runs:
//
//	const mediumDoc = `{"person":{"id":"1234"}}`
//	var mediumFixture []byte = []byte(mediumDoc)
//
// with `sml_fixtures.go:mediumFixture` deleted from benchFixtureBytes.
// `mediumFixture` goes 2329 bytes -> 24 and it is the `medium` group on all
// four marshal/unmarshal figures, every one of them embedded in README.md —
// verbatim the damage recorded for `largeFixture` at 28123 -> 41. The
// justification was inherited from a question about TABLES and never
// re-derived against the question benchFixtureBytes actually asks.
//
// PACKAGE-LEVEL CONSTANTS ONLY, and that is what `consts` holds. Both callers
// read a package-level var's initialiser, where a function-local `const` is
// not in scope; resolving locals would need the shadowing rules and would get
// `handwritten_test.go`'s `const hex = "0123456789abcdef"` wrong for any
// package-level name that collided with it.
func constStringExpr(e ast.Expr, consts map[string]string) (string, bool) {
	switch v := unparen(e).(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		if err != nil {
			return "", false
		}
		return s, true
	case *ast.Ident:
		s, ok := consts[v.Name]
		return s, ok
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		l, okL := constStringExpr(v.X, consts)
		r, okR := constStringExpr(v.Y, consts)
		if !okL || !okR {
			return "", false
		}
		return l + r, true
	}
	return "", false
}

// pinConstValue renders the value of one package-level constant for
// benchPkgConsts.
//
// A STRING is rendered as its TEXT when it is short enough to read in a diff,
// and as its size and digest when it is not. The rule is the one
// benchFixtureBytes' paragraph already makes and does not state: "a 28 KB
// document in a source file is unreadable as a pin". A `const` can hold
// either — a corpus label is six bytes and a hoisted document is two
// kilobytes — so the pin is whichever of the two a reviewer can actually
// check. 96 bytes is above every corpus name, legend entry and path in bench/
// and far below any document; a constant that straddles it moves from one form
// to the other, and an edit is red under either.
//
// EVERYTHING ELSE IS RENDERED AS ITS SOURCE TEXT, and that is not padding
// around the string case. `maps_test.go:49`'s `[]int{4, 16, 64, 256}` is four
// of the ten legend entries on marshal-ratio.svg and marshal-throughput.svg,
// and hoisting one of them — `const nBig = 256`, then `{4, 16, 64, nBig}` —
// leaves tableLits pinning the identifier `nBig` and nothing pinning the 256.
// A numeric constant is a legend entry exactly as a string one is, and the
// name is not the value.
//
// A SPEC WITH NO VALUE IS AN `iota` REPETITION and is pinned as one — WITH ITS
// INDEX. "(no value of its own: repeats the previous spec)" was the whole of
// it, and the position of a spec inside a `const` block is exactly what an
// iota expression evaluates against:
//
//	const ( nSmall = 4 << (2 * iota); nMid; nBig )   //  4, 16, 64
//	const ( nSmall = 4 << (2 * iota); _; nMid; nBig ) //  4, 64, 256
//
// One blank spec, three characters, and `nMid` goes 16 -> 64 while `nBig` goes
// 64 -> 256. Every pin in this file is unchanged: the specs still repeat the
// previous one, the previous one's expression is untouched, and tableLits
// still reads the identifiers. Two of the ten legend entries on
// marshal-ratio.svg and marshal-throughput.svg are renamed, and the figure
// grows two identical `n=256` groups. RC=0 twice. The index is rendered, so a
// spec that MOVES is red even though its text did not change.
const benchConstTextMax = 96

func pinConstValue(fset *token.FileSet, vs *ast.ValueSpec, i, spec int, consts map[string]string, name string) string {
	if text, ok := consts[name]; ok {
		if len(text) <= benchConstTextMax && !strings.ContainsAny(text, "\n\r") {
			return strconv.Quote(text)
		}
		sum := sha256.Sum256([]byte(text))
		return strconv.Itoa(len(text)) + " bytes sha256:" + hex.EncodeToString(sum[:8])
	}
	if i < len(vs.Values) {
		return exprText(fset, vs.Values[i]) + " (spec " + strconv.Itoa(spec) + " of its const block)"
	}
	return "(no value of its own: repeats the previous spec, at iota " +
		strconv.Itoa(spec) + ")"
}

// pkgStringConsts folds every package-level string constant in the parsed
// files to its text, to a fixpoint so a constant defined from another one
// (`const b = a + "!"`) resolves whichever order the files are read in.
//
// An `iota` constant, a numeric one and a `const` whose value names something
// this fold cannot reach all resolve to nothing and are simply absent — which
// is the right answer for constStringExpr, whose question is "what string is
// this", and for mentionsAString, whose question is "can this initialiser
// carry content".
func pkgStringConsts(parsed []*ast.File) map[string]string {
	out := map[string]string{}
	for changed := true; changed; {
		changed = false
		for _, af := range parsed {
			for _, d := range af.Decls {
				gd, ok := d.(*ast.GenDecl)
				if !ok || gd.Tok != token.CONST {
					continue
				}
				for _, sp := range gd.Specs {
					vs, ok := sp.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for j, n := range vs.Names {
						if n.Name == "_" || j >= len(vs.Values) {
							continue
						}
						if _, done := out[n.Name]; done {
							continue
						}
						if s, ok := constStringExpr(vs.Values[j], out); ok {
							out[n.Name] = s
							changed = true
						}
					}
				}
			}
		}
	}
	return out
}

// immutableConversion reports whether a bare-Ident callee is a conversion to a
// predeclared type whose result cannot alias the argument.
//
// THREE CONDITIONS, ALL OF THEM DERIVED:
//
//  1. Go predeclares the name as a TYPE, so the call is a conversion and not a
//     function this file knows nothing about. goPredeclaredTypes is itself
//     checked against go/types.Universe by size and contents.
//  2. It is not one of the two predeclared INTERFACES. `any(shapeNames)` and
//     `error(...)` HOLD the value handed to them — that is the whole reason
//     goPredeclaredInterfaces exists — and assignRoot follows the type
//     assertion back out of one.
//  3. bench/ declares no type of that name. Shadowing `string` with a
//     bench-local type would make the answer wrong, and the check is inline
//     rather than a note, so it cannot go stale.
//
// What is left after (1) and (2) is `string` and the numeric/bool scalars. A
// conversion to a scalar cannot take a corpus as its argument and still
// compile; `string(b)` over a []byte copies, and a string cannot be written
// through afterwards. The composite spellings — `[]byte(x)`, `[]T(x)` — are
// *ast.ArrayType callees and never reach this arm, which matters because
// `[]byte(someByteSlice)` IS an alias.
func immutableConversion(name string, named map[string]ast.Expr) bool {
	if !goPredeclaredTypes[name] || goPredeclaredInterfaces[name] {
		return false
	}
	_, shadowed := named[name]
	return !shadowed
}

// mentionsAString reports whether an initialiser contains a string literal
// anywhere. It is what decides whether a table var CAN carry content of its
// own, and it is derived rather than judged.
//
// The distinction matters because the coverage check below must not fire on
// correct code, and the canonical reuse-the-buffer declarations the record
// lists as the eleventh and twelfth false positives —
//
//	var probeScratch = make([]byte, 0, 1024)
//	var probeCounts  = map[string]int{}
//
// — are table vars that no content map pins and that hold nothing. Neither
// mentions a string, and neither should have to be written down as an
// exemption; an empty allocation has no bytes to swap.
//
// A NAME BOUND TO A STRING CONSTANT IS A STRING MENTIONED. `[]byte(mediumDoc)`
// carries a 2 KB document and holds no *ast.BasicLit at all, so the coverage
// check below — the one that turns the residual from a paragraph into a check —
// was silent for it as well as benchFixtureBytes. See constStringExpr for the
// measurement and for why `consts` is package-level names only.
func mentionsAString(e ast.Expr, consts map[string]string) bool {
	if e == nil {
		return false
	}
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.BasicLit:
			if v.Kind == token.STRING {
				found = true
			}
		case *ast.Ident:
			if _, ok := consts[v.Name]; ok {
				found = true
			}
		}
		return !found
	})
	return found
}

// selectorChain renders a selector expression rooted at a plain identifier as
// "sonic.ConfigStd.Valid", or "" when the root is not an identifier.
func selectorChain(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		p := selectorChain(v.X)
		if p == "" {
			return ""
		}
		return p + "." + v.Sel.Name
	}
	return ""
}

func harvestBench(t *testing.T) harvest {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "bench", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no bench/*.go found; this gate has nothing to read and must " +
			"not pass vacuously")
	}
	sort.Strings(files)

	h := harvest{
		fragments:    map[string][]string{},
		tables:       map[string][]string{},
		tableOdd:     map[string][]string{},
		tableRows:    map[string][]string{},
		tableTouches: map[string][]string{},
		entry:        map[string][]string{},
		imports:      map[string]string{},
		tableVars:    map[string]bool{},
		fixtures:     map[string]string{},
		contentVars:  map[string]bool{},
		pkgConsts:    map[string]string{},
		setBytes:     map[string][]string{},
		divisors:     map[string]map[string]string{},
		runBodies:    map[string][]string{},
	}
	fset := token.NewFileSet()
	uniqSorted := func(in []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, l := range in {
			if !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
		sort.Strings(out)
		return out
	}
	strs := func(n ast.Node) []string {
		var out []string
		ast.Inspect(n, func(m ast.Node) bool {
			if bl, ok := m.(*ast.BasicLit); ok && bl.Kind == token.STRING {
				s, err := strconv.Unquote(bl.Value)
				if err == nil {
					out = append(out, s)
				}
			}
			return true
		})
		return out
	}

	// PARSED ONCE, UP FRONT, BECAUSE TWO OF THE CHECKS ARE PACKAGE-WIDE.
	// bench/ is one package: a table declared in one file is written from
	// another, and an import identifier bound in one file is the same
	// identifier everywhere. Both need every file in hand before the first one
	// can be judged.
	parsed := make([]*ast.File, len(files))
	for i, f := range files {
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		parsed[i] = af
	}
	// EVERY TYPE NAME bench/ DECLARES, WITH ITS UNDERLYING TYPE. holderType
	// resolves a named type through this to decide whether a value of it can
	// hold a corpus — `type shapeList []string` can, `type probeConfig
	// struct{ n int }` cannot — and a type from another package is answered by
	// benchExternalTableTypes instead, because resolving it means loading that
	// package. Collected across every file first, because bench/ is one
	// package and a type declared in one file is used in another.
	//
	// externalTypes is every `pkg.Type` bench/ names in a type position, so a
	// benchExternalTableTypes key that bench/ no longer uses is red rather
	// than a pin nothing reaches.
	named := map[string]ast.Expr{}
	externalTypes := map[string]bool{}
	// EVERY PACKAGE-LEVEL FUNC bench/ DECLARES, AND EVERY PACKAGE-LEVEL VAR
	// THAT HOLDS ONE. A range over one of these is a range-over-func, which is
	// the escape arm turned around: the loop variable comes OUT of a body this
	// walk does not read, so an index or deref write through it lands wherever
	// that body took the value from.
	//
	// The func VARS are added in the var loop below, because they are
	// *ast.GenDecl and this loop takes *ast.FuncDecl — which is exactly the
	// gap `for row := range probeIterVar { row[0] = "brandnew" }` walked
	// through at RC=0. Func-typed parameters and locals are bound per scope,
	// in tableWritesIn.
	pkgFuncs := map[string]bool{}
	// EVERY PACKAGE-LEVEL STRING CONSTANT, FOLDED, BEFORE THE VAR LOOP READS A
	// SINGLE INITIALISER. constStringExpr and mentionsAString both answer
	// through it, and both are read at a package-level var declaration — which
	// is exactly the scope a package-level `const` is visible in. bench/
	// declares NONE today: every `const` in it is function-local
	// (`fairer_test.go`'s `n`, `easyjson_types_easyjson.go`'s 40-odd `prefix`),
	// so this map is empty on the tree and changes nothing here. It is what
	// makes `const mediumDoc = …; var mediumFixture = []byte(mediumDoc)`
	// readable, and benchPkgConsts below is what pins whatever it finds.
	strConsts := pkgStringConsts(parsed)
	for i, af := range parsed {
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.CONST {
				continue
			}
			for si, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for j, n := range vs.Names {
					if n.Name == "_" {
						continue
					}
					// `si` is the spec's POSITION in the block, which is the
					// value `iota` takes there. A blank spec inserted above
					// this one moves it without touching a character of it.
					h.pkgConsts[filepath.Base(files[i])+":"+n.Name] =
						pinConstValue(fset, vs, j, si, strConsts, n.Name)
				}
			}
		}
	}
	noteType := func(t ast.Expr) {
		ast.Inspect(t, func(n ast.Node) bool {
			if se, ok := n.(*ast.SelectorExpr); ok {
				if c := selectorChain(se); c != "" {
					externalTypes[c] = true
				}
			}
			return true
		})
	}
	for _, af := range parsed {
		for _, d := range af.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				pkgFuncs[fd.Name.Name] = true
			}
		}
		// EVERY TYPE POSITION THIS HARVEST READS, AND IT USED TO BE THREE.
		// noteType was called from *ast.TypeSpec, *ast.ValueSpec (only when
		// `Type != nil`) and *ast.Field — three node kinds, not every position
		// a type can be written in. A `pkg.Type` named only in a composite
		// literal, a type assertion, a type-switch case or a `make`/`new`
		// argument was never harvested, so the both-ways check below could not
		// fire for it and holderType answered FALSE for it in silence — which
		// is exactly what `var probeAV atomic.Value` was. Measured,
		// gofmt-clean, `cd bench && go vet` RC=0:
		//
		//	var probeAnyV any = time.January
		//	switch probeAnyV.(type) { case time.Month: … }
		//	                       RC=0 twice, `time.Month` classified nowhere
		//	var probeAV atomic.Value
		//	                       RC=1 — the control, through *ast.ValueSpec
		//
		// WHAT IS STILL NOT READ, EXACTLY: a CONVERSION. `pkg.T(x)` and
		// `pkg.F(x)` are the same *ast.CallExpr and telling them apart means
		// resolving `pkg`, which means loading it. `make` and `new` are the
		// two whose first argument is a type by definition, and they are read.
		typeSwitchTypes := func(n ast.Node) {
			ts, ok := n.(*ast.TypeSwitchStmt)
			if !ok || ts.Body == nil {
				return
			}
			for _, st := range ts.Body.List {
				cc, ok := st.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, e := range cc.List {
					noteType(e)
				}
			}
		}
		ast.Inspect(af, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.TypeSpec:
				named[v.Name.Name] = v.Type
				noteType(v.Type)
			case *ast.ValueSpec:
				if v.Type != nil {
					noteType(v.Type)
				}
			case *ast.Field:
				noteType(v.Type)
			case *ast.CompositeLit:
				if v.Type != nil {
					noteType(v.Type)
				}
			case *ast.TypeAssertExpr:
				// nil in `x.(type)`, whose cases are read below.
				if v.Type != nil {
					noteType(v.Type)
				}
			case *ast.TypeSwitchStmt:
				typeSwitchTypes(v)
			case *ast.CallExpr:
				if id, ok := v.Fun.(*ast.Ident); ok && len(v.Args) > 0 {
					if id.Name == "make" || id.Name == "new" {
						noteType(v.Args[0])
					}
				}
			}
			return true
		})
	}

	// Every package-level `var` THAT CAN HOLD A TABLE, and every import
	// identifier with the path it is bound to.
	//
	// The write walk below used to take every package-level var and then
	// decide, from the SPELLING of the right-hand side, whether the write
	// could carry a table. That let four RC=0 mutations through — see
	// benchTableTouches. The question is answered here instead, once, from the
	// DECLARATION: a var whose type or initialiser is a map, a slice or an
	// array can hold a corpus table, and every write rooted at it is reported
	// whatever its spelling. A scalar cannot, which is what keeps the 40
	// `sinkF = v` benchmark sinks out of the pins.
	pkgTables := map[string]bool{}
	// aliasOf holds every package var whose initialiser is ROOTED AT another
	// identifier, so `var shapeAlias = shapeNames` and `var docsPtr =
	// &smallDocs` can be resolved to a fixpoint below. A package-level SLICE
	// VAR is the exact thing this gate's own sentence promises to watch, and
	// neither of these was in pkgTables: the initialiser is an *ast.Ident, and
	// declaresATable reads a TYPE or a composite literal. `func init() {
	// shapeAlias[0] = "brandnew" }` was gofmt-clean, `cd bench && go vet` RC=0
	// and RC=0 through every gate here, and renames a legend entry on both
	// validate figures.
	aliasOf := map[string]string{}
	// EVERY NAMED TYPE A PACKAGE-LEVEL VAR IS DECLARED WITH. A corpus a figure
	// reads has to be reachable from package scope — that is the premise
	// pkgTables itself is built on — so a struct that no package-level var has
	// is a decode target or a local helper, and a container FIELD of one is
	// not a corpus table. See writesThrough.
	pkgHolderVars := map[string]bool{}
	// EVERY PACKAGE-LEVEL CHANNEL WHOSE ELEMENT CAN HOLD A TABLE, with that
	// element type. A channel is not a table and never joins pkgTables; what
	// it is, is a hand-off with two ends, and both of them were unread. See
	// chanElemType.
	pkgChans := map[string]ast.Expr{}
	noteHolderVar := func(e ast.Expr) {
		for {
			switch v := e.(type) {
			case *ast.ParenExpr:
				e = v.X
				continue
			case *ast.StarExpr:
				e = v.X
				continue
			case *ast.UnaryExpr:
				if v.Op != token.AND {
					return
				}
				e = v.X
				continue
			case *ast.CompositeLit:
				if v.Type == nil {
					return
				}
				e = v.Type
				continue
			case *ast.Ident:
				pkgHolderVars[v.Name] = true
			}
			return
		}
	}
	for i, af := range parsed {
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for j, n := range vs.Names {
					if n.Name == "_" {
						continue
					}
					var val ast.Expr
					if j < len(vs.Values) {
						val = vs.Values[j]
					}
					// EVERY VAR THAT CAN HOLD A CORPUS IS HARVESTED FIRST,
					// SO A PIN THAT NAMES ONE THAT CANNOT IS RED. The
					// exemption is read after that, and removes the var from
					// both sets: `pkgTables`, so no write rooted at it is
					// reported, and `pkgHolderVars`, so its TYPE does not make
					// a field write through a parameter of that type a
					// finding. See benchNonCorpusVars.
					vkey := filepath.Base(files[i]) + ":" + n.Name
					if declaresATable(vs.Type, val, named) {
						h.tableVars[vkey] = true
						if mentionsAString(val, strConsts) {
							h.contentVars[vkey] = true
						}
						if s, ok := wholeDocumentLiteral(val, strConsts); ok {
							sum := sha256.Sum256([]byte(s))
							h.fixtures[vkey] = strconv.Itoa(len(s)) +
								" bytes sha256:" + hex.EncodeToString(sum[:8])
						}
					}
					if _, exempt := benchNonCorpusVars[vkey]; exempt {
						continue
					}
					if vs.Type != nil {
						noteHolderVar(vs.Type)
					} else if val != nil {
						noteHolderVar(val)
					}
					// A FUNC-TYPED VAR IS A `pkgFuncs` ENTRY THE DECL LOOP
					// CANNOT MAKE, and a channel var is in no set at all.
					// `var probeIterVar = func(yield func([]string) bool) {…}`
					// is an *ast.GenDecl, so the loop that builds pkgFuncs
					// from *ast.FuncDecl never saw it and
					// `for row := range probeIterVar` bound nothing.
					if isFuncTyped(vs.Type, named, 0) {
						pkgFuncs[n.Name] = true
					} else if val != nil {
						if _, isLit := unparen(val).(*ast.FuncLit); isLit {
							pkgFuncs[n.Name] = true
						}
					}
					el := chanElemType(vs.Type, named, 0)
					if el == nil && val != nil {
						el = chanElemMade(val, named)
					}
					if el != nil && holderType(el, named) {
						pkgChans[n.Name] = el
					}
					if declaresATable(vs.Type, val, named) {
						pkgTables[n.Name] = true
						continue
					}
					if vs.Type == nil && val != nil {
						if root := assignRoot(val); root != "" && root != n.Name {
							aliasOf[n.Name] = root
						}
					}
				}
			}
		}
		for _, im := range af.Imports {
			path, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				t.Fatalf("%s: import path %s: %v", files[i], im.Path.Value, err)
			}
			// THE IDENTIFIER GO BINDS, NOT THE LAST PATH SEGMENT.
			// `math/rand/v2` binds `rand`; its last segment is `v2`, and
			// pinning THAT made "v2" a wildcard exemption over every unaliased
			// /vN module path, while `rand` — the identifier actually written,
			// at bench/b_test.go:19 — was in neither map and reported by
			// nothing. Spelling the no-op alias Go already implies,
			// `rand "math/rand/v2"`, turned this gate red twice, which is the
			// wrong way round for a semantic no-op.
			// A BLANK IMPORT BINDS NO IDENTIFIER, AND TWO OF THEM ARE NOT A
			// COLLISION. `import _ "embed"` beside `import _ "unicode"` was
			// reported as "one import identifier bound to TWO paths:
			// [_ -> embed and unicode] … so the second path is measured under
			// the first one's classification", which is false in every clause:
			// `_` names nothing, nothing can be called through it, and both
			// would then have to be pinned in benchImportPaths under the one
			// key `"_"`, which cannot hold two paths. `bench/` has no blank
			// import today; it is skipped rather than mis-reported.
			//
			// A DOT import is not skipped. `import . "x"` binds every exported
			// name of x with no identifier to hold them to a path, and the
			// name `.` is in neither classification map, so it is red on the
			// ordinary path with the ordinary message.
			if im.Name != nil && im.Name.Name == "_" {
				continue
			}
			name := path
			if im.Name != nil {
				name = im.Name.Name
			} else {
				segs := strings.Split(name, "/")
				k := len(segs) - 1
				if k > 0 && isMajorVersionSegment(segs[k]) {
					k--
				}
				name = segs[k]
			}
			// TWO PATHS UNDER ONE IDENTIFIER WERE RECORDED IN THE VALUE AND
			// THE GATE READ ONLY THE KEY. `h.imports[name] = prev + " and " +
			// path` put the collision somewhere nothing looked: adding
			// `"math/rand"` beside `"math/rand/v2"` — both bind `rand` — was
			// RC=0 through every gate here. Go rejects the duplicate at
			// COMPILE time in one file and accepts it across two, which is
			// what bench/ is. Reported as its own finding.
			if prev, ok := h.imports[name]; ok && prev != path {
				h.importDup = append(h.importDup, name+" -> "+prev+" and "+path)
				continue
			}
			h.imports[name] = path
		}
	}
	// An alias of a table is the same table, however many hops away.
	for changed := true; changed; {
		changed = false
		for name, root := range aliasOf {
			if !pkgTables[name] && pkgTables[root] {
				pkgTables[name] = true
				changed = true
			}
		}
	}
	// THE THREE MAPS THE SetBytes RESOLVER READS, all of them package-wide for
	// the same reason `named` and `pkgTables` are: bench/ is one package, and
	// `smlCases()` is declared in the file that ranges over it only by
	// coincidence.
	//
	// fixtureVarKey is the fixture harvest read from the other end: a var NAME
	// -> the "file.go:name" key benchFixtureBytes pins its size under. A
	// package-level name is unique across the package, so the name is enough to
	// find the key, and going through h.fixtures rather than through
	// benchFixtureBytes is what keeps the resolver reading the TREE and the
	// check reading the PIN.
	pkgFuncBodies := map[string]*ast.FuncDecl{}
	pkgVarValues := map[string]ast.Expr{}
	fixtureVarKey := map[string]string{}
	for _, af := range parsed {
		for _, d := range af.Decls {
			switch v := d.(type) {
			case *ast.FuncDecl:
				if v.Recv == nil && v.Body != nil {
					pkgFuncBodies[v.Name.Name] = v
				}
			case *ast.GenDecl:
				if v.Tok != token.VAR {
					continue
				}
				for _, sp := range v.Specs {
					vs, ok := sp.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for j, n := range vs.Names {
						if n.Name != "_" && j < len(vs.Values) {
							pkgVarValues[n.Name] = vs.Values[j]
						}
					}
				}
			}
		}
	}
	for k := range h.fixtures {
		if i := strings.Index(k, ":"); i >= 0 {
			fixtureVarKey[k[i+1:]] = k
		}
	}

	scope := benchScope{
		tables:     pkgTables,
		funcs:      pkgFuncs,
		chans:      pkgChans,
		holderVars: pkgHolderVars,
		named:      named,
	}

	for fi, f := range files {
		af := parsed[fi]
		base := filepath.Base(f)
		// Tier 3's source: the file's package-level var declarations.
		var fileVars []string
		for _, d := range af.Decls {
			if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				fileVars = append(fileVars, strs(gd)...)
			}
		}
		// The corpus tables declared at package level, keyed by file and
		// identifier so a cross-file table is visible from the file that
		// declares it. `token.CONST` is walked beside `token.VAR` for the shape
		// of the declaration and not because a table can hide in one: a Go
		// constant's value is a constant expression and can never be a
		// composite literal, so that arm has never yielded a table and cannot.
		// The way a `const` reaches a corpus table is as one ELEMENT of a
		// `var`'s composite literal, and that is caught by tableLits' second
		// return value. See the note in docs/wrong.md.
		//
		// A PACKAGE-LEVEL FUNC LITERAL IS A `b.Run` NO DECL LOOP ENTERS. The
		// method loop below takes `*ast.FuncDecl` with a receiver and the
		// fragment loop takes `*ast.FuncDecl` without one; a
		// `var runExtra = func(b *testing.B, ...) { b.Run(...) }` is neither,
		// so its sub-benchmark is counted by nothing, its literals are read by
		// nothing, and `benchRunCallSites` does not move. Measured: moving one
		// sub-benchmark of `BenchmarkStreamShapes` into such a var was `go vet`
		// RC=0 and every gate here RC=0, while the same bar written as a plain
		// `b.Run` was RC=1 twice. It would have put a `jsoniter` X-axis
		// category on streaming-ratio.svg and streaming-throughput.svg
		// measuring `ours.NewDecoder`. Reported, like a dropped receiver.
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || (gd.Tok != token.VAR && gd.Tok != token.CONST) {
				continue
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, v := range vs.Values {
					if i >= len(vs.Names) {
						continue
					}
					key := base + ":" + vs.Names[i].Name
					lits, odd, rows := tableLits(fset, v)
					if lits = uniqSorted(lits); len(lits) > 0 {
						h.tables[key] = lits
					}
					if odd = uniqSorted(odd); len(odd) > 0 {
						h.tableOdd[key] = odd
					}
					if rows = uniqSorted(rows); len(rows) > 0 {
						h.tableRows[key] = rows
					}
					ast.Inspect(v, func(n ast.Node) bool {
						ce, ok := n.(*ast.CallExpr)
						if !ok || len(ce.Args) == 0 {
							return true
						}
						if sel, ok := ce.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
							h.litRun = append(h.litRun,
								base+": var "+vs.Names[i].Name+": "+selectorChain(sel)+"()")
						}
						return true
					})
				}
			}
		}
		// WHICH FUNCTION OF WHICH LIBRARY EACH FILE ACTUALLY CALLS.
		//
		// A benchmark's label is a string and its configuration is an
		// expression, and nothing held them together. `shapes_test.go:31`
		// changed from `sonic.ConfigStd.Valid` to `sonic.Valid` with the label
		// still "sonic" is RC=0 everywhere: the published validate figures
		// silently start measuring a different sonic configuration under the
		// same X-axis category. A LIBRARY IS AN X-AXIS CATEGORY, never a
		// legend entry — `main.go` puts the corpus in the legend and the
		// library on the X axis — and this comment said "legend entry" until
		// the round that checked it. docs/wrong.md already names that shape
		// for marshal, where `sonic-std` and `sonic` are two configurations
		// sharing one X-axis column — this is the same swap made invisible
		// instead of merely unlabelled.
		//
		// The pin is the whole selector chain, so ConfigStd dropping out of
		// the middle is a diff. `text_test.go` calling `sonic.Valid` while
		// `shapes_test.go` and `selectivity_test.go` call `sonic.ConfigStd.Valid`
		// is visible in the pinned table below, which is the point.
		{
			var chains []string
			ast.Inspect(af, func(m ast.Node) bool {
				se, ok := m.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				c := selectorChain(se)
				i := strings.IndexByte(c, '.')
				if i < 0 || !benchLibraryRoots[c[:i]] {
					return true
				}
				chains = append(chains, c)
				return true
			})
			if chains = uniqSorted(chains); len(chains) > 0 {
				h.entry[base] = chains
			}
		}
		// A `.Run` REACHED AS A VALUE IS IN NO CALL POSITION AT ALL, AND EVERY
		// GATE ABOVE MATCHES A CALL. `oddRecv`, `methodRun` and `litRun` each
		// start from `ce.Fun.(*ast.SelectorExpr)` — a CallExpr whose function
		// is `X.Run`. A method VALUE is not that:
		//
		//	run := b.Run; run(s.name+"/jsoniter", ...)
		//	runExtraShape(b.Run, s.name+"/jsoniter", data)
		//
		// Measured on bench/stream_test.go:175, gofmt-clean, `cd bench &&
		// go vet` RC=0, all four gates here RC=0, and `benchRunCallSites` still
		// 147 — a `jsoniter` X-axis category on `streaming-ratio.svg` and
		// `streaming-throughput.svg` measuring `ours.NewDecoder`, which is word
		// for word the damage litRun's own message says it prevents. The
		// controls — the same bar as a plain `b.Run` inside a func literal, and
		// as a returned closure — were RC=1 twice each.
		//
		// Every `*ast.SelectorExpr` named Run that is not the Fun of a
		// CallExpr is reported. That covers a value assigned, passed,
		// returned, stored in a field or a slice, and the method expression
		// `(*testing.B).Run`. bench/ has none today and this says so out loud
		// rather than by silence.
		{
			calledRun := map[*ast.SelectorExpr]bool{}
			ast.Inspect(af, func(m ast.Node) bool {
				ce, ok := m.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := ce.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
					calledRun[sel] = true
				}
				return true
			})
			ast.Inspect(af, func(m ast.Node) bool {
				sel, ok := m.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Run" || calledRun[sel] {
					return true
				}
				h.valueRun = append(h.valueRun,
					base+":"+strconv.Itoa(fset.Position(sel.Pos()).Line)+": "+types.ExprString(sel))
				return true
			})
		}
		// A TABLE BUILT OR MUTATED AT RUN TIME IS IN NO DECLARATION, AND EVERY
		// PIN ABOVE READS DECLARATIONS. `tableLits` walks composite literals;
		// nothing walked an assignment. Measured, appended to
		// bench/shapes_test.go, gofmt-clean, `cd bench && go vet` RC=0,
		// `cd bench && go test` RC=0 and all four gates here RC=0:
		//
		//	func init() { shapeNames = append(shapeNames, "brandnew") }
		//
		// a 13th corpus — a legend entry and a bar group on both validate
		// figures, 13 new cells on both unmarshal figures — which is the
		// identical damage rows 2 and 3 of the table in docs/wrong.md claim as
		// killed. bench/ has one such write today and it is not a mutation
		// test: `small_test.go`'s `init` puts `config-2KB` and `list-20KB`
		// into `smallDocs`, so the `small_test.go:smallDocs` pin has named two
		// of that map's four corpora since the day it was written.
		//
		// THE FIRST VERSION OF THIS RECOGNISED THREE SPELLINGS, NOT THE CLASS:
		// an `append(…)` right-hand side, a composite-literal right-hand side,
		// or an `*ast.IndexExpr` left-hand side, each rooted at a package-level
		// var. Four mutations, every one of them gofmt-clean, `cd bench &&
		// go vet` RC=0 and all four gates here RC=0:
		//
		//	func put(m map[string]string, k, v string) { m[k] = v }
		//	                       — the map reached through a PARAMETER;
		//	                         `config-2KB` silently becomes the 20 KB
		//	                         list on three figures
		//	shapeNames = shapeNames[:11]
		//	                       — a SliceExpr right-hand side; drops `canada`
		//	                         from four benchmarks, the same damage the
		//	                         `append` mutation above is recorded as killing
		//	smallDocs = buildDocs() — a plain CallExpr right-hand side; all four
		//	                         small corpora become {"ok":true}
		//	var _ = func() bool { shapeNames = append(shapeNames, "x"); return true }()
		//	                       — a write in a package-level VAR INITIALISER,
		//	                         and the loop took *ast.FuncDecl only
		//
		// and `delete`, `clear` and `copy` were invisible entirely.
		//
		// The question "can this write carry a table" is now answered from the
		// DECLARATION (pkgTables, above) and not from the spelling of the
		// right-hand side, so EVERY write rooted at a table is reported however
		// it is written; `delete`/`clear`/`copy` are reported too; a table
		// reached through a map- or slice-typed PARAMETER is reported at the
		// index write inside the helper; and package-level var initialisers are
		// walked beside function bodies. A scalar target — `sinkF = v`, the 40
		// benchmark sinks — is still not reported, because a scalar cannot hold
		// a corpus.
		//
		// What it still cannot see is what a pinned expression EVALUATES to:
		// `smallDocs["config-2KB"] = cfg` is pinned as that text and not as the
		// ~2 KB document `cfg` holds, and a table assigned from a call —
		// `var shapeNames = mustLoad()` — is not recognised as a table at all,
		// because its declaration names no container type. Both would mean
		// type-checking bench/, which means building it.
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			key := base + ":" + fd.Name.Name
			if fd.Recv != nil && len(fd.Recv.List) > 0 {
				key = base + ":(" + types.ExprString(fd.Recv.List[0].Type) + ")." + fd.Name.Name
			}
			if w := tableWritesIn(fset, fd, fd.Body, scope); len(w) > 0 {
				h.tableTouches[key] = append(h.tableTouches[key], w...)
			}
		}
		// WHAT EVERY THROUGHPUT BAR IN THIS FILE DIVIDES BY. See the paragraph
		// above testingIdentsIn for what a `SetBytes` argument sets and what
		// nothing here read.
		setBytesDivisors(fset, af, base, pkgFuncBodies, pkgVarValues, fixtureVarKey,
			strConsts, h.setBytes, h.divisors)
		// A PACKAGE-LEVEL VAR INITIALISER IS A FUNCTION BODY NO DECL LOOP ENTERS.
		// `var _ = func() bool { shapeNames = append(shapeNames, "x"); return
		// true }()` runs before every benchmark and is an *ast.GenDecl, so the
		// loop above — which takes *ast.FuncDecl — never saw it.
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, v := range vs.Values {
					name := "_"
					if i < len(vs.Names) {
						name = vs.Names[i].Name
					}
					if w := tableWritesIn(fset, v, v, scope); len(w) > 0 {
						key := base + ":var " + name
						h.tableTouches[key] = append(h.tableTouches[key], w...)
					}
				}
			}
		}
		// A `.Run(` INSIDE A METHOD IS A SUB-BENCHMARK THE FRAGMENT HARVEST
		// NEVER READS. The loop below skips every FuncDecl with a receiver, so
		// a `subRunner{b}.sub("jsoniter", ...)` helper adds an X-axis category
		// to both parse figures at RC=0. bench/ has no such method today and
		// this says so out loud rather than by silence.
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok || len(ce.Args) == 0 {
					return true
				}
				if sel, ok := ce.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
					h.methodRun = append(h.methodRun,
						base+": method "+fd.Name.Name+": "+selectorChain(sel))
				}
				return true
			})
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Body == nil {
				continue
			}
			// KEYED "file.go:func", NOT BY THE BARE FUNCTION NAME. `init` is
			// the one function name Go lets a package repeat, and bench/ has
			// three of them — small_test.go:25, sml_gen.go:11 and
			// simdjson_gen.go:11. With a bare-name key the last file walked
			// wins the map entry and every earlier `init`'s table vanishes
			// with no message, which is the silent-skip shape this file
			// exists to remove. h.tableTouches, written the same round, was
			// already keyed this way.
			tbl, odd, rows := tableLits(fset, fd.Body)
			if tbl = uniqSorted(tbl); len(tbl) > 0 {
				h.tables[base+":"+fd.Name.Name] = tbl
			}
			if odd = uniqSorted(odd); len(odd) > 0 {
				h.tableOdd[base+":"+fd.Name.Name] = odd
			}
			if rows = uniqSorted(rows); len(rows) > 0 {
				h.tableRows[base+":"+fd.Name.Name] = rows
			}
			if strings.HasPrefix(fd.Name.Name, "Benchmark") {
				h.funcs = append(h.funcs, fd.Name.Name)
			}
			// WHICH IDENTIFIER HOLDS THE *testing.B, AND WHICH THE *testing.T.
			//
			// `b.Run` was matched by the NAME `b`, and `t.Run` was skipped by
			// the name `t` so that the one genuine subtest in bench/
			// (crosslib_test.go:69) would not be reported as a dropped
			// receiver. A name is not a type, and the skip was silent, so
			// inside a Benchmark:
			//
			//	t := b
			//	t.Run(name+"/jsoniter", func(b *testing.B) { … ours.Parser … })
			//
			// was counted by nothing, read by nothing, reported by nothing,
			// and left benchRunCallSites at 147 — while classifying to
			// {parse, tiny-64B, jsoniter}: a new `jsoniter` X-axis category on
			// both parse figures, measuring THIS library. Measured on
			// BenchmarkSmall: gofmt-clean, `cd bench && go vet` RC=0, all four
			// gates here RC=0. Every neighbouring spelling was already red —
			// an interface variable, an interface parameter, an embedded
			// *testing.B field, and the method expression (*testing.B).Run —
			// `t` was the one silent position, and it was named nowhere.
			//
			// The receiver is now judged by the TYPE ITS NAME IS DECLARED
			// WITH, over the FuncDecl and every func literal inside it:
			// a *testing.B parameter under any name is counted, a *testing.T
			// parameter is a subtest and exempt, and everything else — an
			// unknown identifier, or a *testing.T parameter whose name is
			// reassigned anywhere in the body, which is what `t := b` is — is
			// reported.
			//
			// A FUNC-LITERAL PARAMETER OF ANY OTHER TYPE BINDS THE NAME TOO,
			// AND THIS WALK USED TO `continue` PAST IT IN SILENCE. The
			// comment below the loop said a parameter of any other type "is in
			// neither set and is already reported"; it is in neither set, and
			// that is not the same as being reported, because the exemption is
			// keyed on testIdents and testIdents can already hold the name
			// from a different declaration:
			//
			//	type probeRunner interface{ Run(string, func(*testing.B)) bool }
			//	func probeRunIface(b *testing.B) {
			//		var report func(t *testing.T) // puts "t" in testIdents
			//		_ = report
			//		sub := func(t probeRunner) {  // binds t: not Assign/Decl/Range
			//			t.Run("tiny-64B/jsoniter", func(b *testing.B) { for b.Loop() {} })
			//		}
			//		sub(b)
			//	}
			//
			// gofmt-clean, `cd bench && go vet` RC=0, RC=0 through every gate
			// here and benchRunCallSites still 147 — a `jsoniter` X-axis
			// category on both parse figures measuring THIS library, word for
			// word the `t := b` damage. A parameter is a binding position like
			// any other, so one whose type is neither *testing.B nor
			// *testing.T joins `rebound` and loses the exemption.
			benchIdents, testIdents := map[string]bool{}, map[string]bool{}
			otherParams := map[string]bool{}
			//
			// A NAMED RESULT BINDS THE NAME TOO, and it is the same hole one
			// field list over: `func probe() (t probeRunner) { t.Run(…) }`
			// beside a `var report func(t *testing.T)` keeps the exemption
			// exactly as the func-literal parameter did. Both lists are read.
			ast.Inspect(fd, func(n ast.Node) bool {
				ft, ok := n.(*ast.FuncType)
				if !ok {
					return true
				}
				for _, fl := range []*ast.FieldList{ft.Params, ft.Results} {
					if fl == nil {
						continue
					}
					for _, p := range fl.List {
						var set map[string]bool
						if st, ok := p.Type.(*ast.StarExpr); ok {
							switch selectorChain(st.X) {
							case "testing.B":
								set = benchIdents
							case "testing.T":
								set = testIdents
							}
						}
						if set == nil {
							set = otherParams
						}
						for _, nm := range p.Names {
							set[nm.Name] = true
						}
					}
				}
				return true
			})
			// REBINDING IS NOT ONLY AN ASSIGNMENT, AND CLOSING `t := b` WHILE
			// LEAVING `var t = b` BESIDE IT IS THE SAME SHAPE THIS PARAGRAPH
			// IS ABOUT. `rebound` recorded the LHS identifiers of
			// *ast.AssignStmt and nothing else, so a *ast.DeclStmt and an
			// *ast.RangeStmt both kept the *testing.T exemption. Both
			// gofmt-clean, `cd bench && go vet` RC=0, `cd bench && go test`
			// RC=0 and RC=0 through every gate here with
			// benchRunCallSites still 147:
			//
			//	var report func(t *testing.T) // puts "t" in testIdents
			//	_ = report
			//	var t = b                     // a DeclStmt, not an AssignStmt
			//	t.Run(name+"/jsoniter", func(b *testing.B) { … ours.Parser … })
			//
			//	var bs []*testing.B
			//	for _, t := range bs { t.Run(name+"/jsoniter", …) }
			//
			// Each puts a `jsoniter` X-axis category on `parse-ratio.svg` and
			// `parse-throughput.svg` measuring `ours.Parser` — word for word
			// the damage the `t := b` row of the kill table records as killed.
			// The control, the same mutation with the `func(t *testing.T)`
			// line dropped, is RC=1, so `rebound` is exactly the cause.
			//
			// Every position that binds a name inside a body is here: an
			// assignment (`=`, `:=`, `op=`), a declaration (`var`/`const`), a
			// range clause, and a func literal's PARAMETERS. A type switch and
			// a select clause each bind through an *ast.AssignStmt that
			// ast.Inspect reaches on its own.
			//
			// The parameter case is seeded from `otherParams` — a parameter
			// whose type is neither *testing.B nor *testing.T — because being
			// in neither set is not the same as being reported: the exemption
			// below is keyed on testIdents, and testIdents can hold the name
			// from another declaration entirely. See the walk above.
			rebound := map[string]bool{}
			for nm := range otherParams {
				rebound[nm] = true
			}
			bind := func(e ast.Expr) {
				if id, ok := e.(*ast.Ident); ok {
					rebound[id.Name] = true
				}
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				switch v := n.(type) {
				case *ast.AssignStmt:
					for _, l := range v.Lhs {
						bind(l)
					}
				case *ast.DeclStmt:
					gd, ok := v.Decl.(*ast.GenDecl)
					if !ok {
						return true
					}
					for _, sp := range gd.Specs {
						vs, ok := sp.(*ast.ValueSpec)
						if !ok {
							continue
						}
						for _, nm := range vs.Names {
							rebound[nm.Name] = true
						}
					}
				case *ast.RangeStmt:
					bind(v.Key)
					bind(v.Value)
				}
				return true
			})
			var lits []string
			sawBareRun := false
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok || len(ce.Args) == 0 {
					return true
				}
				sel, ok := ce.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Run" {
					return true
				}
				id, ok := sel.X.(*ast.Ident)
				if !ok {
					// `s.b.Run(...)` and anything else whose receiver is not a
					// plain identifier used to be dropped here in silence,
					// which is a b.Run the harvest does not count and whose
					// sub-name it does not read. Reported, not dropped.
					//
					// selectorChain returns "" for a receiver that is not
					// rooted at an identifier, and the method expression
					// `(*testing.B).Run` is exactly that — it was reported as
					// the bare text "()". types.ExprString renders it.
					shown := selectorChain(sel)
					if shown == "" {
						shown = types.ExprString(sel)
					}
					h.oddRecv = append(h.oddRecv,
						f+": "+fd.Name.Name+": "+shown+"()")
					return true
				}
				if !benchIdents[id.Name] {
					if !testIdents[id.Name] || rebound[id.Name] {
						h.oddRecv = append(h.oddRecv, f+": "+fd.Name.Name+": "+id.Name+".Run")
					}
					return true
				}
				h.runSites++
				// WHAT THE SUB-BENCHMARK ACTUALLY MEASURES. See
				// benchRunClosureBodies: the divisor is one of the two numbers
				// a throughput bar is made of and this is the other.
				rk := base + ":" + fd.Name.Name
				if last := unparen(ce.Args[len(ce.Args)-1]); len(ce.Args) >= 2 {
					if fl, ok := last.(*ast.FuncLit); ok && fl.Body != nil {
						h.runBodies[rk] = append(h.runBodies[rk], nodeText(fset, fl.Body))
					} else {
						// A `b.Run(name, fn)` over a name rather than a literal
						// is a body this pin cannot read. Recorded as that
						// rather than skipped, so it has to be written down.
						h.runBodies[rk] = append(h.runBodies[rk],
							"(not a func literal: "+types.ExprString(last)+")")
					}
				}
				got := strs(ce.Args[0])
				if len(got) == 0 {
					sawBareRun = true // tier 2
				}
				lits = append(lits, got...)
				return true
			})
			if len(lits) == 0 && !sawBareRun {
				continue // no b.Run at all
			}
			if sawBareRun || !namesALibrary(lits) {
				lits = strs(fd.Body) // tier 2
			}
			if !namesALibrary(lits) && namesALibrary(fileVars) {
				lits = append(lits, fileVars...) // tier 3
			}
			if len(lits) == 0 {
				continue
			}
			seen := map[string]bool{}
			var uniq []string
			for _, l := range lits {
				if !seen[l] {
					seen[l] = true
					uniq = append(uniq, l)
				}
			}
			sort.Strings(uniq)
			h.fragments[fd.Name.Name] = uniq
		}
	}
	sort.Strings(h.funcs)
	for k, v := range h.tableTouches {
		h.tableTouches[k] = uniqSorted(v)
	}
	// AFTER THE FILE LOOP, ONCE. countedSorted rewrites its input into
	// `<n>x <text>` form, so running it per file would count the counts.
	for k, v := range h.setBytes {
		h.setBytes[k] = countedSorted(v)
	}
	for k, v := range h.runBodies {
		h.runBodies[k] = countedSorted(v)
	}
	h.extTypes = externalTypes
	return h
}

// EVERY BENCHMARK FUNCTION IN bench/ IS WRITTEN DOWN SOMEWHERE.
//
// Mutation B: dropping BenchmarkDecodeShapes/twitter/{ours,sonic,stdlib} into
// bench/ adds a three-library comparison that classifies to {other, twitter, *}
// and is drawn on no figure, with `make test-nested`, `make vet-vs` and the
// four mapper tests all at RC=0.
func TestEveryBenchmarkFunctionInBenchIsPinned(t *testing.T) {
	h := harvestBench(t)
	if len(h.oddRecv) > 0 {
		t.Errorf("a .Run call on a receiver that is not a *testing.B, and not "+
			"the *testing.T of a subtest: %v. A sub-benchmark reached this way "+
			"is counted by nothing and read by nothing — `t := b; t.Run(…)` "+
			"inside a Benchmark left benchRunCallSites at 147 while adding an "+
			"X-axis category to both parse figures", h.oddRecv)
	}
	if len(h.methodRun) > 0 {
		t.Errorf("a .Run call inside a METHOD: %v. harvestBench's fragment loop "+
			"skips every FuncDecl with a receiver, so a `subRunner{b}.sub(...)` "+
			"helper adds sub-benchmarks — and X-axis categories on published "+
			"figures — that no pin here can see", h.methodRun)
	}
	if len(h.litRun) > 0 {
		t.Errorf("a .Run call inside a PACKAGE-LEVEL FUNC LITERAL: %v. Neither "+
			"decl loop enters one — the method loop takes FuncDecls with a "+
			"receiver, the fragment loop FuncDecls without one — so a "+
			"`var runExtra = func(b *testing.B, ...) { b.Run(...) }` adds "+
			"sub-benchmarks, and X-axis categories on published figures, "+
			"without moving benchRunCallSites", h.litRun)
	}
	if len(h.valueRun) > 0 {
		t.Errorf("a .Run reached as a VALUE: %v. Every other check here starts "+
			"from a CallExpr whose Fun is `X.Run`, so `run := b.Run; run(...)` "+
			"and `helper(b.Run, ...)` are counted by nothing, read by nothing, "+
			"and leave benchRunCallSites where it was — while adding "+
			"sub-benchmarks and X-axis categories to published figures", h.valueRun)
	}
	if h.runSites != benchRunCallSites {
		t.Errorf("harvested %d b.Run call sites, benchRunCallSites says %d. "+
			"Either a sub-benchmark was added or removed -- which adds or "+
			"removes a bar -- or the harvest stopped matching", h.runSites, benchRunCallSites)
	}

	want := map[string]bool{}
	for _, n := range benchmarkFunctionsInBench {
		want[n] = true
	}
	got := map[string]bool{}
	for _, n := range h.funcs {
		got[n] = true
		if !want[n] {
			t.Errorf("bench/ declares %s and benchmarkFunctionsInBench does not "+
				"list it. A new benchmark is drawn by whatever parentPrefixes "+
				"happens to match, or falls to `other` and is drawn on nothing", n)
		}
		_, inSnapshot := snapshotFamilies[n]
		_, exempt := benchParentsWithNoSnapshotRows[n]
		if !inSnapshot && !exempt {
			t.Errorf("%s is in neither snapshotFamilies nor "+
				"benchParentsWithNoSnapshotRows: nothing says which figure its "+
				"rows land on", n)
		}
		if inSnapshot && exempt {
			t.Errorf("%s is pinned in BOTH snapshotFamilies and "+
				"benchParentsWithNoSnapshotRows; the second says it produces no "+
				"snapshot rows and the first is made of them", n)
		}
	}
	for n := range want {
		if !got[n] {
			t.Errorf("benchmarkFunctionsInBench lists %s and bench/ declares no "+
				"such function. It was renamed or deleted -- and a snapshot pin "+
				"for it will keep passing over a figure nothing regenerates", n)
		}
	}
	for n := range benchParentsWithNoSnapshotRows {
		if !got[n] {
			t.Errorf("benchParentsWithNoSnapshotRows exempts %s and bench/ "+
				"declares no such function; a stale exemption is a hole in the gate", n)
		}
	}
	// Every snapshot parent is still a benchmark that exists. A pin for a
	// benchmark that has been deleted keeps the family gate green over a
	// figure whose data can never be produced again.
	for n := range snapshotFamilies {
		if !got[n] {
			t.Errorf("snapshotFamilies pins %s and bench/ declares no such "+
				"function; the snapshots still carry its rows, so the mapper "+
				"gate stays green while the next snapshot loses them", n)
		}
	}
}

// THE SUB-NAMES A FIGURE IS MADE OF, PINNED AT THEIR SOURCE.
//
// Mutation A: bench/stream_test.go's `s.name+"/sonic"` renamed to
// `s.name+"/configstd-sonic"` moves {streaming, tweet-2KB, sonic} to
// {streaming, tweet-2KB, other} -- the two sonic bars leave streaming-*.svg
// and merge into the shared `other` bar -- with every existing gate at RC=0.
func TestEveryBenchRunNameFragmentIsPinned(t *testing.T) {
	h := harvestBench(t)
	for fn, got := range h.fragments {
		want, ok := benchRunNameFragments[fn]
		if !ok {
			t.Errorf("%s builds b.Run names from literals and has no entry in "+
				"benchRunNameFragments: %q", fn, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q", fn, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q -- a literal that feeds a "+
					"b.Run name changed. If that was a rename it moves or deletes "+
					"a bar on a published figure: record it in docs/wrong.md and "+
					"re-render", fn, got, want)
				break
			}
		}
	}
	for fn := range benchRunNameFragments {
		if _, ok := h.fragments[fn]; !ok {
			t.Errorf("benchRunNameFragments pins %s and the harvest found no "+
				"b.Run literals for it; it was renamed, deleted, or its names "+
				"moved to a helper", fn)
		}
	}
}

// THE CORPUS NAMES, PINNED THE WAY THE LIBRARY NAMES ARE.
//
// A key is "file.go:identifier" for a package-level `var` or `const`, and
// "file.go:function" for a table declared inside a function. The function side
// USED TO BE A BARE NAME, and `init` is the one function name Go lets a
// package repeat: bench/ has three (small_test.go:25, sml_gen.go:11,
// simdjson_gen.go:11), so with two of them holding tables the later file
// overwrote the earlier and its entries vanished with no message. Measured —
// a table in `sml_gen.go`'s init and another in `small_test.go`'s init came
// back as ONE finding under the old key and as two under this one.
// The value is every
// string literal that sits in a composite-literal element or key inside it —
// see tableLits for what that catches and what it deliberately leaves out, and
// for the four RC=0 mutations that motivated it. What a table holds anywhere
// else — a payload, an integer, an expression — is in benchTableNonLiterals,
// and what is written into one at run time is in benchTableTouches.
//
// What is HERE that the three fragment tiers could not reach:
//
//	shapes_test.go:shapeNames    12 corpora; the legend of both validate
//	                             figures and 12 of the 17 unmarshal cells
//	small_test.go:smallDocs      tiny-64B and small-200B, legend entries on
//	                             parse-*.svg and validate-throughput.svg. The
//	                             map has four corpora, not two: config-2KB and
//	                             list-20KB are put in by `init` and are pinned
//	                             in benchTableTouches, because no walk over
//	                             DECLARATIONS can reach a table that is BUILT
//	small_test.go:BenchmarkSmall the same two plus config-2KB and list-20KB
//	stream_test.go:BenchmarkStreamShapes
//	                             batch-50KB and tweet-2KB, the whole legend of
//	                             streaming-ratio.svg apart from ""
//	corpus.go:corpus             twitter, citm, canada
//	sml_rows_test.go:smlCases    small, medium, large — X-axis categories on
//	                             four figures
//	marshal_test.go:BenchmarkMarshalStruct
//	                             opts=none/html/validate/both — the four rows
//	                             that collide into {marshal, "", this}, which
//	                             is the DENOMINATOR of every corpus-less
//	                             marshal bar
//
// A rename here moves or splits a legend entry on a published figure. Say so
// in docs/wrong.md and re-render.
var benchCorpusTables = map[string][]string{
	"coldstart_test.go:BenchmarkColdStartUnmarshal": {"goccy", "ours", "sonic", "stdlib"},
	"corpus.go:corpus":                                                   {"canada", "citm", "twitter"},
	"cpp_peer_test.go:BenchmarkCPPPeer":                                  {"consume", "lookup", "parse", "walk"},
	"cpp_peer_test.go:TestCPPPeerFixture":                                {"\"abcdefghijk\"", "1 2", "1.5", "1e1000", "[]", "{\"a\":", "{\"duplicate\":1,\"duplicate\":2}", "{\"s\":\"a\\u0000\\u65e5\\n\",\"a\":[null,true,false,1,-0,1.25,9007199254740993],\"obj\":{\"x\":[]}}", "{}"},
	"cpp_peer_test.go:TestCPPPeerLookupReference":                        {"", "[]", "count_bool", "count_case_only", "count_decimal_integer", "count_exponent", "count_fraction", "count_null", "count_overflow", "count_string", "count_underflow", "duplicate_count", "duplicate_root", "empty", "escaped_count", "escaped_count_after_other", "escaped_root", "escaped_root_after_other", "inner_trailing_comma", "int64_max", "int64_min", "malformed_after_target", "malformed_before_target", "malformed_inner_after_target", "metadata_null", "missing_count", "missing_root", "negative_zero", "root_array", "root_case_only", "root_trailing_comma", "simple", "trailing_garbage", "trailing_value", "truncated", "unrelated_fields", "{\n\t\t\t\"other\":{\"search_metadata\":{\"count\":111}}, \"Search_Metadata\":null,\n\t\t\t\"escaped\\\\key\":\"\\\\\", \"search_metadata\":{\n\t\t\t\t\"COUNT\":222, \"other\":[null,true,{\"count\":333}], \"escaped\\\\key\":\"\\\\\",\n\t\t\t\t\"count\":-7, \"after\":{}, \"after\":[], \"coUnt\":444\n\t\t\t}, \"after\":[1.25,false,\"\\\\\"], \"after\":{}\n\t\t} ", "{\"Search_Metadata\":{\"count\":1}}", "{\"\\u0073earch_metadata\":{\"count\":1}}", "{\"other\":0,\"\\u0073earch_metadata\":{\"count\":1}}", "{\"other\":[1,],\"search_metadata\":{\"count\":1}}", "{\"search_metadata\":null}", "{\"search_metadata\":{\"COUNT\":1}}", "{\"search_metadata\":{\"co\\u0075nt\":1}}", "{\"search_metadata\":{\"count\":\"1\"}}", "{\"search_metadata\":{\"count\":-0}}", "{\"search_metadata\":{\"count\":-9223372036854775808}}", "{\"search_metadata\":{\"count\":-9223372036854775809}}", "{\"search_metadata\":{\"count\":1,\"count\":2}}", "{\"search_metadata\":{\"count\":1,\"other\":[1,]}}", "{\"search_metadata\":{\"count\":1,}}", "{\"search_metadata\":{\"count\":1.0}}", "{\"search_metadata\":{\"count\":1.5}}", "{\"search_metadata\":{\"count\":1e0}}", "{\"search_metadata\":{\"count\":1}", "{\"search_metadata\":{\"count\":1},\"other\":[1,]}", "{\"search_metadata\":{\"count\":1},\"search_metadata\":{\"count\":2}}", "{\"search_metadata\":{\"count\":1},}", "{\"search_metadata\":{\"count\":1}} null", "{\"search_metadata\":{\"count\":1}} x", "{\"search_metadata\":{\"count\":7}}", "{\"search_metadata\":{\"count\":9223372036854775807}}", "{\"search_metadata\":{\"count\":9223372036854775808}}", "{\"search_metadata\":{\"count\":null}}", "{\"search_metadata\":{\"count\":true}}", "{\"search_metadata\":{\"other\":0,\"co\\u0075nt\":1}}", "{\"search_metadata\":{}}", "{}"},
	"cpp_peer_test.go:cppPeerLookupReference":                            {"count", "search_metadata"},
	"cpp_peer_test.go:cppPeerNames":                                      {"external"},
	"crosslib_test.go:TestThisPackageAgreesWithEncodingJSONOnAllTwelve":  {"bad UTF-8", "lone surrogate"},
	"crosslib_test.go:crossCases":                                        {"bad UTF-8", "bad escape", "bad literal tru", "bad number 01", "bare minus", "double comma", "lone surrogate", "missing colon", "nested bad number", "raw tab in a string", "trailing comma", "trailing dot"},
	"editing_rows_test.go:BenchmarkSetPathRow":                           {"deep", "replaced_name", "search_metadata.count", "shallow", "statuses.50.user.screen_name"},
	"fair_marshal_test.go:TestEncodersAgree":                             {"goccy", "ours", "sonic", "sonic-std"},
	"fair_test.go:BenchmarkAccessShape":                                  {"items", "nested", "x"},
	"fairer_test.go:TestGjsonValidates":                                  {"{\"a\" 1}", "{\"a\":\"\\q\"}", "{\"a\":01}", "{\"a\":1", "{\"a\":1,}", "{\"a\":}"},
	"getpath_rows_test.go:BenchmarkWidgetGet":                            {"hOffset", "image", "name", "onMouseUp", "text", "widget", "window"},
	"getpath_rows_test.go:widgetPaths":                                   {"widget.image.hOffset", "widget.text.onMouseUp", "widget.window.name"},
	"huge_test.go:hugeTargets":                                           {"Value", "map[string]any", "struct"},
	"maps_test.go:BenchmarkMarshalMap":                                   {"int", "string", "struct"},
	"marshal_test.go:BenchmarkMarshalStruct":                             {"opts=both", "opts=html", "opts=none", "opts=validate"},
	"parallel_curve_test.go:BenchmarkParallelTwitterStruct":              {"goccy", "ours", "sonic", "stdlib"},
	"selectivity_test.go:BenchmarkArrayDepthValid":                       {"goccy", "ours", "sonic", "stdlib"},
	"selectivity_test.go:BenchmarkDepthValid":                            {"goccy", "ours", "sonic", "stdlib"},
	"selectivity_test.go:TestTheDepthFixturesAreTheSizesTheRecordQuotes": {"arrDoc(256)", "depthDoc(256)", "goccy", "ours", "sonic", "stdlib"},
	"selectivity_test.go:unmarshalers":                                   {"goccy", "ours", "sonic", "stdlib"},
	"shapes_test.go:BenchmarkShapeDecodeMap":                             {"goccy", "ours", "sonic", "stdlib"},
	"shapes_test.go:BenchmarkShapeValid":                                 {"goccy", "ours", "sonic", "stdlib"},
	"shapes_test.go:shapeNames":                                          {"apache_builds", "canada", "citm", "github_events", "gsoc-2018", "instruments", "marine_ik", "mesh", "mesh.pretty", "numbers", "twitter", "update-center"},
	"small_test.go:BenchmarkSmall":                                       {"config-2KB", "list-20KB", "small-200B", "tiny-64B"},
	"small_test.go:smallDocs":                                            {"small-200B", "tiny-64B"},
	"sml_rows_test.go:BenchmarkSMLMarshal":                               {"goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
	"sml_rows_test.go:BenchmarkSMLUnmarshal":                             {"goccy", "jsoniter", "ours", "segmentio", "sonic", "stdlib"},
	"sml_rows_test.go:TestTheSMLMarshalDivisorsAreTheSizesTheGatesQuote": {"large", "medium", "small"},
	"sml_rows_test.go:smlCases":                                          {"large", "medium", "small"},
	"stream_test.go:BenchmarkStreamEncode":                               {"alpha", "beta", "gamma"},
	"stream_test.go:BenchmarkStreamShapes":                               {"batch-50KB", "tweet-2KB"},
	"stream_test.go:ndjson":                                              {"alpha", "beta", "gamma"},
	"utf8_test.go:BenchmarkValidUTF8":                                    {"ascii", "unicode"},
}

// THE TABLE POSITIONS THAT ARE NOT STRING LITERALS, PINNED AS SOURCE.
//
// benchCorpusTables above is what a table SAYS; this is what the same table
// holds everywhere else. The pin exists because the drop used to be silent:
// `tableLits` collected `*ast.BasicLit` of kind `token.STRING` and let three
// other positions fall through with no report at all — a non-literal element,
// the VALUE half of every key-value element, and a non-string basic literal.
// See tableLits for the four RC=0 mutations that motivated each.
//
// The PAYLOAD half of a table whose label half is pinned above is the reason
// this table earns its size:
//
//	shapes_test.go:30       ours.Valid / goccyValidIsADecode / json.Valid sit
//	                        beside "ours" / "goccy" / "stdlib" — and are now
//	                        pinned UNDER those labels, `"ours": ours.Valid`,
//	                        because a label and a payload pinned in two
//	                        independently sorted lists pins neither: swapping
//	                        "sonic" and "goccy" over their functions was RC=0
//	                        through every gate here
//	sml_rows_test.go        three fixtures beside "small"/"medium"/"large"
//	utf8_test.go            ascii / uni beside "ascii" / "unicode"
//	small_test.go:smallDocs the two DOCUMENTS beside "tiny-64B" and
//	                        "small-200B", which are legend entries on
//	                        parse-*.svg and validate-throughput.svg
//	marshal_test.go         ours.Options{EscapeHTML: …, ValidateStrings: …}
//	                        under BenchmarkMarshalStruct's opts=none / opts=html
//	                        / opts=validate / opts=both labels
//
// A rename on this side moves no label and changes what the bar under the
// unchanged label measures, which is the shape benchLibraryEntryPoints exists
// for, one table position further in.
//
// The integer entries are CORPUS NAMES, not noise: `maps_test.go:49`'s
// `[]int{4, 16, 64, 256}` is `n=4`/`n=16`/`n=64`/`n=256`, four of the ten
// legend entries on marshal-ratio.svg and marshal-throughput.svg, and
// `readme_test.go`'s three are `n=100`/`n=1000`/`n=10000` on the parse and
// streaming figures.
//
// Struct field values that name nothing on a figure — `repeat`'s `left: n`,
// `watchHeap`'s two channels — are pinned rather than filtered, for the same
// reason the fragment tiers pin their noise: a filter is a place for a rename
// to hide.
//
// Rendered with go/types.ExprString, so the pin is the source text and not a
// type: no type checking is done or wanted here. A key-value position is
// rendered `key: value`, so the label a payload sits under is part of its pin.
var benchTableNonLiterals = map[string][]string{
	"b_test.go:BenchmarkGetField":                                        {"1000", "10000"},
	"coldstart_test.go:BenchmarkColdStartUnmarshal":                      {"\"goccy\": func(d []byte, v any) error { return goccy.Unmarshal(d, v) }", "\"ours\": func(d []byte, v any) error { return ours.Unmarshal(d, v) }", "\"sonic\": func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }", "\"stdlib\": func(d []byte, v any) error { return json.Unmarshal(d, v) }"},
	"coldstart_test.go:coldType":                                         {"Name: \"F0\"", "Name: \"F1\"", "Name: \"F2\"", "Name: \"F3\"", "Name: \"F4\"", "Tag: `json:\"f1\"`", "Tag: `json:\"f2\"`", "Tag: `json:\"f3\"`", "Tag: `json:\"f4\"`", "Tag: reflect.StructTag(fmt.Sprintf(`json:\"f0\" x:\"%d\"`, i))", "Type: reflect.TypeOf(\"\")", "Type: reflect.TypeOf([]int(nil))", "Type: reflect.TypeOf(false)", "Type: reflect.TypeOf(float64(0))", "Type: reflect.TypeOf(int(0))"},
	"cpp_peer_test.go:TestCPPPeerLookupReference":                        {"\"int64_max\": math.MaxInt64", "\"int64_min\": math.MinInt64", "\"negative_zero\": 0", "\"simple\": 7", "\"unrelated_fields\": -7"},
	"cpp_peer_test.go:TestCPPPeerReference":                              {"fmt.Sprintf(\"%016x\", s.Checksum)", "len(data)", "lookup", "name", "s.Nodes", "uint8(s.Kind)"},
	"cpp_peer_test.go:cppPeerNames":                                      {"name"},
	"cpp_peer_test.go:cppPeerReferenceValue":                             {"Nodes: 1"},
	"crosslib_test.go:TestRecordTheCrossLibraryTable":                    {"u.f", "u.lib"},
	"crosslib_test.go:TestThisPackageAgreesWithEncodingJSONOnAllTwelve":  {"\"bad UTF-8\": true", "\"lone surrogate\": true"},
	"crosslib_test.go:crossCases":                                        {"\"bad UTF-8\": \"{\\\"f0\\\":\\\"ok\\\",\\\"junk\\\":\\\"a\\xffb\\\",\\\"f1\\\":5}\"", "\"bad escape\": `{\"f0\":\"ok\",\"junk\":\"a\\qb\",\"f1\":5}`", "\"bad literal tru\": `{\"f0\":\"ok\",\"junk\":tru,\"f1\":5}`", "\"bad number 01\": `{\"f0\":\"ok\",\"junk\":01,\"f1\":5}`", "\"bare minus\": `{\"f0\":\"ok\",\"junk\":-,\"f1\":5}`", "\"double comma\": `{\"f0\":\"ok\",\"junk\":[1,,2],\"f1\":5}`", "\"lone surrogate\": `{\"f0\":\"ok\",\"junk\":\"\\ud800\",\"f1\":5}`", "\"missing colon\": `{\"f0\":\"ok\",\"junk\":{\"a\" 1},\"f1\":5}`", "\"nested bad number\": `{\"f0\":\"ok\",\"junk\":[1,2,00],\"f1\":5}`", "\"raw tab in a string\": \"{\\\"f0\\\":\\\"ok\\\",\\\"junk\\\":\\\"a\\tb\\\",\\\"f1\\\":5}\"", "\"trailing comma\": `{\"f0\":\"ok\",\"junk\":{\"a\":1,},\"f1\":5}`", "\"trailing dot\": `{\"f0\":\"ok\",\"junk\":1.,\"f1\":5}`"},
	"editing_rows_test.go:BenchmarkSetPathRow":                           {"\"shallow\": 42"},
	"fair_marshal_test.go:TestEncodersAgree":                             {"N: 1e21", "S: `a<b>c&d \"quoted\" \\slash`", "U: \"café \u2028line\""},
	"fair_test.go:BenchmarkAccessShape":                                  {"\"items\": fmt.Sprint(n - 1)"},
	"huge_test.go:TestHugeSingleArray":                                   {"'['"},
	"huge_test.go:TestHugeSmallElements":                                 {"'['"},
	"huge_test.go:hugeTargets":                                           {"\"Value\": func(d *simdjson.Decoder) error { _, err := d.Value(); return err }", "\"map[string]any\": func(d *simdjson.Decoder) error { var v map[string]any return d.Decode(&v) }", "\"struct\": func(d *simdjson.Decoder) error { var v struct { ID int64 `json:\"id\"` Text string `json:\"text\"` Lang string `json:\"lang\"` Trunc bool `json:\"truncated\"` } return d.Decode(&v) }"},
	"huge_test.go:oneRecord":                                             {"v.Statuses[0]"},
	"huge_test.go:repeat":                                                {"left: n", "src: src"},
	"huge_test.go:watchHeap":                                             {"done: make(chan struct{})", "stop: make(chan struct{})"},
	"inputs_test.go:TestPrepareBenchmarkInputs":                          {"fmt.Sprintf(\"%x\", hash)", "len(data)", "path"},
	"invalid_test.go:TestInvalidUTF8Encoding":                            {"0xfe", "0xff", "S: \"ok\" + string([]byte{…}) + \"end\""},
	"maps_test.go:BenchmarkMarshalMap":                                   {"\"int\": mi", "\"string\": ms", "\"struct\": mv", "16", "256", "4", "64", "EscapeHTML: true", "ID: int64(i)", "N: float64(i) * 1.5", "Name: k", "OK: i % 2 == 0", "ValidateStrings: true"},
	"maps_test.go:BenchmarkMarshalMapAllocs":                             {"ID: int64(i)", "N: float64(i) * 1.5", "Name: k", "OK: i % 2 == 0"},
	"marshal_test.go:BenchmarkMarshalStruct":                             {"\"opts=both\": ours.Options{SortMapKeys: true, EscapeHTML: true, ValidateStrings: true}", "\"opts=html\": ours.Options{SortMapKeys: true, EscapeHTML: true}", "\"opts=none\": ours.Options{SortMapKeys: true}", "\"opts=validate\": ours.Options{SortMapKeys: true, ValidateStrings: true}", "EscapeHTML: true", "SortMapKeys: true", "ValidateStrings: true"},
	"parallel_curve_test.go:BenchmarkParallelTwitterStruct":              {"\"goccy\": func(d []byte, v any) error { return goccy.Unmarshal(d, v) }", "\"ours\": func(d []byte, v any) error { return ours.Unmarshal(d, v) }", "\"sonic\": func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }", "\"stdlib\": func(d []byte, v any) error { return json.Unmarshal(d, v) }"},
	"readme_test.go:BenchmarkReadme":                                     {"100", "1000", "10000"},
	"reuse_test.go:BenchmarkRepeatedLookups":                             {"1", "10", "100", "1000"},
	"scale_gen.go:scaleSizes":                                            {"1 << 20", "16 << 20", "32 << 20", "512 << 20", "64 << 20", "8 << 20"},
	"scan_test.go:BenchmarkEscapeScan":                                   {"1024", "128", "16", "256", "32", "64"},
	"scan_test.go:wordScan":                                              {"'\"'", "'&'", "'<'", "'>'", "'\\\\'", "0xE2"},
	"selectivity_test.go:BenchmarkArrayDepthValid":                       {"\"goccy\": goccyValidIsADecode", "\"ours\": ours.Valid", "\"sonic\": func(d []byte) bool { return sonic.ConfigStd.Valid(d) }", "\"stdlib\": json.Valid"},
	"selectivity_test.go:BenchmarkDepthValid":                            {"\"goccy\": goccyValidIsADecode", "\"ours\": ours.Valid", "\"sonic\": func(d []byte) bool { return sonic.ConfigStd.Valid(d) }", "\"stdlib\": json.Valid"},
	"selectivity_test.go:TestTheDepthFixturesAreTheSizesTheRecordQuotes": {"\"arrDoc(256)\": 513", "\"arrDoc(256)\": len(arrDoc(256))", "\"depthDoc(256)\": 1543", "\"depthDoc(256)\": len(depthDoc(256))", "\"goccy\": goccyValidIsADecode", "\"ours\": ours.Valid", "\"sonic\": func(d []byte) bool { return sonic.ConfigStd.Valid(d) }", "\"stdlib\": json.Valid"},
	"selectivity_test.go:depths":                                         {"16", "256", "4", "64"},
	"selectivity_test.go:selWidths":                                      {"128", "32", "512", "8"},
	"selectivity_test.go:unmarshalers":                                   {"\"goccy\": func(d []byte, v any) error { return goccy.Unmarshal(d, v) }", "\"ours\": func(d []byte, v any) error { return ours.Unmarshal(d, v) }", "\"sonic\": func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }", "\"stdlib\": func(d []byte, v any) error { return json.Unmarshal(d, v) }"},
	"shapes_test.go:BenchmarkShapeDecodeMap":                             {"\"goccy\": func(d []byte, v any) error { return goccy.Unmarshal(d, v) }", "\"ours\": func(d []byte, v any) error { return ours.Unmarshal(d, v) }", "\"sonic\": func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }", "\"stdlib\": func(d []byte, v any) error { return json.Unmarshal(d, v) }"},
	"shapes_test.go:BenchmarkShapeValid":                                 {"\"goccy\": goccyValidIsADecode", "\"ours\": ours.Valid", "\"sonic\": func(d []byte) bool { return sonic.ConfigStd.Valid(d) }", "\"stdlib\": json.Valid"},
	"small_test.go:smallDocs":                                            {"\"small-200B\": `{\"id\":\"9f8e7d6c\",\"ts\":1699999999,\"lvl\":\"info\",\"msg\":\"request completed\",\"dur_ms\":12.5,\"ok\":true,\"tags\":[\"a\",\"b\"]}`", "\"tiny-64B\": `{\"ok\":true,\"id\":12345,\"name\":\"a\"}`"},
	"sml_rows_test.go:BenchmarkSMLMarshal":                               {"\"goccy\": func(v any) ([]byte, error) { return goccy.Marshal(v) }", "\"jsoniter\": func(v any) ([]byte, error) { return jsoniterStd.Marshal(v) }", "\"ours\": func(v any) ([]byte, error) { return ours.Marshal(v) }", "\"segmentio\": func(v any) ([]byte, error) { return segjson.Marshal(v) }", "\"sonic\": func(v any) ([]byte, error) { return sonic.ConfigStd.Marshal(v) }", "\"stdlib\": func(v any) ([]byte, error) { return json.Marshal(v) }"},
	"sml_rows_test.go:BenchmarkSMLUnmarshal":                             {"\"goccy\": func(d []byte, v any) error { return goccy.Unmarshal(d, v) }", "\"jsoniter\": func(d []byte, v any) error { return jsoniterStd.Unmarshal(d, v) }", "\"ours\": func(d []byte, v any) error { return ours.Unmarshal(d, v) }", "\"segmentio\": func(d []byte, v any) error { return segjson.Unmarshal(d, v) }", "\"sonic\": func(d []byte, v any) error { return sonic.ConfigStd.Unmarshal(d, v) }", "\"stdlib\": func(d []byte, v any) error { return json.Unmarshal(d, v) }"},
	"sml_rows_test.go:TestTheSMLMarshalDivisorsAreTheSizesTheGatesQuote": {"\"large\": 2616", "\"medium\": 186", "\"small\": 134"},
	"sml_rows_test.go:smlCases":                                          {"\"large\": func() any { return &LargePayload{} }", "\"large\": largeFixture", "\"medium\": func() any { return &MediumPayload{} }", "\"medium\": mediumFixture", "\"small\": func() any { return &SmallPayload{} }", "\"small\": smallFixture"},
	"sorted_test.go:BenchmarkMarshalDecoded":                             {"EscapeHTML: true", "ValidateStrings: true"},
	"stream_test.go:BenchmarkStreamEncode":                               {"ID: i", "Name: \"record-\" + strconv.Itoa(i)", "Score: float64(i) * 1.5", "Tags: []string{\"alpha\", \"beta\", \"gamma\"}"},
	"stream_test.go:BenchmarkStreamShapes":                               {"\"batch-50KB\": mk(6 << 20, 24)", "\"tweet-2KB\": mk(6 << 20, 1)"},
	"stream_test.go:ndjson":                                              {"ID: i", "Name: \"record-\" + strconv.Itoa(i)", "Score: float64(i) * 1.5", "Tags: []string{\"alpha\", \"beta\", \"gamma\"}"},
	"streamlong_test.go:BenchmarkStreamDecodeLong":                       {"4096", "512", "64", "Body: strings.Repeat(\"abcdefgh\", n / 8)", "ID: i"},
	"utf8_test.go:BenchmarkValidUTF8":                                    {"\"ascii\": ascii", "\"unicode\": uni", "1024", "128", "16", "256", "32", "64", "8192"},
	"why_test.go:BenchmarkWhy":                                           {"1", "10", "100", "1000"},
}

func TestEveryCorpusTableInBenchIsPinned(t *testing.T) {
	h := harvestBench(t)
	for k, got := range h.tableOdd {
		want, ok := benchTableNonLiterals[k]
		if !ok {
			t.Errorf("%s holds a table element that is not a literal and has no "+
				"entry in benchTableNonLiterals: %q. An element written as a "+
				"call or an identifier is a corpus name — or a library's entry "+
				"point — that no pin here reads", k, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q — a table gained or lost a "+
				"non-literal element", k, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q — a non-literal table "+
					"element changed. If it is a corpus it moves a bar group; if "+
					"it is a library entry point the label above it did not move "+
					"with it", k, got, want)
				break
			}
		}
	}
	for k := range benchTableNonLiterals {
		if _, ok := h.tableOdd[k]; !ok {
			t.Errorf("benchTableNonLiterals pins %s and the harvest found no "+
				"non-literal table element there; it was renamed, deleted, or "+
				"became a literal", k)
		}
	}
	for k, got := range h.tables {
		want, ok := benchCorpusTables[k]
		if !ok {
			t.Errorf("%s declares a table of string literals and has no entry "+
				"in benchCorpusTables: %q. A corpus name in a table is a legend "+
				"entry on a published figure", k, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q — a table gained or lost an "+
				"entry, which adds or splits a bar group", k, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q — a table entry was "+
					"renamed. If that is a corpus it renames or splits a legend "+
					"entry on a published figure: record it in docs/wrong.md and "+
					"re-render", k, got, want)
				break
			}
		}
	}
	for k := range benchCorpusTables {
		if _, ok := h.tables[k]; !ok {
			t.Errorf("benchCorpusTables pins %s and the harvest found no table "+
				"there; it was renamed, deleted, or moved out of a "+
				"composite literal", k)
		}
	}
	// THE ROWS, IN ORDER. benchCorpusTables holds the SET of a table's
	// strings; this holds each row's strings in source order, which is the
	// only thing that can see two of them exchanged between rows or one row
	// copied over another.
	for k, got := range h.tableRows {
		want, ok := benchTableRows[k]
		if !ok {
			t.Errorf("%s has table rows and no entry in benchTableRows: "+
				"%q. Which name sits beside which in a row decides what each "+
				"bar measures, and the set of names cannot show it. A KEYED "+
				"row is here too — `{Name: \"F1\", Type: …}` has no "+
				"positional string at all, and its field names repeat in "+
				"every row, so the row is the only thing that pairs a field "+
				"with its value", k, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q — a table gained, lost or "+
				"duplicated a row", k, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q — the strings of one row "+
					"changed or were exchanged with another row's. The set of "+
					"names can be identical while every bar in the table "+
					"measures something else: record it in docs/wrong.md and "+
					"re-render", k, got, want)
				break
			}
		}
	}
	for k := range benchTableRows {
		if _, ok := h.tableRows[k]; !ok {
			t.Errorf("benchTableRows pins %s and the harvest found no "+
				"multi-element row there; it was renamed, deleted, or its "+
				"rows were split", k)
		}
	}
	// THE FOURTH CONTENT MAP: a whole document written as ONE literal. See
	// wholeDocumentLiteral for the measurement — `largeFixture` 28 123 bytes
	// to 41, RC=0 three times through every gate here with no pin anywhere.
	if len(h.fixtures) == 0 {
		t.Error("no whole-document fixture harvested from bench/; five vars " +
			"have that shape today, so this half of the gate is reading " +
			"nothing and must not pass vacuously")
	}
	for k, got := range h.fixtures {
		want, ok := benchFixtureBytes[k]
		if !ok {
			t.Errorf("%s is a whole document written as one literal and has no "+
				"entry in benchFixtureBytes: %s. No element map can see it — a "+
				"single literal has no elements — so its bytes are pinned here "+
				"or by nothing", k, got)
			continue
		}
		if got != want {
			t.Errorf("%s: harvested %s, pinned %s — the fixture's bytes "+
				"changed. On a THROUGHPUT figure the size is what the bar "+
				"divides by, so a smaller document does not lower the bar, it "+
				"inverts the ranking: record it in docs/wrong.md and "+
				"re-render", k, got, want)
		}
	}
	for k := range benchFixtureBytes {
		if _, ok := h.fixtures[k]; !ok {
			t.Errorf("benchFixtureBytes pins %s and the harvest found no "+
				"whole-document literal there; it was renamed, deleted, or "+
				"its initialiser stopped being one literal", k)
		}
	}
	// THE FIFTH CONTENT MAP: a package-level `const`. See constStringExpr for
	// why the fourth could not see one and what that cost.
	//
	// EVERY package-level constant is pinned here, whatever it holds, because
	// what it holds is not a question this map is allowed to answer by looking.
	// A constant reaches a published figure by two routes and the pin is blind
	// to which:
	//
	//	as a fixture's initialiser  `var mediumFixture = []byte(mediumDoc)` —
	//	                            benchFixtureBytes reads through it now, and
	//	                            read the size off the wrong end before
	//	as a TABLE ELEMENT          `[]string{…, extraShape}` and
	//	                            `[]int{4, 16, 64, nBig}` — tableLits renders
	//	                            the IDENTIFIER, so the element is pinned and
	//	                            its value is not. `const nBig = 256` moving
	//	                            to 512 renames a legend entry and a bar
	//	                            group on marshal-ratio.svg and
	//	                            marshal-throughput.svg with every element
	//	                            pin still green.
	//
	// Both directions, like every other pin here: a constant with no entry is
	// red, and an entry naming no constant is red, so a pin cannot outlive the
	// declaration it was written for.
	for k, got := range h.pkgConsts {
		want, ok := benchPkgConsts[k]
		if !ok {
			t.Errorf("%s is a package-level constant and has no entry in "+
				"benchPkgConsts: %s. A constant reaches a figure two ways and "+
				"the second is the quiet one: as a fixture's initialiser, where "+
				"benchFixtureBytes reads it through constStringExpr, and as a "+
				"table ELEMENT, where the element pin holds the NAME and "+
				"nothing holds the value", k, got)
			continue
		}
		if got != want {
			t.Errorf("%s: harvested %s, pinned %s — the constant's value "+
				"changed. If it is a document, a THROUGHPUT bar now divides by "+
				"a different size; if it is a label or a size in a table, a "+
				"legend entry moved: record it in docs/wrong.md and re-render",
				k, got, want)
		}
	}
	for k := range benchPkgConsts {
		if _, ok := h.pkgConsts[k]; !ok {
			t.Errorf("benchPkgConsts pins %s and bench/ declares no "+
				"package-level constant there; it was renamed or deleted", k)
		}
	}
	// AND EVERY TABLE VAR THAT CARRIES CONTENT IS IN ONE OF THE FOUR. This is
	// what turns the residual from a paragraph into a check. Before this loop
	// the disclosure named THREE uncovered vars and the harvest had SIX, and
	// two of the three it did not name were filed under a sentence about a pin
	// that holds the VAR rather than its BYTES.
	//
	// THE TRIGGER IS DERIVED, NOT JUDGED, and that is what keeps it off
	// correct code. A var carries content only if its initialiser mentions a
	// string at all, so the two canonical reuse-the-buffer declarations the
	// record lists as the eleventh and twelfth false positives —
	// `make([]byte, 0, 1024)` and `map[string]int{}` — are silent here, and so
	// is `var corpusCache sync.Map`, which has no initialiser and whose bytes
	// come from ../testdata at run time under a benchTableTouches pin.
	for k := range h.contentVars {
		if len(h.tables[k]) > 0 || len(h.tableRows[k]) > 0 ||
			len(h.tableOdd[k]) > 0 || h.fixtures[k] != "" {
			continue
		}
		if benchUnpinnedContentVars[k] != "" {
			continue
		}
		t.Errorf("%s can hold a corpus, its initialiser carries a string, and "+
			"NO content map pins what is in it: not benchCorpusTables, not "+
			"benchTableRows, not benchTableNonLiterals, not benchFixtureBytes. "+
			"Write it as one literal so benchFixtureBytes can pin its bytes, "+
			"or say in benchUnpinnedContentVars where they come from — a touch "+
			"pin naming the var holds it against an EXEMPTION and says nothing "+
			"about its bytes", k)
	}
	for k, why := range benchUnpinnedContentVars {
		if why == "" {
			t.Errorf("benchUnpinnedContentVars names %q with no reason; the "+
				"reason is where the bytes come from and why no pin reads "+
				"them", k)
		}
		if !h.contentVars[k] {
			t.Errorf("benchUnpinnedContentVars names %q and bench/ declares no "+
				"package-level table var there whose initialiser carries a "+
				"string; a stale entry reads as a judgement that was made", k)
		}
		if len(h.tables[k]) > 0 || len(h.tableRows[k]) > 0 ||
			len(h.tableOdd[k]) > 0 || h.fixtures[k] != "" {
			t.Errorf("benchUnpinnedContentVars says %q has no pinned content "+
				"and a content map pins some; one of the two is false", k)
		}
	}
}

// benchFixtureBytes pins the BYTES of every table var whose whole value is one
// string literal, by size and digest. See wholeDocumentLiteral for what these
// are and what editing one costs.
//
// Which figures each draws, checked against tools/benchchart/map.go and the
// SVGs README.md embeds:
//
//	smallFixture   BenchmarkSML{Unmarshal,Marshal} -> the `small` group on
//	mediumFixture  `medium`                           marshal-ratio.svg,
//	largeFixture   `large`                            marshal-throughput.svg,
//	                                                  unmarshal-ratio.svg and
//	                                                  unmarshal-throughput.svg
//	coldDoc        BenchmarkColdStartUnmarshal     -> the unmarshal pair
//	widgetFixture  BenchmarkWidgetGet              -> NOTHING: no row in
//	                                                  map.go names it, so it
//	                                                  is drawn on no figure
//
// `widgetFixture` is pinned anyway. "It is drawn nowhere today" is a fact
// about map.go, not about the fixture, and it is one `{"BenchmarkWidgetGet",
// …}` line away from being false.
var benchFixtureBytes = map[string]string{
	"coldstart_test.go:coldDoc":          "51 bytes sha256:28419df49189f469",
	"getpath_rows_test.go:widgetFixture": "506 bytes sha256:241839093c6613ad",
	"sml_fixtures.go:largeFixture":       "28123 bytes sha256:98cca4c5e6ac1a22",
	"sml_fixtures.go:mediumFixture":      "2329 bytes sha256:95b003571695c5ec",
	"sml_fixtures.go:smallFixture":       "189 bytes sha256:a46286b0100f6025",
}

// benchPkgConsts pins the VALUE of every package-level constant in bench/. See
// pinConstValue for the three forms and why a numeric constant is in here
// beside a string one.
//
// The C++ peer's tag is the first package-level constant in bench/. It is
// part of the checksum contract shared with the C++ implementation. Every
// other constant remains function-local. Both directions stay checked; this
// pin must disappear if the declaration disappears.
var benchPkgConsts = map[string]string{
	"cpp_peer_test.go:cppPeerTag": "0x1000 (spec 0 of its const block)",
}

// benchUnpinnedContentVars is the written-judgement route for a table var
// whose initialiser carries a string that no content map can read — a fixture
// built by a call, say, rather than declared. It is EMPTY on the tree, and it
// exists so that shape has a route that is a sentence a reviewer can refuse
// rather than a silence nobody sees.
//
// Held to bench/ in both directions like every other exemption here: an empty
// reason is red, a key naming no such var is red, and a key whose content some
// map DOES pin is red as a contradiction.
var benchUnpinnedContentVars = map[string]string{}

// THE TABLE ENTRIES THAT ARE IN NO DECLARATION AT ALL.
//
// benchCorpusTables and benchTableNonLiterals are both harvested from
// composite literals, which is where a table is DECLARED. A table can also be
// BUILT, at init time or inside a benchmark, and no walk over declarations
// reaches that. The key is "file.go:function" — or "file.go:var name" for a
// package-level var initialiser, and "file.go:(*T).method" for a method — and
// the value is every run-time position where a corpus table is written, or
// leaves this walk's sight.
//
// IT IS CALLED benchTableTouches AND NOT benchTableWrites BECAUSE OF WHAT IT
// HOLDS, AND THE ACCOUNTING HAS TO ADD UP TO WHAT IS IN IT. Of the 17 entries
// on the tree, THREE write a corpus table — `small_test.go:init`'s two index
// assignments and `corpusCache.Store` — ONE is `copy(p, r.src[r.off:])` into
// huge_test.go's io.Reader buffer, which is a write that names no corpus, and
// the other THIRTEEN are HAND-OFFS: `escape: gjson.GetBytes(widgetFixture, p)`,
// `call: corpusCache.Load(name)` and `return: hugeTargets` only READ.
// 3 + 1 + 13 = 17. Two documents used to give two different accountings of
// this and neither reached the entry count: docs/verification.md said "three
// writes and ten hand-offs" over 14 entries, and the sentence above dropped
// the `copy` a second time.
//
// AND IT WENT STALE AGAIN THE ROUND THE SEVENTEENTH ENTRY WAS ADDED. The
// *ast.ReturnStmt arm found `return: hugeTargets`, which took the map from
// 6 keys / 16 entries to 7 / 17, and three places still read `3 + 1 + 12 = 16`
// afterwards: this paragraph, the sentence above tableWritesIn, and
// docs/verification.md. The paragraph exists because two documents once gave
// two accountings and neither reached the entry count, and the entry that was
// added reintroduced exactly that — so the decomposition is re-derived from
// the map above whenever a line is added to it, not carried forward.
// Filing a hand-off under a message saying a corpus was "appended or
// assigned at run time" was a false statement in ten of the thirteen lines the
// map held when it was renamed, and a
// message that is false about the line it is attached to is a message nobody
// reads twice. What a `call:` or `escape:` entry says is narrower and still
// worth a pin: from here on, what happens to the table is decided inside a
// body this gate does not read — `reflect`, a generated decoder, a `sync.Map`
// method — so a corpus swapped there moves a bar with every declaration pin
// green.
//
// THE GATE WAS ALSO TOO BROAD, AND NINE ORDINARY CONSTRUCTS TURNED IT RED.
// Five of them were `holderType` deciding by exclusion, which made every
// package-level non-scalar var in `bench/` a corpus table — a
// `strings.Builder`, a `bytes.Buffer`, a `*os.File`, a `sync.WaitGroup` and an
// ordinary config struct each cost a pinned line before the package would
// build green. Three were the escape arm reporting a call that only reads:
// `fmt.Println(shapeNames)`, `b.Log(shapeNames)` and
// `strings.Join(shapeNames, ",")`. One was `dst = append(dst, shapeNames...)`,
// a builtin that reads its source. All nine are green now — see holderType,
// benchTableReadOnlyCalls and readOnlyBuiltins — and
// `sort.Strings(shapeNames)`, which sorts in place, is still red.
//
// FIVE MORE OF THE SAME KIND WERE FOUND THE ROUND AFTER, all on the builtin
// arm and all measured RC=1 before the fix beside them:
// `append(shapeNames[:0:0], shapeNames...)`, the canonical clone, which has
// cap 0 and always reallocates; `append(shapeNames[:n:n], shapeNames...)`;
// `append(shapeNames[1:], "x")`, which writes index `len(shapeNames)`;
// `copy(shapeNames[:0], src)` and `clear(shapeNames[:0])`, which write no
// element at all. Fourteen ordinary constructs, fourteen red gates. See
// appendCanWriteBelowLen and zeroLenSlice.
//
// WHAT COUNTS AS A WRITE IS DECIDED FROM THE DECLARATION, NOT THE SPELLING.
// The first version of this recognised three spellings — an `append(…)`
// right-hand side, a composite-literal right-hand side, or an index
// assignment — each rooted at a package-level var, and walked *ast.FuncDecl
// only. Five mutations, every one gofmt-clean, `cd bench && go vet` RC=0 and
// all four gates here RC=0 before this round; each is RED now, and the text
// each one produces is in the message:
//
//	small_test.go     overwrite(smallDocs) with
//	                  `func overwrite(m map[string]string) { m["config-2KB"] =
//	                  m["list-20KB"] }` — the table reached through a
//	                  PARAMETER; `config-2KB` silently becomes the 20 KB list
//	                  on three figures
//	shapes_test.go    `func init() { shapeNames = shapeNames[:11] }` — a
//	                  SliceExpr right-hand side; drops `canada` from four
//	                  benchmarks
//	small_test.go     `smallDocs = buildDocs()` — a plain CallExpr right-hand
//	                  side; all four small corpora become {"ok":true}
//	shapes_test.go    `var _ = func() bool { shapeNames = append(shapeNames,
//	                  "brandnew"); return true }()` — a write in a
//	                  package-level VAR INITIALISER, which is an *ast.GenDecl
//	small_test.go     `delete(smallDocs, "tiny-64B")` — delete, clear and copy
//	                  were invisible entirely
//
// and the one the record already claims as killed:
//
//	func init() { shapeNames = append(shapeNames, "brandnew") }
//
// A scalar target is still not reported — `sinkF = v`, the 40 benchmark
// sinks — because a scalar cannot hold a corpus. What is still invisible is a
// table whose declaration names no container type (`var shapeNames =
// mustLoad()`), and what any pinned expression EVALUATES to.
//
// NO LIVE ENTRY HERE IS A MUTATION TEST. `bench/small_test.go`'s `init`
// puts a ~2 KB config document and a ~20 KB list into `smallDocs` under the
// keys "config-2KB" and "list-20KB", so `small_test.go:smallDocs` has four
// corpora and its pin above names the two that are written in the map literal.
// Both are legend entries on `parse-ratio.svg`, `parse-throughput.svg` and
// `validate-throughput.svg`; they survive only because `BenchmarkSmall`'s own
// table names all four, which is luck and not a gate. The second entry is
// `copy(p, r.src[r.off:])` in `huge_test.go`'s repeatReader, where `p` is the
// io.Reader buffer and names no corpus: it is pinned rather than filtered, for
// the same reason the fragment tiers pin their noise. The rest are the
// documents `BenchmarkWidgetGet` and `BenchmarkColdStartUnmarshal` hand to a
// library, and `corpus.go:loadCorpus`'s two `corpusCache` calls.
//
// TWO OF THEM ARE HERE BECAUSE A TABLE REACHED THROUGH AN INDEX IS REACHED.
// The escape arm read a bare identifier, a re-slice, a field selection and a
// type assertion, and the record said closing the INDEX argument "is every
// ordinary decode call in bench/ and would be noise at the volume of the
// suite". Measured on the tree, with the arm closed: EXACTLY TWO entries in
// the whole directory —
//
//	small_test.go:BenchmarkSmall             escape: []byte(smallDocs[name])
//	getpath_rows_test.go:BenchmarkWidgetGet  escape: d.Path(widgetPaths[i % 3])
//
// — because `data := []byte(smallDocs[name])` is the only decode call in
// `bench/` that indexes a package-level table in the argument itself; every
// other one takes a fixture var by name, which was already reported, or a
// local built before the loop, which is not a table. Two pins, and the sixth
// key here is one of them.
// benchNonCorpusVars are the package-level container vars in `bench/` that
// hold NO CORPUS, with the reason, keyed by the same `file.go:name` the pins
// below use. A var listed here is in neither `pkgTables` nor `pkgHolderVars`,
// so no write rooted at it and no write through a field of its type is
// reported.
//
// THE KILL THAT KEPT THE GENERATED easyjson DECODERS OUT WAS ONE ORDINARY
// `var` FROM COMING BACK. writesThrough's field arm asks `sc.holderVars[…]` —
// "is any package-level var declared with this struct type" — and the sentence
// behind it is "a corpus a figure reads has to be reachable from package
// scope". That is not a property of the TYPE. It is a property of whether
// anyone declared a var of it, and the declaration this repository's own
// tenet 1 asks for is exactly that: reuse a decode target across iterations
// rather than allocating one per operation. Measured, gofmt-clean, `cd bench
// && go vet` RC=0:
//
//	var probeSearch ejSearch     RC=1, five findings in
//	                             bench/easyjson_types_easyjson.go, which is
//	                             `easyjson -all` OUTPUT:
//	                               append:    out.Statuses = append(out.Statuses, v1)
//	                               assign:    out.Statuses = (out.Statuses)[:0]
//	                               assign:    out.Statuses = make([]ejStatus, 0, 0)
//	                               assign:    out.Statuses = nil
//	                               composite: out.Statuses = []ejStatus{}
//
// All four decode targets declared — `ejUser`, `ejStatus`, `ejSearch`,
// `ejCanada` — is TEN findings over two generated functions. The only green
// route was pinning ten lines of generated code, to be re-pinned on every
// `go:generate`.
//
// AND TWO MORE THAT NOTHING COULD EXEMPT AT ALL, both of them the
// reuse-the-buffer shape the tenets mandate:
//
//	var probeScratch = make([]byte, 0, 1024)   RC=1: "append:" and "assign:"
//	var probeCounts  = map[string]int{}        RC=1: "incdec: probeCounts[k]++"
//
// `holderType` answers from the syntactic container, and there is no
// `benchExternalNonTableTypes` for a bare `[]byte` or a bare `map[string]int`
// because neither is a NAMED type. `map[string]int` also runs straight over
// the stated discriminator — "a scalar cannot hold a corpus" — since the value
// type there IS a scalar and the map is a table anyway.
//
// A MECHANICAL DISCRIMINATOR WAS TRIED AND IS A HOLE. "An empty initialiser is
// a scratch var" makes `var newCorpus = map[string]string{}` with
// `func init() { newCorpus["brandnew"] = doc }` green, and that is verbatim the
// `small_test.go:init` shape — a legend entry and a bar group added to four
// published figures. `map[string]int` cannot be excluded by its value type
// either: a `map[string]int` of sizes driven through `b.Run(name, …)` is a
// corpus table whose keys are the X axis.
//
// So the judgement is a judgement, and what this map adds is that it has to be
// WRITTEN, per declaration, and is checked BOTH WAYS: a key naming a var
// bench/ does not declare as a container is red, and an empty reason is red.
// WHAT IT COSTS, STATED: an exempted var is invisible to this gate entirely —
// if a corpus is later built in one, no write to it is reported. That is the
// same trade `benchExternalNonTableTypes` makes for a named type, one scope in.
//
// `bench/` needs none today, and this says so out loud rather than by silence.
var benchNonCorpusVars = map[string]string{}

var benchTableTouches = map[string][]string{
	"coldstart_test.go:BenchmarkColdStartUnmarshal": {"escape: l.f(coldDoc, v)"},
	"corpus.go:loadCorpus":                          {"call: corpusCache.Load(name)", "call: corpusCache.Store(name, data)"},
	"cpp_peer_test.go:cppPeerNames":                 {"return: shapeNames"},
	"getpath_rows_test.go:BenchmarkWidgetGet": {
		"escape: d.Path(widgetPaths[i % 3])",
		"escape: gjson.GetBytes(widgetFixture, p)",
		"escape: gjson.GetBytes(widgetFixture, widgetPaths[i % 3])",
		"escape: jsonparser.Get(widgetFixture, keys[i % 3]...)",
		"escape: ours.GetMany(widgetFixture, many...)",
		"escape: ours.GetPath(widgetFixture, p)",
		"escape: ours.GetPath(widgetFixture, widgetPaths[i % 3])",
		"escape: ours.Parse(widgetFixture)",
		"escape: p.ParseBytes(widgetFixture)",
	},
	"huge_test.go:(*repeatReader).Read": {"copy: copy(p, r.src[r.off:])"},
	// `targets()` hands the package-level `hugeTargets` slice itself to every
	// caller when `-huge-target` is unset — the filtered branch builds a local
	// and returns that instead. Found by the *ast.ReturnStmt arm, which was
	// added beside the send: `rows := probeGet(); rows[0] = "brandnew"` was
	// silent in both halves.
	"huge_test.go:targets":         {"return: hugeTargets"},
	"small_test.go:BenchmarkSmall": {"escape: []byte(smallDocs[name])"},
	"small_test.go:init":           {"index: smallDocs[\"config-2KB\"] = cfg", "index: smallDocs[\"list-20KB\"] = list"},
}

// THE ROWS OF EVERY TABLE, STRINGS IN SOURCE ORDER.
//
// benchCorpusTables holds each table's strings sorted and deduped across the
// WHOLE table, which pins the SET of names and nothing about which name sits
// beside which. `tableLits` finds a row's label — the first string among its
// positional elements — and pairs the row's PAYLOADS with it, and that closed
// the label-over-function swap; every other string in the row still went to
// the set unprefixed. Two live tables where that is a swap nobody can see,
// both GREEN through every gate here before this round, gofmt-clean and
// `cd bench && go test ./...` RC=0:
//
//	editing_rows_test.go:23-24  `path` and `spath` exchanged between the
//	    `shallow` and `deep` rows of BenchmarkSetPathRow. The shallow/ours and
//	    shallow/sjson bars then measure the DEEP edit and the deep bars the
//	    shallow one; the benchmark's own cross-check passes either way, because
//	    it gives both libraries the same path.
//	getpath_rows_test.go:83-87  `keys` rows 2 and 3 replaced by row 1, so
//	    `jsonparser` is measured on `widget.window.name` three times while ours
//	    and gjson cycle three paths. The set is unchanged because `segs` at
//	    :98-102 is in the same FUNCTION, and therefore under the same key, and
//	    still holds the missing strings.
//
// AND A KEYED ROW WAS IN NO ENTRY AT ALL. `*ast.KeyValueExpr` elements were
// skipped, so a row written with FIELD NAMES rather than positions produced
// nothing — `bench/coldstart_test.go:23-29`'s `[]reflect.StructField{{Name:
// "F1", Type: reflect.TypeOf(""), Tag: `+"`json:\"f1\"`"+`}, …}`. Exchanging
// `Type:` between the `F1` and `F2` rows is GATE=0: benchTableNonLiterals
// sorts and dedupes `Name:`/`Type:`/`Tag:` across the whole table so the set
// is unchanged, and there was no row to change. That is the
// `editing_rows_test.go` swap this map exists to catch, written with field
// names instead of positions, over the five struct fields every coldstart bar
// decodes into. A keyed row is rendered as its `field: value` pairs in source
// order; a MAP literal is left alone, because there the key is the LABEL and
// benchTableNonLiterals already pins `key: value` together.
//
// The key is the same "file.go:name" the other two maps use; the value is one
// entry per composite-literal row holding two or more elements that carry a
// name — a positional string literal, or a keyed field — numbered in source
// order so a REORDERING is a diff too and two identical rows are two entries
// rather than one. A row with a single string is its own label and is already
// pinned in benchCorpusTables.
//
// THE COST OF THE ROW INDEX, STATED: reordering `BenchmarkSetPathRow`'s two
// rows wholesale is RED although the mapper sorts corpora and no bar moves.
// That is accepted. The index is what makes two IDENTICAL rows two entries
// instead of one deduped entry — `getpath_rows_test.go`'s nine `keys` rows are
// three distinct paths repeated three times — and dropping it to make a
// wholesale reorder green would put that back. A reorder is a one-line
// re-pin; a row copied over another is a figure that lies.
var benchTableRows = map[string][]string{
	"coldstart_test.go:coldType":                   {"row 00: Name: \"F0\" | Type: reflect.TypeOf(int(0)) | Tag: reflect.StructTag(fmt.Sprintf(`json:\"f0\" x:\"%d\"`, i))", "row 01: Name: \"F1\" | Type: reflect.TypeOf(\"\") | Tag: `json:\"f1\"`", "row 02: Name: \"F2\" | Type: reflect.TypeOf(float64(0)) | Tag: `json:\"f2\"`", "row 03: Name: \"F3\" | Type: reflect.TypeOf(false) | Tag: `json:\"f3\"`", "row 04: Name: \"F4\" | Type: reflect.TypeOf([]int(nil)) | Tag: `json:\"f4\"`"},
	"corpus.go:corpus":                             {"row 00: twitter | citm | canada"},
	"cpp_peer_test.go:BenchmarkCPPPeer":            {"row 00: parse | walk | consume | lookup"},
	"cpp_peer_test.go:TestCPPPeerFixture":          {"row 00: {\"s\":\"a\\u0000\\u65e5\\n\",\"a\":[null,true,false,1,-0,1.25,9007199254740993],\"obj\":{\"x\":[]}} | {\"duplicate\":1,\"duplicate\":2} | [] | {} | \"abcdefghijk\" | 1.5", "row 01: {\"a\": | 1 2 | 1e1000"},
	"cpp_peer_test.go:TestCPPPeerLookupReference":  {"row 00: simple | {\"search_metadata\":{\"count\":7}}", "row 01: negative_zero | {\"search_metadata\":{\"count\":-0}}", "row 02: int64_min | {\"search_metadata\":{\"count\":-9223372036854775808}}", "row 03: int64_max | {\"search_metadata\":{\"count\":9223372036854775807}}", "row 04: unrelated_fields | {\n\t\t\t\"other\":{\"search_metadata\":{\"count\":111}}, \"Search_Metadata\":null,\n\t\t\t\"escaped\\\\key\":\"\\\\\", \"search_metadata\":{\n\t\t\t\t\"COUNT\":222, \"other\":[null,true,{\"count\":333}], \"escaped\\\\key\":\"\\\\\",\n\t\t\t\t\"count\":-7, \"after\":{}, \"after\":[], \"coUnt\":444\n\t\t\t}, \"after\":[1.25,false,\"\\\\\"], \"after\":{}\n\t\t} ", "row 05: duplicate_root | {\"search_metadata\":{\"count\":1},\"search_metadata\":{\"count\":2}}", "row 06: duplicate_count | {\"search_metadata\":{\"count\":1,\"count\":2}}", "row 07: escaped_root | {\"\\u0073earch_metadata\":{\"count\":1}}", "row 08: escaped_count | {\"search_metadata\":{\"co\\u0075nt\":1}}", "row 09: escaped_root_after_other | {\"other\":0,\"\\u0073earch_metadata\":{\"count\":1}}", "row 10: escaped_count_after_other | {\"search_metadata\":{\"other\":0,\"co\\u0075nt\":1}}", "row 11: root_case_only | {\"Search_Metadata\":{\"count\":1}}", "row 12: count_case_only | {\"search_metadata\":{\"COUNT\":1}}", "row 13: missing_root | {}", "row 14: missing_count | {\"search_metadata\":{}}", "row 15: root_array | []", "row 16: metadata_null | {\"search_metadata\":null}", "row 17: count_null | {\"search_metadata\":{\"count\":null}}", "row 18: count_bool | {\"search_metadata\":{\"count\":true}}", "row 19: count_string | {\"search_metadata\":{\"count\":\"1\"}}", "row 20: count_fraction | {\"search_metadata\":{\"count\":1.5}}", "row 21: count_decimal_integer | {\"search_metadata\":{\"count\":1.0}}", "row 22: count_exponent | {\"search_metadata\":{\"count\":1e0}}", "row 23: count_overflow | {\"search_metadata\":{\"count\":9223372036854775808}}", "row 24: count_underflow | {\"search_metadata\":{\"count\":-9223372036854775809}}", "row 25: empty | ", "row 26: truncated | {\"search_metadata\":{\"count\":1}", "row 27: trailing_value | {\"search_metadata\":{\"count\":1}} null", "row 28: trailing_garbage | {\"search_metadata\":{\"count\":1}} x", "row 29: root_trailing_comma | {\"search_metadata\":{\"count\":1},}", "row 30: inner_trailing_comma | {\"search_metadata\":{\"count\":1,}}", "row 31: malformed_before_target | {\"other\":[1,],\"search_metadata\":{\"count\":1}}", "row 32: malformed_after_target | {\"search_metadata\":{\"count\":1},\"other\":[1,]}", "row 33: malformed_inner_after_target | {\"search_metadata\":{\"count\":1,\"other\":[1,]}}"},
	"cpp_peer_test.go:cppPeerLookupReference":      {"row 00: search_metadata | count"},
	"editing_rows_test.go:BenchmarkSetPathRow":     {"row 00: shallow | search_metadata.count | search_metadata.count", "row 01: deep | statuses.50.user.screen_name | statuses.50.user.screen_name | replaced_name"},
	"fair_marshal_test.go:TestEncodersAgree":       {"row 00: S: `a<b>c&d \"quoted\" \\slash` | N: 1e21 | U: \"café \u2028line\"", "row 01: ours | goccy | sonic | sonic-std"},
	"fair_test.go:BenchmarkAccessShape":            {"row 00: items | nested | x"},
	"fairer_test.go:TestGjsonValidates":            {"row 00: {\"a\":1,} | {\"a\":} | {\"a\" 1} | {\"a\":01} | {\"a\":\"\\q\"} | {\"a\":1"},
	"getpath_rows_test.go:BenchmarkWidgetGet":      {"row 00: widget | window | name", "row 01: widget | image | hOffset", "row 02: widget | text | onMouseUp", "row 03: widget | window | name", "row 04: widget | image | hOffset", "row 05: widget | text | onMouseUp", "row 06: widget | window | name", "row 07: widget | image | hOffset", "row 08: widget | text | onMouseUp"},
	"getpath_rows_test.go:widgetPaths":             {"row 00: widget.window.name | widget.image.hOffset | widget.text.onMouseUp"},
	"huge_test.go:repeat":                          {"row 00: src: src | left: n"},
	"huge_test.go:watchHeap":                       {"row 00: stop: make(chan struct{}) | done: make(chan struct{})"},
	"maps_test.go:BenchmarkMarshalMap":             {"row 00: ID: int64(i) | Name: k | N: float64(i) * 1.5 | OK: i % 2 == 0", "row 01: EscapeHTML: true | ValidateStrings: true"},
	"maps_test.go:BenchmarkMarshalMapAllocs":       {"row 00: ID: int64(i) | Name: k | N: float64(i) * 1.5 | OK: i % 2 == 0"},
	"marshal_test.go:BenchmarkMarshalStruct":       {"row 00: SortMapKeys: true | EscapeHTML: true", "row 01: SortMapKeys: true | ValidateStrings: true", "row 02: SortMapKeys: true | EscapeHTML: true | ValidateStrings: true"},
	"shapes_test.go:shapeNames":                    {"row 00: numbers | github_events | apache_builds | gsoc-2018 | instruments | update-center | mesh | mesh.pretty | marine_ik | twitter | citm | canada"},
	"small_test.go:BenchmarkSmall":                 {"row 00: tiny-64B | small-200B | config-2KB | list-20KB"},
	"sorted_test.go:BenchmarkMarshalDecoded":       {"row 00: EscapeHTML: true | ValidateStrings: true"},
	"stream_test.go:BenchmarkStreamEncode":         {"row 00: ID: i | Name: \"record-\" + strconv.Itoa(i) | Tags: []string{\"alpha\", \"beta\", \"gamma\"} | Score: float64(i) * 1.5", "row 01: alpha | beta | gamma"},
	"stream_test.go:ndjson":                        {"row 00: ID: i | Name: \"record-\" + strconv.Itoa(i) | Tags: []string{\"alpha\", \"beta\", \"gamma\"} | Score: float64(i) * 1.5", "row 01: alpha | beta | gamma"},
	"streamlong_test.go:BenchmarkStreamDecodeLong": {"row 00: ID: i | Body: strings.Repeat(\"abcdefgh\", n / 8)"},
}

// benchTouchWriteKinds and benchTouchHandOffKinds are EVERY prefix
// tableWritesIn emits, split by what the prefix CLAIMS. The failure message
// below is built from them rather than restating them, and the harvest is
// checked against them, because the message that enumerated the taxonomy by
// hand went stale the moment the walk grew an arm: it listed
// `index:`/`assign:`/`append:` and the walk had emitted `incdec:` since the
// round that added the *ast.IncDecStmt arm — `probeCounts["k"]++` is one, and
// the record's twelfth false positive is exactly that entry. A maintainer
// reading a message that does not name the prefix in front of them has to go
// and find the arm.
//
// A WRITE prefix says an element a figure reads may have changed. A HAND-OFF
// prefix says only that the table left this walk's sight — see the paragraph
// above benchTableTouches for why the two may not be filed under one sentence.
//
// `delete:`, `clear:` and `copy:` are spelled from `id.Name`, so they are the
// three keys of builtinWriters and are listed here as the same three names.
var (
	benchTouchWriteKinds = []string{
		"append", "assign", "clear", "composite", "copy", "delete",
		"incdec", "index", "inplace",
	}
	benchTouchHandOffKinds = []string{"call", "escape", "return", "send"}
)

// touchKind returns the prefix of one benchTableTouches entry — the text
// before the first ": " — or "" when the entry carries none.
func touchKind(entry string) string {
	i := strings.Index(entry, ": ")
	if i <= 0 {
		return ""
	}
	return entry[:i]
}

func TestEveryTableTouchInBenchIsPinned(t *testing.T) {
	h := harvestBench(t)
	// THE TAXONOMY THE MESSAGE PRINTS IS THE TAXONOMY THE WALK PRODUCES, and
	// nothing held the two together. Every prefix harvested from bench/ has to
	// be one of the names the message enumerates; an arm that emits a prefix
	// no list holds is a message that describes a walk other than this one.
	kinds := map[string]bool{}
	for _, k := range benchTouchWriteKinds {
		kinds[k] = true
	}
	for _, k := range benchTouchHandOffKinds {
		kinds[k] = true
	}
	for name := range builtinWriters {
		if !kinds[name] {
			t.Errorf("builtinWriters holds %q and neither benchTouchWriteKinds "+
				"nor benchTouchHandOffKinds names it. tableWritesIn spells that "+
				"entry `%s: …` from the builtin's own name, so the failure "+
				"message below would print a taxonomy the walk contradicts",
				name, name)
		}
	}
	for k, got := range h.tableTouches {
		for _, entry := range got {
			kind := touchKind(entry)
			if kind == "" {
				t.Errorf("%s harvested %q with no `kind: ` prefix; every entry "+
					"in benchTableTouches carries one, and it is what says "+
					"whether the line is a WRITE or a HAND-OFF", k, entry)
				continue
			}
			if !kinds[kind] {
				t.Errorf("%s harvested %q and neither benchTouchWriteKinds nor "+
					"benchTouchHandOffKinds names %q. The failure message below "+
					"is built from those two lists, so a prefix in neither is a "+
					"maintainer told to look for an arm the message does not "+
					"mention — which is how `incdec:` went unnamed for a round",
					k, entry, kind)
			}
		}
	}
	writeKinds := "`" + strings.Join(benchTouchWriteKinds, ":`/`") + ":`"
	handOffKinds := "`" + strings.Join(benchTouchHandOffKinds, ":`/`") + ":`"
	for k, got := range h.tableTouches {
		want, ok := benchTableTouches[k]
		if !ok {
			t.Errorf("%s writes a package-level corpus table, or hands one to "+
				"a body this walk does not read, and has no entry in "+
				"benchTableTouches: %q. A %s entry "+
				"is a WRITE — a corpus built at run time is a legend entry on "+
				"a published figure that no declaration walk can see. A "+
				"%s entry is a HAND-OFF and not a claim that "+
				"anything was written: it says that from there on, what "+
				"happens to the table is decided somewhere this gate cannot "+
				"look", k, got, writeKinds, handOffKinds)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q — a run-time write or "+
				"hand-off was added or removed", k, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q — a run-time write or "+
					"hand-off changed. If it moves a corpus it adds, renames "+
					"or splits a legend entry on a published figure: record it "+
					"in docs/wrong.md and re-render", k, got, want)
				break
			}
		}
	}
	for k := range benchTableTouches {
		if _, ok := h.tableTouches[k]; !ok {
			t.Errorf("benchTableTouches pins %s and the harvest found nothing "+
				"there; it was renamed, deleted, or moved into a declaration", k)
		}
	}
	// THE PER-VAR EXEMPTION IS HELD TO bench/ IN THE DIRECTION THAT CAN GO
	// STALE, exactly as benchExternalNonTableTypes is. A key naming a var
	// bench/ does not declare — or declares as something that could never hold
	// a corpus — is a pin nothing reaches, and the next reader takes it for a
	// judgement that was made.
	if len(h.tableVars) == 0 {
		t.Error("no package-level var that can hold a corpus was harvested " +
			"from bench/; pkgTables is built from the same answer, so this " +
			"gate would have nothing to watch and must not pass vacuously")
	}
	for k, why := range benchNonCorpusVars {
		if why == "" {
			t.Errorf("benchNonCorpusVars exempts %q with no reason; an "+
				"exemption without one is a place for a rename to hide", k)
		}
		if !h.tableVars[k] {
			t.Errorf("benchNonCorpusVars exempts %q and bench/ declares no "+
				"package-level var there that can hold a corpus; a stale "+
				"exemption is a hole in this gate, and it hides every write "+
				"rooted at the name it still spells", k)
		}
		// THE TWO HALVES MAY NOT CONTRADICT EACH OTHER, and both of them are
		// in this file. A var whose CONTENTS are pinned as a corpus table is
		// one whose strings are legend entries on a published figure, and
		// "this var holds no corpus" is then a false sentence that would make
		// `func init() { shapeNames[0] = "brandnew" }` green in one line.
		//
		// THE THIRD CONTENT MAP WAS NOT READ, AND IT IS WHERE AN INTEGER
		// CORPUS LIVES. The check asked `h.tables` and `h.tableRows` — the two
		// maps of STRING elements — and `h.tableOdd`/`benchTableNonLiterals`
		// (44 keys) holds every element that is not a literal, which is what a
		// size sweep is made of. NINE of the sixteen harvested table vars are
		// in neither of the two, and they are not one group:
		//
		//	coldstart_test.go:coldDoc                    held: a dead touch pin
		//	corpus.go:corpusCache                        held: a dead touch pin
		//	getpath_rows_test.go:widgetFixture           held: a dead touch pin
		//	scale_gen.go:scaleSizes                      odd, 6 elements
		//	selectivity_test.go:depths                   odd, 4
		//	selectivity_test.go:selWidths                odd, 4
		//	sml_fixtures.go:{small,medium,large}Fixture  no content map at all
		//
		// The first three are already held, and by something other than their
		// contents: each is named in a `benchTableTouches` pin, so exempting
		// one takes it out of `pkgTables`, the harvest under that key comes
		// back short or empty, and the pin goes dead — measured RC=1 on all
		// three at once. The next three are what this line closes. The last
		// three are the residual below.
		//
		// Measured, green twice through every gate here before this line:
		//
		//	var benchNonCorpusVars = map[string]string{
		//	    "scale_gen.go:scaleSizes":      "a sweep of byte counts, not a corpus",
		//	    "sml_fixtures.go:largeFixture": "a payload, not a corpus table",
		//	}
		//
		// with `func init() { largeFixture = []byte(`{"ok":true}`); scaleSizes[5] = 1 << 10 }`
		// in bench/. Every `large` bar on the SML figures then measures a
		// 12-byte document and the 512 MB point of the scale sweep becomes
		// 1 KB. Reading tableOdd here closes the three integer tables.
		//
		// THE RESIDUAL WAS FIVE, NOT THREE, AND IT IS CLOSED NOW. The list
		// above files `coldDoc` and `widgetFixture` under "held: a dead touch
		// pin", and a touch pin holds the VAR against an EXEMPTION — exempt it
		// and the pin goes dead — while saying nothing whatever about its
		// BYTES. Editing the literal in place needs no exemption at all:
		// `largeFixture` 28 123 bytes to 41 and `coldDoc` to `{}` were each
		// gofmt-clean, `cd bench && go vet` RC=0, bench tests RC=0 and RC=0
		// through every gate here THREE TIMES.
		//
		// The asymmetry that made three look like the whole of it was
		// undisclosed too: `smallDocs`'s two documents ARE pinned
		// byte-for-byte, because they are map-literal VALUES and the element
		// harvest reads them; the five `[]byte(`…`)` fixtures have no elements
		// to read.
		//
		// benchFixtureBytes is the fourth content map and pins all five by
		// size and digest, and the coverage loop beside it makes "in no
		// content map" a red result rather than a paragraph. The list above is
		// left as it was written: it is what was true when it was written.
		if len(h.tables[k]) > 0 || len(h.tableRows[k]) > 0 || len(h.tableOdd[k]) > 0 ||
			h.fixtures[k] != "" {
			t.Errorf("benchNonCorpusVars exempts %q and benchCorpusTables, "+
				"benchTableRows, benchTableNonLiterals or benchFixtureBytes "+
				"pins the same var's contents as a corpus table; one says no "+
				"figure reads it and the other pins its elements as legend "+
				"entries, as the X axis, or its whole bytes as a document", k)
		}
	}
	// AN ALLOWLIST NOTHING CHECKS IS THE SILENT-SKIP SHAPE THIS FILE EXISTS TO
	// REMOVE — benchLibraryRoots was exactly that. Both maps that NARROW this
	// gate are held to bench/ in the direction that can go stale, AND the
	// external-type pair is held in the direction that matters: a `pkg.Type`
	// bench/ names and neither map classifies is red, exactly as an unclassified
	// IMPORT is. That direction was missing entirely, and `atomic.Value` walked
	// through the gap.
	if len(h.extTypes) == 0 {
		t.Error("no `pkg.Type` harvested from bench/ in a type position; this " +
			"half of the gate has nothing to read and must not pass vacuously")
	}
	for k := range h.extTypes {
		_, isTable := benchExternalTableTypes[k]
		_, isNot := benchExternalNonTableTypes[k]
		switch {
		case isTable && isNot:
			t.Errorf("external type %q is in BOTH benchExternalTableTypes and "+
				"benchExternalNonTableTypes; one says a write rooted at it can "+
				"reach a corpus and the other says it cannot", k)
		case !isTable && !isNot:
			t.Errorf("bench/ names the external type %q and neither "+
				"benchExternalTableTypes nor benchExternalNonTableTypes "+
				"classifies it. holderType answers FALSE for an unclassified "+
				"external type, so every write rooted at a value of it is "+
				"invisible here — which is what `var probeAV atomic.Value` "+
				"with `probeAV.Store([]byte(…))` in an `init` was", k)
		}
	}
	for k, why := range benchExternalTableTypes {
		if why == "" {
			t.Errorf("benchExternalTableTypes pins %q with no reason; the "+
				"reason is what the next reader checks", k)
		}
		if !h.extTypes[k] {
			t.Errorf("benchExternalTableTypes pins %q and bench/ names no such "+
				"type; a dead pin makes holderType look wider than it is", k)
		}
	}
	for k, why := range benchExternalNonTableTypes {
		if why == "" {
			t.Errorf("benchExternalNonTableTypes exempts %q with no reason; an "+
				"exemption without one is a place for a rename to hide", k)
		}
		if !h.extTypes[k] {
			t.Errorf("benchExternalNonTableTypes exempts %q and bench/ names no "+
				"such type; a stale exemption is a hole in this gate", k)
		}
	}
	// THE EXEMPTION KEYS ARE CHECKED AS KEYS NOW, NOT ONLY AS IMPORTS. This
	// read the ROOT and nothing else — a non-empty reason and an import bench/
	// has — so `"fmt.Sscanf"` passed it, and `fmt`'s scan family is the one
	// family in that package that FILLS its arguments in. Nothing here can
	// resolve a chain to a real function without loading the package it names,
	// and that means building bench/; what is checkable is the shape of the
	// key and the name of the callee, and both are checked. It also indexed on
	// the first '.' without asking whether there was one, so a dotless key
	// panicked the gate instead of failing it.
	usedResult := map[string]bool{}
	for chain, why := range benchTableReadOnlyCalls {
		if why == "" {
			t.Errorf("benchTableReadOnlyCalls exempts %q with no reason; an "+
				"exemption without one is a place for a rename to hide", chain)
		}
		dot := strings.IndexByte(chain, '.')
		if dot <= 0 || dot == len(chain)-1 || strings.Contains(chain[dot+1:], ".") {
			t.Errorf("benchTableReadOnlyCalls key %q is not `pkg.Func`; "+
				"readOnlyCall builds a two-segment chain and nothing else, so "+
				"a key of any other shape can never match and is an exemption "+
				"nothing reaches", chain)
			continue
		}
		root, fn := chain[:dot], chain[dot+1:]
		usedResult[fn] = true
		if readOnlyCallDenied[fn] {
			t.Errorf("benchTableReadOnlyCalls exempts %q, and %q names a "+
				"callee that WRITES THROUGH an argument wherever it is spelled "+
				"from. An exemption here removes the `escape:` finding for a "+
				"table passed by name, which is the whole of what stands "+
				"between a corpus and a body this gate cannot read", chain, fn)
			continue // one cause, one message: see readOnlyCallBothDenied
		}
		if readOnlyCallAliases[fn] {
			t.Errorf("benchTableReadOnlyCalls exempts %q, and %q names a "+
				"callee whose RESULT IS A VIEW OF AN ARGUMENT. It writes "+
				"nothing, which is why no denylist of writers catches it, and "+
				"the `escape:` finding this exemption removes is the whole of "+
				"what reports the hand-off: "+
				"`reflect.ValueOf(shapeNames).Index(0).SetString(\"brandnew\")` "+
				"renames a legend entry on both validate figures", chain, fn)
			continue
		}
		if _, ok := readOnlyCallResults[fn]; !ok {
			t.Errorf("benchTableReadOnlyCalls exempts %q and readOnlyCallResults "+
				"says nothing about what %q RETURNS. An exemption is not the "+
				"claim that the callee does not write — `reflect.ValueOf` "+
				"writes nothing and hands back a handle that does — it is the "+
				"claim that the RESULT shares no memory with the argument, and "+
				"that claim has to be written before the `escape:` finding is "+
				"removed", chain, fn)
		}
		if root == "testing" {
			continue // a receiver type, not an import identifier
		}
		if _, ok := h.imports[root]; !ok {
			t.Errorf("benchTableReadOnlyCalls exempts %q and bench/ imports no "+
				"%q; a stale exemption is a hole in this gate", chain, root)
		}
	}
	// THE INVERTED GUARD IS HELD BOTH WAYS TOO. A result nothing exempts is a
	// dead pin, and a name that is both "returns nothing that aliases" and
	// "returns a view of an argument" is a contradiction one of the two maps
	// has to lose.
	for fn, what := range readOnlyCallResults {
		if what == "" {
			t.Errorf("readOnlyCallResults pins %q with no result; the whole "+
				"content of this map is WHAT THE CALL RETURNS and why that "+
				"shares nothing with the argument", fn)
		}
		if !usedResult[fn] {
			t.Errorf("readOnlyCallResults pins %q and no benchTableReadOnlyCalls "+
				"key names that callee; a dead pin makes the exemption route "+
				"look narrower than it is", fn)
		}
		if readOnlyCallDenied[fn] {
			t.Errorf("%q is in readOnlyCallResults and in readOnlyCallDenied; "+
				"one says the result shares nothing with the argument and the "+
				"other says the callee writes through it", fn)
		}
		if readOnlyCallAliases[fn] {
			t.Errorf("%q is in readOnlyCallResults and in readOnlyCallAliases; "+
				"one says the result shares nothing with the argument and the "+
				"other says the result IS a view of it", fn)
		}
	}
	// THE TWO DENYLISTS WERE CHECKED AGAINST THE RESULT MAP AND NEVER AGAINST
	// EACH OTHER. `"Slice"` is in both — `sort.Slice` sorts through its
	// argument and `unsafe.Slice` returns a view of one — and that is not the
	// contradiction the pairs above are, because both maps REFUSE and they are
	// keyed by a bare name two packages can share. What it is, is one cause
	// producing two error messages, and an overlap nobody wrote down. An
	// overlap has to be named and explained, exactly as every other pin here
	// does, and both directions are checked so the note cannot outlive the
	// entry.
	for fn := range readOnlyCallAliases {
		if !readOnlyCallDenied[fn] {
			continue
		}
		if readOnlyCallBothDenied[fn] == "" {
			t.Errorf("%q is in readOnlyCallAliases and in readOnlyCallDenied "+
				"and readOnlyCallBothDenied does not say why. Both refuse, so "+
				"there is no hole — but one exemption then produces two "+
				"messages for one cause, and the next reader has to work out "+
				"which two functions share the name", fn)
		}
	}
	for fn, why := range readOnlyCallBothDenied {
		if why == "" {
			t.Errorf("readOnlyCallBothDenied names %q with no reason; the "+
				"reason is the two functions that share the spelling", fn)
		}
		if !readOnlyCallAliases[fn] || !readOnlyCallDenied[fn] {
			t.Errorf("readOnlyCallBothDenied names %q and it is not in both "+
				"readOnlyCallAliases and readOnlyCallDenied; a note about an "+
				"overlap that no longer exists reads as a judgement that was "+
				"made", fn)
		}
	}
	// readOnlyBuiltins IS THE OTHER NARROWING MAP AND NOTHING CHECKED IT AT
	// ALL. It is read at a bare-`Ident` callee, so one bench-local name in it
	// silences `escape: probeHelper(shapeNames)` at RC=0 — measured. The
	// property every name here has is that the LANGUAGE declares it.
	if len(readOnlyBuiltins) == 0 {
		t.Error("readOnlyBuiltins is empty; the exemption it grants is read on " +
			"every bare-Ident callee and this guard must not pass vacuously")
	}
	for name := range readOnlyBuiltins {
		if !goPredeclaredFuncs[name] {
			t.Errorf("readOnlyBuiltins exempts %q and Go predeclares no such "+
				"function. The map is read at a bare-`Ident` callee, which is "+
				"every bench-local func and every conversion to a bench-local "+
				"named type, so a name that is not a builtin turns the whole "+
				"`escape:` arm off for one callee with no pin anywhere", name)
		}
		// THE REFUSAL IS RIGHT AND THE REASON IT USED TO GIVE WAS NOT.
		// It said "this exemption is checked first, so the arm that reports
		// `copy(smallDocs, …)` would be switched off from here". Measured:
		// moving `"copy"` into readOnlyBuiltins leaves `copy: copy(shapeNames,
		// …)` STILL REPORTED, RED twice. tableWritesIn puts
		// `delete || clear || copy` at the TOP of its bare-Ident switch and
		// `case readOnlyBuiltins[id.Name]` at the BOTTOM — the exemption is
		// checked LAST, and a `case` that a name already matched is never
		// reached.
		//
		// What is true, and is why the entry is still refused: readOnlyBuiltins
		// is also read at the `escape:` arm, through readOnlyCall's sibling
		// path, where the question is whether a callee can RETAIN what it was
		// handed. A builtin that writes through its first argument answers no
		// to "cannot write" whatever the switch order is, so the map would then
		// hold a name that contradicts the property the map is named for — and
		// the ordering that makes it harmless today is one arm reordering away
		// from not being.
		//
		// So the entry is a NO-OP in tableWritesIn today, not a hole, and it is
		// refused for the two reasons that survive that:
		//
		//  1. readOnlyBuiltins is defined as the builtins that can neither
		//     write through an argument nor retain one, and it has exactly one
		//     functional reader — the `case` above. A map holding a
		//     counterexample to its own definition is the shape the round
		//     before this one found in scalarTypeNames, where `error` sat in a
		//     map of scalars and the guard beside it named only `any`.
		//  2. It is one reordering away from being a hole. Move the
		//     `delete || clear || copy` case below `case
		//     readOnlyBuiltins[id.Name]`, or add a second reader that asks "is
		//     this callee read-only?" without the by-name switch in front of
		//     it, and the entry starts exempting the arm it cannot reach now.
		//
		// The same fact is why builtinWriters being a plain map literal in this
		// file is harmless: nothing is exempted THROUGH it. It is read here, to
		// refuse, and by the taxonomy check in
		// TestEveryTableTouchInBenchIsPinned, to name three prefixes. Widening
		// it silences no arm; the arm that reports `copy` reads `id.Name`.
		if builtinWriters[name] {
			t.Errorf("readOnlyBuiltins exempts the builtin %q, which WRITES "+
				"THROUGH its first argument. Measured, the entry changes "+
				"nothing today: tableWritesIn's bare-Ident switch reports "+
				"`%[1]s(smallDocs, …)` by name in a case ABOVE the one that "+
				"reads this map, so the report survives. It is refused anyway. "+
				"readOnlyBuiltins is the set of builtins that can neither write "+
				"through an argument nor retain one, %[1]q is a counterexample "+
				"to that sentence, and the case order is the only thing "+
				"between the two", name)
		}
	}
	// scalarTypeNames IS THE POSITION BESIDE IT: the other map holderType
	// reads, and unguarded in exactly the same way. One bench-local type name
	// in it takes the `index:` finding off a corpus-aliasing var and leaves
	// only the `escape:` at the conversion, so ONE true pin is RC=0 — measured
	// twice on `type probeList []string; var probeTbl = probeList(shapeNames)`.
	if len(scalarTypeNames) == 0 {
		t.Error("scalarTypeNames is empty; holderType answers every named " +
			"type through it and this guard must not pass vacuously")
	}
	for name := range scalarTypeNames {
		if !goPredeclaredTypes[name] {
			t.Errorf("scalarTypeNames lists %q and Go predeclares no such "+
				"type. holderType answers FALSE for anything named here, so a "+
				"bench-declared type name in this map takes every write rooted "+
				"at a var of it out of the walk", name)
		}
		// BOTH PREDECLARED INTERFACES, not just `any`. `error` was in
		// scalarTypeNames and the check named only `any`, so the map contained
		// a counterexample to its own stated property and the guard said
		// nothing. `var zzE error = zzMake()` with a corpus in the concrete
		// value behind it was RC=0 twice; the same five lines with `any` are
		// RC=1.
		if goPredeclaredInterfaces[name] {
			t.Errorf("scalarTypeNames lists %q, and the paragraph above it "+
				"says why it may not: %[1]q is an INTERFACE, it HOLDS whatever "+
				"implements it, and assignRoot follows the type assertion that "+
				"writes through one", name)
		}
	}
	// AND THE INTERFACE MAP IS HELD TO THE LANGUAGE TOO, so it cannot become a
	// place to file a bench-declared name: every name in it is one Go
	// predeclares, and the guard below checks goPredeclaredTypes against
	// go/types.Universe.
	if len(goPredeclaredInterfaces) == 0 {
		t.Error("goPredeclaredInterfaces is empty; holdsATable answers TRUE " +
			"through it at a bare Ident and the scalarTypeNames check reads " +
			"it, so this guard must not pass vacuously")
	}
	for name := range goPredeclaredInterfaces {
		if !goPredeclaredTypes[name] {
			t.Errorf("goPredeclaredInterfaces lists %q and Go predeclares no "+
				"such type. holdsATable answers TRUE for anything named here, "+
				"so a bench-declared name in this map is a claim about the "+
				"language that the language does not make", name)
		}
	}
	// AND NOTHING GUARDED THE TWO GUARDS. Both checks above answer through
	// goPredeclaredFuncs and goPredeclaredTypes, and those two were map
	// literals in this file like any other — so the guard the previous round
	// added was one line away from being widened by the same edit it was
	// written to stop. Measured, both halves:
	//
	//	harness_test.go: readOnlyBuiltins["zzHelper"] = true
	//	                 goPredeclaredFuncs["zzHelper"] = true
	//	bench/:          func zzHelper(rows []string) {
	//	                     reflect.ValueOf(rows).Index(0).SetString("brandnew") }
	//	                 func init() { zzHelper(shapeNames) }
	//
	// gofmt-clean, `cd bench && go vet` RC=0, `cd bench && go test ./...`
	// RC=0, and RC=0 through every gate here TWICE — with no pin anywhere.
	// The twin is the same shape one map over: `scalarTypeNames["zzList"]`
	// beside `goPredeclaredTypes["zzList"]`, on
	// `type zzList []string; var zzTbl = zzList(shapeNames);
	// func init() { zzTbl[0] = "brandnew" }`, takes the `index:` finding away
	// and leaves one `escape: zzList(shapeNames)` that is TRUE of the line —
	// RC=0 twice for the price of a pin a reviewer would accept.
	//
	// THE PROPERTY IS FIXED BY THE GO LANGUAGE, so it is read OUT OF THE
	// LANGUAGE and not restated here. go/types.Universe is the predeclared
	// scope: its *types.Builtin objects are exactly the builtin functions and
	// its *types.TypeName objects exactly the predeclared types. Both maps are
	// checked against it in BOTH directions and BY SIZE, which is the thing a
	// convention cannot be checked by.
	//
	// The size is pinned as a literal on purpose, and it is what closes the
	// last route: types.Universe.Insert is exported, so a *types.TypeName can
	// be pushed into the predeclared scope from a test, and then the derived
	// set agrees with the widened map. An insert moves the count, and the
	// count is written down here.
	//
	// AND THE BUILTIN HALF IS NOT SAFE BY BEING UNFORGEABLE. This used to read
	// "`zzList` cannot be forged as a *types.Builtin — types.NewBuiltin is
	// unexported — but it can as a TypeName": the constructor is unexported and
	// the conclusion drawn from it is wrong, because
	// types.DefPredeclaredTestFuncs() IS exported and inserts `assert` and
	// `trace` into the universe as *types.Builtin. An `init` that calls it is
	// RED here — "declares 20 builtin functions and this file is written
	// against 18" — and it is the COUNT LITERAL that says so, not the
	// constructor's visibility. Both halves of this guard rest on the same
	// thing, and neither rests on a name being impossible to make.
	//
	// A Go release that adds or removes a predeclared name turns this red, and
	// that is correct rather than unfortunate: `clear` arrived in Go 1.21 and
	// it WRITES THROUGH ITS ARGUMENT, so a new builtin is a judgement someone
	// has to make in builtinWriters before the walk can answer for it.
	const (
		goBuiltinFuncCount = 18 // the spec's "Predeclared identifiers", functions
		goPredeclTypeCount = 22 // ... and types, `any` and `comparable` included
	)
	univFuncs, univTypes := map[string]bool{}, map[string]bool{}
	for _, n := range types.Universe.Names() {
		switch types.Universe.Lookup(n).(type) {
		case *types.Builtin:
			univFuncs[n] = true
		case *types.TypeName:
			univTypes[n] = true
		}
	}
	for _, g := range []struct {
		name  string
		pin   map[string]bool
		univ  map[string]bool
		want  int
		kind  string
		guard string
	}{
		{"goPredeclaredFuncs", goPredeclaredFuncs, univFuncs, goBuiltinFuncCount, "builtin function", "readOnlyBuiltins"},
		{"goPredeclaredTypes", goPredeclaredTypes, univTypes, goPredeclTypeCount, "predeclared type", "scalarTypeNames"},
	} {
		if len(g.univ) != g.want {
			// THE MAINTAINER IS TOLD 19 ≠ 18 AND HAS TO GO AND FIND OUT WHICH
			// NAME ARRIVED. The `continue` below skips both direction checks —
			// which is right, because a set that moved makes every "and this
			// map does not list it" line noise — but it also skips the only
			// two loops that would have PRINTED the difference. The one
			// judgement this message asks for is about a specific name, so the
			// name goes in the message.
			var added, removed []string
			for n := range g.univ {
				if !g.pin[n] {
					added = append(added, n)
				}
			}
			for n := range g.pin {
				if !g.univ[n] {
					removed = append(removed, n)
				}
			}
			sort.Strings(added)
			sort.Strings(removed)
			t.Errorf("go/types.Universe declares %d %ss and this file is "+
				"written against %d. The predeclared set moved under us: judge "+
				"the new name before %s answers for it — `clear` arrived in Go "+
				"1.21 and WRITES THROUGH its argument. In the language and not "+
				"in %s: %v. In %s and no longer in the language: %v",
				len(g.univ), g.kind, g.want, g.guard, g.name, added, g.name, removed)
			continue
		}
		if len(g.pin) != g.want {
			t.Errorf("%s holds %d names and Go predeclares %d %ss. This map is "+
				"the guard on %s, so a name added here is an exemption granted "+
				"with nothing above it: two lines, one in each map, were RC=0 "+
				"through every gate twice", g.name, len(g.pin), g.want, g.kind, g.guard)
		}
		for n := range g.pin {
			if !g.univ[n] {
				t.Errorf("%s lists %q and go/types.Universe declares no such "+
					"%s. This map is fixed by the language and not by this "+
					"repository, and it is what %s is checked against",
					g.name, n, g.kind, g.guard)
			}
		}
		for n := range g.univ {
			if !g.pin[n] {
				t.Errorf("Go predeclares the %s %q and %s does not list it. A "+
					"missing name makes the guard on %s narrower than the "+
					"language, which is the same hole read from the other end",
					g.kind, n, g.name, g.guard)
			}
		}
	}
}

// ------------------------------------------------------------------ SetBytes
//
// WHAT A THROUGHPUT FIGURE DIVIDES BY, AND WHY NOTHING HERE COULD SEE IT.
//
// Every gate above this line covers the NAMES a figure is made of and the DATA
// under those names. None of them covers the MEASUREMENT. `docs/figures/
// *-throughput.svg` is drawn from the snapshot's `mbps`, and `mbps` exists at
// all only because the benchmark called `b.SetBytes` — `tools/benchrunner/
// parse.go:159-168` reads it out of the `MB/s` column, and that column is
// printed only when `BenchmarkResult.Bytes` is non-zero. So the argument of
// one `SetBytes` call sets the height of every bar in its group, and it was
// pinned by nothing:
//
//	bench/sml_rows_test.go:63
//	  b.SetBytes(int64(len(c.data))) -> b.SetBytes(int64(len(c.data)) * 4)
//	    every BenchmarkSMLUnmarshal bar reports 4x MB/s          RC=0 twice
//	  n := int64(len(c.data)); if l.name == "ours" { n *= 4 }; b.SetBytes(n)
//	    `ours` ALONE shows 4x on marshal-throughput.svg and
//	    unmarshal-throughput.svg, and the RATIO figures stay put,
//	    so nothing on the page disagrees with it                 RC=0 twice
//
// Both gofmt-clean, `cd bench && go vet` RC=0, no map here edited and no pin
// removed.
//
// THE THREE QUANTITIES WERE ALREADY IN HAND AND NOTHING MULTIPLIED THEM
// TOGETHER. Go's testing prints `MB/s` as `Bytes * 1e3 / nsPerOp`
// (`BenchmarkResult.mbPerSec` over `r.T.Seconds()`, and ns/op is the same
// `r.T` divided by the same `r.N`), so for any row that called SetBytes:
//
//	mbps * nsMin / 1000  ==  the number the benchmark handed to SetBytes
//
// with `nsMin` and `mbps` in the snapshot and the byte count derivable from
// benchFixtureBytes. Two checks are built on that identity, and it takes both:
//
//  1. TestEverySetBytesDivisorInBenchIsPinned pins the ARGUMENT SOURCE of
//     every SetBytes call in bench/. Neither mutation above survives it — the
//     first changes the text, the second replaces it with a local.
//  2. TestSnapshotThroughputDividesByThePinnedFixture resolves the argument to
//     a NUMBER, from benchFixtureBytes, and multiplies the snapshot's two
//     columns back out to check it. That is what makes (1) more than a text
//     pin: it says the number the source claims is the number the committed
//     figures were drawn with.
//
// WHAT NEITHER CAN SEE, EXACTLY. The divisor is one of the two numbers a
// throughput bar is made of and the other is the TIME — how much work sits
// inside `b.Loop()`. Moving a `c.mk()` out of the loop body, hoisting an
// allocation into the setup, or dropping a validation pass makes the bar
// taller with the divisor untouched and both checks green, and nothing in this
// repository reads the body of a benchmark loop. Nor is the identity a check
// on the MARSHAL rows: `BenchmarkSMLMarshal` divides by `len(want)`, the
// re-encoded output, which is a run-time value no pin here holds — those rows
// resolve to nothing and are checked by (1) alone.

// testingIdentsIn is which names in `scope` hold a `*testing.B` or a
// `*testing.T`, judged by the type each name is DECLARED with.
//
// "THE RECEIVER IS JUDGED BY THE TYPE ITS NAME IS DECLARED WITH, NEVER BY THE
// NAME." That is what the paragraph above testingIdents used to claim, and it
// was false the moment the name was shadowed. The set is keyed by NAME and
// every binding position but the parameter list wrote nothing to it, so a local
// of any type at all inherited the exemption:
//
//	type zzSink struct{}
//	func (zzSink) Logf(format string, rows []string) {}
//	func zzHelperSink(b *testing.B) {
//		{ b := zzSink{}          // local shadow
//		  b.Logf("%v", shapeNames) }
//		_ = b
//	}
//
// Measured, gofmt-clean, `cd bench && go vet` RC=0: the same five lines with
// the local named `s` are RC=1, `escape: s.Logf("%v", shapeNames)`, and named
// `b` they are RC=0 twice. `shapeNames` is the corpus list behind both validate
// figures, and the hand-off went unreported purely because the identifier was
// `b`. It is the same by-NAME shortcut the header of this file says was removed
// for the `.Run` receiver, surviving one arm over — and the laundered set is
// the NINE names in benchTableReadOnlyCalls under the `testing.` root. `.Run`
// has the benchRunCallSites counter as a backstop; `Log`, `Logf`, `Error`,
// `Errorf`, `Fatal`, `Fatalf`, `Skip` and `Skipf` have none.
//
// So a name joins from a parameter or a receiver, which are declarations of a
// TYPE, and LEAVES AGAIN if anything in the scope rebinds it: a `:=`, a `var`
// and a range clause declare whatever the right-hand side is, and this walk
// does not type-check bench/, so the answer for those is "not known to be a
// *testing.B".
//
// AND A BINDING POSITION IS NOT ONLY A STATEMENT. The three statement forms
// above were the whole of the removal, and a PARAMETER is the one binding form
// the joining half already read and the leaving half did not:
//
//	func zzHelperSinkB(b *testing.B) {
//		func(b zzSink) { b.Logf("%v", shapeNames) }(zzSink{})
//		_ = b
//	}
//
// Measured, gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through every gate
// here TWICE: the same five lines with the literal's parameter named `s` are
// RC=1, `escape: s.Logf("%v", shapeNames)`, and named `b` they are RC=0.
// Identical bodies, one identifier apart. A NAMED RESULT (`func zzR() (b
// zzSink)`) and a METHOD RECEIVER of a non-testing type were the same hole one
// field list over, and the receiver one became reachable the moment
// setBytesDivisors stopped skipping methods. All three are read here now:
// a parameter, a result or a receiver whose type IS `*testing.B`/`*testing.T`
// joins the set, and one whose type is anything else takes the name out of it.
//
// WHAT THAT COSTS, STATED. The removal is scope-blind: it takes the name out
// for the WHOLE function, so a benchmark that shadows `b` in one block and
// writes an ordinary `b.Logf("%v", shapeNames)` in another has the second one
// reported too. That is the conservative direction — a report costs a pinned
// line, a silence costs a figure.
//
// IT IS FREE ON THE TREE, AND THE COUNT IS THIRTEEN, NOT FOUR. "bench/ shadows
// `b` and `t` in four places" stood here and in docs/wrong.md and was false:
// running this function's own bind/unbind rules over every `FuncDecl` in
// bench/ reports NINE under the three statement forms alone, five of them
// unlisted, and THIRTEEN once the parameter form above is counted:
//
//	crosslib_test.go:126    b   := 0                  TestRecordTheCrossLibraryTable
//	handwritten_test.go:35  b   param []byte          appendStr
//	handwritten_test.go:65  b   param []byte          appendUser
//	handwritten_test.go:93  b   param []byte          appendStatus
//	handwritten_test.go:121 b   param []byte          appendSearch
//	huge_test.go:47         t   range hugeTargets     targets
//	huge_test.go:109        t   := time.NewTicker(…)  watchHeap
//	huge_test.go:303        b   var []byte            TestHugeSmallElements
//	scale_gen.go:61         b   var bytes.Buffer      scaleDoc
//	selectivity_test.go:72  b   var strings.Builder   selDoc
//	selectivity_test.go:161 b   var strings.Builder   depthDoc
//	selectivity_test.go:308 b   var strings.Builder   arrDoc
//	stream_test.go:25       b   var bytes.Buffer      ndjson
//
// and not one of the thirteen is in a function that has a `*testing.B` or
// `*testing.T` of that name to lose. The substance of the old sentence held;
// its number and its list did not, and a count nobody derived is the shape
// this file exists to catch.
func testingIdentsIn(scope ast.Node) map[string]bool {
	ids := map[string]bool{}
	var shadowed []string
	isTesting := func(t ast.Expr) bool {
		if st, ok := t.(*ast.StarExpr); ok {
			t = st.X
		}
		switch selectorChain(t) {
		case "testing.B", "testing.T":
			return true
		}
		return false
	}
	// A FIELD LIST IS BOTH HALVES AT ONCE. The testing-typed names join; every
	// other name in the same list is a declaration of something that is not a
	// *testing.B, and is recorded for the removal pass below rather than
	// silently left alone.
	field := func(list []*ast.Field) {
		for _, p := range list {
			for _, nm := range p.Names {
				if isTesting(p.Type) {
					ids[nm.Name] = true
				} else {
					shadowed = append(shadowed, nm.Name)
				}
			}
		}
	}
	ast.Inspect(scope, func(n ast.Node) bool {
		if ft, ok := n.(*ast.FuncType); ok {
			if ft.Params != nil {
				field(ft.Params.List)
			}
			if ft.Results != nil {
				field(ft.Results.List)
			}
		}
		return true
	})
	if fd, ok := scope.(*ast.FuncDecl); ok && fd.Recv != nil {
		field(fd.Recv.List)
	}
	if len(ids) == 0 {
		return ids
	}
	unbind := func(e ast.Expr) {
		if id, ok := e.(*ast.Ident); ok {
			delete(ids, id.Name)
		}
	}
	for _, nm := range shadowed {
		delete(ids, nm)
	}
	ast.Inspect(scope, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.AssignStmt:
			// `switch b := x.(type)` reaches here too: its Assign is an
			// *ast.AssignStmt and ast.Inspect walks into it.
			if v.Tok == token.DEFINE {
				for _, l := range v.Lhs {
					unbind(l)
				}
			}
		case *ast.ValueSpec:
			for _, nm := range v.Names {
				unbind(nm)
			}
		case *ast.RangeStmt:
			if v.Tok == token.DEFINE {
				unbind(v.Key)
				unbind(v.Value)
			}
		}
		return true
	})
	return ids
}

// lenOperand peels `int64(len(X))` to `X`.
//
// ONE CONVERSION AND ONE `len`, AND BOTH ARE REQUIRED. `b.SetBytes` takes an
// int64 and every call in bench/ is written `int64(len(…))`, so the shape is
// the whole vocabulary this resolver reads — anything else, including the `* 4`
// and the `n` of the two recorded mutations, resolves to nothing and is
// covered by the argument pin instead of by a number the resolver invented.
//
// The conversion is checked against goPredeclaredTypes, which is itself checked
// against go/types.Universe by size and contents, rather than against a list of
// integer names written here: a second unguarded map is the shape
// readOnlyBuiltins was before it got a guard. The two predeclared INTERFACES
// are excluded because `any(len(x))` is not a byte count.
func lenOperand(e ast.Expr) (ast.Expr, bool) {
	x := unparen(e)
	if call, ok := x.(*ast.CallExpr); ok && len(call.Args) == 1 {
		if id, ok := call.Fun.(*ast.Ident); ok &&
			goPredeclaredTypes[id.Name] && !goPredeclaredInterfaces[id.Name] {
			x = unparen(call.Args[0])
		}
	}
	call, ok := x.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return nil, false
	}
	id, ok := call.Fun.(*ast.Ident)
	if !ok || id.Name != "len" {
		return nil, false
	}
	return unparen(call.Args[0]), true
}

// rowTable resolves a range expression to the composite literal whose elements
// are its rows, and to the struct type of one row.
//
// TWO SPELLINGS, BOTH OF THEM ON THE TREE. `for _, c := range smlCases()`
// ranges over a package-level func whose body is a single `return []struct{…}
// {…}`; `for _, s := range shapeNames` ranges over a package-level var. A
// range over anything else — a local, a call this walk cannot follow, a map —
// gives nothing, and a SetBytes divisor rooted in one is unresolved rather than
// guessed at.
//
// THE ROW TYPE COMES BACK ONLY WHEN IT IS WRITTEN INLINE. `[]struct{ name
// string; data []byte }` gives a *ast.StructType and rowElement can then read a
// POSITIONAL row by field order; `[]smlCase` over a bench-declared name gives
// nil, and a positional row of one resolves to nothing. Resolving it would mean
// following the type declaration, and the answer for an unresolved divisor is
// the same either way: no number, covered by benchThroughputDivisors alone. A
// KEYED row is unaffected — rowElement matches those by name.
func rowTable(x ast.Expr, pkgFuncBodies map[string]*ast.FuncDecl, pkgVarValues map[string]ast.Expr) (*ast.CompositeLit, *ast.StructType) {
	var lit *ast.CompositeLit
	switch v := unparen(x).(type) {
	case *ast.CallExpr:
		id, ok := v.Fun.(*ast.Ident)
		if !ok || len(v.Args) != 0 {
			return nil, nil
		}
		fd := pkgFuncBodies[id.Name]
		if fd == nil || fd.Body == nil {
			return nil, nil
		}
		for _, st := range fd.Body.List {
			rs, ok := st.(*ast.ReturnStmt)
			if !ok || len(rs.Results) != 1 {
				continue
			}
			if cl, ok := unparen(rs.Results[0]).(*ast.CompositeLit); ok {
				if lit != nil {
					// TWO RETURNS ARE TWO TABLES and this resolver has no way
					// to say which one the loop ran over.
					return nil, nil
				}
				lit = cl
			}
		}
	case *ast.Ident:
		if val, ok := pkgVarValues[v.Name]; ok {
			lit, _ = unparen(val).(*ast.CompositeLit)
		}
	}
	if lit == nil {
		return nil, nil
	}
	at, ok := lit.Type.(*ast.ArrayType)
	if !ok {
		return nil, nil
	}
	st, _ := unparen(at.Elt).(*ast.StructType)
	return lit, st
}

// rowElement returns the element of one row that sits at the struct field
// named `field` — by KEY in a keyed literal, and by POSITION in a positional
// one, which is what a `[]struct{…}{{"small", smallFixture, …}}` row is.
func rowElement(row *ast.CompositeLit, st *ast.StructType, field string) ast.Expr {
	for _, el := range row.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok && id.Name == field {
				return kv.Value
			}
		}
	}
	if st == nil || st.Fields == nil {
		return nil
	}
	i := 0
	for _, f := range st.Fields.List {
		for _, nm := range f.Names {
			if nm.Name == field {
				if i < len(row.Elts) {
					if _, keyed := row.Elts[i].(*ast.KeyValueExpr); keyed {
						return nil
					}
					return row.Elts[i]
				}
				return nil
			}
			i++
		}
	}
	return nil
}

// rootIdent renders the identifier an expression is ROOTED at: `data` for
// `int64(len(data))`, `c` for `int64(len(c.data))`, `buf` for
// `int64(buf.Len())`, `n` for `int64(n) * 4`.
//
// It peels a one-argument conversion or predeclared call (`int64(…)`, `len(…)`)
// into its argument and everything else into its left operand, which is where
// the name that decides the value lives.
func rootIdent(e ast.Expr) *ast.Ident {
	switch v := unparen(e).(type) {
	case *ast.Ident:
		return v
	case *ast.SelectorExpr:
		return rootIdent(v.X)
	case *ast.IndexExpr:
		return rootIdent(v.X)
	case *ast.SliceExpr:
		return rootIdent(v.X)
	case *ast.StarExpr:
		return rootIdent(v.X)
	case *ast.UnaryExpr:
		return rootIdent(v.X)
	case *ast.BinaryExpr:
		return rootIdent(v.X)
	case *ast.TypeAssertExpr:
		return rootIdent(v.X)
	case *ast.CallExpr:
		if id, ok := v.Fun.(*ast.Ident); ok && len(v.Args) == 1 &&
			(goPredeclaredTypes[id.Name] || goPredeclaredFuncs[id.Name]) {
			return rootIdent(v.Args[0])
		}
		return rootIdent(v.Fun)
	}
	return nil
}

// ancestorsAt is the chain of nodes from `scope` down to the innermost one
// containing `pos`, outermost first.
//
// ast.Inspect gives no ancestors, and a scope question cannot be answered
// without them. It calls f(nil) after visiting the children of every node its
// f returned true for and does not call it at all for a node f returned false
// for, so pushing on the way in and popping on the nil keeps the stack
// balanced.
func ancestorsAt(scope ast.Node, pos token.Pos) []ast.Node {
	var path, best []ast.Node
	ast.Inspect(scope, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		if !n.Pos().IsValid() || !n.End().IsValid() ||
			pos < n.Pos() || pos >= n.End() {
			return false
		}
		path = append(path, n)
		if len(path) > len(best) {
			best = append(best[:0:0], path...)
		}
		return true
	})
	return best
}

// nameBinding is WHAT a name is bound to at one point in the source: the node
// that declares it and a rendering of that declaration.
//
// THE PIN ON THE SPELLING IS NOT A PIN ON THE VALUE, and this is what closes
// the gap. `b.SetBytes(int64(len(data)))` was pinned as the TEXT
// `int64(len(data))`, and five lines inside the same `b.Run` closure —
//
//	src := data
//	data := make([]byte, 4*len(src))   // a shadow
//	b.SetBytes(int64(len(data)))       // TEXT UNCHANGED
//	for b.Loop() { p.Parse(src) }
//
// — leave that text identical while quadrupling every bar in the group. It was
// RC=0 through every gate in this file TWICE, and green after a re-render too,
// because nothing resolved `len(data)` to a number for BenchmarkCorpus: the
// divisor is a corpus read at run time, so the numeric half of the check has
// no opinion about it and never will. The `this` column of
// parse-throughput.svg, which README.md embeds, would have read 4x for good.
//
// So the pin now holds the ARGUMENT TEXT AND THE BINDING OF ITS ROOT, and a
// shadow moves the second half even when the first is untouched.
type nameBinding struct {
	node ast.Node // the RangeStmt / AssignStmt / ValueSpec / Field that declares it
	text string   // "range-value smlCases()", ":= loadCorpus(b, name)", "param []byte"
}

// bindingAt answers which declaration of `name` is visible at `pos`.
//
// It walks the ancestor chain from the INNERMOST scope outwards and stops at
// the first declaration it finds, which is what shadowing means. Within a
// block the statements are read in reverse and only those that FINISH before
// `pos` count, so `c := c` below its own `for _, c := range` is the answer and
// the range clause is not.
//
// A name it cannot find in the function is looked up among the package-level
// vars; a name in neither is "unbound", which is a pinnable answer rather than
// a silent one.
func bindingAt(fset *token.FileSet, scope ast.Node, pkgVarValues map[string]ast.Expr,
	name string, pos token.Pos) nameBinding {

	fieldBind := func(fl *ast.FieldList, kind string) *nameBinding {
		if fl == nil {
			return nil
		}
		for _, p := range fl.List {
			for _, nm := range p.Names {
				if nm.Name == name {
					return &nameBinding{p, kind + " " + types.ExprString(p.Type)}
				}
			}
		}
		return nil
	}
	stmtBind := func(st ast.Stmt) *nameBinding {
		switch v := st.(type) {
		case *ast.AssignStmt:
			if v.Tok != token.DEFINE {
				return nil
			}
			for i, l := range v.Lhs {
				id, ok := l.(*ast.Ident)
				if !ok || id.Name != name {
					continue
				}
				if len(v.Rhs) == len(v.Lhs) {
					return &nameBinding{v, ":= " + exprText(fset, v.Rhs[i])}
				}
				return &nameBinding{v, ":= " + exprText(fset, v.Rhs[0]) +
					" (" + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(v.Lhs)) + ")"}
			}
		case *ast.DeclStmt:
			gd, ok := v.Decl.(*ast.GenDecl)
			if !ok {
				return nil
			}
			for _, sp := range gd.Specs {
				vs, ok := sp.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, nm := range vs.Names {
					if nm.Name != name {
						continue
					}
					out := gd.Tok.String()
					if vs.Type != nil {
						out += " " + types.ExprString(vs.Type)
					}
					if i < len(vs.Values) {
						out += " = " + exprText(fset, vs.Values[i])
					}
					return &nameBinding{vs, out}
				}
			}
		}
		return nil
	}
	// An `init` clause declares from its own END, not from the head of the
	// statement it sits in: `for i := range x` does not bind `i` inside `x`.
	initBind := func(st ast.Stmt) *nameBinding {
		if st == nil || st.End() > pos {
			return nil
		}
		return stmtBind(st)
	}
	blockBind := func(list []ast.Stmt) *nameBinding {
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].End() > pos {
				continue
			}
			if b := stmtBind(list[i]); b != nil {
				return b
			}
		}
		return nil
	}

	path := ancestorsAt(scope, pos)
	for i := len(path) - 1; i >= 0; i-- {
		var b *nameBinding
		switch v := path[i].(type) {
		case *ast.FuncDecl:
			if b = fieldBind(v.Recv, "recv"); b == nil {
				if b = fieldBind(v.Type.Params, "param"); b == nil {
					b = fieldBind(v.Type.Results, "result")
				}
			}
		case *ast.FuncLit:
			if b = fieldBind(v.Type.Params, "param"); b == nil {
				b = fieldBind(v.Type.Results, "result")
			}
		case *ast.RangeStmt:
			if v.Tok == token.DEFINE && v.Body != nil && pos >= v.Body.Pos() {
				if id, ok := v.Key.(*ast.Ident); ok && id.Name == name {
					b = &nameBinding{v, "range-key " + exprText(fset, v.X)}
				} else if id, ok := v.Value.(*ast.Ident); ok && id.Name == name {
					b = &nameBinding{v, "range-value " + exprText(fset, v.X)}
				}
			}
		case *ast.ForStmt:
			b = initBind(v.Init)
		case *ast.IfStmt:
			b = initBind(v.Init)
		case *ast.SwitchStmt:
			b = initBind(v.Init)
		case *ast.TypeSwitchStmt:
			if b = initBind(v.Init); b == nil {
				b = initBind(v.Assign)
			}
		case *ast.CommClause:
			if b = initBind(v.Comm); b == nil {
				b = blockBind(v.Body)
			}
		case *ast.CaseClause:
			b = blockBind(v.Body)
		case *ast.BlockStmt:
			b = blockBind(v.List)
		}
		if b != nil {
			return *b
		}
	}
	if _, ok := pkgVarValues[name]; ok {
		// The CONTENT of a package-level var is pinned by benchFixtureBytes,
		// benchCorpusTables and benchTableNonLiterals already; what matters
		// here is only that the name still reaches package scope rather than a
		// local somebody put in front of it.
		return nameBinding{nil, "pkgvar"}
	}
	return nameBinding{nil, "unbound"}
}

// setBytesDivisors reads every `b.SetBytes(…)` call in one file and returns
// two things: the ARGUMENT SOURCE of each — with the BINDING of the argument's
// root — keyed "file.go:function", and the byte count each resolves to, keyed
// by benchmark function and row label.
//
// `sjson.SetBytes(data, path, val)` in editing_rows_test.go is a different
// function with three arguments and the same spelling. It is excluded by the
// RECEIVER — `sjson` is a package identifier and not a name declared with a
// `*testing.B` — which is the same question readOnlyCall asks and the same one
// it used to answer by name.
//
// A METHOD IS A FUNCTION AND WAS SKIPPED. `fd.Recv != nil` sat in the guard
// below beside `fd.Body == nil`, so a receiver was enough to leave the walk
// altogether:
//
//	type scaler struct{}
//	func (s scaler) set(b *testing.B, n int) { b.SetBytes(int64(n) * 4) }
//	…
//	    b.SetBytes(int64(len(c.data)))   // pinned, unchanged
//	    var sc scaler
//	    sc.set(b, len(c.data))           // last write wins
//
// gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through every gate here
// twice, with every bar of the group 4x. A package-level FUNC with the same
// body is RED — its `b.SetBytes` is harvested and has no pin — and so is
// `var fourx = scaler{4}`, via benchTableNonLiterals. The escape needed a
// receiver and nothing else, and the fix is to stop skipping one: a method is
// keyed "file.go:(recv).name", the same spelling the tableTouches harvest
// already uses, and its argument is pinned like any other.
//
// A METHOD CONTRIBUTES NO RESOLVED DIVISOR, and that is deliberate rather than
// an oversight. `resolved` is keyed by BENCHMARK FUNCTION NAME, because
// TestSnapshotThroughputDividesByThePinnedFixture matches it against the
// snapshot's row names; a method's name is not a benchmark's, so an entry for
// one would be a pin over zero rows. The argument pin is its whole cover, and
// that is the same answer the 116 unresolved call sites get.
func setBytesDivisors(fset *token.FileSet, af *ast.File, base string,
	pkgFuncBodies map[string]*ast.FuncDecl, pkgVarValues map[string]ast.Expr,
	fixtureKey map[string]string, consts map[string]string,
	args map[string][]string, resolved map[string]map[string]string) {

	for _, d := range af.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		ids := testingIdentsIn(fd)
		if len(ids) == 0 {
			continue
		}
		// EVERY RANGE STATEMENT IN THE FUNCTION, WITH THE SPAN ITS BODY
		// COVERS. ast.Inspect gives no ancestors, and the divisor's root is
		// bound by whichever enclosing range declares it — which is the OUTER
		// one in `for _, c := range smlCases() { for _, l := range libs {
		// b.Run(…, func(b *testing.B) { b.SetBytes(int64(len(c.data))) }) } }`,
		// two scopes and one func literal out from the call.
		type rangeSpan struct {
			name       string
			stmt       *ast.RangeStmt
			from, to   token.Pos
			lit        *ast.CompositeLit
			structType *ast.StructType
		}
		var spans []rangeSpan
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			rs, ok := n.(*ast.RangeStmt)
			if !ok || rs.Tok != token.DEFINE || rs.Body == nil {
				return true
			}
			elem := rs.Value
			if elem == nil {
				elem = rs.Key
			}
			id, ok := elem.(*ast.Ident)
			if !ok || id.Name == "_" {
				return true
			}
			lit, st := rowTable(rs.X, pkgFuncBodies, pkgVarValues)
			spans = append(spans, rangeSpan{id.Name, rs, rs.Body.Pos(), rs.Body.End(), lit, st})
			return true
		})

		key := base + ":" + fd.Name.Name
		if fd.Recv != nil && len(fd.Recv.List) > 0 {
			key = base + ":(" + types.ExprString(fd.Recv.List[0].Type) + ")." + fd.Name.Name
		}

		ast.Inspect(fd.Body, func(n ast.Node) bool {
			ce, ok := n.(*ast.CallExpr)
			if !ok || len(ce.Args) != 1 {
				return true
			}
			sel, ok := ce.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "SetBytes" {
				return true
			}
			root, ok := sel.X.(*ast.Ident)
			if !ok || !ids[root.Name] {
				return true
			}
			// THE ARGUMENT, AND WHAT ITS ROOT IS BOUND TO. See nameBinding for
			// the shadow that left the first half untouched and multiplied
			// every bar in a group by four.
			pin := types.ExprString(ce.Args[0])
			var bound nameBinding
			if ar := rootIdent(ce.Args[0]); ar != nil {
				bound = bindingAt(fset, fd, pkgVarValues, ar.Name, ce.Pos())
				pin += " [" + ar.Name + " " + bound.text + "]"
			} else {
				pin += " [no root identifier]"
			}
			args[key] = append(args[key], pin)

			if fd.Recv != nil {
				return true // a method resolves no row label; see above
			}
			operand, ok := lenOperand(ce.Args[0])
			if !ok {
				return true
			}
			note := func(label, fkey string) {
				m := resolved[fd.Name.Name]
				if m == nil {
					m = map[string]string{}
					resolved[fd.Name.Name] = m
				}
				m[label] = fkey
			}
			switch v := operand.(type) {
			case *ast.Ident:
				// A CONSTANT DIVISOR: the benchmark divides every row by the
				// same fixture. The empty label means "every sub-benchmark of
				// this function".
				//
				// AND ONLY WHEN THE NAME STILL REACHES PACKAGE SCOPE. A local
				// `smallFixture := make([]byte, 4*len(smallFixture))` in front
				// of it is the same shadow nameBinding describes, one arm over.
				if k, ok := fixtureKey[v.Name]; ok && bound.node == nil && bound.text == "pkgvar" {
					note("", k)
				}
			case *ast.SelectorExpr:
				id, ok := v.X.(*ast.Ident)
				if !ok {
					return true
				}
				for i := len(spans) - 1; i >= 0; i-- {
					sp := spans[i]
					if sp.name != id.Name || ce.Pos() < sp.from || ce.Pos() > sp.to {
						continue
					}
					// THE SPAN MATCHED BY NAME; THE BINDING DECIDES. Matching
					// the enclosing range variable by NAME resolves straight
					// past a shadow: with `c := c` and `c.data = make([]byte,
					// 4*len(src))` between the range clause and the `b.Run`,
					// this answered `small -> smallFixture` — confidently, and
					// wrong, the run-time divisor being 756 rather than 189 —
					// and put a 4x bar on all eighteen BenchmarkSMLUnmarshal
					// rows. RC=0 twice through every gate here. The span is
					// used only when it IS the declaration the resolver finds.
					if bound.node != ast.Node(sp.stmt) {
						return true
					}
					if sp.lit == nil {
						return true
					}
					for _, el := range sp.lit.Elts {
						row, ok := unparen(el).(*ast.CompositeLit)
						if !ok {
							continue
						}
						// THE LABEL IS THE ROW'S FIRST STRING, which is the
						// rule tableLits already reads a row by: "The label is
						// found FIRST, from the row's own elements".
						label := ""
						for _, re := range row.Elts {
							e := re
							if kv, ok := e.(*ast.KeyValueExpr); ok {
								e = kv.Value
							}
							if s, ok := constStringExpr(e, consts); ok {
								label = s
								break
							}
						}
						fx := rowElement(row, sp.structType, v.Sel.Name)
						fid, ok := fx.(*ast.Ident)
						if label == "" || !ok {
							continue
						}
						if k, ok := fixtureKey[fid.Name]; ok {
							note(label, k)
						}
					}
					return true
				}
			}
			return true
		})
	}
}

// countedSorted collapses a multiset of strings to `<n>x <text>`, sorted.
//
// The COUNT is kept rather than deduped away. Eleven identical
// `int64(len(a))` lines are eleven sub-benchmarks dividing by eleven different
// documents that happen to be spelled the same way, and a twelfth appearing is
// a new bar on a figure: a deduped pin cannot show that, and the `b.Run` counter
// only sees it when the new bar comes with a new run site.
func countedSorted(in []string) []string {
	n := map[string]int{}
	for _, s := range in {
		n[s]++
	}
	out := make([]string, 0, len(n))
	for s, c := range n {
		out = append(out, strconv.Itoa(c)+"x "+s)
	}
	sort.Strings(out)
	return out
}

// fixturePinBytes reads the byte count off the front of a benchFixtureBytes
// value — "2329 bytes sha256:95b003571695c5ec" -> 2329.
func fixturePinBytes(pin string) (int, bool) {
	i := strings.Index(pin, " ")
	if i <= 0 {
		return 0, false
	}
	n, err := strconv.Atoi(pin[:i])
	if err != nil {
		return 0, false
	}
	return n, true
}

// benchThroughputDivisors pins the ARGUMENT SOURCE of every `b.SetBytes(…)`
// call in bench/, keyed "file.go:function", grouped by text with a count.
//
// This is the half that reads the SOURCE, and it is what makes both recorded
// mutations red: `int64(len(c.data))` becoming `int64(len(c.data)) * 4` changes
// the text, and the per-library twin — `n := int64(len(c.data)); if l.name ==
// "ours" { n *= 4 }; b.SetBytes(n)` — replaces it with a local. The half that
// reads the SNAPSHOT is benchFixtureThroughput below; neither is sufficient
// alone, because a source edit does not move a frozen snapshot and a frozen
// snapshot does not know what the source now says.
var benchThroughputDivisors = map[string][]string{
	"b_test.go:BenchmarkGetField":                           {"7x int64(len(data)) [data := genDoc(n)]"},
	"canada_struct_test.go:BenchmarkUnmarshalCanadaStruct":  {"1x int64(len(data)) [data := loadCorpus(b, \"canada\")]"},
	"corpus_test.go:BenchmarkCorpus":                        {"8x int64(len(data)) [data := loadCorpus(b, name)]"},
	"cpp_peer_test.go:BenchmarkCPPPeer":                     {"1x int64(len(data)) [data := cppPeerData(b, name)]"},
	"decode_rows_test.go:benchAll":                          {"1x int64(len(data)) [data param []byte]"},
	"easyjson_rows_test.go:BenchmarkEasyjson":               {"1x int64(len(out)) [out := easyjson.Marshal(&ej) (1 of 2)]", "1x int64(len(out)) [out := ours.Marshal(&std) (1 of 2)]", "2x int64(len(canada)) [canada := loadCorpus(b, \"canada\")]", "2x int64(len(twitter)) [twitter := loadCorpus(b, \"twitter\")]"},
	"editing_rows_test.go:BenchmarkSetPathRow":              {"2x int64(len(data)) [data := loadCorpus(b, \"twitter\")]"},
	"genrow_test.go:BenchmarkMarshalStructGenerated":        {"2x int64(len(out)) [out := ours.Marshal(g) (1 of 2)]"},
	"handwritten_test.go:BenchmarkHandwritten":              {"1x int64(len(want)) [want := json.Marshal(v) (1 of 2)]"},
	"jsonv2_test.go:BenchmarkJSONv2Native":                  {"1x int64(len(canada)) [canada := loadCorpus(b, \"canada\")]", "1x int64(len(citm)) [citm := loadCorpus(b, \"citm\")]", "1x int64(len(out)) [out := jsonv2.Marshal(&v) (1 of 2)]", "1x int64(len(twitter)) [twitter := loadCorpus(b, \"twitter\")]"},
	"maps_test.go:BenchmarkMarshalMap":                      {"6x int64(len(want)) [want := json.Marshal(c.v) (1 of 2)]"},
	"marshal_test.go:BenchmarkMarshalStruct":                {"11x int64(len(a)) [a := ours.Marshal(v) (1 of 2)]"},
	"marshalindent_row_test.go:BenchmarkMarshalIndentRow":   {"1x int64(len(out)) [out := f() (1 of 2)]"},
	"parallel_curve_test.go:BenchmarkParallelTwitterStruct": {"1x int64(len(data)) [data := loadCorpus(b, \"twitter\")]"},
	"readme_test.go:BenchmarkReadme":                        {"10x int64(len(data)) [data := genDoc(n)]"},
	"scale_test.go:BenchmarkScale":                          {"4x int64(len(data)) [data := scaleDoc(b, sz)]"},
	"selectivity_test.go:BenchmarkArrayDepth":               {"1x int64(len(data)) [data := arrDoc(d)]"},
	"selectivity_test.go:BenchmarkArrayDepthValid":          {"1x int64(len(data)) [data := arrDoc(d)]"},
	"selectivity_test.go:BenchmarkDepth":                    {"1x int64(len(data)) [data := depthDoc(d)]"},
	"selectivity_test.go:BenchmarkDepthValid":               {"1x int64(len(data)) [data := depthDoc(d)]"},
	"selectivity_test.go:BenchmarkSelectivity":              {"1x int64(len(data)) [data := selDoc(n)]"},
	"shapes_test.go:BenchmarkShapeDecodeMap":                {"1x int64(len(data)) [data := loadCorpus(b, name)]"},
	"shapes_test.go:BenchmarkShapeValid":                    {"1x int64(len(data)) [data := loadCorpus(b, name)]"},
	"small_test.go:BenchmarkSmall":                          {"5x int64(len(data)) [data := []byte(smallDocs[name])]"},
	"sml_rows_test.go:BenchmarkSMLMarshal":                  {"1x int64(len(want)) [want := json.Marshal(v) (1 of 2)]"},
	"sml_rows_test.go:BenchmarkSMLUnmarshal":                {"1x int64(len(c.data)) [c range-value smlCases()]"},
	"sorted_test.go:BenchmarkMarshalDecoded":                {"6x int64(len(data)) [data := loadCorpus(b, name)]"},
	"stream_test.go:BenchmarkStreamDecode":                  {"4x int64(len(data)) [data := ndjson(50000)]"},
	"stream_test.go:BenchmarkStreamEncode":                  {"1x int64(buf.Len()) [buf var bytes.Buffer]"},
	"stream_test.go:BenchmarkStreamShapes":                  {"4x int64(len(data)) [data := s.data]"},
	"streamlong_test.go:BenchmarkStreamDecodeLong":          {"1x int64(len(data)) [data := buf.Bytes()]"},
	"struct_test.go:BenchmarkUnmarshalScanned":              {"2x int64(len(data)) [data := loadCorpus(b, \"twitter\")]"},
	"struct_test.go:BenchmarkUnmarshalStruct":               {"4x int64(len(data)) [data := loadCorpus(b, \"twitter\")]"},
	"text_test.go:BenchmarkTextOps":                         {"8x int64(len(src)) [src := loadCorpus(b, name)]"},
	"unmarshal_test.go:BenchmarkUnmarshalAny":               {"4x int64(len(data)) [data := loadCorpus(b, name)]"},
	"why_test.go:BenchmarkWhy":                              {"4x int64(len(data)) [data := genDoc(n)]"},
}

// benchFixtureThroughput is the RESOLVED divisor: which benchFixtureBytes
// fixture each throughput row divides by, keyed by benchmark function and by
// the row label the divisor came from.
//
// A `*` label is a divisor that is the same for every row of the benchmark. A
// named label is one row of a case table: `smlCases`'s
// `{"medium", mediumFixture, …}` says the sub-benchmarks with a `medium`
// segment in their name divide by `mediumFixture`'s 2329 bytes, and
// TestSnapshotThroughputDividesByThePinnedFixture multiplies the snapshot's
// two columns back out to check it.
//
// ONLY THE ROWS WHOSE DIVISOR IS A PINNED FIXTURE ARE IN HERE, and that is
// most of bench/ left out rather than a small residual. bench/ has 117
// SetBytes call sites under 35 function keys; ONE of them resolves. The other
// 116 divide by a corpus read from ../testdata at run time
// (`loadCorpus(b, name)`), by a document generated per size (`scaleDoc`,
// `selDoc`), or by the RE-ENCODED OUTPUT (`len(want)`, `len(out)`, `len(a)`) —
// none of which is a number any pin in this file holds, so the resolver
// answers nothing for them and benchThroughputDivisors is the whole of their
// cover. `BenchmarkSMLMarshal` is the clearest case: it sits beside
// `BenchmarkSMLUnmarshal` in the same file over the same three fixtures, and
// it divides by `len(want)` — 134, 186 and 2616 bytes against the fixtures'
// 189, 2329 and 28123.
var benchFixtureThroughput = map[string][]string{
	"BenchmarkSMLUnmarshal": {"large -> sml_fixtures.go:largeFixture", "medium -> sml_fixtures.go:mediumFixture", "small -> sml_fixtures.go:smallFixture"},
}

// prettyPrintHalf is half of the last place testing.prettyPrint would have
// printed for a value that came back as x.
//
// Go prints `ns/op` through prettyPrint, whose bands each bottom out at four
// significant figures — `%10.0f` above 999.95, `%12.1f` above 99.995, `%13.2f`
// above 9.9995, and so on down. Reading the band off the PRINTED value is
// sound in both directions: printing is monotone, and a true value that
// rounds up across a band edge lands in the wider band, whose half-width
// covers it.
func prettyPrintHalf(x float64) float64 {
	switch y := math.Abs(x); {
	case y == 0 || y >= 999.95:
		return 0.5
	case y >= 99.995:
		return 0.05
	case y >= 9.9995:
		return 0.005
	case y >= 0.99995:
		return 0.0005
	case y >= 0.099995:
		return 0.00005
	case y >= 0.0099995:
		return 0.000005
	case y >= 0.00099995:
		return 0.0000005
	}
	return 0.00000005
}

// snapshotByteWindow is the interval of `b.SetBytes` values that one snapshot
// row's two printed columns can have come from.
//
// `testing.BenchmarkResult.String` prints `ns` as `T.Nanoseconds()/N` and
// `MB/s` as `Bytes*N*1e3/T.Nanoseconds()`, both from ONE `r.T` and ONE `r.N`,
// so `Bytes = mbps * ns / 1000` exactly. What the snapshot carries is the two
// printed values, so the recoverable answer is an interval: `ns` within
// prettyPrintHalf of what was printed, `MB/s` within 0.005 of its `%7.2f`.
func snapshotByteWindow(nsMin, mbps float64) (lo, hi float64) {
	h := prettyPrintHalf(nsMin)
	return (mbps - 0.005) * (nsMin - h) / 1000, (mbps + 0.005) * (nsMin + h) / 1000
}

// benchImpossibleSnapshotRows are the committed snapshot rows whose two
// printed columns cannot both have come from one `testing.BenchmarkResult`.
//
// THE 1% BAND WAS NOT "WHAT PRINTING CAN PRODUCE". It was derived as 0.050%
// from prettyPrint plus a `%7.2f` contribution "at the smallest MB/s in the
// committed snapshots (140.17)", 0.0036% — and then set at 1%, twenty times
// the derivation, to sit above two rows that did not fit and had no
// explanation. BOTH HALVES OF THAT DERIVATION'S SECOND TERM WERE WRONG. 140.17
// is not the smallest MB/s in the snapshots: the smallest is 11.10,
// BenchmarkShapeValid/gsoc-2018/goccy in compare-2026-08-08.json, and 34 of
// the 1 180 rows sit below 140.17. At the true minimum the absolute 0.005 of
// `%7.2f` is 0.045% of the value, 12.5x the figure quoted. The 0.050%
// prettyPrint half is exact and stands. A band that was not derived from the
// worst case it named, and is then widened twentyfold anyway, is wide enough
// to hold rows nobody could explain and therefore wide enough to hold rows
// nobody looked at. Applying the DERIVED bound to all 1 180 rows with an MB/s
// column finds FOUR, not two:
//
//	row                                        ns    MB/s     implied  siblings
//	BenchmarkSMLMarshal/small/ours             91   1467.11   133.507     134
//	BenchmarkSMLMarshal/medium/jsoniter       229    809.63   185.405     186
//	BenchmarkMarshalMap/int/n=4/sonic-std     282    293.85    82.866      83
//	BenchmarkMarshalMap/struct/n=4/sonic-std  436    639.11   278.652     279
//
// All four are in compare-2026-08-08.json and compare-2026-08-07.json has
// none. The two that had been missed are in `BenchmarkMarshalMap`, whose `n=4`
// group is a legend entry on marshal-ratio.svg and marshal-throughput.svg.
//
// AND THERE IS A BETTER TEST THAN COMPARING WITH SIBLINGS, needing no fixture
// pin and reading every row rather than the 36 one benchmark contributes:
// `b.SetBytes` takes an int64, so the window `mbps * nsMin / 1000` recovers
// must contain an INTEGER. For these four it contains none —
// [133.4992, 133.5148], [185.3636, 185.4469], [82.8496, 82.8818],
// [278.6178, 278.6861] — so they are not deviant, they are arithmetically
// impossible: no single BenchmarkResult can print such a pair.
//
// THE CAUSE IS UNEXPLAINED AND IS WRITTEN DOWN AS UNEXPLAINED. What was ruled
// out: tools/benchrunner/parse.go's minSample pairs the MB/s with the
// minimum's OWN line rather than with another sample's, and the commit that
// made it do so predates both snapshots; `BenchmarkResult.String` and
// `mbPerSec` derive both columns from one `r.T` and one `r.N`; and the
// snapshot carries no third column that could disagree. All four have an
// exactly-integer `nsMin`, which is a coincidence with no mechanism behind it
// rather than a lead. Guessing at a mechanism and widening a band to fit the
// guess is what produced the 1%; these are named instead, in both directions,
// so the next re-render either clears them — and the entry has to go, or this
// gate is red — or reproduces them with something to look at.
var benchImpossibleSnapshotRows = map[string]string{
	"compare-2026-08-08.json BenchmarkMarshalMap/int/n=4/sonic-std":    "282 ns and 293.85 MB/s recover [82.8496, 82.8818]; siblings say 83. Cause unexplained",
	"compare-2026-08-08.json BenchmarkMarshalMap/struct/n=4/sonic-std": "436 ns and 639.11 MB/s recover [278.6178, 278.6861]; siblings say 279. Cause unexplained",
	"compare-2026-08-08.json BenchmarkSMLMarshal/medium/jsoniter":      "229 ns and 809.63 MB/s recover [185.3636, 185.4469]; siblings say 186. Cause unexplained",
	"compare-2026-08-08.json BenchmarkSMLMarshal/small/ours":           "91 ns and 1467.11 MB/s recover [133.4992, 133.5148]; siblings say 134. Cause unexplained",
}

// NO COMMITTED SNAPSHOT ROW REPORTS A THROUGHPUT NO `SetBytes` VALUE COULD
// HAVE PRODUCED.
//
// This reads every row with an MB/s column in every committed snapshot — 1 180
// of them, against the 36 TestSnapshotThroughputDividesByThePinnedFixture can
// reach — and needs no fixture pin to do it, because the constraint is
// arithmetic rather than a comparison with a known document. See
// benchImpossibleSnapshotRows for the four it finds and for why the band it
// replaced could not.
func TestEverySnapshotThroughputRowRecoversAnIntegerByteCount(t *testing.T) {
	runs := snapshotRuns(t)
	paths := make([]string, 0, len(runs))
	for p := range runs {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	rows := 0
	flagged := map[string]bool{}
	for _, p := range paths {
		snap := filepath.Base(p)
		for _, b := range runs[p].Benches {
			if b.Mbps == 0 || b.NsMin == 0 {
				continue
			}
			rows++
			lo, hi := snapshotByteWindow(b.NsMin, b.Mbps)
			if math.Floor(hi) >= math.Ceil(lo) {
				continue
			}
			key := snap + " " + b.Name
			flagged[key] = true
			if why := benchImpossibleSnapshotRows[key]; why == "" {
				t.Errorf("%s: %s reports %g MB/s at %g ns. Those two columns "+
					"come from one r.T and one r.N, so mbps*ns/1000 is the "+
					"int64 the benchmark handed to b.SetBytes — and printing "+
					"can only put it in [%.4f, %.4f], which contains no "+
					"integer. One of the two numbers on this row did not come "+
					"from the result the other one did, and every throughput "+
					"bar drawn from this row is drawn from that pair",
					snap, b.Name, b.Mbps, b.NsMin, lo, hi)
			}
		}
	}
	if rows == 0 {
		t.Fatal("no snapshot row carried an MB/s column; this gate read " +
			"nothing and must not pass vacuously")
	}
	for k, why := range benchImpossibleSnapshotRows {
		if why == "" {
			t.Errorf("benchImpossibleSnapshotRows[%q] has no reason. An "+
				"exemption with no sentence under it is a silence with a key", k)
		}
		if !flagged[k] {
			t.Errorf("benchImpossibleSnapshotRows names %q and that row now "+
				"recovers an integer, or is gone from the snapshots. A "+
				"re-render that cleared it should take the entry with it; an "+
				"entry that outlives its row is a claim about a file that no "+
				"longer says it", k)
		}
	}
	if !t.Failed() {
		t.Logf("%d snapshot rows with an MB/s column, %d arithmetically impossible",
			rows, len(flagged))
	}
}

// EVERY `b.SetBytes` ARGUMENT IN bench/ IS PINNED.
//
// See the paragraph above testingIdentsIn for what the argument decides and
// for the two mutations that were RC=0 through every gate here without it.
func TestEverySetBytesDivisorInBenchIsPinned(t *testing.T) {
	h := harvestBench(t)
	if len(h.setBytes) == 0 {
		t.Fatal("no b.SetBytes call harvested from bench/; every *-throughput " +
			"figure is drawn from the MB/s column those calls produce, so this " +
			"gate has nothing to read and must not pass vacuously")
	}
	for k, got := range h.setBytes {
		want, ok := benchThroughputDivisors[k]
		if !ok {
			t.Errorf("%s calls b.SetBytes and has no entry in "+
				"benchThroughputDivisors: %q. That argument is the number "+
				"every throughput bar in this function divides by — it is the "+
				"whole reason the MB/s column exists, and a figure drawn from "+
				"it says nothing about which number it was", k, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %q, pinned %q — a SetBytes call was added, "+
				"removed, or its argument was rewritten", k, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: harvested %q, pinned %q — what a throughput bar "+
					"divides by changed. Multiplying the divisor by 4 raises "+
					"every bar in the group by 4x on the next re-render and "+
					"moves no ratio figure at all, so nothing on the page "+
					"disagrees with it: record it in docs/wrong.md and "+
					"re-render", k, got, want)
				break
			}
		}
	}
	for k := range benchThroughputDivisors {
		if _, ok := h.setBytes[k]; !ok {
			t.Errorf("benchThroughputDivisors pins %s and bench/ has no "+
				"b.SetBytes call there. Three causes, and the third is a false "+
				"positive by design: the benchmark was renamed or deleted; it "+
				"stopped reporting throughput at all, in which case its bars "+
				"are gone from every *-throughput figure; or the name its "+
				"b.SetBytes hangs off is SHADOWED anywhere in the function — "+
				"a `b := b`, a `switch b := x.(type)`, a `select { case b := "+
				"<-ch: }` — which takes the name out of testingIdentsIn for "+
				"the WHOLE function and hides every SetBytes on it. That "+
				"removal is scope-blind on purpose (see testingIdentsIn); the "+
				"shadow is the thing to look for, not a deletion", k)
		}
	}
}

// benchCorpusFiles pins the BYTES of every corpus document under
// testdata/bench/corpus, by its DECOMPRESSED size and digest and by its
// on-disk gzip size and digest.
//
// THE SIXTH KIND OF CONTENT, AND THE ONE MOST BARS DIVIDE BY. This file pins
// benchmark names, run-name fragments, corpus TABLES, table TOUCHES, fixture
// LITERALS declared in bench/*.go, and now the SetBytes argument and the
// closure body. Every one of those reads Go source. The documents these
// benchmarks actually run on are not in Go source: `loadCorpus` opens
// `../testdata/bench/corpus/<name>.json.gz` and returns what gunzip gives
// back, and `len(data)` on that is the divisor for most of the 117 SetBytes
// sites and for every corpus bar on parse-, validate-, unmarshal-, marshal-
// and streaming-throughput.svg.
//
// Nothing held those bytes. Replacing twitter.json.gz with a file a quarter
// the size — or four times it — changes every twitter bar on five published
// figures, and no gate in this repository reads the file at all. It is the
// same class as benchFixtureBytes, which pins a whole-document literal
// declared in bench/, one directory over; the difference is only that these
// documents are on disk.
//
// BOTH SIZES, BOTH DIGESTS. The DECOMPRESSED size is the divisor and is what a
// figure is drawn against. The GZIP digest is what git actually stores, so a
// recompression at a different level — same bytes out, different bytes in — is
// visible as itself rather than as nothing, and a corrupt archive that still
// gunzips to the right bytes cannot hide behind the size.
var benchCorpusFiles = map[string]string{
	"apache_builds.json.gz": "127275 bytes sha256:f8e3422ac7d3c355 (gz 10561 bytes sha256:e92c6826a781d4cb)",
	"canada.json.gz":        "2251051 bytes sha256:f83b3b354030d5dd (gz 592628 bytes sha256:c236e202358e15d9)",
	"citm.json.gz":          "1727204 bytes sha256:a73e7a883f6ea8de (gz 28207 bytes sha256:d796344ce275696d)",
	"github_events.json.gz": "65132 bytes sha256:c9eebb2cf2d46649 (gz 9814 bytes sha256:a967a725b20d67d3)",
	"gsoc-2018.json.gz":     "3327831 bytes sha256:72f1ef4898d88049 (gz 1035566 bytes sha256:4801570a50f89aa4)",
	"instruments.json.gz":   "220346 bytes sha256:f3069235d4e2695d (gz 3922 bytes sha256:131fe7d7c50e15f0)",
	"marine_ik.json.gz":     "2983466 bytes sha256:61590a397542ae27 (gz 415626 bytes sha256:86dc2f5f2a200875)",
	"mesh.json.gz":          "723597 bytes sha256:45bc8bf429340a87 (gz 188626 bytes sha256:bf64c756624ec5f5)",
	"mesh.pretty.json.gz":   "1577353 bytes sha256:b08b8b1881b131f8 (gz 216340 bytes sha256:bd2dbf89e8a1d5d1)",
	"numbers.json.gz":       "150124 bytes sha256:82e9ddfe00963110 (gz 67973 bytes sha256:465b23c02b98b328)",
	"twitter.json.gz":       "631515 bytes sha256:30721e496a8d73cf (gz 48982 bytes sha256:9494e61ed22ee9a0)",
	"update-center.json.gz": "533178 bytes sha256:e7b6a037bfdb5abd (gz 118412 bytes sha256:51e08e3bd9a8774f)",
}

// EVERY CORPUS DOCUMENT ON DISK IS PINNED, BY THE BYTES THE BENCHMARKS READ.
//
// Both directions: a file in testdata/bench/corpus with no entry here is a
// document that reaches five published figures unpinned, and an entry naming a
// file that is gone is a pin over nothing.
func TestEveryBenchCorpusFileIsPinned(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "bench", "corpus")
	paths, err := filepath.Glob(filepath.Join(dir, "*.json.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("no corpus document under %s; bench/ reads its documents from "+
			"there and this gate has nothing to read — it must not pass "+
			"vacuously", dir)
	}
	sort.Strings(paths)
	seen := map[string]bool{}
	for _, p := range paths {
		name := filepath.Base(p)
		seen[name] = true
		gz, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		zr, err := gzip.NewReader(strings.NewReader(string(gz)))
		if err != nil {
			t.Errorf("%s: %v — bench/loadCorpus would Fatal on this file", name, err)
			continue
		}
		raw, err := io.ReadAll(zr)
		zr.Close()
		if err != nil {
			t.Errorf("%s: %v — bench/loadCorpus would Fatal on this file", name, err)
			continue
		}
		got := corpusPin(raw, gz)
		want, ok := benchCorpusFiles[name]
		if !ok {
			t.Errorf("testdata/bench/corpus/%s is not in benchCorpusFiles: "+
				"%s. bench/ divides by len() of these bytes, so this document "+
				"is a divisor on five published throughput figures that "+
				"nothing holds", name, got)
			continue
		}
		if got != want {
			t.Errorf("testdata/bench/corpus/%s is %s and benchCorpusFiles pins "+
				"%s. Every bar drawn on this document divides by its length: a "+
				"document swapped under the same name moves a published figure "+
				"and changes no line of Go", name, got, want)
		}
	}
	for name := range benchCorpusFiles {
		if !seen[name] {
			t.Errorf("benchCorpusFiles pins %s and testdata/bench/corpus has "+
				"no such file; the document was renamed or deleted, and every "+
				"bar drawn on it is gone from the figures", name)
		}
	}
	if !t.Failed() {
		t.Logf("%d corpus documents pinned", len(paths))
	}
}

// corpusPin renders one corpus document the way benchFixtureBytes renders a
// declared one, with the on-disk archive beside the bytes benchmarks read.
func corpusPin(raw, gz []byte) string {
	rs := sha256.Sum256(raw)
	gs := sha256.Sum256(gz)
	return strconv.Itoa(len(raw)) + " bytes sha256:" + hex.EncodeToString(rs[:8]) +
		" (gz " + strconv.Itoa(len(gz)) + " bytes sha256:" + hex.EncodeToString(gs[:8]) + ")"
}

// benchRunClosureBodies pins the BODY of every `b.Run` closure in bench/ as
// source text, keyed "file.go:function", grouped by text with a count.
//
// THE DIVISOR IS ONE OF THE TWO NUMBERS A THROUGHPUT BAR IS MADE OF AND THIS
// IS THE OTHER. benchThroughputDivisors pins what a bar divides by and
// TestSnapshotThroughputDividesByThePinnedFixture ties that to the committed
// figures; between them nothing read the WORK. Three mutations were RC=0
// through every gate in this file and would have stayed RC=0 through a
// re-render, each of them making a published bar taller with the divisor
// untouched:
//
//	sml_rows_test.go   `v := c.mk()` moved out of `b.Loop()` into the setup,
//	                   so the allocation is amortised over N rather than paid
//	                   per iteration.
//	handwritten_test.go  `var v tSearch` hoisted into the setup, same shape.
//	corpus_test.go     `p.Parse(data)` -> `p.Scan(data)` under the
//	                   `%s/ours-Parse` label. benchLibraryEntryPoints cannot
//	                   see it: `p.Parse` is a method on a LOCAL, not a
//	                   `pkg.Func` selector, so the entry-point harvest reads
//	                   nothing there and the label keeps saying Parse.
//
// THE WHOLE CLOSURE, NOT THE `for` BODY. A hoist moves a statement ACROSS the
// loop boundary; pinning only what is inside `b.Loop()` would go green on
// exactly the direction that matters, and pinning setup and loop as two
// strings would need boundary logic that the mutation gets to choose the shape
// of. One string over the whole `*ast.FuncLit` body catches both directions
// and has no boundary to be wrong about.
//
// WHY `nsMin` AND benchFixtureBytes ARE THE WRONG MATERIAL FOR THIS CLASS, AND
// A7 HAS TO BE SOURCE-SIDE. A hoist changes a measured quantity, so the
// instinct is to check the measurement — but nothing in this repository pins
// an expected TIME, and there is no reason it should: a time is a property of
// the machine that ran it. And the one measured quantity a hoisted allocation
// certainly moves is not in the snapshot at all:
// tools/benchrunner/main.go's `bench` struct stores `name`, `nsMin`, `mbps`
// and an error, and nothing else — no `allocs/op`, no `B/op`, though bench/
// calls `b.ReportAllocs()`. There is no number in the tree that a hoist moves
// and a pin holds, so the pin has to be on the source.
//
// WHAT IT COSTS, STATED. Any edit to any benchmark body is red until it is
// re-pinned here — 147 closures over 42 functions, which is every
// sub-benchmark bench/ runs. That is the same contract benchTableNonLiterals
// already carries one table over, where whole func literals are pinned as
// source text for the same reason: the alternative is an edit that moves a
// published bar and is reported by nothing. `benchRunCallSites` counts the
// same 147 sites and would catch a closure being ADDED or REMOVED; it says
// nothing about what is inside one.
var benchRunClosureBodies = map[string][]string{
	"b_test.go:BenchmarkGetField": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { f, err := jsonparser.GetFloat(data, \"meta\", \"total\") if err != nil { b.Fatal(err) } sinkF = f } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var m map[string]any if err := gojson.Unmarshal(data, &m); err != nil { b.Fatal(err) } sinkF = m[\"meta\"].(map[string]any)[\"total\"].(float64) } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var m map[string]any if err := sonic.Unmarshal(data, &m); err != nil { b.Fatal(err) } sinkF = m[\"meta\"].(map[string]any)[\"total\"].(float64) } }",
		"1x { b.SetBytes(int64(len(data))) var reuse *msj.ParsedJson for b.Loop() { pj, err := msj.Parse(data, reuse) if err != nil { b.Fatal(err) } reuse = pj it := pj.Iter() it.Advance() e, err := it.FindElement(nil, \"meta\", \"total\") if err != nil { b.Fatal(err) } f, _ := e.Iter.Float() sinkF = f } }",
		"1x { var p fastjson.Parser b.SetBytes(int64(len(data))) for b.Loop() { v, err := p.ParseBytes(data) if err != nil { b.Fatal(err) } sinkF = v.GetFloat64(\"meta\", \"total\") } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { doc, err := p.Scan(data) if err != nil { b.Fatal(err) } sinkF = doc.Get(\"meta\", \"total\").Float() } }",
	},
	"canada_struct_test.go:BenchmarkUnmarshalCanadaStruct": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v canadaFC if err := f(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"coldstart_test.go:BenchmarkColdStartUnmarshal": {
		"1x { i := 0 for b.Loop() { v := reflect.New(coldType(i)).Interface() i++ if err := l.f(coldDoc, v); err != nil { b.Fatal(err) } } }",
	},
	"corpus_test.go:BenchmarkCorpus": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !gjson.Valid(s) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := gojson.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := json.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := sonic.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { if !msj.SupportedCPU() { b.Skip(\"no AVX2\") } b.SetBytes(int64(len(data))) var reuse *msj.ParsedJson for b.Loop() { pj, err := msj.Parse(data, reuse) if err != nil { b.Fatal(err) } reuse = pj } }",
		"1x { var p fastjson.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.ParseBytes(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Parse(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Scan(data); err != nil { b.Fatal(err) } } }",
	},
	"cpp_peer_test.go:BenchmarkCPPPeer": {"1x { data := cppPeerData(b, name) want := cppPeerVerify(b, data) warmup := uint64(1) if value := os.Getenv(\"SIMDJSON_CPP_PEER_WARMUP\"); value != \"\" { var err error warmup, err = strconv.ParseUint(value, 10, 32) if err != nil { b.Fatal(err) } } var p ours.Parser var doc *ours.Doc var err error expected := uint64(want.Kind) switch op { case \"walk\": doc, err = p.Parse(data) expected = want.Nodes case \"consume\": expected = want.Checksum case \"lookup\": var value int64 value, err = cppPeerLookupReference(data) expected = uint64(value) } if err != nil { b.Fatal(err) } operation := func() uint64 { switch op { case \"walk\": return cppPeerWalk(doc.Root()) case \"lookup\": d, err := p.Scan(data) if err != nil { b.Fatal(err) } value := d.Get(\"search_metadata\", \"count\") if value.Kind() != ours.Number { b.Fatal(\"missing integer search_metadata.count\") } return uint64(value.Int()) default: d, err := p.Parse(data) if err != nil { b.Fatal(err) } if op == \"consume\" { return cppPeerConsume(d.Root()) } return uint64(d.Root().Kind()) } } for range warmup { if got := operation(); got != expected { b.Fatalf(\"warmup result %016x, want %016x\", got, expected) } } b.SetBytes(int64(len(data))) b.ReportAllocs() var sink uint64 for b.Loop() { sink += operation() } if sink != expected*uint64(b.N) { b.Fatalf(\"result sink %016x, want %016x\", sink, expected*uint64(b.N)) } b.ReportMetric(float64(uint32(expected)), \"checksum_lo\") b.ReportMetric(float64(uint32(expected>>32)), \"checksum_hi\") b.ReportMetric(float64(want.Nodes), \"nodes\") b.ReportMetric(float64(warmup), \"warmup\") }"},
	"decode_rows_test.go:benchAll": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { v := mk() if err := f(data, v); err != nil { b.Fatal(err) } } }",
	},
	"easyjson_rows_test.go:BenchmarkEasyjson": {
		"1x { b.SetBytes(int64(len(canada))) for b.Loop() { var v canadaFC if err := ours.Unmarshal(canada, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(twitter))) for b.Loop() { var v ejSearch if err := easyjson.Unmarshal(twitter, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(twitter))) for b.Loop() { var v tSearch if err := ours.Unmarshal(twitter, &v); err != nil { b.Fatal(err) } } }",
		"1x { out, err := easyjson.Marshal(&ej) if err != nil { b.Fatal(err) } wantOut, err := json.Marshal(&std) if err != nil { b.Fatal(err) } if string(out) != string(wantOut) { b.Fatal(\"easyjson marshal output differs from encoding/json\") } b.SetBytes(int64(len(out))) for b.Loop() { if _, err := easyjson.Marshal(&ej); err != nil { b.Fatal(err) } } }",
		"1x { out, err := ours.Marshal(&std) if err != nil { b.Fatal(err) } b.SetBytes(int64(len(out))) for b.Loop() { if _, err := ours.Marshal(&std); err != nil { b.Fatal(err) } } }",
		"1x { var chk, chk2 ejCanada if err := easyjson.Unmarshal(canada, &chk); err != nil { b.Fatal(err) } if err := json.Unmarshal(canada, &chk2); err != nil { b.Fatal(err) } if !reflect.DeepEqual(chk, chk2) { b.Fatal(\"easyjson and stdlib disagree on canada\") } b.SetBytes(int64(len(canada))) for b.Loop() { var v ejCanada if err := easyjson.Unmarshal(canada, &v); err != nil { b.Fatal(err) } } }",
	},
	"editing_rows_test.go:BenchmarkSetPathRow": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := ours.SetPath(data, c.path, c.val); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := sjson.SetBytes(data, c.spath, c.val); err != nil { b.Fatal(err) } } }",
	},
	"fair_test.go:BenchmarkAccessShape": {
		"1x { for b.Loop() { f, _ := jsonparser.GetFloat(data, \"meta\", \"total\") sinkF = f } }",
		"1x { for b.Loop() { f, _ := jsonparser.GetFloat(data, lastKeys...) sinkF = f } }",
		"1x { for b.Loop() { sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { for b.Loop() { sinkF = gjson.Get(s, lastPath).Float() } }",
		"1x { for b.Loop() { var sum float64 gjson.Get(s, \"items\").ForEach(func(_, v gjson.Result) bool { sum += v.Get(\"score\").Float() return true }) sinkF = sum } }",
		"1x { for b.Loop() { var sum float64 jsonparser.ArrayEach(data, func(v []byte, _ jsonparser.ValueType, _ int, _ error) { f, _ := jsonparser.GetFloat(v, \"score\") sum += f }, \"items\") sinkF = sum } }",
		"1x { var p ours.Parser for b.Loop() { doc, _ := p.Scan(data) sinkF = doc.Get(\"items\").Index(n - 1).Key(\"nested\").Key(\"x\").Float() } }",
		"1x { var p ours.Parser for b.Loop() { doc, _ := p.Scan(data) sinkF = doc.Get(\"meta\", \"total\").Float() } }",
		"1x { var p ours.Parser for b.Loop() { doc, _ := p.Scan(data) var sum float64 doc.Get(\"items\").ForEach(func(v ours.Value) bool { sum += v.Key(\"score\").Float() return true }) sinkF = sum } }",
	},
	"fairer_test.go:BenchmarkEquivalentWork": {
		"1x { for b.Loop() { if !gjson.Valid(s) { b.Fatal(\"invalid\") } sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { for b.Loop() { sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { var p ours.Parser for b.Loop() { doc, _ := p.Scan(data) sinkF = doc.Get(\"meta\", \"total\").Float() } }",
		"1x { var p ours.Parser for b.Loop() { doc, err := p.Parse(data) if err != nil { b.Fatal(err) } sinkF = doc.Get(\"meta\", \"total\").Float() } }",
	},
	"genrow_test.go:BenchmarkMarshalStructGenerated": {
		"1x { b.SetBytes(int64(len(out))) for b.Loop() { if _, err := ours.Marshal(g); err != nil { b.Fatal(err) } } }",
		"1x { buf := make([]byte, 0, len(out)) b.SetBytes(int64(len(out))) for b.Loop() { var err error buf, err = ours.MarshalTo(buf[:0], g) if err != nil { b.Fatal(err) } } }",
	},
	"getpath_rows_test.go:BenchmarkWidgetGet": {
		"1x { d, err := ours.Parse(widgetFixture) if err != nil { b.Fatal(err) } i := 0 for b.Loop() { v := d.Path(widgetPaths[i%3]) i++ if !v.Exists() { b.Fatal(\"missing\") } } }",
		"1x { i := 0 for b.Loop() { r := gjson.GetBytes(widgetFixture, widgetPaths[i%3]) i++ if !r.Exists() { b.Fatal(\"missing\") } } }",
		"1x { i := 0 for b.Loop() { v := ours.GetPath(widgetFixture, widgetPaths[i%3]) i++ if !v.Exists() { b.Fatal(\"missing\") } } }",
		"1x { keys := [][]string{ {\"widget\", \"window\", \"name\"}, {\"widget\", \"image\", \"hOffset\"}, {\"widget\", \"text\", \"onMouseUp\"}, } i := 0 for b.Loop() { _, _, _, err := jsonparser.Get(widgetFixture, keys[i%3]...) i++ if err != nil { b.Fatal(err) } } }",
		"1x { many := [][]string{ {\"widget\", \"window\", \"name\"}, {\"widget\", \"image\", \"hOffset\"}, {\"widget\", \"text\", \"onMouseUp\"}, } for b.Loop() { vs := ours.GetMany(widgetFixture, many...) if len(vs) != 3 { b.Fatal(\"missing\") } } }",
		"1x { var p fastjson.Parser segs := [][]string{ {\"widget\", \"window\", \"name\"}, {\"widget\", \"image\", \"hOffset\"}, {\"widget\", \"text\", \"onMouseUp\"}, } i := 0 for b.Loop() { v, err := p.ParseBytes(widgetFixture) if err != nil { b.Fatal(err) } if v.Get(segs[i%3]...) == nil { b.Fatal(\"missing\") } i++ } }",
	},
	"handwritten_test.go:BenchmarkHandwritten": {
		"1x { for b.Loop() { buf = appendSearch(buf[:0], &v) } }",
		"1x { for b.Loop() { var err error buf, err = ours.MarshalTo(buf[:0], v) if err != nil { b.Fatal(err) } } }",
	},
	"jsonv2_test.go:BenchmarkJSONv2Native": {
		"1x { b.SetBytes(int64(len(canada))) for b.Loop() { var v canadaFC if err := jsonv2.Unmarshal(canada, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(citm))) for b.Loop() { var v citmDoc if err := jsonv2.Unmarshal(citm, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(twitter))) for b.Loop() { var v tSearch if err := jsonv2.Unmarshal(twitter, &v); err != nil { b.Fatal(err) } } }",
		"1x { var v tSearch if err := jsonv2.Unmarshal(twitter, &v); err != nil { b.Fatal(err) } out, err := jsonv2.Marshal(&v) if err != nil { b.Fatal(err) } b.SetBytes(int64(len(out))) for b.Loop() { if _, err := jsonv2.Marshal(&v); err != nil { b.Fatal(err) } } }",
	},
	"maps_test.go:BenchmarkMarshalMap": {
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := gojson.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := json.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := ours.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := sonic.ConfigStd.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := sonic.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(want))) for b.Loop() { if _, err := unsorted.Marshal(v); err != nil { b.Fatal(err) } } }",
	},
	"marshal_test.go:BenchmarkMarshalStruct": {
		"1x { b.SetBytes(int64(len(a))) for b.Loop() { if _, err := gojson.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(a))) for b.Loop() { if _, err := json.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(a))) for b.Loop() { if _, err := ours.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(a))) for b.Loop() { if _, err := ours.Std.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(a))) for b.Loop() { if _, err := sonic.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { buf := make([]byte, 0, len(a)) b.SetBytes(int64(len(a))) for b.Loop() { var err error buf, err = opt.MarshalTo(buf[:0], v) if err != nil { b.Fatal(err) } } }",
		"1x { buf := make([]byte, 0, len(a)) b.SetBytes(int64(len(a))) for b.Loop() { var err error buf, err = ours.Fast.MarshalTo(buf[:0], v) if err != nil { b.Fatal(err) } } }",
		"1x { buf := make([]byte, 0, len(a)) b.SetBytes(int64(len(a))) for b.Loop() { var err error buf, err = ours.MarshalTo(buf[:0], v) if err != nil { b.Fatal(err) } } }",
		"1x { s, err := jsoniterStd.Marshal(v) if err != nil { b.Fatal(err) } if string(s) != string(c) { b.Fatal(\"jsoniter compat config still differs from encoding/json\") } b.SetBytes(int64(len(a))) for b.Loop() { if _, err := jsoniterStd.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { s, err := segjson.Marshal(v) if err != nil { b.Fatal(err) } if string(s) != string(c) { b.Fatal(\"segmentio still differs from encoding/json\") } b.SetBytes(int64(len(a))) for b.Loop() { if _, err := segjson.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { s, err := sonic.ConfigStd.Marshal(v) if err != nil { b.Fatal(err) } if string(s) != string(c) { b.Fatal(\"sonic ConfigStd still differs from encoding/json\") } b.SetBytes(int64(len(a))) for b.Loop() { if _, err := sonic.ConfigStd.Marshal(v); err != nil { b.Fatal(err) } } }",
	},
	"marshalindent_row_test.go:BenchmarkMarshalIndentRow": {
		"1x { out, err := f() if err != nil { b.Fatal(err) } if string(out) != string(want) { b.Fatalf(\"%s differs from encoding/json\", name) } b.SetBytes(int64(len(out))) for b.Loop() { if _, err := f(); err != nil { b.Fatal(err) } } }",
	},
	"parallel_curve_test.go:BenchmarkParallelTwitterStruct": {
		"1x { b.SetBytes(int64(len(data))) b.RunParallel(func(pb *testing.PB) { for pb.Next() { var v tSearch if err := l.f(data, &v); err != nil { b.Fatal(err) } } }) }",
	},
	"readme_test.go:BenchmarkReadme": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { f, err := jsonparser.GetFloat(data, \"meta\", \"total\") if err != nil { b.Fatal(err) } sinkF = f } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !gjson.Valid(s) { b.Fatal(\"invalid\") } sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var m map[string]any if err := gojson.Unmarshal(data, &m); err != nil { b.Fatal(err) } sinkF = m[\"meta\"].(map[string]any)[\"total\"].(float64) } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var m map[string]any if err := json.Unmarshal(data, &m); err != nil { b.Fatal(err) } sinkF = m[\"meta\"].(map[string]any)[\"total\"].(float64) } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var m map[string]any if err := sonic.Unmarshal(data, &m); err != nil { b.Fatal(err) } sinkF = m[\"meta\"].(map[string]any)[\"total\"].(float64) } }",
		"1x { if !msj.SupportedCPU() { b.Skip(\"no AVX2\") } b.SetBytes(int64(len(data))) var reuse *msj.ParsedJson for b.Loop() { pj, err := msj.Parse(data, reuse) if err != nil { b.Fatal(err) } reuse = pj it := pj.Iter() it.Advance() e, err := it.FindElement(nil, \"meta\", \"total\") if err != nil { b.Fatal(err) } f, _ := e.Iter.Float() sinkF = f } }",
		"1x { var p fastjson.Parser b.SetBytes(int64(len(data))) for b.Loop() { v, err := p.ParseBytes(data) if err != nil { b.Fatal(err) } sinkF = v.GetFloat64(\"meta\", \"total\") } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { doc, err := p.Parse(data) if err != nil { b.Fatal(err) } sinkF = doc.Get(\"meta\", \"total\").Float() } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { doc, err := p.Scan(data) if err != nil { b.Fatal(err) } sinkF = doc.Get(\"meta\", \"total\").Float() } }",
	},
	"reuse_test.go:BenchmarkRepeatedLookups": {
		"1x { for b.Loop() { r := gjson.Parse(s) var sum float64 for _, p := range paths { sum += r.Get(p).Float() } sinkF = sum } }",
		"1x { for b.Loop() { var sum float64 for _, p := range paths { sum += gjson.Get(s, p).Float() } sinkF = sum } }",
		"1x { var p ours.Parser for b.Loop() { doc, _ := p.Scan(data) items := doc.Get(\"items\") var sum float64 for _, j := range idx { sum += items.Index(j).Key(\"score\").Float() } sinkF = sum } }",
	},
	"scale_test.go:BenchmarkScale": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !goccyValidIsADecode(data) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !json.Valid(data) { b.Fatal(\"invalid\") } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Parse(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Scan(data); err != nil { b.Fatal(err) } } }",
	},
	"scan_test.go:BenchmarkEscapeScan": {
		"1x { for b.Loop() { sinkN2 = simd.IndexAny(s, \"\\\"\\\\<>&\") } }",
		"1x { for b.Loop() { sinkN2 = wordScan(s) } }",
	},
	"selectivity_test.go:BenchmarkArrayDepth": {
		"1x { b.SetBytes(int64(len(data))) b.ReportAllocs() for b.Loop() { var v any if err := l.f(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"selectivity_test.go:BenchmarkArrayDepthValid": {
		"1x { b.SetBytes(int64(len(data))) b.ReportAllocs() for b.Loop() { if !l.f(data) { b.Fatal(\"invalid\") } } }",
	},
	"selectivity_test.go:BenchmarkDepth": {
		"1x { b.SetBytes(int64(len(data))) b.ReportAllocs() for b.Loop() { var v any if err := l.f(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"selectivity_test.go:BenchmarkDepthValid": {
		"1x { b.SetBytes(int64(len(data))) b.ReportAllocs() for b.Loop() { if !l.f(data) { b.Fatal(\"invalid\") } } }",
	},
	"selectivity_test.go:BenchmarkSelectivity": {
		"1x { b.SetBytes(int64(len(data))) b.ReportAllocs() for b.Loop() { var v selNarrow if err := l.f(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"shapes_test.go:BenchmarkShapeDecodeMap": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := l.f(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"shapes_test.go:BenchmarkShapeValid": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !l.f(data) { b.Fatal(\"invalid\") } } }",
	},
	"small_test.go:BenchmarkSmall": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !goccyValidIsADecode(data) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !json.Valid(data) { b.Fatal(\"invalid\") } } }",
		"1x { if !msj.SupportedCPU() { b.Skip(\"no AVX2\") } b.SetBytes(int64(len(data))) var reuse *msj.ParsedJson for b.Loop() { pj, err := msj.Parse(data, reuse) if err != nil { b.Fatal(err) } reuse = pj } }",
		"1x { var p fastjson.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.ParseBytes(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Parse(data); err != nil { b.Fatal(err) } } }",
	},
	"sml_rows_test.go:BenchmarkSMLMarshal": {
		"1x { b.SetBytes(int64(len(want))) b.ReportAllocs() for b.Loop() { if _, err := l.f(v); err != nil { b.Fatal(err) } } }",
	},
	"sml_rows_test.go:BenchmarkSMLUnmarshal": {
		"1x { b.SetBytes(int64(len(c.data))) b.ReportAllocs() for b.Loop() { v := c.mk() if err := l.f(c.data, v); err != nil { b.Fatal(err) } } }",
	},
	"sorted_test.go:BenchmarkMarshalDecoded": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := gojson.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := json.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := ours.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := sonic.ConfigStd.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := sonic.Marshal(v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if _, err := unsorted.Marshal(v); err != nil { b.Fatal(err) } } }",
	},
	"stream_test.go:BenchmarkStreamDecode": {
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := goccy.NewDecoder(bytes.NewReader(data)) for { var r srow if err := d.Decode(&r); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := ours.NewDecoder(bytes.NewReader(data)) for { var r srow if err := d.Decode(&r); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := sonic.ConfigStd.NewDecoder(bytes.NewReader(data)) for { var r srow if err := d.Decode(&r); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := stdjson.NewDecoder(bytes.NewReader(data)) for { var r srow if err := d.Decode(&r); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
	},
	"stream_test.go:BenchmarkStreamEncode": {
		"1x { for i := 0; i < b.N; i++ { var buf bytes.Buffer e := mk(&buf) for j := range rows { if err := e.Encode(rows[j]); err != nil { b.Fatal(err) } } b.SetBytes(int64(buf.Len())) } }",
	},
	"stream_test.go:BenchmarkStreamShapes": {
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := goccy.NewDecoder(bytes.NewReader(data)) for { var v any if err := d.Decode(&v); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := ours.NewDecoder(bytes.NewReader(data)) for { var v any if err := d.Decode(&v); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := sonic.ConfigStd.NewDecoder(bytes.NewReader(data)) for { var v any if err := d.Decode(&v); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := stdjson.NewDecoder(bytes.NewReader(data)) for { var v any if err := d.Decode(&v); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
	},
	"streamlong_test.go:BenchmarkStreamDecodeLong": {
		"1x { b.SetBytes(int64(len(data))) for i := 0; i < b.N; i++ { d := ours.NewDecoder(bytes.NewReader(data)) for { var r lrow if err := d.Decode(&r); err != nil { if err == io.EOF { break } b.Fatal(err) } } } }",
	},
	"struct_test.go:BenchmarkUnmarshalScanned": {
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { d, err := p.Parse(data) if err != nil { b.Fatal(err) } var v tSearch if err := d.Unmarshal(&v); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { d, err := p.Scan(data) if err != nil { b.Fatal(err) } var v tSearch if err := d.Unmarshal(&v); err != nil { b.Fatal(err) } } }",
	},
	"struct_test.go:BenchmarkUnmarshalStruct": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v tSearch if err := gojson.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v tSearch if err := json.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v tSearch if err := ours.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v tSearch if err := sonic.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"text_test.go:BenchmarkTextOps": {
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { buf.Reset() if err := ours.Compact(&buf, src); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { buf.Reset() if err := ours.Indent(&buf, src, \"\", \" \"); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { buf.Reset() if err := stdjson.Compact(&buf, src); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { buf.Reset() if err := stdjson.Indent(&buf, src, \"\", \" \"); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { if !goccyValidIsADecode(src) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { if !ours.Valid(src) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { if !sonic.Valid(src) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(src))) for i := 0; i < b.N; i++ { if !stdjson.Valid(src) { b.Fatal(\"invalid\") } } }",
	},
	"unmarshal_test.go:BenchmarkUnmarshalAny": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := gojson.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := json.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := ours.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { var v any if err := sonic.Unmarshal(data, &v); err != nil { b.Fatal(err) } } }",
	},
	"utf8_test.go:BenchmarkValidUTF8": {
		"1x { for b.Loop() { sinkB = simd.ValidUTF8(tc.s) } }",
		"1x { for b.Loop() { sinkB = utf8.ValidString(tc.s) } }",
	},
	"why_test.go:BenchmarkWhy": {
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { if !gjson.Valid(s) { b.Fatal(\"invalid\") } } }",
		"1x { b.SetBytes(int64(len(data))) for b.Loop() { sinkF = gjson.Get(s, \"meta.total\").Float() } }",
		"1x { for b.Loop() { for i := 0; i < q; i++ { sinkF = gjson.Get(s, fmt.Sprintf(\"items.%d.score\", i%n)).Float() } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Parse(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser b.SetBytes(int64(len(data))) for b.Loop() { if _, err := p.Scan(data); err != nil { b.Fatal(err) } } }",
		"1x { var p ours.Parser for b.Loop() { doc, err := p.Scan(data) if err != nil { b.Fatal(err) } items := doc.Get(\"items\") for i := 0; i < q; i++ { sinkF = items.Index(i % n).Key(\"score\").Float() } } }",
	},
}

// EVERY `b.Run` CLOSURE BODY IN bench/ IS PINNED.
//
// The mirror of TestEverySetBytesDivisorInBenchIsPinned, over the other of the
// two numbers a bar is made of. See benchRunClosureBodies.
func TestEveryBenchRunClosureBodyIsPinned(t *testing.T) {
	h := harvestBench(t)
	if len(h.runBodies) == 0 {
		t.Fatal("no b.Run closure harvested from bench/; every bar on every " +
			"figure is one of these bodies, so this gate has nothing to read " +
			"and must not pass vacuously")
	}
	for k, got := range h.runBodies {
		want, ok := benchRunClosureBodies[k]
		if !ok {
			t.Errorf("%s runs sub-benchmarks and has no entry in "+
				"benchRunClosureBodies: %q. What is inside a b.Run closure is "+
				"the work every bar in that group measures; a figure drawn "+
				"from it says nothing about which work it was", k, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: harvested %d distinct closure bodies, pinned %d — a "+
				"sub-benchmark was added, removed, or two of them stopped "+
				"being spelled the same way.\nharvested %q\npinned %q",
				k, len(got), len(want), got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: what a sub-benchmark MEASURES changed.\n"+
					"harvested %q\npinned    %q\nMoving a statement across "+
					"the `b.Loop()` boundary — a `c.mk()` out of the loop, an "+
					"allocation into the setup — makes the bar taller with "+
					"the divisor untouched, and no ratio figure and no "+
					"snapshot disagrees with it: record it in docs/wrong.md "+
					"and re-render", k, got[i], want[i])
				break
			}
		}
	}
	for k := range benchRunClosureBodies {
		if _, ok := h.runBodies[k]; !ok {
			t.Errorf("benchRunClosureBodies pins %s and bench/ runs no "+
				"sub-benchmark there; the function was renamed or deleted, or "+
				"its b.Run calls were removed — in which case its bars are "+
				"gone from every figure they were drawn on. It is also what a "+
				"scope-blind `b` shadow anywhere in the function looks like "+
				"from here: see testingIdentsIn", k)
		}
	}
}

// THE SNAPSHOT'S TWO COLUMNS, MULTIPLIED BACK OUT, ARE THE PINNED FIXTURE.
//
// Go prints `MB/s` as `Bytes * 1e3 / nsPerOp`, both sides computed from one
// `r.T` and one `r.N`, so `mbps * nsMin / 1000` recovers exactly the number the
// benchmark handed to SetBytes. benchFixtureBytes says what that number should
// be. This is the check that ties the SOURCE half to the FIGURES: without it
// benchThroughputDivisors is a pin on a string, and with it the string is known
// to be the divisor the committed figures were drawn with.
func TestSnapshotThroughputDividesByThePinnedFixture(t *testing.T) {
	h := harvestBench(t)
	// The resolution is derived from bench/ and pinned in both directions, so
	// a divisor that stops resolving — which is exactly what the `n := …;
	// n *= 4` twin does to it — is red as a pin with nothing under it.
	derived := map[string][]string{}
	for fn, labels := range h.divisors {
		for label, key := range labels {
			shown := label
			if shown == "" {
				shown = "*"
			}
			derived[fn] = append(derived[fn], shown+" -> "+key)
		}
		sort.Strings(derived[fn])
	}
	for fn, got := range derived {
		want, ok := benchFixtureThroughput[fn]
		if !ok {
			t.Errorf("%s divides its throughput by a fixture benchFixtureBytes "+
				"pins and has no entry in benchFixtureThroughput: %q", fn, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: resolved %q, pinned %q — a row was added or removed, "+
				"or a divisor stopped resolving to a pinned fixture", fn, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: resolved %q, pinned %q — a throughput row now "+
					"divides by a different fixture", fn, got, want)
				break
			}
		}
	}
	for fn := range benchFixtureThroughput {
		if _, ok := derived[fn]; !ok {
			t.Errorf("benchFixtureThroughput pins %s and nothing in bench/ "+
				"resolves to a pinned fixture there any more. A divisor this "+
				"walk cannot read is a divisor nothing checks: `n := "+
				"int64(len(c.data)); if l.name == \"ours\" { n *= 4 }; "+
				"b.SetBytes(n)` is exactly that shape, and it puts a 4x bar on "+
				"one library alone. Two other causes reach this line without "+
				"any divisor having moved, and both are false positives by "+
				"design: the SetBytes receiver being shadowed anywhere in the "+
				"function (`b := b`, `switch b := x.(type)`, `select { case b "+
				":= <-ch: }`), which is scope-blind on purpose — see "+
				"testingIdentsIn; and the divisor's own root being rebound "+
				"between the range clause and the b.Run, which stops it "+
				"resolving rather than resolving it wrongly — see nameBinding", fn)
		}
	}

	// AND THE NUMBER IN THE SNAPSHOT IS THE NUMBER THE SOURCE SAYS.
	checked := 0
	runs := snapshotRuns(t)
	paths := make([]string, 0, len(runs))
	for p := range runs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, snapPath := range paths {
		r := runs[snapPath]
		snap := filepath.Base(snapPath)
		for fn, labels := range h.divisors {
			// `fn` is the FUNCTION name and a benchmark function's name already
			// begins with "Benchmark"; the snapshot's names are that name and
			// its sub-benchmarks.
			seen := map[string]int{}
			rows := 0
			for _, b := range r.Benches {
				if b.Name != fn && !strings.HasPrefix(b.Name, fn+"/") {
					continue
				}
				rows++
				sub := strings.TrimPrefix(strings.TrimPrefix(b.Name, fn), "/")
				var match []string
				for label := range labels {
					if label == "" {
						match = append(match, "")
						continue
					}
					for _, seg := range strings.Split(sub, "/") {
						if seg == label {
							match = append(match, label)
							break
						}
					}
				}
				if len(match) != 1 {
					t.Errorf("%s: %s matches %d of %s's row labels %v; the "+
						"resolution is ambiguous, and a throughput check that "+
						"cannot say which document a bar divides by is checking "+
						"nothing", snap, b.Name, len(match), fn, sortedKeysOf(labels))
					continue
				}
				label := match[0]
				seen[label]++
				pin, ok := benchFixtureBytes[labels[label]]
				if !ok {
					t.Errorf("%s: %s resolves to fixture %q and "+
						"benchFixtureBytes does not pin it", snap, b.Name, labels[label])
					continue
				}
				want, ok := fixturePinBytes(pin)
				if !ok || want == 0 {
					t.Errorf("benchFixtureBytes[%q] = %q, which carries no byte "+
						"count this check can read", labels[label], pin)
					continue
				}
				if b.Mbps == 0 {
					t.Errorf("%s: %s has no MB/s and bench/ calls b.SetBytes in "+
						"%s. A row with no MB/s is a row with no bar on any "+
						"*-throughput figure", snap, b.Name, fn)
					continue
				}
				// THE WINDOW PRINTING LEAVES, NOT A BAND CHOSEN TO FIT.
				// snapshotByteWindow is derived from prettyPrint's bands and
				// `%7.2f`; over the 36 rows this reads, the tightest fit is
				// BenchmarkSMLUnmarshal/medium/goccy in compare-2026-08-08 at
				// [2327.5002, 2329.0840] against a pinned 2329 — 0.030% out,
				// and inside. The 1% band it replaces was twenty times its own
				// derivation; see benchImpossibleSnapshotRows.
				lo, hi := snapshotByteWindow(b.NsMin, b.Mbps)
				if float64(want) < lo || float64(want) > hi {
					t.Errorf("%s: %s reports %g MB/s at %g ns, which no "+
						"SetBytes value outside [%.4f, %.4f] can produce, and "+
						"%s pins %d. The bar on the throughput figure divides "+
						"by whatever the benchmark handed to SetBytes, so the "+
						"two disagreeing means the figure was drawn with a "+
						"divisor the source does not claim", snap, b.Name,
						b.Mbps, b.NsMin, lo, hi, labels[label], want)
					continue
				}
				checked++
			}
			// A BENCHMARK NEWER THAN THE FROZEN SNAPSHOT IS NOT A DEFECT.
			// docs/bench/compare-*.json is re-rendered by `make bench-suite`,
			// which is minutes on a quiet machine; a benchmark added between
			// two of those runs is in bench/ and in no snapshot, and holding
			// that red would make this gate block correct work. So the label
			// coverage check runs only where the benchmark is IN the snapshot
			// at all, and what it catches there is one row of a case table
			// disappearing while its siblings stayed. The cost, stated: a
			// benchmark that exists in no committed snapshot has no numeric
			// check on its divisor until the next re-render, and
			// benchThroughputDivisors is the whole of its cover until then.
			// The global `checked` counter below is what keeps the gate from
			// going quiet altogether.
			if rows == 0 {
				continue
			}
			for label := range labels {
				if seen[label] == 0 {
					t.Errorf("%s: %s has rows in this snapshot and none of them "+
						"carries the label %q, which bench/ resolves to a "+
						"fixture. One row of a case table left the figure while "+
						"its siblings stayed", snap, fn, label)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no snapshot row was checked against a pinned fixture size; " +
			"this half of the gate read nothing and must not pass vacuously")
	}
}

// sortedKeysOf renders a label set for a failure message.
func sortedKeysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// EVERY IMPORT IN bench/ IS EITHER A JSON LIBRARY OR SAYS WHY IT IS NOT.
//
// benchLibraryRoots decides which selector chains benchLibraryEntryPoints ever
// sees, and it decided by allowlist with nothing checking the allowlist. A
// competitor imported under a root that is not in the map produces no chain,
// no pin and no report — the same silent-skip shape as the dropped `.Run`
// receiver and the dropped table element, one level further out. Measured on
// the tree: `jsonv2` (encoding/json/v2) is the whole of `bench/jsonv2_test.go`
// and that file had no benchLibraryEntryPoints row at all, and `jlexer` and
// `jwriter` are easyjson's generated lexer and writer.
//
// Both directions. An identifier in neither map is red, so a new competitor
// has to be classified; a key in either map that bench/ does not import is red,
// so a root cannot outlive the import it was written for.
func TestEveryImportInBenchIsClassified(t *testing.T) {
	h := harvestBench(t)
	if len(h.imports) == 0 {
		t.Fatal("no imports harvested from bench/; this gate has nothing to " +
			"read and must not pass vacuously")
	}
	if len(h.importDup) > 0 {
		t.Errorf("one import identifier bound to TWO paths: %v. Go accepts "+
			"that across two files of one package, and both classification "+
			"maps here are keyed by identifier alone — so the second path is "+
			"measured under the first one's classification", h.importDup)
	}
	for name, path := range h.imports {
		if want, ok := benchImportPaths[name]; !ok {
			t.Errorf("bench/ imports %q (%s) and benchImportPaths does not "+
				"pin it; an identifier is a name the importing file chooses, "+
				"and nothing else here holds it to a path", name, path)
		} else if want != path {
			t.Errorf("import %q is bound to %s and benchImportPaths pins %s. "+
				"A classified identifier now names a different package: its "+
				"calls are measured under the old classification, and if the "+
				"old one said `not a JSON library` they are measured under no "+
				"label at all", name, path, want)
		}
		_, isLib := benchLibraryRoots[name]
		_, isOther := benchNonLibraryImports[name]
		switch {
		case isLib && isOther:
			t.Errorf("import %q (%s) is in BOTH benchLibraryRoots and "+
				"benchNonLibraryImports; one of them says its calls are "+
				"measurements and the other says they are not", name, path)
		case !isLib && !isOther:
			t.Errorf("bench/ imports %q (%s) and neither benchLibraryRoots nor "+
				"benchNonLibraryImports names it. If it is a JSON library its "+
				"entry points are invisible to benchLibraryEntryPoints, which "+
				"is how a benchmark changes what it calls under an unchanged "+
				"label", name, path)
		}
	}
	for name := range benchLibraryRoots {
		if _, ok := h.imports[name]; !ok {
			t.Errorf("benchLibraryRoots names %q and bench/ imports no such "+
				"identifier; a dead root makes the allowlist look wider than "+
				"it is", name)
		}
	}
	for name := range benchNonLibraryImports {
		if _, ok := h.imports[name]; !ok {
			t.Errorf("benchNonLibraryImports names %q and bench/ imports no "+
				"such identifier; a stale exemption is a hole in this gate", name)
		}
	}
	for name, path := range benchImportPaths {
		if _, ok := h.imports[name]; !ok {
			t.Errorf("benchImportPaths pins %q (%s) and bench/ imports no such "+
				"identifier; a stale binding is a hole in this gate", name, path)
		}
	}
}

// THE CONFIGURATION UNDER EVERY LABEL, PINNED PER FILE.
//
// Every other gate in this file is about NAMES: which cell a row lands in,
// what the legend says, which benchmark a bar is drawn from. None of them can
// see a benchmark keep its label and change what it calls. Measured, RC=0
// through `make test-nested`, `make vet-vs` and every mapper test:
//
//	bench/shapes_test.go:31  sonic.ConfigStd.Valid -> sonic.Valid, label "sonic"
//
// The sonic column of validate-ratio.svg and validate-throughput.svg then
// measures a different configuration, under the same X-axis category and the
// same benchmark name. docs/wrong.md already records
// the marshal version of this, where `sonic-std` and `sonic` are two
// configurations sharing one X-axis column — that one is at least two rows; a
// swap under one label is one row that changed meaning.
//
// The pin is the whole selector chain, so `ConfigStd` dropping out of the
// middle is a diff. The table also states, as data, that `text_test.go` calls
// `sonic.Valid` while `shapes_test.go` and `selectivity_test.go` call
// `sonic.ConfigStd.Valid` — which is why map.go routes BenchmarkTextOps to the
// undrawn "text" family instead of letting it collide with the published
// validate cells.
var benchLibraryEntryPoints = map[string][]string{
	"b_test.go":                  {"fastjson.Parser", "gjson.Get", "gojson.Unmarshal", "jsonparser.GetFloat", "msj.Parse", "msj.ParsedJson", "ours.Parser", "sonic.Unmarshal"},
	"canada_struct_test.go":      {"goccy.Unmarshal", "json.Unmarshal", "ours.Unmarshal", "segjson.Unmarshal", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal"},
	"coldstart_test.go":          {"goccy.Unmarshal", "json.Unmarshal", "ours.Unmarshal", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal"},
	"corpus_test.go":             {"fastjson.Parser", "gjson.Valid", "gojson.Unmarshal", "json.Unmarshal", "msj.Parse", "msj.ParsedJson", "msj.SupportedCPU", "ours.Parser", "sonic.Unmarshal"},
	"cpp_peer_test.go":           {"json.Decoder", "json.Delim", "json.Marshal", "json.NewDecoder", "json.Number", "ours.Array", "ours.Bool", "ours.Doc", "ours.Kind", "ours.Null", "ours.Number", "ours.Object", "ours.Parser", "ours.String", "ours.Value"},
	"crosslib_test.go":           {"ours.Unmarshal", "stdjson.Unmarshal"},
	"decode_rows_test.go":        {"goccy.Unmarshal", "json.Unmarshal", "jsoniter.ConfigCompatibleWithStandardLibrary", "ours.Unmarshal", "segjson.Unmarshal", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal"},
	"easyjson_rows_test.go":      {"easyjson.Marshal", "easyjson.Unmarshal", "json.Marshal", "json.Unmarshal", "ours.Marshal", "ours.Unmarshal"},
	"easyjson_types_easyjson.go": {"easyjson.Marshaler", "jlexer.Lexer", "json.RawMessage", "jwriter.NilSliceAsEmpty", "jwriter.Writer"},
	"editing_rows_test.go":       {"json.Marshal", "json.Unmarshal", "ours.SetPath", "sjson.SetBytes"},
	"escdist_test.go":            {"json.Unmarshal"},
	"fair_marshal_test.go":       {"gojson.Marshal", "json.Marshal", "ours.Marshal", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.Marshal"},
	"fair_test.go":               {"gjson.Get", "gjson.Result", "jsonparser.ArrayEach", "jsonparser.GetFloat", "jsonparser.ValueType", "ours.Parser", "ours.Value"},
	"fairer_test.go":             {"gjson.Get", "gjson.Valid", "ours.Parse", "ours.Parser"},
	"genrow_test.go":             {"json.Marshal", "json.Unmarshal", "ours.Marshal", "ours.MarshalTo"},
	"getpath_rows_test.go":       {"fastjson.Parser", "gjson.GetBytes", "gjson.Number", "jsonparser.Get", "ours.GetMany", "ours.GetPath", "ours.Parse"},
	"goccyvalid_test.go":         {"goccy.Valid", "stdjson.Valid"},
	"guards_test.go":             {"msj.SupportedCPU"},
	"handwritten_test.go":        {"json.Marshal", "json.Unmarshal", "ours.MarshalTo"},
	"huge_test.go":               {"json.RawMessage", "json.Unmarshal", "simdjson.Decoder", "simdjson.Delim", "simdjson.NewDecoder"},
	"inputs_test.go":             {"json.Marshal", "json.Valid"},
	"invalid_test.go":            {"gojson.Marshal", "json.Marshal", "ours.Marshal", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.Marshal"},
	// bench/jsonv2_test.go is behind //go:build goexperiment.jsonv2 and
	// go/parser reads it anyway. It had no row here at all until `jsonv2`
	// was added to benchLibraryRoots: an entire competitor, measured by
	// BenchmarkJSONv2Native and make bench-v2, whose entry points were
	// invisible because the allowlist that decides what counts as a library
	// call was itself unchecked.
	"jsonv2_test.go":            {"jsonv2.Marshal", "jsonv2.Unmarshal"},
	"maps_test.go":              {"gojson.Marshal", "json.Marshal", "ours.Marshal", "ours.Options", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.Marshal"},
	"marshal_test.go":           {"gojson.Marshal", "json.Marshal", "json.Unmarshal", "ours.Fast", "ours.Fast.MarshalTo", "ours.Marshal", "ours.MarshalTo", "ours.Options", "ours.Std", "ours.Std.Marshal", "segjson.Marshal", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.Marshal"},
	"marshalindent_row_test.go": {"goccy.MarshalIndent", "json.MarshalIndent", "json.Unmarshal", "ours.MarshalIndent", "segjson.MarshalIndent", "sonic.ConfigStd", "sonic.ConfigStd.MarshalIndent"},
	"parallel_curve_test.go":    {"goccy.Unmarshal", "json.Unmarshal", "ours.Unmarshal", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal"},
	"readme_test.go":            {"fastjson.Parser", "gjson.Get", "gjson.Valid", "gojson.Unmarshal", "json.Unmarshal", "jsonparser.GetFloat", "msj.Parse", "msj.ParsedJson", "msj.SupportedCPU", "ours.Parser", "sonic.Unmarshal"},
	"reuse_test.go":             {"gjson.Get", "gjson.Parse", "ours.Parser"},
	"scale_gen.go":              {"json.RawMessage", "json.Unmarshal"},
	"scale_test.go":             {"json.Valid", "ours.Parser"},
	"selectivity_test.go":       {"goccy.Unmarshal", "json.Unmarshal", "json.Valid", "ours.Unmarshal", "ours.Valid", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal", "sonic.ConfigStd.Valid"},
	"shapes_test.go":            {"goccy.Unmarshal", "json.Unmarshal", "json.Valid", "ours.Unmarshal", "ours.Valid", "sonic.ConfigStd", "sonic.ConfigStd.Unmarshal", "sonic.ConfigStd.Valid"},
	"simdjson_gen.go":           {"simdjson.AppendBool", "simdjson.AppendFloat", "simdjson.AppendInt", "simdjson.AppendString", "simdjson.Options", "simdjson.RegisterEncoder"},
	"small_test.go":             {"fastjson.Parser", "json.Valid", "msj.Parse", "msj.ParsedJson", "msj.SupportedCPU", "ours.Parser"},
	"sml_gen.go":                {"simdjson.AppendInt", "simdjson.AppendString", "simdjson.Options", "simdjson.RegisterEncoder"},
	"sml_rows_test.go":          {"goccy.Marshal", "goccy.Unmarshal", "json.Marshal", "json.Unmarshal", "ours.Marshal", "ours.Unmarshal", "segjson.Marshal", "segjson.Unmarshal", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.ConfigStd.Unmarshal"},
	"sorted_test.go":            {"gojson.Marshal", "json.Marshal", "json.Unmarshal", "ours.Marshal", "ours.Options", "sonic.ConfigStd", "sonic.ConfigStd.Marshal", "sonic.Marshal"},
	"stream_test.go":            {"goccy.NewDecoder", "goccy.NewEncoder", "ours.NewDecoder", "ours.NewEncoder", "ours.Parse", "sonic.ConfigStd", "sonic.ConfigStd.NewDecoder", "sonic.ConfigStd.NewEncoder", "stdjson.NewDecoder", "stdjson.NewEncoder"},
	"streamlong_test.go":        {"ours.NewDecoder", "stdjson.NewEncoder"},
	"struct_test.go":            {"gojson.Unmarshal", "json.Unmarshal", "ours.Parser", "ours.Unmarshal", "sonic.Unmarshal"},
	"text_test.go":              {"ours.Compact", "ours.Indent", "ours.Valid", "sonic.Valid", "stdjson.Compact", "stdjson.Indent", "stdjson.Valid"},
	"unmarshal_test.go":         {"gojson.Unmarshal", "json.Unmarshal", "ours.Unmarshal", "sonic.Unmarshal"},
	"why_test.go":               {"gjson.Get", "gjson.Valid", "ours.Parser"},
}

func TestEveryLibraryEntryPointInBenchIsPinned(t *testing.T) {
	h := harvestBench(t)
	for f, got := range h.entry {
		want, ok := benchLibraryEntryPoints[f]
		if !ok {
			t.Errorf("bench/%s calls library entry points and has no entry in "+
				"benchLibraryEntryPoints: %q", f, got)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("bench/%s: harvested %q, pinned %q", f, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("bench/%s: harvested %q, pinned %q — a benchmark calls "+
					"a different function of the same library. If the label did "+
					"not change with it, a published figure now measures a "+
					"different configuration under the same name", f, got, want)
				break
			}
		}
	}
	for f := range benchLibraryEntryPoints {
		if _, ok := h.entry[f]; !ok {
			t.Errorf("benchLibraryEntryPoints pins bench/%s and the harvest "+
				"found no library call there; the file was renamed or deleted, "+
				"or its measurements moved elsewhere", f)
		}
	}
}
