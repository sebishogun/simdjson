# Working on simdjson

This file is the standing brief for agents and humans working in this
repository. It is self-contained; CLAUDE.md carries the same rules from the
Claude-specific angle and must not disagree with this file.

## Core tenets: performance-aware programming

**These are the core tenets of this codebase. Read them before writing a line.**

The stance is Casey Muratori's: *performance-aware programming*. Not
"optimization" as a phase that happens after the code works — knowing roughly
what the machine will do with what you write, while you write it. The
alternative is not "clean code that gets optimized later"; it is code whose
shape forecloses the fast version, and the rewrite costs more than thinking for
five minutes did.

Two ideas underneath everything below:

- **Know the order of magnitude before you type.** How many times does this run
  — once, per request, per row, per element? What does one iteration touch?
  Nobody needs a cycle count; everybody needs to know whether they just wrote
  something that runs 200,000 times and allocates.
- **The machine is not an abstract machine.** It has caches, a prefetcher, wide
  registers, and many cores. Code that pretends otherwise leaves 10-100x on the
  floor, and no amount of later profiling recovers a layout decision.

**How the tenets relate.** They are not a list of independent good ideas. The
data-layout ones exist to make the bulk operation POSSIBLE:

    struct-of-arrays + grouped lifetimes + zero per-element allocation
        -> contiguous, uniformly-typed arrays
            -> the kernel can run at all
                -> SIMD, and the parallel shard boundaries come free

You cannot vectorize an array-of-structs: the lanes are not adjacent. You
cannot vectorize a slice that is really a graph of separately-allocated
objects. You cannot keep a kernel fed if every element costs an allocation.
So struct-of-arrays, arenas and lifetime grouping are not housekeeping to do
after the fast path works — they are the precondition for the fast path
existing, and the reason a layout decision made carelessly cannot be recovered
by profiling later.

Read the sections in that order, and design in that order.

### 1. Zero allocations wherever it is possible at all

Not "few" — zero, on any path that runs per element, per record, per row or per
request.

The checklist, in the order it usually pays:

- **Nothing per-element or per-record that can be per-batch.** A `map` built
  per record, a `fmt.Sprintf` per line, a `[]byte`->`string` per field: at 200k
  records those are 200k allocations and 200k pieces of GC work. Reach for a
  byte scan over the fixed shape instead of a reflective decode into a map.
- **Size every slice and map you can size.** `make([]T, 0, n)` when n is known
  or estimable. Growing from nil reallocates and copies the whole thing at
  every doubling.
- **Reuse the caller's buffer.** Append into a supplied `[]byte`, compact in
  place when the write cursor provably trails the read cursor, take a `dst`
  parameter rather than returning a fresh allocation.
- **Do not scan twice.** If a later stage already parses the data, do not
  validate it fully first — do the O(1) structural check and let the one place
  that parses report the rest.
- **Escape analysis is part of the design.** A pointer stored in an interface,
  a closure capturing a local, a returned slice of a local array: each forces a
  heap allocation. `go build -gcflags=-m` says which.
- **Prefer a wider type to a pointer chase.** An index into a slab beats a
  pointer when the slab is contiguous — it is smaller, it does not escape, and
  it keeps the array vectorizable.

Verify with `-benchmem`. `0 allocs/op` is a target you can actually hit on a
hot path, and worth stating in the doc comment when you hit it.

### 2. Think about the data, then the code

Muratori's central point, and the one most often skipped. The layout of the
data decides the speed; the instructions are usually a detail.

**Struct-of-arrays over array-of-structs** for anything scanned columnwise. A
filter that reads one field should stream that field's array, not stride
through whole records pulling in fifteen fields it does not want. This is the
single highest-leverage decision in a columnar store, and it is made when the
type is declared, not later.

