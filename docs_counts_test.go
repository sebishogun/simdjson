package simdjson

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// THE ROADMAP'S COUNTS ARE THE COUNTS IN THE FILES.
//
// `docs/roadmap.md` states three numbers about `docs/wrong.md` and about its
// own closed-by-measurement table: how many `##` entries there are, how many
// carry a loss word, and how many rows the table has. All three were carried
// as prose and none was checked.
//
// They rotted twice. "Roughly 23 are missing" and then "roughly 13 are
// missing" were both written down without being derived, and both were a
// SUBTRACTION of entries minus rows — different units, because one row covers
// several entries (the quote kernel: four entries, two rows). This gate does
// not fix the units problem; it fixes the part that can be checked, which is
// that the three stated numbers match the files.
//
// READ FROM THE DOCUMENT, not restated here: a constant in this file and a
// number in the roadmap can disagree forever.
func TestTheRoadmapsRecordCountsAreReal(t *testing.T) {
	wrong, err := os.ReadFile("docs/wrong.md")
	if err != nil {
		t.Fatal(err)
	}
	road, err := os.ReadFile("docs/roadmap.md")
	if err != nil {
		t.Fatal(err)
	}

	entries := regexp.MustCompile(`(?m)^## `).FindAllIndex(wrong, -1)
	bodies := regexp.MustCompile(`(?m)^## .+$`).Split(string(wrong), -1)[1:]
	loss := regexp.MustCompile(`(?i)\breverted\b|\bRemoved whole\b|\bregression\b|\bslower\b|\bnot used\b|\blost\b|\bdid not move\b`)
	lossy := 0
	for _, b := range bodies {
		if loss.MatchString(b) {
			lossy++
		}
	}

	tbl := string(road)
	i := strings.Index(tbl, "| idea | killing measurement | record |")
	if i < 0 {
		t.Fatal("the closed-by-measurement table's header is gone; this gate " +
			"reads it, so repoint the gate rather than leaving it green")
	}
	tbl = strings.SplitN(tbl[i:], "\n\n", 2)[0]
	rows := 0
	for _, l := range strings.Split(tbl, "\n") {
		if strings.HasPrefix(l, "| ") && !strings.HasPrefix(l, "| idea") && !strings.HasPrefix(l, "|---") {
			rows++
		}
	}

	for _, tc := range []struct {
		what    string
		got     int
		pattern string
	}{
		{"## entries in wrong.md", len(entries), `(\d+)\s*\n?\s*entries whose body carries a loss word`},
		{"entries with a loss word", lossy, `entries whose body carries a loss word\s+(\d+)`},
		{"rows in this table", rows, `rows in this table\s+(\d+)`},
	} {
		m := regexp.MustCompile(tc.pattern).FindStringSubmatch(string(road))
		if m == nil {
			// NOT a `continue`. It was one, under a comment saying "the
			// block's wording changed; the shape check below catches it" --
			// and the shape check only looks for the literal "rows in this
			// table", so renaming the loss-word line took two of these three
			// comparisons out and left the gate green over a block carrying
			// 999 and 888. Measured: RC=0. A gate that goes quiet when the
			// thing it reads is reworded is a gate that has been switched off
			// by an edit nobody meant as one.
			t.Errorf("docs/roadmap.md's derived-counts block no longer matches "+
				"/%s/, so %q is not being checked against the files. Reword the "+
				"block if you like -- and repoint this pattern in the same "+
				"commit", tc.pattern, tc.what)
			continue
		}
		claimed, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		if claimed != tc.got {
			t.Errorf("the roadmap says %d %s; the files say %d",
				claimed, tc.what, tc.got)
		}
	}

	// The block has to still be there at all, or every comparison above is
	// skipped and this passes over nothing.
	if !strings.Contains(string(road), "rows in this table") {
		t.Error(`docs/roadmap.md no longer carries the derived-counts block ` +
			`("rows in this table"). Without it the numbers are prose again`)
	}
	if rows == 0 || lossy == 0 {
		t.Fatalf("derived %d rows and %d lossy entries; the parse has lost the "+
			"files rather than the files being empty", rows, lossy)
	}
	if !t.Failed() {
		t.Logf("%d entries, %d with a loss word, %d rows", len(entries), lossy, rows)
	}
}

// EVERY FUZZ TARGET IN THE TREE IS IN THE LIST THAT RUNS THEM.
//
// `make fuzz` iterates FUZZ_LIST. A `Fuzz*` function absent from it is never
// fuzzed by any gate, and nothing says so: the target compiles, `go test`
// runs its seed corpus, and the release gate walks straight past it. Four
// were in that state -- FuzzAppendIntMatchesStrconv, FuzzRenderMatchesStdlib,
// FuzzSchubfachAgainstStrconv and FuzzSetPath, the last of which is the
// example in the Makefile's own comment above FUZZ_LIST.
//
// Both directions: a name in the list that no function defines would make
// `make fuzz` fail on a target that does not exist, which is a different
// wasted hour.
func TestEveryFuzzTargetIsInTheFuzzList(t *testing.T) {
	mk, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)FUZZ_LIST \?=(.*?)\n[^\s\\]`).FindStringSubmatch(string(mk))
	if m == nil {
		t.Fatal("the Makefile no longer assigns FUZZ_LIST in a form this gate " +
			"can read; repoint it rather than leaving it green")
	}
	listed := map[string]bool{}
	for _, f := range strings.Fields(strings.ReplaceAll(m[1], "\\", " ")) {
		listed[f] = true
	}
	if len(listed) == 0 {
		t.Fatal("FUZZ_LIST parsed empty; the parse has lost the file")
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]string{} // name -> file
	decl := regexp.MustCompile(`(?m)^func (Fuzz[A-Za-z0-9_]*)\(`)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range decl.FindAllStringSubmatch(string(src), -1) {
			declared[d[1]] = e.Name()
		}
	}
	if len(declared) == 0 {
		t.Fatal("no Fuzz functions found in the package; the scan has lost the files")
	}

	for name, file := range declared {
		if !listed[name] {
			t.Errorf("%s (%s) is not in FUZZ_LIST, so `make fuzz` never runs it",
				name, file)
		}
	}
	for name := range listed {
		if _, ok := declared[name]; !ok {
			t.Errorf("FUZZ_LIST names %s and no test file declares it; "+
				"`make fuzz` would fail on a target that does not exist", name)
		}
	}
	if !t.Failed() {
		t.Logf("%d fuzz targets, %d listed", len(declared), len(listed))
	}
}

// THE FIGURES AND THE TABLES ARE DRAWN FROM ONE SNAPSHOT, AND THE README SAYS
// WHICH.
//
// The Performance section names the snapshot the tables come from, in a link a
// reader can click. The ten SVGs carry theirs in their own titles, where the
// renderer writes the machine, the Go version, the tier and the date. Nothing
// held the two together, and they are the two halves of the same claim: a
// re-render that lands newer figures beside older tables gives a reader two
// sets of numbers measured on different days, on different Go versions,
// against each other, with nothing on the page saying so.
//
// The rule is that they move together. This is what enforces it: a render from
// a newer snapshot is RED until the tables are re-derived from the same one,
// or until the README says in its own words which half is from where — and
// either of those is a decision someone takes on purpose rather than a
// difference nobody notices.
//
// Both directions. Every figure has to carry a footnote at all (a title that
// has lost its date is not evidence of anything, and it has been clipped off
// both ends before), and every footnote has to name the snapshot the tables
// name.
func TestTheREADMEsFiguresAndTablesComeFromOneSnapshot(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`The snapshot-backed tables below use\s*\n?\s*\[` +
		"`" + `(docs/bench/compare-\d{4}-\d{2}-\d{2}\.json)` + "`" + `\]`).
		FindStringSubmatch(string(readme))
	if m == nil {
		t.Fatal("README.md's Performance section no longer names the snapshot " +
			"its tables come from in a form this gate can read. Reword it if " +
			"you like — and repoint this pattern in the same commit, because " +
			"without it nothing holds the tables and the figures together")
	}
	snapPath := m[1]
	snap, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatalf("README.md's tables cite %s and it is not in the tree: %v",
			snapPath, err)
	}
	head := snap
	if len(head) > 4096 {
		head = head[:4096]
	}
	field := func(name string) string {
		f := regexp.MustCompile(`"` + name + `":\s*"([^"]*)"`).FindSubmatch(head)
		if f == nil {
			t.Fatalf("%s has no %q field; the snapshot format changed under "+
				"this gate", snapPath, name)
		}
		return string(f[1])
	}
	// THE MACHINE IS THE FIRST GROUP THE FOOTNOTE REGEX CAPTURES AND IT WAS
	// NEVER COMPARED. `field` was called three times -- date, tier,
	// goVersion -- and f[2], f[3] and f[4] were checked below while f[1],
	// the machine, was captured and dropped. A re-render on a DIFFERENT BOX
	// is the most likely way the figures and the tables come apart, and it
	// was the one case that passed: `omarchy` -> `otherbox` in a footnote
	// left this gate at RC=0 while the three other edits each made it RC=1.
	// docs/verification.md and docs/wrong.md both said the pairing "requires
	// the machine, the Go version, the tier and the date to agree".
	wantMachine := field("machine")
	wantDate, wantTier, wantGo := field("date"), field("tier"), field("goVersion")

	figures, err := os.ReadDir("docs/figures")
	if err != nil {
		t.Fatal(err)
	}
	onDisk := map[string]bool{}
	foot := regexp.MustCompile(`([a-z0-9_.-]+), (go version go[0-9.]+ [a-z0-9/]+), tier ([a-z0-9]+), (\d{4}-\d{2}-\d{2})\)`)
	seen := 0
	for _, de := range figures {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".svg") {
			continue
		}
		svg, err := os.ReadFile("docs/figures/" + de.Name())
		if err != nil {
			t.Fatal(err)
		}
		f := foot.FindSubmatch(svg)
		if f == nil {
			t.Errorf("docs/figures/%s carries no footnote naming the machine, "+
				"the Go version, the tier and the date. An SVG travels on its "+
				"own the moment anyone links to it", de.Name())
			continue
		}
		seen++
		onDisk[de.Name()] = true
		if got := string(f[4]); got != wantDate {
			t.Errorf("docs/figures/%s was rendered from the %s snapshot and "+
				"README.md's tables come from %s (%s). The two halves of the "+
				"Performance section would be measurements from different days "+
				"compared against each other, with nothing on the page saying "+
				"so: re-derive the tables from the same snapshot, or say in the "+
				"README which half is from where",
				de.Name(), got, wantDate, snapPath)
		}
		if got := string(f[3]); got != wantTier {
			t.Errorf("docs/figures/%s says tier %s and %s says tier %s",
				de.Name(), got, snapPath, wantTier)
		}
		if got := string(f[2]); got != wantGo {
			t.Errorf("docs/figures/%s says %q and %s says %q; the figures and "+
				"the tables would be two Go versions compared against each other",
				de.Name(), got, snapPath, wantGo)
		}
		if got := string(f[1]); got != wantMachine {
			t.Errorf("docs/figures/%s was rendered on %s and %s was measured on "+
				"%s. Two machines is the widest difference of the four -- a "+
				"different core count, a different cache, a different tier -- and "+
				"the page would present them as one comparison",
				de.Name(), got, snapPath, wantMachine)
		}
	}

	// AND EVERY ONE OF THEM IS ON THE PAGE. A figure in docs/figures that the
	// README does not embed is a figure nobody looks at and nothing
	// re-renders, and an embed with no file behind it is a broken image in the
	// first thing anyone reads.
	embeds := map[string]bool{}
	for _, m := range regexp.MustCompile(`!\[[^\]]*\]\(docs/figures/([a-z0-9.-]+\.svg)\)`).
		FindAllStringSubmatch(string(readme), -1) {
		embeds[m[1]] = true
	}
	for name := range onDisk {
		if !embeds[name] {
			t.Errorf("docs/figures/%s is rendered and README.md does not embed "+
				"it; nothing on the page shows it and nothing says it is stale",
				name)
		}
	}
	for name := range embeds {
		if !onDisk[name] {
			t.Errorf("README.md embeds docs/figures/%s and there is no such "+
				"file; that is a broken image in the first thing anyone reads",
				name)
		}
	}
	const embedded = 10
	if seen != embedded || len(embeds) != embedded {
		t.Errorf("%d figures carry a snapshot footnote and README.md embeds "+
			"%d; there are %d", seen, len(embeds), embedded)
	}
	if !t.Failed() {
		t.Logf("%d figures and the tables both from %s (%s, %s, tier %s, %s)",
			seen, snapPath, wantMachine, wantGo, wantTier, wantDate)
	}
}

