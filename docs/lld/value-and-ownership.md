# LLD: Value, ownership and lifetime

Source: [simdjson.go](../../simdjson.go), [value.go](../../value.go),
[api.go](../../api.go), [path.go](../../path.go), and
[unmarshal.go](../../unmarshal.go).

A `Value` is a cursor into a document. This document describes navigation,
typed access, and the lifetimes of copied and borrowed results. Index
construction is described in [index-and-validation](index-and-validation.md).

## Document and cursor state

`Doc` holds the input bytes, an index, a root `Value`, and mutable navigation
and decode state. Its decode storage includes:

- `strbuf`, append-only chunks holding decoded string bytes;
- `anySlab`, backing arrays for decoded `[]any`, and `anyvals`, temporary
  array-construction storage;
- `f64buf`, float payloads boxed into `any`;
- `scratch`, a reusable buffer for unescaping one string before interning it;
- traversal cursors, whitespace-skip state, depth, error context, and decoder
  options.

`Value` contains `d *Doc`, `kind Kind`, and the byte offsets `start` and `end`.
The kinds are `Invalid`, `Null`, `Bool`, `Number`, `String`, `Array`, and
`Object`. Holding a cursor retains its document; it does not make borrowed
input or reusable index storage immutable.

## Navigation

| Method | Contract |
|---|---|
| `Doc.Root` | Returns the top-level value |
| `Doc.Get(path ...string)`, `Value.Get(path ...string)` | Follows object keys; an absent key or non-object yields `Invalid` |
| `Value.Key(name)` | Looks up one object field; missing or non-object yields `Invalid` |
| `Value.Index(n)` | Returns an array element; negative, out-of-range, or non-array yields `Invalid` |
| `Value.Len()` | Counts array elements or object fields; returns zero for other kinds |
| `Value.Path(path)`, `Doc.Path(path)` | Follows a dotted path; the empty path returns the starting value |
| `Value.ForEach(fn)` | Visits array elements until the callback returns false |
| `Value.ForEachKey(fn)` | Visits object fields until the callback returns false |
| `Value.All()` | Returns an `iter.Seq2[int, Value]` over array elements |
| `Value.Members()` | Returns an `iter.Seq2[string, Value]` over object fields |
| `Value.Keys()` | Returns an `iter.Seq[string]` of object field names |
| `Value.Values()` | Iterates array elements or object field values |

The path grammar in [path.go](../../path.go) separates components with dots.
Numeric components index arrays and name keys in objects. `*` matches a run
of bytes and `?` one byte within a component; a wildcard selects
the first matching field or element. Backslash escaping allows literal dots
in key names. Filters, modifiers, multipath expressions, and subselectors are
outside this grammar.

`GetPath(data, path)` calls `Scan` before following the path. A scanner error
or missing path produces `Invalid`; the function does not reject all malformed
JSON. Use `Parse` followed by `Doc.Path` to validate the entire input.
[path_test.go](../../path_test.go) covers the path grammar and representative
scanner rejection. `GetMany` accepts object-key component slices and uses
`Parse`, as described in [api.go](../../api.go).

`Key` compares clean keys against input bytes and unescapes keys when needed.
Navigation skips a nested container through `matchBracket`. `Index(n)` walks
the preceding elements; the structural index is not an array-element lookup
table.

## Typed access

| Method | Result |
|---|---|
| `Value.String()` | Decoded string independent of input storage; empty string for other kinds |
| `Value.StringNoCopy()` | Input-backed string when no unescaping or UTF-8 repair is needed; otherwise a decoded copy |
| `Value.Int()` | `int64` via `strconv.ParseInt`, with `ParseFloat` fallback; zero for a non-number or failed conversion |
| `Value.Float()` | `float64` via the fast parser, with `strconv.ParseFloat` fallback; zero for a non-number |
| `Value.Bool()` | True for the JSON value `true`; false otherwise |
| `Value.IsNull()` | Whether the kind is `Null` |
| `Value.Time()` | RFC 3339 string parsed as a time; zero time if the kind or parse does not match |
| `Value.Raw()` | Borrowed bytes for the complete value; nil for `Invalid` |
| `Value.Decode(out)` | Decodes the subtree into a non-nil pointer; errors on `Invalid` or an unsuitable destination |
| `Doc.Unmarshal(out)` | Decodes the already-parsed root |

