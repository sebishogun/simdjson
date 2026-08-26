// Command benchchart renders the benchmark snapshot written by benchrunner
// into SVG charts: for each operation family, one ratio chart (every
// library's time as a multiple of this library's, reference line at 1.0) and
// one raw throughput chart in MB/s.
//
// The transparency rule: every library that was measured appears, including
// the rows where another library wins. The ratios are linear, not log —
// grouped bars on a log axis would have no baseline; the table the charts sit
// beside carries the exact numbers.
//
//	go run ./benchchart -in ../docs/bench/compare-2026-08-07.json -out ../docs/figures
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"
	"gonum.org/v1/plot/vg/vgsvg"
)

// run mirrors the benchrunner JSON.
type run struct {
	Machine   string  `json:"machine"`
	GoVersion string  `json:"goVersion"`
	Tier      string  `json:"tier"`
	Date      string  `json:"date"`
	Benches   []bench `json:"benches"`
}

type bench struct {
	Name  string  `json:"name"`
	NsMin float64 `json:"nsMin"`
	Mbps  float64 `json:"mbps,omitempty"`
}

// cell is one library's result on one corpus row.
type cell struct{ ns, mbps float64 }

// chartedFamilies in display order. Everything else classified lands in
// "other" and is carried in the JSON but not drawn.
var chartedFamilies = []string{"parse", "validate", "unmarshal", "marshal", "streaming"}

var familyTitles = map[string]string{
	"parse":     "Parse — time relative to this library",
	"validate":  "Validate — time relative to this library",
	"unmarshal": "Unmarshal into struct — time relative to this library",
	"marshal":   "Marshal — time relative to this library",
	"streaming": "Streaming — time relative to this library",
}

// familyXLabels replaces the x-axis label on a family whose columns need a
// disclosure the figure cannot otherwise carry.
//
// THE ONLY ENTRY IS THE ONE THAT MATTERS. Every `goccy` row that reaches the
// validate family — BenchmarkShapeValid, BenchmarkSmall, BenchmarkDepthValid,
// BenchmarkArrayDepthValid — calls bench/goccyvalid_test.go's
// goccyValidIsADecode, and go-json's `Valid` builds the whole document as
// `interface{}` and throws it away (json.go:352, 1,036 allocations for a
// 1,543-byte document where the other three allocate none). So that column is
// a DECODE drawn in a validation chart.
//
// BenchmarkScale was in that list and feeds nothing. It classifies into the
// validate family and it is not measured: all three committed snapshots carry
// `"skipped":[{"name":"BenchmarkScale","reason":"exceeds -max-discover-sec at
// 1x"}]` and zero BenchmarkScale rows, so no bar on either validate figure
// comes from it. Its names are pinned in
// TestEveryHarnessBenchmarkNameClassifies against the day the runner does
// measure it.
//
// README.md carries a blockquote saying so under validate-ratio.svg. It does
// not carry one under validate-throughput.svg, twenty-three lines lower, and
// an SVG travels on its own the moment anyone links to it. The alternatives
// considered were a per-series footnote the renderer does not have, and
// leaving goccy off the validate chart — which deletes four measured columns
// to fix a caption. This costs one line and no bar moves.
//
// TestGoccyValidReallyIsADecode in bench/ is what keeps this sentence true: it
// fails if go-json's Valid ever stops allocating.
var familyXLabels = map[string]string{
	"validate": "library  (goccy's Valid DECODES the document — see README)",
}

func xLabel(fam string) string {
	if s, ok := familyXLabels[fam]; ok {
		return s
	}
	return "library"
}

