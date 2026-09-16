# simdjson architecture

`simdjson` is a Go JSON library with an `encoding/json`-compatible facade,
indexed navigation, editing, streaming, file access, and generated encoders.
This document describes the current source. Release identity and measurements
are in the [README](../README.md); future work is in the [roadmap](roadmap.md).

## Product boundary

The library builds a structural index over JSON bytes and uses it to locate
containers, validate values, and decode selected or complete documents. SIMD
kernels come from `github.com/sebishogun/simd`, which supplies committed
assembly and runtime dispatch. Consuming this package requires no cgo, C
toolchain, JIT, or executable-memory allocation.

`Parse`, `Scan`, and `OpenFile` accept at most `maxDocument = 1<<31 - 1`
bytes. Streaming has no package-defined total-input limit, but individual
values still require working memory. `Decoder.Token` with `More` and `Decode`
or `Value` allows a large array or object to be consumed incrementally.

The API is pre-1.0. Package-specific operations retain their own contracts:
in particular, `Scan` and `GetPath` do not validate the whole JSON grammar.
The [verification document](verification.md) distinguishes platform builds,
executed tests, and performance evidence.

## Components and modules

| Component | Responsibility |
|---|---|
| Root package | Index construction, validation, navigation, decoding, encoding, editing, streaming, and files |
| [internal/stdlibtest](../internal/stdlibtest/) | Vendored standard-library compatibility suites |
| [internal/gentest](../internal/gentest/) | Generated-encoder differential and generation-drift checks |
| [bench/](../bench/) | Separate module for cross-library comparisons |
| [tools/](../tools/) | Separate module for benchmark collection, checking, charting, and encoder generation |
| [testdata/bench/](../testdata/bench/) | Regression-gate corpora and recorded baselines |

The [root module](../go.mod) requires Go 1.26.5 and `simd v1.20.0`.
The [comparison module](../bench/go.mod) also requires Go 1.26.5 and replaces
the library dependency with the local source. Its competitor dependencies do
not enter a consumer's module graph. The [tools module](../tools/go.mod)
declares Go 1.26 and `simd v1.12.0` for its own use.

`make verify` includes tests of both nested modules. The
[CI workflow](../.github/workflows/ci.yml) runs root tests and root/tools vet;
it does not run the comparison module. Exact commands and release gates are
in [verification](verification.md).

## Data flow

### Index and validation

1. `buildIndexMode` in [structural.go](../structural.go) selects a whole,
   windowed, or parallel builder. The whole builder uses `simd.JSONMasks` for
   the requested quote, escape, bracket, control, and whitespace masks.
   Windowed and parallel builders use separate calls to the `simd.MaskBits`
   family of functions.
2. Word arithmetic resolves escaped quotes and string boundaries. The whole,
   validating path uses `simd.JSONStage1`; partial indexing uses Go code that
   can retain an incomplete trailing value.
3. Brackets outside strings become sorted `pos` entries with a matching
   partner in `match`. String and whitespace masks support later walks.
4. `Parse` validates the grammar and rejects trailing data. Eligible large
   root arrays validate across workers; other shapes use the serial descent.
   `Scan` identifies the root without that grammar descent.

`Valid` can use a fused `simd.JSONValid` pass without materializing these
masks. Its tier, size, and number-density checks select between that path,
parallel validation, and staged validation; see [valid.go](../valid.go).

### Navigation and decoding

`Value` is a cursor into a `Doc`. `matchBracket` locates a container's extent
through the index, so navigation can skip its contents. `GetPath` performs
`Scan` followed by `Doc.Path`; scanner errors and absent paths yield
`Invalid`. Full grammar validation requires `Parse`.

`GetMany` uses `Parse` and follows object-key paths. `Skip` uses `Scan` to
return the root extent. Neither its name nor `GetPath`'s `Invalid` result
implies whole-document validation.

`Unmarshal` builds a validating index, then combines decoding and grammar
checks in the decode walk. Per-type decoders in [decoder.go](../decoder.go)
are cached Go functions. Eligible large arrays decode across workers; the
serial path determines errors when a parallel attempt cannot complete.

### Streams and output

`Decoder` indexes buffered batches. Partial indexing records complete values
and retains an unfinished tail for a refill. A sustained `Value` loop can
stage validation across workers and prepare the next batch from bytes already
buffered. Repeated `Decode(&v)` preserves the caller's preceding state, so
per-value decoding remains serial.

`Marshal` uses cached per-type encoders or registered Go encoders. Parallel
encoding writes eligible element ranges into separate buffers and joins them
in input order. Text transforms and edits validate according to their own
entry-point contracts in the [marshal LLD](lld/marshal-and-codegen.md).

## Ownership and concurrency

`Parse` and `Scan` borrow input bytes. `Parser` additionally reuses index
storage, so its results expire at the next call. `Value.Raw` borrows bytes;
`StringNoCopy` borrows when no decoding or UTF-8 repair is needed; `String`
returns independent string storage. Decoded strings, arrays, and boxed numbers
retain their backing allocations independently of a pooled `Doc` header.

Index scratch belongs to its index. The whole validating builder allocates
`stage1Scratch` on first use, resets its carry/result arrays before each
kernel call, and reuses it with the index. Read-only parallel walkers use
private headers and do not mutate that builder scratch.

Use separate `Parser`, `Decoder`, and `Encoder` objects per goroutine. A
shared `Doc` has mutable navigation/decode state and is not documented as safe
for concurrent calls. Internal workers receive private state over shared
read-only data. Streaming cursors expire on the next decoder call or at the
end of a line callback; mapped results expire at `MappedFile.Close`.

## Read order

- [Index and validation](lld/index-and-validation.md): entry points, masks,
  bracket pairing, grammar, errors, and limits.
- [Value and ownership](lld/value-and-ownership.md): navigation, typed access,
  copied and borrowed results, lifetimes, and concurrency.
- [Streaming and parallelism](lld/streaming-and-parallelism.md): framing,
  decoder state, worker ownership, ordering, and cancellation.
- [Marshal and codegen](lld/marshal-and-codegen.md): options, compatibility,
  registration, generated encoders, edits, and writer behavior.
- [Verification](verification.md): commands, coverage, and measurement method.
  The [benchmark gate guide](../testdata/bench/README.md) documents baselines.
- [Reproducible benchmarks](benchmarking.md): saved plans, Go and C++ timing
  suites, machine monitoring, and raw evidence.
- [wrong.md](wrong.md): historical measurements and rejected alternatives.
  The [roadmap](roadmap.md) and [readiness ledger](plans/2026-08-24-simdjson-v1-readiness.md)
  hold future work and task status.