// THE NUMBERS PRINTED IN THE README'S TABLES ARE THE NUMBERS IN THE SNAPSHOT
// IT CITES.
//
// TestTheREADMEsFiguresAndTablesComeFromOneSnapshot holds the FIGURES to the
// cited snapshot and nothing held the TABLES to it. It compares each SVG's
// footnote with the snapshot the Performance section links, which is a check on
// the link and on the figures — so repointing that one link to a newer snapshot
// made it green with not one table cell edited. Measured: with an 08-22 render
// in docs/figures, leaving the link on compare-2026-08-08.json is RC=1 with 21
// messages; moving the link to compare-2026-08-22.json and touching nothing
// else is RC=0, while README.md still printed `canada, 2.25 MB | 1,136 µs`
// against a snapshot measuring that row at 1,080,050 ns = 1,080 µs, 4.9% out.
// The README paragraph claiming "a re-render from a newer run is red until the
// tables are re-derived from that same run" was describing this gate, not that
// one.
//
// Nothing else covered it. `make bench-check` compares a fresh run to
// testdata/bench/*.txt, which is the root module's own regression baseline and
// has no README in it.
//
// THE ORACLE IS THE SNAPSHOT JSON. Nothing here goes through tools/benchchart:
// not classify, not buildRows, not a rendered figure. The pin below is a
// hand-written mapping from a README cell to a BENCHMARK NAME, and the value
// comes out of docs/bench/compare-*.json by that name. A mapper bug cannot
// move both sides.
//
// The comparison is exact re-derivation, not a tolerance: the snapshot value is
// converted into the unit the cell prints and rounded to the number of decimals
// the cell prints, and it has to come out equal. A cell printed to three
// significant figures is checked to three significant figures.
type readmeTable struct {
	// header is the table's header row, verbatim, and must appear exactly once
	// in README.md. It is how a row label like "twitter" — which nine tables
	// have — is scoped to one table.
	header string
	// unit is what a cell means when it prints no unit of its own: "ns", "µs",
	// "ms" or "MB/s". Cells that carry their own unit override it, which is
	// what the Unmarshal-into-struct table needs (twitter in µs, canada in ms).
	// It also decides which snapshot field a MULTIPLIER divides: an "MB/s"
	// table's ratios are MB/s over MB/s, everything else is ns over ns.
	unit string
	// rows is the row label -> the benchmark behind each data column, in
	// column order. An empty string is a column this gate does not derive
	// directly: a multiplier (see mult), a range, or a number measured
	// somewhere the snapshot does not reach. EVERY row of the table has to be
	// listed, so that a row added to the README is red here rather than unheld.
	rows map[string][]string
	// mult is the row label -> the multipliers printed anywhere in that row,
	// in reading order. "1.21×", "4.6–15.2×" (two of them in one cell) and
	// "gjson 1.09× — at the noise floor" are all multipliers; a cell can hold
	// none, one or two, and a row's list is the concatenation across its
	// columns. A row with no multiplier is absent from this map.
	//
	// WHY IT EXISTS. Every one of these is a NUMBER A READER TAKES OFF THE
	// PAGE, and until this round not one of them was derived from anything.
	// They are also the numbers that move furthest when the snapshot does,
	// because a ratio moves with both of its ends: on compare-2026-08-22.json
	// the query table's 4.3×, 6.6× and 6.8× are 3.62×, 5.65× and 5.70×, and
	// the Scan+Get row's 4.3× is 4.09×. All six are past the 8.3% floor and
	// none of them is in a cell the value pins can see.
	mult map[string][]derived
}

// derived is one printed multiplier: num ÷ den, in the snapshot field the
// table's unit selects, rounded to the decimals the cell prints.
type derived struct {
	num, den string
	// approx is a cell that writes "~N×". `gjson ~3,200×` is an
	// order-of-magnitude statement about a stop-at-first-match scanner against
	// a whole-document index, and rounding it to the printed digit would be a
	// precision the sentence does not claim. Checked to within approxTol.
	approx bool
}

// approxTol is what "~" buys a cell: 5%, which is under the smallest gap any
// of these cells is drawing a conclusion from and over the drift between two
// runs of the same pair.
const approxTol = 0.05

// readmeTablesWithNoSnapshotSource IS THE OTHER HALF OF THE CENSUS.
//
// A table absent from readmeSnapshotTables contributed 0 to both `pinned` and
// `checked`, so the `checked != pinned` backstop could not see it: ten of the
// twenty-two tables in README.md were outside the gate entirely, and setting
// six cells in them to 9.99 µs and 99999 µs left the root suite at RC=0 twice,
// still logging "167 README table cells re-derived".
//
// The census now comes from the DOCUMENT. Every markdown table in README.md is
// found by scanning it, and every one of them has to be in this list or in
// readmeSnapshotTables. These five are the ones with no snapshot behind them,
// and each carries the reason, because "not derivable" is a claim that goes
// stale too.
// disclosure is the sentence README.md itself carries above the table saying
// where its numbers come from. It has to be within readmeDisclosureLines of
// the header, verbatim. An exemption a reader cannot see is a hole with a
// comment on it: this is the half of the census that lives on the page.
var readmeTablesWithNoSnapshotSource = []struct{ header, why, disclosure string }{{
	header: "| bytes / allocations per op | this | goccy | sonic | encoding/json |",
	why: "the snapshot carries name, nsMin and mbps and no allocation " +
		"counters at all, so B/op and allocs/op have no source in it",
	disclosure: "(`-benchmem`, minimum of two)",
}, {
	header: "| `Marshal`, decoded, sorted keys | this | sonic | goccy | encoding/json |",
	why: "MEASURED SOMEWHERE ELSE, and the paragraph above it says so: " +
		"\"two passes of five, worse of the minima\", against the snapshot's " +
		"eight shuffled samples and the minimum. Not one of its twelve cells " +
		"is any row of any committed snapshot — 237/829/1824/2217 µs on " +
		"twitter against BenchmarkMarshalDecoded/twitter/sorted/* at " +
		"255.8/790.3/1712.0/2169.7 on 08-08 and 241.9/799.0/1711.0/2122.3 on " +
		"08-07. A sign-off named this table as snapshot-derivable; it is not, " +
		"and pinning it to those benchmarks would have been twelve wrong pins",
	disclosure: "two passes of five, worse of the minima",
}, {
	header:     "| input | `gjson.Get` returns | valid JSON |",
	why:        "no numbers in it: three malformed inputs and what gjson.Get returns for them",
	disclosure: "`gjson.Get` is not the same",
}, {
	header: "| 1 GB, one piece | `Scan` | `Valid` | `Parse` | `encoding/json.Valid` |",
	why: "a 1 GB single-document run, which is not in the bench harness and " +
		"not in any snapshot; the section says it is a separate measurement",
	disclosure: "Real documents repeated to size",
}, {
	header: "| 10 GB | decoded into | time | throughput | peak heap |",
	why: "a 10 GB streaming run with a peak-heap column, none of which the " +
		"snapshot format holds",
	disclosure: "better of two passes, worse of the two heap peaks",
}}

// readmeDisclosureLines is how far above its header a table's disclosure may
// sit: far enough for a two-line sentence and a blank line, close enough that
// a reader meets it before the table.
const readmeDisclosureLines = 12

var readmeSnapshotTables = []readmeTable{{
	header: "| one field on 1.17 MB | gjson | jsonparser | this |",
	unit:   "µs",
	rows: map[string][]string{
		"early, at the front": {"BenchmarkAccessShape/early/gjson", "BenchmarkAccessShape/early/jsonparser", "BenchmarkAccessShape/early/ours"},
		"late, at the back":   {"BenchmarkAccessShape/late/gjson", "BenchmarkAccessShape/late/jsonparser", "BenchmarkAccessShape/late/ours"},
		"every item's score":  {"BenchmarkAccessShape/many/gjson", "BenchmarkAccessShape/many/jsonparser", "BenchmarkAccessShape/many/ours"},
	},
}, {
	header: "| one field edit | this | sjson |",
	unit:   "MB/s",
	rows: map[string][]string{
		"shallow path": {"BenchmarkSetPathRow/shallow/ours", "BenchmarkSetPathRow/shallow/sjson"},
		"deep path":    {"BenchmarkSetPathRow/deep/ours", "BenchmarkSetPathRow/deep/sjson"},
	},
}, {
	header: "| | this | fastjson | minio | |",
	unit:   "µs",
	rows: map[string][]string{
		"twitter, 0.63 MB": {"BenchmarkCorpus/twitter/ours-Parse", "BenchmarkCorpus/twitter/fastjson", "BenchmarkCorpus/twitter/minio", ""},
		"citm, 1.73 MB":    {"BenchmarkCorpus/citm/ours-Parse", "BenchmarkCorpus/citm/fastjson", "BenchmarkCorpus/citm/minio", ""},
		"canada, 2.25 MB":  {"BenchmarkCorpus/canada/ours-Parse", "BenchmarkCorpus/canada/fastjson", "BenchmarkCorpus/canada/minio", ""},
	},
	// The last column is the NEAREST RIVAL over this library, so the
	// numerator is whichever of fastjson and minio the row is closer to.
	mult: map[string][]derived{
		"twitter, 0.63 MB": {{num: "BenchmarkCorpus/twitter/fastjson", den: "BenchmarkCorpus/twitter/ours-Parse"}},
		"citm, 1.73 MB":    {{num: "BenchmarkCorpus/citm/minio", den: "BenchmarkCorpus/citm/ours-Parse"}},
		"canada, 2.25 MB":  {{num: "BenchmarkCorpus/canada/fastjson", den: "BenchmarkCorpus/canada/ours-Parse"}},
	},
}, {
	header: "| | this | sonic | encoding/json | |",
	unit:   "µs",
	rows: map[string][]string{
		"twitter": {"BenchmarkShapeValid/twitter/ours", "BenchmarkShapeValid/twitter/sonic", "BenchmarkShapeValid/twitter/stdlib", ""},
		"citm":    {"BenchmarkShapeValid/citm/ours", "BenchmarkShapeValid/citm/sonic", "BenchmarkShapeValid/citm/stdlib", ""},
		"canada":  {"BenchmarkShapeValid/canada/ours", "BenchmarkShapeValid/canada/sonic", "BenchmarkShapeValid/canada/stdlib", ""},
	},
	mult: map[string][]derived{
		"twitter": {{num: "BenchmarkShapeValid/twitter/sonic", den: "BenchmarkShapeValid/twitter/ours"}},
		"citm":    {{num: "BenchmarkShapeValid/citm/sonic", den: "BenchmarkShapeValid/citm/ours"}},
		"canada":  {{num: "BenchmarkShapeValid/canada/sonic", den: "BenchmarkShapeValid/canada/ours"}},
	},
}, {
	header: "| `Unmarshal` → struct | this | goccy | sonic | encoding/json |",
	unit:   "µs",
	rows: map[string][]string{
		"twitter":          {"BenchmarkUnmarshalStruct/ours", "BenchmarkUnmarshalStruct/goccy", "BenchmarkUnmarshalStruct/sonic", "BenchmarkUnmarshalStruct/stdlib"},
		"canada":           {"BenchmarkUnmarshalCanadaStruct/ours", "BenchmarkUnmarshalCanadaStruct/goccy", "BenchmarkUnmarshalCanadaStruct/sonic", "BenchmarkUnmarshalCanadaStruct/stdlib"},
		"citm":             {"BenchmarkUnmarshalCitmStruct/ours", "BenchmarkUnmarshalCitmStruct/goccy", "BenchmarkUnmarshalCitmStruct/sonic", "BenchmarkUnmarshalCitmStruct/stdlib"},
		"2 MB `[]float64`": {"BenchmarkUnmarshalFloatSlice/ours", "BenchmarkUnmarshalFloatSlice/goccy", "BenchmarkUnmarshalFloatSlice/sonic", "BenchmarkUnmarshalFloatSlice/stdlib"},
	},
}, {
	header: "| ns/op, minimum of eight | ours | goccy | segmentio | sonic | jsoniter | stdlib |",
	unit:   "ns",
	rows: map[string][]string{
		"Unmarshal small (190 B)":   smlRow("BenchmarkSMLUnmarshal/small/"),
		"Unmarshal medium (2.2 KB)": smlRow("BenchmarkSMLUnmarshal/medium/"),
		"Unmarshal large (28 KB)":   smlRow("BenchmarkSMLUnmarshal/large/"),
		"Marshal small":             smlRow("BenchmarkSMLMarshal/small/"),
		"Marshal medium":            smlRow("BenchmarkSMLMarshal/medium/"),
		"Marshal large":             smlRow("BenchmarkSMLMarshal/large/"),
	},
}, {
	header: "| | this | sonic | goccy | encoding/json |",
	unit:   "µs",
	rows: map[string][]string{
		"`Marshal`, a struct":                         {"BenchmarkMarshalStruct/ours", "BenchmarkMarshalStruct/sonic-std", "BenchmarkMarshalStruct/goccy", "BenchmarkMarshalStruct/stdlib"},
		"`Marshal`, `map[string]struct`, 256 entries": {"BenchmarkMarshalMap/struct/n=256/ours", "BenchmarkMarshalMap/struct/n=256/sonic-std", "BenchmarkMarshalMap/struct/n=256/goccy", "BenchmarkMarshalMap/struct/n=256/stdlib"},
	},
}, {
	header: "| into `any`, MB/s | ours | sonic | goccy | stdlib |",
	unit:   "MB/s",
	rows: map[string][]string{
		"twitter":       anyRow("twitter"),
		"citm":          anyRow("citm"),
		"canada":        anyRow("canada"),
		"numbers":       anyRow("numbers"),
		"github_events": anyRow("github_events"),
		"apache_builds": anyRow("apache_builds"),
		"gsoc-2018":     anyRow("gsoc-2018"),
		"instruments":   anyRow("instruments"),
		"update-center": anyRow("update-center"),
		"mesh":          anyRow("mesh"),
		"mesh.pretty":   anyRow("mesh.pretty"),
		"marine_ik":     anyRow("marine_ik"),
	},
}, {
	header: "| | twitter | citm | canada | vs stdlib |",
	unit:   "MB/s",
	rows: map[string][]string{
		"`Valid`":   textRow("Valid"),
		"`Compact`": textRow("Compact"),
		"`Indent`":  textRow("Indent"),
	},
	// The last column is a RANGE, so it is two multipliers in one cell: the
	// corpus at the low end and the corpus at the high end, named. If the ends
	// change corpus the pin goes red, which is the prompt to re-read the
	// sentence rather than swap two digits.
	mult: map[string][]derived{
		"`Valid`":   {textVsStdlib("canada", "Valid"), textVsStdlib("twitter", "Valid")},
		"`Compact`": {textVsStdlib("twitter", "Compact"), textVsStdlib("citm", "Compact")},
		"`Indent`":  {textVsStdlib("canada", "Indent"), textVsStdlib("twitter", "Indent")},
	},
}, {
	header: "| MB/s aggregate, full machine | ours | goccy | sonic | encoding/json |",
	unit:   "MB/s",
	rows: map[string][]string{
		"full-machine parallel run": {"BenchmarkParallelTwitterStruct/ours", "BenchmarkParallelTwitterStruct/goccy", "BenchmarkParallelTwitterStruct/sonic", "BenchmarkParallelTwitterStruct/stdlib"},
	},
}, {
	header: "| first contact, ns | ours | encoding/json | goccy | sonic |",
	unit:   "ns",
	rows: map[string][]string{
		"Unmarshal, 5-field struct": {"BenchmarkColdStartUnmarshal/ours", "BenchmarkColdStartUnmarshal/stdlib", "BenchmarkColdStartUnmarshal/goccy", "BenchmarkColdStartUnmarshal/sonic"},
	},
}, {
	header: "| | this | goccy | sonic | encoding/json |",
	unit:   "ms",
	// THESE EIGHT MOVE WITH THE NEXT SNAPSHOT, and so does
	// readmeProseNumbers' "50,000 newline-delimited records, 4.07 MB" --
	// NINE PINS, TEN OCCURRENCES, because that one entry names its benchmark
	// twice. bench/stream_test.go now emits BenchmarkStreamDecode/decode/<lib>
	// and BenchmarkStreamEncode/encode/<lib>; docs/bench/compare-2026-08-08.json,
	// the snapshot cited today, still holds the old spelling, so these pins are
	// right until that link moves and wrong the moment it does. Rehearsed
	// against a renamed copy of 08-08: eight "the pin is dead" messages here,
	// one in the prose gate, and the coverage line reporting 188 of 196
	// (docs/wrong.md entry 91 §2).
	rows: map[string][]string{
		"`Decoder`": {"BenchmarkStreamDecode/ours", "BenchmarkStreamDecode/goccy", "BenchmarkStreamDecode/sonic", "BenchmarkStreamDecode/stdlib"},
		"`Encoder`": {"BenchmarkStreamEncode/ours", "BenchmarkStreamEncode/goccy", "BenchmarkStreamEncode/sonic", "BenchmarkStreamEncode/stdlib"},
	},
}, {
	header: "| | this (`Parse`) | fastjson | `encoding/json.Valid` |",
	unit:   "ns",
	rows: map[string][]string{
		"64 B":  smallRow("tiny-64B"),
		"200 B": smallRow("small-200B"),
		"2 KB":  smallRow("config-2KB"),
		"20 KB": smallRow("list-20KB"),
	},
}, {
	// The field-get table. Its first row is the EQUIVALENT-WORK row and the
	// other four are the field-get rows, which is what the paragraph under it
	// says; a sign-off read them as BenchmarkReadme/n=10000/*, which measures
	// the same document under a different operation and gives 0.802 ms and
	// 1.307 ms where the page prints 0.805 and 1.345.
	header: "| | 10,000 items | |",
	unit:   "ms",
	rows: map[string][]string{
		"**this — `Parse`+`Get`**":                                  {"BenchmarkEquivalentWork/validating/ours-Parse+Get", ""},
		"[valyala/fastjson](https://github.com/valyala/fastjson)":   {"BenchmarkGetField/n=10000/fastjson", ""},
		"[minio/simdjson-go](https://github.com/minio/simdjson-go)": {"BenchmarkGetField/n=10000/minio", ""},
		"[bytedance/sonic](https://github.com/bytedance/sonic)":     {"BenchmarkGetField/n=10000/sonic", ""},
		"[goccy/go-json](https://github.com/goccy/go-json)":         {"BenchmarkGetField/n=10000/goccy", ""},
	},
	mult: map[string][]derived{
		"[valyala/fastjson](https://github.com/valyala/fastjson)":   {{num: "BenchmarkGetField/n=10000/fastjson", den: "BenchmarkEquivalentWork/validating/ours-Parse+Get"}},
		"[minio/simdjson-go](https://github.com/minio/simdjson-go)": {{num: "BenchmarkGetField/n=10000/minio", den: "BenchmarkEquivalentWork/validating/ours-Parse+Get"}},
		"[bytedance/sonic](https://github.com/bytedance/sonic)":     {{num: "BenchmarkGetField/n=10000/sonic", den: "BenchmarkEquivalentWork/validating/ours-Parse+Get"}},
		"[goccy/go-json](https://github.com/goccy/go-json)":         {{num: "BenchmarkGetField/n=10000/goccy", den: "BenchmarkEquivalentWork/validating/ours-Parse+Get"}},
	},
}, {
	header: "| | gjson | this | |",
	unit:   "µs",
	rows: map[string][]string{
		"both validating — `gjson.Valid`+`Get` against `Parse`+`Get`": {"BenchmarkEquivalentWork/validating/gjson-Valid+Get", "BenchmarkEquivalentWork/validating/ours-Parse+Get", ""},
		"neither validating — `gjson.Get` against `Scan`+`Get`":       {"BenchmarkEquivalentWork/unvalidated/gjson-Get", "BenchmarkEquivalentWork/unvalidated/ours-Scan+Get", ""},
	},
	mult: map[string][]derived{
		"both validating — `gjson.Valid`+`Get` against `Parse`+`Get`": {{num: "BenchmarkEquivalentWork/validating/ours-Parse+Get", den: "BenchmarkEquivalentWork/validating/gjson-Valid+Get"}},
		"neither validating — `gjson.Get` against `Scan`+`Get`":       {{num: "BenchmarkEquivalentWork/unvalidated/ours-Scan+Get", den: "BenchmarkEquivalentWork/unvalidated/gjson-Get", approx: true}},
	},
}, {
	header: "| reading the whole document once | time | result |",
	unit:   "µs",
	rows: map[string][]string{
		"`gjson.Valid`+`Get`": {"BenchmarkEquivalentWork/validating/gjson-Valid+Get", ""},
		"**`Scan`+`Get`**":    {"BenchmarkEquivalentWork/unvalidated/ours-Scan+Get", ""},
		"`Parse`+`Get`":       {"BenchmarkEquivalentWork/validating/ours-Parse+Get", ""},
	},
	mult: map[string][]derived{
		"**`Scan`+`Get`**": {{num: "BenchmarkEquivalentWork/validating/gjson-Valid+Get", den: "BenchmarkEquivalentWork/unvalidated/ours-Scan+Get"}},
	},
}, {
	header: "| queries | gjson | this | |",
	unit:   "µs",
	rows: map[string][]string{
		"1":     {"BenchmarkRepeatedLookups/q=1/gjson", "BenchmarkRepeatedLookups/q=1/ours", ""},
		"10":    {"BenchmarkRepeatedLookups/q=10/gjson", "BenchmarkRepeatedLookups/q=10/ours", ""},
		"100":   {"BenchmarkRepeatedLookups/q=100/gjson", "BenchmarkRepeatedLookups/q=100/ours", ""},
		"1,000": {"BenchmarkRepeatedLookups/q=1000/gjson", "BenchmarkRepeatedLookups/q=1000/ours", ""},
	},
	mult: map[string][]derived{
		"1":     {{num: "BenchmarkRepeatedLookups/q=1/ours", den: "BenchmarkRepeatedLookups/q=1/gjson", approx: true}},
		"10":    {{num: "BenchmarkRepeatedLookups/q=10/gjson", den: "BenchmarkRepeatedLookups/q=10/ours"}},
		"100":   {{num: "BenchmarkRepeatedLookups/q=100/gjson", den: "BenchmarkRepeatedLookups/q=100/ours"}},
		"1,000": {{num: "BenchmarkRepeatedLookups/q=1000/gjson", den: "BenchmarkRepeatedLookups/q=1000/ours"}},
	},
}}