// palette is ONE FILL PER SERIES, and there have to be at least as many of
// them as the biggest legend the renderer draws.
//
// It was matplotlib's tab10, ten entries, with `bar.Color =
// palette[i%len(palette)]` behind it — so an eleventh series silently reuses
// the first colour and one swatch names two rows. That is not hypothetical:
// separating every corpus took unmarshal from 17 series to 32 and validate
// from 12 to 24, and on the re-rendered validate-ratio.svg ALL TEN colours
// were doubled — apache_builds/d64 both #1F77B4, array/d16/github_events both
// #FF7F0E, array/d256/gsoc-2018 both #2CA02C, down the whole legend. A reader
// cannot tell which bar is which, which is the same unreadability the blank
// legend swatch was named for.
//
// tab10, then tab20's ten light companions, then the twenty of tab20b: forty
// fills, all distinct, chosen to be distinguishable rather than pretty. The
// first ten are byte-identical to the old palette so a figure whose legend
// fits in ten is drawn in the colours it always was.
// TestThePaletteHasAFillForEverySeries pins both halves: every entry distinct,
// and at least as many entries as the largest series count any committed
// snapshot produces.
var palette = []color.RGBA{
	{R: 0x1f, G: 0x77, B: 0xb4, A: 0xff}, // this
	{R: 0xff, G: 0x7f, B: 0x0e, A: 0xff},
	{R: 0x2c, G: 0xa0, B: 0x2c, A: 0xff},
	{R: 0xd6, G: 0x27, B: 0x28, A: 0xff},
	{R: 0x94, G: 0x67, B: 0xbd, A: 0xff},
	{R: 0x8c, G: 0x56, B: 0x4b, A: 0xff},
	{R: 0xe3, G: 0x77, B: 0xc2, A: 0xff},
	{R: 0x7f, G: 0x7f, B: 0x7f, A: 0xff},
	{R: 0xbc, G: 0xbd, B: 0x22, A: 0xff},
	{R: 0x17, G: 0xbe, B: 0xcf, A: 0xff},
	{R: 0xae, G: 0xc7, B: 0xe8, A: 0xff},
	{R: 0xff, G: 0xbb, B: 0x78, A: 0xff},
	{R: 0x98, G: 0xdf, B: 0x8a, A: 0xff},
	{R: 0xff, G: 0x98, B: 0x96, A: 0xff},
	{R: 0xc5, G: 0xb0, B: 0xd5, A: 0xff},
	{R: 0xc4, G: 0x9c, B: 0x94, A: 0xff},
	{R: 0xf7, G: 0xb6, B: 0xd2, A: 0xff},
	{R: 0xc7, G: 0xc7, B: 0xc7, A: 0xff},
	{R: 0xdb, G: 0xdb, B: 0x8d, A: 0xff},
	{R: 0x9e, G: 0xda, B: 0xe5, A: 0xff},
	{R: 0x39, G: 0x3b, B: 0x79, A: 0xff},
	{R: 0x52, G: 0x54, B: 0xa3, A: 0xff},
	{R: 0x6b, G: 0x6e, B: 0xcf, A: 0xff},
	{R: 0x9c, G: 0x9e, B: 0xde, A: 0xff},
	{R: 0x63, G: 0x79, B: 0x39, A: 0xff},
	{R: 0x8c, G: 0xa2, B: 0x52, A: 0xff},
	{R: 0xb5, G: 0xcf, B: 0x6b, A: 0xff},
	{R: 0xce, G: 0xdb, B: 0x9c, A: 0xff},
	{R: 0x8c, G: 0x6d, B: 0x31, A: 0xff},
	{R: 0xbd, G: 0x9e, B: 0x39, A: 0xff},
	{R: 0xe7, G: 0xba, B: 0x52, A: 0xff},
	{R: 0xe7, G: 0xcb, B: 0x94, A: 0xff},
	{R: 0x84, G: 0x3c, B: 0x39, A: 0xff},
	{R: 0xad, G: 0x49, B: 0x4a, A: 0xff},
	{R: 0xd6, G: 0x61, B: 0x6b, A: 0xff},
	{R: 0xe7, G: 0x96, B: 0x9c, A: 0xff},
	{R: 0x7b, G: 0x41, B: 0x73, A: 0xff},
	{R: 0xa5, G: 0x51, B: 0x94, A: 0xff},
	{R: 0xce, G: 0x6d, B: 0xbd, A: 0xff},
	{R: 0xde, G: 0x9e, B: 0xd6, A: 0xff},
}

func main() {
	in := flag.String("in", "", "benchrunner JSON snapshot")
	out := flag.String("out", "docs/figures", "output directory for SVGs")
	flag.Parse()
	if *in == "" {
		log.Fatal("usage: benchchart -in snapshot.json -out dir")
	}
	data, err := os.ReadFile(*in)
	if err != nil {
		log.Fatal(err)
	}
	var r run
	if err := json.Unmarshal(data, &r); err != nil {
		log.Fatalf("%s: %v", *in, err)
	}
	files, drawn, err := render(r, *out)
	if err != nil {
		log.Fatalf("%s: %v", *in, err)
	}
	// THIS LINE IS THE WHOLE REPORT ANYONE READS AFTER A RENDER, AND IT COUNTED
	// THE WRONG THING. It printed `len(rows)`, which is every family `classify`
	// produced — `other`, `text` and `index` included, none of which is drawn.
	// On compare-2026-08-08.json that is 8, while the command writes 10 files
	// for the 5 charted families. A render that skipped a charted family
	// entirely would have printed 8 just the same. `files` is now always twice
	// `drawn` or the render returned an error: a charted family that cannot
	// draw both of its figures stops the whole render rather than leaving one
	// of the ten in docs/figures from an older snapshot.
	fmt.Printf("wrote %d files for %d of %d charted families to %s\n",
		files, drawn, len(chartedFamilies), *out)
}

// figureNames is EVERY FILE A GOOD RENDER WRITES, and there is no shorter
// list: README.md embeds two figures per charted family and nothing else in
// docs/figures is this command's.
func figureNames() []string {
	names := make([]string, 0, 2*len(chartedFamilies))
	for _, fam := range chartedFamilies {
		names = append(names, fam+"-ratio.svg", fam+"-throughput.svg")
	}
	return names
}

// renameFile is os.Rename behind a name a gate can replace.
//
// placeAll's whole job is what happens when ONE move of ten fails, and there
// is no portable way to make a real os.Rename fail on the sixth call and not
// the fifth. The gate substitutes a counter here; nothing else ever does.
var renameFile = os.Rename

