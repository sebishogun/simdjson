package main

import (
	"fmt"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/vg"
	"gonum.org/v1/plot/vg/draw"
	"gonum.org/v1/plot/vg/vgsvg"
)

// THE DRAWING HALF OF THIS COMMAND WAS UNGATED, AND THIS FILE IS THE OTHER
// HALF OF chartedAxes.
//
// map_test.go pins the DATA thoroughly: every mutation to the classifier goes
// red, most with four to six failing tests. Nothing pinned the renderer.
// Measured, each of these compiles, is gofmt-clean, changes between two and
// ten of the ten published figures, and left every gate in the repository at
// RC=0:
//
//	main.go  barWidth: delete the cap, `return max`                6/10 SVGs
//	main.go  tickRotation: `_ = longest; return 0.4`               6/10
//	main.go  fitTitle: `r.Max.X-r.Min.X` -> `r.Max.X`              5/10
//	main.go  save: replace the legend strip and crop with p.Draw   10/10
//	main.go  familyXLabels: empty the map                          2/10
//
// The third is this command's own disclosed first-attempt bug — "the loop was
// a no-op and the title stayed clipped" — reintroducible with nothing red. The
// first reverts the fix that stops a bar landing four categories from its
// tick. The fourth puts the legend back over the `this` column.
//
// So: the same shape as chartedAxes, over the numbers a reader can see.
// chartedDrawing is family -> snapshot -> the geometry that snapshot's figure
// pair is drawn with.
type chartedGeometry struct {
	// rotation and xPadding belong to both charts of a family: they are read
	// off libOrder, which is the same list on either side.
	//
	// xPadding is xTickPadding's answer — the rise of the tallest rotated tick
	// label plus gonum's default clearance — and it is the number that stops a
	// bar being painted over a label. See TestNoTickLabelIsDrawnInsideThePlot.
	rotation float64
	xPadding vg.Length

	// barWidth differs between the two charts because the ratio chart draws
	// only the corpora this library has a baseline on.
	ratioBarWidth      vg.Length
	throughputBarWidth vg.Length

	// canvas is {width, height} as figureSize computes it: 8x5 inches, plus
	// the legend strip on the right, plus whatever the legend or the rotated
	// labels need beyond that.
	ratioCanvas      [2]vg.Length
	throughputCanvas [2]vg.Length

	// titlePt is the font size fitTitle LEAVES BEHIND, in points. 12 means the
	// title fitted and nothing shrank; anything less is the loop having run.
	// Every ratio title shrinks and no throughput title does, which is the
	// evidence that the loop is not a no-op — it was one once.
	ratioTitlePt      float64
	throughputTitlePt float64
}

var chartedDrawing = map[string]map[string]chartedGeometry{
	"parse": {
		"compare-2026-08-07.json": {
			rotation: 0.4, xPadding: 10.252914171593797,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, ratioTitlePt: 11,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, throughputTitlePt: 12,
		},
		"compare-2026-08-08.json": {
			rotation: 0.4, xPadding: 10.252914171593797,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, ratioTitlePt: 11,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, throughputTitlePt: 12,
		},
		"compare-2026-08-22.json": {
			rotation: 0.4, xPadding: 10.252914171593797,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, ratioTitlePt: 11,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, throughputTitlePt: 12,
		},
		"compare-2026-08-23.json": {
			rotation: 0.4, xPadding: 10.252914171593797,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, ratioTitlePt: 11,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{659.322265625, 365.2529141715938}, throughputTitlePt: 12,
		},
	},
	"validate": {
		"compare-2026-08-07.json": {
			rotation: 0.4, xPadding: 8.985688320853562,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.846456692913386, throughputCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, throughputTitlePt: 12,
		},
		"compare-2026-08-08.json": {
			rotation: 0.4, xPadding: 8.985688320853562,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.846456692913386, throughputCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, throughputTitlePt: 12,
		},
		"compare-2026-08-22.json": {
			rotation: 0.4, xPadding: 8.985688320853562,
			ratioBarWidth: 4.677165354330708, ratioCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, ratioTitlePt: 10.5,
			throughputBarWidth: 3.8976377952755907, throughputCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, throughputTitlePt: 12,
		},
		"compare-2026-08-23.json": {
			rotation: 0.4, xPadding: 8.985688320853562,
			ratioBarWidth: 4.677165354330708, ratioCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, ratioTitlePt: 10.5,
			throughputBarWidth: 3.8976377952755907, throughputCanvas: [2]vg.Length{670.642578125, 363.98568832085357}, throughputTitlePt: 12,
		},
	},
	"unmarshal": {
		"compare-2026-08-07.json": {
			rotation: 0.6, xPadding: 27.627003773573843,
			ratioBarWidth: 2.923228346456693, ratioCanvas: [2]vg.Length{691.302734375, 382.62700377357385}, ratioTitlePt: 9.5,
			throughputBarWidth: 3.0770824699544135, throughputCanvas: [2]vg.Length{691.302734375, 382.62700377357385}, throughputTitlePt: 12,
		},
		"compare-2026-08-08.json": {
			rotation: 0.6, xPadding: 27.627003773573843,
			ratioBarWidth: 2.923228346456693, ratioCanvas: [2]vg.Length{691.302734375, 382.62700377357385}, ratioTitlePt: 9.5,
			throughputBarWidth: 3.0770824699544135, throughputCanvas: [2]vg.Length{691.302734375, 382.62700377357385}, throughputTitlePt: 12,
		},
		"compare-2026-08-22.json": {
			rotation: 0.6, xPadding: 27.627003773573843,
			ratioBarWidth: 1.827017716535433, ratioCanvas: [2]vg.Length{691.302734375, 427.70200377357384}, ratioTitlePt: 9.5,
			throughputBarWidth: 1.8859537719075439, throughputCanvas: [2]vg.Length{691.302734375, 417.51841002357384}, throughputTitlePt: 12,
		},
		"compare-2026-08-23.json": {
			rotation: 0.6, xPadding: 27.627003773573843,
			ratioBarWidth: 1.827017716535433, ratioCanvas: [2]vg.Length{691.302734375, 427.70200377357384}, ratioTitlePt: 9.5,
			throughputBarWidth: 1.8859537719075439, throughputCanvas: [2]vg.Length{691.302734375, 417.51841002357384}, throughputTitlePt: 12,
		},
	},
	"marshal": {
		"compare-2026-08-07.json": {
			rotation: 0.6, xPadding: 36.820364747869476,
			ratioBarWidth: 5.502547475683187, ratioCanvas: [2]vg.Length{641.328125, 391.82036474786946}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.502547475683187, throughputCanvas: [2]vg.Length{641.328125, 391.82036474786946}, throughputTitlePt: 12,
		},
		"compare-2026-08-08.json": {
			rotation: 0.6, xPadding: 36.820364747869476,
			ratioBarWidth: 5.502547475683187, ratioCanvas: [2]vg.Length{641.328125, 391.82036474786946}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.502547475683187, throughputCanvas: [2]vg.Length{641.328125, 391.82036474786946}, throughputTitlePt: 12,
		},
		"compare-2026-08-22.json": {
			rotation: 0.6, xPadding: 36.820364747869476,
			ratioBarWidth: 5.502547475683187, ratioCanvas: [2]vg.Length{641.328125, 391.82036474786946}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.502547475683187, throughputCanvas: [2]vg.Length{641.328125, 391.82036474786946}, throughputTitlePt: 12,
		},
		"compare-2026-08-23.json": {
			rotation: 0.6, xPadding: 36.820364747869476,
			ratioBarWidth: 5.502547475683187, ratioCanvas: [2]vg.Length{641.328125, 391.82036474786946}, ratioTitlePt: 10.5,
			throughputBarWidth: 5.502547475683187, throughputCanvas: [2]vg.Length{641.328125, 391.82036474786946}, throughputTitlePt: 12,
		},
	},
	"streaming": {
		"compare-2026-08-07.json": {
			rotation: 0.6, xPadding: 21.841761908102786,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, ratioTitlePt: 10.5,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, throughputTitlePt: 12,
		},
		"compare-2026-08-08.json": {
			rotation: 0.6, xPadding: 21.841761908102786,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, ratioTitlePt: 10.5,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, throughputTitlePt: 12,
		},
		"compare-2026-08-22.json": {
			rotation: 0.6, xPadding: 21.841761908102786,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, ratioTitlePt: 10.5,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, throughputTitlePt: 12,
		},
		"compare-2026-08-23.json": {
			rotation: 0.6, xPadding: 21.841761908102786,
			ratioBarWidth: 6.2362204724409445, ratioCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, ratioTitlePt: 10.5,
			throughputBarWidth: 6.2362204724409445, throughputCanvas: [2]vg.Length{660.65234375, 376.8417619081028}, throughputTitlePt: 12,
		},
	},
}

// builtFigure is one figure as the reader sees it: the plot after fitTitle has
// run, and the canvas it will be drawn on.
type builtFigure struct {
	name    string // "marshal-ratio"
	p       *plot.Plot
	w, h    vg.Length
	legendW vg.Length
	barW    vg.Length // barWidth's answer for this chart's corpus count
}

// buildFigures builds every figure of one snapshot exactly the way render()
// does — same builders, same figureSize, same fitTitle — so a gate reads the
// numbers the SVG is written with instead of a second derivation of them.
func buildFigures(t *testing.T, r run) []builtFigure {
	t.Helper()
	rows, _, err := buildRows(r.Benches)
	if err != nil {
		t.Fatalf("buildRows: %v", err)
	}
	footnote := fmt.Sprintf("%s, %s, tier %s, %s", r.Machine, r.GoVersion, r.Tier, r.Date)
	var out []builtFigure
	for _, fam := range chartedFamilies {
		fm := rows[fam]
		if len(fm) == 0 {
			t.Errorf("%s is charted and the snapshot produced no rows for it", fam)
			continue
		}
		ratio, err := buildRatioPlot(fam, fm, footnote)
		if err != nil {
			t.Fatalf("%s ratio: %v", fam, err)
		}
		through, err := buildThroughputPlot(fam, fm, footnote)
		if err != nil {
			t.Fatalf("%s throughput: %v", fam, err)
		}
		base := 0
		libs := map[string]bool{}
		for _, cm := range fm {
			if _, ok := cm["this"]; ok {
				base++
			}
			for l := range cm {
				libs[l] = true
			}
		}
		// The throughput chart's series count is the set it DRAWS: a corpus
		// with no MB/s anywhere in it is left out, and counting it here would
		// pin a bar width no bar on the figure has.
		drawnT, _ := throughputCorpora(fm)
		all := len(drawnT)
		for _, f := range []struct {
			name    string
			p       *plot.Plot
			corpora int
		}{{fam + "-ratio", ratio, base}, {fam + "-throughput", through, all}} {
			if f.p == nil {
				continue
			}
			w, h, legendW := figureSize(f.p)
			fitTitle(f.p, w, legendW)
			out = append(out, builtFigure{f.name, f.p, w, h, legendW,
				barWidth(f.corpora, len(libs))})
		}
	}
	return out
}

