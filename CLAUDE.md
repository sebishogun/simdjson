# Working on this project

The standing rules below were earned by measurement; each one cites the
episode that produced it. They state the same standing rules as AGENTS.md
from the project angle and must stay in agreement with it; each file keeps
its own phrasing and the rules that are useful to its reader.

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
never across sessions. Run the machine quiet: wait for load average under 1,
and run nothing else for the duration — a control measured before the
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

`go test ./...`, `go test -race ./...`, `go vet ./...`, `go test -count=1
-tags purego ./...`, `make fmt-check`, `make test-tiers` (scalar/sse2/avx2/
avx512), `make fuzz`, `make bench-check` on an idle machine, `make test-cross`
(manual qemu lane). `make verify` currently stops at `vet-vs`: the nested
`bench/go.mod` go-directive blocker documented in `docs/verification.md` —
do not fix it by editing dependencies outside a task that says so. Releases
are a maintainer decision after the gates: `make bench-check`/`bench-agree`,
`make test-cross`, `make fuzz`, and a recorded reason for any baseline move.

## Documentation rules

New docs describe shipped code as shipped and route future work to
roadmap/plans. Do not duplicate volatile benchmark tables; link the canonical
ones. New exported surfaces ship with a contract document in `docs/lld/` and
a verification entry. Every exact API/release/limit claim is source-backed;
a claim that cannot be sourced does not go in.
