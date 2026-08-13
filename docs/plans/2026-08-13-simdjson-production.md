# simdjson production — implementation plan

> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task.

**Goal:** Move the roadmap's open candidates through measurement-first evaluation in bite-sized tasks, holding every gate green and recording every outcome — shipped changes land with tests, and dead ends land in docs/wrong.md. Nothing here promises a win: each task's first deliverable is the instrument that would show the win if it existed. Task 0 — the shape sweep — runs before any candidate work, per the sweep-before-tuning policy in CLAUDE.md and the roadmap's evaluation order.

**Architecture:** One package (`simdjson`) over the two-stage index; the candidates touch `structural.go`/`scan.go` (chunk base, stage-one kernel), `stream.go`/`stream_prefetch.go` (batch overlap), `path.go` (GetPathTrusted); measurement uses the existing gate (`tools/benchcheck`, `testdata/bench/`), the comparison harness (`bench/`), and the disassembly workflow; evaluation discipline is in `docs/verification.md` and CLAUDE.md.

**Tech Stack:** Go 1.26.5+, `github.com/sebishogun/simd v1.20.0` (kernels), the existing `make` gates, `perf stat -e instructions:u,cycles:u` below the 8.3% floor.

**Design doc:** `docs/plans/2026-08-13-simdjson-production-design.md`.

---

## Standing rules for every task

- **Tests first.** Write the failing test (differential or contract) before the change; watch it fail; then implement.
- **Disassemble before hypothesising** about performance: `go test -c -o /tmp/x.test .` + `go tool objdump -s 'pkg\.fn' /tmp/x.test`.
- **Interleaved A/B, minima, quiet machine** (load < 1 for the whole run); `perf stat -e instructions:u,cycles:u` when a delta is below the 8.3% floor; never compare across sessions.
- **Gates bare, or `set -o pipefail`** — never `make x | tail`.
- **Outcome rule:** each task ends by either keeping the change (gates green, bench-check green, commit) or deleting it and recording the measurement in docs/wrong.md. No task ends with the code changed and the record unchanged.
- **Nested-module rule:** no edits to `bench/go.mod`, `tools/go.mod`, `go.mod`/`go.sum`, Makefile, or workflows in this session's scope unless a task says otherwise — the `vet-vs` blocker is documented in docs/verification.md and fixed in its own dedicated change.
- **Bench gates:** `make bench-check` for the root gate; `make bench-agree` before re-recording baselines; `make bench-update` only with a recorded reason.

**Standing scope:** roadmap candidate 5 — out-of-order streaming completion
(roadmap.md "Out-of-order streaming completion — held, not promised") — is
**held, not promised**, and has **no task in this plan**: it needs a measured
case where one slow record costs more than the reordering machinery, and none
is recorded. No speculative work on it; nothing below evaluates it.

---

## Task 0: Sweep for unmeasured shapes before any candidate work

**Goal:** Run the shape sweep first, per the policy "the first move is a
sweep for the unmeasured pair, not a profile of a measured one" (CLAUDE.md;
roadmap "Evaluation order"). No candidate task below starts until this task
has run and its outcome is committed.

**Files:**
- Create: `docs/wrong.md` entry (append-only) if the sweep finds anything
- Possibly create: a new benchmark in the root module or `bench/`, and a new
  task appended to this plan
- Modify: `docs/roadmap.md` only if a sweep finding changes a candidate's gate

**Step 1: Confirm the machine and the gates first.**
On an idle machine (load average < 1 for the whole run): `make bench-check`
(the root gate, eight samples, shuffled) — the baselines must be green before
anything is measured against them. Then run every root benchmark once:
`make bench` (`go test -run '^$' -bench . -benchmem ./...`).

**Step 2: Inventory the measured (operation × shape) pairs.**
Read the committed snapshot (`docs/bench/compare-*.json`), the README's shape
tables, and `testdata/bench/`'s corpus list, and write down which pairs are
measured today: the twelve-corpus shape family, the gate's
twitter/citm/canada, small documents, streaming, editing, paths, cold start,
parallel. The question that found canada-into-struct, `[]float64`,
citm-into-struct, MarshalIndent and SetPath in the v0.4.0 cycle: "what does a
caller do that no benchmark does?" (CLAUDE.md).

**Step 3: Inspect before hypothesising.**
For any candidate pair, check that the shipped API actually supports it
(contract docs in docs/lld/), and where a performance question arises, read
the source and then the disassembly (`go test -c -o /tmp/x.test .` +
`go tool objdump -s 'pkg\.fn' /tmp/x.test`) before writing anything.