// dataCanvas is the area p.Draw hands the plotters, on the canvas save writes.
func (f builtFigure) dataCanvas() draw.Canvas {
	dc := draw.Crop(draw.New(vgsvg.New(f.w, f.h)), 0, -f.legendW, 0, 0)
	// save empties the legend before p.Draw; DataCanvas does not read it, but
	// keep the two the same shape anyway.
	q := *f.p
	q.Legend = plot.NewLegend()
	return q.DataCanvas(dc)
}

// NO X-AXIS TICK LABEL IS DRAWN WHERE THE BARS ARE.
//
// gonum's horizontalAxis.draw anchors a tick label `descent` ABOVE the axis
// line, NominalX zeroes the tick length so nothing pushes it back down, and
// Plot.Draw draws the tick labels BEFORE the plotters. A rotated label
// therefore reaches `Rectangle(label).Max.Y + descent` up into the figure and
// the bars paint over whatever is there.
//
// It was not a rounding error. Measured on compare-2026-08-22.json against the
// 5 pt of axis padding that was the entire clearance:
//
//	figure                longest label                  rise    inside the plot
//	marshal-*             sonic-default-NOT-comparable   31.8    +26.8
//	unmarshal-*           this-Parse+Unmarshal           22.6    +17.6
//	streaming-*           gjson-Valid+Get                16.8    +11.8
//	parse-*               fastjson                        5.3     +0.3
//
// and on the rendered marshal-throughput.svg a reader saw
// `sonic-default-NOT-compar`, the last eight characters gone under the
// `sonic-std` and `stdlib` bar groups. NEW with the mapper fix: under the old
// mapper that column was `other`, five characters at 0.4 rad.
//
// The gate measures the far end of every label of every figure against the
// bottom of the data canvas, per family per snapshot, on both charts, and
// demands gonum's own default clearance still fits between them. Red probe:
// delete the `p.X.Padding = xTickPadding(...)` line from either builder.
func TestNoTickLabelIsDrawnInsideThePlot(t *testing.T) {
	checked := 0
	for path, r := range snapshotRuns(t) {
		snap := filepath.Base(path)
		for _, f := range buildFigures(t, r) {
			sty := f.p.X.Tick.Label
			descent := sty.FontExtents().Descent
			ticks := f.p.X.Tick.Marker.Ticks(f.p.X.Min, f.p.X.Max)
			if len(ticks) == 0 {
				t.Errorf("%s: %s.svg has no x ticks; this gate would pass over "+
					"nothing", snap, f.name)
				continue
			}
			var worst string
			rise := vg.Length(math.Inf(-1))
			for _, tk := range ticks {
				if tk.IsMinor() {
					continue
				}
				if r := sty.Rectangle(tk.Label).Max.Y + descent; r > rise {
					rise, worst = r, tk.Label
				}
			}
			// The bottom of the data area is where the first bar starts,
			// read off gonum's own layout for the canvas save writes. The
			// axis line sits p.X.Padding + p.X.Width/2 below it, and the
			// label's far corner `rise` above the axis line.
			bottom := f.dataCanvas().Min.Y
			axisY := bottom - f.p.X.Padding - f.p.X.Width/2
			top := axisY + rise
			if top > bottom-defaultXPadding {
				t.Errorf("%s: %s.svg draws %q up to y=%v with the bars starting "+
					"at y=%v (axis line y=%v, rise %v pt). Plot.Draw draws tick "+
					"labels BEFORE the plotters, so the bars paint over it: "+
					"raise p.X.Padding with xTickPadding",
					snap, f.name, worst, top, bottom, axisY, rise)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no figure was measured; this gate passed over nothing")
	}
}

// THE GEOMETRY EVERY FIGURE IS DRAWN WITH, PINNED THE WAY chartedAxes PINS THE
// AXES. See the comment on chartedGeometry for the five mutations this exists
// to catch.
func TestTheFigureGeometryIsThePinnedOne(t *testing.T) {
	eqL := func(t *testing.T, what, snap, fig string, got, want vg.Length) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s.svg %s = %v, pinned %v", snap, fig, what, got, want)
		}
	}
	for path, r := range snapshotRuns(t) {
		snap := filepath.Base(path)
		built := map[string]builtFigure{}
		for _, f := range buildFigures(t, r) {
			built[f.name] = f
		}
		for _, fam := range chartedFamilies {
			perSnap, ok := chartedDrawing[fam]
			if !ok {
				t.Errorf("%s is charted and chartedDrawing has no entry for it", fam)
				continue
			}
			want, ok := perSnap[snap]
			if !ok {
				t.Errorf("%s: %s-*.svg has no pinned geometry for this "+
					"snapshot. A new snapshot brings new bar widths and a new "+
					"canvas; write them down", snap, fam)
				continue
			}
			ratio, okR := built[fam+"-ratio"]
			through, okT := built[fam+"-throughput"]
			if !okR || !okT {
				t.Errorf("%s: %s is charted and one of its two figures was not "+
					"built (ratio=%v throughput=%v)", snap, fam, okR, okT)
				continue
			}
			for _, f := range []builtFigure{ratio, through} {
				if got := f.p.X.Tick.Label.Rotation; got != want.rotation {
					t.Errorf("%s: %s.svg x tick rotation = %v, pinned %v — the "+
						"labels stand at a different angle and every one of them "+
						"moves", snap, f.name, got, want.rotation)
				}
				eqL(t, "x axis padding", snap, f.name, f.p.X.Padding, want.xPadding)
			}
			eqL(t, "bar width", snap, ratio.name, ratio.barW, want.ratioBarWidth)
			eqL(t, "bar width", snap, through.name, through.barW, want.throughputBarWidth)
			eqL(t, "canvas width", snap, ratio.name, ratio.w, want.ratioCanvas[0])
			eqL(t, "canvas height", snap, ratio.name, ratio.h, want.ratioCanvas[1])
			eqL(t, "canvas width", snap, through.name, through.w, want.throughputCanvas[0])
			eqL(t, "canvas height", snap, through.name, through.h, want.throughputCanvas[1])
			if got := ratio.p.Title.TextStyle.Font.Size.Points(); got != want.ratioTitlePt {
				t.Errorf("%s: %s.svg title is %v pt after fitTitle, pinned %v. "+
					"12 pt means the shrink loop did nothing — which is what "+
					"`r.Max.X` instead of `r.Max.X-r.Min.X` does, and the title "+
					"then loses the machine and the date off both ends",
					snap, ratio.name, got, want.ratioTitlePt)
			}
			if got := through.p.Title.TextStyle.Font.Size.Points(); got != want.throughputTitlePt {
				t.Errorf("%s: %s.svg title is %v pt after fitTitle, pinned %v",
					snap, through.name, got, want.throughputTitlePt)
			}
		}
	}
	for fam, g := range chartedDrawing {
		noDeadSnapshotPins(t, fmt.Sprintf("chartedDrawing[%q]", fam), g)
	}
}

// THE PALETTE HAS ONE FILL PER SERIES, AND THEY ARE ALL DIFFERENT.
//
// `bar.Color = palette[i%len(palette)]` over a ten-entry palette means an
// eleventh series silently repeats the first colour and one swatch names two
// rows. Separating every corpus took unmarshal to 32 series and validate to
// 24, and on the re-rendered validate-ratio.svg ALL TEN colours were doubled:
// apache_builds/d64 both #1F77B4, array/d16 and github_events both #FF7F0E,
// array/d256 and gsoc-2018 both #2CA02C, down the whole legend.
//
// Both directions, because either alone passes over nothing: every entry
// distinct, and at least as many entries as the largest legend any committed
// snapshot produces. Red probe: cut the palette back to its first ten entries.
func TestThePaletteHasAFillForEverySeries(t *testing.T) {
	seen := map[string]int{}
	for i, c := range palette {
		key := fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
		if j, ok := seen[key]; ok {
			t.Errorf("palette[%d] and palette[%d] are both %s; two series "+
				"drawn in one colour is a legend that names the wrong bar",
				j, i, key)
		}
		seen[key] = i
	}

	// THE BOUND COMES FROM THE PINS, NOT FROM buildRows.
	//
	// This counted the series by calling buildRows and throughputCorpora — the
	// same calls the renderer makes — so a mapper defect that COLLAPSES two
	// series into one made this gate GREENER: fewer series, a smaller `worst`,
	// a palette that comfortably covers it, and the collapsed legend nobody
	// looked at. chartedAxes pins legendRatio and legendThroughput per family
	// per snapshot, by hand, and those are the legends the figures draw.
	worst, where := 0, ""
	for fam, perSnap := range chartedAxes {
		for snap, ax := range perSnap {
			for name, n := range map[string]int{
				fam + "-throughput": len(ax.legendThroughput),
				fam + "-ratio":      len(ax.legendRatio),
			} {
				if n > worst {
					worst, where = n, snap+" "+name+".svg"
				}
			}
		}
	}
	if worst == 0 {
		t.Fatal("no series were counted; this gate passed over nothing")
	}
	if len(palette) < worst {
		t.Errorf("the biggest legend is %d series (%s) and the palette has %d "+
			"fills; palette[i%%len(palette)] then draws two series in one "+
			"colour and the legend names the wrong bar", worst, where, len(palette))
	}
	if !t.Failed() {
		t.Logf("largest legend %d series (%s); palette has %d distinct fills",
			worst, where, len(palette))
	}
}

var (
	svgSizeRe = regexp.MustCompile(`width="([0-9.]+)pt" height="([0-9.]+)pt"`)
	svgTextRe = regexp.MustCompile(`(?s)<text ([^>]*)>(.*?)</text>`)
	svgAttrRe = regexp.MustCompile(`x="(-?[0-9.]+)"`)
	svgFontRe = regexp.MustCompile(`font-size:([0-9.]+)px`)
)

type svgText struct {
	txt    string
	x      float64
	fontPt float64
}

func readSVG(t *testing.T, path string) (w, h float64, texts []svgText) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	m := svgSizeRe.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("%s: no width/height on the <svg> element", path)
	}
	w, _ = strconv.ParseFloat(m[1], 64)
	h, _ = strconv.ParseFloat(m[2], 64)
	for _, e := range svgTextRe.FindAllStringSubmatch(s, -1) {
		var one svgText
		one.txt = html.UnescapeString(strings.TrimSpace(e[2]))
		if a := svgAttrRe.FindStringSubmatch(e[1]); a != nil {
			one.x, _ = strconv.ParseFloat(a[1], 64)
		}
		if a := svgFontRe.FindStringSubmatch(e[1]); a != nil {
			one.fontPt, _ = strconv.ParseFloat(a[1], 64)
		}
		texts = append(texts, one)
	}
	if len(texts) == 0 {
		t.Fatalf("%s: no <text> elements; the SVG writer's output changed under "+
			"this gate", path)
	}
	return w, h, texts
}