// placeAll moves the ten drawn figures from `tmp` into `out` ALL AT ONCE, or
// puts back exactly what was there.
//
// The loop this replaces was `for _, name := range written { os.Rename(...) }`
// with a `return` inside it, under a comment that said "A failure leaves
// docs/figures exactly as it was". It did not. Failing the 6th of 10 renames:
//
//	render -> files=5 drawn=5 err=rename .../unmarshal-throughput.svg: file exists
//	   parse-ratio NEW  parse-throughput NEW  validate-ratio NEW
//	   validate-throughput NEW  unmarshal-ratio NEW
//	   marshal-ratio OLD  marshal-throughput OLD
//	   streaming-ratio OLD  streaming-throughput OLD
//
// Five new figures beside four old ones, each pair with its own machine and
// its own date in its own title — the exact defect the temp directory was
// added to close, one step further down the same function.
//
// POSIX has no atomic multi-file rename, so this is the two-phase version:
// everything already in `out` under a name this render will write is moved
// ASIDE into a second temp directory first, then the new files are moved in,
// and if any single move fails every move made so far is undone. The window
// where `out` holds a mixture is the time between two renames on one
// directory, not the time it takes to draw ten SVGs.
//
// It also sweeps: a `<family>-ratio.svg` or `<family>-throughput.svg` left
// behind by a family that is no longer charted is moved aside and not put
// back, because a figure nothing re-renders is a figure that keeps its old
// snapshot's date forever.
func placeAll(tmp, out string, want []string) (files int, err error) {
	bak, err := os.MkdirTemp(out, ".benchchart-old-")
	if err != nil {
		return 0, err
	}
	// THE ROLLBACK CAN FAIL TOO, AND THEN `bak` HOLDS THE ONLY COPY.
	//
	// This was `defer os.RemoveAll(bak)` over an `undo()` that ignored every
	// return value from renameFile. Injecting a rollback failure alongside the
	// 6th forward move:
	//
	//	render -> files=0 drawn=5 err=moving unmarshal-throughput.svg into
	//	          place: injected failure on move 6
	//	docs/figures now holds (0 entries):
	//	  of the ten that were there, 10 are not what they were: ... all ten
	//
	// The originals were moved aside, the rollback could not put them back,
	// nothing said so, and the deferred RemoveAll then deleted them — under a
	// comment reading "if any single move fails every move made so far is
	// undone". An empty docs/figures and an error naming only move 6.
	//
	// So the sweep is conditional: a rollback that did not complete keeps the
	// directory and the error names it. Nothing else may delete it either —
	// staleFigures skips directories, which is what makes a kept `bak`
	// survivable rather than swept away by the next render.
	keepBak := false
	defer func() {
		if !keepBak {
			os.RemoveAll(bak)
		}
	}()

	wanted := make(map[string]bool, len(want))
	for _, n := range want {
		wanted[n] = true
	}
	aside := append([]string(nil), want...)
	stale, err := staleFigures(out, wanted)
	if err != nil {
		return 0, err
	}
	aside = append(aside, stale...)

	var movedAside, placed []string
	// undo returns what it could NOT put back, rather than nothing.
	undo := func() []string {
		var failed []string
		for _, n := range placed {
			if err := os.Remove(filepath.Join(out, n)); err != nil && !os.IsNotExist(err) {
				failed = append(failed, fmt.Sprintf("could not take back the new %s: %v", n, err))
			}
		}
		for _, n := range movedAside {
			if err := renameFile(filepath.Join(bak, n), filepath.Join(out, n)); err != nil {
				failed = append(failed, fmt.Sprintf("could not put %s back: %v", n, err))
			}
		}
		return failed
	}
	// fail rolls back and reports. When the rollback itself did not complete
	// the error says which files are where, and the directory holding them is
	// kept: a message naming only the first failure, over an empty output
	// directory, is the shape this whole function exists to prevent.
	fail := func(what string, cause error) (int, error) {
		if broken := undo(); len(broken) > 0 {
			keepBak = true
			return 0, fmt.Errorf("%s: %w — AND THE ROLLBACK DID NOT COMPLETE: %s. "+
				"The figures that are not back in %s are in %s, which has "+
				"deliberately not been deleted; move them back by hand before "+
				"rendering again",
				what, cause, strings.Join(broken, "; "), out, bak)
		}
		return 0, fmt.Errorf("%s: %w", what, cause)
	}
	for _, n := range aside {
		if _, err := os.Lstat(filepath.Join(out, n)); err != nil {
			continue // not there; nothing to preserve
		}
		if err := renameFile(filepath.Join(out, n), filepath.Join(bak, n)); err != nil {
			return fail(fmt.Sprintf("moving the old %s aside", n), err)
		}
		movedAside = append(movedAside, n)
	}
	for _, n := range want {
		if err := renameFile(filepath.Join(tmp, n), filepath.Join(out, n)); err != nil {
			return fail(fmt.Sprintf("moving %s into place", n), err)
		}
		placed = append(placed, n)
	}
	return len(placed), nil
}

// staleFigures names the files in `out` that this command wrote on an older
// run and would not write now.
func staleFigures(out string, wanted map[string]bool) ([]string, error) {
	des, err := os.ReadDir(out)
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, de := range des {
		n := de.Name()
		if de.IsDir() || wanted[n] {
			continue
		}
		if strings.HasSuffix(n, "-ratio.svg") || strings.HasSuffix(n, "-throughput.svg") {
			stale = append(stale, n)
		}
	}
	sort.Strings(stale)
	return stale, nil
}

