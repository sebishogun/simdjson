# LLD: streaming and parallelism

Low-level design for the streaming surfaces — `Decoder`, `Encoder`,
`ForEachLine*` — and for the parallelism inside them: batch validation staging
and one-batch-ahead prefetch. The deep-dive on how other libraries parallelise,
and where this one should, is [parallelism](../parallelism.md); this document
states the shipped contracts, with the source that establishes each.

## Decoder surface

`NewDecoder(r io.Reader)` (stream.go:99) returns a `Decoder` that "may read
more from r than it needs to answer a call to Decode; whatever it has read and
not used is available from Buffered" (stream.go:96-98).

| method | source | contract |
|---|---|---|
| `Decode(out)` | stream.go:288 | reads the next value; `io.EOF` when the stream holds no further value |
| `Value()` | stream.go:342 | next value without decoding it; validated before return; borrows the batch; `io.EOF` at exhaustion |
| `Token()` | token.go:44 | next syntactic element: `Delim` for a bracket, else string/number/bool/nil as `Token`; object keys come back as strings; commas and colons consumed, never returned; interleaves with `Decode` — after the opening bracket, `Decode` reads elements |
| `More()` | stream.go:142 | whether another element/value is coming; cursor does not move on "no" |
| `UseNumber()` | stream.go:105 | numbers in `any` become `json.Number` (the digits as written), not `float64` |
| `DisallowUnknownFields()` | stream.go:109 | error when input names a field the destination struct does not |
| `InputOffset()` | stream.go:113 | stream position just after the most recently decoded value |
| `Buffered()` | stream.go:117 | reader over bytes read but not consumed |

`Token` and `Delim` are aliases of the `encoding/json` types so token code
moves across the import line unchanged (token.go:26-32). `Token` exists for the
one thing nothing else here can do: "a single enormous *array* ... Reading the
opening bracket as a token and then decoding the elements one at a time is how
that document gets handled at all" (token.go:5-17). The `Value`-handed-over by
`Value()` validates what it returns: "a caller stepping through a stream is
asking 'is this a record' and the answer has to mean something. That costs
about a third of the throughput and is not optional" (stream.go:332-335).

## Framing: how a batch is found

The stream is indexed per **buffer**, not per value: "Building it is five
vector passes and a pool fetch, which is the right price for a megabyte and an
absurd one for the hundred-byte record" — per-value it measured four times
slower than goccy (stream.go:42-50). The buffer, not the value, is the unit
(wrong.md, "A structural index per value is the wrong unit for a stream").

- `load` (stream.go:407) — top-level values: partial-mode index over the
  buffer, `safeEnd` giving "one past the last top-level container that closed"
  (stream.go:412-419; structural.go:380-389 for how syntax notes are deferred
  past `safeEnd`). A chunk that fails to index drops to `single` mode — one
  value per index for the rest of that buffer — so the error arrives "at the
  value that actually causes it, which is where encoding/json puts it too"
  (stream.go:452-474).
- `loadBatch` (stream.go:530) — elements of an open container, stopped at the
  closing bracket. This is "what C++ simdjson's parse_many does and for the
  same reason" (stream.go:515-529).
- `loadWindow` (stream.go:602) — fixed 64 KiB window (`streamChunk = 64<<10`,
  stream.go:829) indexed first, batch boundary read off the index, replacing a
  scalar framing pass that cost half the run (stream.go:572-601).
- `elementsThrough` (stream.go:631) — the fallback boundary scan; batches are
  bounded by **bytes** (`streamChunk`), not count, because count-batching
  measured slower on the 10 GB array (stream.go:660-667).
- `loadOne` (stream.go:673) — exactly one value, for the last element before a
  refill or one that will not index; a number ending at end-of-stream is a
  complete number, "the end of the input is the end of the value" (stream.go:678-693).

