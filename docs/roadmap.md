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
  interleaved minima, `perf stat -e instructions:u,cycles:u` below the 8.3 %
  layout floor, and the disassembly before any hypothesis. See
  [verification.md](verification.md) and CLAUDE.md.

## Open candidates

### 1. A chunk base for the index — the route past 2 GiB

- **Source.** competition.md:360-364: "A chunk base for the index, removing
  the 2 GiB limit while keeping the binary search that delta encoding would
  cost. ... a document under 2 GiB has exactly one chunk with base zero, which
  is the code that runs today." Also competition.md:133-139 (why delta
  offsets do not port: this package navigates, `matchBracket` needs random
  access to `pos`). The 4 GiB signedness change was rejected (structural.go:1072-1076);
  the chunk base is the alternative that keeps `int32` positions. Note the
  second cap: `match` holds entry indices in `int32`, capping brackets at 2^31
  independently of byte count (competition.md:138-139).
- **Value.** Lifts a documented limit whose current answer — `Decoder` — is a
  different API with different cost. C++ simdjson caps at 4 GB and calls it
  documented (competition.md:166-172). Worth doing only if whole-document
  users above 2 GiB exist and the cost to everyone else is nil.
- **Gate.** Bench gate must not move on the three corpora (a one-chunk
  document is the code that runs today — the change must be invisible below
  the cap); a `huge_test.go`-style env-gated test parses a >2 GiB document;
  error text for the still-too-big case stays the `Decoder` pointer.
- **Evaluation.** Build the chunk table, then measure `Scan`/`Parse` at 2.1 GiB
  against the `Decoder` alternative on the same bytes; record in wrong.md
  either way.

### 2. GetPathTrusted — the on-demand walker, without the promise

- **Source.** wrong.md:2172-2197: the forward walker was killed by its own
  differential because `GetPath`'s documented contract promises `Invalid` for
  a document that does not parse, which forces the walker to reproduce Scan's
  exact structural acceptance — "Each fix converged the walker toward the cost
  of the Scan it existed to skip." The entry ends: "A future GetPathTrusted
  with Scan's documented looseness could revisit this; GetPath itself cannot."
- **Value.** The sub-2 KB case, where Scan's mask passes and Doc setup cost
  more than a forward walk. The SML fixture decomposition (wrong.md:2225-2247)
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
  which is cheaper than measuring it in nanoseconds later" (wrong.md:2191-2193).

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

- **Source.** wrong.md:2268-2274: the validated index's word loop "is scalar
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

## Closed by measurement — do not revive without new evidence

| idea | killing measurement | record |
|---|---|---|
| fused quote/escape-emission kernel (sonic's reservation writer) | three attempts, all regressions; row terminal by decomposition | wrong.md: "The quote kernel..." ×3, "The small-Marshal row, decomposed to its end" |
| small-document scalar index builders | one-pass and fused-mask builders lose at every size ≥ 50 B | wrong.md: "A second index builder", "Fusing the five mask calls" |
| index-free decode (goccy's scanner core) | 4–5× slower on every corpus, including the one it was for | wrong.md: "Decoding without the index" |
| pseudo-structural/token indexing (C++ simdjson) | 2.7× slower; index outgrew the document | wrong.md entry 2 |
| delta-encoded positions (minio) | incompatible with navigation; binary search needs random access | competition.md:123-139 |
| on-demand GetPath with the validity promise | killed by its own differential | wrong.md: "On-demand GetPath" |
| whole-document UTF-8 pass for any-decode | wash at best, +3.4 % on citm | wrong.md: "One whole-document UTF-8 pass" |
| any-decode arena (SlicePool-style) | already shipped as `anySlab`/`f64buf`/`carveAny` | simdjson.go:163-179; wrong.md tape entry closes the walk, not the arena |
| per-chunk streaming goroutines, no offsets, no cancellation (minio) | shipped with all three defects fixed | lines_par.go:6-31; parallelism.md:129-141 |
| lazy path indexing as the first-query fix | superseded — `GetPath` indexes with Scan; gjson is ahead nowhere | lazy-paths.md:88-107 |

## API and release maturity

- **Status (snapshot, verified 2026-08-13).** Pre-1.0. Latest local tag v0.6.0;
  latest published GitHub release v0.2.0; API remains pre-1.0. README Status is
  the canonical current status — this roadmap's release facts are a dated
  snapshot and defer to it for current truth. The branch this roadmap sits on
  is `docs/v120-documentation`.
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