`Exists()` is `kind != Invalid`. A missing value and a present `null` are
therefore distinct. Decoding `null` follows the destination-type rules of
`encoding/json`; for example, it sets a pointer to nil without calling the
pointee's `Unmarshaler`.

## Input and string ownership

`Parse` and `Scan` retain the caller's input without copying it. Keep those
bytes unmodified while using the document or any input-backed result.

`String` goes through `unquote` in [value.go](../../value.go). Clean strings
are copied; escaped strings are decoded into independent storage; invalid
UTF-8 is replaced. The result can outlive the input or a mapped file.

`StringNoCopy` aliases nonempty clean ASCII or valid UTF-8 content without
escapes. Escaped content and invalid UTF-8 use `unquote` and return a copy.
Treat the result as borrowed unless its copied path is known: the backing
input must remain reachable and unmodified, and a mapping must remain open.
[nocopy_test.go](../../nocopy_test.go) checks value agreement and the clean
string's aliasing behavior.

Decoded strings use `Doc.intern` and `decodeStr` in
[simdjson.go](../../simdjson.go). These append to `strbuf` without overwriting
bytes already returned. When a chunk fills, a new chunk is allocated and old
chunks remain reachable through decoded results. `carveAny` and `boxFloat`
use the same lifetime model for array backing storage and boxed numbers.
Resetting a pooled `Doc` header does not overwrite that result storage.
Custom unmarshalers retain their own copying obligations under their interface
contracts.

## Reuse, streaming, and files

`Parser.Parse` and `Parser.Scan` reuse the parser's index. Consume a returned
`Doc` and its cursors before the next call on that parser, including a call
that fails. Package-level `Parse` and `Scan` allocate independent document
state but still borrow input bytes.

`Decoder.Value` borrows a reusable batch; its cursor is valid only until the
next decoder call. `ForEachLine`, `ForEachLineReader`, and
`ForEachLineReaderParallel` provide cursors valid for the callback's duration.
Use `String`, decode into owned values, or copy `Raw` before retaining a
result beyond those boundaries. Streaming mechanisms are described in
[streaming-and-parallelism](streaming-and-parallelism.md).

`OpenFile` in [mmap_unix.go](../../mmap_unix.go) uses a read-only shared
mapping and rejects empty files or files above `maxDocument`. `MappedFile.Bytes`,
its `Doc`, its cursors, and input-backed results are valid until `Close`.
Writing through the mapped bytes is unsupported. `String` returns storage
that can outlive the mapping, covered by
[TestOpenFileStringOutlivesClose](../../mmap_test.go).
On platforms selected by [mmap_other.go](../../mmap_other.go), `OpenFile`
reads the complete file into heap storage instead.

| Result | Lifetime requirement |
|---|---|
| `Value.String` | Independent of the input and document |
| `Value.Raw` | Input alive and unmodified; mapping open if applicable |
| `Value.StringNoCopy` | Same borrowed lifetime when it aliases; decoded copies are independent |
| Built-in decoded strings, arrays, and boxed numbers | Backing allocations retained by the decoded results |
| Cursor from package-level `Parse` or `Scan` | Input alive and unmodified |
| Cursor from a `Parser` | Additionally, before the next call on that parser |
| Cursor from `Decoder.Value` | Before the next decoder call |
| Cursor from a line callback | During that callback |
| Mapped document or input-backed result | Before `MappedFile.Close` |

## Compatibility and concurrency

[compat.go](../../compat.go) aliases `RawMessage`, `Marshaler`, `Unmarshaler`,
and the public standard-library error types it can reuse.
[token.go](../../token.go) aliases `Token` and `Delim`. `SyntaxError` is
package-defined because its message must be constructible here. `Number` is
a `Kind` constant; numbers requested through `Decoder.UseNumber` have type
`encoding/json.Number`.

A `Parser`, `Decoder`, or `Encoder` belongs to one goroutine at a time. A
shared `Doc` is not documented as safe for concurrent calls: navigation and
decoding mutate its state. Internal parallel walkers use private `Doc` and
index headers over shared read-only slices. Registration must precede the
first encoder compilation; its synchronization and supported positions are
specified in [marshal-and-codegen](marshal-and-codegen.md).