**Group lifetimes; allocate them together.** Objects born together and dying
together belong in one allocation. A per-request arena — one buffer that
everything for that request is carved out of, released in one move when the
request ends — replaces thousands of individual allocations and frees with a
single pointer reset. It also gives locality for free: everything the request
touches is contiguous. Where the lifetime is per-batch, per-group or
per-connection instead, the same applies at that scope. The rule is that the
allocation boundary should match the lifetime boundary; when it does not, you
get either leaks or a per-object free.

**Use the whole cache line.** Touch it once and consume all of it. Block a pass
to fit L1/L2 rather than striding across a large array repeatedly. Keep hot
fields adjacent and cold fields elsewhere so a line carries only what the loop
reads. Watch for false sharing when threads write adjacent words.

Locality is a hypothesis to check with perf counters, not a rule to apply
blindly: windowing won in simdcsv and did nothing in simdjson.

### 3. Do the work in bulk — use SIMD

This family exists for it. Whole-slice work goes through the kernels, not a
hand-written scalar loop. Where no kernel exists for the shape, say so
explicitly rather than quietly writing the scalar loop and leaving it.

Check the dispatch actually reaches the kernel at runtime: every complex kernel
in `simd` was dead code from v1.14.0 to v1.20.0 because nothing walked the
tables the runtime indexes.

A per-element function call defeats vectorization outright — measured at 11
extra instructions per element, a 2.56x ratio. If the API shape forces one, the
API shape is the bug.

### 4. Don't do the work at all

The fastest code is the code that does not run. Prune before you decode: a
bloom filter that rejects a group, a time window that skips a block, a column
never materialized because nothing asked for it. simdlogs' rare-needle path
beats a full scan by rejecting groups without decoding them, not by decoding
faster.

Hoist invariants out of loops. Compute once what does not change. Do not scan
twice — if a later stage already parses the data, do the O(1) structural check
and let the one place that parses report the rest.

### 5. Multi-threaded where it is beneficial

And only there. Parallelism pays when the work per shard clears the
coordination cost; below that it is slower and less predictable.

Shard on a boundary the data already has (groups, blocks, row ranges), give
each worker its own output buffer, merge once. Never share a mutable buffer
between goroutines without saying so in the doc comment. `-race` is a gate.

### 6. `sync.Pool` is the last resort — and it has to be correct

Reach for it last. Most allocation wins are a size hint, an arena, or a
caller-supplied buffer: free at runtime, no correctness hazard. A pool costs
Get/Put, a miss allocates anyway, and it introduces a class of bug the others
cannot have.

When a pool IS the right answer, these are not optional:

- **The buffer must be fully overwritten before anything reads it.** A pooled
  buffer arrives holding a PREVIOUS request's data. If any path reads an
  element it did not write, that request's data is silently served to this one
  — a correctness bug, cross-request data leakage, not a performance one. Know
  the property holds and say WHY in the doc comment; do not assume it.
- **Prove it with a poisoning test.** Fill pooled buffers with a value that
  cannot occur, then assert the pooled result equals the unpooled result
  exactly. Write that test FIRST. This is the only thing that catches the bug,
  because the unpooled path zeroes and therefore hides it.
- **Ownership must be unambiguous.** A pooled buffer must not escape into a
  returned value, be captured by a goroutine that outlives the Put, or be
  aliased by a slice the caller keeps. Returning a slice of a pooled array is a
  use-after-free in all but name.
- **Put back exactly what you took**, reset to a known state, once. A double
  Put hands the same array to two callers at the same time.
- **Pool a pointer, not a slice.** A `[]T` placed in an `any` allocates on
  every Put, which is the cost the pool exists to remove.
- **Sizing is part of the contract.** A pool of mixed sizes either wastes the
  large buffers or reallocates on the small ones; decide which and say so.
- **Testing note:** `sync.Pool.Put` drops the value at random one time in four
  under `-race`, so any test asserting reuse across a single round trip is red
  a quarter of the time. Assert reuse within a few attempts, not on a
  particular one.

### Then measure

These tenets are where to start, not a substitute for the benchmark.
Fast-looking code that was never measured is a guess. The noise floor, the
interleaved A/B discipline, and "disassemble before you theorise" apply to code
written this way exactly as they apply to a tuning change — and a claim with no
number behind it does not go in a doc.

