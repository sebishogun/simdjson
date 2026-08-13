# simdjson production design — design record

Date: 2026-08-13. Status: design record for the production-shaping work; the
implementation plan is
[2026-08-13-simdjson-production.md](2026-08-13-simdjson-production.md), the
consolidated opportunity list is [roadmap](../roadmap.md).

This document is the record of what the product is, what it is not, and how
the shipped decisions were made and will be governed. It describes the code as
shipped at commit `827568a` on branch `docs/v120-documentation`; where a
decision is a rule rather than a fact, the rule is stated as a rule.

## Current status, separated by fact

Git and GitHub facts (verified 2026-08-13):

- **Local tags**: `v0.1.0` … `v0.6.0`; latest is `v0.6.0` (at `287cc47`).
- **Published GitHub releases**: only `v0.1.0` and `v0.2.0`, both 2026-08-01;
  `v0.2.0` is the latest (the repo is `github.com/sebishogun/simdjson`).
- **Branch**: `docs/v120-documentation`, tip `827568a` ("docs: refresh
  simdjson guide"). Local-tag and published-release state are deliberately
  different. README Status is the canonical current status; this record's
  snapshot (verified 2026-08-13) restates the facts as they were then and
  defers to the README for current truth — the README Status section is the
  only place that may state them as current: "The latest local tag is
  **v0.6.0**, while the latest published GitHub release is **v0.2.0**. The
  API remains pre-1.0." (README Status).
- **Module floor**: root `go 1.26.5`, `simd v1.20.0` (go.mod).

Nothing in this design record changes those facts; release work is a gated
task in the implementation plan, not a presumption.

## Product goals

- A JSON library that is `encoding/json`-compatible where a drop-in matters —
  same bytes, same errors, same offsets — and faster on the shapes the
  index serves: documents from outside that must be validated, documents
  queried more than once, streams, number-heavy payloads, `any`-decode,
  many-requests concurrency (README "When to use it").
- The correctness bar is agreement with `encoding/json`, held by vendored
  stdlib tests, differential fuzzing on eight targets, and the conformance
  suites (README Correctness).
- No cgo, no JIT, no run-time code generation; committed assembly comes from
  the `simd` dependency with per-ISA dispatch; six architectures build
  (README; simdjson.go:4-7).

## Product non-goals (shipped state)

- **No whole-document size above 2 GiB.** `Parse`/`Scan` cap at `1<<31 - 1`;
  the answer above the cap is `Decoder`, which streams and has no limit
  (structural.go:262-263, 1070-1076). Raising the cap is roadmap candidate 1,
  not a promise.
- **No run-time code generation.** `RegisterEncoder`/`structgen` are ordinary
  Go, compiled by the ordinary toolchain (register.go:19-21).
- **No gjson query language.** Wildcards (`*`, `?`, first match) and numeric
  array components are the whole of the path grammar (path.go:22-37).
- **No JIT, no `go:linkname` into the runtime.** sonic's JIT and minio's
  hand-written assembly are the trade (competition.md:375-377); the map
  encoder's remaining allocation gap was closed with plain reflect, not
  linkname (wrong.md, "Arguing about runtime internals").
- **Not the fastest at the small rows**: tiny one-shot parses (sub-2 KB),
  small-struct `Marshal`, dense tiny-object decode, one-shot field-gets on
  small documents, indented output — each row's leader and why are in the
  README's "Prefer something else" list and wrong.md.
- **No cancellation API.** Streaming cancellation is callback-driven (`fn`
  returning false); there is no context parameter in the package
  (lines.go:29-30; streaming LLD).

## Package boundaries

One root package (`simdjson`) plus `internal/gentest`, `internal/stdlibtest`,
and the separate `bench/` and `tools/` modules; `testdata/bench/` holds the
gate corpora and baselines. Rationale and the exact boundaries are in
[architecture](../architecture.md). Rule: `bench/` and `tools/` keep their own
modules so the library's module graph never grows with rivals or chart
dependencies (Makefile:132-135).

## Compatibility

- Aliases wherever a value must pass between packages: `RawMessage`,
  `Marshaler`, `Unmarshaler`, `Token`, `Delim`, the error types (compat.go:4-14,
  43-68). `SyntaxError` is defined here — it must be constructible — with
  `Offset` meaning what `encoding/json`'s does (simdjson.go:47-81).
- `Number` is deliberately not aliased: the `Kind` constant owns the name;
  `json.Number` is what `UseNumber` and `Value.Decode` produce
  (compat.go:26-29). Rule: this decision is revisitable at 1.0, and only
  then, with a compatibility review (roadmap "API and release maturity").
- The drop-in surface is held by the vendored stdlib decode/encode/stream/tag
  tests and by differential fuzzers that demand identical bytes and
  identical error-or-not (README Correctness).

## Validation and security

- `Parse` proves the grammar before use; `Scan` documents exactly what it
  gives up (strings terminated, quotes balanced; nothing else) — malformed
  input yields wrong answers, never panics, never reads out of bounds
  (scan.go:11-27; index-and-validation LLD).
- Nesting is capped at 10,000 levels, "drawn in the same place" as
  encoding/json (simdjson.go:1114-1116).
- Streaming input cannot hang or fabricate elements: the `[01]` and `[1,2`
  histories are in wrong.md with the tests that found them.
- Path components are attacker-supplied often enough that the wildcard
  matcher is iterative with one backtrack point rather than recursive
  (path.go:179-184).

## Ownership

- `Parse` borrows the caller's bytes; escape-decoded strings and `any`
  backings are owned by document-scoped append-only buffers whose chunks are
  abandoned, never moved (simdjson.go:144-179; ownership LLD).
- `Parser` results borrow the parser's index until the next call; a `Parser`
  is not safe for concurrent use (simdjson.go:226-239).
- Streaming values borrow the decoder's batch: valid until the next call
  (stream.go:337-339).
- `MappedFile` borrows an mmap: valid until `Close`; read-only; the non-unix
  fallback reads into heap and says so (mmap_unix.go:25-30; mmap_other.go:1-17).

## Concurrency

Rule: parallelism inside a call (gated: ≥ 8 MB for index/walk/decode, ≥ 256 KB
output for marshal), or one object per goroutine — never one object shared.
`Decode`'s results chain by contract and never fan out (stream_parallel.go:17-22);
validation and indexing fan out freely, each held bit-identical to its serial
path by differential (parallel_index.go:13-15). The design is read in
[parallelism](../parallelism.md).

## Performance measurement

- Snapshot-backed: `make bench-all` → `docs/bench/compare-*.json` + figures;
  gate baselines in `testdata/bench/`; the estimator is the minimum of
  shuffled, one-process-per-benchmark samples on an idle machine (README
  "How these were measured"; verification.md).
- The 8.3 % layout floor and the counter instruments below it are the
  standing rules (verification.md; CLAUDE.md).
- Rule: no new number enters a canonical doc without a snapshot row or a
  recorded measurement; no measurement result disappears without a wrong.md
  entry.

## Release and version decisions

- Pre-1.0; local tags advance ahead of published releases; README Status is
  the canonical current status, and any other doc may restate tag/release
  facts only as a dated snapshot that defers to it (README Status).
- Release gates: `make verify` (with the nested-module blocker documented in
  verification.md), `make bench-check`/`bench-agree` on an idle machine,
  `make test-cross`, `make fuzz` — a maintainer's manual lane, per ci.yml's
  own comment (ci.yml:6-8).
- 1.0 happens only after: a full release cycle with the API frozen, the LLD
  contract documents reviewed against the shipped surface, and the
  `Number`-alias and release-checklist questions resolved (roadmap).

## Staged future governance

- New surfaces require a contract document in docs/lld/ and a verification
  entry; roadmap candidates are evaluated measurement-first and end in a
  shipped change or a wrong.md entry (roadmap "Evaluation order").
- Decisions recorded in wrong.md are append-only and are not reopened without
  new evidence — the roadmap's closed table is the index of what must not be
  rebuilt.
