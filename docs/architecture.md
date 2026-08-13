# simdjson architecture

The map of the repository and of the pipeline. This is the orientation
document: it names the pieces, the module boundaries, and the ownership rules;
each piece has a deeper document linked at the bottom. It describes shipped
code only — anything not yet shipped lives in [roadmap](roadmap.md) and
[plans](plans/).

## What the package is

JSON for Go that locates a document's entire structure in a few vector passes
and navigates that index instead of the bytes (README). It is a pre-1.0
library with a broad `encoding/json`-compatible facade plus its own surfaces:
indexed navigation, editing, streaming, files, and generated encoders.

**Product boundary (non-goals, shipped state):** no cgo, no JIT, no run-time
code generation or executable memory (register.go:19-21; README Status). Whole
documents cap at 2 GiB — above that the answer is `Decoder`, which streams and
has no limit (structural.go:262-263). It is not the fastest choice for tiny
one-shot parses, small-struct `Marshal`, or dense tiny-object decode (README
"When to use it, and when not to"; wrong.md holds the decompositions that make
those rows terminal). The benchmark tables are amd64-only; the other five
architectures are build targets rather than latency claims (README Status).

## Modules and boundaries

```
simdjson/            root module (github.com/sebishogun/simdjson), one package
├── *.go             the library: index, values, stream, marshal, unmarshal, edit
├── internal/gentest     structgen differential: generated file vs reflect path
├── internal/stdlibtest  vendored encoding/json test suites, package-renamed
├── bench/           separate module: comparison harness vs other libraries
├── tools/           separate module: benchcheck, benchrunner, benchchart,
│                    structgen, genpow10
├── testdata/bench/  gate corpora + per-arch baselines (+ README.md)
└── docs/            the canonical record (see the map at the bottom)
```

- The root module requires Go 1.26.5 and `github.com/sebishogun/simd v1.20.0`
  (go.mod); `simd` supplies the vector kernels as committed assembly with
  per-ISA dispatch — generation and updates belong to that dependency
  (README; README Status).
- `bench/` is a separate module so `go get` of this library pulls none of
  sonic, goccy, gjson and the rest (Makefile:132-135). It still declares
  `go 1.25.0` and is not covered by the root CI lane (README Status) — see
  [verification](verification.md) for the exact gate blocker that follows.