func textVsStdlib(shape, op string) derived {
	return derived{
		num: "BenchmarkTextOps/" + shape + "/" + op + "/ours",
		den: "BenchmarkTextOps/" + shape + "/" + op + "/stdlib",
	}
}

func smlRow(prefix string) []string {
	out := make([]string, 0, 6)
	for _, lib := range []string{"ours", "goccy", "segmentio", "sonic", "jsoniter", "stdlib"} {
		out = append(out, prefix+lib)
	}
	return out
}

func anyRow(shape string) []string {
	out := make([]string, 0, 4)
	for _, lib := range []string{"ours", "sonic", "goccy", "stdlib"} {
		out = append(out, "BenchmarkShapeDecodeMap/"+shape+"/"+lib)
	}
	return out
}

func textRow(op string) []string {
	out := make([]string, 0, 4)
	for _, shape := range []string{"twitter", "citm", "canada"} {
		out = append(out, "BenchmarkTextOps/"+shape+"/"+op+"/ours")
	}
	return append(out, "")
}

func smallRow(size string) []string {
	return []string{
		"BenchmarkSmall/" + size + "/ours-Parse",
		"BenchmarkSmall/" + size + "/fastjson",
		"BenchmarkSmall/" + size + "/stdlib-Valid",
	}
}

// readmeCellRe reads one table cell: a number, optionally with the unit
// written beside it. Bold markers, backticks and thousands separators are
// stripped before it runs.
var readmeCellRe = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*(µs|ms|ns|MB/s)?$`)

// readmeMultRe reads every multiplier printed in a row: "1.21×", both ends of
// "4.6–15.2×", the one buried in "gjson 1.09× — at the noise floor". Group 1
// is the "~" if the cell wrote one, group 2 the number or the range.
var readmeMultRe = regexp.MustCompile(`(~?)((?:[0-9][0-9,]*(?:\.[0-9]+)?–)?[0-9][0-9,]*(?:\.[0-9]+)?)×`)

// multToken is one printed multiplier. A range cell — "4.6–15.2×" — is TWO of
// them, low end first, because it is two claims about two different corpora
// and a gate that read only the number beside the × would leave the other one
// unheld.
type multToken struct {
	approx  bool
	printed string
}

func readmeMultipliers(cells []string) []multToken {
	var out []multToken
	for _, m := range readmeMultRe.FindAllStringSubmatch(strings.Join(cells, "|"), -1) {
		for _, n := range strings.Split(m[2], "–") {
			out = append(out, multToken{approx: m[1] == "~", printed: n})
		}
	}
	return out
}

// readmeSepRe is a markdown table's separator row, which is what makes the
// line above it a header. It is how the census finds a table in the DOCUMENT
// rather than in the map.
// TWO DIALECTS, BECAUSE MARKDOWN HAS TWO. The first alternative is the form
// every table on the page is written in — outer pipes, one column or more. The
// second is GFM's pipe table WITHOUT the outer pipes (`a | b` over `---|---`),
// which GitHub renders identically and which this regex used to walk straight
// past: a 23rd table added in that dialect left the census at RC=0.
var readmeSepRe = regexp.MustCompile(
	`^(\|(\s*:?-+:?\s*\|)+|\s*:?-+:?\s*(\|\s*:?-+:?\s*)+)$`)

// docTable is one table as README.md actually carries it.
type docTable struct {
	headerLine int      // 1-based line of the header row
	header     string   // the header row, verbatim
	rowLines   []int    // 1-based line of each data row
	rows       []string // each data row, verbatim
}

// mdFence tracks fenced code blocks while a scanner walks a markdown document.
//
// MARKDOWN HAS TWO FENCE CHARACTERS, ` AND ~, AND ONLY ONE WAS TRACKED. Both
// this census and readmeProseSpans toggled on "```" alone, so a `~~~` block --
// CommonMark's other fence, which GitHub renders identically -- was not a
// fence to either of them: a pipe table inside one counted as a real table,
// and the numbers inside one counted as prose. Inert on today's page, which
// has no `~~~` block, and the enumeration in docs/wrong.md entry 89 §9 claimed
// six dialects covered out of six while the format admits a seventh
// (entry 90 §6).
//
// A fence is closed only by the character that opened it, so a ``` line inside
// a ~~~ block is content and not a close. That is CommonMark, and tracking one
// byte is the whole of it.
type mdFence struct{ ch byte }

// step reports whether line -- already trimmed -- is a fence marker, and
// updates the state. A marker line is never content.
func (f *mdFence) step(trimmed string) bool {
	var ch byte
	switch {
	case strings.HasPrefix(trimmed, "```"):
		ch = '`'
	case strings.HasPrefix(trimmed, "~~~"):
		ch = '~'
	default:
		return false
	}
	if f.ch == 0 {
		f.ch = ch
		return true
	}
	if f.ch == ch {
		f.ch = 0
		return true
	}
	// The other fence character inside an open block: content, not a marker.
	return false
}

func (f *mdFence) inside() bool { return f.ch != 0 }

// readmeTablesInDocument finds every markdown table in README.md by scanning
// it. THE CENSUS COMES FROM THE DOCUMENT, NOT THE MAP: a gate whose scope is a
// hand-written list, and whose count comes from that same list, reports
// coverage of itself.
// THE HEADER WAS TESTED RAW AND THE ROWS TRIMMED, WHICH IS THREE DIALECTS OF
// HOLE IN ONE LINE. `strings.HasPrefix(lines[i], "|")` on the RAW header meant
// a table indented by a single space was not a table at all, while its rows —
// tested on the TRIMMED line — would have been read had the header been found.
// Fences were not tracked either, so a pipe table inside a ``` block counted as
// a real one: over-broad in one direction and blind in three others. Measured
// on a 23rd table added to README.md:
//
//	plain                        RC=1   found
//	inside <details>             RC=1   found
//	indented one space           RC=0   MISSED
//	GFM, no leading/trailing |   RC=0   MISSED
//	HTML <table>                 RC=0   MISSED (and unreadable; gated separately)
//	inside a ``` fence           RC=1   found, and it should not have been
//	inside a ~~~ fence           RC=1   found, and it should not have been --
//	                                    the SEVENTH dialect, and the round that
//	                                    enumerated six reported six of six
//	                                    (entry 90 §6). See mdFence below.
func readmeTablesInDocument(lines []string) []docTable {
	var out []docTable
	var fence mdFence
	for i := 0; i+1 < len(lines); i++ {
		if fence.step(strings.TrimSpace(lines[i])) {
			continue
		}
		if fence.inside() {
			continue
		}
		head := strings.TrimSpace(lines[i])
		if !strings.Contains(head, "|") || !readmeSepRe.MatchString(strings.TrimSpace(lines[i+1])) {
			continue
		}
		t := docTable{headerLine: i + 1, header: head}
		// A row is any following line that is not blank and carries a pipe —
		// the outer pipes are a dialect, not the definition.
		for j := i + 2; j < len(lines); j++ {
			r := strings.TrimSpace(lines[j])
			if r == "" || !strings.Contains(r, "|") ||
				strings.HasPrefix(r, "```") || strings.HasPrefix(r, "~~~") {
				break
			}
			t.rowLines = append(t.rowLines, j+1)
			t.rows = append(t.rows, lines[j])
		}
		out = append(out, t)
		i += 1 + len(t.rowLines)
	}
	return out
}

