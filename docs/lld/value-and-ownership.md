# LLD: Value, ownership and lifetime

Low-level design for the `Doc`/`Value` surface: what a cursor is, what each
accessor returns, which results borrow the document (or its input) and which
are copies, and what is safe under concurrency. Every claim cites the current
source; the exact API names below are the shipped ones.

Canonical companions: [index-and-validation](index-and-validation.md) for how
the index under a `Value` is built, [streaming-and-parallelism](streaming-and-parallelism.md)
for the different lifetime rules of streaming `Value`s, [verification](../verification.md)
for how the contracts are held.

## The shapes

`Doc` (simdjson.go:116) holds the input `data`, the index `ix`, the root
`Value`, and per-document decode state:

- `strbuf` — the document's decoded-string buffer (simdjson.go:144-161);
- `anySlab`/`anyvals` — `[]any` backing arrays carved exact-size for the
  any-decode (simdjson.go:163-171);
- `f64buf` — float64 payloads for numbers boxed into `any` (simdjson.go:173-179);
- `scratch` — one string's unescape workspace (simdjson.go:181-183);
- `strictSkip`, `useNumber`, `disallowUnknown`, `savedErr`, `depth`, `brAt`,
  `noWS`/`wsw`, `errBase`, `keyPos` (simdjson.go:125-224).

`Value` is four fields — `d *Doc`, `kind Kind`, `start`, `end` (simdjson.go:305-310).
It is a cursor into the index, not an owner of anything.

(Known doc defect, noted without editing source: two comments in
simdjson.go:746 and 955 still say the `Value` the descent builds is "five
words"; the struct is four fields / four machine words, and those comments
predate this correction. They are a source-side staleness, not a contract.)

`Kind` (simdjson.go:84-94): `Invalid`, `Null`, `Bool`, `Number`, `String`,
`Array`, `Object`.

## Navigation

| method | source | contract |
|---|---|---|
| `Doc.Root` | simdjson.go:286 | the document's top-level value |
| `Doc.Get(path ...string)` | simdjson.go:293 | walk object keys; missing key or non-object yields `Invalid`, chainable |
| `Value.Get(path ...string)` | api.go:23 | the same walk relative to `v` |
| `Value.Key(name)` | value.go:19 | one field of an object; missing → `Invalid` (`Value{}`) |
| `Value.Index(n)` | value.go:69 | nth element of an array; non-array, `n<0`, or past the end → `Invalid` |
| `Value.Len()` | value.go:92 | element/field count, 0 for other kinds |
| `Value.Path(path)` / `Doc.Path` | path.go:44, 57 | dot-separated path; empty path is the identity; see grammar below |
| `Value.ForEach(fn)` | value.go:107 | array elements until `fn` returns false |
| `Value.ForEachKey(fn)` | value.go:126 | object fields until `fn` returns false |
| `Value.All()` | api.go:98 | `iter.Seq2[int, Value]` over array elements; nothing for other kinds |
| `Value.Members()` | api.go:118 | `iter.Seq2[string, Value]` over object fields; not called `All` because an object and an array are different shapes |
| `Value.Keys()` | api.go:128 | `iter.Seq[string]` of object field names |
| `Value.Values()` | api.go:138 | array elements or object field values |

Path grammar (path.go:22-37): components separated by dots, a numeric component
indexes an array, `*` and `?` match a component (first match wins), `a\.b` is a
literal dot in a name, and the gjson query language — `#(...)` filters, `|`,
`@` modifiers, `[...]`/`{...}` subselectors — is deliberately absent
(path.go:34-37). `Key` compares against raw bytes when the key has no escape
and unescapes only when it does (value.go:36-45).

All navigation walks structural positions, so stepping over a large nested
value costs one bracket match rather than a parse (value.go:14-18).

## Typed access

