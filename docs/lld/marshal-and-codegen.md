# LLD: marshal, edit and codegen

Source: [marshal.go](../../marshal.go), [options.go](../../options.go),
[valid.go](../../valid.go), [set.go](../../set.go),
[register.go](../../register.go), and
[tools/structgen](../../tools/structgen/).

The package encodes Go values through cached per-type Go functions or
registered encoders, transforms JSON text, and edits values by byte extent.
This document states those contracts; measurements belong in the
[README](../../README.md) and historical decisions in [wrong.md](../wrong.md).

## Entry points and output ownership

| Entry point | Behavior |
|---|---|
| `Marshal(v)` | Returns owned JSON bytes under `Std` options |
| `MarshalTo(dst, v)` | Appends the encoding to the caller's slice; returns the original `dst` on encoding error |
| `MarshalWrite(w, v)` | Encodes the value and writes it without a trailing newline |
| `Options.Marshal`, `Options.MarshalTo`, `Options.MarshalWrite` | The same operations under explicit options |
| `MarshalIndent(v, prefix, indent)` | Marshals, then formats the package's generated JSON |
| `Compact(dst, src)` | Validates input and appends JSON with insignificant whitespace removed |
| `Indent(dst, src, prefix, indent)` | Validates and appends formatted JSON under `encoding/json.Indent` semantics |
| `HTMLEscape(dst, src)` | Rewrites HTML-sensitive characters without parsing the input |
| `SetPath(data, path, v)` | Encodes a replacement with `Marshal` and edits a validated document |
| `SetRawPath(data, path, raw)` | Validates replacement JSON and the document, then edits |
| `DeletePath(data, path)` | Removes a value from a validated document; a missing path is a successful no-op |

`Marshal` and `Options.Marshal` encode into a fresh output buffer sized from
a retained hint. The returned buffer is not handed back to the encoder pool.
`MarshalTo` encodes into pooled temporary storage before appending to `dst`,
so an encoding failure does not partially append a value.

`MarshalWrite` also buffers the complete encoding before calling `Write`.
It returns an encoding or writer error; it is not an incremental encoder for
one large value. `Encoder.Encode` reuses its own buffer and adds a newline.
It retains writer errors for later calls, while encoding errors are returned
by the current call. Both writer surfaces use the error returned by `Write`;
they do not synthesize an error from its byte count. See
[options.go](../../options.go) and [stream.go](../../stream.go).

## Options

The package-level `Marshal` family uses `Std`, whose initial values enable
`EscapeHTML`, `ValidateStrings`, and `SortMapKeys`. `Fast` initially enables
only `SortMapKeys`. The option fields in [options.go](../../options.go) are:

| Option | Meaning |
|---|---|
| `EscapeHTML` | Escapes `<`, `>`, `&`, U+2028, and U+2029 in string output |
| `ValidateStrings` | Replaces invalid UTF-8 with U+FFFD; when disabled, invalid bytes can pass through |
| `SortMapKeys` | Sorts map keys; when disabled, output order follows map iteration |
| `OmitZeroStructFields` | Applies the zero-value omission check to every field, including `IsZero` handling |

`OmitZeroStructFields` uses zero-value semantics: an empty slice or map is
zero only when nil. The field encoder applies this check in addition to any
explicit `omitempty` or `omitzero` checks. The options are independent;
callers selecting non-default options must account for the resulting escaping,
validity, ordering, and field-presence behavior.

## Compatibility and errors

The default facade targets `encoding/json` behavior for supported values,
including tags (`omitempty`, `omitzero`, and `,string`), embedded fields,
map keys, nil values, and marshaler interfaces. `Marshaler`, `Unmarshaler`,
`encoding.TextMarshaler`, and `encoding.TextUnmarshaler` are honored at their
applicable encode/decode positions.

[compat.go](../../compat.go) aliases `RawMessage`, the JSON marshaler
interfaces, and reusable public error types. `SyntaxError` is package-defined
with a byte offset; `Number` is a `Kind` constant, so numeric values selected
by `Decoder.UseNumber` use `encoding/json.Number`.

Cycle detection tracks pointer, map, and slice identities after
`startDetectingCyclesAfter`. A detected cycle and a non-finite float produce
`UnsupportedValueError`; unsupported kinds produce `UnsupportedTypeError`.
Marshaler errors retain the standard-library error wrapping conventions.

Compatibility is checked by the vendored [stdlib suites](../../internal/stdlibtest/),
[differential_test.go](../../differential_test.go), and differential fuzzers.
The matrix covers kinds, nesting positions, marshaler receiver forms, tags,
and registration. Its gates and scope are in [verification](../verification.md).

## Registered encoders

`RegisterEncoder[T](fn)` registers an `AppendFunc` for these positions:

- a top-level value of `T`;
- a struct field, slice element, or array element;
- a map value;
- a pointer target;
- a value held in an interface.

A map key is encoded from its key representation without consulting the
registered value encoder. A field inside another registered type is written
by that enclosing type's `AppendFunc`.

Registration must occur before anything is encoded anywhere in the process.
Package-level variable initializers run before the same package's `init`
functions, so placing registration in `init` is insufficient if an earlier
initializer encodes a value. Registering the same type again before the
boundary replaces its entry.

`RegisterEncoder` panics for a nil function, late registration, or one of the
exact types in `decoderShapeTypes`: `string`, `bool`, `float64`, `int`,
`int64`, `encoding/json.Number`, `[]any`, and `map[string]any`. The
specialized `encodeAny` path writes those types directly.

`registeredEncoders` is separate from `encoderCache`. `freezeRegistry` marks
the first encoding call, including primitive and nil values handled without
compilation. Its first call and `freezeRegistryFor` read the registry under
`registryMu`'s read lock. Registration checks the flag and stores the entry under the write lock.
A late registration therefore panics without modifying the registry or
`registeredInline`. The lock is released before recursive encoder compilation.
Subsequent encoding calls check an atomic flag without taking the lock.

Registered types bypass the relevant scalar, slice, and interface shortcuts:
`encLeafOf`, `compileSliceEncoder`, and `registeredInline` ensure that value
positions resolve the registered encoder. [register_test.go](../../register_test.go)
and the registration differential matrix exercise those positions.
Registering `any` also disables the direct `[]any` and `map[string]any`
shortcuts so their static interface positions use that encoder. A named
slice with a registered encoder or an applicable custom marshal method is
encoded as a whole; the parallel slice path cannot split its output.

`AppendFunc(dst, p, opts)` must append exactly the bytes `Marshal` would
produce for the registered type under those options, including field order
and escaping. It has no error return and its output is not validated at run
time. A custom encoder therefore needs a differential against the ordinary
encoding behavior.

The primitives are `AppendString`, `AppendInt`, `AppendUint`, `AppendFloat`,
and `AppendBool`. `AppendFloat` takes a bit width of 32 or 64 and emits a
shortest round-trip representation. Width 32 first converts to float32.
NaN and infinities, including overflow during that conversion, cause a panic
before any bytes are appended. A registered encoder's adapter converts this
private failure into `*encoding/json.UnsupportedValueError`; user callback
panics retain their ordinary behavior. These helpers are defined in
[register.go](../../register.go) and use the package's encoding primitives.

## Generated encoders

`tools/structgen` emits Go code and an `init` registration for supported named
struct types. The ordinary Go toolchain compiles the generated file; there is
no runtime machine-code generation.

The generator's `plan` and `describe` functions in
[main.go](../../tools/structgen/main.go) accept supported scalar fields,
slices, named nested structs, and single pointers where their field shapes
are supported. They decline embedded fields, unsupported tag options, keys
requiring escaping, custom marshal methods, anonymous structs, byte slices,
pointer-to-pointer fields, maps, interfaces, and other unsupported shapes.
A declined type continues to use the ordinary encoder.

Generated encoders select a separate body when `OmitZeroStructFields` is
enabled. Zero checks honor `IsZero` methods and otherwise inspect the full
field value, including fields excluded from JSON. Explicit field tags still
apply independently of that option.

[internal/gentest/current_test.go](../../internal/gentest/current_test.go)
checks that committed output matches generation; the accompanying
[generated-encoder tests](../../internal/gentest/gen_test.go) compare its
output with the ordinary path.
[Non-finite fixtures](../../internal/gentest/nonfinite_test.go) check error
types, text, scalar values, and output rollback across generated field shapes
and public encoding entry points.

## Text transforms, edits, and parallelism

`Compact` and `Indent` validate caller-supplied JSON before committing output
to the destination buffer. `MarshalIndent` can omit that grammar check because
its input comes from this package's own marshal operation. Whitespace inside
strings remains significant. `HTMLEscape` only rewrites text; it does not
establish that its input is valid JSON.

Edits return independent bytes and do not write through `data`. Paths use the
lookup grammar without wildcards; empty paths, wildcard paths, and invalid
UTF-8 paths are rejected. `SetPath` creates missing structure. A numeric
component creates a new array only for zero, or follows an existing array;
a position beyond an existing array appends rather than padding with nulls.
`DeletePath` removes the associated key and separator where needed. See
[set.go](../../set.go) and [set_test.go](../../set_test.go).

Parallel marshal in [encode_parallel.go](../../encode_parallel.go) writes
eligible element ranges into private buffers, then joins them in input order.
Parallel compact and indent partition mask-based work and carry the transform
state across segments. Their differential tests compare byte output with the
serial paths. Size and shape gates are described in
[streaming-and-parallelism](streaming-and-parallelism.md).