// THE RENDERED SVG PUTS THE LEGEND BESIDE THE PLOT AND CARRIES THE DISCLOSURE.
//
// Two things nothing else can see, both read off the file that ships:
//
//   - save widens the canvas by the legend's width, draws the legend into that
//     strip and the plot into what is left. Replacing that with a plain
//     `p.Draw(dc)` compiles, changes all ten figures, and puts the legend box
//     back over the top-left of the plot — which is where the `this` column
//     is. Every legend label must be drawn in the right-hand strip.
//   - familyXLabels puts "goccy's Valid DECODES the document" under the x axis
//     of both validate charts, because README.md carries that blockquote under
//     one of the two and an SVG travels on its own the moment anyone links to
//     it. Emptying the map compiles and silently removes it from both.
//
// Red probes: `p.Draw(dc)` in place of save's legend strip, and
// `var familyXLabels = map[string]string{}`.
// familyXLabelPins is what each figure's x axis is labelled with, written down
// here rather than asked of main.go's xLabel. See the comment at its use.
var familyXLabelPins = map[string]string{
	"parse":     "library",
	"validate":  "library  (goccy's Valid DECODES the document — see README)",
	"unmarshal": "library",
	"marshal":   "library",
	"streaming": "library",
}

func TestTheRenderedFigureKeepsTheLegendAndTheDisclosure(t *testing.T) {
	for path, r := range snapshotRuns(t) {
		snap := filepath.Base(path)
		dir := t.TempDir()
		files, drawn, err := render(r, dir)
		if err != nil {
			t.Errorf("%s: render: %v", snap, err)
			continue
		}
		if drawn != len(chartedFamilies) || files != 2*len(chartedFamilies) {
			t.Errorf("%s: render wrote %d files for %d families; the README "+
				"embeds %d figures", snap, files, drawn, 2*len(chartedFamilies))
		}
		rows, _, err := buildRows(r.Benches)
		if err != nil {
			t.Fatal(err)
		}
		for _, fam := range chartedFamilies {
			for _, kind := range []string{"ratio", "throughput"} {
				name := fam + "-" + kind + ".svg"
				w, _, texts := readSVG(t, filepath.Join(dir, name))

				// Every legend label lives in the right-hand strip. legendW is
				// re-derived from the plot rather than remembered, so the two
				// cannot drift apart.
				//
				// WHICH labels to look for comes from chartedAxes, which is
				// hand-written per family per snapshot, and not from
				// buildRows: asking the code under test which series it drew
				// and then checking that it drew them is not a check. The two
				// lists are the same today and only one of them is an oracle.
				axis, ok := chartedAxes[fam][snap]
				if !ok {
					t.Errorf("%s: %s is charted and chartedAxes has no pinned "+
						"legend for this snapshot", snap, name)
					continue
				}
				corpora := axis.legendRatio
				if kind != "ratio" {
					// Not every corpus: the throughput chart leaves out one
					// with no MB/s anywhere in it, and a label this gate
					// demanded for a series that is not drawn would be a
					// demand for the swatch-with-no-bar back.
					corpora = axis.legendThroughput
				}
				if len(corpora) == 0 {
					t.Errorf("%s: %s has no legend series; this gate would pass "+
						"over nothing", snap, name)
					continue
				}
				plotRight := w - legendStripOf(t, fam, kind, rows, r)
				for _, c := range corpora {
					n, at := 0, 0.0
					for _, tx := range texts {
						if tx.txt == c {
							n++
							at = tx.x
						}
					}
					if n != 1 {
						t.Errorf("%s: %s draws the legend label %q %d times; "+
							"one of the x categories now collides with a corpus "+
							"name and this gate can no longer tell them apart",
							snap, name, c, n)
						continue
					}
					if at < plotRight {
						t.Errorf("%s: %s draws the legend label %q at x=%v, "+
							"left of the legend strip that starts at %v — the "+
							"legend is back on top of the plot, over the `this` "+
							"column", snap, name, c, at, plotRight)
					}
				}

				// The title still carries the machine and the date.
				title := 0
				for _, tx := range texts {
					if strings.Contains(tx.txt, ", tier ") {
						title++
					}
				}
				if title != 1 {
					t.Errorf("%s: %s carries %d titles naming the tier; the "+
						"footnote is what says which machine and which day the "+
						"figure is evidence of", snap, name, title)
				}

				// And the validate charts carry the disclosure.
				//
				// THE EXPECTED LABEL IS WRITTEN DOWN HERE, NOT ASKED OF THE
				// CODE. This read `want := xLabel(fam)` — the same call the
				// builders make — so a defect moved both sides at once.
				// Measured: `return "library"` -> `return "corpus"` in
				// main.go's xLabel relabels the x axis of EIGHT of the ten
				// figures and the whole suite was RC=0, twice; only the two
				// validate figures survived, and only because the guard below
				// looks for "DECODES" in the same string the mutation left
				// alone.
				want, ok := familyXLabelPins[fam]
				if !ok {
					t.Errorf("%s is charted and familyXLabelPins does not say "+
						"what its x axis is labelled", fam)
					continue
				}
				found := false
				for _, tx := range texts {
					if tx.txt == want {
						found = true
					}
				}
				if !found {
					t.Errorf("%s: %s has no x-axis label reading %q", snap, name, want)
				}
				if fam == "validate" && !strings.Contains(want, "DECODES") {
					t.Errorf("familyXLabels no longer says that goccy's Valid " +
						"decodes the document, so neither validate figure does. " +
						"README.md carries the blockquote under one of the two " +
						"and an SVG travels on its own once anyone links to it")
				}
			}
		}
	}
}

// legendStripOf re-derives the width of the legend strip for one figure.
func legendStripOf(t *testing.T, fam, kind string, rows map[string]map[string]map[string]cell, r run) float64 {
	t.Helper()
	footnote := fmt.Sprintf("%s, %s, tier %s, %s", r.Machine, r.GoVersion, r.Tier, r.Date)
	var p *plot.Plot
	var err error
	if kind == "ratio" {
		p, err = buildRatioPlot(fam, rows[fam], footnote)
	} else {
		p, err = buildThroughputPlot(fam, rows[fam], footnote)
	}
	if err != nil || p == nil {
		t.Fatalf("%s-%s: %v", fam, kind, err)
	}
	_, _, legendW := figureSize(p)
	return float64(legendW)
}

// A RENDER THAT FAILS LEAVES docs/figures EXACTLY AS IT WAS.
//
// The collision error is raised before any write — buildRows runs first — but
// every other error path was not, and `make bench-charts` points `-out` at
// `docs/figures`. Reproduced twice on the real command, `nsMin` set to 0 for
// BenchmarkUnmarshalStruct/ours in a scratch snapshot:
//
//	2026/08/22 18:55:10 unmarshal ratio: plotter: NaN data point
//	RC=1
//	files left: parse-ratio parse-throughput validate-ratio validate-throughput
//
// Four figures from one snapshot and six from another, each with its own
// machine and date in its own title, and nothing in the README saying so.
//
// The gate does both halves: a good snapshot puts ten files in an empty
// directory, and the same snapshot with one zero in it puts NONE there and
// leaves an existing figure untouched. Red probe: save straight into `out`
// instead of into the temp directory.
func TestARenderThatFailsLeavesTheFiguresAlone(t *testing.T) {
	runs := snapshotRuns(t)
	var pick run
	for _, r := range runs {
		pick = r
		break
	}

	good := t.TempDir()
	if _, _, err := render(pick, good); err != nil {
		t.Fatalf("render of a good snapshot: %v", err)
	}
	if got := len(dirEntries(t, good)); got != 2*len(chartedFamilies) {
		t.Fatalf("render wrote %d files, want %d", got, 2*len(chartedFamilies))
	}

	// The same snapshot with one ratio denominator at zero. `ns/ns` is NaN,
	// plotter.NewBarChart refuses it, and the unmarshal ratio figure is the
	// third of the ten — parse and validate are already written by then.
	broken := run{Machine: pick.Machine, GoVersion: pick.GoVersion, Tier: pick.Tier, Date: pick.Date}
	hit := false
	for _, b := range pick.Benches {
		if b.Name == "BenchmarkUnmarshalStruct/ours" {
			b.NsMin, hit = 0, true
		}
		broken.Benches = append(broken.Benches, b)
	}
	if !hit {
		t.Fatal("no BenchmarkUnmarshalStruct/ours row in the snapshot; this " +
			"gate's failure is no longer reachable and it would pass over nothing")
	}

	out := t.TempDir()
	keep := filepath.Join(out, "parse-ratio.svg")
	if err := os.WriteFile(keep, []byte("the figure that was already there"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := render(broken, out); err == nil {
		t.Fatal("a NaN ratio rendered without an error; the failure this gate " +
			"is about cannot happen any more, or it now happens silently")
	}
	got := dirEntries(t, out)
	if len(got) != 1 || got[0] != "parse-ratio.svg" {
		t.Errorf("a failed render left %v in the output directory; it must "+
			"leave exactly what was there, which is [parse-ratio.svg]. "+
			"Otherwise docs/figures carries some figures from one snapshot and "+
			"some from another, each with its own date in its own title", got)
	}
	b, err := os.ReadFile(keep)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "the figure that was already there" {
		t.Error("a failed render overwrote a figure that was already committed")
	}
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		out = append(out, de.Name())
	}
	sort.Strings(out)
	return out
}

// pickSnapshot is one committed snapshot, chosen by name so two runs of a
// gate that mutates it are looking at the same numbers.
func pickSnapshot(t *testing.T, want string) run {
	t.Helper()
	for p, r := range snapshotRuns(t) {
		if filepath.Base(p) == want {
			return r
		}
	}
	t.Fatalf("docs/bench has no %s; this gate would pass over nothing", want)
	return run{}
}

// tenOldFigures fills a directory with the ten names a render writes, each
// holding a string that says which one it is, and returns the map.
func tenOldFigures(t *testing.T, dir string) map[string]string {
	t.Helper()
	was := map[string]string{}
	for _, n := range figureNames() {
		body := "the " + n + " that was already there"
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		was[n] = body
	}
	return was
}

// assertUntouched says the directory holds exactly the files it was given and
// every one of them still has its old bytes.
func assertUntouched(t *testing.T, dir string, was map[string]string) {
	t.Helper()
	got := dirEntries(t, dir)
	if len(got) != len(was) {
		t.Errorf("the output directory holds %v; it must hold exactly the %d "+
			"figures that were there before", got, len(was))
	}
	for n, body := range was {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Errorf("%s is gone: %v", n, err)
			continue
		}
		if string(b) != body {
			t.Errorf("%s was replaced. A render that could not finish must "+
				"leave docs/figures exactly as it was, or the README carries "+
				"some figures from one snapshot and some from another, each "+
				"with its own machine and date in its own title", n)
		}
	}
}