// render draws every charted family and puts the SVGs in `out` ONLY WHEN ALL
// OF THEM SUCCEEDED.
//
// It used to write straight into `out`, one figure at a time, with
// `log.Fatalf` on the first error. The collision error is raised before any of
// that — buildRows runs first — but every other error path is not, and
// `make bench-charts` points `-out` at docs/figures. Reproduced twice, with
// `nsMin` set to 0 for BenchmarkUnmarshalStruct/ours in a scratch snapshot:
//
//	2026/08/22 18:55:10 unmarshal ratio: plotter: NaN data point
//	RC=1
//	files left: parse-ratio parse-throughput validate-ratio validate-throughput
//
// which is a README carrying four figures from one snapshot and six from
// another, each with its own machine and date in its own title, and nothing
// saying so. Everything is drawn into a temp directory inside `out` — same
// filesystem, so the renames cannot fail for being cross-device — and moved in
// by placeAll only after the last one is written.
//
// A RENDER THAT SUCCEEDS USED TO BE ABLE TO LEAVE A STALE FIGURE TOO, and that
// one printed nothing at all. `buildRatioPlot` returns (nil, nil) for a family
// with no `this` baseline and the loop below skipped a family with no rows,
// and neither is an error. Rendering compare-2026-08-08.json and then
// compare-2026-08-22.json with the streaming `this` rows dropped:
//
//	second render -> files=9 drawn=5 err=<nil>
//	   streaming-ratio.svg   title date=2026-08-08
//	   (the other nine)      title date=2026-08-22
//
// RC=0 and no message. Not hypothetical either: streaming's README rows have
// already moved family once, which left it four `this` rows. So a family with
// no rows and a family with no baseline are both errors now, named, and the
// ten names in figureNames() are the whole output or there is none.
// TestARenderThatFailsLeavesTheFiguresAlone and
// TestARenderThatCannotDrawAFamilyRefusesToWriteAnyOfIt are the gates.
func render(r run, out string) (files, drawn int, err error) {
	rows, _, err := buildRows(r.Benches)
	if err != nil {
		return 0, 0, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return 0, 0, err
	}
	tmp, err := os.MkdirTemp(out, ".benchchart-")
	if err != nil {
		return 0, 0, err
	}
	defer os.RemoveAll(tmp)

	footnote := fmt.Sprintf("%s, %s, tier %s, %s", r.Machine, r.GoVersion, r.Tier, r.Date)
	for _, fam := range chartedFamilies {
		fm := rows[fam]
		if len(fm) == 0 {
			return 0, 0, fmt.Errorf(
				"%s is charted and this snapshot has no row in it. Writing the "+
					"other nine figures would leave %s-ratio.svg and "+
					"%s-throughput.svg in %s from whatever snapshot was rendered "+
					"last, with that snapshot's machine and date still in their "+
					"titles", fam, fam, fam, out)
		}
		ratio, err := buildRatioPlot(fam, fm, footnote)
		if err != nil {
			return 0, 0, fmt.Errorf("%s ratio: %w", fam, err)
		}
		if ratio == nil {
			return 0, 0, fmt.Errorf(
				"%s has no `this` row on any corpus, so there is no baseline and "+
					"no %s-ratio.svg. The nine other figures would be written "+
					"beside a %s-ratio.svg from an older snapshot and nothing "+
					"would say so: give the family a `this` row, or take it out "+
					"of chartedFamilies", fam, fam, fam)
		}
		if err := save(ratio, filepath.Join(tmp, fam+"-ratio.svg")); err != nil {
			return 0, 0, fmt.Errorf("%s ratio: %w", fam, err)
		}
		through, err := buildThroughputPlot(fam, fm, footnote)
		if err != nil {
			return 0, 0, fmt.Errorf("%s throughput: %w", fam, err)
		}
		if err := save(through, filepath.Join(tmp, fam+"-throughput.svg")); err != nil {
			return 0, 0, fmt.Errorf("%s throughput: %w", fam, err)
		}
		drawn++
	}
	files, err = placeAll(tmp, out, figureNames())
	if err != nil {
		return 0, drawn, err
	}
	return files, drawn, nil
}

// buildRows folds the snapshot into rows[family][corpus][library], and returns
// beside it the NAME of the benchmark each cell's value came from.
//
// IT REFUSES TO GUESS. If two benchmarks classify into the same
// (family, corpus, library) it returns an error naming the cell and every
// candidate, and main.go stops without writing a file. It used to be
// last-write-wins, so the bar the reader saw was whichever of them came later
// in the snapshot — and the snapshot is written under `-shuffle=on`, so "later
// in the file" was a coin toss taken at measurement time.
//
// It was not hypothetical. `{marshal, "", other}` is on a published figure, and
// across the two committed snapshots it was:
//
//	compare-2026-08-07.json  BenchmarkMarshalStruct/sonic-default-NOT-comparable  27,463 ns
//	compare-2026-08-08.json  BenchmarkMarshalStructGenerated/ours-generated-MarshalTo  44,447 ns
//
// 44447/27463 = 1.618x, same bar, different benchmark. 92 of the 257 charted
// cells in compare-2026-08-08.json held more than one benchmark and 51 of them
// changed winner between the two snapshots with no code change at all.
//
// The candidates are sorted before the check so the error text is the same
// whatever order the runner measured them in; deciding the WINNER by sort order
// would have been the same lottery with a tidier draw.
//
// ONLY THE CHARTED FAMILIES ARE CHECKED. `other` is the bucket for rows that
// are not comparable with anything — a lazy path get, a single-library scaling
// study, the duplicate any-decoder — and two of them sharing a key means
// nothing because nothing is drawn from it. `text` is not drawn either, but it
// is a real table and its cells are unique; if it is ever charted this check
// covers it the moment its name is added to chartedFamilies.
func buildRows(benches []bench) (map[string]map[string]map[string]cell, map[[3]string]string, error) {
	type entry struct {
		name string
		c    cell
	}
	charted := map[string]bool{}
	for _, f := range chartedFamilies {
		charted[f] = true
	}
	cand := map[[3]string][]entry{}
	for _, b := range benches {
		c := classify(b.Name)
		k := [3]string{c.Family, c.Corpus, c.Library}
		cand[k] = append(cand[k], entry{b.Name, cell{ns: b.NsMin, mbps: b.Mbps}})
	}

	keys := make([][3]string, 0, len(cand))
	for k := range cand {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		for x := 0; x < 3; x++ {
			if keys[i][x] != keys[j][x] {
				return keys[i][x] < keys[j][x]
			}
		}
		return false
	})

	rows := map[string]map[string]map[string]cell{}
	winner := map[[3]string]string{}
	var clash []string
	for _, k := range keys {
		es := cand[k]
		sort.Slice(es, func(i, j int) bool { return es[i].name < es[j].name })
		if len(es) > 1 && charted[k[0]] {
			names := make([]string, len(es))
			for i, e := range es {
				names[i] = fmt.Sprintf("%s (%.1f ns)", e.name, e.c.ns)
			}
			clash = append(clash, fmt.Sprintf("{%s, %q, %s} <- %s",
				k[0], k[1], k[2], strings.Join(names, ", ")))
			continue
		}
		fm := rows[k[0]]
		if fm == nil {
			fm = map[string]map[string]cell{}
			rows[k[0]] = fm
		}
		cm := fm[k[1]]
		if cm == nil {
			cm = map[string]cell{}
			fm[k[1]] = cm
		}
		cm[k[2]] = es[0].c
		winner[k] = es[0].name
	}
	if len(clash) > 0 {
		return rows, winner, fmt.Errorf(
			"%d chart cells have more than one benchmark, and the bar would be "+
				"whichever the runner measured last. Give each a distinct corpus "+
				"(map.go: parentCorpusTags, or a path segment in the b.Run name), "+
				"or route one parent to a family that is not charted:\n\t%s",
			len(clash), strings.Join(clash, "\n\t"))
	}
	return rows, winner, nil
}