**Step 4: Record and decide — commit or stop.**
Any finding — an unmeasured pair worth a benchmark, a shape that behaves
unexpectedly, a contract gap — is recorded first: a `docs/wrong.md` entry
and/or a new benchmark, committed on its own ("docs: record the shape sweep").
If the sweep finds a pair big enough to chase, a task for it is appended to
this plan before the candidates below; if it finds nothing, that negative
result is recorded in the same commit. Candidate selection happens only after
this commit exists — stop here otherwise.

---

## Task 1: Chunk base for the index (roadmap 1)

**Goal:** Evaluate lifting the 2 GiB cap via a per-chunk base, without moving any number below the cap.

**Files:**
- Modify: `structural.go` (`index`, `buildIndexMode`, `buildIndexWhole`/windowed, `matchBracket` consumers), `scan.go`, `simdjson.go` (`matchBracket`), `huge_test.go`
- Modify: `docs/lld/index-and-validation.md`, `docs/roadmap.md` (status line)

**Step 1: Write the failing cap tests first.**
Extend the root `huge_test.go` tests, which are gated on the `SIMDJSON_HUGE`
environment variable and skipped by default (`t.Skip("set SIMDJSON_HUGE=1; ...")`,
huge_test.go:29-30) — not a flag. Add the >2 GiB case so it is exercised when
the env var is set: `Parse` must return the existing error above the cap
today, and must succeed once the chunk base lands. Run with
`SIMDJSON_HUGE=1` under the current code to see the boundary behaviour
recorded. (The `-huge`/`-huge-bytes` flags belong to the bench module's
`TestHuge*` tests — bench/huge_test.go:205, 243 — and are a different lane;
do not conflate the two gating mechanisms.)

**Step 2: Measure the unchanged path.**
Before any code: bench-check green on the current build (control), and `Scan`/`Parse` at 2.1 GiB against the `Decoder` alternative on the same bytes — the number the chunk base has to beat or match (competition.md:360-364).

**Step 3: Design in the source's own terms.**
`pos` stays `int32` relative to `chunkBase[c]` with a handful of 64-bit bases and the entry index where each chunk starts; `matchBracket`'s cursor/gallop/bisect gains the chunk table first (simdjson.go:1029-1063; competition.md:133-139). `match`'s `int32` entry indices cap brackets at 2^31 independently — decide and document whether the chunk base changes that (competition.md:138-139).

**Step 4: Implement with the differential.**
`TestParallelIndexMatchesSerial` and the serial-vs-parallel bit-identity bar (parallel_index.go:13-15) must hold; a one-chunk document (everything below the cap) must take the code path that runs today.

**Step 5: Verify and keep or record.**
`go test ./...`, `go test -race ./...`, tiers, purego, `make bench-check` (the gate is the evidence that the ordinary parse did not move), plus the >2 GiB run. Keep: update the LLD and the README Limits paragraph (the cap text is a source-backed claim; README edits for proven factual corrections are allowed). Delete: record the 2.1 GiB comparison in wrong.md.

---

## Task 2: GetPathTrusted (roadmap 2)

**Goal:** Decide whether a non-validating one-shot path walker beats `Scan`+`Path` below ~2 KB, without touching `GetPath`'s promise.

**Files:**
- Create: `path_test.go` additions or `path_trusted_test.go`
- Modify: `path.go`
- Modify: `docs/lld/index-and-validation.md`, `docs/roadmap.md`

**Step 1: The differential first** — the failed on-demand attempt's own lesson (wrong.md:2191-2193). Write the differential over the airtight subset — scalar terminals, no containers/wildcards in the trusted fast path — asserting Scan's exact looseness: malformed input may give wrong answers but never panics, never reads out of bounds, and never diverges from Scan's structural acceptance (wrong.md:2184-2190). It must fail against a naive forward walker before the walker is corrected.