// A FAILED MOVE PUTS BACK EVERY FIGURE IT HAD ALREADY MOVED.
//
// The temp directory closed the half of this that happens while the figures
// are being DRAWN. The half that happens while they are being MOVED was still
// open: `for _, name := range written { os.Rename(...) }` with a `return`
// inside the loop, under a comment reading "A failure leaves docs/figures
// exactly as it was". Failing the 6th of the 10 renames, measured:
//
//	render -> files=5 drawn=5 err=rename .../unmarshal-throughput.svg: file exists
//	   parse-ratio NEW  parse-throughput NEW  validate-ratio NEW
//	   validate-throughput NEW  unmarshal-ratio NEW
//	   marshal-ratio OLD  marshal-throughput OLD
//	   streaming-ratio OLD  streaming-throughput OLD
//
// Five figures from the new snapshot beside four from the old one, which is
// the same README the temp directory was added to prevent — one step further
// down the same function. TestARenderThatFailsLeavesTheFiguresAlone cannot
// see it, because it breaks the snapshot at BUILD time (a NaN in
// buildRatioPlot) and returns before the move loop is reached at all.
//
// POSIX has no atomic multi-file rename and no portable way to make a real
// os.Rename fail on the sixth call and not the fifth, so the gate substitutes
// renameFile — the one seam in main.go that exists for this — and asserts the
// rollback. Red probe: put the old `for ... os.Rename` loop back.
func TestAFailedMoveLeavesTheFiguresExactlyAsTheyWere(t *testing.T) {
	r := pickSnapshot(t, "compare-2026-08-22.json")

	// GREEN HALF FIRST: with renameFile untouched the ten OLD files are all
	// replaced, so the RED half below is not passing on a render that did
	// nothing.
	good := t.TempDir()
	wasGood := tenOldFigures(t, good)
	files, drawn, err := render(r, good)
	if err != nil {
		t.Fatalf("render of a good snapshot over ten existing figures: %v", err)
	}
	if files != len(figureNames()) || drawn != len(chartedFamilies) {
		t.Fatalf("render wrote %d files for %d families, want %d for %d",
			files, drawn, len(figureNames()), len(chartedFamilies))
	}
	if got := dirEntries(t, good); len(got) != len(figureNames()) {
		t.Fatalf("a successful render left %v", got)
	}
	for n := range wasGood {
		b, err := os.ReadFile(filepath.Join(good, n))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) == wasGood[n] {
			t.Fatalf("%s still holds its old bytes after a successful render; "+
				"the RED half of this gate would pass over nothing", n)
		}
	}

	// RED HALF: the 6th of the ten moves into place fails.
	const failAt = 6
	out := t.TempDir()
	was := tenOldFigures(t, out)
	real := renameFile
	// BY DEFER AS WELL AS BY ASSIGNMENT. The restore below is a plain
	// statement, so a panic or a t.Fatal between here and there leaves the
	// seam swapped for every later test in the package — main.go's renameFile
	// is a package variable and the failure would land somewhere else.
	defer func() { renameFile = real }()
	moves := 0
	renameFile = func(oldpath, newpath string) error {
		// Only the moves OUT of the draw directory are counted: the moves that
		// put the old figures aside, and the moves the rollback makes to bring
		// them back, are not what this is failing.
		d := filepath.Base(filepath.Dir(oldpath))
		if strings.HasPrefix(d, ".benchchart-") && !strings.HasPrefix(d, ".benchchart-old-") {
			moves++
			if moves == failAt {
				return fmt.Errorf("injected failure on move %d of %d",
					failAt, len(figureNames()))
			}
		}
		return real(oldpath, newpath)
	}
	files, _, err = render(r, out)
	renameFile = real
	if moves != failAt {
		t.Fatalf("the injected failure was reached on move %d of an expected "+
			"%d. render is no longer moving the drawn figures through "+
			"renameFile, so this gate is exercising nothing", moves, failAt)
	}
	if err == nil {
		t.Fatal("a render whose 6th move failed returned no error")
	}
	if files != 0 {
		t.Errorf("render reported %d files written after a failed move", files)
	}
	assertUntouched(t, out, was)
}

// A ROLLBACK THAT CANNOT FINISH SAYS SO, AND THE ORIGINALS SURVIVE IT.
//
// The gate above fails one forward move and requires the ten old figures back.
// It cannot see the second failure, because the rollback it triggers succeeds.
// `undo` ignored what `renameFile` returned and `defer os.RemoveAll(bak)` ran
// regardless, so a rollback that could not put the originals back reported
// nothing and then DELETED them. Measured, with a failure injected on the 6th
// forward move and on every move out of the aside directory:
//
//	render -> files=0 drawn=5 err=moving unmarshal-throughput.svg into place:
//	          injected failure on move 6
//	docs/figures now holds (0 entries):
//	  of the ten that were there, 10 are not what they were: ... all ten (GONE)
//
// An error naming move 6, an empty output directory, and no mention anywhere
// that ten committed figures had just been destroyed — under a comment reading
// "if any single move fails every move made so far is undone".
//
// Both halves. The originals have to still exist, byte for byte, and the error
// has to name the directory they are in — a rollback failure that is reported
// but leaves nobody able to find the files is the same loss with a message.
// Red probe: put back the ignoring `undo()` and the unconditional
// `defer os.RemoveAll(bak)`.
func TestARollbackThatCannotFinishSaysSoAndKeepsTheOriginals(t *testing.T) {
	r := pickSnapshot(t, "compare-2026-08-22.json")
	out := t.TempDir()
	was := tenOldFigures(t, out)

	const failAt = 6
	real := renameFile
	defer func() { renameFile = real }()
	moves, rollbacks := 0, 0
	renameFile = func(oldpath, newpath string) error {
		d := filepath.Base(filepath.Dir(oldpath))
		switch {
		case strings.HasPrefix(d, ".benchchart-old-"):
			// The rollback's own moves: every one of them fails.
			rollbacks++
			return fmt.Errorf("injected failure on rollback move %d", rollbacks)
		case strings.HasPrefix(d, ".benchchart-"):
			moves++
			if moves == failAt {
				return fmt.Errorf("injected failure on move %d of %d",
					failAt, len(figureNames()))
			}
		}
		return real(oldpath, newpath)
	}
	files, _, err := render(r, out)
	renameFile = real

	if moves != failAt {
		t.Fatalf("the injected failure was reached on move %d of an expected %d",
			moves, failAt)
	}
	if rollbacks != len(figureNames()) {
		t.Fatalf("the rollback tried %d moves and %d figures were put aside; "+
			"this gate is not exercising the rollback it is written about",
			rollbacks, len(figureNames()))
	}
	if err == nil {
		t.Fatal("a render whose 6th move failed AND whose rollback failed " +
			"returned no error")
	}
	if files != 0 {
		t.Errorf("render reported %d files written", files)
	}
	if !strings.Contains(err.Error(), "ROLLBACK DID NOT COMPLETE") {
		t.Errorf("the error is %q. A rollback that could not put the originals "+
			"back has to say so: the message named only the forward move, and "+
			"the reader of it had no reason to look for ten missing figures",
			err)
	}

	// The originals are still on disk, and the error says where.
	var bak string
	for _, n := range dirEntries(t, out) {
		if strings.HasPrefix(n, ".benchchart-old-") {
			bak = filepath.Join(out, n)
		}
	}
	if bak == "" {
		t.Fatalf("the aside directory is gone and %v is what is left of the "+
			"ten committed figures. The rollback could not put them back and "+
			"the sweep deleted them anyway", dirEntries(t, out))
	}
	if !strings.Contains(err.Error(), bak) {
		t.Errorf("the originals are in %s and the error does not name it: %v",
			bak, err)
	}
	for n, body := range was {
		b, readErr := os.ReadFile(filepath.Join(bak, n))
		if readErr != nil {
			t.Errorf("%s is not in %s either: %v", n, bak, readErr)
			continue
		}
		if string(b) != body {
			t.Errorf("%s survived the rollback with different bytes", n)
		}
	}
}

// A FAMILY THAT CANNOT BE DRAWN STOPS THE RENDER; IT DOES NOT LEAVE THE OTHER
// NINE BESIDE A STALE TENTH.
//
// This is the failure that returned RC=0. `buildRatioPlot` gives back
// (nil, nil) for a family with no `this` baseline and `render` skipped a
// family with no rows at all, and neither was an error. Rendering
// compare-2026-08-08.json and then compare-2026-08-22.json with the streaming
// `this` rows dropped:
//
//	second render -> files=9 drawn=5 err=<nil>
//	   streaming-ratio.svg   title date=2026-08-08
//	   (the other nine)      title date=2026-08-22
//
// no error, no message, and a README carrying nine figures from one day and
// one from another. Not hypothetical: streaming's README rows have already
// moved family once, which is what left it four `this` rows.
//
// Three halves, because two of them alone pass over nothing: a family with no
// baseline is an error, a family with no rows at all is an error, and a good
// snapshot still writes all ten. The sweep is here too — a figure from a
// family that is no longer charted is removed rather than left to keep its old
// date forever. Red probe: `if ratio != nil { ... }` in place of the refusal.
func TestARenderThatCannotDrawAFamilyRefusesToWriteAnyOfIt(t *testing.T) {
	r := pickSnapshot(t, "compare-2026-08-22.json")

	// The rows that make streaming's ratio figure possible.
	var baseline, all int
	for _, b := range r.Benches {
		c := classify(b.Name)
		if c.Family != "streaming" {
			continue
		}
		all++
		if c.Library == "this" {
			baseline++
		}
	}
	if baseline == 0 || all == baseline {
		t.Fatalf("the streaming family has %d rows, %d of them `this`; this "+
			"gate needs both kinds to drop one and keep the other", all, baseline)
	}

	drop := func(keep func(row) bool) run {
		out := run{Machine: r.Machine, GoVersion: r.GoVersion, Tier: r.Tier, Date: r.Date}
		for _, b := range r.Benches {
			if keep(classify(b.Name)) {
				out.Benches = append(out.Benches, b)
			}
		}
		return out
	}

	for _, tc := range []struct {
		what string
		snap run
		want string
	}{
		{
			"streaming with no `this` baseline",
			drop(func(c row) bool { return !(c.Family == "streaming" && c.Library == "this") }),
			"no `this` row",
		},
		{
			"streaming with no rows at all",
			drop(func(c row) bool { return c.Family != "streaming" }),
			"has no row in it",
		},
	} {
		out := t.TempDir()
		was := tenOldFigures(t, out)
		files, _, err := render(tc.snap, out)
		if err == nil {
			t.Errorf("%s rendered %d files and returned no error. That is nine "+
				"figures from this snapshot beside a streaming-ratio.svg from "+
				"whatever was rendered last, with the old machine and the old "+
				"date still in its title", tc.what, files)
		} else if !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "streaming") {
			t.Errorf("%s: error is %q; it has to name the family and why",
				tc.what, err)
		}
		assertUntouched(t, out, was)
	}

	// And the good snapshot still writes all ten — over a stale figure from a
	// family nobody charts any more, which must not survive.
	out := t.TempDir()
	stale := filepath.Join(out, "index-ratio.svg")
	if err := os.WriteFile(stale, []byte("a figure from a family that is no longer charted"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, drawn, err := render(r, out)
	if err != nil {
		t.Fatalf("render of the unmodified snapshot: %v", err)
	}
	if files != len(figureNames()) || drawn != len(chartedFamilies) {
		t.Errorf("render wrote %d files for %d families, want %d for %d",
			files, drawn, len(figureNames()), len(chartedFamilies))
	}
	got := dirEntries(t, out)
	want := figureNames()
	sort.Strings(want)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("after a render the output directory holds %v, want %v — a "+
			"figure whose family is no longer charted keeps its old snapshot's "+
			"date in its title for as long as it is left there", got, want)
	}
}