// readmeCells splits one table row into its label and its data cells, with the
// bold markers, backticks and thousands separators taken off the data.
func readmeCells(row string) (label string, cells []string) {
	f := strings.Split(strings.Trim(strings.TrimSpace(row), "|"), "|")
	label = strings.TrimSpace(f[0])
	for _, c := range f[1:] {
		cells = append(cells, strings.TrimSpace(c))
	}
	return label, cells
}

func readmeCellNumber(cell string) string {
	c := strings.ReplaceAll(cell, "**", "")
	c = strings.ReplaceAll(c, "`", "")
	return strings.TrimSpace(strings.ReplaceAll(c, ",", ""))
}

// citedSnapshot is the snapshot README.md's Performance section links, with
// its two value maps. Every gate below reads it and nothing else.
func citedSnapshot(t *testing.T, readme []byte) (path string, blob []byte, ns, mbps map[string]float64) {
	t.Helper()
	m := regexp.MustCompile(`The snapshot-backed tables below use\s*\n?\s*\[` +
		"`" + `(docs/bench/compare-\d{4}-\d{2}-\d{2}\.json)` + "`" + `\]`).
		FindStringSubmatch(string(readme))
	if m == nil {
		t.Fatal("README.md's Performance section no longer names the snapshot " +
			"its tables come from in a form this gate can read; repoint this " +
			"pattern in the same commit that rewords it")
	}
	path = m[1]
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("README.md's tables cite %s and it is not in the tree: %v", path, err)
	}
	var snap struct {
		Benches []struct {
			Name  string  `json:"name"`
			NsMin float64 `json:"nsMin"`
			Mbps  float64 `json:"mbps"`
		} `json:"benches"`
	}
	if err := json.Unmarshal(blob, &snap); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if len(snap.Benches) == 0 {
		t.Fatalf("%s holds no benches; the snapshot format changed under this gate", path)
	}
	ns, mbps = map[string]float64{}, map[string]float64{}
	for _, b := range snap.Benches {
		ns[b.Name] = b.NsMin
		mbps[b.Name] = b.Mbps
	}
	return path, blob, ns, mbps
}

// snapshotValue is one benchmark in the unit a cell prints. ok is false when
// the pin is dead or the row set no bytes, and why says which.
func snapshotValue(name, unit string, ns, mbps map[string]float64) (v float64, ok bool, why string) {
	if unit == "MB/s" {
		x, found := mbps[name]
		if !found {
			return 0, false, "the snapshot has no such row; the pin is dead"
		}
		if x == 0 {
			return 0, false, "that row sets no bytes, so the snapshot has no MB/s for it"
		}
		return x, true, ""
	}
	x, found := ns[name]
	if !found {
		return 0, false, "the snapshot has no such row; the pin is dead"
	}
	switch unit {
	case "ns":
		return x, true, ""
	case "µs":
		return x / 1e3, true, ""
	case "ms":
		return x / 1e6, true, ""
	}
	return 0, false, "not a unit this gate converts"
}

// roundTo rounds v to n decimals the way the cell prints it.
func roundTo(v float64, n int) float64 {
	r, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', n, 64), 64)
	if err != nil {
		return v
	}
	return r
}

func decimalsOf(printed string) int {
	if dot := strings.IndexByte(printed, '.'); dot >= 0 {
		return len(printed) - dot - 1
	}
	return 0
}

func TestEveryREADMETableNumberIsInTheCitedSnapshot(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	snapPath, blob, ns, mbps := citedSnapshot(t, readme)
	lines := strings.Split(string(readme), "\n")
	doc := readmeTablesInDocument(lines)

	pinned, checked, mults := 0, 0, 0
	for _, tbl := range readmeSnapshotTables {
		for _, cols := range tbl.rows {
			for _, b := range cols {
				if b != "" {
					pinned++
				}
			}
		}
		var at *docTable
		for i := range doc {
			if doc[i].header != tbl.header {
				continue
			}
			if at != nil {
				t.Errorf("README.md carries the header %q at line %d and line %d; "+
					"this gate scopes a row label to one table by its header and "+
					"cannot tell the two apart", tbl.header, at.headerLine, doc[i].headerLine)
				at = nil
				break
			}
			at = &doc[i]
		}
		if at == nil {
			t.Errorf("README.md no longer carries the table headed %q, or carries "+
				"it twice. Its cells were being checked against %s; reword the "+
				"header and repoint this pin in the same commit, or the numbers "+
				"under it are prose again", tbl.header, snapPath)
			continue
		}
		seen := map[string]bool{}
		for ri, row := range at.rows {
			ln := at.rowLines[ri]
			label, cells := readmeCells(row)
			cols, ok := tbl.rows[label]
			if !ok {
				t.Errorf("README.md line %d is a row of the %q table labelled %q "+
					"and nothing pins where its numbers come from. A row added to "+
					"a snapshot-backed table is a row nothing re-derives",
					ln, tbl.header, label)
				continue
			}
			seen[label] = true
			for j, benchName := range cols {
				if benchName == "" {
					continue
				}
				if j >= len(cells) {
					t.Errorf("README.md line %d (%q) has %d data columns and the "+
						"pin names a benchmark for column %d", ln, label, len(cells), j+1)
					continue
				}
				cell := readmeCellNumber(cells[j])
				cm := readmeCellRe.FindStringSubmatch(cell)
				if cm == nil {
					t.Errorf("README.md line %d (%q) column %d reads %q and this "+
						"gate reads a number out of it, because %s holds one for "+
						"that cell", ln, label, j+1, cell, benchName)
					continue
				}
				unit := cm[2]
				if unit == "" {
					unit = tbl.unit
				}
				want, ok, why := snapshotValue(benchName, unit, ns, mbps)
				if !ok {
					t.Errorf("%q (README line %d, column %d) is pinned to %s and %s",
						label, ln, j+1, benchName, why)
					continue
				}
				dec := decimalsOf(cm[1])
				printed, err := strconv.ParseFloat(cm[1], 64)
				if err != nil {
					t.Fatal(err)
				}
				checked++
				if printed != roundTo(want, dec) {
					// The column index is in the message because re-deriving a
					// table is the work this gate creates, and a row can print
					// the same number twice: line, column, and the value to put
					// there is everything the edit needs.
					t.Errorf("README.md line %d column %d prints %s %s for %q in "+
						"the %q table. %s measures %s at %s, which is %s %s at "+
						"the same precision — the table and the snapshot the "+
						"page links are two different measurements",
						ln, j+1, cm[1], unit, label, tbl.header,
						snapPath, benchName,
						strconv.FormatFloat(want, 'g', -1, 64),
						strconv.FormatFloat(roundTo(want, dec), 'f', dec, 64), unit)
				}
			}

			// EVERY MULTIPLIER IN THE ROW, in reading order. A ratio moves with
			// both of its ends and is the number a reader quotes.
			got := readmeMultipliers(cells)
			want := tbl.mult[label]
			if len(got) != len(want) {
				t.Errorf("README.md line %d (%q, table %q) prints %d multiplier(s) "+
					"and the pin derives %d. Every N× on the page is a number a "+
					"reader takes off it", ln, label, tbl.header, len(got), len(want))
				continue
			}
			for k, g := range got {
				printed, err := strconv.ParseFloat(strings.ReplaceAll(g.printed, ",", ""), 64)
				if err != nil {
					t.Fatal(err)
				}
				d := want[k]
				num, okN, whyN := snapshotValue(d.num, tbl.unit, ns, mbps)
				den, okD, whyD := snapshotValue(d.den, tbl.unit, ns, mbps)
				if !okN || !okD {
					t.Errorf("the %s× on README.md line %d (%q) is pinned to %s ÷ "+
						"%s and %s%s", g.printed, ln, label, d.num, d.den, whyN, whyD)
					continue
				}
				mults++
				ratio := num / den
				if d.approx {
					if !g.approx {
						t.Errorf("README.md line %d (%q) prints %s× and the pin "+
							"marks it approximate; an exact multiplier must not "+
							"carry a ~ and an approximate one must", ln, label, g.printed)
					}
					if rel := math.Abs(ratio/printed - 1); rel > approxTol {
						t.Errorf("README.md line %d (%q) prints ~%s× and %s ÷ %s "+
							"is %s in %s — %.1f%% out, past the %.0f%% a ~ buys",
							ln, label, g.printed, d.num, d.den,
							strconv.FormatFloat(ratio, 'g', 4, 64), snapPath,
							rel*100, approxTol*100)
					}
					continue
				}
				if g.approx {
					t.Errorf("README.md line %d (%q) prints ~%s× and the pin "+
						"derives it exactly", ln, label, g.printed)
				}
				dec := decimalsOf(g.printed)
				if printed != roundTo(ratio, dec) {
					t.Errorf("README.md line %d (%q, table %q) prints %s× and %s "+
						"÷ %s is %s in %s, which is %s× at the same precision. A "+
						"ratio moves with both of its ends",
						ln, label, tbl.header, g.printed, d.num, d.den,
						strconv.FormatFloat(ratio, 'g', -1, 64), snapPath,
						strconv.FormatFloat(roundTo(ratio, dec), 'f', dec, 64))
				}
			}
		}
		for label := range tbl.rows {
			if !seen[label] {
				t.Errorf("the %q table pins a row %q and README.md's table has no "+
					"such row; the pin is dead", tbl.header, label)
			}
		}
		for label := range tbl.mult {
			if !seen[label] {
				t.Errorf("the %q table pins multipliers for a row %q and "+
					"README.md's table has no such row", tbl.header, label)
			}
		}
	}

	// A GO VERSION STATED IN PROSE IS A NUMBER LIKE ANY OTHER. The Performance
	// section says which Go the snapshot was measured on, and that sentence
	// becomes false the moment the link moves to a snapshot measured on
	// another one. Nothing read it.
	if gm := regexp.MustCompile(`The snapshot records Go ([0-9][0-9.]*)`).
		FindStringSubmatch(string(readme)); gm != nil {
		gv := regexp.MustCompile(`"goVersion":\s*"go version go([0-9.]+)`).FindSubmatch(blob)
		if gv == nil {
			t.Fatalf("%s has no goVersion this gate can read", snapPath)
		}
		if got := string(gv[1]); got != gm[1] {
			t.Errorf("README.md says the snapshot records Go %s and %s records "+
				"Go %s. Delete the sentence or correct it in the commit that "+
				"moves the link", gm[1], snapPath, got)
		}
	}

	// A PROSE SENTENCE NAMING THE SNAPSHOT IS A CITATION LIKE THE LINK IS.
	// "These are ... rows in the 2026-08-08 snapshot" sat under the field-get
	// table, named nowhere in any commit recipe, and would have been left
	// pointing at the old run by every step that moved the link.
	sd := regexp.MustCompile(`docs/bench/compare-(\d{4}-\d{2}-\d{2})\.json`).
		FindStringSubmatch(snapPath)
	for _, pm := range regexp.MustCompile(`the (\d{4}-\d{2}-\d{2}) snapshot`).
		FindAllStringSubmatch(string(readme), -1) {
		if pm[1] != sd[1] {
			t.Errorf("README.md says %q in prose and the Performance section "+
				"links %s. A date written out in a sentence is a citation the "+
				"same as the link is", pm[0], snapPath)
		}
	}

	// THE COUNT ON THE PAGE IS THE COUNT THIS GATE REACHED. README.md tells
	// the reader how many cells the second gate re-derives, and that sentence
	// said 167 while 77 more numbers sat in tables the map had never heard of.
	if cm := regexp.MustCompile(`re-derives (?:each of )?([0-9,]+) cells and ([0-9,]+) multipliers`).
		FindStringSubmatch(string(readme)); cm == nil {
		t.Error("README.md's figure block no longer states how many cells and " +
			"multipliers the table gate re-derives, in a form this gate can " +
			"read. A count on the front page is a claim about coverage")
	} else {
		wc, _ := strconv.Atoi(strings.ReplaceAll(cm[1], ",", ""))
		wm, _ := strconv.Atoi(strings.ReplaceAll(cm[2], ",", ""))
		if wc != checked || wm != mults {
			t.Errorf("README.md says this gate re-derives %s cells and %s "+
				"multipliers; it reached %d and %d. A count quoted on the page "+
				"and taken from the pin list is a gate reporting coverage of "+
				"itself", cm[1], cm[2], checked, mults)
		}
	}

	if checked != pinned || checked == 0 {
		t.Fatalf("%d README cells were compared against %s and %d are pinned; "+
			"this gate must check every one of them", checked, snapPath, pinned)
	}
	if !t.Failed() {
		t.Logf("%d README table cells and %d multipliers re-derived from %s",
			checked, mults, snapPath)
	}
}

