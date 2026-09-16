# Verification history archived 2026-09-14

This is a verbatim copy of `docs/verification.md` immediately before its
current-reference rewrite on 2026-09-14. Statements, counts, commands, and
relative links below retain their historical context; relative paths use the
original `docs/` location. See [Verification](../verification.md) for current
commands and coverage.

---

# Verification

The exact gates, their commands, and the known blockers. This document exists
because a gate that "passes" for the wrong reason is worse than no gate: the
repository has been burned by piped exits, contaminated baselines, and a noise
floor nobody believed until it was measured ([testdata/bench/README.md](../testdata/bench/README.md);
docs/wrong.md). Read CLAUDE.md for the discipline, this file for the commands.

## The suites

| gate | command | what it covers |
|---|---|---|
| unit + conformance | `make test` (`go test -count=1 -timeout $(TEST_TIMEOUT) ./...`) | package, `internal/gentest` (structgen differential + drift check), `internal/stdlibtest` (vendored stdlib decode/encode/stream/tag suites) |
| race | `make test-race` (`go test -race -count=1 -timeout $(RACE_TIMEOUT) ./...`) | the package under the race detector |
| vet | `go vet ./...` | root module |
| purego | `make test-purego` (`-count=1 -timeout $(TEST_TIMEOUT) -tags purego`) | against simd's portable reference |
| tiers | `make test-tiers` (`GOSIMD=scalar\|sse2\|avx2\|avx512`, `-count=1 -timeout $(TEST_TIMEOUT)`) | once per dispatch tier |
| fmt | `make fmt-check` | `gofmt -l .` empty |
| no-cgo promise | `CGO_ENABLED=0 go build ./... && CGO_ENABLED=0 go test -count=1 .` | CI does this (ci.yml); the package must build and test without cgo |
| fuzz | `make fuzz` (`FUZZ_LIST`) | the fourteen fuzz targets below (nine encoding/json-differential, five narrower gates); `TestEveryFuzzTargetIsInTheFuzzList` holds the list and the tree together |
| cross | `make test-cross` | linux/arm64, s390x, ppc64le under docker+qemu, `-short` only — manual lane, not in `make verify` or CI (Makefile:74-80) |
| README gate | `go test -run TestREADMENamesExist` | every API name in the README resolves to something exported (readme_test.go) |
| docs counts | `go test -run TestTheRoadmapsRecordCountsAreReal` | the roadmap's derived-counts block (wrong.md `##` entries, loss-worded entries, closed-table rows) matches the files (docs_counts_test.go) |
| figures and tables | `go test -run TestTheREADMEsFiguresAndTablesComeFromOneSnapshot` | all ten SVG footnotes name the same machine, Go version, tier and date as the snapshot README.md's Performance section links, and every figure on disk is embedded and every embed exists (docs_counts_test.go) |
| README numbers | `go test -run TestEveryREADMETableNumberIsInTheCitedSnapshot` | every one of the 196 pinned cells and 23 multipliers in the Performance section's seventeen snapshot-backed tables is re-derived from a named row of that same snapshot, at the precision it is printed to, and the stated Go version and the dates written out in prose agree with it (docs_counts_test.go) |
| README census | `go test -run TestEveryREADMETableAndCellIsAccountedFor` | the tables and cells are counted in README.md ITSELF: all 22 tables are pinned or named as measured elsewhere with an on-page disclosure, and every cell of a pinned table is a value, a multiplier or prose with no digits (docs_counts_test.go) |
| README winners | `go test -run TestEveryBoldREADMECellIsItsRowsBest` | every bold cell in a snapshot-backed table is its row's best value in that snapshot; a bold marker is a claim and re-deriving the numbers under it does not re-read it (docs_counts_test.go) |
| README prose | `go test -run TestEveryProseClaimUnderTheTablesIsDerivable` | the twelve numbers and who-won claims in the sentences under the tables are re-derived from the same snapshot (docs_counts_test.go) |
| README figure block | `go test -run TestTheFigureBlockDescribesTheFiguresThatAreThere` | the five sentences above the ten embedded figures match the figures on disk, decided by whether any of them draws the old mapper's `other` x category (docs_counts_test.go) |
| README prose numbers | `go test -run TestEveryNumberInTheREADMEsProseIsAccountedFor` | the 85 number TOKENS outside the tables — every `×` token and every figure carrying a unit or a percent — are each either derived from the cited snapshot (25 of them), disclosed as coming from somewhere else (53), or covered by a pinned prose claim and nothing else (7); an unaccounted number in a sentence is an error naming its line, and a token covered both by an entry that derives it and by one that discloses it is an error too. The 80 `readmeProseNumbers` entries are a different count from the tokens they cover — several anchors span two or three tokens each — and reporting the entry counts as the token split is docs/wrong.md entry 90 §2 (docs_counts_test.go) |
| summary logs | `go test -run TestEveryTrailingCountLogIsGuardedByTFailed` | every `t.Logf` that ends a `Test…` function and prints a `%d` is inside `if !t.Failed()`, over every `_test.go` in the repository: a count printed above `--- FAIL` is a negative read as a positive (docs_counts_test.go) |
| registered encoders | `go test -run TestARegisteredEncoderIsTheOneThatRuns` | a `RegisterEncoder` encoder emitting a sentinel the compiled path cannot produce is the one that runs, at the top level and as a struct field, slice element, array element, map value, pointer target and interface content (register_test.go) |
| registered encoders, every kind | `go test -run TestEveryMarshallableKindReachesItsRegisteredEncoder` | the same seven positions for one named type per `reflect.Kind` — 26 kinds, 182 cells, 2 unreachable by construction. The struct probe above passes all seven for a kind that has no fast path; a leaf kind was reached at four of seven (register_test.go, docs/wrong.md entry 89 §1) |
| registration boundaries | `go test -run 'TestRegisteringAfterTheFirstEncodePanicsRatherThanHalfWorking\|TestRegisteringATypeTheDecoderShapePathWritesIsRefused'` | a registration made after the first compile, and one for any of the eight types `encodeAny` writes from a type switch, each panic rather than reaching some positions and not others (register_test.go) |
| inline-kind census | `go test -run TestInlineWrittenKindIsTheKindsTheFastPathsWrite` | `inlineWrittenKind`'s fifteen kinds are read back out of `marshal.go`'s own switches by AST, both directions, over all 26 `reflect.Kind`s (register_test.go) |
| differential matrix | `go test -run TestTheDifferentialMatrix` | 942 cells — one named type per `reflect.Kind` x seven positions x five hooks (no hook, `MarshalJSON` and `MarshalText` on the value and on the pointer receiver) plus a map KEY where Go allows one — each compared BYTE FOR BYTE against `encoding/json`'s own output, with an exemption list that is empty and that errors on an entry which stops suppressing anything (differential_test.go) |
| differential tags | `go test -run TestTheDifferentialTagMatrix` | 267 cells: `,string` and `omitempty` over every kind, over the zero of every kind, and crossed with all four marshaler hooks, plus the pointer shapes `,string` turns on and off — a named pointer, a `**T`, a nil pointer (differential_test.go) |
| differential registration | `go test -run TestTheDifferentialRegistrationMatrix` | 175 cells reach the registered encoder at the seven positions the contract covers, and 22 map-key cells do NOT, which is also the contract: a key is written from its own text (differential_test.go) |
| differential kind census | `go test -run TestTheDifferentialMatrixCoversEveryKind` | the matrix carries a shape for all 26 marshallable `reflect.Kind`s; the size column is computed from the shapes, not asserted (differential_test.go) |
| nested tests | `make test-nested` | the bench/ and tools/ modules' tests, with `-count=1 -timeout $(NESTED_TIMEOUT)`: the cross-library conformance fixtures (bench/crosslib_test.go, bench/goccyvalid_test.go, bench/selectivity_test.go) and the chart mapper's and the renderer's gates (tools/benchchart/map_test.go, render_test.go and harness_test.go) |
| jsonv2 vet | `make vet-v2` | the only thing that COMPILES bench/jsonv2_test.go, which is behind `//go:build goexperiment.jsonv2` |