| method | source | returns |
|---|---|---|
| `Value.String()` | value.go:164 | the string contents, always a new Go string: clean strings cost one `[]byte`→`string` copy, escaped strings unquote into fresh storage — safe to keep past the document |
| `Value.StringNoCopy()` | value.go:193 | no-copy view when the string needs no unescaping — see lifetime below |
| `Value.Int()` | value.go:220 | number as `int64`, via `strconv.ParseInt` with `ParseFloat` fallback; 0 for non-numbers |
| `Value.Float()` | value.go:236 | number as `float64`, fast path `parseFloat64Fast` then `strconv.ParseFloat`; 0 for non-numbers |
| `Value.Bool()` | value.go:248 | `true` iff kind is `Bool` and the first byte is `'t'` |
| `Value.IsNull()` | value.go:251 | kind is `Null` |
| `Value.Time()` | api.go:154 | RFC 3339 parse of a string value; zero `Time` if not a string or not parseable |
| `Value.Raw()` | simdjson.go:319 | the value's bytes, undecoded, pointing into the document; `nil` for `Invalid` |
| `Value.Decode(out)` | unmarshal.go:96 | unmarshal this subtree into `out` (non-nil pointer, else `json.InvalidUnmarshalError`); `Invalid` value decodes with `errSyntax("decoding an invalid value")` (unmarshal.go:101-103) |
| `Doc.Unmarshal(v)` | unmarshal.go:90 | decode the already-parsed document |

The typed accessors are silent on kind mismatch — `Int` on a string returns 0 —
because a `Value` that "does not exist" is represented by the `Invalid` kind
rather than an error, and chaining is the common case (simdjson.go:288-292).

## Borrowed vs owned

The distinction is the whole of the lifetime contract:

- **`Value.Raw` and `Value.StringNoCopy` alias the document** — and through the
  document, the slice passed to `Parse`/`Scan`. `StringNoCopy` is "only valid
  while that slice is unmodified and reachable, and writing through the
  original slice changes a string — which Go otherwise guarantees cannot
  happen" (value.go:182-187). A string containing an escape has nothing to
  alias and is unescaped exactly as `String` does, so the method "is never
  wrong, only sometimes no faster" (value.go:189-192).
- **`Value.String` copies, always.** `unquote` returns a fresh Go string in
  every case: a clean string is one `[]byte`→`string` copy (value.go:268-269),
  a non-ASCII no-escape string the same copy through `sanitize`
  (value.go:271-272), and an escaped string is unescaped into fresh storage
  and converted (value.go:274). The result never aliases the document, so it
  is safe past the input's lifetime and past `MappedFile.Close`; the only
  strings that alias input are `StringNoCopy` and `Raw`. The comment on
  `String` itself — "A string with no escape is returned without copying the
  bytes out of the document" (value.go:160-163) — is a stale source-doc
  defect, and the same claim in `Parse`'s comment (simdjson.go:251-252) is
  stale too. Noted here; not edited in Go.
- **Decoded strings are owned by the document's `strbuf`**, a growing
  append-only buffer whose chunks are abandoned (never moved) when full, "so a
  string handed out earlier can never be overwritten" (simdjson.go:144-161).
  This is the `Decode` path: `decodeStr` interns every string it produces,
  clean or escaped (simdjson.go:842-861) — distinct from `Value.String`,
  which never interns. It lives on the `Doc`, fresh per parse; reusing it
  across parses "would hand the next document's bytes to the previous
  document's strings" (simdjson.go:158-160). The same design covers `[]any`
  (`anySlab`, simdjson.go:163-171) and boxed floats (`f64buf`, simdjson.go:173-179,
  and `boxFloat`'s interface layout at simdjson.go:1079-1112).
- **`MappedFile` results borrow the mapping.** `Bytes`, `Doc`, `Value.Raw` and
  `Value.StringNoCopy` are valid only until `Close`; the mapped `Bytes` slice
  is read-only and writing to it faults; `Value.String` copies and can outlive
  the mapping (mmap_unix.go:25-30, 86-91). `OpenFile` maps with
  `PROT_READ|MAP_SHARED` and `MADV_SEQUENTIAL` (mmap_unix.go:63-71), rejects
  empty files (mmap_unix.go:53-57) and documents over `maxDocument`
  (mmap_unix.go:58-62). On platforms without mmap (Windows, js/wasm, plan9)
  the file is read into memory instead — "the whole document is on the heap" —
  and the doc comment says so rather than hiding it (mmap_other.go:1-17).

## Compatibility types

`RawMessage`, `Marshaler`, `Unmarshaler`, `Token`, `Delim` and the
`encoding/json` error types are aliases, not defined types — "a defined type
would not satisfy the interfaces encoding/json checks for" (compat.go:4-14,
23-68). There is deliberately **no `Number` alias**: this package already
exports `Number` as a `Kind` constant, and that name was published first
(compat.go:26-29). `Decoder.UseNumber` and `Value.Decode` produce
`json.Number` exactly, spelled with its own import. `SyntaxError` is a defined
type because it must be constructible here and `json.SyntaxError`'s `msg` field
is unexported (simdjson.go:55-58).