// ratioYFloor is the INTENDED bottom of every ratio chart's log axis.
//
// It is a package constant and not a literal inside renderRatio because it is
// the single number that rescales a published figure without moving a bar, and
// a literal three lines under a paragraph explaining that is pinned by nothing.
// Measured: `0.5 -> 0.2` compiles, every gate stayed at RC=0, and 283 of 322
// <path> elements moved across four published figures — validate-ratio 94 of
// 107, parse-ratio 75 of 86, marshal-ratio 84 of 95, streaming-ratio 30 of 34.
// TestTheChartedAxesAreThePinnedOnes pins the axis this produces, per family
// and per snapshot, by reading the plot buildRatioPlot returns.
const ratioYFloor = 0.5

// buildRatioPlot draws, for one family, each library's time as a multiple of
// this library's, per corpus. A corpus appears only where this library was
// measured on it; bars below the 1.0 line are rows another library wins.
//
// The plot is returned rather than saved so a test can read the axes, the bar
// width, the tick rotation and the padding the reader ends up looking at
// instead of re-deriving them. A nil plot and a nil error mean the family has
// no baseline row and no figure.
func buildRatioPlot(fam string, fm map[string]map[string]cell, footnote string) (*plot.Plot, error) {
	// Baselines: ns of "this" per corpus.
	thisNs := map[string]float64{}
	for corpus, cm := range fm {
		if t, ok := cm["this"]; ok {
			thisNs[corpus] = t.ns
		}
	}
	if len(thisNs) == 0 {
		return nil, nil
	}
	corpora := sortedKeys(thisNs)

	libs := map[string]bool{}
	for _, cm := range fm {
		for lib := range cm {
			libs[lib] = true
		}
	}
	libOrder := []string{"this"}
	for lib := range libs {
		if lib != "this" {
			libOrder = append(libOrder, lib)
		}
	}
	sort.Strings(libOrder[1:])

	p := plot.New()
	p.Title.Text = familyTitles[fam]
	p.X.Label.Text = xLabel(fam)
	p.Y.Label.Text = "time ÷ this library's time (1.0 = level; lower is faster)"
	p.X.Tick.Label.Rotation = 0.4
	p.X.Tick.Label.Font.Size = 9
	p.Legend.Top = true
	p.Legend.Left = true
	// Log scale, bars anchored at 1.0: across the five charted families the
	// ratios in compare-2026-08-08.json run from 0.0084x to 1031x, and an
	// anchored bar is the only way to draw that without dropping one end.
	// From-zero bars would flatten everything but the slowest row; capping
	// the axis would hide it.
	//
	// Y.Min HERE IS A FLOOR ONLY UNTIL A BAR GOES UNDER IT. It is set before
	// p.Add(bar), and gonum/plot@v0.17.0 plot.go:130 then does
	// `p.Y.Min = math.Min(p.Y.Min, ymin)` for every added plotter — so the
	// number below is the floor of an axis whose data all sits above 0.5, and
	// a measured value under it silently becomes the new floor and restretches
	// the whole log axis. Measured on compare-2026-08-08.json: adding
	// BenchmarkSmall to the parse family put fastjson at 0.2659x on tiny-64B,
	// Y.Min became 0.2659, the 1.0 reference line moved from y=79.832 to
	// y=104.15, and 75 of parse-ratio.svg's 86 <path> elements changed — while
	// maxRatio was identical at 17.6255. unmarshal-ratio.svg has been in that
	// state all along: its floor is 0.008447 from {unmarshal, "", stdlib}.
	// docs/wrong.md records the round that got this wrong in writing.
	p.Y.Scale = plot.LogScale{}
	p.Y.Tick.Marker = plot.LogTicks{}
	p.Y.Min = ratioYFloor

	width := barWidth(len(corpora), len(libOrder))
	step := float64(len(corpora))
	maxRatio := 1.0
	for i, corpus := range corpora {
		base := make(plotter.Values, len(libOrder))
		var vals plotter.Values
		for j, lib := range libOrder {
			base[j] = 1.0 // the anchor: every bar starts at 1.0
			if c, ok := fm[corpus][lib]; ok {
				v := c.ns / thisNs[corpus]
				vals = append(vals, v-1.0)
				if v > maxRatio {
					maxRatio = v
				}
			} else {
				vals = append(vals, 0)
			}
		}
		baseline, err := plotter.NewBarChart(base, width)
		if err != nil {
			return nil, err
		}
		bar, err := plotter.NewBarChart(vals, width)
		if err != nil {
			return nil, err
		}
		bar.StackOn(baseline)
		bar.Offset = width*vg.Length(i) - width*vg.Length(step)/2 + width/2
		bar.Color = palette[i%len(palette)]
		bar.LineStyle.Width = 0
		p.Add(bar)
		// A CORPUS-LESS SERIES GETS AN EMPTY LEGEND ENTRY, WHICH DRAWS AS A
		// SWATCH WITH NOTHING BESIDE IT. `corpus` is "" for every row whose
		// benchmark name carries no corpus segment — the bars labelled by
		// library alone — so unmarshal-ratio.svg has 17 series and 16 readable
		// labels, marshal-ratio 10 and 9, streaming-ratio 3 and 2. The
		// unlabelled one is the series carrying the worst of the collisions:
		// on marshal-ratio.svg it is BenchmarkMarshalIndentRow over a plain
		// BenchmarkMarshalStruct baseline. chartedAxes pins "" as a legend
		// entry; this comment is what says it renders invisible. Naming it
		// moves a legend on four published figures and needs a re-render.
		p.Legend.Add(corpus, bar)
	}
	p.Y.Max = maxRatio * 1.15

	// The 1.0 reference line. It is added AFTER Y.Max is assigned, and its
	// data range is y=1..1, so neither end of the axis moves here.
	line, err := plotter.NewLine(plotter.XYs{{X: 0, Y: 1}, {X: float64(len(libOrder)), Y: 1}})
	if err != nil {
		return nil, err
	}
	line.LineStyle.Dashes = []vg.Length{2 * vg.Millimeter, 2 * vg.Millimeter}
	p.Add(line)

	p.NominalX(libOrder...)
	p.X.Tick.Label.Rotation = tickRotation(libOrder)
	p.X.Padding = xTickPadding(p.X.Tick.Label, libOrder)
	p.Title.Text += " (1.0 = this library; " + footnote + ")"

	return p, nil
}