## What this product is

A pre-1.0 Go JSON library: an `encoding/json`-compatible facade plus
indexed navigation, editing, streaming, files, and generated encoders. It
locates a document's structure in a few vector passes (stage one) and walks
that index instead of the bytes (stage two). Kernels are committed assembly
supplied by `github.com/sebishogun/simd`; this package is pure Go.

## Product boundary (non-goals, shipped state)

- No cgo, no JIT, no run-time code generation.
- `Parse`/`Scan` cap at 2 GiB; above that the answer is `Decoder`, which
  streams and has no limit.
- Not the fastest at: tiny one-shot parses (sub-2 KB), small-struct `Marshal`,
  dense tiny-object decode, one-shot field-gets on small documents, indented
  output. Those rows' leaders and why are in the README and docs/wrong.md.
- No cancellation API: streaming cancellation is callback-driven (`fn`
  returning false).
- Benchmark claims are amd64-only; the other five architectures (arm64,
  riscv64, s390x, ppc64le, loong64) are build targets.

## Current status

README Status is the canonical current status — the README is the shipped
technical front page and the only place that states tag/release facts as
current truth. Dated, attributed snapshots elsewhere may restate them, but
must say when they were verified and defer to the README. This file's values
are such a snapshot (verified 2026-08-13):

- Latest local tag: v0.6.0. Latest published GitHub release: v0.2.0.
- Roadmap items are not shipped code. Nothing in docs/roadmap.md or
  docs/plans/ may be described as existing until it is merged and tests pass.

## Required reading order

0. **The core tenets above** — performance-aware programming. Every
   agent working in this repository reads them before writing code.
1. `README.md` — the shipped front page; every number is snapshot-backed.
2. `docs/architecture.md` — module boundaries, pipeline, ownership, doc map.
3. `docs/lld/index-and-validation.md`, `docs/lld/value-and-ownership.md`,
   `docs/lld/streaming-and-parallelism.md`, `docs/lld/marshal-and-codegen.md`
   — the contract documents. Every exact API/limit claim in new docs must be
   source-backed from the code or these.
4. `docs/roadmap.md` — only still-open, measurement-gated opportunities.
5. `docs/verification.md` — the gates, the noise floor, the bench blocker.
6. `docs/competition.md`, `docs/cpp-baseline.md`, `docs/parallelism.md`,
   `docs/lazy-paths.md` — canonical analysis.
7. `docs/wrong.md` — append-only decision record; read it before re-proposing
   anything that looks like an old idea.
8. `testdata/bench/README.md` — gate methodology and baselines.
9. `docs/plans/` — design records and implementation plans.

## Rules that hold every change

- **Disassemble first, always.** Before proposing a cause for anything slow,
  before writing a variant, before reading a profile delta:
  `go test -c -o /tmp/x.test .` and `go tool objdump -s 'pkg\.fn' /tmp/x.test`.
  Register pressure, bounds checks, inlining and branch layout are visible
  only in the instructions.
- **The noise floor is 8.3%** (code layout). A wall-clock delta inside it is
  not evidence. Below it, compare `perf stat -e instructions:u,cycles:u`
  (layout-independent) and read the disassembly.
- **A/B builds are interleaved in one session**, compared on the minimum,
  never across sessions. Start each complete comparison attempt with one-minute
  load average under 1; do not wait again between its individual samples.
  Throughout the comparison, monitor unrelated CPU and I/O activity separately from the
  benchmark process and its workers. Benchmark-generated load is expected,
  especially for multicore cases; unrelated builds, tests, or jobs invalidate
  the affected comparison. Record both total load and background activity.
- **Never pipe a gate through `tail`** (or anything else) without `pipefail`:
  the pipe reports the last command's status and failures vanish. Run gates
  bare.
- **The estimator is the minimum** of a benchmark's samples; the gate uses
  eight, shuffled, one process per benchmark in the comparison harness.
