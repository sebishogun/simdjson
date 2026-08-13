# Working on simdjson

This file is the standing brief for agents and humans working in this
repository. It is self-contained; CLAUDE.md carries the same rules from the
Claude-specific angle and must not disagree with this file.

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
  never across sessions. Run the machine quiet: load average under 1 for the
  whole run, and run nothing else while benchmarks run.
- **Never pipe a gate through `tail`** (or anything else) without `pipefail`:
  the pipe reports the last command's status and failures vanish. Run gates
  bare.
- **The estimator is the minimum** of a benchmark's samples; the gate uses
  eight, shuffled, one process per benchmark in the comparison harness.
- **Gates:** `go test ./...`, `go test -race ./...`, `go vet ./...`,
  `go test -count=1 -tags purego ./...`, `make fmt-check`, `make test-tiers`
  (scalar/sse2/avx2/avx512), `make fuzz`, `make bench-check` (idle machine),
  `make test-cross` (manual qemu lane). `make verify` currently stops at
  `vet-vs` — the nested `bench/go.mod` go-directive blocker, documented in
  docs/verification.md; do not fix it by editing dependencies without a task
  that says so.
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