// throughputCorpora splits a family's corpora into the ones the throughput
// chart draws and the ones it leaves out, in sorted order.
//
// It is one function and not a rule written twice because the gates compare
// the LEGEND THIS DRAWS against a hand-written pin, and a gate that
// re-implements the rule holds its own copy of it rather than the figure's.
// chartedAxes.legendThroughput is the independent side.
func throughputCorpora(fm map[string]map[string]cell) (drawn, noBytes []string) {
	for _, c := range sortedKeys(fm) {
		measured := false
		for _, cl := range fm[c] {
			if cl.mbps > 0 {
				measured = true
				break
			}
		}
		if measured {
			drawn = append(drawn, c)
		} else {
			noBytes = append(noBytes, c)
		}
	}
	return drawn, noBytes
}

// buildThroughputPlot draws each library's MB/s per corpus, only for rows the
// harness set bytes on. Like buildRatioPlot it returns the plot instead of
// saving it: the throughput figures carry the longest x-axis labels in the
// set — `sonic-default-NOT-comparable` is on both marshal charts — and the
// gate that measures a label against the axis has to be able to read them.
func buildThroughputPlot(fam string, fm map[string]map[string]cell, footnote string) (*plot.Plot, error) {
	// A SERIES WITH NO MB/s ANYWHERE IN IT IS A NAMED SWATCH WITH NO BAR.
	//
	// `b.SetBytes` is what puts MB/s in the snapshot, and a benchmark that
	// measures something other than bytes per second does not call it: 86 rows
	// PER SNAPSHOT carry no `mbps`, from ten functions — 258 across the three
	// committed ones, the same 86 names each time. ("86 across the two
	// committed snapshots" was written here and in docs/wrong.md entry 87 §4;
	// there are three snapshots and 86 is the per-snapshot count.)
	// One of them reaches a charted figure. BenchmarkColdStartUnmarshal's four
	// rows are corpus `coldstart` in the unmarshal family, so
	// unmarshal-throughput.svg drew a coloured swatch labelled `coldstart`
	// against a series every bar of which is 0 MB/s — on all three snapshots,
	// verified off the written SVG. A reader looks for it on the figure and
	// there is nothing there.
	//
	// The alternative was `b.SetBytes(len(coldDoc))` in the benchmark: 50 bytes
	// divided by a per-TYPE construction cost, which is a rate the run never
	// achieved and would put a 15 MB/s bar beside 2,000 MB/s ones. It would
	// also reach only the NEXT snapshot and leave all three committed ones
	// drawing the empty swatch. This drops the series instead, on every
	// snapshot at once: the rows stay measured, stay in the JSON, and stay on
	// the ratio chart, where a ratio of two times is what they are.
	//
	// libs is still read from the WHOLE family, not from the kept corpora: the
	// x axis is one list across the pair, and a library that vanished from one
	// chart and not the other would be a second, quieter version of this.
	corpora, noBytes := throughputCorpora(fm)
	if len(corpora) == 0 {
		return nil, fmt.Errorf(
			"%s has no row with MB/s on it — every corpus in it (%s) is a "+
				"series of zero-height bars — so there is no %s-throughput.svg "+
				"to draw. Give the family a benchmark that calls b.SetBytes, or "+
				"take it out of chartedFamilies",
			fam, strings.Join(noBytes, ", "), fam)
	}
	libs := map[string]bool{}
	for _, cm := range fm {
		for lib := range cm {
			libs[lib] = true
		}
	}
	libOrder := []string{"this"}
	for lib := range libs {
		if lib != "this" {
			libOrder = append(libOrder, lib)
		}
	}
	sort.Strings(libOrder[1:])

	p := plot.New()
	p.Title.Text = strings.Title(fam) + " — throughput, MB/s"
	p.X.Label.Text = xLabel(fam)
	p.Y.Label.Text = "MB/s (higher is faster)"
	p.X.Tick.Label.Rotation = 0.4
	p.X.Tick.Label.Font.Size = 9
	p.Legend.Top = true
	p.Legend.Left = true

	width := barWidth(len(corpora), len(libOrder))
	step := float64(len(corpora))
	for i, corpus := range corpora {
		var vals plotter.Values
		for _, lib := range libOrder {
			var v float64
			if c, ok := fm[corpus][lib]; ok {
				v = c.mbps
			}
			vals = append(vals, v)
		}
		bar, err := plotter.NewBarChart(vals, width)
		if err != nil {
			return nil, err
		}
		bar.Offset = width*vg.Length(i) - width*vg.Length(step)/2 + width/2
		bar.Color = palette[i%len(palette)]
		bar.LineStyle.Width = 0
		p.Add(bar)
		// Empty legend entry for a corpus-less series; see renderRatio.
		p.Legend.Add(corpus, bar)
	}
	// THE BASELINE LINE IS THE X-AXIS ANCHOR, AND IT IS WHY IT IS HERE.
	//
	// Everything a gate can measure about a bar group without one — the order
	// inside the group, its spread against the category pitch, each bar's
	// width — is RELATIVE, and all three are invariant under sliding every
	// group the same distance along x. Measured: `+5 pt` added to every
	// bar.Offset in this builder alone was green across the whole repository,
	// twice, with every bar on all fifteen throughput figures drawn under a
	// tick that is not its own. buildRatioPlot was not, because its dashed 1.0
	// line runs from data x=0 to data x=len(libOrder) and gives the axis in
	// page coordinates off the written file.
	//
	// This is that line for the throughput chart, at y=0, which is where the
	// bars already start: it lies on the bar baselines and adds no ink a
	// reader has to account for, and the axis it recovers is the one
	// TestEveryBarDrawsTheNumberInTheSnapshot reads category j's tick off, as
	// x0 + j*(x1-x0)/n, with nothing from the bars.
	//
	// Added AFTER the bars so it does not widen the Y range: a bar chart's
	// data already reaches 0.
	base, err := plotter.NewLine(plotter.XYs{{X: 0, Y: 0}, {X: float64(len(libOrder)), Y: 0}})
	if err != nil {
		return nil, err
	}
	base.LineStyle.Dashes = []vg.Length{2 * vg.Millimeter, 2 * vg.Millimeter}
	p.Add(base)

	p.NominalX(libOrder...)
	p.X.Tick.Label.Rotation = tickRotation(libOrder)
	p.X.Padding = xTickPadding(p.X.Tick.Label, libOrder)
	p.Title.Text += " (" + footnote + ")"

	return p, nil
}

