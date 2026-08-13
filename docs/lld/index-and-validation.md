# LLD: index construction and validation

Low-level design for how a document becomes an index, what the index is, and
what each entry point proves about the input. Every claim cites the current
source; when the code and an older document disagree, the code wins here.

Canonical companions: [architecture](../architecture.md) for where this sits in
the pipeline, [value-and-ownership](value-and-ownership.md) for what navigation
does with the index, [verification](../verification.md) for how all of it is
tested, [wrong.md](../wrong.md) for the representations that were tried and
lost.

## Entry points and their contracts

| function | source | what it does | what it proves |
|---|---|---|---|
| `Parse` | simdjson.go:253 | index + grammar descent, returns `*Doc` | everything `encoding/json` rejects, rejected |
| `Scan` | scan.go:28 | index + root identification, no descent | strings terminated, quotes balanced — nothing else |
| `MustParse` | api.go:87 | `Parse` that panics instead of returning an error | same as `Parse` |
| `(*Parser).Parse` / `(*Parser).Scan` | simdjson.go:240, scan.go:40 | `Parse`/`Scan` reusing the parser's index buffers | same as the package functions |
| `Valid` | valid.go:73 | bool, the same grammar `encoding/json.Valid` applies | fuzzer-checked byte-for-byte agreement |
| `GetPath` | path.go:79 | `Scan` + `Doc.Path` for one dotted path | only the walked part; malformed input yields `Invalid` |
| `GetMany` | api.go:46 | `Parse` + one `Doc.Get` per path | whole document validated; missing path yields `Invalid` in that slot |
| `Skip` | api.go:68 | `Scan` + root extent | first complete value located; trailing bytes are not an error |

`Parse` and `Scan` both keep the caller's `data` — it is not copied — and
navigation reads from it without writing. Strings do not alias it except via
`Value.StringNoCopy` and `Value.Raw`: `Value.String` returns a fresh copy in
every case (see the ownership LLD). The claim in `Parse`'s comment that
"every string a Value yields points into it unless the string contains an
escape" (simdjson.go:251-252) is a stale source-doc defect, noted here rather
than edited. This is the root of the ownership rules in
[value-and-ownership](value-and-ownership.md).

## The index

`type index` (structural.go:76):

- `pos []int32` — bracket positions (`{`, `}`, `[`, `]` outside strings),
  ascending (structural.go:77);
- `match []int32` — for each entry of `pos`, the index of its partner bracket
  (structural.go:172);
- `inStr []uint64` — one bit per byte, set where the byte is inside a string
  literal; the opening quote is set, the closing quote is not, so finding a
  string's end is the search for the next clear bit (structural.go:95-99);
- `wsw []uint64` — the whitespace mask (only built by the validating path;
  nil after `Scan`, where the byte loop stands in) (simdjson.go:207-210,
  scan.go:63-66);
- `quote`, `esc`, `structural`, `ctl`, `ws` — the raw mask regions written by
  `simd.JSONMasks`, one word per byte of document, capacity-clipped per region
  so reuse cannot silently extend one view into its neighbour (structural.go:427-434);
- `stage1` — the `JSONStage1` kernel's out buffer: `inStr`, `wsw` and the
  escape-verification targets, three `nw`-word regions in one allocation
  (structural.go:90-93);
- `spill` — the fused `JSONValid` kernel's container-stack overflow, 160 words
  ≈ nesting 10,304 deep before the kernel hands back −1 and the staged walk
  takes over (structural.go:84-88).

Stage one emits deliberately little: the bracket positions and their pairing,
not every structural character and not every token — both were tried and both
are slower here (structural.go:19-21; wrong.md entries 2 and the
pseudo-structural measurement).

**Sizing.** A bracket position is an `int32`, and the index is already about
0.93× the document (structural.go:258-260). This is why `Parse` and `Scan`
cap at 2 GiB: `maxDocument = 1<<31 - 1` (structural.go:1070), enforced at the
top of the builder with an error that names the alternative:

> "document larger than 2 GiB; use a Decoder, which streams and has no limit"
> (structural.go:262-263)