// ---------------------------------------------------------------------------
// THE BARS, READ BACK OUT OF THE FILE THAT SHIPS.
//
// Everything above this line pins a number the RENDERER produced — the bar
// width, the canvas, the rotation, the title's font size, the axis — and every
// one of them is read off the plot object rather than the SVG. That left the
// last step ungated: nothing anywhere read a value out of a DRAWN BAR. Five
// mutations, each compiling, gofmt- and vet-clean, three runs each, whole
// repository at RC=0:
//
//	buildThroughputPlot plots c.ns, not c.mbps      nanoseconds under an
//	                                                axis reading "MB/s
//	                                                (higher is faster)"   5/10
//	buildRatioPlot: rotate `vals` by one            every library's bar
//	                                                shows the NEXT
//	                                                library's ratio       5/10
//	save: the legend at -3.0*vg.Inch                its tail leaves the
//	                                                canvas               10/10
//	bar order reversed inside every group           wrong bar under
//	                                                every label           5/10
//	save: the legend's top reserve removed          the legend is drawn
//	                                                over the title       10/10
//
// A pin cannot close this class. `chartedDrawing` is keyed by snapshot file
// name, so a new benchmark makes a new snapshot, which hits the explicit "no
// pinned geometry for this snapshot" branch and is then filled in by
// transcribing whatever the code just drew. Pinning the output of the code
// under test holds nothing.
//
// So this gate does not pin anything the renderer computed. It reads the
// WRITTEN SVG, calibrates the y axis from the axis line gonum stroked into it
// against the two ends pinned in chartedAxes, decodes the value every bar
// encodes, and compares that value to the number in the snapshot:
//
//	height  <-> the ns ratio or the MB/s the snapshot holds for that cell
//	position <-> the library the x category is labelled with
//	fill    <-> the corpus the legend gives that colour
//
// which is the whole of what a reader takes off these figures.
// ---------------------------------------------------------------------------

var (
	svgRectRe = regexp.MustCompile(`<path d="M([-0-9.eE+]+),([-0-9.eE+]+)L([-0-9.eE+]+),([-0-9.eE+]+)L([-0-9.eE+]+),([-0-9.eE+]+)L([-0-9.eE+]+),([-0-9.eE+]+)Z" style="fill:#([0-9A-F]{6})"`)
	svgLineRe = regexp.MustCompile(`<path d="M([-0-9.eE+]+),([-0-9.eE+]+)L([-0-9.eE+]+),([-0-9.eE+]+)" style="fill:none;stroke:#000000;stroke-width:0\.5"`)
	svgFullRe = regexp.MustCompile(`(?s)<text x="([-0-9.]+)" y="([-0-9.]+)"[^>]*>(.*?)</text>`)
	svgRotRe  = regexp.MustCompile(`(?s)<g transform="rotate\([^)]*\)">.*?</g>`)
	svgDashRe = regexp.MustCompile(`<path d="M([-0-9.eE+]+),([-0-9.eE+]+)L([-0-9.eE+]+),([-0-9.eE+]+)" style="fill:none;stroke:#000000;stroke-dasharray`)
)

type drawnRect struct {
	x0, y0, x1, y1 float64
	fill           string
}

type drawnText struct {
	x, y    float64
	txt     string
	rotated bool
}

// drawnFigure is one written SVG, parsed back into the shapes a reader sees.
//
// The y coordinates are gonum's, not the file's: vgsvg wraps the whole
// document in `scale(1, -1)` so that y runs UP from the bottom-left, which is
// the frame every number in gonum/plot is in. Path coordinates are already in
// it; the `y` attribute of a <text> is its negation, because each text element
// carries a second `scale(1, -1)` to stand the glyphs back up.
type drawnFigure struct {
	name         string
	w, h         float64
	rects        []drawnRect
	texts        []drawnText
	yAxis        [2]float64 // where the axis line puts Y.Min and Y.Max
	yAxisX       float64    // and where it stands, which separates the axis from the plot
	verticalRule int        // how many vertical axis lines were found; must be 1
	majorTicks   []float64  // the 8 pt tick marks, the ones that carry a label
	reference    []float64  // the dashed 1.0 line; the ratio charts have one
	// referenceX is that line's two ends, and it is the only thing in the file
	// that says where a DATA x lands on the page. buildRatioPlot draws it from
	// {X: 0} to {X: len(libOrder)}, so its left end is x-category 0's tick and
	// its right end is one category past the last: the whole nominal axis,
	// measured, with nothing read from the code that placed the bars.
	referenceX [][2]float64
}

func readDrawnFigure(t *testing.T, path string) drawnFigure {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	f := drawnFigure{name: filepath.Base(path)}
	m := svgSizeRe.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("%s: no width/height on the <svg> element", path)
	}
	f.w, f.h = mustFloat(t, m[1]), mustFloat(t, m[2])

	for _, e := range svgRectRe.FindAllStringSubmatch(s, -1) {
		xs := []float64{mustFloat(t, e[1]), mustFloat(t, e[3]), mustFloat(t, e[5]), mustFloat(t, e[7])}
		ys := []float64{mustFloat(t, e[2]), mustFloat(t, e[4]), mustFloat(t, e[6]), mustFloat(t, e[8])}
		sort.Float64s(xs)
		sort.Float64s(ys)
		f.rects = append(f.rects, drawnRect{xs[0], ys[0], xs[3], ys[3], e[9]})
	}
	for _, e := range svgLineRe.FindAllStringSubmatch(s, -1) {
		x0, y0, x1, y1 := mustFloat(t, e[1]), mustFloat(t, e[2]), mustFloat(t, e[3]), mustFloat(t, e[4])
		if x0 == x1 {
			f.verticalRule++
			f.yAxis = [2]float64{math.Min(y0, y1), math.Max(y0, y1)}
			f.yAxisX = x0
			continue
		}
		// A tick mark. gonum strokes a major one over the whole Tick.Length
		// and a minor one over half of it, and only the majors carry a label.
		if math.Abs(x1-x0) > 6 {
			f.majorTicks = append(f.majorTicks, y0)
		}
	}
	for _, e := range svgDashRe.FindAllStringSubmatch(s, -1) {
		if mustFloat(t, e[2]) == mustFloat(t, e[4]) {
			f.reference = append(f.reference, mustFloat(t, e[2]))
			x0, x1 := mustFloat(t, e[1]), mustFloat(t, e[3])
			f.referenceX = append(f.referenceX, [2]float64{math.Min(x0, x1), math.Max(x0, x1)})
		}
	}
	sort.Float64s(f.majorTicks)
	var rot [][]int
	for _, r := range svgRotRe.FindAllStringIndex(s, -1) {
		rot = append(rot, r)
	}
	for _, e := range svgFullRe.FindAllStringSubmatchIndex(s, -1) {
		one := drawnText{
			x:   mustFloat(t, s[e[2]:e[3]]),
			y:   -mustFloat(t, s[e[4]:e[5]]),
			txt: html.UnescapeString(strings.TrimSpace(s[e[6]:e[7]])),
		}
		for _, r := range rot {
			if e[0] >= r[0] && e[1] <= r[1] {
				one.rotated = true
			}
		}
		f.texts = append(f.texts, one)
	}
	if len(f.rects) == 0 || len(f.texts) == 0 || f.verticalRule == 0 {
		t.Fatalf("%s: parsed %d filled rectangles, %d texts and %d vertical "+
			"axis lines. The SVG writer's output changed shape under this gate "+
			"and it is no longer reading the figure", path,
			len(f.rects), len(f.texts), f.verticalRule)
	}
	return f
}

func mustFloat(t *testing.T, s string) float64 {
	t.Helper()
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatalf("%q is not a number in the SVG: %v", s, err)
	}
	return v
}

// legendDrop is how far below the top of the canvas the first legend swatch
// starts, and it is ONE number for all ten figures of every snapshot.
//
// save crops the legend's canvas with `-0.55*vg.Inch` — 39.6 pt reserved for
// the title — and gonum then insets the swatch inside its entry box by the
// rest. That makes the drop a property of the renderer and not of the figure,
// which is why it is a constant here and not thirty transcribed numbers: any
// change to the reserve moves all ten and is red once.
const legendDrop = 42.19

// svgTol is the tolerance every geometric comparison below is made with.
//
// vgsvg writes the <svg> width and height to TWO DECIMALS and every path
// coordinate to five significant figures, which is also two decimals in the
// 300-400 pt range these figures live in. So a number this gate reads back can
// be 0.005 off, and a DIFFERENCE of two of them 0.01.
//
// Bisected across all thirty figures, and the earlier bisection recorded in
// docs/wrong.md entry 86 was wrong about the first step of it:
//
//	0.05, 0.03, 0.02, 0.01   green
//	0.009                    17 fail, every one of them legendDrop
//	0.008                    19: those 17, plus one y tick label and one bar
//
// Not "one comparison". The 17 are the legend-start check and nothing else:
// vgsvg writes that drop as 42.20 on 17 of the thirty figures and 42.19 on the
// other 13 — the same renderer property, rounded from a canvas height and a
// swatch y that are each rounded on their own — while `legendDrop` below is a
// two-decimal literal. The gap is |42.19999999999999 - 42.19| =
// 0.00999999999999801, one unit of the last written decimal. WHAT 0.05
// ABSORBS IS THE CONSTANT'S OWN PRECISION, not vgsvg's. The two that follow at
// 0.008 are the real 5-significant-figure grid: parse-throughput.svg's "3000"
// tick, 0.0080 pt out, and its citm/minio bar, 0.0080 pt out.
//
// WHAT THAT LEAVES INVISIBLE, measured rather than assumed. On a log ratio
// axis 0.05 pt is 0.050-0.208% of a bar's value on every ratio figure, so a 1%
// error in a headline ratio is red. The linear throughput axis is where the
// blind spot is absolute: validate-throughput.svg on compare-2026-08-22.json
// runs tMax = 11615.42 MB/s over an axis line 310.877 pt long, so 0.05 pt is
// 1.868 MB/s ANYWHERE on the figure — 15.7% of its smallest bar,
// BenchmarkShapeValid/gsoc-2018/goccy at 11.91 MB/s. Tightening does not fix
// it: at 0.01 the same bar could still be 3.1% wrong, and at 0.009 the gate is
// red on seventeen legend positions that are not errors. The answer is a
// different check, not a smaller number; it is recorded, not chased.
const svgTol = 0.05