// figureSize is the canvas the figure is drawn on, and the width of the strip
// on its right that the legend gets to itself.
//
// It is split out of save so a gate can read the three numbers the reader ends
// up looking at. `p.Save` draws the legend OVER the plot, at the top-left
// corner, which is where the `this` column is: on the committed
// unmarshal-ratio.svg the legend box covers the baseline column entirely, and
// re-rendering the same figure with every corpus separated — 17 series became
// 32 — covers two more. The canvas is widened by exactly the legend's width,
// the legend is drawn into that strip, and the plot is drawn into what is
// left, so no bar is ever behind a swatch.
//
// The height grows for two reasons and only two. A legend taller than the
// 5-inch figure raises it to fit; a family whose legend fits is written at the
// original 8x5 inches. And whatever xTickPadding asked for over gonum's
// default is room the ROTATED TICK LABELS need, so it is added to the canvas
// rather than taken off the bars — the plot area keeps the height it had and
// the figure grows under it.
func figureSize(p *plot.Plot) (w, h, legendW vg.Length) {
	r := p.Legend.Rectangle(draw.Canvas{})
	legendW = r.Max.X - r.Min.X + p.Legend.TextStyle.Rectangle(" ").Max.X
	legendH := r.Max.Y - r.Min.Y

	w, h = 8*vg.Inch, 5*vg.Inch
	w += legendW
	if want := legendH + 1.1*vg.Inch; want > h {
		h = want
	}
	if extra := p.X.Padding - defaultXPadding; extra > 0 {
		h += extra
	}
	return w, h, legendW
}

// fitTitle shrinks the title until it fits the plot, and is split out of save
// for the same reason figureSize is: the font size it lands on is the only
// evidence that it did anything.
//
// THE TITLE CARRIES THE MACHINE, THE GO VERSION, THE TIER AND THE DATE, and on
// the committed marshal-ratio.svg it reads "rshal — time relative to this
// library (1.0 = this library; omarchy, go version go1.26.2 …" with both ends
// cut off, because it is centred on a plot narrower than the string. A figure
// that has lost the date it was measured on is not evidence of anything.
//
// `Rectangle` is measured Max.X-Min.X, not Max.X: the title's XAlign is
// XCenter (-0.5), so its box straddles the origin and Max.X is HALF the width.
// Using Max.X made this loop a no-op and the title stayed clipped — the SVG's
// font-size attribute is what said so, and nothing else did.
// TestTheFigureGeometryIsThePinnedOne pins the size this leaves behind, per
// figure per snapshot, so that no-op cannot come back quietly. It is
// idempotent: once the title fits, calling it again changes nothing.
func fitTitle(p *plot.Plot, w, legendW vg.Length) {
	for p.Title.TextStyle.Font.Size > 6 {
		r := p.Title.TextStyle.Rectangle(p.Title.Text)
		if r.Max.X-r.Min.X <= w-legendW-0.3*vg.Inch {
			break
		}
		p.Title.TextStyle.Font.Size -= 0.5
	}
}