// THE CENSUS COMES FROM THE DOCUMENT.
//
// TestEveryREADMETableNumberIsInTheCitedSnapshot ends with
// `checked != pinned`, and both sides of that comparison are counted out of
// readmeSnapshotTables. A table absent from the map contributes 0 to each, so
// the backstop is satisfied by a map covering nothing at all. It was covering
// twelve of the twenty-two tables in README.md: six cells set to nonsense in
// the other ten — `| early, at the front | 9.99 µs | 9.99 µs | 99999 µs |`,
// `| twitter | **99999 µs** |`, `**99.999 ms**` and three more — left the root
// suite at RC=0 twice, still logging "167 README table cells re-derived".
//
// A gate that says "167 cells checked" while 77 more exist is the same defect
// as one that says "26 pages compared" while 1,140 were skipped. So this gate
// counts the tables and the cells in README.md ITSELF and requires that every
// one of them is accounted for: mapped and derived, or named in
// readmeTablesWithNoSnapshotSource with the reason it cannot be.
//
// Inside a mapped table every cell is accounted for too. A cell is a NUMBER
// (pinned to a benchmark), a MULTIPLIER (pinned to a quotient), or PROSE with
// no digits in it. A fourth kind — a number in a mapped table that no pin
// reaches — is what this test exists to make impossible.
func TestEveryREADMETableAndCellIsAccountedFor(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(readme), "\n")
	doc := readmeTablesInDocument(lines)
	if len(doc) == 0 {
		t.Fatal("no tables were found in README.md; this gate passed over nothing")
	}
	// THE ONE DIALECT THE SCANNER CANNOT BE TAUGHT. A markdown table is rows of
	// cells this census can read; an HTML <table> is not, and a table of
	// numbers written that way would carry every value on the page past every
	// pin in this file with nothing to say so. It is refused rather than
	// silently skipped.
	if n := strings.Count(strings.ToLower(string(readme)), "<table"); n > 0 {
		t.Errorf("README.md holds %d HTML <table> element(s). This census reads "+
			"markdown tables — a header row over a separator row — and cannot "+
			"read cells out of HTML, so a table written that way is a table of "+
			"numbers no gate checks. Write it as markdown", n)
	}

	mapped := map[string]*readmeTable{}
	for i, tbl := range readmeSnapshotTables {
		if _, dup := mapped[tbl.header]; dup {
			t.Errorf("readmeSnapshotTables pins the header %q twice", tbl.header)
		}
		mapped[tbl.header] = &readmeSnapshotTables[i]
	}
	exempt := map[string]string{}
	for _, e := range readmeTablesWithNoSnapshotSource {
		if _, dup := exempt[e.header]; dup {
			t.Errorf("readmeTablesWithNoSnapshotSource names %q twice", e.header)
		}
		if strings.TrimSpace(e.why) == "" || strings.TrimSpace(e.disclosure) == "" {
			t.Errorf("%q is exempt from the snapshot pins with no reason or no "+
				"disclosure written down", e.header)
		}
		exempt[e.header] = e.disclosure
		if _, both := mapped[e.header]; both {
			t.Errorf("%q is both pinned and exempt", e.header)
		}
	}

	nMapped, nExempt, cells, pinnedCells, multCells := 0, 0, 0, 0, 0
	for _, dt := range doc {
		tbl, isMapped := mapped[dt.header]
		_, isExempt := exempt[dt.header]
		switch {
		case isMapped:
			nMapped++
		case isExempt:
			nExempt++
			// The disclosure has to be ON THE PAGE, above the table.
			from := dt.headerLine - 1 - readmeDisclosureLines
			if from < 0 {
				from = 0
			}
			// Newlines collapse to spaces so that reflowing the paragraph
			// does not fail a gate about what the paragraph SAYS.
			above := strings.Join(strings.Fields(
				strings.Join(lines[from:dt.headerLine-1], " ")), " ")
			if want := exempt[dt.header]; !strings.Contains(above, want) {
				t.Errorf("the table headed %q at README.md line %d is exempt "+
					"from the snapshot pins and the %d lines above it do not "+
					"say so: no %q. An exemption a reader cannot see is a hole "+
					"with a comment on it", dt.header, dt.headerLine,
					readmeDisclosureLines, want)
			}
			continue
		default:
			t.Errorf("README.md line %d carries a table headed %q and it is in "+
				"neither readmeSnapshotTables nor readmeTablesWithNoSnapshotSource. "+
				"Every table on the front page is derived from the cited "+
				"snapshot or says why it cannot be", dt.headerLine, dt.header)
			continue
		}
		for ri, row := range dt.rows {
			ln := dt.rowLines[ri]
			label, cs := readmeCells(row)
			cols := tbl.rows[label]
			for j, c := range cs {
				if strings.TrimSpace(c) == "" {
					continue
				}
				cells++
				num := readmeCellNumber(c)
				switch {
				case readmeCellRe.MatchString(num):
					if j < len(cols) && cols[j] != "" {
						pinnedCells++
						continue
					}
					t.Errorf("README.md line %d column %d of the %q table reads "+
						"%q — a number in a snapshot-backed table that no pin "+
						"reaches. It is prose with a decimal point in it",
						ln, j+1, dt.header, c)
				case readmeMultRe.MatchString(c):
					multCells++
				case strings.ContainsAny(c, "0123456789"):
					t.Errorf("README.md line %d column %d of the %q table reads "+
						"%q: it carries digits and this gate can derive neither "+
						"a value nor a multiplier out of it", ln, j+1, dt.header, c)
				}
			}
		}
	}

	if nMapped != len(readmeSnapshotTables) {
		t.Errorf("README.md carries %d of the %d tables readmeSnapshotTables "+
			"pins; a pin whose table is gone checks nothing",
			nMapped, len(readmeSnapshotTables))
	}
	if nExempt != len(readmeTablesWithNoSnapshotSource) {
		t.Errorf("README.md carries %d of the %d tables "+
			"readmeTablesWithNoSnapshotSource names",
			nExempt, len(readmeTablesWithNoSnapshotSource))
	}
	if nMapped+nExempt != len(doc) {
		t.Errorf("README.md holds %d tables; %d are pinned and %d are exempt",
			len(doc), nMapped, nExempt)
	}
	if !t.Failed() {
		t.Logf("README.md holds %d tables: %d snapshot-backed, %d with no snapshot "+
			"source. In the snapshot-backed ones, %d cells carry something: %d "+
			"numbers, %d multiplier cells, %d prose",
			len(doc), nMapped, nExempt, cells, pinnedCells, multCells,
			cells-pinnedCells-multCells)
	}
}

// A BOLD CELL IS A CLAIM THAT IT WON THE ROW.
//
// Thirty-seven bold markers sit on cells this gate derives — the count this
// test prints, and it was written as "thirty" while the gate said 37. On
// compare-2026-08-08.json every one of them is on its row's best value. On
// compare-2026-08-22.json two are not: `Marshal small` is ours at 113.3 ns
// against goccy's 107.7, and `Marshal large` is ours at 2,338 against goccy's
// 1,473 — 1.59x SLOWER and still carrying the row's only bold marker. Nothing
// read them, and the commit recipe that re-derives the cells says in as many
// words that the markers "have to be re-read by hand".
//
// One direction only, deliberately: a bold cell must be its row's best. The
// converse — every best must be bold — is not the convention the page uses
// (`into any, MB/s` leaves twitter's winning 555 unmarked), and a gate that
// demanded it would be demanding a style, not a fact.
//
// Bold on a MULTIPLIER cell is emphasis, not a winner marker, and is not read
// here: `**1.21×**` is the only number in its column.
func TestEveryBoldREADMECellIsItsRowsBest(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	snapPath, _, ns, mbps := citedSnapshot(t, readme)
	doc := readmeTablesInDocument(strings.Split(string(readme), "\n"))
	byHeader := map[string]*docTable{}
	for i := range doc {
		byHeader[doc[i].header] = &doc[i]
	}

	bold := 0
	for ti := range readmeSnapshotTables {
		tbl := &readmeSnapshotTables[ti]
		dt, ok := byHeader[tbl.header]
		if !ok {
			continue // the census gate says so, once
		}
		for ri, row := range dt.rows {
			ln := dt.rowLines[ri]
			label, cells := readmeCells(row)
			cols, ok := tbl.rows[label]
			if !ok {
				continue
			}
			// The row's best over the columns this gate can derive. Lower is
			// better for a time, higher for a rate.
			best, bestCol, have := 0.0, -1, false
			vals := make([]float64, len(cols))
			okCol := make([]bool, len(cols))
			for j, name := range cols {
				if name == "" || j >= len(cells) {
					continue
				}
				cm := readmeCellRe.FindStringSubmatch(readmeCellNumber(cells[j]))
				if cm == nil {
					continue
				}
				unit := cm[2]
				if unit == "" {
					unit = tbl.unit
				}
				// Compare in the SNAPSHOT's own unit, not the printed one: a
				// row that prints µs in one column and ms in another (the
				// Unmarshal-into-struct table does) would otherwise pick the
				// winner off two different scales.
				v, ok, _ := snapshotValue(name, map[bool]string{true: "MB/s", false: "ns"}[tbl.unit == "MB/s"], ns, mbps)
				if !ok {
					continue
				}
				vals[j], okCol[j] = v, true
				better := v < best
				if tbl.unit == "MB/s" {
					better = v > best
				}
				if !have || better {
					best, bestCol, have = v, j, true
				}
			}
			if !have {
				continue
			}
			for j := range cols {
				if j >= len(cells) || !okCol[j] || !strings.Contains(cells[j], "**") {
					continue
				}
				bold++
				if j == bestCol || vals[j] == best {
					continue
				}
				lead := best / vals[j]
				if tbl.unit == "MB/s" {
					lead = vals[j] / best
				}
				t.Errorf("README.md line %d column %d of the %q table is bold — "+
					"the row's winner marker — and %s is not the row's best in "+
					"%s: column %d (%s) is %.4g against this cell's %.4g, which "+
					"is %.3gx. A bold cell is a claim, and re-deriving the "+
					"numbers under it does not re-read it",
					ln, j+1, tbl.header, cols[j], snapPath, bestCol+1,
					cols[bestCol], best, vals[j], 1/lead)
			}
		}
	}
	if bold == 0 {
		t.Fatal("no bold cells were checked; this gate passed over nothing")
	}
	if !t.Failed() {
		t.Logf("%d bold cells checked against %s", bold, snapPath)
	}
}

