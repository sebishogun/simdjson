# LLD: marshal, edit and codegen

Low-level design for producing JSON — `Marshal` and friends, `Options`, the
`encoding/json` compatibility surface, the edit APIs, and the generated-encoder
seam (`RegisterEncoder`, `Append*`, `tools/structgen`). Every claim cites the
current source; compatibility claims are held by the vendored stdlib tests and
the differential fuzzers, not by inspection (marshal.go:20-24; README
Correctness).

## The entry points

| function | source | contract |
|---|---|---|
| `Marshal(v)` | marshal.go:25 | `encoding/json.Marshal`'s contract — same escaping, tags, sorted map keys, nil treatment — via a per-type compiled encoder |
| `MarshalTo(dst, v)` | marshal.go:56 | appends to the caller's buffer, returns the extended slice; on error `dst` is returned unchanged |
| `MarshalWrite(w, v)` | options.go:132 | writes exactly the value to `w`; "the shape encoding/json/v2 added" — not `Encoder.Encode`, which appends a newline |
| `Options.Marshal` / `MarshalTo` / `MarshalWrite` | options.go:73, 96, 118 | the same three under explicit options |
| `MarshalIndent(v, prefix, indent)` | valid.go:387 | `Marshal` followed by an indent that skips the grammar walk — "the bytes between them are this package's own output, compact and valid by construction" (valid.go:382-386) |
| `Compact(dst, src)` | valid.go:140 | whitespace removed; "it validates as it copies" and leaves `dst` as it was on invalid input, exactly like encoding/json |
| `Indent(dst, src, prefix, indent)` | valid.go:218 | byte-for-byte what `encoding/json.Indent` produces, including the space after a colon and `{}` on one line |
| `HTMLEscape(dst, src)` | valid.go:430 | `<`, `>`, `&`, U+2028, U+2029 → `\u` escapes; "It does not parse", matching encoding/json |
| `SetPath(data, path, v)` | set.go:33 | byte-range edit, encoding `v` with `Marshal`; missing structure is created; wildcards are an error |
| `SetRawPath(data, path, raw)` | set.go:46 | the same with pre-encoded bytes |
| `DeletePath(data, path)` | set.go:79 | removes the value at the path |

The edit APIs "return a new slice and never write through the input"
(set.go:6-11), and — unlike sjson — validate the document and the replacement
before splicing; that validation contract is the measured price of the sjson
comparison row (README "Editing, streaming and files").

## Options

`Options` (options.go:10-53): `EscapeHTML` (on by default, so output can be
embedded in a page), `ValidateStrings` (invalid UTF-8 → U+FFFD, what
encoding/json does), `SortMapKeys` (on in `Std`; off, "the same map encodes
differently on successive calls" — fatal for a cache key, an ETag or a
signature), `OmitZeroStructFields` (every field holding its type's zero value
dropped, following `omitzero` semantics). "The defaults match encoding/json
exactly, because a drop-in replacement that quietly produces different bytes is
worse than a slow one" (options.go:7-9).

`Std = {EscapeHTML, ValidateStrings, SortMapKeys}` is what the package-level
`Marshal` uses (options.go:55-57). `Fast` gives up HTML escaping and UTF-8
validation but keeps sorted keys: "Not sorting them is a bigger change than a
few percent ... Set SortMapKeys to false deliberately if that is wanted"
(options.go:59-70).

## encoding/json compatibility

- **Tags**: `omitempty`, `omitzero` and `,string` are honoured (README
  "encoding/json drop-in"); unmarshal side has tag handling,
  case-insensitive field matching, embedded structs and null rules, "each of
  them was found by the fuzzer rather than by reading the documentation"
  (unmarshal.go:16-24).
- **Interfaces**: `Marshaler`, `Unmarshaler`, `encoding.TextMarshaler` /
  `encoding.TextUnmarshaler` are honoured (README); `Marshaler`/`Unmarshaler`
  are aliases of the stdlib interfaces (compat.go:35-41).
- **Types**: `RawMessage` is an alias for `json.RawMessage` — "the two are the
  same type" (compat.go:18-23). Error types (`UnmarshalTypeError`,
  `InvalidUnmarshalError`, `UnsupportedTypeError`, `UnsupportedValueError`,
  `MarshalerError`) are aliases so a caller's type switch keeps working
  (compat.go:43-68). `SyntaxError` is defined here because it must be
  constructible (simdjson.go:55-58). `Number` has no alias; it collides with
  the `Kind` constant and is reached via `json.Number` (compat.go:26-29).