// save writes the figure with the LEGEND OUTSIDE THE DATA AREA. See
// figureSize for the canvas and fitTitle for the heading.
func save(p *plot.Plot, path string) (err error) {
	w, h, legendW := figureSize(p)
	fitTitle(p, w, legendW)

	c := vgsvg.New(w, h)
	dc := draw.New(c)
	// The legend into the right-hand strip, top-aligned, below the title.
	p.Legend.Top, p.Legend.Left = true, true
	p.Legend.Draw(draw.Crop(dc, w-legendW, 0, 0, -0.55*vg.Inch))
	// ... and then out of the way, because Plot.Draw draws it again.
	p.Legend = plot.NewLegend()
	p.Draw(draw.Crop(dc, 0, -legendW, 0, 0))

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	_, err = c.WriteTo(f)
	return err
}

// tickRotation stands the x-axis labels up far enough that they stop running
// into each other.
//
// 0.4 radians fitted `goccy` and `stdlib`. A configuration is part of the x
// category now — `sonic-default-NOT-comparable`, `this-generated-MarshalTo` —
// and at 0.4 those two overlap the labels beside them on marshal-throughput,
// which puts a wrong name under a bar.
func tickRotation(labels []string) float64 {
	longest := 0
	for _, l := range labels {
		if len(l) > longest {
			longest = len(l)
		}
	}
	// 1.0 rad was measured and reverted: gonum anchors a rotated label at the
	// tick and lets it rise, so at that angle the short labels — `goccy`,
	// `sonic` — climbed back over the bars they sit under for no separation
	// gained. 0.6 puts 17.6 pt between the baselines of two neighbouring
	// marshal labels where 0.4 puts 12.1, against a label 10.0 pt tall.
	if longest > 10 {
		return 0.6
	}
	return 0.4
}

// defaultXPadding is gonum/plot@v0.17.0 makeAxis's Axis.Padding, in postscript
// points: the entire clearance every figure used to have between the x axis
// line and the first bar.
const defaultXPadding vg.Length = 5

// xTickPadding IS THE CLEARANCE BETWEEN THE X AXIS AND THE FIRST BAR, sized so
// that no rotated tick label reaches into the data area.
//
// ROTATING A LABEL DOES NOT KEEP IT OUT OF THE PLOT, and the sentence that
// used to stand in tickRotation said it did: "0.6 separates
// `sonic-default-NOT-comparable` from `sonic-std` and stays below them". It
// does not stay below them. gonum's horizontalAxis.draw anchors each tick
// label `descent` ABOVE the axis line, NominalX zeroes the tick length so
// nothing pushes it back down, and Plot.Draw draws tick labels BEFORE the
// plotters — so the bars paint over whatever rises. On the re-rendered
// marshal-throughput.svg the last eight characters of that label are gone
// under the `sonic-std` and `stdlib` bar groups: a reader sees
// `sonic-default-NOT-compar`. Under the old mapper that column was `other`,
// five characters at 0.4 rad, and nothing rose far enough to notice.
//
// `Rectangle(label).Max.Y + descent` is how far the label's far corner reaches
// above the axis line. Measured on compare-2026-08-22.json:
//
//	figure         longest label                  rise    inside the plot at 5 pt
//	marshal-*      sonic-default-NOT-comparable   31.8    +26.8
//	unmarshal-*    this-Parse+Unmarshal           22.6    +17.6
//	streaming-*    gjson-Valid+Get                16.8    +11.8
//	parse-*        fastjson                        5.3     +0.3
//	validate-*     goccy                           4.0     -1.0
//
// `Axis.Padding` is added to the x axis's reserved height in
// horizontalAxis.size() and to nothing horizontalAxis.draw() positions, so it
// moves the bottom of the DATA canvas up and leaves the labels where they are.
// That is exactly the knob this needs: every label ends up below the plot with
// gonum's own default clearance still between it and the first bar, and
// figureSize adds the difference to the canvas height so no bar loses room.
//
// TestNoTickLabelIsDrawnInsideThePlot measures the far end of every x label
// against the data area, per family per snapshot, on both charts.
func xTickPadding(sty draw.TextStyle, labels []string) vg.Length {
	descent := sty.FontExtents().Descent
	rise := vg.Length(0)
	for _, l := range labels {
		if r := sty.Rectangle(l).Max.Y + descent; r > rise {
			rise = r
		}
	}
	return rise + defaultXPadding
}

// barWidth keeps a corpus group INSIDE its x-axis category.
//
// It was the constant 0.22cm, and `bar.Offset = width*i - width*step/2` then
// spreads a group over `series * 0.22cm` however many series there are. At the
// ten series the published figures were drawn with that is 2.2cm against a
// category pitch of about 2.5cm, so it fitted. At the 41 the marshal family
// really has it is 9cm against a pitch of 1cm, and a bar lands four categories
// away from the tick it belongs to — a reader attributes it to the wrong
// library, which is worse than a chart that is merely crowded.
//
// plotAreaWidth is the canvas minus what the y axis, its label and the margins
// take; it is measured off a rendered figure rather than derived, and it only
// has to be close — the result is capped at the original width, so every
// family that fitted before is drawn exactly as before.
const plotAreaWidth = 16.5 * vg.Centimeter

func barWidth(corpora, libs int) vg.Length {
	const max = 0.22 * vg.Centimeter
	if corpora <= 0 || libs <= 0 {
		return max
	}
	if w := plotAreaWidth / vg.Length(corpora*libs); w < max {
		return w
	}
	return max
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