// THE PREAMBLE'S README LINE NUMBERS ARE THE LINES THAT ARE THERE.
//
// `docs/wrong.md` opens by telling the reader that line numbers inside an
// ENTRY are historical and must not be re-pointed, and then gives the current
// ones for the figure block so there is somewhere to start. That list was six
// numbers and a claim, and all seven were wrong: every number was exactly
// eleven low, because the round that wrote the note had inserted eleven lines
// into README.md in the same commit, and the seventh said a README line number
// was kept current in `tools/benchchart/map.go`, which carries none.
//
// A note whose whole subject is that line numbers go stale, itself stale, is
// worse than no note: it is the one place a reader trusts. So the list is a
// format this reads — `README.md:N — "text"` — and the text has to be on that
// line. Both directions are covered by construction: a README edit above the
// block moves the lines and every row goes red, and a row naming a line whose
// text has moved goes red on the text.
//
// Only the PREAMBLE, which is everything above the first `## ` entry. The
// entries below it quote line numbers on purpose and are a record; re-pointing
// those is the thing the preamble tells you not to do.
func TestTheWrongMdPreambleFindsTheFigureBlock(t *testing.T) {
	wrong, err := os.ReadFile("docs/wrong.md")
	if err != nil {
		t.Fatal(err)
	}
	preamble := regexp.MustCompile(`(?m)^## `).Split(string(wrong), 2)[0]
	if strings.TrimSpace(preamble) == "" {
		t.Fatal("docs/wrong.md has no preamble before its first entry; this gate " +
			"is reading the wrong part of the file")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(readme), "\n")

	rows := regexp.MustCompile(`README\.md:(\d+) — "([^"]*)"`).
		FindAllStringSubmatch(preamble, -1)
	if len(rows) == 0 {
		t.Fatal(`docs/wrong.md's preamble no longer lists the figure block as ` +
			`README.md:N — "text" rows. Reword it if you like — and repoint this ` +
			`pattern in the same commit, because the numbers are unchecked prose ` +
			`the moment it stops matching, which is exactly how the last set got ` +
			`to be eleven off`)
	}
	for _, r := range rows {
		n, err := strconv.Atoi(r[1])
		if err != nil {
			t.Fatal(err)
		}
		if n < 1 || n > len(lines) {
			t.Errorf("docs/wrong.md's preamble names README.md:%d and README.md "+
				"has %d lines", n, len(lines))
			continue
		}
		if got := lines[n-1]; !strings.Contains(got, r[2]) {
			t.Errorf("docs/wrong.md's preamble says README.md:%d is %q and that "+
				"line reads %q. The preamble is the one place a reader is told "+
				"where the figure block is; a stale pointer there is worse than "+
				"none", n, r[2], got)
		}
	}

	// AND THE CLAIM BESIDE THEM. The note says no README line number is kept
	// current anywhere else in the tree. If one appears, the note is wrong
	// again in the other direction.
	if strings.Contains(preamble, "No README line number anywhere else in the tree") {
		var carriers []string
		ref := regexp.MustCompile(`README\.md:[0-9]`)
		err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				if info.Name() == ".git" || info.Name() == "testdata" || path == ".bench" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if ref.Match(b) {
				carriers = append(carriers, path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(carriers) > 0 {
			t.Errorf("docs/wrong.md's preamble says no README line number is kept "+
				"current outside it, and %v carry one. Either keep it current and "+
				"say where, or take the number out of the comment",
				carriers)
		}
	}
	// A SUMMARY LINE AFTER A FAILURE IS A NEGATIVE READ AS A POSITIVE. This
	// printed "7 README anchors in docs/wrong.md's preamble check out" after
	// seven t.Errorf's saying the opposite. A count is evidence that the gate
	// reached something, and it is only evidence when nothing failed.
	if !t.Failed() {
		t.Logf("%d README anchors in docs/wrong.md's preamble check out", len(rows))
	}
}

// A CLAIM IN A SENTENCE IS A NUMBER LIKE ANY OTHER, AND THE ONES UNDER THE
// TABLES WERE THE LAST UNDERIVED NUMBERS ON THE PAGE.
//
// The paragraph under the Small/Medium/Large table makes six MB/s claims, a
// percentage, a ns figure and two statements about who won a row. Not one of
// them was read by anything, and they do not move with the tables: re-deriving
// 196 cells from a newer snapshot leaves every sentence between them saying
// what the old run said.
//
// Two of them were already false against the snapshot the page links. Six more
// were 1-2% out — under the 8.3% floor, and still numbers taken off a
// different run than the table above them. And "Marshal large is level with
// goccy at 3.3%, ours in front" becomes, on compare-2026-08-22.json, ours at
// 2,338 ns against goccy's 1,473: 1.59x SLOWER, under a sentence that says
// ours is in front. That one is not a rounding difference.
//
// The pattern must match README.md EXACTLY ONCE, so a reworded sentence is red
// here rather than silently unchecked — the same failure mode the table
// headers have, for the same reason.
type proseClaim struct {
	what    string
	pattern string // one capture: the number the sentence states
	// want is the number the snapshot puts there. Exactly one of want and
	// wantBest is set.
	want func(ns, mbps map[string]float64) float64
	// wantBest is a claim with no number in it: the capture is the word the
	// sentence uses and the claim is that a benchmark beats another.
	wantBest func(ns, mbps map[string]float64) (ok bool, detail string)
}

// TWO ENTRIES WERE REMOVED FROM THIS LIST ON 2026-09-06, AND THE REASON IS NOT
// THAT THEY STOPPED WORKING.
//
// They read the README's `Marshal large` sentence: "level with goccy at 3.3%"
// and "ours in front". Both derived correctly from the pinned snapshot, which
// is exactly the problem -- the pinned snapshot, compare-2026-08-08.json, is
// the only one of the three committed under docs/bench/ where that row leads.
// The same benchmark reads 1263 there, 2338 in compare-2026-08-22.json and
// 1478 in compare-2026-08-23.json, putting us 1st, 5th and 4th of six. A gate
// that re-derives a claim from the one snapshot chosen to carry it is a gate on
// the arithmetic, not on the claim.
//
// The sentence was withdrawn, so the patterns had to go with it: this gate
// requires each pattern to match exactly once, and a pattern matching nothing
// fails. docs/archive/benchmark-snapshots.md holds the withdrawn sentences and
// the three-snapshot table. Restoring either entry means re-measuring first.
var readmeProseClaims = []proseClaim{{
	what:    "citm decoded into a struct: segmentio's MB/s",
	pattern: `segmentio's ([0-9,]+) MB/s now\s*\n?\s*trails`,
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalCitmStruct/segmentio"] },
}, {
	what:    "citm decoded into a struct: ours",
	pattern: `now\s*\n?\s*trails our ([0-9,]+)\)`,
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalCitmStruct/ours"] },
}, {
	what:    "how far behind goccy citm still is",
	pattern: `cut\s*\n?\s*from 41% to ([0-9]+)%`,
	want: func(ns, _ map[string]float64) float64 {
		return (ns["BenchmarkUnmarshalCitmStruct/ours"]/ns["BenchmarkUnmarshalCitmStruct/goccy"] - 1) * 100
	},
}, {
	what:    "jsoniter on canada",
	pattern: `([0-9]+) and [0-9]+ MB/s on canada`,
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalCanadaStruct/jsoniter"] },
}, {
	what:    "segmentio on canada",
	pattern: `[0-9]+ and ([0-9]+) MB/s on canada`,
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalCanadaStruct/segmentio"] },
}, {
	what:    "jsoniter on the float slice",
	pattern: "([0-9]+) and [0-9]+ on the `\\[\\]float64`",
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalFloatSlice/jsoniter"] },
}, {
	what:    "segmentio on the float slice",
	pattern: "[0-9]+ and ([0-9]+) on the `\\[\\]float64`",
	want:    func(_, mbps map[string]float64) float64 { return mbps["BenchmarkUnmarshalFloatSlice/segmentio"] },
}, {
	what:    "the small decode row after the rewrite",
	pattern: `garbage per call to ([0-9]+) ns`,
	want:    func(ns, _ map[string]float64) float64 { return ns["BenchmarkSMLUnmarshal/small/ours"] },
}, {
	what:    "Marshal small is the row's best",
	pattern: `Marshal small is the generated-encoder row\s*\n?\s*\(` + "`" + `tools/structgen` + "`" + `\), (now the row's best)`,
	wantBest: func(ns, _ map[string]float64) (bool, string) {
		return best6(ns, "BenchmarkSMLMarshal/small/")
	},
}, {
	what:    "the small decode row is past sonic",
	pattern: `to [0-9]+ ns and [0-9]+ B — (past sonic)`,
	wantBest: func(ns, _ map[string]float64) (bool, string) {
		o, s := ns["BenchmarkSMLUnmarshal/small/ours"], ns["BenchmarkSMLUnmarshal/small/sonic"]
		return o < s, fmt.Sprintf("ours %v ns, sonic %v ns", o, s)
	},
}}

// best6 says whether `ours` is the fastest of the six libraries the SML table
// runs, and names the winner when it is not.
func best6(ns map[string]float64, prefix string) (bool, string) {
	bestLib, bestVal := "", 0.0
	for _, lib := range []string{"ours", "goccy", "segmentio", "sonic", "jsoniter", "stdlib"} {
		v, ok := ns[prefix+lib]
		if !ok {
			return false, "the snapshot has no " + prefix + lib
		}
		if bestLib == "" || v < bestVal {
			bestLib, bestVal = lib, v
		}
	}
	return bestLib == "ours", fmt.Sprintf("the row's best is %s at %v ns", bestLib, bestVal)
}

func TestEveryProseClaimUnderTheTablesIsDerivable(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	snapPath, _, ns, mbps := citedSnapshot(t, readme)
	for _, c := range readmeProseClaims {
		re := regexp.MustCompile(c.pattern)
		m := re.FindAllStringSubmatch(string(readme), -1)
		if len(m) != 1 {
			t.Errorf("the sentence carrying %q matches README.md %d times; this "+
				"gate needs exactly one. Repoint the pattern in the commit that "+
				"rewords the sentence, or the claim in it is unread prose again",
				c.what, len(m))
			continue
		}
		got := m[0][1]
		if c.wantBest != nil {
			ok, detail := c.wantBest(ns, mbps)
			if !ok {
				t.Errorf("README.md says %q about %s and %s says otherwise: %s. "+
					"Re-deriving the numbers in a table does not re-read the "+
					"sentence under it", got, c.what, snapPath, detail)
			}
			continue
		}
		printed, err := strconv.ParseFloat(strings.ReplaceAll(got, ",", ""), 64)
		if err != nil {
			t.Errorf("%s: %q is not a number", c.what, got)
			continue
		}
		want := c.want(ns, mbps)
		if want == 0 {
			t.Errorf("%s: the pin behind it reads nothing out of %s", c.what, snapPath)
			continue
		}
		dec := decimalsOf(got)
		if printed != roundTo(want, dec) {
			t.Errorf("README.md states %s for %s and %s measures %s, which is %s "+
				"at the same precision. A number in a sentence does not move "+
				"when the table above it is re-derived", got, c.what, snapPath,
				strconv.FormatFloat(want, 'g', -1, 64),
				strconv.FormatFloat(roundTo(want, dec), 'f', dec, 64))
		}
	}
	if !t.Failed() {
		t.Logf("%d prose claims re-derived from %s", len(readmeProseClaims), snapPath)
	}
}

// THE PARAGRAPH ABOUT THE FIGURES IS A CLAIM ABOUT THE FILES IN docs/figures,
// AND IT GOES FALSE THE MOMENT THEY ARE RE-RENDERED.
//
// Five sentences sit directly above ten embedded figures and describe them:
// that they were drawn by a mapper "that has since been fixed", that all ten
// change on a re-render, that they carry compare-2026-08-08.json in their
// footnote, that one of them "draws 9.6394x", that another "has a decode over
// an encode at 2.33x", and that "until it lands, the figures below are the old
// mapper's output and the numbers in the tables above are the ones to read".
//
// Every one of them is true today and false the moment step 2 of the commit
// recipe runs. An eight-step commit was rehearsed with all three modules at
// RC=0 and the front page reading all five, directly above ten freshly
// re-rendered figures. Nothing could see it: the figures/tables gate compares
// FOOTNOTES, and a re-render leaves the prose alone.
//
// THE DISCRIMINATOR IS IN THE FILE. The old mapper had no entry for
// buger/jsonparser and did not separate sonic's configurations, so everything
// it could not name went into one x-axis category called `other`:
// marshal-ratio.svg's x axis today reads this, goccy, jsoniter, OTHER,
// segmentio, sonic, stdlib. The fixed mapper never draws that category — it
// draws `jsonparser`, `sonic-std` and `sonic-default-NOT-comparable` by name.
// So a committed figure carrying an `other` tick label IS the old mapper's
// output, read off the file rather than remembered.
//
// (Entry 87 §4 offered `coldstart` on unmarshal-throughput.svg as the same
// kind of marker. It is not: `grep -c coldstart docs/figures/*.svg` is 0 on
// all ten. That mapper state was measured in a temp directory and never
// shipped, so no committed figure has ever carried the swatch.)
var readmeFigureBlockClaims = []struct{ what, whileOld, onceRedrawn string }{{
	what:        "the opening sentence",
	whileOld:    "**The ten committed figures were drawn by a chart mapper that has since been fixed, and all ten change on a re-render.**",
	onceRedrawn: "**The ten figures below were re-rendered after the chart mapper was fixed; the account of what it was doing is kept because the numbers in it are what the OLD figures showed.**",
}, {
	what:        "which snapshot the figures carry",
	whileOld:    "the snapshot all ten carry in their footnote",
	onceRedrawn: "the snapshot the old figures were drawn from",
}, {
	what:        "the worked example under marshal-ratio.svg",
	whileOld:    "Like for like they are 3.4183x, 3.3492x and 2.7596x; the figure draws 9.6394x, 9.4447x and 7.7818x",
	onceRedrawn: "Like for like they were 3.4183x, 3.3492x and 2.7596x on the 08-08 snapshot the old figures were drawn from; the figure drew 9.6394x, 9.4447x and 7.7818x",
}, {
	what:        "the other two wrong denominators",
	whileOld:    "`streaming-ratio.svg` has a decode over an encode at 2.33x, and `unmarshal-ratio.svg` has a cold start over a warm one",
	onceRedrawn: "`streaming-ratio.svg` had a decode over an encode at 2.33x, and `unmarshal-ratio.svg` had a cold start over a warm one",
}, {
	what:        "which half of the page to read",
	whileOld:    "The re-render is owed and needs a quiet machine; until it lands, the figures below are the old mapper's output and the numbers in the tables above are the ones to read.",
	onceRedrawn: "The figures below are the fixed mapper's output, re-rendered from `docs/bench/compare-2026-08-22.json`, and the ten titles name the machine, the tier and the date they were measured on.",
}}

// squashSpace collapses every run of whitespace to one space, so a gate about
// what a paragraph SAYS is not a gate about where it wraps.
func squashSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestTheFigureBlockDescribesTheFiguresThatAreThere(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	page := squashSpace(string(readme))

	des, err := os.ReadDir("docs/figures")
	if err != nil {
		t.Fatal(err)
	}
	otherRe := regexp.MustCompile(`(?s)<text [^>]*>\s*other\s*</text>`)
	var old []string
	svgs := 0
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".svg") {
			continue
		}
		svgs++
		b, err := os.ReadFile("docs/figures/" + de.Name())
		if err != nil {
			t.Fatal(err)
		}
		if otherRe.Match(b) {
			old = append(old, de.Name())
		}
	}
	if svgs == 0 {
		t.Fatal("docs/figures holds no SVGs; this gate passed over nothing")
	}
	drawnByOldMapper := len(old) > 0

	for _, c := range readmeFigureBlockClaims {
		hasOld := strings.Contains(page, squashSpace(c.whileOld))
		hasNew := strings.Contains(page, squashSpace(c.onceRedrawn))
		switch {
		case drawnByOldMapper && !hasOld:
			t.Errorf("docs/figures still holds the old mapper's output (%s draws "+
				"an `other` x category) and README.md's %s no longer reads %q",
				strings.Join(old, ", "), c.what, c.whileOld)
		case drawnByOldMapper && hasNew:
			t.Errorf("README.md's %s already reads as though the figures had been "+
				"re-rendered, and %s still draws an `other` x category — the old "+
				"mapper's category. The prose is ahead of the files",
				c.what, strings.Join(old, ", "))
		case !drawnByOldMapper && hasOld:
			t.Errorf("the ten figures were re-rendered — not one of them draws an "+
				"`other` x category — and README.md's %s still says %q, directly "+
				"above them. Replace it with %q", c.what, c.whileOld, c.onceRedrawn)
		case !drawnByOldMapper && !hasNew:
			t.Errorf("the ten figures were re-rendered and README.md's %s does not "+
				"read %q", c.what, c.onceRedrawn)
		}
	}
	if !t.Failed() {
		// A count is evidence the gate reached something, and it is only
		// evidence when nothing failed. This one printed "README.md's five
		// figure-block claims are checked against that" directly above a
		// --- FAIL that said the opposite; see docs/wrong.md entry 89 §3.
		if drawnByOldMapper {
			t.Logf("%d of %d committed figures draw the old mapper's `other` x "+
				"category (%s); README.md's five figure-block claims are checked "+
				"against that", len(old), svgs, strings.Join(old, ", "))
		} else {
			t.Logf("no committed figure draws an `other` x category; README.md's " +
				"five figure-block claims are checked as re-rendered")
		}
	}
}

