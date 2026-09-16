# simdjson roadmap

Consolidation of the still-open, source-backed opportunities across
[competition.md](competition.md), [lazy-paths.md](lazy-paths.md),
[parallelism.md](parallelism.md), [wrong.md](wrong.md) and the code itself.
Nothing here is a promise or a plan to ship: each candidate is a hypothesis
with a measurement gate, and the implementation plan is
[plans/2026-08-13-simdjson-production.md](plans/2026-08-13-simdjson-production.md).
An idea rejected by measurement stays rejected until new evidence exists —
the entries below mark the ones that are closed and why, so they are not
rebuilt.

## How to read this

- **Open candidates** have a source that says the opportunity exists, a gate,
  and a measurement-first evaluation. They are not ordered by commitment.
- **Closed** items are listed with their killing measurement; re-opening them
  requires new evidence, recorded in wrong.md first.
- Every candidate must be evaluated with the repository's own instruments:
  interleaved minima, `perf stat -e instructions:u,cycles:u` below the 8.3%
  layout floor, and the disassembly before any hypothesis. See
  [verification.md](verification.md) and CLAUDE.md.

## Open candidates

### 1. A chunk base for the index — the route past 2 GiB

- **Source.** competition.md:360-364: "A chunk base for the index, removing
  the 2 GiB limit while keeping the binary search that delta encoding would
  cost. ... a document under 2 GiB has exactly one chunk with base zero, which
  is the code that runs today." Also competition.md:133-139 (why delta
  offsets do not port: this package navigates, `matchBracket` needs random
  access to `pos`). The 4 GiB signedness change was rejected (structural.go:1065-1069);
  the chunk base is the alternative that keeps `int32` positions. Note the
  second cap: `match` holds entry indices in `int32`, capping brackets at 2^31
  independently of byte count (competition.md:138-139).
- **Value.** Lifts a documented limit whose current answer — `Decoder` — is a
  different API with different cost. The C++ simdjson version examined in the
  local comparison record caps at 4 GB and documents it
  (competition.md:166-172); JSON-V1-08 must recheck current upstream before
  treating that as a current-peer fact. Worth doing only if whole-document
  users above 2 GiB exist and the cost to everyone else is nil.
- **Gate.** Bench gate must not move on the three corpora (a one-chunk
  document is the code that runs today — the change must be invisible below
  the cap); a `huge_test.go`-style env-gated test parses a >2 GiB document;
  error text for the still-too-big case stays the `Decoder` pointer.
- **Evaluation.** Build the chunk table, then measure `Scan`/`Parse` at 2.1 GiB
  against the `Decoder` alternative on the same bytes; record in wrong.md
  either way.

### 2. GetPathTrusted — the on-demand walker, without the promise

- **Source.** docs/wrong.md, "On-demand GetPath, stopped by its own
  differential before the benchmark": the forward walker was killed by its own
  differential because `GetPath`'s documented contract promises `Invalid` for
  a document that does not parse, which forces the walker to reproduce Scan's
  exact structural acceptance — "Each fix converged the walker toward the cost
  of the Scan it existed to skip." The entry ends: "A future GetPathTrusted
  with Scan's documented looseness could revisit this; GetPath itself cannot."
- **Value.** The sub-2 KB case, where Scan's mask passes and Doc setup cost
  more than a forward walk. The docs/wrong.md entry "The SML small fixture,
  decomposed to the same wall"
  prices the pipeline at ~3,075 instructions and shows the decode walk, not
  the index, is the wall — so this is a small-row candidate, gated on beating
  `Scan`+`Path` below ~2 KB at every field position, with gjson's numbers as
  the comparator (lazy-paths.md's tables).
- **Gate.** Differential over the airtight subset against Scan semantics
  (malformed input may give wrong answers but must not panic or read out of
  bounds); interleaved benchmark vs `GetPath` and `Scan`+`Path` across the
  64 B–4 KB range; the existing GetPath promise is untouched.
- **Evaluation.** Write the differential first, as the failed attempt did —
  "the differential measured the design's cost in correctness machinery first,
  which is cheaper than measuring it in nanoseconds later" (the same
  On-demand GetPath entry).