- `tools/` is a separate module carrying the benchmark tooling and `structgen`
  (their dependency graph never reaches the library's users). The `tools`
  module pins an older `simd` (v1.12.0) for the chart tools.
- `internal/stdlibtest` is the vendored stdlib decode/encode/stream/tag test
  suite, package-renamed to run against this package; it is the drop-in
  compatibility gate (internal/stdlibtest/encode_test.go:13-14; README Status).

## The pipeline

Two stages, the design C++ simdjson introduced (README "How it works"):

**Stage one — structural scan.** One `simd.JSONMasks` call classifies the
document into five bitmask regions — quote, escape, structural, control,
whitespace (structural.go:413-434) — then Go word arithmetic resolves strings
(escaped quotes by carry arithmetic, in-string bytes by prefix XOR) and pairs
the brackets into `pos`/`match` (structural.go:452-530). On the validating
path the word pass is itself a kernel (`JSONStage1`, structural.go:491-528).
Past 8 MB the scan shards across cores with a serial merge for cross-segment
pairs, bit-identical to the serial path (parallel_index.go:13-15). The output
is deliberately small: brackets only, not every structural character and not
every token — both were tried and are slower (structural.go:19-21; wrong.md).

**Stage two — parse and access.** `Parse` runs a recursive grammar descent
over the index (`validateValue`/`validateObject`/`validateArray`,
simdjson.go:754-1021), then navigation is a lookup: containers get their
extent from `matchBracket`, a cursor-plus-gallop-plus-bisect over `pos`
(simdjson.go:1029-1063). `Value` is a cursor into the index; decoding a
subtree walks it with per-type compiled decoders (decoder.go:1-18).

**Validating vs non-validating.** `Parse` and `Valid` prove the grammar;
`Scan` builds the same index without the descent and answers from malformed
input can be wrong but never out-of-bounds (scan.go:11-27). `GetPath` uses the
scan path deliberately — the same contract gjson has (path.go:13-16). Streaming
`Value` validates before returning, "because a caller stepping through a
stream is asking 'is this a record'" (stream.go:332-335).

**Path and partial scans.** `GetPath`/`GetMany`/`Skip` are one-shot scans
(api.go:46-78, path.go:79-85). Partial mode — indexing a buffer cut mid-value
and reporting `safeEnd`, one past the last closed top-level container, with
syntax notes deferred past it (structural.go:380-389) — is the machinery the
streaming decoder batches on (stream.go:412-419).

## The surfaces

| surface | files | LLD |
|---|---|---|
| index + validation | simdjson.go, scan.go, valid.go, structural.go, parallel_index.go, parse_parallel.go, valid_parallel.go | [lld/index-and-validation](lld/index-and-validation.md) |
| values, navigation, ownership | value.go, api.go, path.go, simdjson.go, mmap_unix.go, mmap_other.go | [lld/value-and-ownership](lld/value-and-ownership.md) |
| unmarshal/decoders | unmarshal.go, decoder.go, unmarshal_parallel.go | the two above |
| streaming, files, parallel streams | stream.go, token.go, lines.go, lines_par.go, stream_parallel.go, stream_prefetch.go | [lld/streaming-and-parallelism](lld/streaming-and-parallelism.md) |
| marshal, options, edit, codegen | marshal.go, options.go, valid.go, set.go, register.go, encode_parallel.go, escape.go, compat.go, tools/structgen | [lld/marshal-and-codegen](lld/marshal-and-codegen.md) |
| stdlib facade | compat.go, errcontext.go, token.go (aliases) | marshal-and-codegen + streaming LLDs |

The facade is aliases where a name must pass between packages — `RawMessage`,
`Marshaler`, `Unmarshaler`, `Token`, `Delim`, the error types — and defined
types only where aliasing is impossible: `SyntaxError`, which must be
constructible here (compat.go:4-14, simdjson.go:55-58). `Number` is not
aliased because the `Kind` constant owns the name (compat.go:26-29).

## Ownership and data flow

- `Parse(data)` keeps the caller's `data`; the `Doc` points into it.
  `Value.String` never aliases input: it returns a fresh copy every time
  (clean strings one `[]byte`→`string` copy, escaped strings unescaped
  into fresh storage). `Value.StringNoCopy` and `Value.Raw` are the two
  results that alias the document's bytes. Strings decoded by `Decode` are
  interned into the document's `strbuf`, `[]any` backings into `anySlab`,
  boxed floats into `f64buf` — append-only buffers whose chunks are
  abandoned, never moved, so handed-out results are stable (simdjson.go:144-179).
  The full table is in the ownership LLD.
- `Parser` reuses its index buffers across documents; a returned `Doc` borrows
  them until the next call (simdjson.go:226-239). A `Parser` is not safe for
  concurrent use.
- Streaming values borrow the decoder's batch buffer and are valid only until
  the next call (stream.go:337-339).
- `MappedFile` borrows an mmap: results are valid until `Close`; the mapping
  is read-only (mmap_unix.go:25-30). Non-unix platforms fall back to a heap
  read and say so (mmap_other.go:1-17).
- Parallelism inside a call hands workers private `Doc` headers over shared,
  read-only index slices — "shared slices, private wsW/wsX cache"
  (stream_parallel.go:120-127). Shared objects are single-goroutine by
  contract (stream.go:1093-1097).

## Concurrency model

Concurrency in this package is parallelism inside a call (gated past 8 MB /
256 KB output; parallel_index.go:65, encode_parallel.go:16-33), or one object
per goroutine — never one object shared. `Decode`'s per-value results chain by
contract (stream_parallel.go:17-22), so decode fan-out is forbidden while
validation and indexing fan out freely. The deep treatment is
[parallelism](parallelism.md).

## The record

Performance and correctness claims live in canonical documents, not in new
docs: [README](../README.md) (shipped technical front page, snapshot-backed
tables), [competition](competition.md), [cpp-baseline](cpp-baseline.md),
[parallelism](parallelism.md), [lazy-paths](lazy-paths.md),
[wrong.md](wrong.md) (append-only decision record), the bench snapshots in
[docs/bench](bench/), the figures in [docs/figures](figures/), and
[testdata/bench/README.md](../testdata/bench/README.md) (gate methodology).
New work that re-measures anything consults those first, and its failures are
recorded in wrong.md.

## Document map

| doc | what it is |
|---|---|
| [lld/index-and-validation](lld/index-and-validation.md) | entry-point contracts, index representation, 2 GiB limit, validation, errors |
| [lld/value-and-ownership](lld/value-and-ownership.md) | Value surface, borrowed vs owned, lifetimes, concurrency |
| [lld/streaming-and-parallelism](lld/streaming-and-parallelism.md) | Decoder/Encoder/ForEachLine*, batching, staging, prefetch, contracts |
| [lld/marshal-and-codegen](lld/marshal-and-codegen.md) | Marshal family, Options, compat, RegisterEncoder, structgen |
| [roadmap](roadmap.md) | only still-open, source-backed opportunities; measurement-first |
| [verification](verification.md) | exact gate commands, the 8.3 % floor, the bench blocker |
| [plans/2026-08-13-simdjson-production-design](plans/2026-08-13-simdjson-production-design.md) | product goals, boundaries, release governance |
| [plans/2026-08-13-simdjson-production](plans/2026-08-13-simdjson-production.md) | the implementation plan for roadmap tasks |
| [competition](competition.md), [cpp-baseline](cpp-baseline.md), [parallelism](parallelism.md), [lazy-paths](lazy-paths.md), [wrong.md](wrong.md) | canonical analysis and decision record |
| [testdata/bench/README.md](../testdata/bench/README.md) | gate methodology: thresholds, baselines, the 8.3 % floor |