// A COUNT PRINTED AFTER A FAILURE IS A NEGATIVE READ AS A POSITIVE.
//
// `TestTheWrongMdPreambleFindsTheFigureBlock` once logged *"7 README anchors in
// docs/wrong.md's preamble check out"* directly above seven `t.Errorf`s saying
// the opposite. Fourteen summary logs were guarded with `if !t.Failed()` the
// round that found it — and the SAME round wrote two more unguarded, in its own
// newest gate (docs/wrong.md entry 89 §3). Guarding them one at a time does not
// work, because the list of them is written by whoever is looking.
//
// So the rule is derived instead of listed: a `t.Log`/`t.Logf` that is the LAST
// statement of a `Test…` function and prints a COUNT — a `%d` — is a claim
// about how much the gate reached, and it is only evidence when nothing failed.
// A trailing log with no count in it is a report of a value and is left alone;
// that is why `bench/invalid_test.go`'s `%q  same=%v` line and
// `bench/escdist_test.go`'s `%.2f` average are not failures here.
//
// Every `_test.go` in the repository, not only this package's: the two that
// escaped were in this file, and the fourteen were across four.
func TestEveryTrailingCountLogIsGuardedByTFailed(t *testing.T) {
	isLog := func(st ast.Stmt) (*ast.CallExpr, bool) {
		es, ok := st.(*ast.ExprStmt)
		if !ok {
			return nil, false
		}
		c, ok := es.X.(*ast.CallExpr)
		if !ok {
			return nil, false
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Logf" && sel.Sel.Name != "Log") {
			return nil, false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != "t" {
			return nil, false
		}
		return c, true
	}
	// The format string as written, concatenations included: a "%d" split
	// across a "+" is still a count.
	printsACount := func(c *ast.CallExpr) bool {
		if len(c.Args) == 0 {
			return false
		}
		var lit strings.Builder
		ast.Inspect(c.Args[0], func(n ast.Node) bool {
			if b, ok := n.(*ast.BasicLit); ok && b.Kind == token.STRING {
				lit.WriteString(b.Value)
			}
			return true
		})
		return strings.Contains(lit.String(), "%d")
	}
	guardedByFailed := func(cond ast.Expr) bool {
		u, ok := cond.(*ast.UnaryExpr)
		if !ok || u.Op != token.NOT {
			return false
		}
		c, ok := u.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := c.Fun.(*ast.SelectorExpr)
		return ok && sel.Sel.Name == "Failed"
	}

	var files, tests, trailing, guarded int
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		// Saved comparison worktrees and evidence are not active sources.
		if err == nil && d.IsDir() && p == ".bench" {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return err
		}
		files++
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, p, nil, 0)
		if perr != nil {
			t.Errorf("%s does not parse: %v", p, perr)
			return nil
		}
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil || len(fd.Body.List) == 0 ||
				!strings.HasPrefix(fd.Name.Name, "Test") {
				continue
			}
			tests++
			last := fd.Body.List[len(fd.Body.List)-1]
			// The bare form: the call itself is the last statement.
			if c, ok := isLog(last); ok {
				if printsACount(c) {
					trailing++
					t.Errorf("%s:%d: %s ends by printing a count that nothing "+
						"guards. A count says how much the gate reached, and "+
						"after a t.Errorf it prints directly above --- FAIL "+
						"saying the opposite. Wrap it in `if !t.Failed() {}`",
						p, fset.Position(last.Pos()).Line, fd.Name.Name)
				}
				continue
			}
			// The form that escaped last round: an if/else whose branches each
			// print one, with the condition about the SUBJECT and not about
			// whether the test failed.
			ifs, ok := last.(*ast.IfStmt)
			if !ok {
				continue
			}
			if guardedByFailed(ifs.Cond) {
				guarded++
				continue
			}
			ast.Inspect(ifs, func(n ast.Node) bool {
				st, ok := n.(ast.Stmt)
				if !ok {
					return true
				}
				c, ok := isLog(st)
				if !ok || !printsACount(c) {
					return true
				}
				trailing++
				t.Errorf("%s:%d: %s ends with an `if` that prints a count in a "+
					"branch, and the condition is about the subject rather than "+
					"about whether the test failed. Put the whole `if` inside "+
					"`if !t.Failed() {}`", p, fset.Position(st.Pos()).Line,
					fd.Name.Name)
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 || tests == 0 {
		t.Fatalf("walked %d test files and %d Test functions; the gate passed "+
			"over nothing", files, tests)
	}
	if !t.Failed() {
		t.Logf("%d Test functions in %d files; %d end in a guarded summary and "+
			"%d end in an unguarded count", tests, files, guarded, trailing)
	}
}

// EVERY NUMBER IN THE PROSE IS A NUMBER A READER QUOTES, AND THE CENSUS HAS TO
// COME FROM THE PAGE.
//
// The round above pinned 23 multipliers — every one of them INSIDE a table
// cell. Outside the cells and outside every fence, README.md prints 24 more
// `×` tokens and 59 numbers carrying a unit or a percent, and nothing read one
// of them. Two were provably derivable from the snapshot the page cites and
// move on a repoint:
//
//	`Scan` on the same three documents  50 / 194 / 331 µs   08-08: 50.372 / 194.030 / 330.667
//	the non-validating Scan+Get row     0.169 ms            08-08: 169,329 ns
//
// Under the full repoint the root suite emitted 205 messages and neither line
// was among them. A third was already stale against the CITED snapshot without
// any repoint at all: `Valid` is 2.5613× sonic on apache_builds and the page
// said 2.5×.
//
// So this is the census, and it is complete by construction rather than by
// inspection: the scanner reads the tokens out of README.md, and every one of
// them must fall inside a claim already pinned by readmeProseClaims or inside
// an entry here. An entry either DERIVES its number from the cited snapshot,
// in which case it is checked at the precision the page prints, or it says
// WHERE the number comes from instead — the same shape
// readmeTablesWithNoSnapshotSource has, for the same reason.
//
// An anchor must match README.md exactly once, so a reworded sentence is red
// here rather than silently unchecked; and an anchor that covers no token is
// an error too, because a census with dead entries is a census of itself.
type proseNumber struct {
	anchor  string // quoted from README.md; must appear exactly once
	printed string // the number as the page prints it, inside the anchor
	// Exactly one of want and why. want derives the number from the snapshot
	// the page cites; why says what it is instead.
	want func(ns, mbps map[string]float64) float64
	why  string
}

var readmeProseNumbers = []proseNumber{
	{
		anchor:  "the exact gates, the 8.3%",
		printed: "8.3",
		why:     "the code-layout noise floor, a repository constant recorded in docs/verification.md and used as a threshold, not a row of any run",
	},
	{
		anchor:  "a one-shot path in about 145 ns where",
		printed: "145",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkWidgetGet/gjson"]
		},
	},
	{
		anchor:  "`GetPath` costs 575 ns.",
		printed: "575",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkWidgetGet/ours"]
		},
	},
	{
		anchor:  "On the 1.17 MB generated document",
		printed: "1.17",
		why:     "the size of the generated access-shape document, a property of the fixture in bench/, not a measurement",
	},
	{
		anchor:  "that walk costs about 11% on a real document",
		printed: "11",
		why:     "the field-table walk against straight-line code, measured once for the generated-encoder note in register.go; no committed snapshot runs both halves of it",
	},
	{
		anchor:  "`Scan` on the same three documents is 50 / 194 / 331 µs.",
		printed: "50",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkCorpus/twitter/ours-Scan"] / 1000
		},
	},
	{
		anchor:  "`Scan` on the same three documents is 50 / 194 / 331 µs.",
		printed: "194",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkCorpus/citm/ours-Scan"] / 1000
		},
	},
	{
		anchor:  "`Scan` on the same three documents is 50 / 194 / 331 µs.",
		printed: "331",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkCorpus/canada/ours-Scan"] / 1000
		},
	},
	{
		anchor:  "goccy's citm speed lead costs 7.4×",
		printed: "7.4",
		why:     "a ratio of the bytes/allocations table, which is in readmeTablesWithNoSnapshotSource: the snapshot format carries name, nsMin and mbps and no allocation counters",
	},
	{
		anchor:  "the memory and 2.6× the allocations",
		printed: "2.6",
		why:     "the same allocation table, which the snapshot format cannot hold",
	},
	{
		anchor:  "every shape at 40–70% of sonic's bytes",
		printed: "70",
		why:     "the same allocation table; a range across twelve shapes of a column no snapshot carries",
	},
	{
		anchor:  "canada is level with sonic — 2.5% apart",
		printed: "2.5",
		want: func(ns, mbps map[string]float64) float64 {
			return (ns["BenchmarkUnmarshalCanadaStruct/sonic"]/ns["BenchmarkUnmarshalCanadaStruct/ours"] - 1) * 100
		},
	},
	{
		anchor:  "from 1,042 ns and 5.2 KB of",
		printed: "1,042",
		why:     "the BEFORE number of a rewrite, recorded in docs/wrong.md; a snapshot holds the current implementation and nothing it replaced",
	},
	{
		anchor:  "from 1,042 ns and 5.2 KB of",
		printed: "5.2",
		why:     "the same superseded measurement, and an allocation figure besides",
	},
	{
		anchor:  "4–5× slower on every corpus",
		printed: "5",
		why:     "a range about an implementation that was reverted, recorded in docs/wrong.md",
	},
	{
		anchor:  "Escaping costs 15.0 µs here on top of a 35.0 µs base; sonic's 27 µs covers",
		printed: "15.0",
		why:     "a decomposition of the sorted-keys marshal table, which is in readmeTablesWithNoSnapshotSource: two passes of five, worse of the minima, a different protocol from the snapshot's eight shuffled samples",
	},
	{
		anchor:  "Escaping costs 15.0 µs here on top of a 35.0 µs base; sonic's 27 µs covers",
		printed: "35.0",
		why:     "the same re-measurement",
	},
	{
		anchor:  "Escaping costs 15.0 µs here on top of a 35.0 µs base; sonic's 27 µs covers",
		printed: "27",
		why:     "the same re-measurement",
	},
	{
		anchor:  "sonic's two passes differed by 19% on the struct row",
		printed: "19",
		why:     "the spread between two passes of the same re-measurement; the snapshot records one minimum per row and no spread",
	},
	{
		anchor:  "here agreed within 1.6%, so that cell is a range.",
		printed: "1.6",
		why:     "the same spread",
	},
	{
		anchor:  "Bold marks a lead past the 8.3% noise floor",
		printed: "8.3",
		why:     "the noise floor again, as the threshold the bold markers are set by",
	},
	{
		anchor:  "leads on canada by 1.45×",
		printed: "1.45",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkShapeDecodeMap/canada/ours"] / mbps["BenchmarkShapeDecodeMap/canada/sonic"]
		},
	},
	{
		anchor:  "citm by 1.30×",
		printed: "1.30",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkShapeDecodeMap/citm/ours"] / mbps["BenchmarkShapeDecodeMap/citm/sonic"]
		},
	},
	{
		anchor:  "mesh.pretty by 1.21×",
		printed: "1.21",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkShapeDecodeMap/mesh.pretty/ours"] / mbps["BenchmarkShapeDecodeMap/mesh.pretty/sonic"]
		},
	},
	{
		anchor:  "marine_ik by 1.19×",
		printed: "1.19",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkShapeDecodeMap/marine_ik/ours"] / mbps["BenchmarkShapeDecodeMap/marine_ik/sonic"]
		},
	},
	{
		anchor:  "sonic leads gsoc-2018 by 1.09×.",
		printed: "1.09",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkShapeDecodeMap/gsoc-2018/sonic"] / mbps["BenchmarkShapeDecodeMap/gsoc-2018/ours"]
		},
	},
	{
		anchor:  "(2.1× on twitter",
		printed: "2.1",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkTextOps/twitter/Valid/ours"] / mbps["BenchmarkTextOps/twitter/Valid/sonic"]
		},
	},
	{
		anchor:  "2.6× on apache_builds",
		printed: "2.6",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkTextOps/apache_builds/Valid/ours"] / mbps["BenchmarkTextOps/apache_builds/Valid/sonic"]
		},
	},
	{
		anchor:  "1.9–2.2×\nacross the small-document shapes",
		printed: "2.2",
		why:     "a range over an unnamed set of shapes; the set is not written down, so the range cannot be derived from the snapshot without inventing it",
	},
	{
		anchor:  "3.3 MB of escape-heavy strings",
		printed: "3.3",
		why:     "the size of gsoc-2018.json, a property of the corpus",
	},
	{
		anchor:  "held (1.43×, the",
		printed: "1.43",
		why:     "the lead sonic held before the fused Valid pass landed; no committed snapshot holds the staged implementation it is a measurement of",
	},
	{
		anchor:  "answers it 32% faster",
		printed: "32",
		why:     "the same before/after pair, and the before half is not in any snapshot",
	},
	{
		anchor:  "canada's head is 94% digits, number punctuation, commas\nand brackets",
		printed: "94",
		why:     "numberDense's own reading of canada.json's first 2 KB over the set 0123456789.+-eE,[] -- 1,917 of 2,048 bytes. It is the probe's input, not a property of the whole document, and calling it \"94% number bytes\" is docs/wrong.md entry 90 \u00a76",
	},
	{
		anchor:  "first 2 KB",
		printed: "2",
		why:     "numberDense's window, a constant in valid.go",
	},
	{
		anchor:  "end to end the document is 90% number bytes",
		printed: "90",
		why:     "canada.json's own number-literal bytes, 2,027,678 of 2,251,051 over 111,126 literals, counted outside strings; a property of the corpus and in no snapshot",
	},
	{
		anchor:  "This is 1.28× goccy",
		printed: "1.28",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkParallelTwitterStruct/goccy"] / ns["BenchmarkParallelTwitterStruct/ours"]
		},
	},
	{
		anchor:  "2.02× sonic",
		printed: "2.02",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkParallelTwitterStruct/sonic"] / ns["BenchmarkParallelTwitterStruct/ours"]
		},
	},
	{
		anchor:  "11.3× stdlib.",
		printed: "11.3",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkParallelTwitterStruct/stdlib"] / ns["BenchmarkParallelTwitterStruct/ours"]
		},
	},
	{
		anchor:  "across cores past 8 MB",
		printed: "8",
		why:     "the parallel-decode threshold, a constant in the code",
	},
	{
		anchor:  "sonic's 268× is its JIT",
		printed: "268",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkColdStartUnmarshal/sonic"] / ns["BenchmarkColdStartUnmarshal/ours"]
		},
	},
	{
		anchor:  "50,000 newline-delimited records, 4.07 MB:",
		printed: "4.07",
		// DERIVED, not disclosed. Every streaming benchmark calls
		// b.SetBytes(len(data)), so the fixture's size is mbps x ns in the
		// snapshot and does not have to be taken on trust: the page said
		// 6.5 MB while bench/stream_test.go's ndjson(50000) built 4,070,372
		// bytes, and all eight streaming rows agree on 4.07 (docs/wrong.md
		// entry 90 §6).
		//
		// THE NINTH PIN ON A RENAMED BENCHMARK, and the only one in this list:
		// bench/stream_test.go now emits BenchmarkStreamDecode/decode/ours. It
		// is spelled twice on the line below -- nine pins, ten occurrences --
		// and the other eight are the `Decoder` and `Encoder` rows in
		// readmeTables. All ten move together, in the step that repoints the
		// snapshot link (docs/wrong.md entry 91 §2).
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkStreamDecode/ours"] * ns["BenchmarkStreamDecode/ours"] / 1e9
		},
	},
	{
		anchor:  "the same input is 9.5 MB in 150,183 allocations",
		printed: "9.5",
		why:     "an allocation total; the snapshot format carries no allocation counters",
	},
	{
		anchor:  "12.9 MB in 306,525.",
		printed: "12.9",
		why:     "the same allocation total for goccy",
	},
	{
		anchor:  "run 515 MB/s here",
		printed: "515",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkStreamShapes/tweet-2KB/ours"]
		},
	},
	{
		anchor:  "between 200 bytes and 2 KB",
		printed: "2",
		why:     "the crossover the small-input rows are described by, stated as a range in prose",
	},
	{
		anchor:  "10,000 items, 1.17 MB, one field read.",
		printed: "1.17",
		why:     "the size of the generated document, a property of the fixture",
	},
	{
		anchor:  "row on the same document takes 0.169 ms.",
		printed: "0.169",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkGetField/n=10000/ours"] / 1e6
		},
	},
	{
		anchor:  "From 8 MB up, `Scan` and `Parse`",
		printed: "8",
		why:     "the parallel threshold constant again",
	},
	{
		anchor:  "errors included. 64 MB of",
		printed: "64",
		why:     "the size of an at-scale input; the at-scale runs are not in the bench harness and no snapshot holds them",
	},
	{
		anchor:  "scans at 31.1 GB/s on 32 cores",
		printed: "31.1",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "At 64 MB: `Valid` 2.2 → 12.2 GB/s, `Parse` 1.8 → 11.5 GB/s",
		printed: "64",
		why:     "the at-scale input size",
	},
	{
		anchor:  "At 64 MB: `Valid` 2.2 → 12.2 GB/s, `Parse` 1.8 → 11.5 GB/s",
		printed: "12.2",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "At 64 MB: `Valid` 2.2 → 12.2 GB/s, `Parse` 1.8 → 11.5 GB/s",
		printed: "11.5",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "1.95 → 15.3 GB/s — each held identical",
		printed: "15.3",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "at 0.5 → 2.5 GB/s and",
		printed: "2.5",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "0.27 → 1.23 GB/s respectively on 60 MB documents.",
		printed: "1.23",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "0.27 → 1.23 GB/s respectively on 60 MB documents.",
		printed: "60",
		why:     "the at-scale input size",
	},
	{
		anchor:  "records of about 3.4 KB each",
		printed: "3.4",
		why:     "the average record size of the 10 GB fixture",
	},
	{
		anchor:  "an interface per field and is 8× slower",
		printed: "8",
		why:     "a ratio of the 10 GB table, which is in readmeTablesWithNoSnapshotSource",
	},
	{
		anchor:  "32 MB of tweets into structs runs at 15.3 GB/s",
		printed: "32",
		why:     "the at-scale input size",
	},
	{
		anchor:  "32 MB of tweets into structs runs at 15.3 GB/s",
		printed: "15.3",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "single-threaded — 7.9×, minimum of three",
		printed: "7.9",
		why:     "the same at-scale pair",
	},
	{
		anchor:  "`Scan` holds 12.3–12.5 GB/s on all",
		printed: "12.5",
		why:     "an at-scale range, not in the bench harness",
	},
	{
		anchor:  "the index is already 0.93×",
		printed: "0.93",
		why:     "arithmetic about the width of an index entry against the document, not a measurement",
	},
	{
		anchor:  "would take it past 1.4× and charge",
		printed: "1.4",
		why:     "the same arithmetic for int64 positions",
	},
	{
		anchor:  "1,974 MB/s on 64 MB of newline-delimited records.",
		printed: "1,974",
		why:     "an at-scale row, not in the bench harness",
	},
	{
		anchor:  "1,974 MB/s on 64 MB of newline-delimited records.",
		printed: "64",
		why:     "the at-scale input size",
	},
	{
		anchor:  "corpora; past 8 MB the",
		printed: "8",
		why:     "the parallel threshold constant again",
	},
	{
		anchor:  "libraries: 27.8 GB/s on the snapshot machine",
		printed: "27.8",
		want: func(ns, mbps map[string]float64) float64 {
			return mbps["BenchmarkParallelTwitterStruct/ours"] / 1000
		},
	},
	{
		anchor:  "the 10 GB rows",
		printed: "10",
		why:     "the name of the at-scale table, not a measurement",
	},
	{
		anchor:  "the 506-byte fixture costs 139 ns against gjson's 145 ns",
		printed: "139",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkWidgetGet/ours-second-query"]
		},
	},
	{
		anchor:  "the 506-byte fixture costs 139 ns against gjson's 145 ns",
		printed: "145",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkWidgetGet/gjson"]
		},
	},
	{
		anchor:  "the 1.17 MB access rows",
		printed: "1.17",
		why:     "the fixture size again",
	},
	{
		anchor:  "sonic pays 268× compiling",
		printed: "268",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkColdStartUnmarshal/sonic"] / ns["BenchmarkColdStartUnmarshal/ours"]
		},
	},
	{
		anchor:  "Sub-2 KB single documents",
		printed: "2",
		why:     "the size band the paragraph is about, stated in prose",
	},
	{
		anchor:  "leads decode (201 ns vs our 416",
		printed: "201",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkSMLUnmarshal/small/goccy"]
		},
	},
	{
		anchor:  "~2× (the decomposition",
		printed: "2",
		why:     "an approximation, written with a ~ and sourced to docs/wrong.md",
	},
	{
		anchor:  "goccy leads by ~1.2×",
		printed: "1.2",
		why:     "an approximation, written with a ~",
	},
	{
		anchor:  "gjson answers in 145 ns where",
		printed: "145",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkWidgetGet/gjson"]
		},
	},
	{
		anchor:  "indent encoder by 1.11×.",
		printed: "1.11",
		want: func(ns, mbps map[string]float64) float64 {
			return ns["BenchmarkMarshalIndentRow/ours"] / ns["BenchmarkMarshalIndentRow/goccy"]
		},
	},
}

