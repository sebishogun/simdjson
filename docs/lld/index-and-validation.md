# LLD: index construction and validation

Source: [structural.go](../../structural.go), [simdjson.go](../../simdjson.go),
[scan.go](../../scan.go), [valid.go](../../valid.go), and
[parallel_index.go](../../parallel_index.go).

This document describes the index and the checks each entry point performs.
The [ownership LLD](value-and-ownership.md) covers the lifetime of its results;
[verification](../verification.md) covers the corresponding gates.

## Entry points

| Entry point | Result and validation |
|---|---|
| `Parse` | Builds an index, validates the JSON grammar and nesting depth, rejects trailing data, and returns a `*Doc` |
| `Scan` | Builds an index and identifies the root without validating the complete grammar |
| `MustParse` | Calls `Parse` and panics on error |
| `(*Parser).Parse`, `(*Parser).Scan` | The same operations using reusable index storage; results expire on the next parser call |
| `Valid` | Returns whether the input is valid under `encoding/json.Valid` semantics |
| `GetPath` | Calls `Scan`, then `Doc.Path`; a scanner error or absent path yields `Invalid` |
| `GetMany` | Calls `Parse`, then `Doc.Get` for each object-key path; parse failure yields all-`Invalid` results |
| `Skip` | Calls `Scan` and returns the root's start/end offsets; scanner failure yields `ok=false` |

`GetPath` is implemented in [path.go](../../path.go); `GetMany`, `Skip`, and
`MustParse` are in [api.go](../../api.go). `Skip` excludes trailing bytes from
the returned extent, but its scan can still reject malformed structure in the
input. It does not provide a grammar-validation guarantee.

`Scan` rejects failures encountered during indexing or root identification,
including unterminated strings. It can accept missing colons, trailing commas,
invalid escapes, or malformed numbers inside containers. Navigation on such
input has no correctness guarantee. `GetPath` returning a value therefore
does not establish that the document is valid. Use `Parse` followed by
`Doc.Path` when validation is required. [path_test.go](../../path_test.go)
covers valid paths, missing paths, wildcards, and scanner rejection of an
incomplete container.

## Index representation

The `index` type in [structural.go](../../structural.go) contains:

| Storage | Meaning |
|---|---|
| `pos []int32` | Ascending byte positions of brackets outside strings |
| `match []int32` | Partner index for each bracket in `pos` |
| `stack []int64` | Open-bracket stack; packed entry index and opening kind |
| `inStr []uint64` | One bit per input byte: opening quotes and string contents are set, closing quotes are clear |
| `wsw []uint64`, `noWS`, `wsCount` | Whitespace mask and summary of whitespace outside strings for validating paths |
| `masks`, with `quote`, `esc`, `structural`, `ctl`, `ws` views | Raw character-class masks, one bit per input byte |
| `stage1 []uint64` | Three word regions: in-string mask, whitespace mask, and escape-verification targets |
| `stage1Scratch` | Lazily allocated carry and result arrays for `JSONStage1` |
| `spill []uint64` | Lazily allocated container-stack overflow storage for fused `JSONValid` |
| `safeEnd`, `partErr`, `partErrAt` | Complete-prefix boundary and deferred error information for partial mode |

The position array contains brackets, not commas, colons, or every token
start. `matchBracket` uses it to locate a container's end. Finding a string's
end uses the next clear bit in `inStr`. Validating walks can skip whitespace
through `wsw`; a scan-only document uses the byte path instead.

## Building the index

`buildIndexMode` resets document-specific state before choosing a builder:

- Whole documents of at least `parallelMinBytes = 8<<20` bytes are eligible
  for `buildIndexParallel`. A declined split falls back to a serial builder.
- Inputs up to `wholeDocMax = 4<<20` bytes use `buildIndexWhole`.
- Larger serial inputs use `buildIndexWindowed`.
- Partial mode uses serial construction so its prefix boundary and deferred
  errors follow input order.

The whole builder uses `simd.JSONMasks` to write the requested masks into
capacity-clipped regions of one backing buffer. Windowed and parallel builders
use separate calls to the `simd.MaskBits` family of functions. Carry arithmetic
resolves escaped quotes; a prefix XOR determines which bytes lie inside
strings; masking removes brackets inside strings. The bracket pass emits
`pos` and fills `match`.