// AN ORACLE DERIVED FROM buildRows IS NOT AN ORACLE.
//
// The gate below used to take its expected value from `buildRows(r.Benches)` —
// the same call `render` makes on the same slice — and compare it with the bar
// `render` drew from it. Both sides then move together. A cell that buildRows
// stops producing is a cell the renderer draws as a zero-height bar (1.0 on the
// ratio axis, 0 on the throughput axis) and `want()` returns exactly that for a
// cell it cannot find, so the two agree about a bar that is no longer a
// measurement. Measured: one `continue` in buildRows for
// BenchmarkShapeDecodeMap/twitter/goccy removes {unmarshal, any/twitter, goccy}
// entirely — unmarshal-ratio.svg and unmarshal-throughput.svg each lose a bar —
// and the whole suite was RC=0, twice. The legend sets, the x categories, the
// four pinned axis numbers and the bar count all stayed put.
//
// cellsFromClassify is the gate's own fold, and it stops at `classify`: one
// pass over the snapshot's benches, keyed the same way, with no buildRows in
// it. A cell dropped, merged or reweighted between classify and the plot is
// then a difference between two sides that no longer share a step.
//
// It refuses a duplicate in a charted family for the same reason buildRows
// does — with two candidates there is no single right answer to compare a bar
// against — and says so rather than picking one.
func cellsFromClassify(t *testing.T, snap string, benches []bench) map[string]map[string]map[string]cell {
	t.Helper()
	charted := map[string]bool{}
	for _, f := range chartedFamilyPins {
		charted[f] = true
	}
	from := map[[3]string]string{}
	out := map[string]map[string]map[string]cell{}
	for _, b := range benches {
		c := classify(b.Name)
		if !charted[c.Family] {
			continue
		}
		k := [3]string{c.Family, c.Corpus, c.Library}
		if prev, ok := from[k]; ok {
			t.Errorf("%s: {%s, %q, %s} is written by both %s and %s; there is no "+
				"one number for the gate to hold that bar to", snap,
				k[0], k[1], k[2], prev, b.Name)
			continue
		}
		from[k] = b.Name
		fm := out[c.Family]
		if fm == nil {
			fm = map[string]map[string]cell{}
			out[c.Family] = fm
		}
		cm := fm[c.Corpus]
		if cm == nil {
			cm = map[string]cell{}
			fm[c.Corpus] = cm
		}
		cm[c.Library] = cell{ns: b.NsMin, mbps: b.Mbps}
	}
	return out
}

// barsInThePinnedFigures is how many bars the thirty figures hold, derived
// from chartedAxes and from nothing else.
//
// Every figure is a full grid: buildRatioPlot and buildThroughputPlot both walk
// every legend series across every x category and append a value or a zero, so
// a figure draws exactly len(legend) * len(x) rectangles. chartedAxes pins both
// of those sets per family per snapshot, so the product is a number the gate
// can require rather than report.
//
// It was a `t.Logf` — "2753 bars on 30 figures" — with `bars == 0` as the only
// assertion, and 2753 is quoted as coverage in docs/verification.md and in
// docs/wrong.md. A gate that prints its coverage and asserts nothing about it
// is a gate whose coverage can halve without a message.
func barsInThePinnedFigures() int {
	n := 0
	for _, fam := range chartedFamilyPins {
		for _, ax := range chartedAxes[fam] {
			n += len(ax.x) * (len(ax.legendRatio) + len(ax.legendThroughput))
		}
	}
	return n
}

