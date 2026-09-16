# LLD: streaming and parallelism

Source: [stream.go](../../stream.go), [token.go](../../token.go),
[lines.go](../../lines.go), [lines_par.go](../../lines_par.go),
[stream_parallel.go](../../stream_parallel.go), and
[stream_prefetch.go](../../stream_prefetch.go).

The streaming API consumes values from an `io.Reader` and writes values to an
`io.Writer`. Its state includes buffered bytes, container/token position, the
current index, and cached per-type encoders or decoders. These objects are
used by one goroutine at a time.

## Decoder surface

`NewDecoder(r)` may read ahead. `Buffered` exposes input already read but not
consumed, and `InputOffset` reports the position reached in the stream.

| Method | Contract |
|---|---|
| `Decode(out)` | Decodes the next value; `io.EOF` when no value remains |
| `Value()` | Returns the next validated `Value`, borrowed until the next call; `io.EOF` at exhaustion |
| `Token()` | Returns a `Delim`, string, number, boolean, or nil; consumes commas and colons without returning them |
| `More()` | Reports whether another value or container element remains |
| `UseNumber()` | Selects `encoding/json.Number` for numbers decoded into `any` |
| `DisallowUnknownFields()` | Reports fields absent from the destination struct |
| `InputOffset()` | Returns the current byte offset |
| `Buffered()` | Returns a reader over buffered, unconsumed bytes |

`Token` and `Delim` alias the standard-library types. `Token`, `More`, and
`Decode` can be interleaved: consume an array's opening bracket, process its
elements, then consume the closing bracket. For an object, consume each key
with `Token` before reading its value. This supports incremental consumption
of a container larger than a single document index.

## Framing and errors

A decoder builds an index per buffered batch. Partial indexing records
`safeEnd`, one past the last complete top-level container, and defers syntax
notes in an unfinished tail. A refill preserves unconsumed bytes.

The framing operations in [stream.go](../../stream.go) are:

- `load`: indexes top-level values in a buffer. If indexing the batch fails,
  a per-value path determines where the error is delivered.
- `loadBatch`: batches elements inside an open array or object, stopping at
  its closing delimiter.
- `loadWindow`: indexes a `streamChunk` window and derives an element boundary
  from the index. `streamChunk` is 64 KiB.
- `elementsThrough`: locates a batch boundary when the indexed-window path
  cannot supply one. Batches are sized by bytes.
- `loadOne`: handles a value requiring more bytes or the final value in a
  buffer. A number ending at end-of-stream can be complete without a following
  separator.

Clean exhaustion returns `io.EOF`. An unfinished value at end-of-stream
returns `io.ErrUnexpectedEOF`, unless the buffered bytes already establish a
syntax error. `pendingSyntaxErr` handles that distinction. Error offsets depend on the path: `Value` can return document-relative
validation offsets, token syntax errors use the current buffer offset, and
`Decode` retains value-relative decode-error context. Callers must not treat
every error offset as an absolute stream position. `InputOffset` includes
bytes consumed from previous buffers.

Every returned `Value` is validated. Validation does not extend its lifetime:
the batch buffer is reused on subsequent calls. Ownership details are in
[value-and-ownership](value-and-ownership.md).

## Repeated Decode state

`Decode(&v)` starts from the variable as the previous call left it. An absent
struct field retains its preceding value, following `encoding/json` semantics.
Decoding a batch into zeroed temporary variables and copying them out would
change that behavior, so decoding across successive calls is serial.

The token state machine tracks open containers and whether an object expects
a key, colon, or value. Interleaving `Token`, `More`, `Value`, and `Decode`
continues from that state. Stream differential tests in
[stream_parallel_test.go](../../stream_parallel_test.go) cover staged and
prefetched paths with decode and token interleaving.

## Batch validation and prefetch

`stageValidate` in [stream_parallel.go](../../stream_parallel.go) can validate
independent container records across workers. The size and element gates are
64 KiB and eight elements, with `streamStageStreak = 2` consecutive `Value`
deliveries before staging is armed. Workers use private `Doc` and index
headers over shared input and masks. They are joined before staging returns.
An element that fails staged validation is checked serially when delivered,
so the serial path supplies the error at that record.