The limit is real, not comment-shaped. It was once half of what was documented:
the bracket stack packed an entry index and the opening kind into one `int32`,
so the index got 31 bits and overflowed its sign at 2^30 entries — reachable
inside 2 GiB — panicking with `index out of range [-1073741823]`. The stack is
`int64` now (structural.go:172-177, 1054-1068), with a repro test gated on an
environment variable because allocating a gigabyte is not something the suite
does by default (wrong.md, "A size limit the code did not honour").

Raising the cap to 4 GiB by making `pos` and `match` unsigned was considered
and rejected: a signedness change through the binary search and every consumer
of `match`, in the hottest code here, for a capability the limit's answer —
`Decoder` — does not need (structural.go:1065-1069). The open route to a larger
limit is a per-chunk base (competition.md:133-139; roadmap.md).

## Stage one: from bytes to masks to pairs

One `simd.JSONMasks` call writes five mask regions — quote, escape, structural,
control, whitespace — asking only for the ones the caller reads (structural.go:413-426).
The mask work is then Go word arithmetic (structural.go:452-530):

- which quotes are escaped: an add that propagates a carry through each
  backslash run (`escapedMask`);
- which bytes are inside a string: a prefix XOR of the surviving quote mask,
  two words interleaved so the shift chains overlap (structural.go:459-467);
- which structural characters survive: an and-not.

On the validating, non-partial path the whole word pass is replaced by
`simd.JSONStage1` — escapes, quote parity via carry-less multiply, the in-string
mask, both counts, the control check and the escape worklist in one kernel call
(structural.go:491-528). Partial mode keeps the Go loop because the kernel does
not speak partial-mode error notes (structural.go:493-494). Two builder shapes
share this code: `buildIndexWhole` for documents up to `wholeDocMax = 4<<20`
(structural.go:1091) and the windowed loop above it, chosen because a window
sweep from 4 KiB to 64 MiB came out flat (structural.go:1052-1054).

**Parallel.** Past `parallelMinBytes = 8<<20` (parallel_index.go:65), with a
segment per 4 MB and at most sixteen workers, stage one runs across cores with
a serial merge for the bracket pairs that cross segments. The contract is
bit-identity with the serial path — same `pos`, `match`, `inStr`, `wsCount`,
`noWS`, and on bad input the same error chosen by the serial loop's own
ordering (parallel_index.go:13-15). Three cross-segment dependencies exist; two
are removed by construction (boundaries advanced until the byte before them is
not a backslash) and the in-string parity is computed: per-segment counts under
a carry-in of zero, a serial prefix XOR fixing every segment's carry-in, and
the bracket count under a carry-in of one derived by subtraction with no second
pass (parallel_index.go:17-58). Phase one deliberately repeats the kernel work
phase two does: caching the masks would mean writing and re-reading five
full-length arrays (parallel_index.go:59-63). Parallel nesting depth is unknown
at build time — the sentinel `depthPos = -2` — and `scanRootInto`'s capped
callers decide for themselves with a walk amortized by a length compare
(scan.go:71-98).

## Stage two: the descent that proves the grammar

`Parse` runs a recursive descent over the index — `validateValue` (simdjson.go:754),
`validateObject` (simdjson.go:938), `validateArray` (simdjson.go:992) — after
which `navigating` is set and every container extent comes from `matchBracket`
(simdjson.go:1029), a cursor-plus-gallop-plus-bisect lookup with a comment
explaining why each piece exists (simdjson.go:1031-1063).

What the descent checks, beyond balanced brackets (which the index already
guarantees): a non-string key, a missing colon, a trailing comma, `{"a"}` —
all rejected because "an index-only parse accepts" them (simdjson.go:931-937).
Numbers are grammar-checked in one pass (`number`, simdjson.go:512-619) with a
SWAR digit-run for the fraction (simdjson.go:562-604); a leading zero admits no
more digits, which is what rejects `01` (simdjson.go:546-548). Trailing junk
after a number is rejected by the caller expecting a comma or closer
(simdjson.go:509-511). String bodies were validated during stage one
(checkEscapes, structural.go:341-378), so the descent only finds their ends
(simdjson.go:478-480, 959-960).