### 3. Batch overlap for in-container Decode — stage one behind the drain

- **Source.** parallelism.md:169-172: "What remains available for Decode is
  overlap — stage one of the next batch behind the drain of the current one,
  C++ simdjson's one-worker shape — which hides the index cost, not the
  decode." The shipped prefetch covers top-level batches only:
  `pfLaunch` returns early when a container is open (`len(d.tstack) > 0`,
  stream_prefetch.go:83).
- **Value.** Hides the index cost of the next element batch behind the current
  one for the 10 GB-array shape. The decode itself stays serial by contract
  (stream_parallel.go:17-22) — this is overlap, never fan-out.
- **Gate.** The serial-state contract must hold byte-for-byte (the staged
  results chain); `Decode`-only streams measure on the existing streaming
  benchmarks; the prefetch's rules carry over — the background task never
  touches the reader, and `fill` remains the join point (stream_prefetch.go:9-17).
- **Evaluation.** Measure the element path's index share first (the top-level
  prefetch measured 1,450 → 1,974 MB/s, parallelism.md:147-157); if the
  in-container index share is below the noise floor, record that and stop.

### 4. A stage-one kernel for the non-validating word loop

- **Source.** docs/wrong.md, "Splitting the ride-alongs out of the chain loop,
  with the spills as motive": the validated index's word loop "is scalar
  Go against C++ simdjson's stage 1 ... a stage-one kernel is the mechanism
  that changes this number, and it changes it for every operation that builds
  an index." Partly landed: quote parity is `VPCLMULQDQ` on the amd64 vector
  tiers, and the validating non-partial path is the fused `JSONStage1` kernel
  (competition.md:347-350; structural.go:491-528). What remains scalar:
  `Scan`'s word loop (`indexWordsPlain`, structural.go:299-331) and partial
  mode, which keeps the Go loop because the kernel does not speak its error
  notes (structural.go:493-494).
- **Value.** `Scan`'s cost is the fastest thing in the library, but the Go
  word loop is ~72 % of stage one's own time (competition.md:343-345) — the
  ceiling is real and applies to every Scan-based consumer.