`make verify` chains `fmt-check vet vet-vs vet-v2 test test-nested test-race
test-tiers test-purego` (Makefile:29).

Every one of those carries a `-timeout`, and every one that could be answered
from the test cache carries `-count=1`. Four of them carried neither until
2026-08-22, under a comment in the same file saying no test or build command
here runs unbounded; a bare `go test ./internal/...` run twice printed
`(cached)` for both packages on the second run.

### A blocker, since cleared: `vet-vs` and the nested `bench/go.mod`

What follows is the record of the blocked period, kept as written.

`make verify` fails at `vet-vs`:

```
cd bench && go vet ./...
go: module .. requires go >= 1.26.5 (running go 1.26.2)
make: *** [Makefile:169: vet-vs] Error 1
```

Cause, exactly: commit `4de840f` raised the root module's `go` directive to
1.26.5; `bench/go.mod` still declares `go 1.25.0` and replaces
`github.com/sebishogun/simdjson` with `..`, so the bench module inherits the
root's requirement. The `go` toolchain effective inside `bench/` stays 1.26.2
(bench's own directive needs no auto-switch), which is below the required
1.26.5. `cd bench && go test ./...` fails identically. The fix is an edit to
`bench/go.mod` (bump its `go` directive), which is a forbidden dependency
edit for the docs session that recorded this — the blocker is documented, not
fixed, here. It does not affect the root module's own gates, and CI never ran
the bench module (ci.yml runs `go vet ./...` and `cd tools && go vet ./...`
only).

**Cleared 2026-08-22.** Commit 58c9062 tidied `bench/go.mod` for go 1.26.5
and the installed toolchain is go1.26.5; `make vet-vs`,
`cd bench && go test ./...` and `cd tools && go test ./...` all pass, and
`make verify` now also runs the nested modules' tests (`test-nested`).

## Fuzz targets

`FUZZ_LIST` has fourteen targets: `FuzzAgainstStdlib`,
`FuzzUnmarshalAgainstStdlib`, `FuzzMarshalAgainstStdlib`,
`FuzzTextOpsAgainstStdlib`, `FuzzDecoderAgainstStdlib`, `FuzzTokenAgainstStdlib`,
`FuzzWindowElements`, `FuzzWindowObject`, `FuzzValidUTF8Gate`,
`FuzzParseFloatFast`, and — added 2026-08-22, having been in the tree and in
no list — `FuzzAppendIntMatchesStrconv`, `FuzzRenderMatchesStdlib`,
`FuzzSchubfachAgainstStrconv` and `FuzzSetPath`. NINE are differential against
`encoding/json` semantics: the six `*AgainstStdlib` fuzzers, plus
`FuzzWindowElements` and `FuzzWindowObject`, which walk streamed arrays and
objects (Token-then-Decode) against the standard library (wrong.md, "Two green
fuzzers either side of a broken interaction"), plus `FuzzRenderMatchesStdlib`,
which compares `renderShortest` with `encoding/json`'s float output
(schubfach_render_test.go). The other FIVE are gates with narrower oracles:
`FuzzValidUTF8Gate` checks the UTF-8 gate against `unicode/utf8.Valid`
(utf8gate_test.go:86-90); `FuzzParseFloatFast` checks the fast float path
against the package's own `number()` grammar walk (strconv only for the
integer subset's value — float_fast_test.go:143-160);
`FuzzAppendIntMatchesStrconv` and `FuzzSchubfachAgainstStrconv` compare against
`strconv` rather than against `encoding/json`; and `FuzzSetPath` has no stdlib
to compare against at all, so its oracle is the package's own reader — what
`Set` writes must parse and must read back (set_test.go:164-167). The encoding/json
targets "compare against encoding/json and demand the same bytes and the same
error-or-not, which is the only standard worth holding a JSON library to"
(Makefile:169-171).
The `make fuzz` target captures output rather than piping to tail, because a
piped exit laundered red runs green — run gates bare or
`set -o pipefail` (CLAUDE.md).

The list and the tree are held together by `TestEveryFuzzTargetIsInTheFuzzList`
(docs_counts_test.go), in both directions: a `Fuzz*` function no list names is
never fuzzed by any gate, and a name in the list nothing declares makes
`make fuzz` fail on a target that does not exist.

## Performance measurement discipline

[Reproducible benchmarks](benchmarking.md) documents the Go session controller,
prepared plans, C++ operations, default commands, and saved raw artifacts.

- **The code-layout noise floor is 8.3%.** The measured effect of moving
  symbols is recorded in [the baseline methodology](../testdata/bench/README.md)
  and [the experiment record](wrong.md). A smaller timing difference alone
  does not establish an improvement or regression.
- **Inspect disassembly and counters.** Build the tested source, inspect the
  relevant function with `go tool objdump`, and use
  `perf stat -e instructions:u,cycles:u` for small differences. Instructions
  count executed work; cycles also reflect layout, cache, and scheduling
  effects. Equal instruction counts do not prove equal performance.
- **Interleave compared builds in one session.** Use identical inputs,
  operation semantics, sample counts, processor settings, and timing budgets.
  Preserve every raw sample and the execution order. Report the minimum and
  distribution; a minimum is an observed estimator, not a theoretical limit.
- **Start each run below one-minute load 1.** During measurement, record
  total load and monitor unrelated CPU and I/O activity separately from the
  benchmark process and its workers. Multicore benchmarks can raise total
  load above 1. Unrelated builds, tests, or jobs invalidate the affected
  comparison; discard compared groups together and retain the reason.
- **Keep the measurement window exclusive.** Finish builds, tests, generation,
  and other repository work first. Fix source and binary identities before
  measuring. Record compiler, dependencies, CPU tier, affinity, governor,
  processor count, input hashes, and start/end conditions.
- **Require complete output.** `benchrunner -require-complete` saves raw
  samples and fails on skipped, missing, malformed, timed-out, or failed rows.
  A supplied `-manifest` must be checked against the complete source inventory.
  Cold-start samples use fresh processes so earlier samples cannot warm the
  type cache. Every subprocess has a wall-clock timeout.
- **Check the stored gate with `benchcheck -maxload 1`.** Its default limit
  of 4 is not the release measurement policy. A baseline is changed only for
  a documented expected change, with equal sample counts and a second quiet
  comparison; it is never moved to clear an unexplained failure.
- **Run gates bare**, or enable `pipefail` before any pipe, so a failing
  command cannot be hidden by a later successful command.

## The bench gate

`testdata/bench/` holds the corpora and the per-arch baseline (`amd64.txt` is
the only one recorded; a missing one fails loudly rather than passing
vacuously — [testdata/bench/README.md](../testdata/bench/README.md):114-119).

| target | command | purpose |
|---|---|---|
| `bench-run` | `go test -run '^$' -bench 'BenchmarkGate' -count 8 -shuffle=on .` | raw output for the gate (default 8 samples) |
| `bench-check` | `bench-run` + `tools/benchcheck` | fail on anything slower than the baseline |
| `bench-agree` | two independent runs, must agree both directions | the control when a change touches every benchmark; `-threshold` tighter than the wideThreshold table wins (wrong.md entry 23) |
| `bench-update` | re-record the baseline | "Say why in the commit message. A baseline that gets updated without an explanation is a gate that has been switched off" ([testdata/bench/README.md](../testdata/bench/README.md):34-38) |
| `bench-suite` | one process per benchmark, shuffled, minima of 8 | the comparison harness snapshot (`docs/bench/compare-<date>.json`) |
| `bench-charts` | render the SVGs | figures are derived data; only meaningful with the snapshot |
| `bench-all` | suite + charts | full measurement plus render |
| `bench-v2` | `GOEXPERIMENT=jsonv2` in `bench/` | the jsonv2 engine's stdlib rows (Go 1.27's default) |
| `bench-cpp` | Build the pinned C++ simdjson 4.6.11 peer; optional explicit case via `CPP_ARGS` | versioned sources and executable under `.bench/cpp/` |
| `bench-cpp-suite` | Matched Go/C++ operations through the Go session controller | eight independent samples per peer, input/result checks, raw output and machine monitoring |
| `bench-repeat` | Root, Go comparison, C++ comparison, and experimental jsonv2 timing suites | recorded plans and complete per-session evidence under `.bench/` |
| `vet-vs` | `cd bench && go vet ./...` + gofmt | the comparison module's vet — formerly blocked, cleared 2026-08-22, see above |
| `vet-v2` | `cd bench && GOEXPERIMENT=jsonv2 go vet ./...` | compiles `bench/jsonv2_test.go`, which is behind `//go:build goexperiment.jsonv2` and which no other target builds. **In `verify` since 2026-08-22**, immediately after `vet-vs` |

The gate's per-benchmark thresholds: 8 % generally; `GateStream/Encode` 18 %,
`GateStream/Decode` 15 %, `GateUnmarshal` 12 % — the reflect-and-allocate
rows, each exemption about twice its measured spread, table `wideThreshold`
in `tools/benchcheck` ([testdata/bench/README.md](../testdata/bench/README.md):61-75). If one of them
allocates less, re-measure and tighten it — "a stale exemption is a hole in
the gate".

## The nested modules

- `tools/` (separate module): `cd tools && go vet ./...` and
  `cd tools && go test ./...` — CI runs the vet (ci.yml).
- `bench/` (separate module): `cd bench && go test ./...` and
  `cd bench && go vet ./...` — formerly both blocked by the go-directive
  mismatch above, cleared 2026-08-22; `vet-vs` also gofmt-checks the module.
- `make test-nested` runs both modules' tests and is part of `make verify`,
  so the conformance fixtures in `bench/` and the chart-mapper gates in
  `tools/benchchart` are reached by the standard gate rather than only by
  hand. It carries `-count=1` and `-timeout`: without `-count=1` all three
  packages were served from the test cache, and a gate that can be answered
  from cache is a gate that can pass without running.
- `make bench-vs-test` runs the bench module alone, with the same flags. It
  used to be a byte-identical copy of `test-nested`'s first line and appeared
  in no gate list.

### What the chart-mapper gates cover, and what they do not

`tools/benchchart` is what turns a snapshot into the ten SVGs `README.md`
embeds, so a change there is a change to a published figure. Its gates come in
two kinds, and the split matters:

- **Snapshot gates** (`map_test.go`, 17 tests) read the frozen
  `docs/bench/compare-*.json`. They are gates on the MAPPER: every row's family
  (`TestEverySnapshotRowLandsInThePinnedFamily`), every charted row's library
  and corpus and the per-family collision counts
  (`TestCommittedSnapshotClassifiesCleanly`), each figure's X-axis categories
  and both charts' legends (`TestTheChartedAxesAreThePinnedOnes`), that no
  charted cell holds two benchmarks (`TestNoChartedCellHoldsMoreThanOneBenchmark`,
  with `TestBuildRowsRefusesTwoBenchmarksInOneChartedCell` proving red is
  reachable), the set of families drawn at all
  (`TestTheChartedFamiliesAreThePinnedOnes`), and that the prefix table's ORDER
  cannot decide an answer (`TestTheParentPrefixOrderDoesNotMatter`), and the
  cells that are on a throughput figure and on no ratio figure
  (`TestEveryThroughputOnlyCellIsPinned` — 26 of them, the identical set on all
  three snapshots, with a 27th added in the test itself to prove red is
  reachable), and the x-axis category every library segment in
  `knownLibraries` draws under, read back through `classify`
  (`TestEveryKnownLibraryDrawsUnderTheXCategoryItIsPinnedTo`, 13 segments and
  13 pins, checked in both directions — swapping the VALUES of the jsoniter
  and segmentio entries moves four published figures and was RC=0 twice
  before it). Three
  earlier pins — the benchmark behind each corpus-less colliding bar, the
  operation mismatch each such bar named, and each colliding ratio baseline —
  are gone with the thing they pinned: `buildRows` refuses to draw a colliding
  cell at all, so there is no winner left to pin. This list named the first of
  the three for a while after it stopped existing.
- **Renderer gates** (`render_test.go`, 10 tests) read the same snapshots and
  the SVGs a render writes into a temp directory. `map_test.go` pins what goes
  in which bar; these pin what the reader sees. `chartedDrawing` is
  `chartedAxes`' shape over the geometry — the tick rotation, the x-axis
  padding, both bar widths, both canvases and the title's font size after
  `fitTitle` — per family per snapshot
  (`TestTheFigureGeometryIsThePinnedOne`). Beside it:
  `TestNoTickLabelIsDrawnInsideThePlot` measures every x label's far end
  against the bottom of the data area, `TestThePaletteHasAFillForEverySeries`
  demands one distinct fill per series against the largest legend any snapshot
  produces, `TestTheRenderedFigureKeepsTheLegendAndTheDisclosure` reads the
  written SVG for the legend's position, the title's footnote and the goccy
  disclosure, and `TestARenderThatFailsLeavesTheFiguresAlone` breaks a
  snapshot and requires `docs/figures` to come out untouched.

  The four added in the round after that are about the numbers a reader takes
  OFF the figure rather than the frame around them.
  `TestEveryBarDrawsTheNumberInTheSnapshot` renders all thirty figures,
  calibrates each y axis from the axis line gonum stroked into the SVG against
  the two ends `chartedAxes` pins, decodes the value every one of the 2,729
  bars encodes and checks it against the snapshot — height against the number,
  x position against the library the tick is labelled with, fill against the
  corpus the legend gives it — and checks the legend's swatches, their order,
  their labels and their distance from the top of the canvas at the same time.
  That count is an ASSERTION, not a log line: it is
  `sum of len(x) * (len(legendRatio) + len(legendThroughput))` over the pinned
  `chartedAxes`, so a series or an x category that stops being drawn is short
  and says so. The expected value of every bar is folded out of the snapshot by
  the gate itself (`cellsFromClassify`), not by `buildRows` — the call the
  renderer makes — so a cell the renderer stops producing is a difference
  between two sides rather than a change both of them make.
  `TestALabelledSeriesWithNoBarIsSeen` is the other half of
  `TestNoChartedCellHasAnEmptyCorpus`: a swatch with a NAME and no bar, three
  of them pinned on `parse-ratio.svg` and a fourth red, both halves measured
  off the written file. `TestAFailedMoveLeavesTheFiguresExactlyAsTheyWere`
  fails the 6th of the ten moves into `docs/figures` and requires all ten of
  the old files back, and
  `TestARenderThatCannotDrawAFamilyRefusesToWriteAnyOfIt` requires a family
  with no rows or no baseline to stop the render instead of leaving nine new
  figures beside a stale tenth. Beside that pair,
  `TestARollbackThatCannotFinishSaysSoAndKeepsTheOriginals` fails the 6th
  forward move AND every move the rollback then makes, and requires the error
  to say the rollback did not complete and to name the directory the ten
  originals are still in — `placeAll` used to ignore what the rollback returned
  and delete that directory anyway, which left `docs/figures` empty under an
  error naming only move 6. Both
  snapshot-keyed pin maps — `chartedAxes` and `chartedDrawing` — are checked in
  both directions by `noDeadSnapshotPins`, so a pin naming a snapshot that has
  left `docs/bench` is red rather than silently unreachable. Neither file sees
  `bench/` at all.
- **Source gates** (`harness_test.go`) read `bench/*.go` with `go/parser` — 44
  benchmark functions and 147 `b.Run` call sites, in milliseconds, with no
  build and no benchmark run. A new top-level benchmark that nobody has said
  where it is drawn is red; a renamed library token inside a `b.Run` is red.
  `go test -list` cannot do any of this: it prints top-level functions only,
  and the sub-names a figure is made of exist only while the benchmark runs.

  Eleven tests in that file. Two of the scopes below were claimed here before the
  code delivered them; `docs/wrong.md`'s entry for 2026-08-22 records the
  mutations that proved it and the round that closed them:

  - a `.Run` the harvest cannot enter is **reported rather than skipped**: a
    method receiver, a non-identifier receiver, a package-level func literal,
    a `.Run` reached as a VALUE (`run := b.Run`, `helper(b.Run, …)`), which is
    in no call position at all and left `benchRunCallSites` at 147, and — since
    the round that found it green — **a receiver whose name is not the type**.
    The receiver is judged by the type its name is DECLARED with: a
    `*testing.B` parameter under any name is counted, a `*testing.T` parameter
    is a subtest and exempt UNLESS ITS NAME IS RE-BOUND, and everything else is
    reported. `t.Run` used to be skipped by name, so `t := b;
    t.Run(name+"/jsoniter", …)` inside a Benchmark was counted by nothing and
    reported by nothing while adding a `jsoniter` X-axis category, measuring
    this library, to both parse figures. Re-binding was then read from
    `*ast.AssignStmt` alone, so `var t = b` — a declaration — and `for _, t :=
    range bs` — a range clause — kept the exemption and were both RC=0 with
    `benchRunCallSites` still 147; every position that binds a name inside a
    body is read now, and a type switch and a select clause each bind through
    an assignment already. An interface variable, an interface parameter, an
    embedded `*testing.B` field and the method expression `(*testing.B).Run`
    were all red already — measured in one build, all four in the same run;
  - every position inside a composite literal reaches a pin, **and a label is
    pinned together with the payload beside it**: a string literal is a label
    in `benchCorpusTables`, and everything else — a call, an identifier, an
    integer, a func literal, and the VALUE half of every key-value element — is
    source text in `benchTableNonLiterals`, under the label of its own row.
    Positions used to fall through with no report, which is how a corpus
    written as `fmt.Sprintf(...)`, as a `const` identifier, or as the integer
    in `[]int{4, 16, 64, 256}` could reach a published figure unseen, and how
    the document under `"tiny-64B"` could be swapped without the label moving.
    The two halves were then pinned in two lists sorted and deduped
    INDEPENDENTLY, which pins neither: exchanging the `"sonic"` and `"goccy"`
    labels over their functions at `bench/shapes_test.go:30-33` left both lists
    identical and every gate at RC=0, and on re-render would have put goccy's
    decode numbers in `validate-ratio.svg`'s `sonic` column. Twenty-one of the
    twenty-four tables holding both halves were unpaired that way —
    `benchCorpusTables` has 30 keys, `benchTableNonLiterals` 44, and 24 are in
    both. A func-literal payload is rendered with `go/printer`, because
    `types.ExprString` prints `(func literal)` for all of them alike. The label
    still only bound the row's PAYLOADS: every other STRING in the row went to
    the set unprefixed, so exchanging two of them between rows, or copying one
    row over another, left the set identical. Each row is pinned in source
    order in `benchTableRows`, numbered, so `path`/`spath` swapped between
    `BenchmarkSetPathRow`'s `shallow` and `deep` rows and
    `getpath_rows_test.go`'s three `keys` rows collapsed onto one — both RC=0
    before — are red. A KEYED row is in that map too: `*ast.KeyValueExpr`
    elements were skipped, so `bench/coldstart_test.go`'s
    `[]reflect.StructField{{Name: "F1", Type: …, Tag: …}, …}` produced no row
    at all and exchanging `Type:` between its `F1` and `F2` rows was RC=0 —
    `benchTableNonLiterals` sorts `Name:`/`Type:`/`Tag:` across the whole table,
    so the set does not move. A keyed row is pinned as its `field: value` pairs
    in source order; a MAP literal is left alone, because there the key is the
    label and the pair is already held together. The row index makes a
    wholesale REORDER of two rows red although no bar moves, which is accepted:
    it is what makes two identical rows two entries rather than one;
  - a table that is **built rather than declared** — `smallDocs["config-2KB"] =
    cfg` in an `init`, or `shapeNames = append(shapeNames, …)` — is pinned in
    `benchTableTouches`, because every other pin here reads declarations.
    Whether a write can carry a table is decided from the DECLARATION of the
    target and not from the spelling of the right-hand side:
    `shapeNames = shapeNames[:11]`, `smallDocs = buildDocs()`,
    `delete`/`clear`/`copy`, a write made through a map- or slice-typed helper
    PARAMETER, and a write inside a package-level `var` initialiser, which is
    an `*ast.GenDecl` and not a function declaration. All five were RC=0 before
    the round that closed them. **"Every write rooted at a package-level map,
    slice or array" was still false seven ways**, all seven RC=0: a `*[]string`
    parameter written through the deref, a NAMED slice type as a parameter
    (`type shapeList []string; func bump(p shapeList) { p[0] = … }`), a package
    var whose initialiser is another table (`var shapeAlias = shapeNames`) or
    its address (`var docsPtr = &smallDocs`),
    `reflect.ValueOf(smallDocs).SetMapIndex(…)`, a table held in a struct field
    and written from a METHOD — a receiver is inside no `FuncType.Params` — and
    `corpusCache.Store(…)`, `bench/corpus.go:38`'s `sync.Map`, which is a named
    type and so was not a container at all. It was then false three ways more,
    all three RC=0: a LOCAL bound to a package table (`s := shapeNames; s[0] =
    …`, and `c := &corpusCache; c.Store("canada", …)`, which is the kill
    table's own last row reached through a local pointer), a table handed to a
    call as a RE-SLICE (`reflect.ValueOf(shapeNames[0:]).Index(0).SetString(…)`
    where the bare identifier was already red), and a table held in an `any`
    and written through the TYPE ASSERTION that gets it back. A local binding
    of a table is the same table for the rest of that body, through any
    alias-preserving right-hand side — an index is not one, because whether
    `s := tbl[0]` aliases depends on a type this gate does not read. **It was
    then false five ways more**, all five RC=0 and every one of them at the
    beside-position of one of those fixes: a table handed to a call through a
    DEREF (`reflect.ValueOf(*docsPtr).SetMapIndex(…)`) or through an INDEX
    (`f(smallDocs["tiny-64B"])`, which the record had written off as "noise at
    the volume of the suite" and is exactly TWO entries in `bench/`), the
    element of a Go 1.23 range-over-func, which binds to `RangeStmt.Key` and
    not `.Value`, the REPLACEMENT of a holder's map field (`h.m =
    make(map[string]string)`, where the index write into the same field was
    already red), and a generic type PARAMETER, which is an `*ast.Field` in
    `FuncType.TypeParams` and so was in no map of declared type names at all;
  - **and the same gate was too BROAD.** What can reach a table used to be
    decided by exclusion — everything but a predeclared scalar, a func and a
    chan — which made every package-level non-scalar var in `bench/` a corpus
    table: a `strings.Builder`, a `bytes.Buffer`, a `*os.File`, a
    `sync.WaitGroup` and an ordinary config struct each turned the gate red
    until a line was added under a message saying a corpus had been appended or
    assigned at run time. So did `fmt.Println(shapeNames)`, `b.Log(shapeNames)`,
    `strings.Join(shapeNames, ",")` and `dst = append(dst, shapeNames...)`,
    none of which writes anything. Nine ordinary constructs, nine red gates.
    A named type is RESOLVED now — to its underlying type for one `bench/`
    declares, and to `benchExternalTableTypes` for one it does not, which holds
    `sync.Map` — a read-only builtin is answered as one, and a callee pinned in
    `benchTableReadOnlyCalls` does not make a hand-off. `sort.Strings(shapeNames)`
    sorts in place and is still red; so is anything handed out by ADDRESS,
    which no exemption reaches. Both narrowing maps are held to `bench/` in
    BOTH directions: a `pkg.Type` named in a type position that neither
    `benchExternalTableTypes` nor `benchExternalNonTableTypes` classifies is
    red — that direction was missing, and `var probeAV atomic.Value` with
    `probeAV.Store([]byte(…))` walked through the gap — and an exemption in
    `benchTableReadOnlyCalls` must be a two-segment `pkg.Func` key whose callee
    is not in the scan/decode/sort family, because the guard used to read the
    root and nothing else and `"fmt.Sscanf"` passed it. `runtime.KeepAlive` is
    exempt: it reads nothing, and stopping the optimizer eliding a fixture is
    ordinary benchmark code. The nine `testing.` exemptions were normalised BY
    NAME, one arm over from where the same shortcut had been removed for the
    `.Run` receiver: a `b := zzSink{}` local shadow made
    `b.Logf("%v", shapeNames)` green while the identical lines with the local
    named `s` were red. `testingIdentsIn` binds from the declared type of a
    parameter or receiver and unbinds on any `:=`, `var` or range clause in the
    scope; `.Run` had `benchRunCallSites` as a backstop and the other eight had
    none. Of what the map holds today, 17 entries under 7
    keys, THREE write a corpus table, ONE is a `copy` into an io.Reader buffer
    that names no corpus, and THIRTEEN are hand-offs — 3 + 1 + 13 = 17, where
    this document used to say "three writes and ten hand-offs" and account for
    13 of 14, and then said `3 + 1 + 12 = 16` for a round after the
    `return: hugeTargets` entry made it seventeen. The message says which is
    which: an `escape:` entry is not a
    claim that the table was written, it is a claim that from there on what
    happens to it is decided inside a body this gate does not read;
  - **every map that NARROWS the walk is guarded, and the two that were not
    are now.** `readOnlyBuiltins` is read at a bare-`Ident` callee, so one
    bench-local name in it silenced an `escape:` finding at RC=0; every key
    must be one of Go's eighteen predeclared functions, and `delete`, `clear`
    and `copy` — the three that write through an argument — may never be
    listed. `scalarTypeNames` is the same door one map over: a bench-declared
    type name in it takes the `index:` finding off a corpus-aliasing var, and
    every key must be a predeclared TYPE, with `any` refused by name because an
    `any` holds a map. Neither claims completeness: a read-only builtin or a
    scalar that is absent is only reported conservatively. `benchNonCorpusVars`
    is checked against all FIVE content maps — `benchCorpusTables`,
    `benchTableRows` and `benchTableNonLiterals`, the third of which is where an
    integer corpus such as `scaleSizes` lives, plus `benchFixtureBytes`, which
    pins a whole-document `[]byte(`…`)` fixture by size and digest because a
    single literal has no elements to read, and `benchPkgConsts`, which pins the
    value of every package-level constant. The coverage loop makes "in no
    content map" a red result rather than a paragraph: a table var whose
    initialiser carries a string and that no map pins is red, and the
    written-judgement route beside it, `benchUnpinnedContentVars`, is empty;
  - every import in `bench/` is either a JSON library in `benchLibraryRoots` or
    carries a reason in `benchNonLibraryImports`, in both directions, keyed on
    an identifier DERIVED FROM THE PATH — its last segment with a `/vN` suffix
    skipped — and **held to that path by `benchImportPaths`**. The derivation
    is not the language rule and this file used to call it "the identifier Go
    binds": Go binds the package name declared inside the imported package, and
    reading that means loading the package. An unaliased
    `"github.com/json-iterator/go"` binds `jsoniter` and is recorded here as
    `go`; `bench/` aliases it explicitly, so every derived identifier is right
    today and none of them is checked by the language. Pinning the path is what
    makes a re-pointed identifier visible — `simd "github.com/bytedance/sonic"`
    over a `simd` classified "not a JSON library" was RC=0 — and an identifier
    bound to two paths, which Go accepts across two files of one package, is
    reported on its own rather than recorded in a map value nothing reads. A
    BLANK import is not an identifier and two of them are not a collision:
    `import _ "embed"` beside `import _ "unicode"` was reported as one
    identifier bound to two paths, and would then have needed both pinned under
    the single key `"_"`, which cannot hold two. Blank imports are skipped; a
    DOT import is not, and is red on the ordinary path.
    `benchLibraryRoots` decides which calls `benchLibraryEntryPoints` can see
    and was an allowlist nothing checked: `jsonv2`, `jlexer` and `jwriter` were
    imported and measured with no root in it. The maps were then keyed on the
    last segment, so `math/rand/v2` was pinned as `"v2"` — a wildcard exemption
    over every unaliased `/vN` module path — while `rand`, the identifier
    actually written, was in neither map.

  - **what a throughput bar DIVIDES BY.** `docs/figures/*-throughput.svg` is
    drawn from the snapshot's `mbps`; `tools/benchrunner/parse.go:159-168`
    reads that out of the benchmark's `MB/s` column, and Go prints the column
    only when the benchmark called `b.SetBytes`. So one argument sets the height
    of every bar in its group, and nothing held it:
    `b.SetBytes(int64(len(c.data)) * 4)` at `bench/sml_rows_test.go:63` puts a
    4x bar on every `BenchmarkSMLUnmarshal` row, and the per-library twin —
    `n := int64(len(c.data)); if l.name == "ours" { n *= 4 }; b.SetBytes(n)` —
    puts it on `ours` alone, leaving the RATIO figures unmoved so nothing on
    the page disagrees. Both were RC=0 twice. `benchThroughputDivisors` pins the
    argument SOURCE of all 117 call sites, under 35 function keys, grouped by
    text with a count;
    `benchFixtureThroughput` pins what the argument RESOLVES to, derived from
    `bench/` in both directions, and
    `TestSnapshotThroughputDividesByThePinnedFixture` multiplies the snapshot's
    two columns back out against `benchFixtureBytes`. It takes both halves: a
    source edit does not move a frozen snapshot, and a frozen snapshot does not
    know what the source now says. The band is 1%, above the 0.050% four
    significant figures `testing.prettyPrint` leaves in `ns/op` and above the
    0.37% two committed marshal rows sit from their own siblings, and two
    orders of magnitude inside the 4x it exists to catch. Only rows whose
    divisor is a pinned fixture get the arithmetic. `bench/` has 117 SetBytes
    call sites under 35 function keys and ONE of them resolves; the other 116
    divide by a corpus read from `../testdata`, by a generated document, or by
    the re-encoded output (`len(want)`), and the argument pin is the whole of
    their cover;
  - **a package-level `const` is content.** `benchFixtureBytes` read only
    `token.VAR`, on the justification that "a Go constant's value is a constant
    expression and can never be a composite literal" — true of a corpus TABLE
    and false of a FIXTURE, which is exactly a string constant expression.
    `const mediumDoc = `…`; var mediumFixture = []byte(mediumDoc)` with one line
    deleted from the pin was RC=0 on three runs, taking `mediumFixture` from
    2329 bytes to 24 on the `medium` group of four figures README.md embeds.
    `constStringExpr` and `mentionsAString` resolve package-level constants now,
    `declaresATable` has an `append` arm for the twin written as
    `append([]byte(`…`), []byte(`…`)...)`, and `benchPkgConsts` pins the value
    of every package-level constant — including numeric ones, because
    `maps_test.go`'s `[]int{4, 16, 64, 256}` is four legend entries and hoisting
    one leaves `tableLits` pinning the identifier and nothing pinning the value;

  Both pinned-table maps are keyed `file.go:name`. `init` is the one function
  name Go lets a package repeat and `bench/` has three, so a bare-name key let
  the last file walked overwrite the earlier ones' tables with no message.

  What none of them reaches is what a pinned expression EVALUATES to.
  `fmt.Sprintf("shape-%s", x)` is pinned as that expression and not as the
  corpus it produces; `smallDocs["config-2KB"] = cfg` is pinned as that text
  and not as the ~2 KB document `cfg` holds; and a table assigned from a call
  under no declared type (`var shapeNames = mustLoad()`) is not recognised as a
  table at all. Reading any of them would mean type-checking `bench/`, which
  means building it.

Neither kind said anything about the NUMBERS until 2026-08-22, and what they
say now is narrow. They are still about which cell a row lands in and what the
label under it says; the one number they reach is the DIVISOR of a throughput
bar, through the identity `mbps * nsMin / 1000 == the argument of b.SetBytes`.
Nothing here reads the TIME, which is the other number a bar is made of: how
much work sits inside `b.Loop()` is decided by a benchmark body no gate in this
repository walks.

### Targets no gate reaches, recorded rather than wired

- **`make test-huge` — maintainer-only, and a prerequisite of nothing.**
  `bench/huge_test.go`'s four tests skip unless `-huge` is passed;
  `huge_test.go`'s `TestBracketStackOverflow`, `TestPositionAtMaxDocument` and
  `TestOverMaxDocument` skip unless `SIMDJSON_HUGE` is set. They want 1.5 GiB
  of input and about 16 GiB of heap, so an unattended `make` target that
  allocates 16 GiB is the wrong default on the machine whose OOM history wrote
  the memory-cap rule (CLAUDE.md). What changed on 2026-08-22 is that the
  flags are written down WITH the cap rather than left for whoever wants them
  to reconstruct: `make test-huge` runs both lanes under `ulimit -v`
  (`HUGE_MEM_KB`, 24 GiB of address space by default), `GOMEMLIMIT`
  (`HUGE_MEMLIMIT`, 18 GiB) and `timeout` (`HUGE_WALL`). **Read `HUGE_MEM_KB`
  against the machine's RAM before running it — it is a cap, not a
  recommendation.** It is in no gate list, `verify` does not reach it, and it
  must never be added to one.
- `bench/jsonv2_test.go` holds one benchmark and no tests, so `make bench-v2`
  passing `-run '^$'` costs nothing. What no gate did was COMPILE it; `vet-v2`
  does, and since 2026-08-22 `verify` runs `vet-v2`. Before that it was a
  `.PHONY` target documented in this file and named in no gate list — a
  gofmt-clean undefined identifier planted in that file left `make fmt-check`,
  `make vet`, `make vet-vs` and `make test-nested` all at RC=0 and only
  `make vet-v2` red.

## Support and release matrix

- Builds for amd64, arm64, riscv64, s390x, ppc64le and loong64, no cgo;
  performance numbers are amd64-only claims (README Status).
- Cross-arch correctness: `make test-cross` (qemu, `-short`, `-vet=off`).
- Big-endian is exercised deliberately: s390x reads masks with
  `binary.LittleEndian` and is "the kind of correct that stops being true
  after a refactor" (Makefile:1-8).
- Release: maintainer runs `make bench-check` and `make test-cross` before a
  release (ci.yml:6-8); see the production design record
  ([plans/2026-08-13-simdjson-production-design.md](plans/2026-08-13-simdjson-production-design.md)).

## Docs checks

- README API names must exist (`TestREADMENamesExist`).
- The roadmap's derived counts must match the files
  (`TestTheRoadmapsRecordCountsAreReal`, docs_counts_test.go): `##` entries in
  wrong.md, entries carrying a loss word, rows in the closed-by-measurement
  table.
- The figures and the tables must come from ONE snapshot
  (`TestTheREADMEsFiguresAndTablesComeFromOneSnapshot`, docs_counts_test.go).
  README.md's Performance section links the snapshot its tables come from; the
  gate reads all ten SVG footnotes and requires the machine, the Go version,
  the tier and the date to agree with it, and requires every figure on disk to
  be embedded and every embed to have a file. All four are compared: the
  machine is group 1 of the footnote regex and was captured and never checked,
  so a re-render on another box — the widest of the four differences and the
  likeliest way the pairing breaks — was the one case that passed.
- Every number in those tables must be that snapshot's
  (`TestEveryREADMETableNumberIsInTheCitedSnapshot`, docs_counts_test.go). The
  gate above holds the LINK and the FIGURES; this one holds the TABLES.
  `readmeSnapshotTables` maps a README table's header, its row labels and its
  columns to benchmark names; the value comes out of
  `docs/bench/compare-*.json` by that name, is converted into the unit the cell
  prints and rounded to the decimals the cell prints, and has to come out
  equal. 196 cells and 23 multipliers across seventeen tables, plus the "The
  snapshot records Go x.y.z" sentence and every date written out in prose.
  The census that says those are ALL of them comes from README.md itself
  (`TestEveryREADMETableAndCellIsAccountedFor`): a gate whose scope is a
  hand-written list, and whose count comes from that same list, reports
  coverage of itself — ten of the twenty-two tables were outside this map and
  six nonsense cells in them were RC=0 twice. Nothing in it goes through
  `tools/benchchart`. Without it, repointing the one link to
  a newer snapshot was green with no table cell edited — measured, RC=0 twice,
  while README.md still printed 1,136 µs for a row that snapshot measures at
  1,080 µs.
- Documentation links: relative links between markdown files must resolve —
  checked by hand in the docs session that edits them; there is no automated
  link gate, so a link fix is part of any docs change.
- Every exact API/release/limit claim in the docs must be source-backed; a
  claim that cannot be sourced does not go in.