- **Gates:** `make verify` IS the list — `fmt-check vet vet-vs vet-v2 test
  test-nested test-race test-tiers test-purego` (Makefile:29) — with every
  target carrying a `-timeout` and, where the cache could answer, `-count=1`.
  Add `make fuzz`, `make bench-check` (idle machine) and `make test-cross`
  (manual qemu lane) for a release. The former `vet-vs` go-directive blocker
  cleared when `bench/go.mod` was tidied for go 1.26.5; the blocked period is
  recorded in docs/verification.md.
- **A target in no gate list does not run.** `bench-vs-test` and then `vet-v2`
  were both `.PHONY`, both documented, and both in no list. Add a new checking
  target to `verify` in the same commit and prove it with a planted failure.
  `make test-huge` is the one deliberate exception: explicit memory and time
  caps, and a prerequisite of nothing. Select its limits for the host using
  docs/verification.md; the default cap can be too small for boundary tests.
- **Releases are a maintainer decision, and never with a known blocker.** The
  release gates are the root gates green (`go test ./...`, `go test -race
  ./...`, `go vet ./...`, purego, `make fmt-check`, `make test-tiers`) with
  the nested-module `vet-vs` blocker resolved; `make bench-check`/`bench-agree`
  on an idle machine, `make test-cross`, `make fuzz`, and a recorded reason
  for any baseline move; status/tag/release facts re-verified against README
  Status, and compatibility and benchmark evidence in hand. No release with
  a known blocker.
- **Package/API/ownership rules:** `Parse` borrows the caller's bytes;
  `Parser` results borrow the parser until the next call; streaming `Value`s
  are valid only until the next call; `MappedFile` results until `Close`.
  A `Parser` is not safe for concurrent use; an `Encoder`/`Decoder` is
  single-goroutine. Parallelism inside a call hands workers private Doc
  headers over shared read-only index slices. Full table:
  docs/lld/value-and-ownership.md.
- **Compatibility:** aliases where a value must pass between packages;
  `SyntaxError` is defined here; `Number` is not aliased (the `Kind` constant
  owns the name). The drop-in bar is byte- and error-identical to
  `encoding/json`, held by vendored stdlib tests and differential fuzzers.
- **docs/wrong.md is append-only.** A finding that cost a measurement belongs
  there whether or not any code changed — the entry is the deliverable.
  Rejected ideas are not revived without new evidence.
- **Sweep before tuning.** The largest wins came from shapes no table
  measured. When the goal is competitive standing, find the unmeasured pair
  first.

## Documentation rules

- New docs describe shipped code as shipped and route future work to
  roadmap/plans. Do not duplicate volatile benchmark tables; link the
  canonical ones.
- New exported surfaces ship with a contract document in docs/lld/ and a
  verification entry.
- Every exact API/release/limit claim is source-backed; a claim that cannot
  be sourced does not go in.

## Production task management

- **Local authority.** `docs/roadmap.md` is canonical; the ledger at
  `docs/plans/2026-08-24-simdjson-v1-readiness.md` is the only staging area;
  `docs/wrong.md` is the only record of rejections. The family index at
  `github.com/sebishogun/simd`'s
  `docs/plans/2026-08-24-simd-family-production-readiness.md` is a link
  collection and never overrides local truth; it never duplicates per-task
  status.
- **One task ID at a time.** Work executes one task at a time by its ID from
  the local ledger (for example `JSON-V1-04`). A session touching
  implementation work names its task ID in its first message; without one it
  touches no implementation files.
- **State transitions.** Seven states
  (`open/staged/in-progress/blocked/evidence-complete/shipped/rejected`); a
  transition is an edit in the local ledger (plus the changelog or
  `docs/wrong.md` for `shipped`/`rejected`); `rejected` is terminal without a
  documented reopen condition; historical task text and IDs are never edited
  for status.
- **Gate rule.** Before any commit: the gate set from `docs/verification.md`
  (`make verify` plus the release gates), run bare with explicit timeouts; a
  hung test binary is a leak alarm, not a retry candidate.