- **Gate.** Bit-identity with the serial path on the existing differential
  (parallel_index.go:13-15 is the standing bar); kernel guard thresholds must
  not silently route short inputs to the Go reference (wrong.md, "A kernel
  call below the kernel's own threshold"); bench gate plus `Scan` rows.
- **Evaluation.** Disassemble `indexWordsPlain` and count instructions first;
  if the loop is already at its floor like the number scanner was
  (wrong.md's uint-cursor entry), record that rather than building.

### 5. Out-of-order streaming completion — held, not promised

- **Source.** parallelism.md:142-145: head-of-line blocking is real (one slow
  chunk stalls every later result) and out-of-order completion with reordering
  "is available and untried, and it is also more machinery than the problem
  has yet been shown to need."
- **Status.** Held. It needs a measured case where one slow record in a batch
  costs more than the reordering machinery; none is recorded. Do not build
  speculatively.

### 6. jsonv2 — monitoring, not code

- **Source.** competition.md:92-99: Go 1.27 intends to make the jsonv2 engine
  the stdlib default (golang/go#79788); v1-via-v2 closes the stdlib-column
  margins from ~8× to 2–3×, and the native v2 API is measured separately
  (`make bench-v2`).
- **Action.** Re-run `make bench-v2` when the toolchain moves; the README's
  stdlib columns already say which engine they mean (README Performance).
  Nothing to build — but the competitive tables rot if the engine change is
  not re-measured before it lands.

### 7. Bulk validation in the index pass — CLOSED, and left here as the record of why

**This is not an open candidate and must not be attempted from this section.**
It was written as a reopening and its own body then closed it twice over: the
new evidence is "about the SIZE OF THE PRIZE, not the cost of the fix", which
is exactly what `validTokens` had already killed, and the closing prose says
"That CLOSES candidate 7 rather than reopening it". A closed idea sitting in
the open list is how it gets built a third time.

Its row is in the closed-by-measurement table below. What follows is kept
because the reasoning is the useful part.

- **Status.** Not a fresh candidate. The scalar form of this idea was built and
  measured and lost, and the entry recording that is "Validating the document
  once instead of per skipped field" in wrong.md. Anything here has to beat it.
- **What was already measured.** `validTokens` once over the whole document,
  then a bracket-jump skip: **396,971 ns against the descent's 355,662, 11.6%
  slower.** The reason is not incidental — the mask walk costs ~132 µs over the
  whole document, the descent ~90 µs over the ~70% of it a struct skips, and
  per byte the two are within 2%. Validating 100% of the bytes to avoid
  validating 70% of them does not pay at scalar speed.
- **What the selectivity sweep adds.** Not the existence of the cost, which was
  known, but its shape as selectivity moves: 24% at width 32, 40% at 128, 52%
  at 512 of a jumping decode (19/28/34% of the strict decode). The tax grows
  with the fraction skipped, which the single twitter measurement could not
  show. See the wrong.md entry for the table and its three runs.
- **The mechanism difference is real; it is not new evidence.** Fusing the
  check into the AVX-512 index pass — number and literal syntax as masks,
  alongside the structural and in-string masks already computed — is a
  different cost structure from a second scalar walk, and `validTokens`'s
  killing argument was a per-byte comparison between two scalar walks. But
  CLAUDE.md's rule asks for new evidence, and the selectivity sweep is evidence
  about the SIZE OF THE PRIZE, not the cost of the fix.
- **Two measurements of that cost structure already exist, both negative.**
  wrong.md "The fused Valid kernel, everywhere, and the number-walls it lost":
  one fused kernel doing classification, escapes, quote parity, control check,
  escape validation *and* the grammar walk with masks never leaving registers
  won string- and structure-heavy shapes by 14–47% and **lost the number-dense
  ones by 17–50%**, because it "computes five predicate masks and a parity
  chain for blocks whose grammar content is three numbers and their commas".
  It ships only behind a router. And wrong.md "Fusing validation into the copy,
  which the profile said was 44%": +1.5% to +2.4%, worse — "fusing saves the
  call and the second walk, not the checking". This candidate proposes adding
  NUMBER masks, and number-dense content is exactly where the first one already
  loses by up to 50%.
- **It must also handle COMMAS, which the Action here originally omitted.**
  Four of the six cases the index misses are comma faults — three trailing
  commas at assorted depths and a doubled comma ("two of the three" here was
  written against the fifteen-case fixture; the measured list is the six in
  skip_validation_test.go), and
  `structSet` is `"{}[]"` (structural.go) — commas are deliberately not indexed
  and that has its own record behind it. Number and literal syntax alone would
  ship a jumping skip that accepts `{"junk":[1,2,]}`, which
  `TestAMalformedValueInAnUnwantedFieldIsStillRejected` and
  `TestAMalformedExcessArrayElementIsStillRejected` both refuse.
- **The bar, PER BYTE and over the corpus** — not as a percentage of one
  synthetic fixture. "Under 24% at width 32" was the first version of this and
  it is wrong four ways: 24% is a fraction of a fixture whose skipped values
  are a quarter numbers by construction; the target moves (24% at width 32,
  52% at 512, so a kernel clearing it at one fails at the other); the killing
  entry's own bar was per byte, which is content-independent, and dropping that
  framing is what made the original conclusive; and the comma and colon grammar
  is REQUIRED for a jumping skip, so a prototype that checks only numbers and
  literals can clear the stated bar and still not permit one.
- **Start with a measurement that needs no new code.** `JSONStage1`
  (structural.go:502) already computes escapes, quote parity, the in-string
  mask, counts, the control check and the escape worklist. Its per-byte cost
  across the twelve-corpus sweep is the cost term this candidate says is
  unmeasured, and it is measurable today.
- **A stop condition, now measured rather than estimated.** The jumping decode
  was built (three `strictSkip` branches → `skipValue`) and timed: 9041 ns
  against goccy's 8707 at width 512, **3.8% behind, not 11–12%**. So the whole
  prize is 13694 → 9041, and any fused pass has to come in under 4653 ns to
  be worth anything at all. `Valid` on that document costs 9582.
- **Caveat on the target.** goccy accepts 9 of the 10 malformed documents in
  the twelve-document table — every one but a misspelled literal; the other
  two rows are valid-to-stdlib controls that everyone accepts. It bounds what a correct skip could
  cost, not what one does. Against libraries that honour `encoding/json`'s
  contract this package was the fastest on this shape in the recorded run:
  sonic 2.10× slower, stdlib 4.28× slower. The run was not verified quiet;
  JSON-V1-03/05 must reproduce it before either ratio is citable.

### 8. `numberDense`'s alphabet — a shipped router that reads a bracket as a number

- **Source.** wrong.md "The router that reads a bracket as a number".
  `numberDense` (valid.go:65-71) counts `"0123456789.+-eE,[]"`, so a document
  made only of brackets scores 100% number-ish and is routed away from the
  fused kernel. Measured on array-nested fixtures: 2× slower than stdlib and
  3.6× slower than sonic, 6.34 ns/byte against 0.98 on the object form. The
  fixture is `arrDoc` in bench/selectivity_test.go, with `BenchmarkArrayDepth`
  and `BenchmarkArrayDepthValid` — written into the tree 2026-08-22, having
  previously been built by hand for the table and thrown away, so the numbers
  above could not be re-run for as long as they have been quoted here.
- **Why it is not a one-line fix.** `,`, `[` and `]` are in the set because
  canada and mesh are arrays of numbers and those characters are most of what
  sits between their digits. Dropping them may reclassify the very corpora the
  router exists to protect, straight into the 17–50% loss.
- **Action.** Sweep the predicate's alphabet and threshold over the twelve
  corpora plus bracket-dense and comma-dense synthetics, on a quiet machine,
  and pick the split that loses nothing. A predicate that separates two known
  families is not the same as one that classifies an arbitrary document.

## Closed by measurement — do not revive without new evidence

**This table's job is to be COMPLETE, AND IT IS NOT.** Candidate 7 was written
as a fresh idea because the measurement that had killed it was in wrong.md and
not here, and one row was added when that was found. A later review found ten
more killing measurements missing, listed below.

How the rows got here: six were added in one pass — the escape-check kernel,
the unrolled `appendUint` blocks, the scalar-instead-of-vector "skip", the
bracket-cursor step, the ride-along split, and the tape — then four more — the
escape scan's nine attempts, the escape kernel on the HTML set, the
bracket-kind derivation and the fused continuation — then two more, whitespace
skipping and the trained-predictor sort. The live row count is in the gated
block below.

**THE TWO FIGURES THAT USED TO OPEN THIS PARAGRAPH ARE UNRECOVERABLE, AND
DATING THEM AS HISTORICAL WAS NOT A RESOLUTION.** It said `docs/wrong.md`
carried **72** `##` entries of which about **46** recorded a killed idea, with
this table at **21** rows. The docs/wrong.md entry "The 1.66x behind goccy
that was goccy not doing the work" says **68**, **~45**, **22** — its own
count of the same three things. Both files only grow, so a state with
more entries cannot have fewer rows, and (72, 21) cannot follow (68, 22).
Neither pair is derivable from a commit: across every commit that touched
`docs/wrong.md` the entry count runs 4 to 65, this table is 10 rows at HEAD,
and the tree today is the entry count in the block below — **no commit ever
had 68 or 72 entries.** Both pairs are undated counts of uncommitted
intermediate states of one working tree, taken in different sessions. Marking
one of them "historical, and dated" made an irreconcilable number authoritative
by formatting, which is the rot this section is about happening inside the
section about it.

**The entry counts themselves do reconstruct.** The uncommitted insertions into
`docs/wrong.md` add no `##` headings mid-file, so the entries beyond HEAD's 65
sit in the appended tail in order: 68 is HEAD plus the first three appended and
72 is HEAD plus the first seven, both reachable by truncating the file at a
heading. The sentence that says 68, in the entry "The 1.66x behind goccy that
was goccy not doing the work", sits inside the 69th entry — the count
immediately before its own heading was appended. This table's
checkpoints are 10, 11, 21, 27, 31 and 33, so 21 is one of them and 22 is not;
22 can only be a mid-pass state one row into the six-row pass that ended at 27.
**What cannot be recovered is which count went with which row total in which
session**, and that is what `docs/wrong.md` records under "A label pinned apart
from what it measures". Neither pair is restated as fact here. The live numbers
are the three in the block below, which `docs_counts_test.go` reads out of the
files on every `go test ./...`.

**HOW MANY ARE STILL MISSING IS NOT A SUBTRACTION, and an earlier version of
this sentence made it one.** Reproducibly, on the tree today:

	## entries in wrong.md                          95
	entries whose body carries a loss word          54
	  (reverted / regression / slower / lost /
	   Removed whole / not used / did not move)
	rows in this table                              33

An entries-minus-rows subtraction is NOT the number of
missing ideas either way, because one row covers
several entries: the quote kernel has four entries and two rows, the escape
scan has two entries and one. Counting entries against rows compares different
units, which is how "roughly 23" and then "roughly 13" both got written down
without either being derived.

What can be said: every entry carrying a loss word should be reachable from
this table through some row, and a sweep for entries no row cites is the way
to finish it. That sweep currently surfaces three candidates, none of which is
a killed idea — the linker's 8%, the uintptr read, and entry 91, whose two loss
words are a red probe being described (`reverted`) and a shape rejected inside
a comment (`slower`) rather than an idea this repository tried and dropped — so
they are deliberately not rows.

The sentence has been aspirational since it was written, and stating it as fact
is how the gap stayed invisible.

It is kept in the imperative — the table SHOULD be complete — with the count
beside it, so the next reader sees the size of the debt rather than a promise.
Closing it means walking every entry the block above counts as loss-worded and
adding the rest; that is a task, not a sentence. The number was written here as
**45**, which matched neither the gated count nor the historical one nor the
row count, so it is a pointer now and not a figure. A record nobody can
enumerate is a record that only stops the ideas somebody happens to remember.

| idea | killing measurement | record |
|---|---|---|
| fused quote/escape-emission kernel (sonic's reservation writer) | three attempts, all regressions; row terminal by decomposition | wrong.md: "The quote kernel..." ×3, "The small-Marshal row, decomposed to its end" |
| small-document scalar index builders | one-pass and fused-mask builders lose at every size ≥ 50 B | wrong.md: "A second index builder", "Fusing the five mask calls" |
| index-free decode (goccy's scanner core) | 4–5× slower on every corpus, including the one it was for | wrong.md: "Decoding without the index" |
| pseudo-structural/token indexing (C++ simdjson) | 2.7× slower; index outgrew the document | wrong.md entry 2 |
| delta-encoded positions (minio) | incompatible with navigation; binary search needs random access | competition.md:123-139 |
| on-demand GetPath with the validity promise | killed by its own differential | wrong.md: "On-demand GetPath" |
| whole-document UTF-8 pass for any-decode | wash at best, +3.4 % on citm | wrong.md: "One whole-document UTF-8 pass" |
| validate once up front, then bracket-jump the skip (scalar `validTokens`) | 396,971 ns vs the descent's 355,662 — 11.6 % slower; per byte the two walks are within 2 % | wrong.md: "Validating the document once instead of per skipped field". Its absence from this table is how candidate 7 came to be written as if it were new |
| fused Valid kernel applied everywhere (no router) | +14–47 % on string/structure shapes, **−17 % to −50 % on number-dense** ones; ships only behind `numberDense` | wrong.md: "The fused Valid kernel, everywhere, and the number-walls it lost" — bears directly on candidate 7 |
| fusing UTF-8 validation into the copy kernel's block loop | +1.5 % to +2.4 %; "fusing saves the call and the second walk, not the checking" | wrong.md: "Fusing validation into the copy, which the profile said was 44%" |
| three techniques lifted from the fast libraries | each was fewer instructions and each was slower | wrong.md: "Three techniques taken from the fast libraries, none of which transferred" |
| zero-copy string views off an owned input copy (sonic's) | gsoc +28 %, 5.99 → 8.26 MB | wrong.md: "Zero-copy string views off an owned input copy" |
| presizing the any-decode maps | +12 %; the counting walk costs more than the growth it avoids | wrong.md: "Presizing the any-decode maps" |
| removing `matchBracket` from the struct loop | −14 % on citm, after the same surgery won twice on arrays | wrong.md: "Removing matchBracket from the struct loop" |
| windowing stage one to keep the document in cache | flat sweep; 5.83 IPC, not memory-bound — and it HAD worked in simdcsv | wrong.md entry 1 |
| sorting a permutation instead of the pairs, to fit L1 | 30–43 % slower at every size | wrong.md: "Sorting a permutation instead of the pairs" |
| an itoa kernel, and the forward-emission rewrite | both a wash before they start; the batch form lives in simd | wrong.md: "The itoa kernel, and the forward-emission rewrite" |
| `appendQuoted`, five attempts and a sixth with the call moved | five regressions, then the same result | wrong.md: "Five attempts at appendQuoted", "The sixth attempt" |
| any-decode arena (SlicePool-style) | already shipped as `anySlab`/`f64buf`/`carveAny` | simdjson.go:163-179; wrong.md tape entry closes the walk, not the arena |
| per-chunk streaming goroutines, no offsets, no cancellation (minio) | shipped with all three defects fixed | lines_par.go:6-31; parallelism.md:129-141 |
| lazy path indexing as the first-query fix | superseded — `GetPath` indexes with Scan; gjson is ahead nowhere | lazy-paths.md:88-107 |
| escape-check kernel (O(64) classify) | gsoc Valid 531-546 us, **+17%** against the O(popcount) iterate it replaced | wrong.md: "The escape-check kernel: O(64) classify loses to O(popcount) iterate" |
| unrolled eight-digit blocks in `appendUint` | reverted; the divide chain was not the cost, and the sweep table says where the time is | wrong.md: "Unrolled eight-digit blocks in appendUint: the divide chain was not the cost" |
| replacing a vector pass with a scalar one to "skip work" | **3-4% SLOWER**, three interleaved rounds — pure-ASCII strings are 95% of the corpus and the vector pass already handles them | wrong.md: "Replacing a vector pass with a scalar one to 'skip work'" |
| stepping the bracket cursor past a leaf's closer | canada 2,682 -> 3,203 us, **+19% every round** | wrong.md: "Stepping the bracket cursor past a leaf's closer" |
| splitting the ride-alongs out of the chain loop | **+13.3% instructions, +16% cycles** | wrong.md: "Splitting the ride-alongs out of the chain loop, with the spills as motive" |
| a tape of entries instead of a re-walk | twitter +5.7%, citm +4.2%, canada +12.8%, gsoc -1.4% — the re-walk was never the cost | wrong.md: "The tape: entries instead of a re-walk, and the re-walk was never the cost" |
| the escape scan, nine attempts at it | `cleanRun` is **44%** of a stdlib-compatible encode and has not moved across nine attempts, nine losses | wrong.md: "The escape scan resisted seven attempts, and here is the shape of all of them", "Five attempts at appendQuoted, five regressions" |
| the escape kernel over every string in the document | **4% slower** the first time, and lost a second time on the same set for a different reason | wrong.md: "The escape kernel loses on the HTML set twice, for different reasons" |
| deriving the bracket kind from masks | **32% slower** — and the A/B script that first said otherwise was itself the finding | wrong.md: "Deriving the bracket kind from masks, and an A/B script that lied" |
| the fused kernel on the continuation after an escape | MarshalStruct/ours **+2.1%**, MarshalStruct/MarshalTo **+4.4%** | wrong.md: "Using the fused kernel on the continuation after an escape" |
| optimising whitespace skipping further | `skip` is **25.5% cumulative** of a citm parse and already near its floor — the remaining time is the stepping itself, not overhead around it | wrong.md: "Whitespace skipping is a quarter of a parse and near its floor" |
| trusting a single-shape sort microbenchmark | `sortPairs` measured **2,855 ns** against `slices.SortFunc`'s 6,224 — on one permutation, with the predictor trained; the advantage is the fixture, not the algorithm | wrong.md: "A sort benchmark that measured a trained branch predictor" |

## API and release maturity

- **Status (snapshot, verified 2026-08-13 on branch `docs/v120-documentation`).**
  Pre-1.0. Latest local tag v0.6.0; latest published GitHub release v0.2.0;
  API remains pre-1.0. README Status is the canonical current status — this
  roadmap's release facts are a dated snapshot and defer to it for current
  truth.
- **Release gates.** `make verify` (minus the known nested-module blocker,
  see verification.md), `make bench-check` on an idle machine, `make test-cross`
  for arm64/s390x/ppc64le, and `make fuzz` — "both of which are a maintainer
  running make bench-check and make test-cross before a release"
  (.github/workflows/ci.yml:6-8). No release without a recorded baseline
  re-run and a `bench-agree` pair.
- **1.0 candidates**, to be taken up only after the API has been stable across
  a release cycle: freezing the documented surfaces in the LLDs; deciding the
  `Number`-alias question (compat.go:26-29); and the release checklist above.
- **Architecture coverage gate.** Any new exported surface ships with an LLD
  update or a new LLD in docs/lld/, a verification.md entry if it has gates,
  and a roadmap update if it changes an open candidate — a surface without a
  contract document is not done.

## Evaluation order

The candidates above are listed by the size of the documented opportunity, not
by commitment. Before any of them, run the sweep first: the v0.4.0-cycle wins
came from unmeasured shapes, not from tuning measured ones (CLAUDE.md). Each
candidate's evaluation ends in either a shipped change or a wrong.md entry —
an idea that cost a measurement but not an entry has not been evaluated.

**Two axes of that sweep have now run**, and neither produced a change to
make; both produced corrections, and the depth one produced three in a row.

SELECTIVITY — how much of a document a struct skips — read as 1.66–1.83×
behind goccy, and that reading is now retracted: **goccy does not validate
what it skips.** Twelve documents — ten malformed, two valid controls — the
fault, where there is one, inside an unnamed field: this package matches
`encoding/json` on all twelve, sonic on all twelve, goccy on three (of the
ten malformed, on one). Against the libraries that honour the contract, this
package was fastest on this shape in that recorded run — sonic 2.10× slower
and stdlib 4.28× slower at width 512. Those ratios are not citable until the
quiet re-measure below.

The price of the contract was then measured directly, by mutating the three
`strictSkip` branches to `skipValue` (unsound; it is what makes the FOUR
documents that only the validating skip rejects pass — "nine" was the
goccy-accepts count from another table, reused for a different quantity):
13694 → 9041 ns, −34.0%, against goccy's 8707. So on equal semantics the gap
is 3.8% ON THAT RUN. The other run of the same comparison, in wrong.md, gives
11% against a goccy figure 4% different; neither was taken on a
verified-quiet machine and a re-measure is owed.

That CLOSES candidate 7 rather than reopening it, and closes it from the
other side: validate-once-then-jump costs 9582 ns of `Valid` to save 4653 ns
of descent. See wrong.md, "The 1.66x behind goccy that was goccy not doing
the work". No new candidate came out of it: a grammar check over the index's
entries instead of the skipped bytes has nothing to walk, because `structSet`
is `"{}[]"` and three of the four faults a jump misses are about colons and
commas the index does not record. That leaves candidate 7 CLOSED, with a smaller prize than it was carrying —
34%, not 66% — and a cost already measured as larger than the prize.

It also corrects the sentence above it: "three of the four faults a jump
misses" was written when the fixture held four. Measured on the tree, the
jumping skip is missed by SIX of nineteen — a trailing comma, the same one
deeper, a bad number at depth 3, a double comma, an object trailing comma and
a missing colon — and every one is a comma, a colon or a number's syntax, none
of which `structSet` records. The conclusion holds; the count did not.

DEPTH looked flat decoded to `any`, because that row measures the allocator.
The replacement row, `BenchmarkDepthValid`, was written up as "25× faster than
goccy" — and **`goccy.Valid` decodes into `interface{}`** (json.go:352), so
that column was a decode against three validations. What survives is: we pass
sonic from depth 64 and are 2.25× faster than stdlib at depth 256. Then the
same depths built from ARRAYS invert it — we are 2× slower than stdlib and
3.6× slower than sonic, because `numberDense` (valid.go:65-71) counts
`,[]` as number-ish and routes a bracket-only document away from the fused
kernel. See the wrong.md entry; the router misfire is a candidate of its own.

The transferable part is not about sweeping. It is that **a comparison is only
as good as your knowledge of what the other side's function does**, and that a
fixture's result can depend on something other than its stated axis — here the
alphabet rather than the nesting. Axes still unswept: documents that are one
very large string, objects with far more keys than any struct declares *and*
long keys, and `Marshal` across the twelve corpus shapes rather than the three.

## Production readiness

Snapshot 2026-08-24: maturity R2 -- the v0.7.0 tag exists; README release
identity remains stale and is owned by JSON-V1-06. The v0.8 candidate is the
large dirty stabilization tree (family design record, Section 5.1 snapshot).
The dirty candidate is preserved in full -- the pre-plan baseline has 34
modified and 10 untracked candidate paths, and the readiness plan is the
additional wave-0 governance artifact.

The remaining v0.8-to-v1 gaps are recorded in the
[readiness ledger](plans/2026-08-24-simdjson-v1-readiness.md):

- stabilizing the v0.8 candidate from the dirty-tree state as it stands,
  commit-independently;
- regenerating the benchmark snapshots and figures from the recorded dirty
  candidate on a quiet host, with provenance;
- recording exactly what the candidate changes in `RegisterEncoder`
  behavior, error taxonomy, and stdlib compatibility, including the map-key
  distinction;
- the full timed gate set and a quiet `benchcheck -maxload 1` against the
  stored baseline; then the separately authorized v0.8 tag and changelog;
- the compatibility freeze held through a patch cycle before the v1.0 path
  proceeds;
- workload-backed ecosystem-gap decisions against the named Go, C++, and
  Rust peers.

The ledger alone owns task IDs, states, evidence and exits.

## Benchmark re-measurement, opened 2026-09-06

The README's tables come from `docs/bench/compare-2026-08-08.json`. Two newer
snapshots are committed and not cited, both taken on the Go version the root
module now requires.

The `Marshal large` ranking was removed from the README because it holds on the
cited snapshot and on neither newer one, and the benchmark moves between them by
more than the noise floor. A second sentence, claiming the `ours` column beat
every library but goccy at every size, was removed because it was false on the
cited snapshot's own table. Both are in
[archive/benchmark-snapshots.md](archive/benchmark-snapshots.md) with the
numbers; the two matching pins were dropped from `readmeProseClaims`.

Repointing the README needs a fresh snapshot taken under
[verification.md](verification.md)'s discipline, every table re-derived from it
in the same commit, and the figures re-rendered to match.