Prefetch in [stream_prefetch.go](../../stream_prefetch.go) prepares the next
batch from bytes already buffered while the caller drains the current one.
It does not read from the `io.Reader`. `fill` joins outstanding work before
moving the buffer. Prepared state is adopted only at its expected starting
offset; otherwise the decoder loads serially. Background errors are left for
the serial path to report. When at least 2 MiB remain, `streamAheadChunk = 1<<20` bounds the next
prefetch region. A smaller remaining region can be indexed as a whole.

These workers prepare indexes and validation state. They do not mutate the
caller's decode destination or run its callbacks concurrently.

## Parallel line reader

`ForEachLineReaderParallel` uses a bounded worker pool to index newline-ended
chunks. `lineWorkers` selects `GOMAXPROCS/2`, bounded between one and four;
one worker uses the serial reader. `parChunkBytes = 1<<20` is the target chunk
size, and `readChunk` extends to the end of the current line. A single long
record can therefore exceed that target.

A queue of result channels preserves input order even when indexing completes
out of order. The callback runs on the calling goroutine, once per delivered
record. Chunk buffers and indexes return to a free list after consumption.
Memory depends on the in-flight chunks and record sizes, rather than total
stream length.

A callback returning false stops delivery without an error. A reported error
also stops delivery; cancellation signals the producer and outstanding results
are drained before workers are joined. Cancellation is cooperative and cannot
interrupt an arbitrary `io.Reader` blocked in `Read`. The API has no context
parameter and does not close a caller's reader.

Each chunk carries an absolute start offset. Syntax errors are rebased to the
whole stream. Completed records preceding a record-validation error in an
indexed chunk are delivered first. [lines_par_test.go](../../lines_par_test.go)
covers order, sequential agreement, stream offsets, stopping, and line endings.

## Whole-document parallel operations

The same index also supports parallel work within a single call:

| Operation | Source and split |
|---|---|
| Structural indexing | [parallel_index.go](../../parallel_index.go): segments with a merge for cross-segment brackets |
| `Parse`, `Valid` | [parse_parallel.go](../../parse_parallel.go), [valid_parallel.go](../../valid_parallel.go): eligible root arrays of containers |
| `Unmarshal` | [unmarshal_parallel.go](../../unmarshal_parallel.go): eligible root arrays into destination slices |
| `Marshal` | [encode_parallel.go](../../encode_parallel.go): eligible element ranges into private output buffers |
| `Compact`, `Indent` | [compact_parallel.go](../../compact_parallel.go), [indent_parallel.go](../../indent_parallel.go): mask-based segments with transform state carried across boundaries |

Indexing and the input transforms use `parallelMinBytes = 8<<20` as their
size gate, with operation-specific shape checks. Parallel marshal uses an
estimated output size of at least 256 KiB, 64 KiB per worker, and at most
sixteen workers. The top-level path first checks the retained output hint;
the nested `[]any` path estimates remaining output from encoded elements. A qualifying size does not guarantee that a parallel split is used.
The differential suites compare results with the corresponding serial paths;
parallel parse and decode fall back to serial processing to determine errors.

## Encoder and limits

`NewEncoder(w)` uses standard-library-compatible defaults. `Encode(v)` writes
the encoded value followed by a newline, using the encoder's retained buffer.
`SetEscapeHTML`, `SetIndent`, and `Options` select output behavior. A writer
error is stored and returned by later `Encode` calls; encoding errors are
returned by the current call. See [stream.go](../../stream.go).

Streaming has no package-defined total-input limit. Individual values require
working memory, and paths that build an index remain subject to `maxDocument`.
For very large arrays or objects, read their elements incrementally with
`Token`/`More` and `Decode` or `Value`. Whole-document `Parse`, `Scan`, and
`OpenFile` enforce the limit described in
[index-and-validation](index-and-validation.md).