**Step 2: Benchmark the range.**
Interleaved: `GetPathTrusted` vs `GetPath` vs `Scan`+`Path` on 64 B–4 KB documents, fields at every position (lazy-paths.md's tables are the comparator conventions).

**Step 3: Keep or record.**
If the walker wins: ship behind the new name with the differential green and the README's GetPath section untouched. If not (the SML decomposition says the decode walk, not the index, is the small-doc wall — wrong.md:2225-2247): delete and record with the numbers.

---

## Task 3: Batch overlap for in-container Decode (roadmap 3)

**Goal:** Evaluate one-batch-ahead *index* preparation for the open-container streaming path, which `pfLaunch` currently declines (`len(d.tstack) > 0`, stream_prefetch.go:83).

**Files:**
- Modify: `stream_prefetch.go`, `stream.go` (if the guard moves), `stream_test.go`, `window_test.go`
- Modify: `docs/lld/streaming-and-parallelism.md`, `docs/roadmap.md`

**Step 1: Measure the in-container index share first.** Profile a 64 MB one-array stream (the bench module's huge-array shape, `TestHugeSingleArray` behind the `-huge` flag — bench/huge_test.go:243; at root-module scale the ordinary streaming benchmarks) and price stage one per element-batch; if it is inside the noise floor, record that in wrong.md and stop — the top-level prefetch's 1,450 → 1,974 MB/s (parallelism.md:147-157) does not transfer automatically.

**Step 2: Tests first.** The serial-state contract is the gate: element *k* decodes from element *k−1*'s destination state (stream_parallel.go:17-22). The existing stream tests plus the Token-then-Decode interleavings (wrong.md "Two green fuzzers") must pass unchanged; add a test where the batch boundary lands inside a container at every window size (window_test.go pattern).

**Step 3: Implement overlap only** — index and `scanRoot` of the next element batch behind the current drain, exactly the C++ one-worker shape (parallelism.md:169-172); the background task never touches the reader; `fill` remains the join point (stream_prefetch.go:9-17).

**Step 4: Gate and record.** `go test ./...`, race, stream fuzzers, interleaved streaming benches. Keep or delete-and-record.

---

## Task 4: Stage-one kernel for the non-validating word loop (roadmap 4)

**Goal:** Evaluate a kernel for `Scan`'s word loop (`indexWordsPlain`, structural.go:299-331) — the last scalar stage-one pass now that the validating path is `JSONStage1` (structural.go:491-528).

**Files:**
- Modify: `structural.go`, `scan.go`; the kernel itself belongs to `simd` (its dependency owns kernel generation — README)
- Modify: `docs/lld/index-and-validation.md`, `docs/roadmap.md`

**Step 1: Count first.** Disassemble `indexWordsPlain` and count instructions on gsoc-shaped input; if the loop is already at a floor (the number-scanner precedent, wrong.md's uint-cursor entry), record and stop.

**Step 2: Differential first.** The bit-identity bar (parallel_index.go:13-15) and the serial-vs-parallel contract hold; `-tags purego` and every tier stay green; a kernel guard below the kernel's own threshold must not silently route to the Go reference (wrong.md, "A kernel call below the kernel's own threshold").

**Step 3: Measure.** `Scan` gate rows interleaved, plus gsoc index instruction counts (`instructions:u,cycles:u`). Keep or delete-and-record; partial mode's Go loop stays either way unless the kernel learns its error notes (structural.go:493-494).

---

## Task 5: Release machinery and the vet-vs blocker (roadmap "API and release maturity")

**Goal:** Make `make verify` green again and turn the release checklist into a recorded procedure.

**Files:**
- Modify: `bench/go.mod` (the `go 1.25.0` → `1.26.5` bump — the one permitted dependency edit, in its own dedicated commit)
- Modify: `docs/verification.md` (blocker status), `docs/roadmap.md`, `README.md` Status if the bench-module sentence changes (README Status: "the separate comparison module in bench/ still declares Go 1.25" — a proven factual correction, allowed)

**Step 1:** Reproduce and record the blocker exactly (verification.md holds the current text). **Step 2:** Bump `bench/go.mod`'s directive; `cd bench && go vet ./...` and `cd bench && go test ./...` must pass; `make verify` runs green end to end. **Step 3:** No other dependency or module change rides in this commit.

**Step 4 (separate, gated on Step 2): release checklist run-through.** On an idle machine: `make bench-agree`, `make bench-check`, `make test-cross` (qemu lane), `make fuzz` — and record the run in the release notes template the design record names. No tag and no release is created by this task; that is a maintainer decision after the gates.

---

## Task 6: jsonv2 re-measurement (roadmap 6)

**Goal:** Keep the competitive tables honest across the engine transition.

**Files:**
- Modify: `docs/competition.md` (engine-version notes only if numbers change), `docs/roadmap.md`

**Step 1:** Run `make bench-v2` on the current toolchain; record. **Step 2:** When the toolchain moves (Go 1.27), re-run and diff against the recorded numbers; if the stdlib columns' margins move, the README Performance note and competition.md's jsonv2 paragraph are updated with the new measurements. No code change is expected; a code change found by this task goes back through the roadmap.

---

## Task 7: Roadmap and record maintenance

**Goal:** Close the loop on the session's outcomes.

**Files:**
- Modify: `docs/roadmap.md` (candidate statuses), `docs/wrong.md` (append-only — new entries only), `docs/verification.md` if any gate text changed

**Step 1:** For each task above, mark the roadmap candidate shipped, held, or closed-with-record, with the wrong.md entry number. **Step 2:** Run the full verification battery once more (`go test ./...`, `-race`, vet, tiers, purego, fmt-check, `make verify` after Task 5), plus `git diff --check` and the manual link check. **Step 3:** Commit with a message naming the outcome, or split into per-task commits as the tasks landed.