Nesting is capped at `maxNestingDepth = 10000`, drawn where encoding/json draws
it, so "a drop-in draws the same line" (simdjson.go:1114-1116, 212-217). The
cap is enforced in both validation walks and in `scanRootCapped` for
decode-bearing callers; `Scan` itself stays loose by its own contract
(scan.go:54-58).

**Error contracts.** `SyntaxError` is a defined type with `Offset` in bytes,
`Offset` being `pos+1` because that is what `encoding/json` means by the field
(simdjson.go:47-64, 71-81). A document with content after the root value fails
with `trailing data` (simdjson.go:277-279). In the parallel path the error is
the one the serial loop would have produced, ordered by window, then pass
within the window, then byte position (parallel_index.go:80-95).

**Malformed input never panics and never hangs.** The index is "still
consistent, so nothing reads out of bounds and nothing panics" (scan.go:20-21);
the array-element scan requires its commas (`separator`, stream.go:200-216 —
the `[01]` bug, wrong.md); a truncated array cannot spin because a number
ending at end-of-stream is a complete number (stream.go:673-693; wrong.md "A
truncated array hung the decoder forever"). Both were fuzz-adjacent findings,
and the fuzz targets that missed them are recorded alongside the fixes.

## Validating vs non-validating

`Scan` builds the same index and identifies the root (scan.go:49-51), skipping
the descent. What is still checked, because the index cannot be built without
it: every string is terminated and quotes balance (scan.go:23-25). Everything
else — missing colons, trailing commas, `10.`, invalid escapes — is accepted,
and the values around it "may come back wrong or absent instead of failing"
(scan.go:17-21). `GetPath` deliberately uses this path: it indexes without
validating, "which is exactly the contract gjson.Get has" (path.go:13-16), and
its documented promise is that a document that does not parse yields `Invalid`
(path.go:76-78). `Value` in a stream is the opposite: it validates before
returning, because "a caller stepping through a stream is asking 'is this a
record'" (stream.go:332-335).

`Valid` has a third shape. Below the parallel threshold and away from
number-dense documents it is one fused kernel pass — classification, escapes,
quote parity, the control check, escape validation and the grammar walk, no
mask buffers — gated per tier (`fusedValidOK`, valid.go:52-55) and routed away
from number-walls by a 2 KB head probe (`numberDense`, valid.go:57-71). The
staged pipeline remains for everything that needs an index afterwards and for
the −1 nesting answer (valid.go:80-95). Where the mask-walk is cheaper than the
descent — documents with real whitespace — `validTokens` is chosen over
`validateValue` by `wsCount*wsDenom > len(data)` (valid.go:111-133).

## Parser reuse and scratch

`Parse` allocates a fresh index per call; a `Parser` reuses it, so the second
and later documents allocate almost nothing (simdjson.go:226-233). A `Parser`
is not safe for concurrent use (simdjson.go:233), and a `Doc` returned from it
borrows its buffers and is only valid until the next call on the same parser
(simdjson.go:239). `Unmarshal` pools the scratch instead: `indexPool` recycles
the masks, bracket array and in-string words (indexPool declared at
unmarshal.go:27-34), and `docPool` recycles the `Doc` header (declared at
unmarshal.go:1090-1092, borrowed and returned at the use site unmarshal.go:51-60).
`Valid`, `Compact` and `Indent` take the
same pool path (valid.go:74-79, 142-146, 219-224).

## Tier dispatch and platform scope

The root module builds on `simd v1.20.0` (go.mod), whose kernels are committed
assembly with per-ISA dispatch; the package itself runs the same Go on amd64,
arm64, riscv64, s390x, ppc64le and loong64 (simdjson.go:4-7). The test suite
runs the host against `scalar`, `sse2`, `avx2` and `avx512` selections and
against `-tags purego` (Makefile:25-32; README Correctness). The fused-Valid
kernel is marked usable on sse2, avx2, avx512, neon, sve2 and rvv — the tiers
whose `simd.JSONValid` is the kernel rather than its Go reference (valid.go:52-55).
Everything below `-tags purego`/`scalar` is the portable reference implementation.