- **Escaping**: the encoder escapes `"`, `\`, control bytes and (under
  `EscapeHTML`) `<`, `>`, `&`, U+2028 and U+2029 — the `0xE2` lead-byte rule
  is documented in wrong.md's escape entries. The escape scan is a split:
  the vector kernel on the two-byte set, the word loop on the six-byte one,
  because a set containing `0xE2` stops on real text (wrong.md, "The set
  decides whether a vector scan pays").
- **Determinism**: under `Std`, output is byte-identical to encoding/json and
  map keys are sorted; the differential fuzzers demand "the same bytes and the
  same error-or-not, not merely the same meaning" (README Correctness), and
  `internal/gentest` holds structgen output to the reflect path
  (internal/gentest/current_test.go:1-9). The one deliberate difference:
  `MarshalIndent` skips the re-validation `Indent` runs on outside input
  (valid.go:382-386).
- **Conformance**: the vendored stdlib decode/encode/stream/tag tests run in
  the ordinary suite (internal/stdlibtest/*; README Status).

## Cycle, pointer and value rules

Pointer/map/slice cycle detection follows "encoding/json's exact scheme: free
until the pointer/map/slice nesting depth passes startDetectingCyclesAfter,
then every revisited address is an UnsupportedValueError instead of a stack
overflow" (marshal.go:73-81). Non-finite floats are `UnsupportedValueError`
via the aliased stdlib error (compat.go:63-64).

## Registered and generated encoders

`RegisterEncoder[T](fn)` (register.go:49) installs an encoder for `T` used
"for Marshal and everything built on it — including T appearing as a struct
field, a slice element or a map value" (register.go:38-41). It must be called
before the first encode containing `T`; "Registering after a type has been
encoded once has no effect"; registering twice replaces (register.go:42-48).

`AppendFunc`'s contract "is exact and unforgiving, because nothing checks it
at run time: the bytes written must be the bytes Marshal would have written
for the same value under the same Options, including the escaping and the
field order" — "whatever writes one owes a differential test against Marshal"
(register.go:28-36). The primitives are the same code `Marshal` uses, exported
"so that generated code cannot drift from it" (register.go:64-91):
`AppendString(dst, s, opts)`, `AppendInt`, `AppendUint`, `AppendFloat(dst, v,
bits)` (shortest round-trip form; `bits` is 32 or 64), `AppendBool`.

"It is NOT a JIT. Nothing is assembled or compiled at run time" (register.go:19-21).

`tools/structgen` emits `simdjson_gen.go` with an `init` that registers an
encoder per named type (tools/structgen/main.go:8-14). It declines whatever it
cannot prove byte-identical: embedded fields, tag options, keys needing
escaping, types with their own `MarshalJSON`/`MarshalText`, anonymous structs,
`[]byte` (base64), pointer-to-pointer, maps, interfaces, unsupported basics —
"decline anything not fully understood rather than guess" (main.go:241-278,
280-328). A declined type "keeps the reflect encoder, which is correct and
slower. Partial coverage is fine; wrong coverage is not" (main.go:15-17).
Generated code is held current: `internal/gentest` fails if the committed
generated file drifts from what the generator produces now
(internal/gentest/current_test.go:1-9), and the differential asserts
byte-identity with the reflect path (internal/gentest/gen_test.go).

Why the seam exists: the compiled field-table loop keeps six to eight values
live across the per-field call and the register allocator spills them, while
straight-line code keeps two — measured 43,354 ns against 52,409 on
twitter-decoded-into-struct (register.go:4-13). The measured size of the walk
it replaces is in the README ("Generated encoders") and the wrong.md floor
entries.

## Ownership, allocation and writer errors

- `Marshal` encodes straight into the buffer it hands back, and the pool
  carries the last output size as a hint so the next buffer arrives pre-sized
  (marshal.go:26-48).
- `MarshalTo` appends to the caller's slice; "The shape a server wants: one
  buffer, reused across responses" (marshal.go:51-55).
- `MarshalWrite` writes the encoded bytes once and returns the writer's error
  (options.go:118-129). A short write is the writer's contract: `Encoder.Encode`
  stores any write error and repeats it on every later call (stream.go:1149-1152);
  `MarshalWrite` returns it directly.
- Parallel `Marshal` shards a top-level slice's element ranges across pooled
  worker states and stitches in order, byte-identical to the serial encode "by
  construction" and held there by the differential (encode_parallel.go:4-15).

## What the record says about the escape/emit wall

The small-struct `Marshal` row is sonic's (~2×), and the decomposition in
wrong.md is the standing finding: the escape algorithm, the field-table walk,
and the primitives are each at their floor or measured dead — "The row is
terminal for this architecture, now by decomposition rather than exhaustion"
(wrong.md, "The small-Marshal row, decomposed to its end"). `structgen`
recovers the walk's share (~11%); the rest belongs to a mechanism — a
reservation-based fused writer — this package has chosen not to have. Do not
re-open this without new evidence; the roadmap says the same.