// readmeParagraphsNaming groups README.md's paragraphs by the figure they
// name, so a gate can ask whether the page says something about one.
//
// The message under `ratioSeriesWithNoBar` says a labelled series with no bar
// has to be "written down in chartedAxes AND said out loud in README.md", and
// only the first half was ever checked. `grep -n coldstart README.md` gave
// three hits, none of them about the empty series, and the pin was green for
// all three snapshots on that basis. A rule stated in a failure message and
// enforced by nothing is a rule the next round reads as satisfied.
func readmeParagraphsNaming(t *testing.T) map[string][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, para := range strings.Split(string(b), "\n\n") {
		for _, name := range figureNames() {
			if strings.Contains(para, name) {
				out[name] = append(out[name], para)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("README.md names none of the ten figures; this gate is reading " +
			"the wrong file or the embeds are gone")
	}
	return out
}

// EVERY BAR ENCODES THE NUMBER THE SNAPSHOT HOLDS FOR ITS CELL.
//
// Read the header block above this line first. The calibration:
//
//   - gonum strokes ONE vertical line per figure, the y axis, and
//     verticalAxis.draw strokes it from c.Min.Y to c.Max.Y of a canvas whose Y
//     extent is the data canvas's. So the two ends of that line are where
//     Y.Min and Y.Max landed, in the file.
//   - Y.Min and Y.Max come from chartedAxes, which pins them per family per
//     snapshot. Nothing in the calibration is read from the code under test.
//   - a ratio bar is stacked on a baseline of 1.0, so its far end is at
//     Y(ns/thisNs) and its near end at Y(1.0), on a log axis. A throughput bar
//     runs from Y(0) to Y(MB/s), linearly.
//
// and then a bar's height IS its value, decoded and checked against the
// snapshot. Beside it, the two mappings that decide which value a reader
// attributes to which thing: the fill says which corpus the legend gives the
// series, and the position along x says which library the axis labels it. Red
// probes, all five green before this gate existed: c.ns for c.mbps, `vals`
// rotated by one, the offsets reversed inside a group, and either of save's
// two legend numbers.
func TestEveryBarDrawsTheNumberInTheSnapshot(t *testing.T) {
	saidOutLoud := readmeParagraphsNaming(t)
	figures := 0
	bars := 0
	for path, r := range snapshotRuns(t) {
		snap := filepath.Base(path)
		dir := t.TempDir()
		if _, _, err := render(r, dir); err != nil {
			t.Fatalf("%s: render: %v", snap, err)
		}
		rows, _, err := buildRows(r.Benches)
		if err != nil {
			t.Fatalf("%s: %v", snap, err)
		}
		// `rows` is what the RENDERER was handed and is used only for the
		// geometry it decides — the legend strip's width. Every VALUE below
		// comes from cells, which is folded out of r.Benches by this file.
		cells := cellsFromClassify(t, snap, r.Benches)
		for _, fam := range chartedFamilies {
			axis, ok := chartedAxes[fam][snap]
			if !ok {
				t.Errorf("%s: %s-*.svg has no pinned axis, so there is nothing "+
					"to calibrate the bars against", snap, fam)
				continue
			}
			fm := cells[fam]
			thisNs := map[string]float64{}
			for c, cm := range fm {
				if base, ok := cm["this"]; ok {
					thisNs[c] = base.ns
				}
			}
			for _, kind := range []string{"ratio", "throughput"} {
				corpora := axis.legendThroughput
				yMin, yMax := axis.tMin, axis.tMax
				logScale := false
				if kind == "ratio" {
					corpora, yMin, yMax = axis.legendRatio, axis.yMin, axis.yMax
					logScale = true
				}
				want := func(corpus, lib string) (near, far float64) {
					if kind == "ratio" {
						c, ok := fm[corpus][lib]
						if !ok {
							return 1, 1
						}
						return 1, c.ns / thisNs[corpus]
					}
					c, ok := fm[corpus][lib]
					if !ok {
						return 0, 0
					}
					return 0, c.mbps
				}
				fig := readDrawnFigure(t, filepath.Join(dir, fam+"-"+kind+".svg"))
				figures++

				// THE X CATEGORIES IN THE ORDER THEY ARE DRAWN, TAKEN OFF THE
				// TICK LABELS THEMSELVES.
				//
				// chartedAxes.x pins the SET, sorted. The order on the figure
				// is the baseline column first and the rivals alphabetically
				// after it, so that a reader has something to read the rest
				// against, and taking it from the labels rather than from a
				// list in the gate is what makes the value check below a check
				// on which bar sits under which NAME.
				//
				// The tick labels are the only rotated text on the figure and
				// they all sit at the same height on the axis, so in the
				// rotated frame their y attributes step evenly along the axis
				// and are in the order of the categories they mark. Their x
				// attributes are NOT: gonum right-aligns a rotated tick label,
				// so a long one starts further left, and sorting by x puts
				// `sonic-default-NOT-comparable` before `sonic` on both marshal
				// figures. The y offset is glyph-independent — FillText moves a
				// label by `Height(txt)`, which counts lines and not
				// descenders — so this ordering is the drawn one.
				inX := map[string]bool{}
				for _, l := range axis.x {
					inX[l] = true
				}
				var ticks []drawnText
				for _, tx := range fig.texts {
					if tx.rotated && inX[tx.txt] {
						ticks = append(ticks, tx)
					}
				}
				sort.Slice(ticks, func(a, b int) bool { return ticks[a].y > ticks[b].y })
				libOrder := make([]string, len(ticks))
				for i, tk := range ticks {
					libOrder[i] = tk.txt
				}
				if len(libOrder) != len(axis.x) {
					t.Errorf("%s: %s labels %d x categories and %d libraries "+
						"are charted; a bar under an unlabelled tick is a bar "+
						"nobody can attribute", snap, fig.name, len(libOrder), len(axis.x))
					continue
				}
				rest := append([]string(nil), libOrder[1:]...)
				sort.Strings(rest)
				if libOrder[0] != "this" || strings.Join(rest, " ") != strings.Join(libOrder[1:], " ") {
					t.Errorf("%s: %s labels its x axis %q. The baseline column "+
						"is drawn first and the rivals alphabetically after it",
						snap, fig.name, libOrder)
					continue
				}
				if fig.verticalRule != 1 {
					t.Errorf("%s: %s has %d vertical axis lines; the gate cannot "+
						"tell which one calibrates the bars", snap, fig.name,
						fig.verticalRule)
					continue
				}
				yOf := func(v float64) float64 {
					n := (v - yMin) / (yMax - yMin)
					if logScale {
						n = (math.Log(v) - math.Log(yMin)) / (math.Log(yMax) - math.Log(yMin))
					}
					return fig.yAxis[0] + n*(fig.yAxis[1]-fig.yAxis[0])
				}

				// The legend strip is the right-hand slice save widened the
				// canvas by; every palette-filled rectangle left of it is a bar
				// and every one inside it is a legend swatch.
				strip := fig.w - legendStripOf(t, fam, kind, rows, r)
				series := map[string]int{}
				for i := range corpora {
					c := palette[i%len(palette)]
					series[fmt.Sprintf("%02X%02X%02X", c.R, c.G, c.B)] = i
				}
				bySeries := map[int][]drawnRect{}
				var swatches []drawnRect
				for _, rc := range fig.rects {
					if rc.fill == "FFFFFF" {
						continue // the page background
					}
					i, known := series[rc.fill]
					if !known {
						t.Errorf("%s: %s draws a rectangle filled #%s and no "+
							"series has that colour; a reader has no way to "+
							"tell what it is", snap, fig.name, rc.fill)
						continue
					}
					if rc.x0 >= strip-svgTol {
						swatches = append(swatches, rc)
						continue
					}
					bySeries[i] = append(bySeries[i], rc)
				}

				// --- the values -------------------------------------------
				byCategory := make([][]drawnRect, len(libOrder))
				drewSomething := map[string]bool{}
				for i, corpus := range corpora {
					rs := bySeries[i]
					sort.Slice(rs, func(a, b int) bool { return rs[a].x0 < rs[b].x0 })
					if len(rs) != len(libOrder) {
						t.Errorf("%s: %s draws %d bars in the %q series and the "+
							"x axis has %d categories. A series with a bar "+
							"missing shifts every bar after it under the wrong "+
							"label", snap, fig.name, len(rs), corpus, len(libOrder))
						continue
					}
					for j, lib := range libOrder {
						near, far := want(corpus, lib)
						lo, hi := math.Min(yOf(near), yOf(far)), math.Max(yOf(near), yOf(far))
						if math.Abs(rs[j].y0-lo) > svgTol || math.Abs(rs[j].y1-hi) > svgTol {
							t.Errorf("%s: %s draws the %s/%s bar from y=%v to "+
								"y=%v. The snapshot's number for that cell is "+
								"%v, which this figure's axis puts between "+
								"y=%v and y=%v. The bar a reader measures is "+
								"not the measurement",
								snap, fig.name, corpus, lib,
								rs[j].y0, rs[j].y1, far, lo, hi)
						}
						if hi-lo > svgTol {
							drewSomething[corpus] = true
						}
						byCategory[j] = append(byCategory[j], rs[j])
						bars++
					}
				}

				// --- the order inside a group -----------------------------
				//
				// Every group is the legend read left to right. Reversing the
				// offsets keeps each bar's colour and its value together and
				// still puts a different bar under every tick.
				for j, group := range byCategory {
					if len(group) != len(corpora) {
						continue // already reported above
					}
					for k := 1; k < len(group); k++ {
						if group[k].x0 <= group[k-1].x0 {
							t.Errorf("%s: %s draws the %q group with %q at "+
								"x=%v and %q at x=%v. The series run left to "+
								"right in the order the legend lists them, and "+
								"these two are the wrong way round",
								snap, fig.name, libOrder[j], corpora[k-1],
								group[k-1].x0, corpora[k], group[k].x0)
							break
						}
					}
				}

				// --- the width a bar is drawn at, and where its group ends -
				//
				// chartedDrawing pins what barWidth() RETURNS. This is what
				// ended up on the page, and the reason the cap exists at all:
				// `bar.Offset = width*i - width*step/2` spreads a group over
				// `series * width`, and at the 41 series the marshal family
				// really has an uncapped 0.22 cm group is 9 cm against a
				// category pitch of 1 cm — a bar four categories from the tick
				// it belongs to, which a reader attributes to the wrong
				// library.
				wantW := float64(chartedDrawing[fam][snap].throughputBarWidth)
				if kind == "ratio" {
					wantW = float64(chartedDrawing[fam][snap].ratioBarWidth)
				}
				// centres is indexed BY CATEGORY and holds NaN for one that
				// was not read, because the pitch below indexes it: appending
				// only the groups that were complete made centres[j] the wrong
				// group the moment one was skipped.
				centres := make([]float64, len(libOrder))
				for i := range centres {
					centres[i] = math.NaN()
				}
				for j, group := range byCategory {
					if len(group) != len(corpora) {
						continue
					}
					lo, hi := group[0].x0, group[0].x1
					for _, rc := range group {
						if math.Abs((rc.x1-rc.x0)-wantW) > svgTol {
							t.Errorf("%s: %s draws a bar %v pt wide and "+
								"barWidth answers %v", snap, fig.name,
								rc.x1-rc.x0, wantW)
							break
						}
						lo, hi = math.Min(lo, rc.x0), math.Max(hi, rc.x1)
					}
					centres[j] = (lo + hi) / 2
					if j > 0 && !math.IsNaN(centres[j-1]) {
						pitch := centres[j] - centres[j-1]
						if hi-lo > pitch+svgTol {
							t.Errorf("%s: %s spreads the %q group over %v pt "+
								"against a category pitch of %v pt, so a bar "+
								"lands under a neighbouring tick and is read as "+
								"another library's", snap, fig.name,
								libOrder[j], hi-lo, pitch)
						}
					}
				}

				// --- and WHERE the group sits, against its own tick --------
				//
				// Everything above this is relative: the bars' order inside a
				// group, the group's spread against the pitch, the width. All
				// three are invariant under sliding every group the same
				// distance along x, and so was the whole gate. Measured: a
				// uniform `+5 pt` (then `+7 pt`) added to every `bar.Offset` in
				// both builders is GREEN twice — every group moves 5 pt, which
				// is 17% of marshal-ratio's 29.37 pt category pitch, and every
				// bar on the figure is read under a tick that is not its own.
				// That is the "position says which library" claim, and nothing
				// held it.
				//
				// The anchor is the dashed 1.0 line. buildRatioPlot draws it
				// from data x=0 to data x=len(libOrder) — the tick of the first
				// category to one past the last — so its two ends give the
				// whole nominal axis in page coordinates, off the file, with
				// nothing read from the bars. Category j's tick is then
				// x0 + j*(x1-x0)/n, and the group drawn for it has to be
				// centred there. On the fifteen committed ratio figures the
				// worst residual is 0.0072 pt against a 0.05 pt tolerance.
				//
				// THE THROUGHPUT CHART NOW HAS THE SAME ANCHOR, and this is
				// how it was closed rather than recorded. It had none: it drew
				// no reference line, gonum's padX derives the axis margins from
				// the plotters' own glyph boxes so the mapping moves when the
				// bars move, and the rotated tick labels are aligned by a rule
				// that leaves one unknown per figure — tx.y is affine in the
				// tick's page x with slope -sin θ, which gives the PITCH and
				// not the origin. Recovering the origin from the label anchor
				// plus the string width was measured and abandoned: the implied
				// axis y disagrees by 1.39 pt on validate and 18.30 pt on
				// marshal, so the model is wrong.
				//
				// buildThroughputPlot draws a dashed line from data x=0 to data
				// x=len(libOrder) at y=0 instead, lying on the bar baselines,
				// and its two ends give the axis the same way the ratio chart's
				// 1.0 line does. Worst residual across all fifteen throughput
				// figures: 0.0042 pt, against 0.0072 pt on the fifteen ratio
				// figures and a 0.05 pt tolerance. `+5 pt` on
				// buildThroughputPlot alone — the mutation entry 87 recorded as
				// unheld — is red on every one of them.
				//
				// Ruled out first, each measured: NominalX sets p.X.Width = 0
				// so there is no horizontal axis stroke to read; the y-axis
				// line's x is the pre-padX data edge, which is one point and
				// not a data-x anchor; Tick.Length = 0 means no x tick marks
				// are drawn at all; and the legend strip's left edge is
				// w - legendW, outside padX entirely.
				if len(fig.referenceX) == 1 {
					x0, x1 := fig.referenceX[0][0], fig.referenceX[0][1]
					pitch := (x1 - x0) / float64(len(libOrder))
					for j, c := range centres {
						if math.IsNaN(c) {
							continue
						}
						tick := x0 + float64(j)*pitch
						if math.Abs(c-tick) > svgTol {
							t.Errorf("%s: %s centres the %q group at x=%v and "+
								"that category's tick is at x=%v, %v pt away "+
								"against a pitch of %v pt. The bars are read "+
								"off the axis by position, so a group that is "+
								"not over its own tick is every one of its "+
								"bars attributed to the wrong library",
								snap, fig.name, libOrder[j], c, tick,
								math.Abs(c-tick), pitch)
						}
					}
				}

				// --- the axis a reader reads the bars against --------------
				//
				// The units, and then the numbers printed up the side. The
				// bars decode against the axis LINE; nothing checked that the
				// ticks beside it say what that line means, and a tick marker
				// that prints a different scale moves no bar at all.
				wantY := "MB/s (higher is faster)"
				if kind == "ratio" {
					wantY = "time ÷ this library's time (1.0 = level; lower is faster)"
				}
				foundY := false
				for _, tx := range fig.texts {
					if tx.rotated && tx.txt == wantY {
						foundY = true
					}
				}
				if !foundY {
					t.Errorf("%s: %s has no y-axis label reading %q; the bars "+
						"are heights with no unit beside them", snap, fig.name, wantY)
				}
				var yTickLabels []drawnText
				for _, tx := range fig.texts {
					if tx.rotated || tx.x >= fig.yAxisX {
						continue
					}
					if _, err := strconv.ParseFloat(tx.txt, 64); err == nil {
						yTickLabels = append(yTickLabels, tx)
					}
				}
				sort.Slice(yTickLabels, func(a, b int) bool { return yTickLabels[a].y < yTickLabels[b].y })
				// One is enough to pair, and two of the ten really have one:
				// marshal-ratio and streaming-ratio span less than a decade
				// above 1.0, so LogTicks numbers a single gridline on them.
				if len(yTickLabels) != len(fig.majorTicks) || len(yTickLabels) == 0 {
					t.Errorf("%s: %s has %d numbers up the y axis and %d major "+
						"tick marks; the gate cannot pair them", snap, fig.name,
						len(yTickLabels), len(fig.majorTicks))
				} else {
					for k, tk := range fig.majorTicks {
						v := mustFloat(t, yTickLabels[k].txt)
						if math.Abs(yOf(v)-tk) > svgTol {
							t.Errorf("%s: %s prints %q against a tick at y=%v, "+
								"and this figure's axis puts %v at y=%v. A "+
								"reader taking a number off the side of the "+
								"chart reads the wrong one",
								snap, fig.name, yTickLabels[k].txt, tk, v, yOf(v))
						}
						if math.Abs(yTickLabels[k].y-tk) > 6 {
							t.Errorf("%s: %s prints %q at y=%v against its tick "+
								"at y=%v", snap, fig.name, yTickLabels[k].txt,
								yTickLabels[k].y, tk)
						}
					}
				}
				// BOTH CHARTS DRAW EXACTLY ONE DASHED REFERENCE LINE, and its
				// height is the baseline the bars are read from: 1.0 on the
				// ratio chart, 0 on the throughput chart. The throughput one is
				// also the X-AXIS ANCHOR — see the tick check above — which is
				// what it was added for; lying on the bar baselines is what
				// makes it free to look at.
				baseline := 1.0
				if kind == "throughput" {
					baseline = 0
				}
				switch {
				case len(fig.reference) != 1:
					t.Errorf("%s: %s draws %d dashed reference lines; exactly "+
						"one is what every bar on it is read against, and its "+
						"two ends are the only thing on the figure that says "+
						"where the x categories are",
						snap, fig.name, len(fig.reference))
				case math.Abs(fig.reference[0]-yOf(baseline)) > svgTol:
					t.Errorf("%s: %s draws its dashed line at y=%v and %v is "+
						"at y=%v. Every bar is anchored at %v and the line is "+
						"the only thing on the figure that says where that is",
						snap, fig.name, fig.reference[0], baseline,
						yOf(baseline), baseline)
				}

				// --- the legend -------------------------------------------
				if len(swatches) != len(corpora) {
					t.Errorf("%s: %s draws %d legend swatches for %d series",
						snap, fig.name, len(swatches), len(corpora))
					continue
				}
				sort.Slice(swatches, func(a, b int) bool { return swatches[a].y0 > swatches[b].y0 })
				for k, sw := range swatches {
					if got := series[sw.fill]; got != k {
						t.Errorf("%s: %s puts the %q swatch %d from the top and "+
							"its series is %d from the top of the legend; the "+
							"colours and the names no longer line up",
							snap, fig.name, corpora[got], k+1, got+1)
						continue
					}
					if sw.x0 < -svgTol || sw.x1 > fig.w+svgTol || sw.y0 < -svgTol || sw.y1 > fig.h+svgTol {
						t.Errorf("%s: %s draws the %q swatch at x=[%v,%v] "+
							"y=[%v,%v) on a %vx%v canvas — part of the legend "+
							"is off the page", snap, fig.name, corpora[k],
							sw.x0, sw.x1, sw.y0, sw.y1, fig.w, fig.h)
					}
					label := corpora[k]
					found := false
					for _, tx := range fig.texts {
						if tx.rotated || tx.txt != label {
							continue
						}
						if tx.x > sw.x1 && tx.y >= sw.y0-1 && tx.y <= sw.y1+1 {
							found = true
						}
					}
					if !found && label != "" {
						t.Errorf("%s: %s has no legend label %q beside the "+
							"swatch at y=[%v,%v]; the swatch and the name a "+
							"reader reads it by have come apart",
							snap, fig.name, label, sw.y0, sw.y1)
					}
				}
				if drop := fig.h - swatches[0].y1; math.Abs(drop-legendDrop) > svgTol {
					t.Errorf("%s: %s starts its legend %v pt below the top of "+
						"the canvas; every figure starts it at %v. save reserves "+
						"the top of the strip for the title and nothing else "+
						"moves this", snap, fig.name, drop, legendDrop)
				}
				var titleY float64
				for _, tx := range fig.texts {
					if !tx.rotated && strings.Contains(tx.txt, ", tier ") {
						titleY = tx.y
					}
				}
				if titleY == 0 {
					t.Errorf("%s: %s has no title carrying the tier", snap, fig.name)
				} else if swatches[0].y1 > titleY {
					t.Errorf("%s: %s draws the top legend swatch up to y=%v and "+
						"the title's baseline is at y=%v — the legend is drawn "+
						"over the machine, the tier and the date",
						snap, fig.name, swatches[0].y1, titleY)
				}

				// --- a labelled series with no bar ------------------------
				pinnedEmpty := axis.throughputSeriesWithNoBar
				if kind == "ratio" {
					pinnedEmpty = axis.ratioSeriesWithNoBar
				}
				isPinned := map[string]bool{}
				for _, c := range pinnedEmpty {
					isPinned[c] = true
					if drewSomething[c] {
						t.Errorf("%s: %s pins %q as a series with no bar and it "+
							"draws one. The pin is dead", snap, fig.name, c)
					}
					// AND THE OTHER HALF OF THE MESSAGE BELOW. A pin makes the
					// gate green; it does not tell the reader of the figure
					// anything. The README has to name the figure and the
					// series in one paragraph, or a reader meets a coloured
					// square with a name beside it, finds nothing under it, and
					// has nowhere to learn why.
					said := false
					for _, para := range saidOutLoud[fig.name] {
						if strings.Contains(para, "`"+c+"`") {
							said = true
						}
					}
					if !said {
						t.Errorf("%s: %s pins %q as a series with no bar and no "+
							"paragraph of README.md names both the figure and "+
							"`%s`. chartedAxes keeps this gate quiet; only the "+
							"README tells the person looking at the swatch",
							snap, fig.name, c, c)
					}
				}
				for _, c := range corpora {
					if !drewSomething[c] && !isPinned[c] {
						t.Errorf("%s: %s gives %q a coloured swatch and a name "+
							"in the legend and draws no bar for it anywhere on "+
							"the figure. Either the series has a bar or it is "+
							"written down in chartedAxes and said out loud in "+
							"README.md", snap, fig.name, c)
					}
				}
			}
		}
	}
	wantFigures := 2 * len(chartedFamilies) * len(snapshotRuns(t))
	if figures != wantFigures {
		t.Fatalf("%d figures were read and docs/bench holds %d snapshots of %d "+
			"charted families; this gate must cover two figures of each",
			figures, len(snapshotRuns(t)), len(chartedFamilies))
	}
	// The count was `bars == 0` under a t.Logf. len(legend)*len(x) per figure,
	// summed over the pins, is the number every one of those bars has to be —
	// so a series or a category that stops being drawn is short here and says
	// so, instead of printing a smaller number nobody reads.
	if want := barsInThePinnedFigures(); bars != want {
		t.Fatalf("%d bars were decoded and chartedAxes pins %d "+
			"(sum of len(x)*(len(legendRatio)+len(legendThroughput)) over the "+
			"%d figures). A bar that stops being drawn, or a series the gate "+
			"stops reaching, is coverage lost with no other message",
			bars, want, figures)
	}
	if !t.Failed() {
		t.Logf("%d bars on %d figures decoded from the written SVG and matched "+
			"against the snapshot", bars, figures)
	}
}

// drawnSeriesWithNoBar names the legend entries of one written figure whose
// every bar has zero height.
func drawnSeriesWithNoBar(t *testing.T, path string, corpora []string, legendW float64) []string {
	t.Helper()
	fig := readDrawnFigure(t, path)
	series := map[string]int{}
	for i := range corpora {
		c := palette[i%len(palette)]
		series[fmt.Sprintf("%02X%02X%02X", c.R, c.G, c.B)] = i
	}
	drew := make([]bool, len(corpora))
	strip := fig.w - legendW
	for _, rc := range fig.rects {
		if rc.fill == "FFFFFF" || rc.x0 >= strip-svgTol {
			continue
		}
		i, ok := series[rc.fill]
		if !ok {
			t.Fatalf("%s: a bar filled #%s belongs to no series", path, rc.fill)
		}
		if rc.y1-rc.y0 > svgTol {
			drew[i] = true
		}
	}
	var out []string
	for i, c := range corpora {
		if !drew[i] {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// A LEGEND ENTRY WITH A NAME AND NO BAR IS SEEN, AND A NEW ONE IS RED.
//
// TestNoChartedCellHasAnEmptyCorpus covers the OTHER half of this pair: a
// swatch with no LABEL, the corpus-less series. The half it does not cover is
// a swatch WITH a label and no bar, which is what parse-ratio.svg has three of
// — `n=100`, `n=1000` and `n=10000` have a `this` baseline and no rival, so
// every bar in the series is at exactly 1.0 and a bar at 1.0 on an anchored
// chart has no height. Nothing anywhere counted them.
//
// Both halves, off the written file. Green: the committed snapshot draws the
// three that chartedAxes pins, and no fourth. Red: dropping the five non-`this`
// parse/canada rows makes `canada` a fourth, and before this existed that
// change left chartedAxes green, the figure geometry green and both drawing
// invariants green across three runs.
func TestALabelledSeriesWithNoBarIsSeen(t *testing.T) {
	base := pickSnapshot(t, "compare-2026-08-22.json")
	probe := run{Machine: base.Machine, GoVersion: base.GoVersion, Tier: base.Tier, Date: base.Date}
	dropped := 0
	for _, b := range base.Benches {
		c := classify(b.Name)
		if c.Family == "parse" && c.Corpus == "canada" && c.Library != "this" {
			dropped++
			continue
		}
		probe.Benches = append(probe.Benches, b)
	}
	const wantDropped = 5
	if dropped != wantDropped {
		t.Fatalf("the snapshot has %d non-`this` parse/canada rows, not %d; "+
			"this gate's red half is written about the ones it no longer has",
			dropped, wantDropped)
	}

	for _, tc := range []struct {
		what string
		snap run
		want []string
	}{
		{"the committed snapshot", base, []string{"n=100", "n=1000", "n=10000"}},
		{"with the five non-`this` parse/canada rows dropped", probe,
			[]string{"canada", "n=100", "n=1000", "n=10000"}},
	} {
		dir := t.TempDir()
		if _, _, err := render(tc.snap, dir); err != nil {
			t.Fatalf("%s: render: %v", tc.what, err)
		}
		rows, _, err := buildRows(tc.snap.Benches)
		if err != nil {
			t.Fatalf("%s: %v", tc.what, err)
		}
		var corpora []string
		for c, cm := range rows["parse"] {
			if _, ok := cm["this"]; ok {
				corpora = append(corpora, c)
			}
		}
		sort.Strings(corpora)
		got := drawnSeriesWithNoBar(t, filepath.Join(dir, "parse-ratio.svg"),
			corpora, legendStripOf(t, "parse", "ratio", rows, tc.snap))
		if strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("%s: parse-ratio.svg draws a labelled swatch and no bar "+
				"for %q; %q is what it must be. A coloured square with a corpus "+
				"name beside it and nothing under it on the whole figure is a "+
				"series a reader looks for and cannot find",
				tc.what, got, tc.want)
		}
	}
}