**Lifetime.** Every `Value` from `Value()`/`ForEachLine*` points into a reused
batch buffer: "The returned Value is only valid until the next call"
(stream.go:337-339). That reuse "is the whole reason a ten gigabyte stream fits
in twenty megabytes" (stream.go:338-340; lines.go:41-42) and is the top row of
the lifetime table in [value-and-ownership](value-and-ownership.md).

**Errors.** `io.EOF` ends a read loop; a value cut short at end of stream is
`io.ErrUnexpectedEOF` (stream.go:497-505), unless the buffered prefix already
holds a definite syntax error, which is reported "where stdlib's scanner would,
not as a truncation" (`pendingSyntaxErr`, stream.go:1158-1169). Stream error
offsets are absolute: `errBase` shifts batch-relative positions into stream
coordinates (simdjson.go:125-128). `Decoder.Decode` reports offsets relative
to the value being decoded, like encoding/json, via `errBase = -i`
(stream.go:126-128).

## Serial Decode state contract

`Decode` cannot be fanned out, and the reason is contract, not machinery:
decoding element *k* into the caller's variable starts from that variable's
state after element *k−1* — "absent struct fields keep their prior values,
matching encoding/json" (stream_parallel.go:17-22). Predecoding a batch into
fresh slots and copying out "would silently change what repeated Decode(&v)
leaves behind whenever a record omits a field an earlier one set"
(stream_parallel.go:20-22; docs/parallelism.md, "the wall Decode sits
behind"). The chain is serial by construction; only overlap remains available
(see Roadmap). `Token` interleaving is part of the same state machine — the
`tstack`/`inItem`/`wantKey`/`afterKey` bookkeeping at stream.go:64-72, and the
`afterKey` colon rule so a key followed by something other than a colon comes
back as a key and then an error, where encoding/json reports it (stream.go:218-242;
token.go:60-63; wrong.md "Two green fuzzers either side of a broken
interaction").

## Parallelism that IS shipped

**Batch validation staging** (stream_parallel.go). `Value`'s validation walk
"is side-effect-free and per-record independent, so when load produces a batch
of top-level container values, the walk fans across workers" (stream_parallel.go:3-15).
Gates: batch ≥ 64 KiB and ≥ 8 elements, and `streamStageStreak = 2` consecutive
`Value` deliveries so "a caller reading one value from a large buffer never
pays for validating the rest" (stream_parallel.go:34-43). Workers run the
ordinary `validateValue` on private `Doc` headers over the shared index
(stream_parallel.go:120-127). "Workers are joined before load returns" — staging
never changes what is read or when (stream_parallel.go:24-27). A rejected
element "is re-validated serially at delivery, so the caller sees exactly the
serial error at exactly the serial position" (stream_parallel.go:14-15).

**One-batch-ahead prefetch** (stream_prefetch.go). "While the caller drains a
batch, a background task prepares the next one from bytes ALREADY in the
buffer: skip the gap, build the partial-mode index, scanRoot, and — when the
Value staging is armed — validate it too" (stream_prefetch.go:5-8). The task
never touches the reader: "a slow stream just leaves the prefetch idle, and the
reader-facing semantics — what is read, when, Buffered(), InputOffset() — are
byte-for-byte those of the serial path" (stream_prefetch.go:9-13). `fill` is
the single join point because it is the only thing that moves `d.buf`
(stream_prefetch.go:15-17); a swap is taken only when the cursor sits exactly
where the preparation started — anything else "just fails the guard and loads
serially, wasting the background work and nothing else" (stream_prefetch.go:19-21).
Background errors are never surfaced; the serial path produces the identical
error (stream_prefetch.go:21-24). Batches are capped at `streamAheadChunk =
1<<20` so one buffer spans several and the task always has the next one
(stream_prefetch.go:32-38).

**ForEachLineReaderParallel** (lines_par.go:133) — minio's chunked shape with
its three defects fixed: a fixed worker pool instead of a goroutine per chunk,
absolute chunk-start offsets so errors rebase into the stream, and cancellation
— "the first error, or a false from the callback, cancels the reader and the
workers drain" (lines_par.go:6-31). Order is kept by "a channel of channels"
future queue (lines_par.go:28-31). `fn` runs on the calling goroutine in input
order and needs no locking (lines_par.go:119-121). `ForEachLine` and
`ForEachLineReader` (lines.go:35, 43) are the serial surfaces; a callback
returning false stops the walk without error, and invalid input "is returned
as an error carrying the offset" — unlike gjson's `ForEachLine`, which "stops
silently at the first chunk that does not parse" (lines.go:14-16, 26-30).

**Whole-document parallel family** — stage one (parallel_index.go), the
validating walk (parse_parallel.go), `Valid`'s walk (valid_parallel.go),
`Unmarshal` into a slice (unmarshal_parallel.go), `Marshal` (encode_parallel.go),
`Compact` (compact_parallel.go), `Indent` (indent_parallel.go) — all gated
past `parallelMinBytes = 8<<20` (parallel_index.go:65) and all holding
byte/bit-identity with their serial paths by differential. `Marshal` gates on
output-size hint ≥ 256 KiB, 64 KiB per worker, sixteen workers
(encode_parallel.go:16-33).

## Encoder

`NewEncoder(w)` matches encoding/json defaults: HTML escaped, strings
validated (stream.go:1100-1104). `Encode` writes the value followed by a
newline — "a stream of values written by an Encoder is newline-delimited JSON"
(stream.go:1142-1147) — encoding into the encoder's own buffer rather than
through `MarshalTo`, whose pooled-buffer copy would be "the whole record, once
per record, to no purpose" (stream.go:1124-1127). `SetEscapeHTML` (on by
default, stream.go:1106-1107), `SetIndent` (empty indent turns it off,
stream.go:1109-1113), `Options` sets the whole option set at once, "which is
how the non-validating mode is reached from a stream" (stream.go:1115-1117). A
write error is sticky: stored and returned for every later `Encode`
(stream.go:1120-1122, 1149-1152). The encoder "keeps its own encoder rather
than borrowing one per call ... sync.Pool.Get and Put were 2.4% of a stream"
(stream.go:1093-1097).

## Ordering, backpressure, cancellation, concurrency

- **Ordering** is delivery-order: staged batches deliver in input order, the
  prefetch swaps only the exact next batch, the parallel reader delivers
  futures FIFO (lines_par.go:28-31). Out-of-order completion with reordering is
  "available and untried" — more machinery than the problem has yet been shown
  to need (parallelism.md:142-145).
- **Backpressure** is the reader itself: the prefetch works only on bytes
  already buffered, and there is no unbounded queue — a slow stream "leaves
  the prefetch idle" (stream_prefetch.go:11-13).
- **Cancellation** is callback-driven: `fn` returning false stops the walk
  without error (lines.go:29-30), and in the parallel reader cancels the
  reader and drains the workers (lines_par.go:128-130). There is no context
  parameter anywhere in the package; that is the shipped state.
- **Concurrency**: a `Decoder` and an `Encoder` are single-goroutine objects by
  design (stream.go:1093-1097; the `Decoder`'s shared mutable `buf`/`doc`/
  `fnTyp`). Concurrency in this package is parallelism inside a call, or one
  object per goroutine — never one object shared.

## The large-document boundary

`Parse`/`Scan` cap at 2 GiB (index-and-validation.md; structural.go:262-263).
The streaming side has **no package-defined total-input limit**: the `Decoder`
processes a stream incrementally, and the 10 GB row — 2.93 M records — ran in
under 20 MB of heap (README "At a gigabyte and beyond"; structural.go:260-261).
`OpenFile` also stops at `maxDocument` and says so in its error, naming
`NewDecoder` and `ForEachLineReader` (mmap_unix.go:58-62). The README's
streaming tables and the 10 GB rows are the measured record; the shape of the
streaming value loop — batches capped so the buffer holds the next one, a
background task preparing it — is documented in the README "How it works"
section and sourced above.