The whole validating path calls `simd.JSONStage1` for string boundaries,
control checks, counts, and escape-verification targets. `checkEscapes`
checks the indicated escape sequences. Partial and windowed construction
retain the corresponding Go word walks.

`buildIndexParallel` divides work into segments, resolves their string-parity
carries, and merges cross-segment bracket pairs. It limits worker count and
falls back when the input cannot be split. Its contract is agreement with the
serial index and serial error ordering; see
[parallel_index.go](../../parallel_index.go) and
[parallel_index_test.go](../../parallel_index_test.go).

## Grammar and errors

`finish` in [simdjson.go](../../simdjson.go) validates the root and rejects
non-whitespace trailing bytes. `validateValue`, `validateObject`, and
`validateArray` check separators, keys, literals, number syntax, and nesting.
String validation is supplied by the validating index. The grammar walk does
not need to decode each string or materialize each value.

Eligible large arrays of containers use `finishParallel` and
`walkTopParallel` in [parse_parallel.go](../../parse_parallel.go). Workers
must validate each element to exactly its indexed end; otherwise the serial
walk determines the error. [parse_parallel_test.go](../../parse_parallel_test.go)
compares the paths.

`maxNestingDepth = 10000` matches the standard library's depth limit.
Validation and decode-bearing callers enforce it; `Scan` does not add that
grammar-depth check. Serial index construction records the first excessive
depth position. Parallel construction marks depth as unknown, so capped
callers inspect it when the bracket count cannot establish the bound.

`SyntaxError` is package-defined. Known `Offset` positions use the standard library's
one-based byte-position convention; errors without a known position can
have offset zero. Parallel index errors follow the serial
builder's ordering by window, pass, and position. Stream offsets and truncated
values are described in the [streaming LLD](streaming-and-parallelism.md).

## Validation without a document

`Valid` in [valid.go](../../valid.go) first considers a fused `simd.JSONValid`
call. It is enabled by `fusedValidOK` for selected tiers, below the parallel
threshold, and when `numberDense` does not select the staged path. The density
probe examines at most the first 2,048 bytes. Fused validation uses `spill`
for container-stack overflow and falls back if the kernel declines.

Large inputs can use `validParallel`. The remaining staged path chooses
`validTokens` or the recursive descent from the counted whitespace bytes.
Each path returns the same boolean contract; none returns a reusable `Doc`.

## Limits and reusable storage

`maxDocument = 1<<31 - 1` is the byte limit enforced by index construction.
`Parse` and `Scan` return an error above it. `OpenFile` enforces the same
limit. The position and matching arrays use signed 32-bit entries; the open
bracket stack uses 64-bit packed entries. Index memory depends on input size
and bracket density.

Streaming has no package-defined total-input limit. Process large containers
element by element; a single value still needs memory and index storage.

`Parser` retains index buffers between calls. The whole validating builder
allocates `stage1Scratch` only when needed, reuses it with the index, and
initializes both arrays before each `JSONStage1` call. Scan-only, partial,
and windowed paths do not allocate or use that scratch. It is mutated during
building, before parallel validation receives private index headers; those
walkers do not rebuild the index. Reuse across errors and `Parse`/`Scan`
transitions is covered by
[parser_stage1_reuse_test.go](../../parser_stage1_reuse_test.go).

`Unmarshal`, `Valid`, `Compact`, and `Indent` use `indexPool` for temporary
index storage. Only `Unmarshal` uses `docPool`; its header is reset on reuse,
while decoded results retain their own backing allocations. Pool reuse does
not extend the lifetime of a borrowed parser or stream cursor.

## Dispatch and platform scope

The [root module](../../go.mod) depends on `simd v1.20.0`, whose runtime
dispatch selects generated kernels or portable implementations. The package's
Go code calls that API; it does not generate machine code at run time.
`make test-tiers` exercises the configured host dispatch selections and
`make test-purego` exercises the portable path. The
[verification document](../verification.md) records architecture coverage and
the scope of timing claims.