// proseNumberToken is what counts as a number a reader quotes: a figure with a
// unit, a percent, or a multiplication sign on it. A bare integer is not one --
// "10,000 items", "fourteen allocations", "150,183 allocations" and the corpus
// names are all bare, and pinning them would be pinning the prose rather than
// the measurement.
var proseNumberToken = regexp.MustCompile(
	`[0-9][0-9,.]*\s*(?:×|ns\b|µs\b|ms\b|MB/s|GB/s|KB\b|MB\b|GB\b|B\b|%)`)

// readmeProseSpans returns the byte ranges of README.md that are prose: not
// inside a fence, not a table row, not an indented block.
func readmeProseSpans(src string) [][2]int {
	var out [][2]int
	off := 0
	var fence mdFence
	for _, line := range strings.Split(src, "\n") {
		start := off
		off += len(line) + 1
		trimmed := strings.TrimSpace(line)
		if fence.step(trimmed) {
			continue
		}
		if fence.inside() || strings.HasPrefix(trimmed, "|") ||
			strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "    ") {
			continue
		}
		out = append(out, [2]int{start, start + len(line)})
	}
	return out
}

func TestEveryNumberInTheREADMEsProseIsAccountedFor(t *testing.T) {
	blob, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	src := string(blob)
	snapPath, _, ns, mbps := citedSnapshot(t, blob)

	// The spans that account for something. readmeProseClaims first: a
	// sentence already pinned there covers the numbers inside it.
	//
	// class is what a TOKEN inside the span is, not what the entry is. The two
	// are not the same count and this gate published them as if they were for
	// two rounds: seven anchors span two or three tokens each, so 83 tokens
	// were reported as "26 derived, 52 disclosed" out of 24 deriving and 52
	// disclosing ENTRIES, with the residual mislabelled as the pinned-claim
	// count (docs/wrong.md entry 90 §2).
	const (
		clsDerived   = iota // the entry recomputes the number from the snapshot
		clsDisclosed        // the entry says where the number comes from instead
		clsClaim            // no entry; a pinned prose claim covers the sentence
	)
	type span struct {
		lo, hi int
		what   string
		class  int
	}
	var covered []span
	for _, c := range readmeProseClaims {
		loc := regexp.MustCompile(c.pattern).FindStringIndex(src)
		if loc == nil {
			continue // TestEveryProseClaimUnderTheTablesIsDerivable owns that
		}
		covered = append(covered, span{loc[0], loc[1], "the pinned claim " + c.what, clsClaim})
	}

	entriesDeriving, entriesDisclosing := 0, 0
	for i, e := range readmeProseNumbers {
		if (e.want == nil) == (e.why == "") {
			t.Errorf("readmeProseNumbers[%d] (%q) sets both want and why, or "+
				"neither; an entry either derives its number or says what it "+
				"is instead", i, e.anchor)
			continue
		}
		n := strings.Count(src, e.anchor)
		if n != 1 {
			t.Errorf("readmeProseNumbers[%d] anchors on %q and README.md holds "+
				"it %d times; this census needs exactly one. Repoint the anchor "+
				"in the commit that rewords the sentence, or the number in it "+
				"is unread prose again", i, e.anchor, n)
			continue
		}
		lo := strings.Index(src, e.anchor)
		cls := clsDerived
		if e.want == nil {
			cls = clsDisclosed
		}
		covered = append(covered, span{lo, lo + len(e.anchor), fmt.Sprintf("readmeProseNumbers[%d]", i), cls})
		if !strings.Contains(e.anchor, e.printed) {
			t.Errorf("readmeProseNumbers[%d] says the page prints %q and its "+
				"anchor %q does not contain it", i, e.printed, e.anchor)
			continue
		}
		if e.want == nil {
			entriesDisclosing++
			continue
		}
		entriesDeriving++
		want := e.want(ns, mbps)
		if want == 0 {
			t.Errorf("readmeProseNumbers[%d] (%q) derives 0 out of %s: the "+
				"benchmark behind it is not in the snapshot under that name",
				i, e.anchor, snapPath)
			continue
		}
		printed, perr := strconv.ParseFloat(strings.ReplaceAll(e.printed, ",", ""), 64)
		if perr != nil {
			t.Errorf("readmeProseNumbers[%d]: %q is not a number", i, e.printed)
			continue
		}
		dec := decimalsOf(e.printed)
		if printed != roundTo(want, dec) {
			t.Errorf("README.md prints %s in %q and %s makes it %s, which is %s "+
				"at the printed precision. A number in a sentence does not move "+
				"when the tables are re-derived — this is one of the ones that "+
				"does move", e.printed, e.anchor, snapPath,
				strconv.FormatFloat(want, 'g', -1, 64),
				strconv.FormatFloat(roundTo(want, dec), 'f', dec, 64))
		}
	}

	// Now the source: every token on the page, and where it is accounted for.
	used := make([]bool, len(covered))
	tokens, orphans := 0, 0
	// byClass counts TOKENS, one apiece. A token inside two spans is counted
	// once, under the strongest span over it: a derivation checks the number
	// against the snapshot and a disclosure only says where it came from, so
	// derived outranks disclosed, and either outranks a claim that merely
	// contains the sentence.
	byClass := map[int]int{}
	for _, sp := range readmeProseSpans(src) {
		line := src[sp[0]:sp[1]]
		for _, m := range proseNumberToken.FindAllStringIndex(line, -1) {
			lo, hi := sp[0]+m[0], sp[0]+m[1]
			tokens++
			// EVERY span that contains the token is marked, not the first:
			// several entries share one anchor when a sentence prints several
			// numbers, and stopping at the first left the rest looking dead.
			found := false
			best, worst := clsClaim, clsDerived
			var byName [3]string
			for j, c := range covered {
				if lo >= c.lo && hi <= c.hi {
					used[j], found = true, true
					if c.class < best {
						best = c.class
					}
					if c.class > worst && c.class != clsClaim {
						worst = c.class
					}
					if byName[c.class] == "" {
						byName[c.class] = c.what
					}
				}
			}
			if found {
				byClass[best]++
				// One token, one provenance. An entry that DERIVES a number
				// recomputes it from the snapshot and an entry that DISCLOSES
				// one says it is not in the snapshot at all; a token covered by
				// both is a number the page says two things about, and the
				// stronger cover silently wins.
				if best == clsDerived && worst == clsDisclosed {
					t.Errorf("README.md:%d prints %q and it is covered both by "+
						"%s, which derives it from %s, and by %s, which says it "+
						"comes from somewhere else. A number is one or the "+
						"other", 1+strings.Count(src[:lo], "\n"),
						line[m[0]:m[1]], byName[clsDerived], snapPath,
						byName[clsDisclosed])
				}
			}
			if !found {
				orphans++
				t.Errorf("README.md:%d prints %q in its prose and nothing "+
					"accounts for it: it is in no pinned claim and in no "+
					"readmeProseNumbers entry, so it is a number a reader "+
					"quotes that no gate reads. Add an entry that derives it "+
					"from the snapshot, or one that says where it comes from",
					1+strings.Count(src[:lo], "\n"), line[m[0]:m[1]])
			}
		}
	}
	for j, c := range covered {
		if !used[j] && strings.HasPrefix(c.what, "readmeProseNumbers[") {
			t.Errorf("%s (%q) covers no number token in README.md; a census "+
				"with dead entries is a census of itself",
				c.what, src[c.lo:c.hi])
		}
	}
	if tokens == 0 {
		t.Fatal("README.md's prose holds no number tokens at all; the scanner " +
			"passed over the page rather than reading it")
	}
	if got := byClass[clsDerived] + byClass[clsDisclosed] + byClass[clsClaim] + orphans; got != tokens {
		t.Errorf("the classification accounts for %d tokens and the page holds "+
			"%d; every token is derived, disclosed, claimed or orphaned, and "+
			"the four are the whole of it", got, tokens)
	}
	if !t.Failed() {
		t.Logf("%d number tokens in README.md's prose: %d derived from %s, %d "+
			"disclosed as coming from somewhere else, %d covered by a pinned "+
			"prose claim and nothing else, %d orphaned — from %d entries, %d "+
			"deriving and %d disclosing, several of which span more than one "+
			"token", tokens, byClass[clsDerived], snapPath,
			byClass[clsDisclosed], byClass[clsClaim], orphans,
			len(readmeProseNumbers), entriesDeriving, entriesDisclosing)
	}
}
