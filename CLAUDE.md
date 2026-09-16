# Working on this project

The standing rules below were earned by measurement; each one cites the
episode that produced it. They state the same standing rules as AGENTS.md
from the project angle and must stay in agreement with it; each file keeps
its own phrasing and the rules that are useful to its reader.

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

## What this product is, and what it is not

A pre-1.0 Go JSON library: an `encoding/json`-compatible facade plus indexed
navigation, editing, streaming, files and generated encoders, built on
[simd.go](https://github.com/sebishogun/simd). No cgo, no JIT, no run-time
code generation. `Parse`/`Scan` cap at 2 GiB; above that the answer is
`Decoder`, which streams and has no limit. Not the fastest at: tiny one-shot
parses, small-struct `Marshal`, dense tiny-object decode, one-shot field-gets
on small documents, indented output — the README names the leaders and
`docs/wrong.md` holds the decompositions that make those rows terminal.
Benchmark claims are amd64-only; arm64, riscv64, s390x, ppc64le and loong64
are build targets.

**Status.** README Status is the canonical current status; tag/release facts
may be restated elsewhere only as dated, attributed snapshots that defer to
it. This file's values are such a snapshot (verified 2026-08-13): latest local
tag v0.6.0; latest published GitHub release v0.2.0; API pre-1.0. Roadmap
items are not shipped code — never describe them as existing.

## Reading order

1. `README.md` — the shipped front page; every number is snapshot-backed.
2. `docs/architecture.md` — boundaries, pipeline, ownership, document map.
3. `docs/lld/index-and-validation.md`, `docs/lld/value-and-ownership.md`,
   `docs/lld/streaming-and-parallelism.md`, `docs/lld/marshal-and-codegen.md`
   — the contract documents; source every exact claim.
4. `docs/roadmap.md`, `docs/verification.md`.
5. `docs/competition.md`, `docs/cpp-baseline.md`, `docs/parallelism.md`,
   `docs/lazy-paths.md`, `docs/wrong.md`, `testdata/bench/README.md`.
6. `docs/plans/` — design records and implementation plans.

## Disassemble first, always

Before proposing a cause for anything slow, before writing a variant, before
reading a profile delta — **build it and read the instructions**.

```
go test -c -o /tmp/x.test .
go tool objdump -s 'pkg\.functionName' /tmp/x.test | less
```

Use gdb when a breakpoint or a live register is needed, and both together when
that helps. Go compiles in seconds; there is no cost to looking, and every guess
that skips it costs a build-measure-revert cycle and risks a wrong conclusion
landing in `docs/wrong.md` as fact.

What the disassembly says that nothing else does:

- **Register pressure.** A large stack frame with the loop counter or a flag
  spilled and reloaded per iteration. No performance counter reports this. It
  was the real cause of an 18% gap that three rounds of counter-guessing —
  cache footprint, key copying, per-field bookkeeping — all missed.
- **Whether a bounds check was eliminated**, and whether an index multiply is
  a shift or a multiply.
- **Whether a call was inlined**, and whether `append(b, s...)` became inline
  stores or a `memmove` call.
- **Which branch the compiler laid out as fallthrough.**

## Benchmarks

The code-layout noise floor here is **8.3%**. Anything smaller cannot be told
from nothing by wall-clock, and more samples do not help — layout noise is
per-build, not per-run. When a change is expected to be worth less than that:

- compare **instructions retired** and **cycles** with `perf stat -e
  instructions:u,cycles:u`, which are layout-independent;
- and read the disassembly, which is the only thing that explains *why*.

A/B builds must be **interleaved** in one session and compared on the minimum,
never across sessions. Start each complete comparison attempt with one-minute
load average under 1; do not wait again between its individual samples.
Throughout the comparison, monitor unrelated CPU and I/O activity separately from the benchmark and its
workers; record both total load and background activity. Benchmark-generated
load is expected, especially for multicore cases. Run no unrelated repository
work for the duration — a control measured before the
interference certifies nothing after it (`docs/wrong.md` entries 21 and 23).

**Never pipe a gate through `tail`** (or anything else) without `pipefail`:
the pipe reports the last command's status and the failure vanishes. This has
now laundered a red fuzz run, a red README gate, and two red bench-check runs
into green exits. Run gates bare, or `set -o pipefail` first.

## The record

`docs/wrong.md` in each repository holds measurements that argued against
changes, including changes that were then reverted. A finding that cost a
measurement belongs there whether or not any code changed — the entry is the
deliverable. It is **append-only**: a rejected idea stays rejected until new
evidence exists, and `docs/roadmap.md`'s closed table is the index of what
must not be rebuilt.

## Sweep for unmeasured shapes before tuning measured ones

The largest wins of the v0.4.0 cycle did not come from optimizing known
rows — they came from finding shapes no table measured: canada into its
natural struct (3.3× behind, nobody had looked), a plain []float64 (behind),
citm into structs (behind), MarshalIndent (behind), SetPath vs sjson
(unmeasured). Each was found by asking "what does a caller do that no
benchmark does?", and each either became a landed multiple or a documented
contract difference.

When the goal is competitive standing, the first move is a sweep for the
unmeasured pair, not a profile of a measured one. A profile can only shrink
a known number; a sweep can find a 3× nobody knew about.

## Ownership and concurrency rules

`Parse` borrows the caller's bytes; escape-decoded strings and `any` backings
are owned by document-scoped append-only buffers. `Parser` results borrow the
parser's index until the next call; streaming `Value`s are valid only until
the next call; `MappedFile` results until `Close`. A `Parser` is not safe for
concurrent use; an `Encoder`/`Decoder` is single-goroutine; parallelism inside
a call hands workers private `Doc` headers over shared read-only index slices.
The full lifetime table is in `docs/lld/value-and-ownership.md`.

## Compatibility rules

Aliases wherever a value must pass between packages — `RawMessage`,
`Marshaler`, `Unmarshaler`, `Token`, `Delim`, the error types. `SyntaxError`
is defined here because it must be constructible. `Number` is not aliased: the
`Kind` constant owns the name; `json.Number` is what `UseNumber` and
`Value.Decode` produce. The drop-in bar is byte- and error-identical to
`encoding/json`, held by the vendored stdlib tests and the differential
fuzzers — never by inspection.

## Verification and release gates

`make verify` is the list, and the list is `fmt-check vet vet-vs vet-v2 test
test-nested test-race test-tiers test-purego` (Makefile:29). Every one of them
carries a `-timeout` and every one that could be answered from the test cache
carries `-count=1`. Add `make fuzz`, `make bench-check` on an idle machine and
`make test-cross` (manual qemu lane) for a release. Releases are a maintainer
decision after the gates: `make bench-check`/`bench-agree`, `make test-cross`,
`make fuzz`, and a recorded reason for any baseline move.

**A target that exists and is in no gate list is a target that does not run.**
It has now happened three rounds running — `bench-vs-test`, then `vet-v2` —
and both times the target was `.PHONY`, documented in `docs/verification.md`,
and named in neither `verify:` nor this file. If you add a target that checks
something, add it to `verify` in the same commit, and prove it by planting a
failure. `make test-huge` is the one deliberate exception: explicit memory and
time caps, and a prerequisite of nothing. Select its limits for the host using
docs/verification.md; the default cap can be too small for boundary tests.

The former `vet-vs` go-directive blocker cleared when `bench/go.mod` was tidied
for go 1.26.5; the blocked period is recorded in `docs/verification.md`.

## Documentation rules

New docs describe shipped code as shipped and route future work to
roadmap/plans. Do not duplicate volatile benchmark tables; link the canonical
ones. New exported surfaces ship with a contract document in `docs/lld/` and
a verification entry. Every exact API/release/limit claim is source-backed;
a claim that cannot be sourced does not go in.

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