## Invalid, missing and null are distinct

- `Exists()` is `kind != Invalid` (simdjson.go:316). A missing key, an
  out-of-range index, a path into a non-object, and `GetPath` on a document
  that does not parse all produce `Invalid` (value.go:19-21; path.go:76-78).
- `IsNull()` is `kind == Null` — a present `null` (value.go:251).
- Decoding distinguishes them: `Value.Decode` on `Invalid` errors, while
  `null` into a pointer nils the pointer without consulting the pointee's
  `Unmarshaler` — encoding/json's `indirect()` rule (unmarshal.go:150-160).

## Iteration and retention

`ForEach`/`ForEachKey` pass `Value`s that are cursors into the document and
remain valid for as long as the document does — holding one from a whole-
document `Parse` is fine. The exceptions are the streaming surfaces, where
retention is explicitly forbidden:

- `Decoder.Value`: "The returned Value is only valid until the next call. It
  points into a buffer this Decoder reuses" (stream.go:337-339).
- `ForEachLine`: "The Value passed to fn is only valid for the duration of the
  call: it points into a batch that is reused for the values after it"
  (lines.go:32-34).
- `ForEachLineReaderParallel` — same rule, "fn is called on the calling
  goroutine, once per record, in input order", so the callback needs no
  locking (lines_par.go:117-126).

## Concurrency

Nothing in the package documents a shared `Doc` as safe: the `Doc` carries
mutable decode state (`brAt`, `strbuf`, `scratch`, `savedErr`, `depth`,
simdjson.go:130-223) and the parallel family exists precisely because workers
need **private** headers. Where the code does share, it says so: parallel
workers get "a private index header: shared slices, private wsW/wsX cache"
(stream_parallel.go:120-124). Explicit statements in the source:

- "A Parser is not safe for concurrent use" (simdjson.go:233).
- An `Encoder` is "a stateful object owned by one goroutine for its whole
  life" (stream.go:1093-1097).
- `RegisterEncoder` must run before ANYTHING is encoded — "It must be called
  before ANYTHING is encoded, which in practice means from an init function in
  the package that owns the generated code" — and panics rather than being
  partially applied if an encoder has already been compiled
  (register.go:128-132, :153-158).

The safe pattern for servers is one `Parser`/`Decoder`/`Encoder` per goroutine
(simdjson.go:226-231), which is also the shape the concurrency benchmark
measures (bench/parallel_curve_test.go; README "Under concurrency").

## Copy, close and alias — the summary

| result | lifetime | copy? |
|---|---|---|
| `Value.String` | none — always a fresh copy; safe past the document and past `MappedFile.Close` | clean strings: one `[]byte`→`string` copy; escaped strings: unquoted into fresh storage |
| `Value.StringNoCopy` / `Value.Raw` | document input alive and unmodified; never past `MappedFile.Close` | never |
| decoded strings (via `Decode` into structs/`any`) | owned by the document's `strbuf` (decodeStr, simdjson.go:842-861) | interned once |
| `Value` cursors from a whole-document `Doc` | as long as the `Doc` | — |
| `Value` from `Decoder.Value` / `ForEachLine*` | until the next call / end of callback | — |
| `MappedFile.Bytes`, `Doc`, `Value.Raw`, `StringNoCopy` | until `Close` | — |
| `Parser.Parse` results | until the next call on the same `Parser` | — |
