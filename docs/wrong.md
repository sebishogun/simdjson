# Things that were tried and did not work

Each entry is something that looked right, was built, was measured, and lost.
They are here because the reasoning that produced them is reasoning that will
recur, and because a rejected idea with no record is an idea that gets rebuilt.

The house rule they all come from: **measure before believing, and profile
before optimising.** Every entry below was a theory that survived until it met a
number.

**Line numbers quoted in an entry are the numbers at the time it was written.**
README.md's prose above the figures has grown several times since, and nothing
re-points the old references — nothing should, because an entry is a record of
what was seen and not a reference page. To find what an old entry meant, grep
for the text it quotes rather than opening the line it names.

The figure block's CURRENT lines are below. They are not remembered: each one
names the text that has to be on that line and
`TestTheWrongMdPreambleFindsTheFigureBlock` in `docs_counts_test.go` opens
README.md and checks it. The previous version of this note was six numbers and
a claim, all seven wrong — every number eleven low, because the round that
wrote it had inserted eleven lines into README.md in the same commit and did
not re-read its own note. A note telling the reader that line numbers go stale,
itself stale, is worse than no note.

- README.md:610 — "The figures and the tables above come from the same snapshot"
- README.md:624 — "`parse-ratio.svg` draws three series that have no bar"
- README.md:662 — "![Parse — time relative to this library](docs/figures/parse-ratio.svg)"
- README.md:664 — "![Validate — time relative to this library](docs/figures/validate-ratio.svg)"
- README.md:666 — "The `goccy` series in both validate charts is a DECODE"
- README.md:679 — "![Marshal — time relative to this library](docs/figures/marshal-ratio.svg)"
- README.md:687 — "![Validate — throughput](docs/figures/validate-throughput.svg)"

No README line number anywhere else in the tree is kept current, and the
previous note said one was: `grep -rn 'README.md:[0-9]' --include='*.go' .`
finds nothing, and the `-is-a-decode` comment in `tools/benchchart/map.go` that
it named carries no line number at all.

---

## 1. Windowing stage one to keep the document in cache

**The idea.** Stage one made one vector pass over the whole document to find the
interesting bytes, then a scalar pass over the positions it found to sort them
by class. The scalar pass reads `data[p]` for every match. On a 1.17 MB document
the vector pass has long since evicted the beginning of the input by the time
the scalar pass gets there, so every one of those reads should miss.

The fix that follows is obvious and had already worked once, in simdcsv, where
indexing one record at a time beat indexing the whole buffer: process the input
in a cache-sized window, so the bytes are still resident for the second pass.

**What happened.** It was implemented, and then the window size was swept from
4 KiB to 64 MiB — the largest of which is the whole document, i.e. no windowing
at all.

```
chunk 4 KiB     scan 1755014 ns    parse 2843307 ns
chunk 8 KiB     scan 1756978       parse 2818644
chunk 16 KiB    scan 1767091       parse 2839976
chunk 32 KiB    scan 1759836       parse 2837283
chunk 64 KiB    scan 1770534       parse 2808739
chunk 256 KiB   scan 1768639       parse 2822566
chunk 64 MiB    scan 1755725       parse 2806092
```

Flat. Not "a small win", not "within noise of a small win" — a factor of sixteen
thousand in window size changed nothing.

**Why.** `perf stat` on the same benchmark:

```
5,953,585,499  cycles
34,709,484,291 instructions      -> IPC 5.83
7,986,283,587  branches
513,922        branch-misses     -> 0.006%
228,846,557    cache-references
2,538,085      cache-misses      -> 1.1%
```

Nothing was stalling. The machine was retiring 5.83 instructions per cycle,
close to its issue width, with essentially no mispredictions and essentially no
misses. The code was not waiting for memory; it was executing 72 instructions
per byte of input. A locality fix cannot help a program that is not
memory-bound, and no amount of reasoning about cache lines was going to reveal
that — one `perf stat` did.

**What was done instead.** The representation changed. See the package comment
in `structural.go`: offset lists became bitmasks, and the scalar-step-per-match
work became bit arithmetic over sixty-four bytes at a time. Scan went from
1.76 ms to 370 µs.

**What to take from it.** A parameter sweep that comes out flat is a disproof,
not an inconclusive result. And "this is the same shape as a thing that worked
before" is a hypothesis, not evidence — simdcsv's per-record scan won for
reasons that had to be re-established here, and were not.

---

## 2. Indexing every token start, the way C++ simdjson does

**The idea.** C++ simdjson does not index only `{}[]:,`. It also indexes
*pseudo-structural characters*: the opening quote of every string and the first
byte of every number and literal — anything that begins a token. That is what
lets its stage two step from one token to the next by incrementing an index,
never scanning bytes for the next non-space, and it is also how a stray `x` in
`{"a":1 x}` becomes visible to the grammar instead of sitting in a stretch of
bytes nobody looks at.

Here, stage two was spending 15% of Parse in `skipSpace` walking whitespace byte
by byte, and 25% in the string-end lookup. Both are exactly what a token index
removes. The masks needed for it are nearly free: token starts are
`ops | (quote & inString) | (scalars & follows)` where `follows` is the
whitespace-or-operator mask shifted by one.

**What happened.** It was built — the whitespace mask, the boundary arithmetic,
the class table extended to strings and scalars, each string's end recorded into
the `match` array while its mask word was still in a register, a cursor over the
index replacing `skipSpace`, and a `scalarEnd` check to catch the `1x` case that
the index alone cannot see.

It is 2.7× slower.

```
                 structural only      every token start
Scan+Get              377 µs               1003 µs
Parse+Get            1670 µs               3029 µs
```

**Why.** The document has 230,011 structural characters and 490,019 candidate
bytes; adding string starts and scalar starts took the index from 230 K entries
to about 410 K. `pos` is `[]int32`, `cls` is `[]uint8`, `match` is `[]int32` —
so the index grew from roughly 2.1 MB to 3.6 MB, against a 1.17 MB document.

The profile is unambiguous about the consequence. `Doc.tok`, the cursor, was
24% of Parse, and the line that cost was the cursor's own bounds test:

```
110ms   if k < len(pos) && int(pos[k]) >= i && (k == 0 || int(pos[k-1]) < i) {
```

Two loads from a 1.6 MB array that is being streamed alongside the document, the
class array and the match array. `lowerBound`, the binary-search fallback the
cursor exists to avoid, took no measurable time at all — the fallback was never
the problem. Walking the index was simply more expensive than walking the
whitespace, because the index had become bigger than the thing it indexed.

**What was done.** Reverted to indexing the six structural characters only.
`skipSpace` is a byte loop again and the string end comes from the in-string
bitmask.

**What to take from it.** This is the same mistake as the offset lists in the
package comment, in a new costume: a representation larger than the input is
paid for on every access, and the saving has to beat that before anything else.
C++ simdjson can afford pseudo-structural characters because its tape is the
only thing stage two touches and its whole design is built around that; bolting
the index onto a stage two that still walks bytes gets the cost without the
benefit. Copying a design's *component* is not copying its design.

---

## 3. Fewer vector passes over the document

**The idea.** Stage one needed the positions of eight bytes: the six structural
characters plus the quote and the backslash. Eight is exactly what
`simd.IndexAllAny` takes, so one pass finding all of them and a scalar loop
splitting the results by class should beat three separate passes.

**What happened.** It measured slower — 2.07 ms against 1.71 ms for the
three-pass version. The combined pass returns one list that then has to be split
by reading `data[p]` for every position found, which on a document of strings is
a couple of hundred thousand reads back into the input.

**What to take from it.** Instruction count per pass is not the cost; what the
next stage has to do with the result is. This one was superseded anyway — the
bitmask form does one pass *and* needs no split, because a mask per class is
free where a list per class is not.

---

## 4. `\_\_builtin\_bit\_cast` is required for the mask kernel

Not a rejected idea so much as a trap that cost a compile-and-read. The
bitmask kernel in `simd` needs a vector comparison turned into one bit per lane.
The portable-looking spelling is a loop:

```c
u64 bits = 0;
for (int j = 0; j < 64; j++) bits |= (u64)(hit[j] != 0) << j;
```

LLVM does not recognise that as a movemask. It compiles to a stack spill of the
vector and sixty-four scalar loads, with a frame and a saved base pointer.
`__builtin_bit_cast(unsigned long long, mask)` on a `_Bool` ext_vector compiles
to two instructions per sixty-four bytes:

```
vpcmpeqb (%rsi,%r8), %zmm0, %k0
kmovq    %k0, (%rdi,%r10,8)
```

Both variants were compiled and read before either was committed to.

## The set decides whether a vector scan pays, not the length

The escape scan is the encode: 45% of a `MarshalTo` once UTF-8 validation stopped
being 42% of it. `simd.IndexAnyOrLess` does that scan 3.9x faster at 64 bytes
and 8.7x at 4096, measured on a string with nothing to escape. Putting it behind
a length threshold on both paths gave:

	           Fast          MarshalTo
	before     65.9 - 69.0   81.0 - 82.3
	after      47.0 - 47.7   83.7 - 84.5

Half of it a 30% win and the other half a 4% loss, from the same call.

The two paths differ only in their set. `Fast` looks for `"` and `\`, which
almost never appear, so one call covers the whole string. The stdlib-compatible
path adds `<`, `>`, `&` and `0xE2` -- `0xE2` because it leads U+2028 and U+2029,
which encoding/json escapes. But `0xE2` also leads U+2014 and U+2026, the em
dash and the ellipsis, and the whole of the U+2000 punctuation block. On a
document of tweets the scan stops every few bytes, no run is long enough to
cover the call, and the fixed cost is paid over and over.

The obvious repair does not work either. Take `0xE2` out of the set and rule out
the two line terminators once per string with two substring searches, which are
fast and almost always fail:

	           Fast          MarshalTo
	v10        46.1 - 46.6   95.1 - 95.6

Two extra passes over every string cost far more than the stops they avoid --
17% worse than doing nothing. Shipped is the split: the kernel on the two-byte
set, the word loop on the six-byte one. Fast 66-69 to 46-48, MarshalTo 81-82 to
77-78.

**The rule.** A vector scan's cost is per call, and a set whose members are
common turns one call into many. Judge a scan kernel by how long its runs are
on real data, not by its throughput on a string with no matches in it -- that
benchmark measures the one case the caller does not have.

## A structural index per value is the wrong unit for a stream

The first streaming Decoder called Unmarshal per value, which builds an index
per value: five vector passes, a pool fetch, and mask buffers, for a
hundred-byte record. It was the slowest of the four libraries measured -- 54 ms
against goccy's 13 and encoding/json's 39 -- by the design that makes this
package fast everywhere else.

An index costs about the same whether one value reads it or six hundred do. So
the buffer, not the value, is the unit: index as many whole values as are
present and decode them all from it. 54 ms to 24.

Then the framing scan -- finding where the last whole value ends, which has to
happen before the index because an index over half a value is an error rather
than a partial answer -- was 27% of the decode, five times the index it exists
to protect. It called simd.IndexAny per hop, and the hops in a record of a
hundred bytes are a dozen bytes long. The kernel's own length guard cannot help:
it sees 64 KiB of buffer remaining and takes the vector path to find something
three bytes away. A bounded scalar run first, kernel after: 24 ms to 16.6.

**The rule.** A per-call cost is amortised by the work in one call, not by the
size of the buffer that call was handed. Both mistakes here were the same
mistake -- choosing a strategy by how much data existed rather than by how much
of it the operation would actually touch.

## The escape kernel loses on the HTML set twice, for different reasons

The first time, over every string in the document, it was 4% slower and the
explanation was that the set contains `0xE2` -- which leads U+2014 and U+2026
and the whole U+2000 block -- so the scan stops at every dash and ellipsis and
no run is long enough to cover the call.

That explanation predicted the kernel would win once the population changed. It
did change: the ASCII fast path in `appendQuoted` now answers for 95% of the
strings, leaving only the ones with something above ASCII in them, which are the
long ones -- 30% of the bytes in 5% of the strings, around 150 apiece.

Same call, same threshold, a population that is now entirely long strings:

	              MarshalTo
	word loop     68.9  69.2  69.1
	kernel        78.8  78.8  79.6

14% worse. Whatever the first explanation was measuring, it was not the whole
reason, and the prediction it made was wrong.

Measured against `cleanRun` on its own the kernel is 3.9x at 64 bytes and 7x at
256, so the loss is not in the scan. What is left is the shape of the call:
`scan` holding a call cannot be inlined, and `appendBody` calls it once per run.

**The rule.** A theory that explains a measurement is not the same as a theory
that predicts the next one. This one explained the first result and failed the
experiment it suggested; the word loop stays, and the reason it stays is the
measurement, not the story about `0xE2`.

## Three techniques taken from the fast libraries, none of which transferred

Read sonic and goccy to find what they do that this does not. Three things,
each tried and each measured worse here.

**One mask instead of six tests.** goccy's escape scan, which it took from
segmentio/encoding, folds every check into a single word and takes one branch:

	mask := n | (n - lo*0x20) | ((n^lo*'"')-lo) | ((n^lo*'\\')-lo) |
	        ((n^lo*'<')-lo) | ((n^lo*'>')-lo) | ((n^lo*'&')-lo)
	if mask & msb != 0 { ... }

The terms are deliberately inexact -- the `&^ n` that makes a has-a-byte test
exact is left out -- because a false positive only falls into a byte loop that
gives the exact answer. Fewer operations, one branch instead of seven.

In `cleanRun` it was 2.5% slower. The reason is the ASCII fast path in
`appendQuoted`, which already answers for 95% of strings: what reaches
`cleanRun` is the strings with something above ASCII in them, where the first
term breaks immediately and computing the other six is waste. Folding tests
helps when they must all be evaluated; short-circuiting helps when the first
one usually fires. Our population had already been sorted into the second kind.

**The same mask in the fast path**, where the words really are almost all
clean, was 3% slower. The median string in these documents is eleven bytes, so
one word iteration runs and the loop setup is the cost; a table lookup per byte
has no setup.

**One load instead of eight.** `le64str` compiled to 139 bytes -- eight loads,
seven shifts and a bounds check per byte. Slicing to a provable eight bytes
first makes the load-combining rule fire and the function drops to 43 bytes.
It was 3.5% slower, three runs, consistently. The likely cause is the slice
bound the caller guarantees and the compiler cannot see, checked once per
iteration where the previous form's checks were folded away.

**What did transfer** is a fact rather than a technique, and half of what was
first written here about it was wrong.

sonic's `Valid` says in its own source that it "does not check for the invalid
UTF-8 characters". That reads like an admission of doing less work, and it is
not: `encoding/json.Valid` does not check either, and neither does this one,
because this one is checked against `encoding/json` for the same answer on the
same input. Asked directly — a lone continuation byte, a truncated sequence, an
overlong form, a surrogate, all inside a string — sonic, `encoding/json` and
this package return `true` for every one of them. Same work.

What is left of the difference is real and is enough: sonic's is a hand-written
assembly state machine, built for amd64 and arm64 and nothing else. It is 1.25x
this one, which is portable Go running on six architectures.

**The rule.** Three changes, each fewer instructions than what it replaced, each
slower. Instruction counts do not predict this code any more; branch behaviour
and the length distribution of real strings do. Measure, interleaved, or do not
change it.

## skip costs 79 against a budget of 80

Whitespace skipping is 40% of `Valid` on twitter.json, which is 27% whitespace,
and the obvious improvement is sitting right there: 46% of the whitespace runs
outside strings are exactly one byte — the space after a colon — and answering
those with a comparison instead of a mask load, a shift and a bit scan should be
free.

	if i+1 < len(d.data) && d.data[i+1] > ' ' {
		return i + 1
	}

6% slower. The branch is reached only by the 7% of calls that meet whitespace at
all, so it cannot cost 6% by executing. It costs it by existing:

	before  can inline (*Doc).skip with cost 79 ... budget 80
	after   cannot inline (*Doc).skip: function too complex: cost 100

`skip` is called once or twice per token, several hundred thousand times per
document, and losing the inline turns every one of those into a call. One unit
of headroom under the budget.

The file already said this, from the last time: "Doing that instead pushes skip
past the inlining budget, and losing the inline costs far more than the two
loads it saves." It was right, and it was about a different change, and the
number was not written down.

It is now. **`skip` is closed.** Nothing can be added to it — not a fast path,
not a check, not a comment-worth of code. Making whitespace skipping cheaper has
to mean calling `skip` less often or making `skipRun` cheaper, and neither is
the same problem.

## The escape scan resisted seven attempts, and here is the shape of all of them

`cleanRun` is 44% of a stdlib-compatible encode and has not moved. Every attempt
to move it is below, with what each one predicted and what it measured, because
the pattern across them says more than any one of them.

	1  vector kernel over every string          4% slower
	2  vector kernel, after the ASCII fast      14% slower
	   path left only long strings
	3  goccy's one-mask scan in cleanRun        2.5% slower
	4  goccy's one-mask scan in the fast path   3% slower
	5  single-load le64str                      3.5% slower
	6  exact control test in cleanRun           2.5% slower
	7  exact control test, retried after the    wash
	   profile changed

Attempt 2 was made because attempt 1's explanation predicted it would work.
Attempt 7 was made because attempt 6's explanation turned out to be wrong --
the claim was that `0xE2` ends the word loop on Japanese text, and Japanese is
`E3 81 82`, so what actually ended it was the masked control test reading `0x81`
as `0x01`. Fixing that was still a wash, because by then the ASCII fast path
had cut the string before its first non-ASCII byte and what reached `cleanRun`
was too short for a word loop to matter.

**The through-line.** Every one of these makes the scan cheaper per byte. None
of them makes it cheaper per string, and the strings are eleven bytes. The
median string in twitter.json is eleven bytes; in citm_catalog.json it is eight,
and citm has four escapes in 221 KB. There is no amortisation to be had.

What did work, twice, was removing work rather than speeding it up: answering
the escape question and the UTF-8 question with one table pass (13%), and not
rescanning the prefix that pass had already proved clean (3%). And what worked
outside the scan was removing calls: leaf kinds written in the struct loop
instead of dispatched to (3%), and again for slice elements.

An eighth, in the other inner loop, came out the same way. `number` is 47% of
validating canada.json and scans digits one byte at a time; canada's numbers are
nineteen bytes and mostly digits, so eight-at-a-time should halve it:

	digits = below(0x3A) &^ below(0x30), all eight or break

	                byte loop   SWAR
	canada Valid     1,339 us   1,417   6% slower
	canada Parse     1,568      1,671   7% slower

A short, perfectly predicted byte loop that the compiler already understands is
hard to beat with anything that has setup.

**That conclusion was wrong, and this is the correction.** Eight-at-a-time is
worth 16% on Valid and 12% on Parse. What lost here was not the width. It was
`all eight or break` — a break leaves the byte loop to walk from the start of
the block, and a *wider* block breaks *earlier* relative to what it covers, so
widening while keeping the tail hands the tail more work, not less. canada's
fractions are six or seven digits: four-at-a-time breaks with two or three bytes
left, eight-at-a-time breaks with seven.

The mask already holds the answer. `TrailingZeros64` of it is the first
non-digit byte exactly, so there is no tail to walk:

	                            4-wide, break   8-wide, exact position
	canada Valid                  1,103 us        923      16% faster
	canada Parse (gate)           1,313           1,156    12% faster

Only bit 7 of each byte survives the mask, so the lowest set bit is 8k+7 for the
first non-digit byte k. A non-digit always sets its own bit — 0x76 plus ten or
more carries into it, and the `| x` catches bytes at 0x80 and above whose sum
wraps past it — and a digit never sets an earlier byte's, because carrying out of
a byte needs 0x8A there and a digit is nine at most.

**The rule.** A rejected idea is rejected in the form it was tried. This one was
recorded as "eight-at-a-time loses" when what it showed was "eight-at-a-time
*with a byte-loop tail* loses", and the tail was the part worth removing. Two
years of that entry would have kept anyone from trying it again.

**How much was ever available.** After the eighth loss, the two forms of
`cleanRun` were measured against each other on their own, instead of through an
encode:

	shape         seven tests   one mask
	ascii-140         55.2 ns     48.1     1.15x
	jp-150            53.0        51.4     1.03x
	ascii-11           4.25        5.31     0.80x

The best case is 15% and the common case is 25% worse — and the common case is
the case, because the median string is eleven bytes. That is the whole of the
in-situ 2.5%, and it is a *bound* rather than another failure: `cleanRun` is 44%
of an encode, so even winning every long string at 1.15x is about 2% of
`MarshalTo`. The 1.77x is not in this loop and no amount of work on it will
find the 1.77x.

The same measurement corrected a second belief. `cleanRun` runs at 2.5 GB/s on
Japanese text and 2.5 GB/s on ASCII — the same rate. The story that its word
loop was breaking on continuation bytes and falling into the byte loop, which
was the reason for attempts 6 and 7, was wrong: the word loop was working the
whole time, and seven tests that short-circuit beat seventeen operations that
do not.

**The ninth attempt is the one worth keeping.** The kernel had only ever been
measured on plain ASCII. Measured instead on what actually reaches `cleanRun` —
strings with something above ASCII in them, which are the long ones — it is
clearly ahead:

	                cleanRun   kernel
	jp-150            53.1 ns    38.2   1.4x
	mixed-150         42.2       16.2   2.6x
	jp-400           133.9       27.0   5.0x

So it was integrated the way the earlier failure suggested: once per string in
`appendQuoted`, before the run-at-a-time loop, instead of once per run inside
it. A string with nothing to escape — which is most of them — then costs one
kernel call and a memmove.

	MarshalTo   65.4 65.1 65.3 us -> 71.8 71.5 71.5   10% slower

**That is the finding.** A replacement that is 1.4x to 5x faster on exactly the
inputs it will see, called once per string instead of once per run, integrated
at the point the previous post-mortem pointed at, still lost 10%. Nine attempts,
nine losses, and this one had every argument in its favour and a microbenchmark
on the right population to back it.

Isolated speedups in this code do not survive integration, and that is now a
demonstrated property rather than a suspicion. The next person to look at
`cleanRun` should not start from a microbenchmark.

**The rule.** Nine attempts at making an inner loop faster, nine losses, in
two different loops. The loops are not the problem, and the ninth measurement
proved it properly by bounding what was there to win. Count what a loop is
called on, and measure the replacement in isolation before threading it through
a program — when the answer is "eleven bytes, a few hundred thousand times",
the work to remove is the call, not the loop.

## Fusing passes wins only when the passes are memory-bound

Two fusions, same shape, opposite results.

**The one that worked.** `JSONCopyRun` does the escape scan and the copy in one
pass. 18% off `MarshalTo`. The copy has to happen regardless and is memory
traffic; folding the scan into it adds one comparison per block to a loop that
was already waiting on memory.

**The one that did not.** `JSONQuote` adds UTF-8 validation to the same loop, so
an encoder's three questions — anything to escape, is it valid, copy it —
become one pass instead of three. Measured against the two-pass version it
replaces:

	              MarshalTo
	two passes    58.5 58.8 58.5
	fused         64.8 63.9 64.1     9% slower

Also tried with the short-string fast path kept in front of it, which is the
arrangement that fixed an earlier version of this mistake. Still 9% slower.

The difference is what the extra work costs against what it saves. The escape
scan is one comparison per block. The UTF-8 classifier is three lane-crossing
shuffles and a dozen comparisons per block. The strings are around 150 bytes,
so after the first pass they are in L1 — and a second pass over L1 is cheaper
than doubling the instructions in the first.

`simd.ValidUTF8` and `simd.JSONCopyRun` are each a tight vector loop over data
in cache. Two of those beat one loop doing both.

**The rule.** Count the instructions the fusion adds per block against the
memory traffic it removes. If the data is already in L1 — and for a string it
is — there is no traffic to remove and the arithmetic is all cost.

## A second index builder for small documents does not beat the first

Below about a kilobyte this loses to fastjson — 147 ns against 39 on 64 bytes —
and the reason looked obvious. The vector index costs the same few passes
whatever the document is: five mask passes, a word pass to resolve the strings,
a pass to extract and pair the brackets. Seven passes to describe sixty-four
bytes. One scalar pass ought to win easily.

It does not. Filling the same index in one pass, measured against the vector one
on the same bytes:

	bytes    one pass   vector
	   51       84.3     85.8    1.02x
	  185      305.3    201.2    0.66
	  497      824.1    230.0    0.28
	 1013     1,684     284.1    0.17

A wash at fifty bytes and worse everywhere above it. Tightening the loop — a
class table instead of a chain of comparisons, and setting the in-string bits a
range at a time when a string closes instead of a bit at a time as the bytes go
past — made it *slower* again, 106 ns at fifty-one bytes.

The premise was wrong. After the portable mask builders were rewritten word at a
time, `buildIndexWhole` costs 86 ns for fifty-one bytes, and that is most of the
147 ns a 64-byte `Parse` takes. It is not seven expensive passes; it is seven
cheap ones, and a scalar loop over the same bytes is not cheaper than five
vector calls plus two word passes even at that size.

Getting the two builders to agree was most of the work, and it turned up three
things worth knowing about the vector index — the whitespace mask covers the
whole document including inside strings, escapes are resolved before strings so
a backslash suppresses a quote and nothing else, and a trailing backslash is
only an error inside a string. All three came from the fuzzer that compared
them.

**The rule.** "Seven passes must be worse than one" is a statement about passes,
and what matters is what a pass costs. Measure the thing you are trying to beat
before writing the thing that beats it.

## A 10% regression with no code change at all

`canada.json` lost 9% on `Parse` and 14% on `Valid` between simd.go v1.7.1 and
v1.8.0. The bisect landed on the commit that bumped the dependency, and the
obvious reading — a kernel got slower — is wrong in every particular.

**What the dependency bump changed.** v1.8.0 is v1.7.1 plus one kernel,
`JSONCopyRun`. `Parse` and `Valid` never call it. All four mask kernels are
byte-identical between the two tags:

	maskBits       SAME  2278c7e5
	maskBitsLess   SAME  29feccbb
	maskBitsAny    SAME  fd14ea38
	maskBitsAny4   SAME  01c4adc1

The regression is present with `GOSIMD=avx512`, `avx2` *and* `sse2` forced, so
it is not a dispatch decision either.

**What the counters said.** Two test binaries built from identical simdjson
source, differing only in the dependency version, on the same 2,000 iterations:

	                        v1.7.1          v1.8.0        delta
	ns/op                1,180,335       1,337,931       +13.4%
	cycles              11.83 G         13.50 G          +14.1%
	instructions        80.494951 G     80.495057 G      +0.0001%
	branches            22.548230 G     22.548255 G      +0.0001%
	branch-misses           23.06 M         23.04 M       -0.06%
	L1-icache-misses         472 K           483 K        +2.2%
	stalled-frontend         0.572 G         1.404 G     +145%

The same instruction stream. The same branches, predicted the same way. No
instruction-cache problem worth the name. IPC fell from 6.81 to 5.96 and
frontend stalls went up two and a half times.

**Where.** `perf annotate` puts the cost on `simdjson.go:455`, the loop that
scans the fraction digits of a number, and the disassembly of that loop in the
two binaries is byte-for-byte the same instructions at different addresses:

	v1.7.1                                v1.8.0
	c60d9a: inc    %rdi                   c63b3a: inc    %rdi
	c60d9d: nopl   (%rax)                 c63b3d: nopl   (%rax)
	c60da0: cmp    %rcx,%rdi              c63b40: cmp    %rcx,%rdi
	c60da3: jge    c60db2                 c63b43: jge    c63b52
	c60da5: movzbl (%rdx,%rdi,1),%esi     c63b45: movzbl (%rdx,%rdi,1),%esi
	c60da9: add    $0xffffffd0,%esi       c63b49: add    $0xffffffd0,%esi
	c60dac: cmp    $0x9,%sil              c63b4c: cmp    $0x9,%sil
	c60db0: jbe    c60d9a                 c63b50: jbe    c63b3a

Adding the kernel moved every symbol after it by 0x2da0 bytes, and 0x2da0 mod
64 is 32. So every loop in the binary kept its alignment mod 32 and had its
alignment mod 64 flipped. This one went from offset 26 in its 64-byte line,
where its 24 bytes fit entirely inside one line, to offset 58, where they
straddle two. It runs once per digit byte, over about 1.6 million of them.

The compiler's `nopl` is aligning the loop *body* to 32 — `c60da0` and `c63b40`
are both 32-aligned. The branch target is the `inc` three bytes earlier, and
three bytes is the whole difference.

**There is no fix from Go source.** Nothing here is a mistake to correct: the
code is the same code, the compiler did what it was asked, and the address it
landed at is a property of everything linked before it. Shrinking the loop was
considered and there is nothing to shrink — 24 bytes is `inc`, a bounds check, a
load, and a two-instruction range test, and the table-lookup alternative encodes
to the same size while adding a dependent load. A non-inlined digit-run helper
would shrink `number` from 1408 bytes to a few hundred, and at 444,000 calls per
iteration against 5.9 M cycles per iteration the call overhead alone is more
than a third of the benchmark.

Go PGO does not apply: it reads `default.pgo` from the main package, so a
library cannot ship one that reaches the programs that import it.

**What this is for.** It cost most of a day to find, and the answer at the end of
it was "nothing changed". Next time a benchmark moves and the diff does not
explain it, the first two commands are

	perf stat -e cycles,instructions,branch-misses,stalled-cycles-frontend ./old.test ...
	perf stat -e cycles,instructions,branch-misses,stalled-cycles-frontend ./new.test ...

and if the instruction counts match to five figures, stop reading the diff.

**The rule.** A benchmark is a measurement of a binary, not of a change. Two
builds of identical source can differ by 14% for reasons no line of the diff
mentions. Before attributing a regression to a change, prove the instruction
count moved.

### Postscript: it was recoverable, and the fix was one keyword

The entry above concluded there was no fix from Go source. That was wrong, and
the reason it was wrong is worth as much as the diagnosis.

The loop was 24 bytes because it contained **two** branches, not one:

	c64c40: cmp %rcx,%rdi        the signed test the source asked for
	c64c43: jge ...
	...                          and, on the entry path, an unsigned bounds check

`for j < len(b) && isDigit(b[j])` with `j` an `int` cannot be compiled to one
check, because nothing tells the compiler `j` is not negative. It emits the
signed comparison the source wrote *and* the unsigned bounds check that indexing
requires. Go's alignment pass then spends three more bytes on a `nopl` to put
the loop's condition on a 32-byte boundary — which is what leaves the branch
target, the increment, three bytes earlier and in the previous cache line.

Making the cursor a `uint` removes the second branch, and with it the padding:

	b := d.data
	n := uint(len(b))
	j := uint(i)
	for j < n && isDigit(b[j]) { j++ }

21 bytes, one branch, no padding. Counters on Valid/canada, 1,500 iterations:

	                        pre-regression   regressed        uint cursor
	cycles                      8.875 G       10.233 G          8.886 G
	instructions               60.415 G       60.732 G         59.922 G
	stalled-cycles-frontend     0.592 G        1.439 G          0.823 G

	Valid/canada             1,193,793 ns   1,349,157 ns    1,171,138 ns
	Parse/canada             1,436,472 ns   1,561,474 ns    1,408,494 ns

Fewer instructions than the version before the regression ever happened, because
the double check was always there and the misalignment is only what made it
visible.

An intermediate attempt is worth recording because it looked right and was not.
Re-slicing at each digit run — `j += digitRun(b[j:])` — gets the same one-branch
loop, since a counter starting at a literal zero is provably non-negative too.
It recovered the frontend entirely (0.526 G stalls) and then gave most of it
back: building a fresh slice header at three sites cost **3.07 billion**
instructions across the document, 63.49 G against 60.41. The loop shape was
bought and paid for again in setup. The `uint` gets the shape for nothing.

**The rule, revised.** "No fix from source" is a claim about the search, not
about the code, and it should be made only after looking at *why* the
instructions are what they are. The disassembly had said 24 bytes and two
branches from the beginning. Counting the branches and asking what the second
one was for is the step that was skipped.

## The type cache did not want replacing, and the reason it looked like it did

Reading goccy turned up a real technique: it finds the minimum and maximum
`rtype` address through `go:linkname reflect.typelinks` and indexes a flat array
by `(typeptr - base) >> shift`, where this package used a `sync.Map` keyed by
`reflect.Type`. A `sync.Map` keyed by an interface hashes that interface on
every lookup, which is an indirect call to the type's hash function before any
comparison happens. Once per program that is nothing; once per value in a
stream it is not, and the note in `docs/competition.md` put it at 10% of a
stream decode.

Two replacements were written and both are slower.

**A generic cache**, `map[uintptr]F` behind an `atomic.Pointer`, keyed on the
type pointer taken from the interface's second word — no `linkname`, no
runtime internals, a lookup that is an atomic load and an integer map probe.
Unmarshal **+4.7%**.

**The same thing written out three times** without generics, on the theory that
a `map[uintptr]F` with `F` a type parameter loses the compiler's specialised
integer-key access. Unmarshal **+3.8%**. So it was not generics.

What it is, most likely, is the key itself:

	func typeKey(t reflect.Type) uintptr {
		return uintptr((*(*[2]unsafe.Pointer)(unsafe.Pointer(&t)))[1])
	}

There is no way to read an interface's data word without taking the address of
the interface, and taking the address of a parameter forces it to the stack. A
store and a load, per lookup, to save a hash.

**But the number was stale, and that is the part worth keeping.** The 10% was
measured before the per-Decoder and per-`encodeState` caches were added — the
ones that remember the last type and skip the lookup entirely. Profiling
Unmarshal now puts the whole of `sync.Map.Load` at **2.76%**, not 10%. The
workaround had already collected most of the prize, so every replacement was
competing for 2.76% and each of them spent more than that getting there.

`sync.Map` is a `HashTrieMap` as of Go 1.26, and for a map holding one entry —
which is what a benchmark that unmarshals one type has — it is a pointer chase
and hard to beat.

**The rule.** A technique read out of another library comes with a number
attached, and the number is about that library. Before adopting it, re-measure
the thing it is supposed to fix *here*, in the state the code is in now. Two
implementations were written against a figure that a previous change had
already invalidated.

## How much of a benchmark is the linker: about 8%

Entry 13 showed a 14% regression caused by nothing but an address change. The
obvious follow-up question is how big that effect is in general, and it is
answerable directly: build the same source several times with differing amounts
of dead code and watch a benchmark that the dead code cannot possibly affect.

Four builds, differing only in 0, 7, 14 or 21 unexported functions that nothing
calls:

	no padding          501,741 ns
	7 dead functions    491,382
	14 dead functions   504,024
	21 dead functions   532,253

**8.3% between the best and the worst, from code that never executes.**

This is the noise floor under every number in this repository, and it is much
larger than the run-to-run spread the gate was tuned against — 0.1% to 1.9% for
most of the gate, 4.5% for `GateUnmarshal`. A benchmark's absolute value is
partly a fact about where the linker put things.

What it changes:

- A regression smaller than this band is not evidence on its own. The gate's
  per-benchmark thresholds already reflect it, which is why `GateUnmarshal` is
  allowed 12% and not 8%.
- The way to tell a real change from a layout change is the instruction count,
  not more benchmark runs. Two builds retiring the same instructions in
  different time did not differ in any way the source explains.
- It cuts both ways. A change that *appears* to win by 8% may have won a
  lottery, and re-measuring it after an unrelated commit is the check.

The immediate case: a whole-number fast path in `appendFloat` measured
MarshalTo -10% and Unmarshal +8.8%. Counters settled it — MarshalTo retires
82.02 G instructions against 89.75 G, so that is real work removed, while
Unmarshal retires 90.867 G against 90.876 G and spends the difference entirely
in frontend stalls. One is a change and the other is an address.

**The rule.** Before believing a benchmark moved, count instructions. Before
believing it did not, remember it can move 8% for free.

## Fusing the five mask calls in Go, for documents too small to pay for them

A 36-byte document is four and a half words, and classifying it costs five calls
into simd — `MaskBits` twice, `MaskBitsAny` twice, `MaskBitsLess` once. Each is a
generic dispatch, a threshold check that sends it to the portable path anyway,
and a loop of four iterations. Profiling a 36-byte `Parse` puts 35% in those
five calls, and `simd.MaskBitsAny[go.shape.[]uint8]` alone at 14%.

So: do the same arithmetic, in the same order, word at a time, for all five
masks in one loop. Not a scalar index builder — that is entry 12 and it lost for
different reasons — just the five calls collapsed into the loop that was already
running.

It is slower at every size it applies to. Interleaved, two passes, minimum:

	bytes   five calls   one loop
	   15         87.4      118.3   +35%
	   29        106.2      126.7   +19%
	   36        116.6      134.7   +16%
	   50        135.2      158.0   +17%
	   64        121.9      119.9    -2%

**The interesting part is that a first measurement said the opposite.** Sweeping
the threshold and comparing against numbers taken from an *earlier build* showed
36 bytes going from 138.8 ns to 117.9 — a 15% win, consistent across four
threshold values. Every one of those numbers came from a separately compiled
binary, and the entry above this one measured that exact mistake at 8.3%.

The A/B is one binary against one binary, interleaved, and it says the opposite.

Why it loses is not mysterious once believed: eleven SWAR operations per word
against a compare and a predicate store. The dispatch overhead is real and it is
smaller than eleven operations per word, even at four words. There is no size at
which this wins, because the fixed cost it removes is smaller than the variable
cost it adds at the very first word.

**The rule.** A threshold sweep against remembered numbers is not a measurement.
Build both, run them alternately, and compare within one pass — and be most
suspicious when a sweep is *consistent*, because consistency across builds is
what a layout difference looks like.

## Deriving the bracket kind from masks, and an A/B script that lied

The extraction loop reads `data[p]` once per bracket to decide which of `{}[]`
it is. That is a scattered load into a document far larger than L1, and the
counters agreed it was a load and not a branch: 145,000 L1 misses per Scan of
citm against 2,364 branch misses, with the switch at 920 ms of a 10 s profile.

Two extra masks — `{[` for open-versus-close and `[]` for curly-versus-square —
give both bits from two *sequential* words per sixty-four bytes of document,
replacing one scattered byte per bracket.

It is 32% slower.

	Scan/twitter, three runs each, alone
	  before   59,126   59,769   59,906
	  after    78,177   78,365   79,030

Two more passes over the whole document cost far more than the scattered loads
they remove, and the reason is the ratio: a mask pass touches every byte, while
the loads it saves happen only at brackets — about one byte in twenty. Trading
1.7 MB of sequential reads for 85,000 scattered ones is a bad trade even though
scattered reads are individually dearer.

**The A/B script reported it as a 24% improvement.** The pattern used all
session pipes two labelled runs into awk, sorts, and compares. `NEW` sorts
before `OLD`, so the first field is the new number and the second is the old
one — and this particular copy printed them in that order while labelling the
columns the other way round. Every figure came out with the sign flipped.

It was caught because the "before" number did not match the recorded baseline:
the script said the old binary ran Scan/twitter in 77,889 ns where the gate's
baseline said 59,178. A number that should have been familiar and was not.

**The rule.** An A/B harness needs a control. Run the unmodified binary alone
and check it against the recorded baseline before believing anything the harness
says about the modified one — and if the two disagree, the harness is wrong
until proven otherwise. A measurement tool is code, and it is the one piece of
code whose bugs are invisible in its own output.

## Whitespace skipping is a quarter of a parse and near its floor

After the fused mask kernel, `Parse` on citm_catalog.json spends 25% of its time
stepping over whitespace — `skip` 25.5% cumulative, `skipRun` 13.9%,
`skipRunAcross` 4.6% — against 4.6% in the whole vector stage. The document is
71% whitespace, four spaces of indentation at a time.

That looks like the obvious next thing and it is mostly already done. The run is
a bit scan over the whitespace mask, so a run of any length costs the same as a
run of one; `noWS` proves the machine-generated case has none at all; and
`skipRun` caches the last mask word it read.

Disassembling `skipRun` says where the rest goes, and it is not one thing:

	4.40%  push %rbp                      the prologue -- it is a call
	2.41%  mov 0x18(%rax),%rdx            loading d.ix
	7.63%  test %rdx,%rdx                 the nil check on it
	4.76%  cmp %rbx,0xe8(%rdx); jne       the cached-word check
	3.75%  mov 0xa0(%rax),%rsi            the mask slice header

Ten percent of it is reaching the cache through `d.ix`, so moving those two
fields to `Doc` should pay. Measured, control first: Parse/citm 602,295 →
599,060, Parse/twitter 221,943 → 220,647, Valid/citm 412,943 → **417,487**. A
wash — about 1% better where there is little whitespace and about 1% worse where
there is a lot, because `Doc` is read by everything and sixteen more bytes of it
cost more than the indirection saves.

**The rest is call overhead spread thin.** `skipRun` cannot be inlined into
`skip`: `skip` sits at cost 79 against a budget of 80, and a single-byte fast
path that pushed it over cost 6%. So the floor is one call per token, and citm
has a quarter of a million of them.

What would actually remove it is not making the skip cheaper but not skipping:
indexing token *starts* rather than bracket positions, which is what C++
simdjson's pseudo-structural characters are. That was tried and is entry 2 —
slower here, because extracting the extra positions costs more than the scan it
saves.

**The rule.** A number being large is not the same as a number being available.
Twenty-five percent spread across a quarter of a million calls, each doing eight
operations, has no single place to attack; the profile says where the time is
and the disassembly says there is nothing in it to remove.

**A correction.** The comment that put these two fields on the index claimed
Doc placement cost 4.8%. It came from the A/B script with the inverted columns
(entry 16). The direction survived re-measurement and the magnitude did not.

## A size limit the code did not honour, and the off-by-one that nearly hid it

The library documents a 2 GiB limit on `Parse` and `Scan`, set by the int32 the
bracket positions are stored in. The real limit was half that, and crossing it
was a panic rather than an error.

The bracket stack packed two things into one int32: the entry index shifted left
one, with the opening kind — brace or bracket — in the low bit, so a closing
bracket could check that it matched without a second look at the input. That is
a good trick and it costs one bit. The cost was never accounted for: the index
gets 31 bits, not 32, so it overflows the sign at 2^30 entries and the pop's
`o >> 1` comes back negative.

2^30 entries fit in 1.5 GiB of `[[],[],...,[]]`, which is inside the limit the
library says it accepts. It panicked with `index out of range [-1073741823]`.

**The off-by-one.** The first attempt at a repro used `N = 2^29` inner pairs,
which is `2N+2 = 2^30+2` entries, and it parsed correctly. Only *openings* go on
the stack, and the last opening is at `2N-1 = 2^30-1` — one short. `N = 2^29+100`
panics. An entry count above the threshold is not the same as a *stack push*
above it, and a repro that gets that wrong reads as proof the bug is not there.

**The fix is the smallest array.** `stack` is one entry per level of nesting,
not one per bracket, so it is orders of magnitude smaller than `pos` and `match`
and int64 costs nothing measurable — 0.9% on Valid/canada against a control,
inside the 8.3% layout floor. Widening `pos` was never the answer: the index is
already 0.93x the document.

With the stack widened, an entry index is bounded by the document length and
fits an int32 for exactly the reason a position does, so 2 GiB is now the limit
in fact and not only in the comment.

**Rejected: 4 GiB.** Making `pos` and `match` unsigned would double it, which is
what C++ simdjson does. Not taken. It is a signedness change spread across the
binary search and every consumer of `match`, in the hottest code here, and the
answer above the limit does not change with the number — it is `Decoder`, which
streams and has none. A 2x capability gain is not worth a class of sign bug in
`matchBracket`.

**The rule.** A constant that names a limit is a claim about the code, and the
code has to be run at that size to know whether the claim is true. This one was
wrong for the whole life of the library because nothing in the test suite
allocated a gigabyte. The tests that check it now are gated on an environment
variable and skipped by default, which is the price of having them at all.

## The comparison sort was 18% of an encode, and that was not the floor

Not a rejection. A correction to a number recorded here, and the reason it was
wrong.

Sorting a decoded document's map keys was `sort.Slice`, which swaps through
reflect. Replacing it with `slices.SortFunc` over a concrete slice was measured
at 18% of marshalling a decoded document, and that 18% is real. What went with
it was the assumption that a comparison sort was the shape of the answer and
only the swap had been wrong.

It was not. `slices.SortFunc` still pays two costs a comparison sort cannot
avoid:

  - The comparator is a function value. Every one of the n log n comparisons is
    an indirect call the compiler cannot see through, and the body is small
    enough that the call is a large fraction of it.
  - Each comparison walks the keys from byte zero. JSON keys in one object share
    prefixes constantly -- twitter.json's status objects hold `id`, `id_str`,
    `in_reply_to_status_id`, `in_reply_to_status_id_str`, `in_reply_to_user_id`,
    `in_reply_to_user_id_str`, `in_reply_to_screen_name` -- so the same prefix is
    re-walked on every comparison that touches those keys.

A three-way radix quicksort has neither. It partitions on one byte at a time, so
a prefix is examined once for a whole subarray rather than once per comparison,
and the byte is read inline with no call.

	twitter, marshal a decoded document        sorted      sort alone
	slices.SortFunc                            986,932 ns    418,158
	three-way radix quicksort                  796,355       217,850

The sort itself is 1.92x, the whole encode is 19.3%, and the encode goes from
1.20x behind sonic to 1.05x ahead. On citm_catalog the sort nearly vanishes:
sorted is 4.6% above unsorted, where it used to be 41%.

**Two things this is not.** It is not a faster comparison -- `cmpString` was
already `strings.Compare` written out to avoid the call, and it is now deleted,
because the radix sort never compares two whole keys in the partition loop at
all. And it is not codegen: sonic reaches the same place with the same
algorithm, in plain Go, called from its JIT rather than compiled by it. That was
worth reading before starting, because it settled that the gap was reachable
without a code generator.

**The rule.** A measured improvement to a thing is not evidence that the thing
is the right shape. `sort.Slice` -> `slices.SortFunc` was 18% and made the next
question "which comparison sort", when the answer was that a comparison sort was
paying for an ordering property -- a total order on whole keys -- that emitting
sorted JSON does not need.

## A control taken from the first benchmark says nothing about the last

The rule from entry 16 is that an A/B harness needs a control: re-measure
something the change cannot touch and check it reproduces its recorded value. It
caught an inverted script once and a noisy machine twice. Here it passed and the
measurement was still wrong.

Re-recording the gate baseline after the number-scanner change, the control was
`GateParse/twitter` -- the first benchmark the gate runs, and one the change
cannot reach. It came out at 219,462 against a recorded 219,921, matching to
0.2% at a load average of 0.72. On that basis the baseline was updated.

`GateValid/canada` in the same file read 2,266,582 ns. It had just been measured
at 917,263.

The benchmark run had started quiet. `make verify` and `make fuzz` were started
while it was still going, and thirty-two fuzz workers took the machine. Twitter
had already finished; canada had not. The control was clean because it ran
before the interference, and every benchmark after it was garbage -- and a
baseline recorded from that file would have locked a 2.2 ms floor under a 917 µs
benchmark, so a real regression to twice the correct time would have passed the
gate silently.

**The rule.** A control has to be exposed to the same conditions as the thing it
validates, and "the same conditions" includes *when*. One measured at the start
of a run only certifies the start of the run. Either interleave it, or check
every benchmark the change cannot touch rather than one, or do not run anything
else for the duration -- which is the actual fix here, since the interference was
self-inflicted.

`benchcheck` already refuses to record above a load average of 4 and had
refused this file once, on an earlier attempt, with "a benchmark taken under
load is not a slow benchmark, it is no benchmark". It could not refuse the
second time: by then the load average had decayed, and the damage was in a file
written minutes earlier. A guard on the machine at write time does not see what
the machine was doing at measure time.

## Validating the document once instead of per skipped field

Unmarshal sets `strictSkip`, so a field the struct does not name is proved
well-formed by a grammar descent rather than stepped over with a bracket
lookup. That descent is 25.4% of unmarshalling twitter.json into a struct,
measured by turning it off — which is incorrect, and is exactly why it is only
an experiment:

	descent (correct)                 355,662 ns
	no validation of skipped fields   265,262      the floor, 1.28x past goccy

So 90 us is on the table, and it cannot simply be dropped: the index proves
brackets balanced and strings terminated, but not that numbers are well-formed
or that colons and commas are where the grammar wants them.

The obvious replacement is the mask walk. `Valid` already chooses between the
two and the comment there records the mask walk as 33% faster on twitter-shaped
whitespace, so proving the whole document once up front and then skipping with
a bracket lookup should be cheaper than descending most of it.

	descent per skipped field    355,662 ns
	validTokens once, then skip  396,971      11.6% slower

The 33% does not transfer. The mask walk costs about 132 us over the whole
document; the descent costs 90 us over the roughly 70% of it the struct skips.
Per byte they are within 2% of each other. What made the mask walk look faster
in `Valid` was everything else that differs between those two paths, not the
token loop.

**Which also kills the bounded version.** The plan behind this measurement was a
`validRange(start, end)` — the same state machine stopped at a subtree — so that
skipped fields got the fast validator instead of the descent. That is about a
hundred and eighty lines of delicate state machine, and it would have been worth
roughly 2%, not the 8% the 33% figure implied. The four-line whole-document
version answered the same question for nothing.

**The rule.** A ratio measured between two whole code paths is not a ratio
between the loops inside them. Before building the fast one into a second place,
check the cheap version of the same idea — it costs an afternoon less and
answers it.

## Doing it again, three hours after writing it down

Entry 21 says: do not run anything else while a benchmark runs, because a
control measured before the interference certifies nothing after it. Recording
the gate baseline again, the procedure was two independent runs with the two
agreeing as the control -- the usual control being unavailable, since that
change touched Parse, Scan and Valid on every corpus and left nothing untouched
to re-measure.

Two of fifteen disagreed:

	                      run 1     run 2
	GateStream/Decode   516,649   466,298   10.8%
	GateUnmarshal       460,652   410,322   12.3%

Both are the allocation-heavy ones, and both moved the way contention moves
them, because `gofmt -l` and `go vet` were run on the bench module during run 1.
The rule was followed except for the part where it was not: a vet in a different
module felt like it did not count, and the scheduler does not know what a module
is.

Run 3, with nothing else touching the machine, agrees with run 2 across every
benchmark within 1.4% and most within 0.8% -- including those two. The baseline
is the minimum over runs 2 and 3, sixteen samples.

**And benchcheck said the disagreeing runs were fine**, for two reasons, and
the first one I got wrong before checking. It compares in one direction, so a
run that came out *faster* is never a regression -- but that is not why these
passed. `GateUnmarshal` and `GateStream/Decode` are two of the three benchmarks
in `wideThreshold`, exempted at 12% and 15% because they allocate per value and
their timing includes whichever collections landed inside it. Measured from the
baseline the disagreements are 10.9% and 9.7%, inside their own exemptions. The
exemptions were doing exactly what they were written to do, and they are wide
enough to swallow a contaminated run.

So `-agree` was added: same comparison, both directions, per benchmark. And
testing it found a second defect, in code whose comment already described the
right behaviour:

	lim := *threshold
	if w, ok := wideThreshold[n]; ok && w > lim {
		lim = w
	}

The comment above it reads "A flag tighter than an entry in the table is a
deliberate ask for a stricter run and has to win, or -threshold 1 would silently
do nothing for three of fourteen." The code compares magnitudes only, so the
exemption wins whenever it is larger -- and `-threshold 1` did silently do
nothing for those three, which is the thing the comment says must not happen. It
now applies the exemption only when the threshold was not given explicitly.

**The rule.** When the question is "do these two runs agree", a threshold check
that only fires downward is the wrong instrument -- and per-benchmark exemptions
sized for noise are, by construction, sized to hide interference too. Also: a
comment describing what the code should do is not evidence that it does. That
one had been right and wrong in the same paragraph for as long as it existed,
and only writing a test that depended on it found out.

## Arguing about runtime internals instead of measuring what they were worth

The compiled map encoder allocated three times per entry. goccy allocates twice
for a whole map of any size, and it gets there with `//go:linkname` into
`runtime.mapiterinit`, `reflect.mapiterkey`, `reflect.mapiternext` and
`reflect.mapiterelem` -- walking the map's iterator with raw pointers, never
building a reflect.Value.

The question was whether to do the same, and the case against it was being
assembled before the case for it had a number attached. Two facts had already
turned up, and both cut against the caution:

  - Go ships `runtime/linkname_shim.go`, whose header reads "Legacy
    //go:linkname compatibility shims. The functions below are unused by the
    toolchain, and exist only for compatibility with existing //go:linkname use
    in the ecosystem." When Go 1.24 replaced maps with Swiss tables, the team
    kept these working on purpose, emulating a `hiter` layout that no longer
    exists.
  - goccy's `map112.go` / `map113.go` split shows the failure mode when one does
    break: `reflect.mapitervalue` became `reflect.mapiterelem`, and the fix was
    two files and a build tag.

None of that decided anything, because the missing number was how much the
technique was worth here. With plain reflect:

	n=64 struct        allocs      ns
	before                194  12,273
	after                   4   7,235
	goccy (linkname)        2   8,218
	sonic                   3   5,866

Four allocations, flat in n, against goccy's two. What linkname would buy from
here is one or two allocations per map, against thirty microseconds of encoding
at n=256 -- nothing. And sonic is still 1.23x ahead while allocating three
times, which says its remaining lead is not allocation at all, so the technique
would not have closed that either.

The three commits that did it are ordinary reflect: hoist the key's
TextMarshaler test to the type (`k.Interface()` boxes, and whether a type
implements an interface is not a per-value question), fill one reused Value with
`SetIterKey` instead of allocating one per entry, and hold every value in a
single `reflect.MakeSlice` sized by `rv.Len()`.

That last one carried a cost nobody would look for. `ptrOf` allocates and copies
whenever its argument is not addressable, and a Value from `MapIter.Value` is
not addressable -- `copyVal` does not set `flagAddr`. So every value cost two
allocations, not one: the box, and then a second copy to get a pointer to it.
Slice elements are addressable, so putting the values in a slice removed both.

**The rule.** "Depends on unstable internals" is a statement about risk, and
risk is only half of a decision. The other half is what the technique is worth,
and that is a measurement. Here it was worth approximately zero, which is a
better reason to skip it than the one that was about to be written down -- and
if it had been worth 40%, the shim and the build-tag precedent say the risk was
smaller than the hedge implied.

## A 3.8x microbenchmark that was worth nothing

Quoting is 54% of marshalling a struct, and `appendQuoted` called
`plainASCIIRun` first. For a string of printable ASCII that returns the whole
length and the early return fires -- so the vector kernel never ran on ASCII at
all. Two passes, a word-loop scan and then a memmove, where the kernel does one
fused pass that copies while it scans.

Routing strings of 64 bytes or more through the kernel instead:

	appendQuoted, ASCII    before   after
	96 bytes                 29.0    12.6    2.3x
	140                      41.0    20.0    2.1x
	256                      74.0    19.5    3.8x
	512                     127.4    33.5    3.8x

On the actual encode it was worth nothing. BenchmarkMarshalStruct went from
59,248 to 60,334 ns, which is inside the 1% the controls drifted, and the map
and decoded-document rows moved 0.3%.

The strings in the benchmark say why:

	short, under 64 bytes    829 strings              unaffected
	long and ASCII           124 strings   9,677 B    the only case this touches
	long and non-ASCII       248 strings  54,449 B    already used the kernel

A non-ASCII string was already reaching the kernel through the tail path. What
the change actually improved was 124 strings holding 12.8% of the string bytes
-- and it made the other 87% slightly worse, because it validates UTF-8 over the
whole string where the old path validated only the tail after the ASCII prefix.
3.8x on an eighth of the data, minus a little on the rest, is zero.

**The rule.** A microbenchmark measures a function; it does not measure how
often that function is the one being called, or on what. Before believing a
speedup, count what fraction of the real input reaches the path that got faster
-- that count took one test and would have predicted this result without
writing the change at all.

The 54% figure was not wrong, and that is the trap. Quoting really is half the
encode. But almost all of it was already on the fast path, and the profile
cannot show that, because a profile attributes time to functions rather than to
the inputs that drove them.

## A measurement in a comment that was wrong, and the reasoning under it

`cleanRun` tested for control bytes by clearing each byte's high bit first,
which turns 0x8D into 0x0D and calls it a control character -- wrong for 0x80
through 0x9F, the commonest UTF-8 continuation bytes. Changing it to the exact
test looked like a bug fix and was committed as one.

It was not a bug. `cleanRunOpts`, twenty lines below, already used the exact
test, under a comment explaining why `cleanRun` deliberately did not:

	It is worth an operation here and not in cleanRun, and the difference is
	the rest of the set. ... cleanRun also looks for 0xE2, which stops it at
	that text anyway, so there the extra operation buys nothing and costs
	2.5%. Measured both ways on both paths.

So a documented, measured decision was overturned on a 2.4% reading whose own
commit message admitted the controls had drifted 1% and sonic's 7%. That is the
wrong way round: a recorded measurement is evidence, and beating it needs better
evidence, not a noisier number in the other direction.

Re-measured properly -- three passes of twelve samples each way, with the Fast
path as a built-in control because it goes through `cleanRunOpts` and not
through `cleanRun`:

	                masked   exact
	Marshal         60,204  58,327   -3.1%
	MarshalTo       53,216  51,452   -3.3%
	Fast            34,902  35,000   +0.3%   control, untouched

The exact test wins, by more than the 2.4% originally claimed, and the control
confirms nothing else moved. So the change stays -- but it stays because of this
measurement, not the one it was committed on.

**Why the old number was wrong**, which matters more than which way it went. The
justification was that `cleanRun`'s 0xE2 probe stops the loop on non-ASCII text
regardless. `hasByte(w, 0xE2)` matches one byte value, and Japanese is E3 81 82
and its neighbours -- there is no 0xE2 in it. The probe never fires on CJK. What
was stopping the loop was the masked control test itself, mistaking continuation
bytes for controls. The comment described a mechanism that does not occur on the
corpus it was measured against.

**The rule.** When a comment records a measurement that contradicts what you are
about to do, the disagreement is the finding. Re-measure both, with a control,
before touching either -- and if the old number turns out wrong, correct the
comment rather than silently leaving it to argue against the code beneath it.

## Using the fused kernel on the continuation after an escape

The base encode's profile shows two kernels running over the same strings:
`jsonCopyRunAVX512` at 12.6% and `indexAnyOrLessAVX512` at 10.5%. The reason is
the loop shape. `JSONCopyRun` copies while it scans and stops at the first byte
needing an escape; after that the loop scans the next run with a separate call
and then copies it with `append`. Two passes over bytes the kernel could have
done in one, and after an escape near the front of a tweet there can be a lot of
them left.

Continuing with the kernel instead:

	                          control   change
	MarshalStruct/ours         59,295   60,536   +2.1%
	MarshalStruct/MarshalTo    52,152   54,440   +4.4%
	twitter decoded, sorted   789,481  816,442   +3.4%
	MarshalStruct/Fast         35,946   35,405   -1.5%

Slower, on everything except the path that does not use it.

The runs after an escape are short. A tweet has a newline or a quote every few
dozen bytes, so what the kernel gets handed is usually well under the length
where it repays its call -- and each continuation also pays a `growTo` capacity
check that the single up-front call paid once. The two-kernel profile was real
and the inference from it was not: `indexAnyOrLessAVX512` is not a redundant
second scan of the same bytes, it is scanning what is left, and the reason there
is a lot of it is that the string is long, not that the work is duplicated.

**The rule, and it is the fourth time today.** A profile shows two functions
doing similar work; that is not evidence they are doing the *same* work. The
check is cheap -- how long are the runs each one gets -- and it is the same check
that would have predicted the other three: how often is the path that got faster
actually taken, and on what.

## The floor was slower than the thing it was supposed to be a floor for

Nothing in the profile accounted for sonic's lead on struct encoding, and the
one structural difference left was that sonic compiles the field sequence to
machine code at run time while this makes an encodeFn call per field. That fits
a deficit spread thinly with no hotspot, and it is the kind of explanation that
survives because it cannot be checked by looking harder at the same profile.

So it was measured. A hand-written encoder for the exact struct: same fields,
same order, no reflection, no dispatch, no options consulted -- what perfect
codegen would emit -- checked byte-identical to encoding/json so it is doing the
same job.

	hand-written, no dispatch    61,311 ns
	ours, MarshalTo, Std         52,300
	ours, no options             35,189
	sonic ConfigStd              31,650

The floor is 17% SLOWER than the thing it was meant to bound. Per-field dispatch
is not the gap, and a code generator -- which was the next thing on the list --
would have been weeks of work to arrive somewhere worse than where the code
already is.

It is slower because it uses strconv.AppendInt and a byte-at-a-time escape scan,
and this package's own primitives beat both. Which is the actual finding: the
dispatch overhead is real but smaller than what the primitives buy back, so the
compiled-closure design is not what is costing anything.

**That last sentence was wrong, and this is the part worth reading.** "The
primitives beat the floor's primitives" says nothing about dispatch; it says the
experiment held two things different at once and attributed the difference to
the wrong one. The floor was rebuilt in the main package so it could call this
package's own appendInt and appendQuoted, leaving the field sequence being
straight-line rather than a loop as the only remaining difference:

	hand-written, our primitives   41,394 ns
	compiled encoder               50,530

The floor is 18% FASTER. Per-field dispatch IS a cost, the first floor could not
have shown it, and "codegen would not help" did not follow from that run. See
floor_test.go and task #146.

It is not the encodeFn calls: the leaf set covers string, int64/int, uint64/uint,
bool and float64, so in this struct only the nested User and the Statuses slice
reach f.fn -- 101 calls against roughly 2,100 field writes. It is the loop
itself. Per field: load &fields[i], test f.simple, test omitAll, compute
unsafe.Add(p, f.offset), switch on f.leaf. Generated code has the offsets and
key bytes as constants and does none of it.

So the rule below stands, but with a second clause: measuring the floor was the
right call, and a floor is only a floor if the ONLY thing it changes is the
thing under test. Two variables in one experiment is how a measurement produces
a confident wrong answer instead of no answer.

**Where the gap is instead**, from sonic's native/quote.c:

	if (*dn >= nb * MAX_ESCAPED_BYTES) {
	    *dn = memcchr_quote_unsafe(sp, nb, dp, tab);
	    return nb;
	}

It reserves six bytes of output per input byte and then runs a vector pass that
writes the escapes inline with no per-byte bounds check. simd.JSONCopyRun stops
at the first byte needing an escape and returns to Go, which emits it and calls
back. Five escapes in a tweet is five round-trips against one call. Our escaping
costs 17,452 ns on top of a 35,189 base; sonic's escaping and UTF-8 validation
are both inside its 31,650 total.

**The rule.** An explanation that fits the evidence and cannot be tested by more
of the same evidence is where to spend a measurement, not where to start
building. This one cost one benchmark and killed a multi-week direction. The
same measurement also produced the real answer, because knowing the floor tells
you which side of it to look on.

## Five attempts at appendQuoted, five regressions

The escaping path is 17,266 ns on top of a 35,189 ns base, and sonic does
escaping and UTF-8 validation inside 29,542 ns total. So it is the gap, and it
resisted five separate attempts:

	route long ASCII strings through the kernel     0%      (12.8% of bytes)
	continue with the kernel after each escape      +2..4%
	exact control test in cleanRun                  -3.1%   kept
	escapes interrupt the ASCII run, split fn       +6.9%
	the same, without the double scan               +5.3%

The last one is the instructive pair. `plainASCIIRun` returns early only when it
consumes the whole string, so one newline in an otherwise-ASCII string fell
through to `simd.ValidUTF8` -- a full validation pass over bytes all under 0x80
and valid by construction. Isolated, fixing that is worth a lot:

	escapes in 512 bytes    0      1      2      4      8     16     32
	before              131.8  195.4  202.1  218.7  240.1  262.7  301.7
	after               128.9  137.8  140.0  124.1  133.8  158.6  197.1

The first escape went from 63.6 ns to 8. And the encode got 5.3% slower.

The first version also re-scanned the ASCII prefix in the function it bailed
into, which cost 7-9% on its own and was a plain mistake. Fixing that left 5.3%
that is not a mistake: it is the cost of splitting appendQuoted in two, so the
non-ASCII path -- the long strings, 84.8% of the bytes -- goes through a call
that used to be straight-line code.

**What this says about the function.** appendQuoted is tuned to within a few
percent by its shape, not only its algorithm, and the shape is load-bearing: an
early return that the common case hits without a branch, and one function so
the compiler keeps it together. Every change that improved a case improved a
minority of the input and paid for it on the majority.

**The rule.** When a function has been optimised to the point where its
structure is the optimisation, a change that is locally better needs to be
measured on the whole before it is believed -- and "locally better" here meant
43% on a microbenchmark, five times, while the thing that matters got worse.

## The sixth attempt was the fifth attempt with the call on the other side

The escaping path took six tries. The fifth and the sixth are the same
optimisation -- an escape interrupts the ASCII run instead of ending it, so a
string that is all ASCII never pays for the UTF-8 validation pass -- with the
same isolated numbers:

	escapes in 512 bytes    0      1      2      4      8     16     32
	before              131.8  195.4  202.1  218.7  240.1  262.7  301.7
	fifth               128.9  137.8  140.0  124.1  133.8  158.6  197.1
	sixth               133.1  154.2  147.0  130.3  139.6  163.6  207.7

The fifth is the better of the two in isolation. On the encode:

	fifth    52,455 -> 55,644   +6.1%
	sixth    52,589 -> 50,008   -4.9%

The difference is which side of the branch got the function call. The fifth put
the non-ASCII path behind one, and non-ASCII strings are the long ones -- 248 of
1201, holding 84.8% of the bytes. The sixth leaves that path exactly where it
was, straight-line, and puts the ASCII-with-escapes case behind the call: 25% of
strings, and the short ones.

**What distinguished them was not the microbenchmark.** The fifth looks better
there. What said it would lose was that `jp/48` and `jp/96` -- non-ASCII, and
untouched by the change in principle -- had moved. In the sixth they did not:
42.31 against a 42.8 baseline, 19.89 against 19.6.

**The rule.** In a function tuned to within a few percent by its shape, the
optimisation is not the only variable; where the compiler is allowed to keep the
code together is another, and it can be larger. When measuring one, watch the
paths the change is not supposed to touch -- if they moved, the shape changed,
and the shape is what will decide the result.

## The quote kernel, built and then not used

sonic's lead on struct encoding came down to one mechanism: its `quote.c`
reserves worst-case output space -- six bytes per input byte, every byte
becoming \u00XX -- and then runs a bounds-check-free vector pass that writes
escapes inline. `simd.JSONCopyRun` stops at the first byte needing an escape and
returns, so the caller emits it and calls again.

So the kernel was built. `simd_json_quote`, emitted for amd64, arm64 and
riscv64; refused by the emission check on loong64, s390x and ppc64le because
clang allocates registers the Go runtime owns there, which is that check working
as designed. Tested against a loop written from encoding/json's rules over every
byte value, every escape shorthand, U+2028 and U+2029 and their lead-byte
neighbours, truncated sequences, 3,200 cases with an escape at every position
across a vector block boundary, and 3,000 random inputs. It is correct.

It made the encoder slower.

	                       control   change
	Marshal, struct         58,011   73,974   +27.5%
	MarshalTo, struct       51,501   53,424    +3.7%
	twitter decoded        797,747  806,834    +1.1%
	control goccy           92,334   93,057    +0.8%

The split between the two struct rows is the explanation. `MarshalTo` writes
into a buffer the caller already owns, so the reservation is usually free.
`Marshal` allocates one per call sized from a hint the pool carries, and asking
for six times the input immediately reallocates it -- every call, on a buffer
that then never uses five sixths of what it asked for.

**The reservation is the technique.** It is what removes the per-byte space
check, and it is also what an append-based encoder cannot afford: sonic writes
into a buffer it sized up front, and this writes into one that grows. The two
designs are not interchangeable at the point where the kernel is called, and no
amount of tuning the kernel changes that -- the cost is in the caller.

A first attempt made it worse still by reserving unconditionally: a 144-byte
non-ASCII string with nothing at all to escape went from 34.3 ns to 44.7,
because it paid for output space it never wrote. Reserving only after an escape
is known to exist fixed that and left the numbers above.

**The kernel stays in simd.** It is correct, it is tested, and a caller with a
pre-sized destination -- which is most callers of a quoting primitive -- gets
what it promises. It is simdjson that cannot use it, and that is a fact about
simdjson's buffer strategy rather than about the kernel.

**The rule.** A mechanism copied from another implementation carries its
preconditions with it. sonic's quoting is fast because of the reservation, and
the reservation is affordable because of how sonic allocates. Reading the first
half and not the second is how a correct kernel ends up 27% slower in place.

## Fusing validation into the copy, which the profile said was 44%

The Std encode walks every string three times: plainASCIIRun for the clean ASCII
prefix, validUTF8String over the tail, then JSONCopyRun over that same tail for
escapes. Profiled, those are 10.7%, 16.0% and 22.6% of a struct encode. sonic
walks it once.

So simd_json_copy_valid was built: simd_json_copy_run with the classifier from
simd_valid_utf8 folded into the same block loop, returning the count or a
negative value when what it copied was not valid UTF-8. It needs no extra output
space, which is what killed the quote kernel before it -- it still stops at
escapes rather than writing them.

	                       control   change
	Marshal, struct         58,711   60,094   +2.4%
	MarshalTo, struct       51,884   52,671   +1.5%
	twitter decoded        806,363  805,375   -0.1%
	control goccy           92,954   93,196   +0.3%

Slightly worse. The 16% is real and it is not available, for two reasons the
profile cannot show:

  - It is concentrated in the 248 strings of 1201 that hold non-ASCII. For the
    other 953, validUTF8String is answered by plainASCIIRun having consumed the
    whole string, and never runs at all.
  - Inside the kernel, an all-ASCII block already skips the classifier -- the
    `(v | prev) & 0x80` test is the same one simd_valid_utf8 uses. So fusing
    saves the call and the second walk, not the checking. What it adds is
    carrying `prev` and `err` across every block, including the ones that
    skipped.

Net: a saving on a quarter of the strings against a cost on all of them.

**The kernel stays in simd.** It is correct -- checked against every byte value,
malformed sequences of every shape at every offset across a block boundary,
5,000 random inputs and 5,000 valid ones -- and a caller that genuinely needs
both answers over the same bytes gets them in one pass. simdjson is not that
caller, because plainASCIIRun has usually answered both before the kernel is
reached.

**The rule, again and more sharply.** A profile line is a cost, not an
opportunity, and the difference is which inputs produce it. 16% spent in
validation across 1201 strings is not 16% available if 953 of them never enter
the function. Counting that took one test and it was not run first.

## An array element with a leading zero became two elements

Streaming `[01]` with Token and Decode returned two elements, `0` and `1`, and
no error. `[01,2]` returned three. encoding/json returns the `0` and then stops
with "expected comma after array element".

This is worse than a missing error. Invalid input did not merely get accepted;
it produced MORE data than it contained, and a caller ranging over elements got
a value that is not in the document.

Decode and Value consume the comma in front of an element after the first, and
neither required one to be there:

	if c == ',' {
		d.off++
	}

Not a comma, carry on. So `01` decoded the `0`, found no comma, shrugged, and
decoded the `1` as the next element. Token had the check the whole time -- see
`errAt("expected ',' after element")` in token.go -- which is why the bug was
invisible from the Token side and only reachable by decoding elements.

**Found by a test written to check something else.** The window path in
loadWindow needed cases where a batch boundary lands in an awkward place, so
one of them was an array holding a malformed number. It failed at every window
size including the one where the new code cannot run, which is what said the
bug was older than the change under test.

**The rule.** A differential test that only compares the happy path compares
the half that was already working. `[01]` is four bytes; the case cost nothing
to write, and nothing in the suite covered it because every streaming test used
valid input. Feed the malformed thing to both sides and check the count, not
just the values -- a decoder that invents an element passes any test that only
looks at the elements it does return.

## A truncated array hung the decoder forever

`[1,2` streamed with Token and Decode never returned. Neither did `[1` or
`[{"a":1},2`. Not slow -- a spin, with no bound and no allocation, on four
bytes of malformed input. Anything decoding untrusted JSON with a Decoder had
an unbounded hang reachable by truncating an array after a number.

loadOne:

	end, ok := d.valueEnd(d.buf, d.off)
	if ok { ... }
	if d.err != nil {
		if d.err == io.EOF && end > d.off && d.buf[d.off] != '"' && ... {
			continue
		}

Nothing in that loop changes state when `ok` is false. peek does not advance
past a non-space byte and valueEnd is pure, so `continue` re-ran exactly the
same computation and took the same branch, forever.

The intent was right and only the control flow was wrong. A number whose end
the buffer cannot prove, with the reader at EOF, IS a complete number -- the end
of the input is the end of the value, and encoding/json hands back the 1 and the
2 from `[1,2` before it stops. The fix is to accept the value ending there, not
to loop hoping for input that is not coming.

The first attempt at the fix returned io.ErrUnexpectedEOF instead, on the
reasoning that a container that never closed is an error. That is true and it is
not this value's error: it belongs to the read AFTER the last good value, which
is the rule safeEnd already follows everywhere else. The differential caught it
immediately -- one element back where the stdlib gives two.

**Nothing found it for as long as it existed.** Not the suite, not seven fuzz
targets. FuzzDecoderAgainstStdlib decodes at the top level, where a different
loader handles framing; FuzzTokenAgainstStdlib reads tokens and never decodes an
element. loadBatch runs only with a container open, so the entire batched
element path -- the one the README recommends for documents too large to hold --
had no fuzzer over it. `[1,2` was already sitting in streamInputs; it was fed to
Decode, which never enters that path, and never to Token-then-Decode, which
only does.

**The rule.** Ask which code a fuzz target can actually reach, not which
package it lives in. Seven green targets and a suite that passed said nothing
about a function none of them called. The test that found this was written to
check something else and found it in its first run, because it was the first
thing to call that code with input designed to break it.

## A microbenchmark said 1.6x and the encode did not move

plainASCIIRun is a byte loop over a 256-entry table and was 18.1% flat of the
struct encode with dispatch removed -- the largest single item in that profile.
cleanRun beside it does the same job eight bytes at a time with SWAR. So the
obvious change was to make plainASCIIRun match cleanRun.

It is 1.5x SLOWER, at every length measured:

	bytes      4      8     12     16     24     32     64    128
	SWAR    2.27   3.38   4.23   6.21   9.14  11.90  23.57  46.63
	byte    1.22   2.01   2.81   3.58   5.20   6.74  13.06  25.71

and 1.50x slower over all 18,099 strings in twitter.json. The stopping set has
five members, so a word test needs five hasByte chains at four operations each
plus an exact below-0x20 test: twenty-five-odd operations per eight bytes,
against eight L1 lookups whose branch is taken every time until the byte that
ends the run and therefore predicts perfectly. No length is long enough to turn
that around.

**Then the same test was run on cleanRun, which ships as SWAR**, and it lost by
more -- six stopping bytes rather than five:

	bytes      8     16     32     64    128    512   4096   corpus
	SWAR    3.54   6.80  13.08  25.53  50.76  202.0   1592   203566
	byte    1.98   3.59   6.80  13.10  25.99  124.1  842.9   125893

1.9x at 4 KB. So cleanRun was rewritten as a byte loop, which by the
microbenchmark should have been worth about 3% of the encode.

**It was worth nothing.** Interleaved A/B, minimum of nine runs each:

	                            byte loop     SWAR
	DispatchFloor/compiled         51016     50506
	DispatchFloor/handwritten      41151     41305
	GateMarshal/Marshal           150166    148276
	GateMarshal/MarshalTo         140746    136247
	GateStream/Encode             214392    211665

Every difference is inside the 8.3% code-layout noise floor and the sign is not
even consistent. Reverted.

**Why the microbenchmark lied.** It fed cleanRun whole corpus strings, and
cleanRun never sees those. appendQuoted takes clean strings on its own fast path
through plainASCIIRun; cleanRun is reached only from appendBody, on the tail
AFTER an escape has been found, and those tails are short. Below eight bytes the
SWAR loop runs zero word iterations and falls straight into the same byte loop
it was being compared against -- so on its real inputs the two are the same
code, and the profile's 8.9% is time neither version can avoid.

**The rule.** A microbenchmark measures the function on the inputs you chose,
and the profile tells you the function is hot, and neither tells you the two are
the same inputs. Before optimising a hot function, find out what it is actually
called with. Here that was one question -- who calls cleanRun and with what --
and the answer invalidated both the microbenchmark and the plan built on it.

Keeping the SWAR was then the right call for the same reason the change was
wrong: there is no evidence to move shipped code either way, and "the simpler
one also wins a benchmark that does not apply" is not evidence.

## Two green fuzzers either side of a broken interaction

Walking an object the way encoding/json documents -- Token for the key, Decode
for the value -- did not work. At all. On `{"a":1}`:

	d.Token()          -> {          ok
	d.Token()          -> "a"        ok
	d.Decode(&v)       ->            "unexpected character at byte 0"
	d.Token()          -> 1          the value, as a token

Decode failed AND did not advance, so the next Token returned the value the
Decode should have read. Every object, not an edge case.

A colon belongs to the key before it and Token consumes it on its next call, so
that a key followed by something other than a colon comes back as a key and then
an error, which is where encoding/json reports it. That is right. But then
whoever reads the VALUE has to consume that colon, and Decode and Value did not
-- they began parsing at the `:`.

**Nothing found it, and the reason is the interesting part.** Token had a
differential fuzzer and passed: a pure token stream never asks Decode for
anything. Decode had a differential fuzzer and passed: it decodes at the top
level and inside arrays, where there is no colon. The bug lives exactly in the
seam between them, and neither target crosses it. Two green fuzzers, one broken
API, and the README recommending it.

`Decode` where an object KEY is expected was wrong in the other direction at the
same time: it returned the key as a string where encoding/json refuses with "not
at beginning of value". Found the same day, by scoping a new array fuzzer away
from objects to keep it focused -- the scope restriction was the evidence.

**The rule.** Fuzz the SEAMS. A target per API tells you each API works alone,
which is not the claim anyone depends on; callers interleave them. The three
bugs found in this file this week -- this one, `[01]` becoming two elements, and
the hang on `[1,2` -- were all in code reachable only by combining two calls,
and all three were invisible to targets that each exercised one call.

FuzzWindowObject now walks objects as Token-then-Decode against the standard
library and compares the whole sequence, not just the final error: a decoder
that returns the right values in the wrong order passes any check that only
looks at where it stopped.

## Three guesses at an 18% gap, and the disassembly answered it in one look

Straight-line code encoding the same struct is 18% faster than the compiled
field loop. Three rounds went into guessing why, each tested with perf deltas of
one to four percent -- inside the 8.3% code-layout noise floor, so none of them
proved anything either way:

  - the key append, on the theory that `append(b, f.keyComma...)` is a memmove
    call where straight-line code gets inline stores;
  - cache footprint, on the theory that encField is 128 bytes and a twelve-field
    struct is twenty-four cache lines walked per encode;
  - per-field bookkeeping, counted by hand off the source.

The user stopped it: "dude just read the assembly under gdb and figure out what
is happening." One `go tool objdump` later:

	SUBQ $0x160, SP      ; a 352-byte frame
	MOVQ 0x68(SP), R10   ; i, from the stack
	INCQ R10
	MOVQ R10, 0x68(SP)   ; i, back to the stack
	MOVB DL, 0x47(SP)    ; first, to the stack
	MOVQ 0x68(SP), R11   ; i, from the stack again

The loop counter and a bool round-tripping through memory once per field. The
closure inlined the whole general-field path -- a reflect.Value, an index walk,
four option tests, a five-way switch -- so the register allocator had nothing
left for the hot path and spilled it. **No performance counter reports register
pressure.** It is not in the profile, not in cycles, not in cache misses. It is
visible in the instructions and nowhere else.

Further down, two more things only the disassembly shows:

	MOVZX 0x5b(SP), R8   ; Options.EscapeHTML
	MOVZX 0x5a(SP), R9   ; Options.ValidateStrings
	MOVZX 0x59(SP), R10  ; Options.SortMapKeys
	MOVZX 0x57(SP), R11  ; Options.OmitZeroStructFields
	CALL simdjson.writeLeaf(SB)

Go's ABI passes a four-bool struct as four registers, so every string field
reloaded four bytes from the stack to set up appendQuotedOpts. And writeLeaf --
a helper extracted to share a switch between two loops -- did not inline, which
the source cannot tell you and the first line of its disassembly can.

**What it was, measured after fixing all three:**

	                        base        after
	instructions        4.399 B      4.348 B    -1.2%
	cycles              805.3 M      789.6 M    -1.9%
	branches            940.7 M      938.5 M    -0.2%
	branch-misses       1.824 M      1.839 M    +0.8%
	L1-dcache-loads     1.233 B      1.139 B    -7.6%
	L1 load-misses      24.04 M      23.56 M    -2.0%

Not the branch predictor: misses are unchanged, and 1.8 M out of 940 M branches
is a 0.19% miss rate because `f.simple` gives the same answer for a given field
every time. Not cache misses either: the loads hit L1 98% of the time. It is
ninety-four million fewer loads -- load-port pressure and store-to-load
forwarding latency on spill slots feeding a call.

**The rule, now in CLAUDE.md.** Disassemble first, always. Go compiles in
seconds and there is no cost to looking. A counter can tell you that something
is slow; only the instructions tell you that the compiler put your loop counter
in memory.

## A sort benchmark that measured a trained branch predictor

sortPairs on 256 keys measured 2,855 ns, against slices.SortFunc's 6,224 on the
same input. That was used to conclude the radix sort was not the problem, and
to go looking elsewhere for the map encoder's n=256 deficit.

The benchmark shuffled its input ONCE with a fixed seed and sorted that same
permutation every iteration. The branch predictor learns a fixed sequence of
branch outcomes in a few iterations and then gets them all right. Cycling
through sixty-four permutations instead:

	one permutation     2,810 ns
	many permutations   7,844 ns

2.8x. A real map walk produces a different order on every call, because Go
randomises map iteration, so the honest number was always the second one.

**What it was hiding.** Branch misses per element:

	n=64    0.1 misses/elem      647 ns
	n=256   3.1 misses/elem    7,954 ns

Four times the keys for twelve times the time, where n log n predicts 4.6x,
while instructions per element rose only 15% across that range. Below about
sixty-four keys the whole recursion fits the branch history table; above it,
the three-way partition's branch on a data byte mispredicts about three times
per element, and at roughly fifteen cycles each that is the entire
superlinearity.

**The obvious fix is slower.** A counting pass has no data-dependent branch at
all -- count each byte value, prefix-sum, scatter -- so it was written and
tried for groups of 96 or more:

	n=256    7,992 -> 12,901    61% SLOWER
	n=1024  40,034 -> 45,780    14% slower

Because the counting pass costs about 770 operations of FIXED overhead per
level -- zero a 258-entry counter, prefix-sum it, then scan 256 buckets to find
the ones worth recursing into -- and it pays that whether the level splits the
group or not. These keys share an eleven-byte prefix, so most levels split
nothing at all. The three-way path already handles exactly that case with
commonPrefixEnd, which finds where a group stops agreeing and jumps straight
there; the bucket path had no equivalent and paid full price per byte of shared
prefix.

Reverted. The finding stands and the fix does not: the sort is misprediction
bound at n >= 256, and a branch-free partition is not enough on its own,
because the fixed cost of being branch-free exceeds what the mispredictions
cost until the groups are much larger.

**The rule.** A microbenchmark over randomised data must randomise per
iteration, or it measures the predictor. This is the second benchmark in this
file to have measured its own harness rather than the code -- see also the
cleanRun microbenchmark, which fed the function inputs it never receives.
BenchmarkSortPredictorTrap in sortmap_test.go now carries both numbers so the
factor of 2.8 is in the tree and not only in this file.

## A kernel call below the kernel's own threshold is a Go byte loop

appendQuoted takes the clean-string fast path in two passes: plainASCIIRun scans
the whole string, then it is appended. simd.JSONCopyValid does both in one --
copy, stop at the first byte needing an escape, and prove the UTF-8 -- and needs
no more room than len(s). It is exactly the primitive, so it was wired in for
strings of kernelScanMin (32) bytes or more.

35% SLOWER on Marshal, three interleaved rounds, no overlap:

	                base            fused
	Marshal      156,008-159,395  211,004-219,542
	MarshalTo    141,770-144,273  190,241-192,821

The first guess was the reservation -- growTo reallocating and copying the whole
output buffer once per long string, which is what sank simd_json_quote. Adding a
capacity guard changed nothing, so it was not that.

The profile named it in one line:

	ref.jsonCopyValid   20.54% flat

**The kernel's guard has its own threshold and it is 64, not 32.**

	func jsonCopyValidAVX512Guarded(dst, b []byte, html byte) int {
		if len(b) < 64 || len(dst) < len(b) {
			return ref.JSONCopyValid(dst, b, html)
		}

Every string between 32 and 63 bytes -- which on this corpus is most of the
strings long enough to reach the call at all -- went to the portable Go
reference. Calling a "kernel" is not the same as running one, and nothing in the
type system or the name says so. simdjson's kernelScanMin is 32 because that is
where simd.JSONCopyRun's threshold was lowered to; JSONCopyValid's was never
lowered, and the two constants had drifted apart silently.

**At the right threshold it still does not pay.** Retried at 64, two rounds:
Marshal 156,974/160,829 against 161,873/160,915, MarshalTo 141,721/143,826
against 147,147/146,436. One to four percent worse, consistently. Strings of 64
bytes or more are 865 of the 18,099 in twitter.json, 4.8%, so the saved pass
reaches too few strings to pay for a length test on every string.

Reverted, and the simd replace directive with it.

**The rule.** Before calling a kernel, read its guard. A threshold that sends
short inputs to a reference implementation is the correct design -- vector code
loses on short inputs -- but it means the caller's threshold and the kernel's
are one constant that happens to be written down twice. When they disagree the
result is not a slow kernel, it is no kernel, and the only place that shows is a
profile.

## Replacing a vector pass with a scalar one to "skip work"

With exactly one of EscapeHTML and ValidateStrings set, appendQuotedOpts
validates the whole string before writing it:

	if o.ValidateStrings && !validUTF8String(s) {

which validates pure-ASCII strings too, and those are 95% of the strings in
twitter.json. appendQuoted -- the branch taken when BOTH options are set -- has
had a fast path for that since it was written: run plainASCIIRun, and if it
consumes the string there is nothing to validate. So the fix looked obvious:
give this branch the same prefix skip.

3 to 4% SLOWER, three interleaved rounds:

	opts=validate   before 52,313-52,864   after 54,207-54,513

Because validUTF8String is VECTOR above 64 bytes -- it calls simd.ValidUTF8 --
and plainASCIIRun is a scalar byte loop. On a pure-ASCII string the "skip" put a
scalar pass in front of a vector one that was already nearly free on that input,
and on a string with an escape early it added the scalar pass and kept the
validation as well.

The reasoning was sound for appendQuoted and does not transfer, because there
plainASCIIRun is already being run for its own sake -- it has to find the first
byte needing an escape -- so the validation skip is free. Here it is not run for
anything else, and paying for it to avoid a cheaper pass is backwards.

**A number that nearly caused a wrong conclusion.** In the same runs opts=both
moved 3% the other way, which looks like the change helping. It cannot have:
both options set takes appendQuoted and never reaches the line that changed.
That 3% is the code-layout noise floor, on a benchmark the change provably does
not touch, and it is the reminder that a delta on an untouched path is the
control -- if the control moves as much as the treatment, neither number means
anything.

**The rule.** "Skip the work" only pays if the thing doing the skipping is
cheaper than the thing skipped. Check which of the two is vectorised before
assuming the guard is free.

TestValidateStringsSkipsASCII stays. That branch had no differential coverage --
the main marshal fuzzer only reaches appendQuoted -- and the twenty cases here
cover prefixes ending at a byte above ASCII, at a byte needing an escape, and at
neither, against encoding/json.

## The quote kernel, retried with the confound removed

The +27.5% entry above blamed the reservation: Marshal sizes a fresh buffer per
call from a hint that remembered the last OUTPUT LENGTH, so the kernel's
six-bytes-per-byte demand re-grew the buffer on every call. That left a live
hypothesis: fix the hint and the kernel wins.

Fixed by one line -- the hint remembers cap(out) instead of len(out), so a
buffer that grew for the reservation once arrives pre-grown ever after -- and
retried with the kernel behind a room check, three interleaved rounds:

	                              control      quote kernel
	GateMarshal/Marshal        154.6-159.0k   156.5-157.5k   wash
	GateMarshal/MarshalTo      140.8-142.0k   141.4-142.2k   wash
	DispatchFloor/compiled      49.7-50.1k     54.5-56.1k    +9.7%, every round

The reallocation blowup is gone -- the pooled Marshal row no longer degrades at
all -- and the kernel STILL loses, by ten percent on the floor corpus, with the
room present and the buffer retained. So the original entry's split was two
defects, not one: the reservation recurrence (real, fixed, worth nothing on its
own because nothing else needs the room), and the kernel path losing to
copy-run-plus-Go-escapes on strings as this corpus actually has them (most
escapes cluster in short strings; the long strings the kernel gets are mostly
clean, where it does the same work as JSONCopyRun plus a wasted room check).

Reverted whole, including the hint line: without the kernel there is no
reservation to absorb, and a hint that rounds capacity up for no consumer just
fattens every allocation.

**The rule.** When an experiment fails with two things different, fixing one
and re-measuring is the only way to learn which mattered -- and the answer can
be "both, and the fix for yours does not rescue theirs". This closes the fused
quote-kernel line: reservation fixed, kernel measured on its own, still slower.
The JIT-free ceiling for this encoder's struct row stands at the generated-code
number until someone has a genuinely new idea, and docs/wrong.md now holds
twelve measured reasons why the next micro-idea is probably already dead.

## Sorting a permutation instead of the pairs, to fit L1

The sort's remaining scaling past n=1024 is L1 misses: the pairs are 24 bytes
each, so at n=1024 the array plus its scratch is 48 KB against a 32-48 KB L1,
and the counting pass's scatter misses. Sorting a 4 KB permutation of int32
indices instead, with the pair array untouched until one final apply, was the
obvious fix.

30 to 43 percent SLOWER, at every size, on varied permutations:

	n          256     1024     4096    16384
	pairs    6,164   28,622  111,926  493,223
	perm     8,818   37,931  156,875  704,338

The permutation removes the scatter of 24-byte entries and replaces every key
access with TWO dependent loads -- perm[i], then ks[perm[i]] -- and the second
is itself scattered across the string headers. A radix sort reads key bytes
far more often than it moves entries, so trading cheaper moves for costlier
reads loses everywhere, and it loses MORE as n grows because the indirection
misses grow with the same L1 pressure the change was meant to relieve.

The rule, which this file keeps re-earning: the fix for a memory-bound loop
has to reduce total misses, not relocate them onto the hotter access path.
Entry closed with #151; the pair sort as shipped is the right shape at every
size measured.

## Removing matchBracket from the struct loop, after it worked twice on arrays

compileLeafArray and compileLeafSlice both won by walking to the closing
bracket instead of binary-searching the structural positions, so the same
surgery on compileStruct — citm is a hundred thousand small objects, and
matchBracket plus lowerBound showed 60ms of a 440ms profile — looked like
the third win in a row.

	citm into structs, minimum of three, interleaved:
	with matchBracket        1,333 MB/s
	walking to the brace     1,143 MB/s     -14%
	canada rode along        858 -> 844

The disassembly says why the arrays won and the struct lost. The frame
SHRANK (248 to 224 bytes) — no spill story — but the body grew 8%, and the
old loop's bound `i < vEnd-1` was the proof the compiler used to elide the
bounds checks on every data[i] in the member loop; the walking version
re-checks length at the loop top, per member, and pays an extra branch for
the '}' test. The leaf arrays had two-element bodies where matchBracket was
a third of the per-value work; a struct member's body is fifty times that,
so the search amortizes and the loop shape is what matters.

The rule: a win is a property of the loop it happened in, not of the
technique. Reverted whole; the arrays keep their version, the struct keeps
its bracket match.

## Decoding without the index, measured on the shape that suggested it

goccy leads citm-into-structs 1,879 to 1,333 MB/s, and the profile put
buildIndexWhole at 16% of our decode while the struct decoder re-walks every
byte anyway — so an index-free decode path for compiled structs looked like
the citm answer. A prototype swapped the four index-coupled primitives for
byte walkers (whitespace to skipSpaceSlow, strings to an escape-aware scan,
extents to a depth walker), decoded all three corpora identically to the
indexed path, and then measured:

	Unmarshal into structs, indexed vs no index, minimum of three:
	citm      1,309 -> 245 MB/s
	twitter   1,903 -> 465 MB/s
	canada      849 -> 203 MB/s

Four to five times slower everywhere, including the corpus the idea was
for. The index's 16% line item buys the other 84%: the whitespace skip, the
string extent, and the bracket match are all one mask operation each
BECAUSE the index prepaid them, and the byte-walking versions cost far more
than the prepayment. goccy wins citm not because skipping preprocessing is
free but because its per-token core is a hand-tuned scanner family built
for exactly that; reproducing it inside this architecture means writing a
second library.

The rule: a profile line for shared infrastructure is not a savings
estimate. Removing it re-prices every consumer. citm-into-structs stays
goccy's row until someone has an in-architecture mechanism for the
per-token layer.

## The quote kernel, third attempt: only the tail after the first escape

Entries above killed the fused quote kernel whole-string, twice. The
remaining hypothesis was the hybrid: let JSONCopyRun take the clean head
exactly as shipped, and hand only the REMAINDER after the first escape to
JSONQuote — escapes cluster, so the tail is where they live.

On a synthetic corpus built to have clustered escapes it won 8-12%,
thresholds swept in one binary. On twitter — the corpus the Marshal row is
measured on — it lost 22-44%, interleaved builds, three rounds:

	BenchmarkMarshalStruct/ours, 300x, minimum irrelevant — every round:
	without hybrid   63.9-64.2 us
	with hybrid      78.3-92.1 us

Real strings carry one or two escapes with a long tail behind them: the
kernel then processes the whole tail through its write-every-byte path and
demands a 6x worst-case reservation per string, where the Go loop pays two
two-byte appends and lets JSONCopyRun-style memcpy handle the rest. The
synthetic corpus was the kernel's best case and the measurement said even
that was only 10%.

Third strike closes the line for real: the quote kernel loses whole-string,
loses hybrid, and the reservation it demands was itself a prior entry's
regression. Small-struct Marshal stays sonic's row pending a mechanism that
is not this kernel.

## Stepping the bracket cursor past a leaf's closer

matchBracket plus lowerBound was 17% of the citm struct decode, and the miss
pattern looked structural: after a leaf container the cursor points at the
closer nothing will ask for, so the sibling asked for next misses by one
entry, a hundred thousand times. Landing the cursor past the closer when
match[k] == k+1 — one comparison in the hit path — should have turned the
sibling misses into hits.

	Interleaved builds, three rounds, minima:
	citm      1,149 -> 1,161 us    wash
	canada    2,682 -> 3,203 us    +19%, every round
	twitter Parse                  wash

citm did not care and canada was wrecked. The cursor serves every
matchBracket consumer — the decode descent, Parse's validation walk, the
navigation paths — and their access orders differ; the leaf-step helped the
one pattern the profile pointed at and broke a hotter one in canada's
deeply nested rings, where the next request after a leaf is NOT the sibling.
The one-entry gallop the fix removed costs two probes; the mispredicted
landing it introduced costs a full gallop somewhere else.

The rule, again from a different angle: shared infrastructure tuned to one
caller's trace is a regression for the callers not in the profile. The 17%
line stands until a fix knows which walk it is serving.

## The small-Marshal row, decomposed to its end

sonic marshals the twitter struct in ~31us against our 64, and the plan to
close it was structgen emitting sonic-shaped code: one worst-case
reservation per struct, straight-line index writes, the quote loop inlined
so bounds checks fall to the visible reservation. Before building it, the
arithmetic was checked against what this file already holds.

The gap decomposes as: the escape algorithm (~15us -- whole-string kernel
twice, tail-hybrid once, and the SWAR-write variant assessed under the
noise floor before it was built; the scan side is ALREADY word-wise SWAR),
the field-table walk and call boundaries (~4-6us, the part codegen can
reach), and primitives that structgen measured within 3% of this package's
own floor. Perfect generated code that keeps our escape algorithm recovers
the middle term only: a predicted ~8% on a row that needs 2x.

sonic's remaining margin is not overhead to shave -- it is a different
escape ALGORITHM (reserve worst case, write escapes inline in one vector
pass) that is only profitable inside code that owns the whole buffer
lifecycle, which for sonic is JIT-generated machine code. Reaching it
JIT-free means hand-vectorizing the fused writer as a kernel and winning
back the reservation economics that three measurements said we lose.
Nothing in this file's fifteen-plus entries on the subject suggests a
fifth attempt differs.

The row is terminal for this architecture, now by decomposition rather
than exhaustion: every term is either at its floor, measured dead, or
belongs to a mechanism this package has chosen not to have. The standing
answer for callers who need that row is structgen (11% back) and the fact
that every OTHER Marshal shape in the tables is ours.

## On-demand GetPath, stopped by its own differential before the benchmark

The C++ original's ondemand design was the one mechanism it had that this
package did not: walk forward to the requested field, index nothing. GetPath
on a small document pays Scan's mask passes and the Doc's setup to read one
scalar, so a forward walker looked like the sub-2KB answer, scoped to the
airtight subset -- scalar terminals only, containers and wildcards falling
back to the index.

The differential killed it in three catches, each a real semantic edge:
empty path means the root, not the empty key; the component split has
escape-aware rules (cutPath) a hand-rolled split silently disagrees with;
and -- the fatal one -- GetPath's documentation PROMISES that a document
that does not parse yields Invalid, which means the walker must reproduce
Scan's exact structural acceptance: balance under shifted quote pairing,
control bytes, every byte-level rule, on every call. Each fix converged the
walker toward the cost of the Scan it existed to skip. ondemand affords its
speed by NOT making that promise; our API made it years ago and callers
hold it.

Reverted before any benchmark ran -- the differential measured the design's
cost in correctness machinery first, which is cheaper than measuring it in
nanoseconds later. The sub-2KB floor stays what the contract prices it at:
one Doc and one index for a real promise about broken input. A future
GetPathTrusted with Scan's documented looseness could revisit this; GetPath
itself cannot.

## The 70ns kernel call that was 8ns: profile flat% lies below ~10ns

The small-document profile showed jsonMasksAVX512 at 17.6% flat -- ~70ns of
a 395ns decode -- and the manifest showed its guard using thScan=64, tuned
for one-mask scanners. The story wrote itself: five-predicate entry cost,
mistuned crossover, route small inputs to the SWAR ref.

The crossover sweep, interleaved, minimum of three, said there is no
crossover:

	n=64    kernel  5.5ns    ref   59ns
	n=192   kernel  7.8ns    ref  164ns
	n=2048  kernel 46.9ns    ref 1692ns

The kernel wins 10-36x at EVERY size. The 70ns was sampling skid: a sub-10ns
function invoked three million times collects interrupt samples from the
code around its call site, and its flat share inflates roughly tenfold.
The profile was not wrong about where the program counter was; it was wrong
about what that means for a function this small.

The rule joins entry 13's family: below ~10ns per call, pprof flat% is not
a cost decomposition. Counters (instructions:u, cycles:u) or an interleaved
microbench of the function alone are the only honest instruments at that
scale -- the same instruments the 8.3% wall-clock floor already mandates for
small deltas. thScan stays 64; nothing ships.

## The SML small fixture, decomposed to the same wall

After the allocation fixes took the field's common small fixture from
1,042 ns to 404 (past sonic, 323 B/op), the remaining 2x to goccy's 176
was split with counters, skid-free: ~3,075 instructions of pipeline
(index, scanRoot, pools, reflect entry) plus 4,833 of decode walk against
goccy's 6,120 for everything.

The planned fused tiny-document indexer died by arithmetic before it was
written. Its realistic ceiling -- kernel dispatch, the setup reslices, the
counting pass and the second bracket pass, together ~800 instructions --
leaves 2,275 + 4,833 = 7,108, still above goccy's total. The pipeline is
not the wall; the DECODE WALK is: 537 instructions per field, against
goccy's 680 per field-equivalent including all its scanning. That is the
same per-token scanner core recorded for citm and for the index-free
prototype, now measured at its sharpest.

What stands: 404 ns, second to goccy's scanner core on its home fixture,
ahead of everything else including sonic; the row's honest floor for this
architecture unless that wall falls, and three entries now say what
falling would take. The medium and large fixtures' gaps are the same wall
at larger n. pprof was not consulted this time (see the entry above on
skid); every number here is instructions retired.

## Splitting the ride-alongs out of the chain loop, with the spills as motive

The disassembly that found the 464-byte frame made the split look
overdue: run the chain in the plain loop even when validating, give the
ride-alongs a tight pass of their own, recompute escapedMask there. The
fold's own comment justified itself with "both are in registers at this
point," and the frame said they were not.

	gsoc-2018 index, instructions, interleaved, three rounds:
	fused (with hoist + anyWS fold)   13,573k
	split                             15,381k    +13.3%, cycles +16%

The fold survives its broken premise. Recomputing escapedMask -- a real
call per word -- plus re-loading esc and inStr and paying a second loop's
overhead costs more than the spill traffic it removes. The hoist and the
accumulator fold were the right size of fix; the restructure was not.
Second time this file's own design commentary has been re-litigated with
counters and won.

What remains for the validated index is not a Go-shape question. The
whole word loop -- prefix-XOR parity, carries, ride-alongs, 13.5M
instructions on gsoc -- is scalar Go against C++ simdjson's stage 1,
which does quote parity with carry-less multiply inside the vector pass.
The library's own architecture (C kernels, committed assembly) can do the
same: a stage-one kernel is the mechanism that changes this number, and
it changes it for every operation that builds an index.

## Valid/canada +8.2% wall with zero added instructions: the gate red that was layout

The stdlib-semantics batch (save-and-continue, error offsets, Number, field
dominance) tripped bench-check twice on `BenchmarkGateValid/canada`: +9.0%,
then +8.2% against an 8% limit — while touching nothing the Valid path
executes. The first run also showed GateUnmarshal +14.7%, which was real (a
`d.savedErr` load per field in the compiled struct loop; confining the fence
to branches that can nest a save removed it), so the batch had one genuine
regression and one suspect riding along.

Counters on interleaved builds, `perf stat -e instructions:u,cycles:u`,
BenchmarkGateValid/canada ×400, two rounds each:

| build | instructions | cycles |
|---|---|---|
| f315837 (A) | 13.13638 G / 13.13663 G | 1.943 G / 1.932 G |
| batch (B) | 13.13658 G / 13.13626 G | 1.989 G / 1.996 G |

Instructions identical to 0.003% — the Valid path runs the same work. Cycles
+2.8% on the same stream: frontend stalls from where unrelated new code
pushed the number loops, the same mechanism as entry 13, which is why the
noise floor here is 8.3% in the first place. Decision: baseline re-recorded
via bench-agree, no code change. A wall-clock gate red on a path the diff
does not execute is a layout question, and only instructions retired can
answer it.

## Presizing the any-decode maps: the counting walk costs more than the growth

twitter into `any` spends 9.7% in aeshashbody and 17.7% cumulative in
mallocgc, so exact-presizing every `map[string]any` looked like the obvious
counter to sonic v1.15.2's lead on the string-heavy shapes. Measured with a
deliberate overpay -- a counting eachField walk, then MakeMapWithSize --
to bound the ceiling:

    baseline  1197-1243 us   (min 1197)
    presized  1356-1388 us   (min 1356, +12%)

Three interleaved rounds, 300 iterations each. The counting walk re-scans
every key and skips every value, and twitter's objects average a handful of
fields: growth from an empty map is one or two rehashes of a table that
fits in a cache line. Even a free count -- recorded by the index during the
emit pass -- could recover at most the growth share of that 9.7%, well
under the noise floor. The map cost that remains is the cost of building
real maps; the lever, if there is one, is elsewhere in the allocation
pattern, not in sizing.

## Zero-copy string views off an owned input copy: gsoc pays double

sonic's any-decode keeps unescaped strings as views into one copy of the
input (convTstring on the raw buffer, no per-string malloc), so the same
shape was tried here: decodeStr's two no-escape branches return
unsafe.String views into a lazily-made owned copy, escaped strings keep
the slab. The whole suite stayed green; the numbers said no:

    twitter/any  1150 us -> 1140 us      level
    gsoc/any     2449 us -> 3146 us      +28%, B/op 5.99 MB -> 8.26 MB

Three interleaved rounds each. twitter breaks even because its kept
strings are most of the document either way -- one big memmove replaces
many small ones, a wash. gsoc loses because its strings are
escape-heavy: the slab still unescapes 2.2 MB of them, and their raw
spans now ALSO ride the 3.3 MB owned copy. The mechanism only pays when
the unescaped share dominates, which is a property of the corpus, not
the code; sonic wears it because their escaped strings land in pooled
conversion slabs rather than a second buffer, and their real advantage
on this family is the assembled value walker, not the string strategy.
Reverted whole. An adaptive variant -- copy only when an escape scan of
the document says the unescaped share is high -- would spend a pass to
choose between two ~equal outcomes on the shapes that matter.

## The escape-check kernel: O(64) classify loses to O(popcount) iterate

checkEscapes is 18% of gsoc Valid, so it got the stage-one treatment: a
kernel taking stage one's targets words and validating every flagged
escape with mask algebra -- byte-class masks for the word, \uXXXX as four
shifted hex ANDs -- skipping zero words. Correct after the guard-clamp
fix (min(len(b), len(targets)) sheared the document to nw bytes; the
kernel needed UnclampedDst like stage one). Then the numbers:

    gsoc Valid, scalar checkEscapes   453-458 us
    gsoc Valid, kernel               531-546 us   +17%

Three interleaved rounds. The scalar walk is O(popcount): gsoc flags
about six escapes per word, six switch dispatches. The kernel is O(64x3)
per flagged word -- three classification passes over all sixty-four
bytes to answer a question about six of them -- and gsoc flags nearly
every word, so it does the most work exactly where it was supposed to
win. The crossover would need twenty-plus escapes per word, which no
real corpus has. Removed whole, kernel and wiring both; the 18% is the
price of validating escapes at all, and the remaining gsoc gap is the
token walk, same conclusion as the any-decode family.

## Unrolled eight-digit blocks in appendUint: the divide chain was not the cost

Marshalling a decoded document of doubles puts a third of its profile in
appendUint -- seventeen-digit mantissas run the two-digit divide loop
eight deep -- and sonic's own integer path goes SSE2 above 10^8, so an
unrolled fixed-width block emitter with independent divides looked like
the portable equivalent. Measured, three interleaved rounds:

    numbers  337 -> 334 us   mesh  1362 -> 1330   canada  2086 -> 2191

Everything inside the noise band. The compiler already turns the divides
into multiplies and overlaps them; the loop-carried dependency this
removed was not binding. sonic's lead on the flat-float shapes (numbers
1.26x, mesh 1.2x) lives in its whole native dtoa pipeline, not in digit
emission -- the same fused-native family as its any-decode walker, and
the same verdict: a rewrite-scale replacement weighed against three
shapes, while the structure-heavy marshals run 2-3x ahead the other way
(citm 0.29, twitter 0.33 of sonic's time). Reverted; the sweep table is
the deliverable.

## Go 1.25.0 versus 1.26.2: the floor is not the ceiling

The module requires Go 1.25 (the floor set by golang.org/x/sys; see simd
99e65c7), but development runs on 1.26.2. The question was whether the two
toolchains measure the same. They do not -- 1.26.2 wins every row of the
gate, consistently, minima of sixteen (two interleaved passes per toolchain
of eight samples, one session):

    Valid twitter   94.2 us  vs  97.6 us   1.26.2 -3.7%
    Valid citm     285.9 us  vs 291.1 us   -1.8%
    Valid canada   853.9 us  vs 880.8 us   -3.2%
    Parse twitter  200.5 us  vs 202.3 us   -0.9%
    Parse citm     554.3 us  vs 558.4 us   -0.7%
    Parse canada  1068.3 us  vs 1102.7 us  -3.2%
    Unmarshal      342.6 us  vs 346.2 us   -1.1%
    Marshal        148.4 us  vs 152.7 us   -3.0%
    MarshalFloats 3823.1 us  vs 4009.4 us  -4.9%

All ten rows move the same direction, so this is not per-build layout
noise. Suspects, in order: Go 1.26's HashTrieMap (the sync.Map note in
entry "The array-indexed type cache") and the dtoa/float pipeline, which
fits MarshalFloats being the biggest row. Nothing here uses a 1.26
language feature; the directive stays 1.25 for the compatibility floor,
and the numbers in the README and the gate baseline were all recorded on
1.26.2. A bench-gate run on 1.25 will look up to 5% slow by comparison.

## BenchmarkScale's goccy-Valid rows are quadratic in document size

One row of the scale sweep, `BenchmarkScale/*/goccy-Valid`, grows by a
factor of four every time the document doubles: 7 ms at 1 MB, 0.70 s at
8 MB, 2.8 s at 16 MB, 11.0 s at 32 MB, 44.3 s at 64 MB. Extrapolated that
is a 512 MB row at ~56 minutes per iteration, which is what it measured
when it finally ran (55.8 min, minimum of two). goccy's Valid is not a
linear pass on this shape.

**Correction, from a later review: the growth is real and the mechanism named
here was a guess.** `goccy.Valid` DECODES -- json.go:352 builds the whole
document as `interface{}` and throws it away -- so the row is a decode, and
what grows super-linearly is the allocator and the collector over a tree of
that size, not a scan. "Not a linear pass" reads as a statement about goccy's
scanning strategy and it never was one. The same misreading later produced a
"25x faster than goccy at validation" claim on a depth row; see "Depth, and
three wrong conclusions about it in a row" under the entry "The shape nobody
measured: eight fields wanted out of five hundred". Every `goccy.Valid`
call in the harness now goes through `goccyValidIsADecode`
(bench/goccyvalid_test.go), so the call site says which question the row is
answering.

The harness measures the whole sweep in one benchmark, so the old
benchrunner discovery — one global run of the binary at -test.benchtime
1x — paid the 55-minute row just to learn the sub-benchmark names, and a
-count 8 run of the whole suite carried it eight times over. A single
row held the entire measurement hostage, which is not a property of the
row but of the harness, and the harness won't change: it exists to show
the wall where rivals fall off, and this is exactly such a wall.

The runner now discovers per parent benchmark with its own timeout —
`-max-discover-sec`, default 10 — enforced by the runner itself, because
go test's `-test.timeout` is disarmed before benchmarks run and will not
interrupt them (verified: a 44.3 s row ran to completion under
`-test.timeout 2s`). A parent that exceeds the budget is skipped as a
whole with the reason "exceeds -max-discover-sec at 1x"; a completed
parent skips only the rows that measured over the threshold. Rows are
re-includable explicitly with `-include-slow`, at the price of discovery
and measurement taking as long as they take.

## One whole-document UTF-8 pass for the any family: a wash the shapes split

decodeStr scans each decoded string -- plainASCII, then validUTF8 -- and
its own comment says a whole-document pass lost 17% on struct decodes,
where few strings are touched. Decoding into any touches every string,
so the premise inverts: one kernel pass at the any walk's entry, a
utf8OK flag, and the per-string scans collapse to an escape probe.

Measured, min of three interleaved rounds:

    twitter  -3.6%      gsoc  -2.5%      citm  +3.4%

Nothing clears the 8.3% floor. The scans being replaced were 3-8% of
the operation and the whole-document pass costs what it costs: twitter
and gsoc trade near-even, and citm -- thousands of short ASCII seat
names, each a trivially cheap plainASCII hit -- pays the 1.7 MB pass
for scans that were nearly free. Two flags and a branch for
shape-dependent jitter is not a trade; reverted. The any family's
residual remains what the record already says it is: the walk itself,
against an assembled one.

## The tape: entries instead of a re-walk, and the re-walk was never the cost

The decomposed attack on the any-decode residual: a kernel flattening a
validated document into two-u32 entries -- kind, start, length, escape
flag from the stage-one targets -- so the builders iterate a tape
instead of re-deriving skip, string-end and byte class per element.
simdjson C++'s architecture, reached through the shipped grammar-walk
skeleton; the kernel worked on first light, conformance held it against
the reference on every tier, and the whole suite plus thirty seconds of
differential fuzz stayed green with it wired.

    twitter  +5.7%      citm  +4.2%      canada  +12.8%      gsoc  -1.4%

Min of three interleaved rounds, tape versus walk. The tape pays a
grammar-proof pass (the walk proves grammar as it goes; the tape must
know first), an emission pass, and the tape's own memory traffic --
canada is 2.2 million entries, 17 MB written and read back -- to remove
a walk share the profile had already priced at under a tenth. The
builders' real time is map assignment, allocation and float parsing,
which no tape can touch. Removed whole, kernel and wiring.

What this closes: the Go-side walk is NOT where the any family loses to
sonic. What remains untried from their design is the allocation side --
their optdec carves []interface{} values from pooled arenas
(rt.SlicePool) where this package allocates per array. That is the next
and last cheap experiment; after it, the residual is theirs by
architecture or ours by an arena.

## The fused Valid kernel, everywhere, and the number-walls it lost

The fused single-pass kernel -- classification, escapes, quote parity,
control check, escape validation and the grammar walk in one C routine,
masks never leaving registers -- wired as the first thing Valid tries on
every document under the parallel threshold. Min of three interleaved
rounds against the staged pipeline:

    gsoc  -31.9%     update-center  -47.2%     apache  -17.9%
    github  -17.6%   twitter  -13.6%           citm  -0.5%
    numbers  +49.6%  canada  +16.9%            mesh.pretty  +6.0%

Every string- and structure-heavy shape wins big; every number-wall
loses. canada is 94% number bytes, numbers is 100%, mesh 90%: those
documents took the descent walk before, which pays nothing per block,
while the fused pass computes five predicate masks and a parity chain
for blocks whose grammar content is three numbers and their commas. The
kernel is not wrong there, it is simply doing per-block work the descent
never does between one number and the next.

Kept, behind a router instead of everywhere: the two families sit at
46% and 22% number-ish bytes in their first two kilobytes, so one
CountAny over that head at a one-third threshold sends the number-walls
down the old path for tens of nanoseconds. With the router the sweep
reads noise on every former regression and keeps every win, and gsoc --
the last Valid shape sonic held, 1.43x -- measures ahead of it: 291.5µs
versus 309.7µs, min of three, same session.

## The itoa kernel, and the forward-emission rewrite: both unwritten

Two attacks on integer formatting, both measured against the shipped
appendInt (6.2 ns at five digits, 13.6 at nineteen). A C kernel behind
the dispatch pays the ~1.4 ns call boundary against a total the earlier
entry already showed is not divide-bound -- the compiler strength-
reduces /100 identically in both languages -- so its ceiling is a wash
before it starts. The forward-emission rewrite (digit count from bit
length, pairs written in place, no backwards buffer and no copy)
measured 6.20 and 13.2: the copy it removes costs about what the
append's zero-fill adds. Both stay unwritten; the batch slice form
lives in simd as FormatInts, where amortization is real.

## A pointer-receiver MarshalJSON fired where Go says it cannot

**Believed.** `Marshal` reproduces `encoding/json`'s output. The
stdlib test suite runs against this package (`internal/stdlibtest`) and
is green.

**Actually.** Go calls a `MarshalJSON` declared on the **pointer**
receiver only when the value is **addressable**. A map value, an array
element reached through a value, a struct field of a value, and a value
inside an interface are all unaddressable, so the method is unreachable
and stdlib writes the plain representation. This package called it
anyway. Eight of twenty probed shapes disagreed:

    shape                        encoding/json      this package
    plain value                  {"a":1}            "ptr"
    map value                    {"k":{"a":1}}      {"k":"ptr"}
    array element via value      [{"a":1}]          ["ptr"]
    interface holding value      {"a":1}            "ptr"
    struct field of value        {"F":{"a":1}}      {"F":"ptr"}
    nested map in slice          [{"k":{"a":3}}]    [{"k":"ptr"}]
    text marshaler, plain value  {"c":3}            "text"
    text marshaler, map value    {"k":{"c":3}}      {"k":"text"}

Slice elements, pointers, and value-receiver marshalers already agreed,
which is why nothing caught it: those are the shapes anyone writes a
test for.

**Cause.** This encoder works from `unsafe.Pointer`, and `marshal`
copies the top-level value into addressable scratch so the compiled
encoders have something to point at. Taking the address of a copy makes
every value look addressable. Addressability is a property of the
language, not of whether storage happens to have an address.

**How it surfaced.** Writing a dependency test in `simdhttp`, which
asserted `encoding/json` was absent from its graph and failed. `go tool
nm` then showed `encoding/json.Marshal` linked, and reading why led
here (`simdhttp/docs/wrong.md` entry 13).

**Source.** `marshal.go` `compileEncoder`, `encodeViaStdlib`,
`encodeState.addressable`; `encoding/json` `newTypeEncoder`'s
`allowAddr` and `condAddrEncoder`, which is how stdlib decides.

**Consequence.** Addressability is now part of the compile key
(`encKey{type, addr}`), so a type compiles to two encoders and the
position decides which. Slice elements and a pointer's target are
addressable; map values, interface contents, the top level, and
anything below a non-addressable value are not; array elements and
struct fields inherit, and a field behind an embedded pointer is
addressable again. No runtime `CanAddr` on the encode path -- the
distinction is settled at compile time, where it costs nothing.

The `json.Marshal` fallback for an unreachable marshaler is gone with
it: the plain representation is what it produced, and this package can
produce that itself. `encoding/json.Marshal` and `Unmarshal` are no
longer linked into a binary that uses this package -- 205 stdlib-json
symbols down to 75, and a probe binary 191,704 bytes smaller. The 75
that remain are the alias types (`RawMessage`, `Marshaler`, the error
types), which have to stay: a caller's structs name them, and a defined
type would not be the same type.

## A uintptr read as a uint64, and the lane that could not exist to catch it

`encodeUintFn` switched on the field's kind and handled `Uint`, `Uint8`,
`Uint16` and `Uint32` explicitly. `Uintptr` fell through to the default:

    return func(e *encodeState, p unsafe.Pointer, rv reflect.Value) error {
        e.buf = appendUint(e.buf, *(*uint64)(p))
        return nil
    }

A `uintptr` is the WORD size. On a 64-bit build that read is accidentally
correct. On a 32-bit one it reads **four bytes past the end of the field** and
emits whatever follows it in the struct as the high half of the number. Not a
truncation, not a wrong sign — an out-of-bounds read whose output changes run to
run.

Measured, with the fix reverted, on `GOARCH=386`:

| Field | Value | Encoded as |
|---|---|---|
| `P uintptr` followed by `Next uint32 = 0xDEADBEEF` | `0` | `16045690981097406464` (`0xDEADBEEF00000000`) |
| the stdlib-derived `StringTag.UintptrStr` | `44` | `599487055524790316` |

**Why it survived.** The package could not be compiled for a 32-bit target at
all. `compileStructEncoder` wrote

    if !f.simple || f.offset > math.MaxUint32 || len(f.keyComma) > math.MaxUint32 {

and `len()` is an `int`, so the untyped constant 4294967295 overflowed a 32-bit
int and `GOARCH=386 go build ./...` failed before any test could run. The lane
that would have caught the encoder bug did not exist — and, because this module
is a dependency of others, neither could theirs: simdlogs listed `386` in its
own cross-build matrix, so it was asserting a platform through a job that could
never pass.

Fixed by widening the guards through `uint64` (which says what is meant on both
word sizes: does this value fit the `uint32` it is about to be stored in), by
replacing `1 << 62` test sentinels with `math.MaxInt`, and by reading a
`uintptr` as a `uintptr`. `TestUintptrIsEncodedAtItsOwnWidth` pins it and runs
everywhere; on 64-bit it passes either way, which is the point — it is there so
the 32-bit lane has something to fail on. CI now builds *and runs* linux/386
natively.

**The shape.** A target you cannot build for is a target whose bugs you cannot
see, and "we do not support 32-bit" was never a decision anybody took — it was
a compile error nobody had hit, because nobody had tried. Two of the four
repositories that depend on this one claimed the platform in CI regardless.

## The excess array element that encoding/json never looks at

`FuzzUnmarshalAgainstStdlib` failed on a seed the fuzz cache had kept:

	{"Arr":[0,0,0,""]}   into  struct { Arr [3]int }
	  simdjson  json: cannot unmarshal string into Go struct field wide.arr of type int
	  stdlib    <nil>

Both produce `[0 0 0]`. Only the error differs, and ours is the wrong one:
encoding/json passes an INVALID `reflect.Value` for elements past the Go
array's length, which its decoder reads as "check the syntax, assign nothing"
(decode.go, the array case). The excess is never type-checked, so a string in
the fourth slot of a `[3]int` is not an error.

The general `compileArray` path had this right -- `validateValue` when the
decode is the document's only walk, `skipValue` otherwise. `compileLeafArray`,
the scalar fast path that `[3]int` actually takes, called the element decoder
into a scratch slot under a mutex. Its own doc comment said "Semantics are
compileArray's exactly -- excess parsed into a scratch slot and discarded", and
compileArray does not do that; the sentence describes the bug and calls it
agreement.

The fix is the two lines from the general path, and it deletes the scratch slot
and its `sync.Mutex` with them -- a lock on a decode path, reachable only by a
document that overflows a fixed array, now reachable by nothing.

**The seed lived in the fuzz CACHE, not in `testdata/fuzz/`.** So `go test
./...` was green, `make verify` was green, and only an explicit `-fuzz` run saw
it -- the run people do least often, and the one a release is gated on. It is
committed to `testdata/` now, which makes it part of every ordinary test run.
Second time today a real defect was found sitting in a fuzz cache; the other
was a gate red on a NON-defect, which is the same failure of the same
mechanism from the other side.

One mutation stayed green and is worth writing down rather than fixing:
replacing `validateValue` with `skipValue` in the strict branch changes
nothing any test can see, because the index pass has already validated the
document by the time the decoder runs. Malformed excess -- `[0,0,0,tru]`,
`[0,0,0,01]`, `[0,0,0,"a`, `[0,0,0,]` -- is caught identically to stdlib either
way. The branch exists for the configuration where the decode is the only walk,
and nothing in the suite exercises that configuration through this path.

## The shape nobody measured: eight fields wanted out of five hundred

The corpus sweep decodes twelve documents to `any` and validates them, and
both of those want every byte. Real callers do the opposite -- an API returns
eighty fields and the struct declares eight -- so a large part of the cost is
the SKIP.

**Six existing rows already reach that path.** An earlier version of this entry
said none did, which a reviewer refuted in the cheapest possible way: a `panic`
in decoder.go's `case !found:` fires from `BenchmarkUnmarshalCitmStruct`
(10,329 keys skipped per decode), `BenchmarkUnmarshalStruct` and
`BenchmarkUnmarshalScanned` on twitter (~3,978), `BenchmarkSMLUnmarshal` at
medium and large, `BenchmarkParallelTwitterStruct`, and the
`unmarshal-twitter-ours` row. What none of them do is VARY it: one document,
one destination, so the skip is a fixed fraction of a fixed row. (The corpus
sweep proper genuinely cannot reach it -- `any` wants every field.)

So the new thing is a CONTROLLED sweep, not a first measurement.
`BenchmarkSelectivity` holds the destination at eight fields and widens the
document under it, and the skipped values cycle through escaped string, number,
array and nested object so a skipper that special-cases flat scalars cannot
look good.

Three runs: two here (load 1.85 and 2.25) and one by a reviewer (load 1.01),
each the minimum of three at 300 ms. Reporting the intersection, because
single-run ratios in this table are not reproducible:

	width   ours    sonic   goccy   stdlib   ours/goccy across 3 runs
	8        317      332     155      944      1.67x - 2.18x   UNSTABLE
	32      1051     1527     541     3672      1.72x - 1.94x
	128     3668     6566    2038    14148      1.80x - 1.83x
	512    13816    27814    7985    58251      1.66x - 1.73x

(The ns/op column is the middle run.) goccy is ahead at every width in every
run. We pass sonic from width 32 on; at width 8 the two swap places between
runs and are within noise of each other. Against stdlib the range is 2.66x at width 8 to 4.25x at width 512 across all
four runs -- an earlier version of this entry said "4x everywhere", which its
own table already contradicted. Those two endpoints come from the run spread,
NOT from the ns/op column printed above, which is the middle run and gives
2.98x and 4.22x; a range quoted next to a table it cannot be derived from is
the next reader's wasted afternoon.

**The width-8 row is not reproducible and is not a result.** ours/goccy came
out 2.18x, 1.67x and 2.05x on three runs of the same code; the documents are
96 bytes and the row is measuring per-call overhead against a layout-noise
floor of 8.3%. **Only width 128 reproduces tightly** -- a fourth run put w512's
spread at 10.8%, above the layout floor, so it is quotable as a direction and
not as a figure, and w32 straddles the range given. An earlier version of this
paragraph said "width 128 and 512", which overstated the second. goccy is ahead at
every width.

**The cause is not the structural index.** That was the guess, and the profile
says otherwise: `buildIndexWhole` plus both AVX-512 kernels plus `checkEscapes`
come to ~18% of the w512 decode. `validateValue` is 46% and the struct loop
that calls it 71%. The index is not the tax; validating what we skip is.

Timing the same walk with the skip switched between validating and jumping,
which is `strictSkip` and nothing else:

	width   strict   jumping   (strict-jumping)/jumping   /strict
	8          332       329        ~0  (nothing skipped)      ~0
	32        1069       861            24%                     19%
	128       3777      2704            40%                     28%
	512      14106      9292            52%                     34%

**Two denominators, and this entry originally quoted only the first while the
older entry below quotes only the second.** As a share of the decode the
validation is 34% at width 512, not 52%; 52% is what it adds to a decode that
does not do it. Both columns are here because one number with no denominator is
how the roadmap came to say "52% of that decode", which is false of either
reading. At 9292 against goccy's 8372 the remaining gap is 11%.

**THAT 11% AND THE "3.8% BEHIND" FURTHER DOWN THIS FILE ARE THE SAME QUANTITY,
MEASURED TWICE, AND THEY DISAGREE BY A FACTOR OF THREE.** Both were stated as
the result and neither was retracted, so the file has carried two answers to
one question:

	here          14106 / 9292 against goccy 8372   ->  11%
	further down  13694 / 9041 against goccy 8707   ->   3.8%

The later run is the one the roadmap uses. The difference is goccy's own
number moving 8372 -> 8707, 4%, which is inside this repo's noise floor for a
cross-library comparison on a machine that was not verified quiet -- so the
gap is somewhere in 4-11% and neither figure is a measurement anybody should
quote as if it were tight. Re-taking it on a quiet machine, interleaved, is
owed; until then the two runs are recorded as what they are, a pair that does
not agree.

**THIS WAS ALREADY MEASURED, and the obvious fix was already killed.** The
entry "Validating the document once instead of per skipped field", further up
this file, measured the same quantity on twitter-into-a-struct -- 355,662 ns
with the descent against 265,262 without, 25.4% by the /strict reading -- and
then measured the replacement:

	descent per skipped field    355,662 ns
	validTokens once, then skip  396,971      11.6% SLOWER

with the reason: the mask walk costs ~132 us over the whole document while the
descent costs ~90 us over the ~70% of it the struct skips, and per byte the two
are within 2% of each other. It also already states the mechanism this entry
presents as new -- "the index proves brackets balanced and strings terminated,
but not that numbers are well-formed or that colons and commas are where the
grammar wants them".

Neither this entry nor the roadmap candidate cited it. The candidate is not
identical -- it proposes fusing the check into the AVX-512 index pass rather
than a second scalar walk -- but "validate once up front, then jump brackets"
is the shape that was measured and lost, and a variant of a killed idea has to
be argued against the killing measurement, not proposed as if it were new. The
entry was also missing from roadmap.md's "Closed by measurement" table, which
is how it stayed lost.

**The obvious fix does not work, and the reason is the interesting part.** If
the index already proves the document well-formed, the skip could jump a
container by its bracket pair and cost nothing. The entry above says exactly
that -- "the index pass has already validated the document by the time the
decoder runs" -- and that sentence is wrong. Malformed documents, each with its
only fault inside a field the struct does not name, run through both skips.

**THE COUNTS BELOW WERE MEASURED WHEN THE TABLE HELD FIFTEEN CASES AND ARE
SUPERSEDED.** The table grew to nineteen and this paragraph was not updated, so
it said "fifteen documents", "the other twelve", "exactly the three" and "this
test is the only thing that catches it" for as long as none of those was true.
Re-measured on the tree:

	                                  when written    measured now
	cases in the table                15              19
	the index MISSES                  3               6
	the index catches                 12              13
	tests that catch the mutation     1               2

The six the index misses:

	{"junk":[1,2,]}             trailing comma
	{"junk":{"a":{"b":[1,2,]}}} the same, deeper
	{"junk":{"a":{"b":[00]}}}   bad number, depth 3
	{"junk":[1,,2]}             double comma
	{"junk":{"a":1,}}           object trailing comma
	{"junk":{"a" 1}}            missing colon

Commas are not indexed at all (structural.go, structSet, deliberately) and no
number's syntax is checked at index time. **The observation in the entry above
was about the test suite and was true. The mechanism it gave for the
observation is not.** A jumping skip accepts all six, so it is not available at
this price.

`TestAMalformedValueInAnUnwantedFieldIsStillRejected` is those nineteen cases,
checked against encoding/json rather than against a remembered verdict.
Mutating the branch to jump turns exactly six of them red -- and TWO tests
catch it, not one: `TestAMalformedExcessArrayElementIsStillRejected` fails four
subtests under the same mutation. The "only thing that catches it" claim was
true of a smaller suite and stopped being true when that test was added.

(Correction, 2026-08-22, from the round recorded in "A gate that skipped three
of five charted families": TWO is now THREE.
`TestTheSkipTableIsTheSizeAndShapeItIsDocumentedToBe` was added after this
paragraph was written, and its last loop asserts that every case in the table
is rejected by this package and by encoding/json alike -- so the same mutation
turns it red too. Re-measured under the mutation applied to all three
`strictSkip` branches: six subtests of
`TestAMalformedValueInAnUnwantedFieldIsStillRejected`, four of
`TestAMalformedExcessArrayElementIsStillRejected`, and
`TestTheSkipTableIsTheSizeAndShapeItIsDocumentedToBe` as a whole. The count in
the superseded table above -- "tests that catch the mutation 1 -> 2" -- is
1 -> 2 -> 3.)

**It did not close the gap the entry above named, and the entry above was
wrong about its own branch.** That entry's last sentence is about
`compileLeafArray`'s excess-array-element skip; this test goes through
`compileStruct`. So a second test was needed and now exists,
`TestAMalformedExcessArrayElementIsStillRejected`, over both array paths
(`[3]int` takes the scalar fast path, `[3]struct` the general one).

Writing it refuted the older entry's conclusion. It reported the
validateValue-to-skipValue mutation as staying green and reasoned that the
index had already validated everything; its four probes were `[0,0,0,tru]`,
`[0,0,0,01]`, `[0,0,0,"a` and `[0,0,0,]`, and **every one of them puts the
fault at the TOP level of the excess element**, which is exactly where the
index does look. One container deeper:

	[0,0,0,[1,2,]]            jumping ACCEPTS, stdlib rejects
	[0,0,0,[00]]              jumping ACCEPTS
	[0,0,0,{"a":[1,2,]}]      jumping ACCEPTS
	[0,0,0,{"a":{"b":[00]}}]  jumping ACCEPTS

Mutating both array branches turns exactly those four red and leaves the three
top-level ones green. The branch was never dead; the probes were all the same
depth. A mutation that survives is evidence about the probes as much as about
the code.

**goccy's lead is substantially bought, and by more than this entry first
said.** It was written up as accepting one of four probes and catching the rest
-- "not skipping blind". Run against all fifteen malformed-skip cases, goccy
accepts NINE, including every one of the three the index cannot catch:

	case                            ours  sonic  goccy   stdlib
	bad number 01                   rej   rej    ACCEPT  rej
	trailing comma                  rej   rej    ACCEPT  rej
	deep trailing comma             rej   rej    ACCEPT  rej
	deep bad number [00]            rej   rej    ACCEPT  rej
	lone minus, 1e, 1..2, \q,       rej   rej    ACCEPT  rej
	  raw control byte
	bad nested, unterminated str,   rej   rej    rej     rej
	  missing comma, tru, +1, NaN

It rejects only the six where the token itself cannot be lexed -- and one of
those six, the missing comma after a value, is not a lexing failure at all.

Two more things the `Unmarshal` column hides. goccy's `Valid` accepts THREE of
the fifteen -- `01`, the raw control byte, and the deep `[00]`. And sonic's
`Valid` accepts two that its own `Unmarshal` rejects, the bad escape `\q` and
the raw control byte, both of which `encoding/json.Valid` refuses. Neither
library's `Valid` is its `Unmarshal`, which is the same lesson as goccy's
`Valid` being a decode: the name is not the contract. So the 1.66-1.73x is a comparison
against a library doing materially less work on exactly the axis being swept,
and the table bounds what a correct skip could cost, not what one does.

**What would actually close it** is moving number and literal syntax checking
into the index pass, in bulk, over the whole document at once, after which the
skip can jump brackets and stay correct. That is a kernel, which is what this
library is for, and it is a roadmap candidate rather than a change -- the
ceiling is `jumping + whatever the bulk pass costs`, and nothing here has
measured the second term.

**Depth, and three wrong conclusions about it in a row.**

Decoded to `any`, depth 256 allocates 89,072 B in 519 allocations for a
1,543-byte document: all four libraries converge on the allocator, ours and
stdlib land within 3% of each other, and ours/sonic is a flat ~1.4x that is
just the known decode-to-`any` gap. Written up as "not a finding" -- which was
right about the row and wrong about the axis, because the row was measuring
`map[string]any` construction per level.

`BenchmarkDepthValid` was added to take the allocator out:

	depth   ours    sonic   goccy    stdlib
	4       120.5    52.0     847.4    86.1
	16      206.9   143.7    2468     243.9
	64      412.7   498.6    9327     877.0
	256    1509    1858     38082    3401

ns/op, 0 B/op and 0 allocs/op for everything except goccy, at 1,036
allocations. That was written up as "25x faster than goccy ... the structural
index being flat while a recursive descent pays per level".

**`goccy.Valid` DECODES.** json.go:352, verbatim:

	func Valid(data []byte) bool {
		var v interface{}
		decoder := NewDecoder(bytes.NewReader(data))
		err := decoder.Decode(&v)

So that column is a decode against three validations, and the 1,036
allocations -- reported in the entry without being explained -- were the
explanation sitting in the table. `BenchmarkDepth/d256/goccy` and
`BenchmarkDepthValid/d256/goccy` measure 39,906 and 40,088 ns: the same
number. The 25x is not a result. sonic's `Valid` is `encoder.Valid` and
stdlib's is a scanner, so what survives is "we pass sonic from depth 64" and
"2.25x faster than stdlib" (3401/1509, from the table above; an earlier
version said 2.24x, a figure the printed table cannot produce).
`BenchmarkShapeValid`'s goccy rows have the same
problem, and so does the older entry claiming "goccy's Valid is not a linear
pass" -- it never had the mechanism it asserts.

**And the axis inverts on a different alphabet.** The same depths built from
ARRAYS, `[[[...1...]]]`:

	depth   ours    sonic   goccy    stdlib   stdlib/ours
	4       117.1    30.3     600.6     40.8      0.35x
	64      778.0   260.6    7206      433.1      0.56x
	256    3251     910.3   29733     1644        0.51x

2x SLOWER than stdlib, 3.6x slower than sonic, and two allocations where the
object form has none. The cause is a shipped router: `numberDense`
(valid.go:65-71) counts `"0123456789.+-eE,[]"`, so a document made only of
brackets scores 100% number-ish and is routed away from the fused `JSONValid`
kernel into the staged pipeline. Per byte: 0.98 ns on the object fixture (1509/1543), 6.34
ns on the array one.

**So `depthDoc` is the shape that flatters us most** -- one member per level,
~6 bytes per level, no numbers, no commas, no siblings, and on the favourable
side of our own router. Three conclusions, each corrected by the next: the row
measured the allocator; the replacement row measured a competitor's decode;
and the axis it was measuring turns out to depend on the alphabet rather than
the nesting. The rows stay, with this paragraph attached, because a fixture
whose result depends on something other than its stated axis is worth keeping
visible.

**The transferable rule.** Before comparing against a competitor's function,
read what the function does. `Valid` is a name, not a contract, and three of
these four libraries agree on it.

## The router that reads a bracket as a number

`Valid` routes away from the fused kernel when a document looks number-dense,
because the kernel loses number-walls by 17-50% (the entry above it). The
predicate:

	3*simd.CountAny(s, "0123456789.+-eE,[]") > len(s)

`,`, `[` and `]` are in that set. They are there for a reason -- canada and mesh
are arrays of numbers, and their commas and brackets are most of what sits
between the digits -- but the consequence is that a document made ONLY of
brackets scores 100% number-ish and takes the slow route.

Found by a reviewer building a depth fixture out of arrays instead of objects.
Same nesting, same depths, minimum of five at 300 ms:

	depth   ours    sonic   goccy    stdlib   stdlib/ours
	4       117.1    30.3     600.6     40.8      0.35x
	64      778.0   260.6    7206      433.1      0.56x
	256    3251     910.3   29733     1644        0.51x

2x slower than stdlib and 3.6x slower than sonic, with two allocations where
the object-nested form has none. Per byte: 0.98 ns on `{"n":{"n":...}}` (1509/1543), 6.34
ns on `[[[...]]]`. `numberDense` is false for every object fixture and true for
every array fixture, at every depth.

**Not fixed here, because the obvious fix is a guess.** Dropping `,[]` from the
set would route the array fixture into the kernel -- and canada is 94% number
bytes largely BY those characters, so it may stop being classified number-dense
too, straight into the 17-50% loss the router exists to avoid. That is a
measurement on the twelve-corpus sweep, on a quiet machine, not an edit.

**What it says about the depth rows.** `depthDoc` -- one member per level, ~6
bytes per level, no numbers, no commas, no siblings -- is on the favourable
side of our own router, and the array form is on the unfavourable one. A
fixture chosen without knowing the router in the path is a fixture whose result
is about the router.

## The 1.66x behind goccy that was goccy not doing the work

The selectivity sweep priced this package at 1.66-1.83x behind goccy on a
document where a struct names eight fields out of five hundred, and the
roadmap carried that as a performance gap to close. It is not one.

Twelve documents -- ten malformed, plus two that every library accepts,
there to show the agreement is not vacuous -- the fault, where there is one,
inside a field the destination struct does not name, run through four
libraries:

	bad number 01           ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	bare minus              ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	trailing dot 1.         ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	bad literal tru         ours REJECT  sonic REJECT  goccy REJECT  stdlib REJECT
	raw tab in a string     ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	bad escape \q           ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	missing colon {"a" 1}   ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	double comma [1,,2]     ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	trailing comma {"a":1,} ours REJECT  sonic REJECT  goccy accept  stdlib REJECT
	lone surrogate          ours accept  sonic accept  goccy accept  stdlib accept
	bad UTF-8 in a skip     ours accept  sonic accept  goccy accept  stdlib accept
	nested bad num [1,2,00] ours REJECT  sonic REJECT  goccy accept  stdlib REJECT

This package agrees with encoding/json on all twelve -- the two accepts are
accepts in stdlib too. goccy agrees on three: the two accepts, and the
misspelled literal. On the ten encoding/json rejects it agrees on one. It
does not validate what it steps over, which is what its number in the table
is measuring.

THE CEILING, measured rather than argued. The three strictSkip branches in
decoder.go were mutated from validateValue to skipValue -- unsound.

**"Precisely the change that makes those NINE documents pass" was wrong.** Nine
is the goccy-accepts count from the table above, reused for a different
quantity. The mutation makes THIS package start accepting the documents that only
the validating skip rejects, which on the table above is four -- missing
colon, double comma, trailing comma, nested bad number -- and the rest are
top-level faults the index catches whatever the skip does. Re-measured on the
runnable fixture, `TestAMalformedValueInAnUnwantedFieldIsStillRejected` turns
exactly SIX of its nineteen cases red under it.

**The twelve-document table above HAD no fixture, and now does.** It was built
by hand for the comparison and not kept, which is why the "nine" survived --
nothing could contradict it. It is `bench/crosslib_test.go` now, and it
reproduces the table above exactly.

What it ASSERTS is the half that is ours: this package agrees with
encoding/json on all twelve, in both directions. The other libraries' columns
are RECORDED and printed rather than asserted, because pinning goccy's or
sonic's verdicts would make the test a dependency version pin. It does assert
that the four disagree SOMEWHERE, so a run in which they all agree -- a
dependency changed, or an escape in the fixture was mangled -- fails loudly
instead of printing a worthless table.

Interleaved A/B in one session, minimum of three, w512, 20000x:

	shipped                    13694 ns/op
	skip-validation removed     9041 ns/op   -34.0%
	goccy                       8707 ns/op

Every mutant run beat every control run; the spread is four times the 8.3%
floor. So on equal semantics this package is 3.8% behind goccy, and among
libraries that honour encoding/json's contract it is the fastest on this
shape by a factor of two:

	ours    13694      sonic  28793 (2.10x)      stdlib  58677 (4.28x)

WHAT THIS CLOSES, and it closes it in the other direction: there is no
1.66x to recover. The 34% is the price of the contract, and the two ways of
buying it more cheaply are now both measured dead.

The first was the one this file's fused-Valid entry made look promising --
validate the whole document once with the kernel, set navigating, and let
every skip be an O(1) matchBracket over the ix.match table that is already
built. One number kills it: Valid on this document costs 9582 ns and the
O(1) skip saves 4653. Validate-then-jump is 18623 against the shipped
13694. Validating only the skipped RANGES is the same 9582, because 504 of
the 512 fields are skipped. The interleaved descent validates for 4653 what
the standalone validator needs 9582 to do -- it is fused into a walk that is
happening anyway, and the staged version is not.

The second was the tape, already recorded above and removed whole.

WHAT REMAINS UNTRIED is smaller than it first looked. The obvious shape --
grammar-check a skipped range over its INDEX ENTRIES rather than its bytes,
O(structural characters) instead of O(bytes) -- has nothing to walk:
`structSet` is `"{}[]"` (structural.go:73), so the index holds brackets and
nothing else. The four faults an O(1) jump misses are a missing colon, a
doubled comma, a trailing comma and a bad number, and three of them are
questions about characters the index deliberately does not record. Indexing
commas and colons is a change with its own cost and its own entry in this
file, not a free walk over data already present.

That paragraph was first written here claiming the colon and comma entries
existed. `grep structSet` disproved it in under a minute. The candidate that
survives is therefore only: index the commas and colons, pay that, and see
whether the 34% ceiling still has anything left under it -- which is the
proposal the roadmap's candidate 7 already carries, unchanged and no more
attractive than before.

THE MISTAKE, recorded because it nearly became the finding. The first run of
the twelve-document table reported `ours=accept` on four of them and looked
like a conformance defect worth stopping everything for. That test was built
inside the scratchpad bench directory, whose `replace => ..` resolves to the
MUTANT tree -- it was reading the mutation's semantics, which is exactly what
the mutation is for. A bench module with a relative replace follows the
directory it is built in, not the repository it was copied from.

## The records were wrong about the measurements they were built on

A review of this file and `docs/roadmap.md` found ten defects. The measured
core -- goccy's `Valid` being a decode, the twelve-document conformance table,
the `numberDense` router, the depth corrections -- all reproduced exactly. What
failed was the record around them.

**A tree handed over as green was red.** `decoder.go` carried the unsound
mutation: all three `strictSkip` branches reverted from `validateValue` to
`skipValue`, ten subtests failing. An agent had been killed mid-run and left it
applied. Restored to HEAD; `decoder.go` is byte-identical to it now. The lesson
is procedural and cost an hour: a tree is not green because the last thing you
remember doing was green.

**One entry carried seven statements the tree refutes**, all of them because
the fixture grew from fifteen cases to nineteen and the prose did not follow.
Re-measured:

	                                  when written    measured now
	cases in the table                15              19
	the index MISSES                  3               6
	the index catches                 12              13
	tests that catch the mutation     1               2

The counts are marked superseded in place with that table rather than silently
rewritten -- the original measurement was true of the suite it was taken on.

**"Those nine documents" was four.** Nine is the goccy-accepts count from a
different table, reused for a different quantity. And the twelve-document table
it came from HAS NO FIXTURE IN THE TREE and cannot be re-run: it was built by
hand for the comparison and not kept, which is exactly why the wrong number
survived. A cross-library table worth citing is worth committing.

**Two answers to one question, a factor of three apart, both stated as the
result.** `14106/9292 against goccy 8372 -> 11%` and `13694/9041 against goccy
8707 -> 3.8%`. The difference is goccy's own figure moving 4%, inside the noise
floor on a machine that was not verified quiet. Both runs are now shown side by
side with that explanation; neither is a number to quote as tight.

**A closed candidate was sitting in the open list.** Roadmap candidate 7 was
headed "a REOPENING", and its own body concludes the new evidence is "about the
SIZE OF THE PRIZE, not the cost of the fix" -- which is what killed it the
first time -- and its closing prose says "That CLOSES candidate 7 rather than
reopening it". It is marked CLOSED at the head now, because a closed idea in
the open list is how it gets built a third time.

**"This table's job is to be COMPLETE" was aspirational, by about threefold.**
68 `##` entries, ~45 recording a killed idea, 22 rows. The claim is kept in the
imperative with the count beside it, so the next reader sees the debt instead
of a promise.

**Three renames deleted bars from a published figure.** Renaming three
benchmarks to `goccy-Valid-is-a-decode` -- an accurate name -- made
`tools/benchchart` split at the last `-`, yielding op `decode` and library
`goccy-Valid-is-a`, neither known, so the rows classified as other/other and
were drawn on nothing. `BenchmarkSmall/*/goccy-Valid` vanished from
`validate-throughput.svg`, which README embeds. The old mapper test asserted a
name the harness does not produce, so it stayed green throughout.

Fixing it uncovered a second one: `BenchmarkTextOps/tweet/Valid/ours` puts the
operation in a PATH SEGMENT rather than the suffix, so the whole `/Valid/`
table had been classified by its parent prefix. Both are gated by
`TestEveryHarnessBenchmarkNameClassifies`, built from the names `bench/`
actually calls `b.Run` with.

**And the claim "every `goccy.Valid` call now goes through the wrapper" was
true of two of five.** Two files renamed the subtest and kept calling
`gojson.Valid`; `bench/text_test.go`'s four-library Valid table was missed
entirely. All five route through it now.

**Three tests asserted nothing.** `bench/goccyvalid_test.go` was a comment and
a one-line wrapper, so a go-json release making `Valid` a real linear scan
would have turned every word of it false with nothing red -- it now measures
allocations, which discriminates a decode from a scan without needing a quiet
machine. `skipCases` had no count and no partition guard, so thirteen of
nineteen could be deleted silently and the six the index misses were written
down nowhere. `BenchmarkSelectivity`'s cross-library correctness check sat
inside the benchmark body and ran only under `-bench`.

| mutation | verdict |
|---|---|
| the wrapper becomes a real validator | killed |
| a case is deleted from `skipCases` | killed |
| one of the six index-blind cases is renamed | killed |
| the `-is-a-decode` strip is removed from the mapper | killed |
| an op in a path segment is not recognised | killed |

(Correction, same day, from the close round that followed:
`TestEveryHarnessBenchmarkNameClassifies` as described here asserted names the
harness does not build, and the path-segment rule this table's last row gates
put the op in the corpus slot. The mapper and its gates were rebuilt; the
next entry is the record.)

## The close round: a gate of fabricated names, an op in the corpus slot, and counts against the wrong denominator

An independent defect-hunt over the same uncommitted tree, one day later. The
measured core reproduced once more -- every probe below was applied as a
compiling mutation, turned something red, and was then restored:
the jumping-skip mutation reddens exactly the six named skip cases and
exactly the four nested excess-element cases; the wrapper-becomes-a-validator,
case-deletion, index-blind-rename, degraded-crossCase (`[1,2,00]` to
`[1,2,0]`) and all three docs-count mutations each fail their gate.
goccy@v0.10.6 json.go:352 is the quoted decode; structural.go:73 and :502,
valid.go:65-71 and decoder.go's three `strictSkip` branches are as cited; the
roadmap's derived block matched the files. What failed was, once again, the
record and the gates around the measurements.

**The gate against fabricated names was itself made of fabricated names.**
`TestEveryHarnessBenchmarkNameClassifies` announced "THE NAMES BELOW ARE THE
ONES `bench/` BUILDS, harvested from the `b.Run` calls" over a table holding
`BenchmarkSmall/d256/ours`, `BenchmarkSmall/d256/goccy-Valid-is-a-decode`,
`BenchmarkScale/w512/fastjson`, `BenchmarkScale/w512/goccy-Valid-is-a-decode`
and `BenchmarkTextOps/tweet/...` -- BenchmarkSmall's names are
tiny-64B..list-20KB and it has no bare `ours` row, BenchmarkScale's are
1MB..512MB and it has no fastjson row, and the corpus is `twitter`. The same
defect the test existed to prevent, in the test, under a comment claiming the
opposite; and the older `TestClassify` still asserted
`BenchmarkCorpus/canada/goccy-Valid`, the very name this file's previous
entry calls "a name the harness does not produce". Every name in both tables
now comes from the `b.Run` calls, the corpus is asserted alongside family and
library (the first version checked only those two, so an op leaking into the
corpus slot passed it), and `TestCommittedSnapshotClassifiesCleanly`
classifies every name in the committed `docs/bench/compare-*.json` snapshots
-- 676 names from a real run, which nobody can fabricate.

**The path-segment fix put the op in the corpus slot and collapsed 48 rows
into 4 cells.** `classify` reads the corpus as `segs[len-2]`; for
`BenchmarkTextOps/<shape>/Valid/<lib>` that segment is "Valid", so on the
committed snapshot all twelve shapes' rows shared one corpus key per library,
each cell overwriting the one before. The family meanwhile became "validate",
where `{validate, <shape>, <lib>}` would collide with the
`BenchmarkShapeValid` cells the published validate figures are drawn from --
and the two tables run sonic under different configurations (`sonic.Valid`
against `ConfigStd.Valid`), so the collision is also a config mismatch. Fixed
by removing the segment scan: TextOps rows classify as family "text" (with
Compact and Indent now known ops), drawn nowhere, which is the published
figures' status quo; the corpus rule skips a known-op segment; and the
TextOps goccy row is `goccy-is-a-decode`, because with the op already in the
path a `-Valid` suffix routed that one row to validate while its three
neighbours stayed in text.

**Two new benchmarks were classified into the wrong family, one colliding
with its own sibling.** `BenchmarkDepthValid/<d>/<lib>` -- Valid calls --
matched the `BenchmarkDepth` prefix and inherited its family and its d4..d256
corpus keys, so on the next snapshot one of the two would silently overwrite
the other, later-in-file winning. `BenchmarkSelectivity` (decode into a
struct) and `BenchmarkDepth` (decode to `any`) were both "parse".
Now DepthValid -> validate (its prefix ordered before Depth's, since
HasPrefix takes the first match), Selectivity and Depth -> unmarshal
(`BenchmarkShapeDecodeMap` is the decode-to-any precedent).

**Counts in the twelve-document story were taken against the wrong
denominator, three ways.** Ten of the twelve documents are malformed; two are
valid-to-stdlib controls that every library accepts, there to show the
agreement is not vacuous -- the fixture's own comment says so. "Twelve
malformed documents" (entry and roadmap), "goccy agrees on one" (three of
twelve; one of the ten rejects), and "goccy accepts 11 of 12 malformed
skipped values" (9 of the 10 malformed; the other two accepts are correct)
each counted the controls as malformed. "The FOUR documents whose fault sits
inside a skipped field" named the wrong property: all ten faults sit inside
the skipped field, and the four are the ones only the validating skip
rejects. And roadmap candidate 7 still said "two of the three cases the
index misses are trailing commas" -- the count from the fifteen-case fixture;
on the measured six it is four comma faults, three of them trailing commas.
All corrected in place in the uncommitted text; this entry is the record that
they were written.

**Two prose figures could not be derived from the tables beside them.**
"2.24x faster than stdlib at depth 256" against a table giving 3401/1509 =
2.25x, and "0.97 ns per byte" against 1509/1543 = 0.98 -- the same shape as
this file's own "a range quoted next to a table it cannot be derived from",
one entry earlier. Both now state the table's arithmetic.

**Where the new gates run.** `bench/` and `tools/` are separate modules, so
`go test ./...` from the root reaches neither: the cross-library conformance
fixture ran only under a target no gate list named (`bench-vs-test`), and the
chart mapper's tests under no make target at all. `make test-nested` now runs
both modules' tests and `make verify` includes it. The `vet-vs` go-directive
blocker that would have stopped it is gone -- `bench/go.mod` was tidied for
go 1.26.5 in 58c9062 -- and docs/verification.md, CLAUDE.md and AGENTS.md all
said "currently blocked" nine days after it cleared; all three now state the
current state and keep the blocked period as a dated record.

**Found, recorded, and left alone.** The chart pipeline's unmarshal and
marshal families carry pre-existing cell collisions on the committed
snapshots: `BenchmarkUnmarshalAny`, `BenchmarkShapeDecodeMap` and the
`*Struct` rows all write `{unmarshal, citm|twitter|canada, <lib>}`;
`BenchmarkMarshalDecoded`'s sorted/unsorted segments become corpora;
`BenchmarkMarshalStruct`'s variant suffixes (`ours`, `ours-Fast`,
`ours-MarshalTo`, `ours-opts=validate`) all collapse into `{marshal, "",
this}`. The committed figures were rendered through those collisions, the
later snapshot row silently winning. `TestCommittedSnapshotClassifiesCleanly`
asserts parse and validate collision-free -- the two families this round
touched, both clean on the committed data -- and leaves the rest recorded
here, not blessed: fixing them changes what the published unmarshal and
marshal figures mean, and is its own task with its own re-render.

(Correction, 2026-08-22, from the round recorded in the entry below: this
enumeration names two charted families and there are THREE. `streaming` also
carries eight colliding cells on both committed snapshots, and they are drawn.
They are named in that entry. An enumeration written to prove coverage, one
family short, is the same defect this file's previous entry called "counts
against the wrong denominator".)

## A gate that skipped three of five charted families, an addition nobody wrote down, and the family missing from the list of collisions

An independent review of the round above, on the same uncommitted tree. Its
verdict on the measured core is that the core is sound: the mutation set is
exactly the ten claimed, 676 snapshot names and the 70/44/33 derived counts
reproduce, every corrected count and both recomputed ratios are right, the
edits to the instruction files are accurate. What failed was, for the third
round running, the gates and the record around the measurements — and this
time one of the failures was in the gate the previous round had just built to
stop exactly this.

**THE SNAPSHOT GATE `continue`d PAST THE EVENT IT EXISTS TO CATCH.**
`TestCommittedSnapshotClassifiesCleanly` opens with "Classifying every name in
it catches what a hand-written table cannot", and its fourth statement is:

	if c.Family != "parse" && c.Family != "validate" {
		continue
	}

Three of the five families main.go draws — `unmarshal`, `marshal`,
`streaming` — were skipped before anything was checked, and so was every row
that fell to `other` anywhere. Reproduced by deleting one line from
`parentPrefixes`:

	{"BenchmarkReadme", "streaming"},

It compiles. Twenty-four committed-snapshot rows leave the charted `streaming`
family for `other` — every `BenchmarkReadme/n=*/…` row for fastjson, minio,
goccy, sonic, stdlib, jsonparser, gjson-Get and gjson-Valid+Get — which is 21
charted cells: the whole `n=100`, `n=1000` and `n=10000` series off
`streaming-throughput.svg`, and the fastjson, minio and gjson legend entries
off `streaming-ratio.svg`, since nothing else in that family names them. All
four mapper tests passed. **RC=0.**

> **Correction (2026-08-22): those are X-AXIS CATEGORIES, not legend entries,**
> and on `streaming-ratio.svg` they are labels with no bars under them at all.
> `main.go` puts the library on the X axis (`p.NominalX(libOrder...)`) and the
> corpus in the legend (`p.Legend.Add(corpus, bar)`). `renderRatio` draws only
> the corpora where THIS library has a row, and `{streaming, n=100|n=1000|
> n=10000, this}` is empty — `BenchmarkReadme`'s own rows carry `-Parse` and
> `-Scan` suffixes and land in parse and index. So fastjson, gjson and minio
> are on the streaming ratio chart's X axis today with nothing drawn under
> them. Pinned in `chartedAxes.xWithNoRatioBar`.

That is the same event this file's previous entry describes as the thing to
prevent — "renaming three benchmarks silently deleted the
`BenchmarkSmall/*/goccy-Valid` bars from `docs/figures/validate-throughput.svg`"
— reaching the gate built to catch it and being waved through by a `continue`.

**What replaced it**, and every piece is red under a mutation that was applied
and then restored:

- `TestEverySnapshotRowLandsInThePinnedFamily` pins, for each of the 37
  top-level benchmarks in the committed snapshots, the SET of families its
  rows classify into — `other` included, deliberately, so a benchmark drawn on
  nothing says so instead of falling through. A name whose parent is not in
  the table fails; a name whose family is not in its parent's set fails; and a
  pinned (parent, family) pair that no row produces fails, so the table cannot
  rot into a list of families nothing reaches. The `BenchmarkReadme` deletion
  turns 54 error lines red across both snapshots.
- The library-resolution check now runs over all five charted families. The 33
  charted rows whose library is `other` are pinned BY NAME, both directions: a
  new one is red, and one of them being fixed is red too, so the exemption
  cannot go stale.
- The corpus check keeps "every parse and validate row names a corpus" and
  adds, for the other three families, the exact set of ten parents that
  produce corpus-less rows.
- Collision-freedom stays asserted for parse and validate. The other three are
  now held to their recorded per-snapshot counts — `unmarshal` 52, `marshal`
  32, `streaming` 8 — so the number cannot grow unnoticed while the entry
  saying it is pre-existing stays true.

**THE ENUMERATION OF PRE-EXISTING COLLISIONS WAS ONE FAMILY SHORT.** The entry
above names `unmarshal` and `marshal`. Measured on both committed snapshots,
identically at HEAD and in the working tree — so this is not something the
round introduced:

	colliding cells by family   unmarshal 52   marshal 32   streaming 8   text 24 (undrawn)

> **Correction (2026-08-22): "identically at HEAD" does not hold for the `text`
> column.** At HEAD there is no `text` family — `{"BenchmarkText", "text"}` is
> one of the entries this round added — and those rows sit in `other`. Measured
> on both snapshots, HEAD versus the working tree:
>
>	HEAD    unmarshal 52  marshal 32  streaming 8  other 24  (8 of the 24 from TextOps)   total 116
>	tree    unmarshal 52  marshal 32  streaming 8  other 16  text 24 (all from TextOps)   total 132
>
> The mechanism differs too. At HEAD the eight are a CORPUS collapse: `Compact`
> and `Indent` are not in `knownOps`, so all twelve shapes' rows share corpus
> `"Compact"` or `"Indent"`. In the tree the twenty-four are an OP collapse:
> the cell key has no operation in it, so `<shape>/Valid/ours`,
> `<shape>/Compact/ours` and `<shape>/Indent/ours` are one cell, twice per
> shape (ours and stdlib) across twelve shapes. Both are undrawn, so no
> published figure moves either way — which is what the paragraph was for.

The eight in `streaming` are drawn. Named, because an enumeration that proves
coverage by leaving one out is the defect shape this file's previous entry
called "counts against the wrong denominator":

	(streaming, "", this)    <- BenchmarkStreamDecode/ours   AND BenchmarkStreamEncode/ours
	(streaming, "", sonic)   <- BenchmarkStreamDecode/sonic  AND BenchmarkStreamEncode/sonic
	(streaming, "", goccy)   <- BenchmarkStreamDecode/goccy  AND BenchmarkStreamEncode/goccy
	(streaming, "", stdlib)  <- BenchmarkStreamDecode/stdlib AND BenchmarkStreamEncode/stdlib
	(streaming, "", other)   <- BenchmarkStreamDecodeLong/field=64, /field=512, /field=4096
	(streaming, n=100,   gjson) <- BenchmarkReadme/n=100/gjson-Get   AND .../gjson-Valid+Get
	(streaming, n=1000,  gjson) <- BenchmarkReadme/n=1000/gjson-Get  AND .../gjson-Valid+Get
	(streaming, n=10000, gjson) <- BenchmarkReadme/n=10000/gjson-Get AND .../gjson-Valid+Get

A decode and an encode share one bar, four times over, and a Get shares one
with a Valid+Get three times.

**AN ADDITION TO A PUBLISHED FIGURE, DISCLOSED IN A CODE COMMENT AND NOWHERE
ELSE.** The round added `{"BenchmarkSmall", "parse"}` to `parentPrefixes`.
Measured by classifying all 676 committed-snapshot names under HEAD's `map.go`
and under the working tree's, and diffing the cell maps:

	names whose classification changed   104
	  other -> text                       96   (TextOps; text is undrawn, no figure change)
	  other -> parse                       8   (BenchmarkSmall; NEW CELLS)
	cells only in the working tree         8
	cells only in HEAD                     0
	cells whose contributing names changed 0

The eight:

	(parse, tiny-64B,   fastjson)   (parse, tiny-64B,   minio)
	(parse, small-200B, fastjson)   (parse, small-200B, minio)
	(parse, config-2KB, fastjson)   (parse, config-2KB, minio)
	(parse, list-20KB,  fastjson)   (parse, list-20KB,  minio)

**Kept, not dropped, and this paragraph is the disclosure.** `BenchmarkSmall`'s
rows that carry an op suffix — `ours-Parse`, `stdlib-Valid`,
`goccy-Valid-is-a-decode` — were always drawn, because the suffix rescued
them; the two libraries with no suffix, fastjson and minio, fell to `other`
and were drawn nowhere. The parse figure has had those four corpora on it all
along with exactly the two measured libraries missing. Dropping the entry
would restore that, which is the same silent-omission defect with the sign
flipped, and the round's own rule — "a rename must not delete a row from a
published figure" — has an addition side that says so. No legend entry and no
corpus group is new: fastjson and minio are already parse libraries via
`BenchmarkCorpus`, and tiny-64B..list-20KB are already parse corpora via the
op-suffixed rows. Eight bars appear inside existing groups at the next
`make bench-charts`, and no existing bar moves. The change is pinned by
`TestEveryHarnessBenchmarkNameClassifies` and by
`TestEverySnapshotRowLandsInThePinnedFamily`; removing the entry turns both
red.

> **Correction (2026-08-22): "no existing bar moves" is wrong, and it is wrong
> about a figure this repository publishes.** `parse-throughput.svg` gains
> exactly the eight bars and nothing else — 8 of its 88 `<path>` elements
> differ. `parse-ratio.svg` RESCALES: 75 of 86 `<path>` elements differ,
> because `main.go`'s `p.Y.Min = 0.5` is set before `p.Add(bar)` and
> gonum/plot@v0.17.0 `plot.go:130` lowers it to any smaller measured value.
> `BenchmarkSmall/tiny-64B/fastjson` is 0.2659x. See the entry
> "A published figure rescaled under a disclosure that said no bar would move"
> at the end of this file.

> **Correction (2026-08-22, sign-off round): a library is an X-AXIS CATEGORY,
> not a legend entry.** `main.go:298` is `p.Legend.Add(corpus, bar)` and
> `main.go:311` is `p.NominalX(libOrder...)`, so the legend holds CORPORA and
> the X axis holds libraries — on both renderers. The heading below, and the
> "one legend entry" in it, name the wrong axis; the collision it describes is
> real and is between two rows in one X-axis column. This is the same error
> the entry "A gate that skipped three of five charted families" corrected for
> itself at wrong.md:3382, reintroduced one entry later. Every instance is
> pointed at from the entry "A label pinned apart from what it measures" at the
> end of this file.

**`marshal-*.svg` DRAWS TWO SONIC CONFIGURATIONS UNDER ONE LEGEND ENTRY.**
`{marshal, sorted, sonic}` is `BenchmarkMarshalDecoded/<corpus>/sorted/sonic-std`
— `sonic.ConfigStd.Marshal`, the encoding/json-compatible configuration.
`{marshal, unsorted, sonic}` is `.../unsorted/sonic` — plain `sonic.Marshal`,
which does not sort map keys. Both map to the legend name `sonic`, and the
only thing separating them on the chart is a key in the corpus slot that reads
as a document name. bench/sorted_test.go is explicit that this is deliberate
in the BENCHMARK ("only the sorted column compares like with like"); nothing
carried that into the figure or into this file. **This repository has shipped a
wrong cross-library comparison from exactly this shape before** — a config
mismatch plus noise — which is why it is written down here rather than left as
a chart detail.

Worse in the same family: `BenchmarkMarshalStruct/sonic-default-NOT-comparable`
is on a published chart. Its last segment is not a known library, so it lands
in `{marshal, "", other}` — shared with `BenchmarkMarshalMapAllocs` (an
allocation count, not a timing) and
`BenchmarkMarshalStructGenerated/ours-generated-MarshalTo`. Which of the three
the bar shows is FILE ORDER:

	compare-2026-08-07.json   index 615, wins   sonic-default-NOT-comparable   27,463 ns
	compare-2026-08-08.json   index 138, wins   ours-generated-MarshalTo       44,447 ns

The same bar, two different benchmarks, 1.6x apart, decided by a shuffled run
order. All of it is pre-existing — identical at HEAD — and all of it is now
pinned by name in `chartedRowsWithNoLibrary` so it cannot quietly grow. Fixing
it means renaming benchmark rows, which moves bars on published figures, and
that is its own task with its own re-render.

**"TWO tests catch it, not one" is THREE.** Measured by applying the mutation
this file has described three times — all three `strictSkip` branches in
decoder.go from `validateValue` to `skipValue` — and reading the failures:

	TestAMalformedValueInAnUnwantedFieldIsStillRejected   6 subtests
	TestAMalformedExcessArrayElementIsStillRejected       4 subtests
	TestTheSkipTableIsTheSizeAndShapeItIsDocumentedToBe   the test

The third one was added after the paragraph that says "two" was written; its
last loop asserts that every case in `skipCases` is rejected by this package
and by encoding/json alike, so the six cases the jumping skip accepts turn it
red as well. A correction pointer is on the older paragraph.

**A DOCS GATE THAT GOES QUIET WHEN THE THING IT READS IS REWORDED.**
`docs_counts_test.go` compared three roadmap numbers against the files, and
when a pattern did not match it wrote

	continue // the block's wording changed; the shape check below catches it

The shape check looks for the literal string "rows in this table" and nothing
else. Reproduced: rename the block's loss-word line and set its two numbers to
999 and 888, and two of the three comparisons `continue`, the third still
matches, and the gate is green over a fabricated block. **RC=0.** The three
numeric mutations were each red — the numbers were gated, the wording was not,
and the comment claimed otherwise. A non-matching pattern is now an error
naming the pattern and the check it disabled, which is how the same file
already handles the closed-table header.

**FOUR FUZZ TARGETS WERE IN THE TREE AND IN NO LIST.**
`FuzzAppendIntMatchesStrconv`, `FuzzRenderMatchesStdlib`,
`FuzzSchubfachAgainstStrconv` and `FuzzSetPath` — the last of which is the
example in the Makefile's own comment above `FUZZ_LIST`. `make fuzz` iterates
that list, so none of the four was ever fuzzed by a gate. All four are in it
now (fourteen targets: nine encoding/json-differential, five with narrower
oracles), and `TestEveryFuzzTargetIsInTheFuzzList` holds the two sides
together in both directions. Each of the four was run for 5s as a smoke test
and exited 0; that is not a claim that they are clean, it is a claim that they
exist and run.

**`make test-nested` COULD PASS FROM THE TEST CACHE.** No `-count=1` and no
`-timeout`: observed serving `(cached)` for all three packages. It is a gate
`make verify` depends on, and this repository's rule is that no test command
runs unbounded. Both flags added. `bench-vs-test` was a byte-identical copy of
`test-nested`'s first line and appeared in no gate list — the state that let
the cross-library conformance fixture run under a target nobody ran; it now
carries the same flags and says in the file that `verify` reaches those tests
through `test-nested`.

**THE PREFIX TABLE WAS AN ORDERED LIST WITH A SILENT FAILURE MODE.**
`classify` took the FIRST matching entry, so `BenchmarkDepthValid` reached its
own entry only because somebody put it above `BenchmarkDepth`, and the failure
mode for the next overlapping pair was four validators in the wrong family
with nothing red. The longest match wins now; the slice's order is irrelevant,
`TestTheParentPrefixOrderDoesNotMatter` rotates the slice through every
position and demands the same answer for all 676 snapshot names, and no
current classification changed.

**THE ARRAY-DEPTH TABLE HAS A FIXTURE.** Two entries above quote a
cross-library table measured on `[[[…1…]]]` — 2x slower than stdlib, 3.6x
slower than sonic, 6.34 ns/byte against 0.98 on the object form — and the
object fixture (`depthDoc`) was committed while the array one was not, which
is the exact lesson written down one entry earlier: a cross-library table
worth citing is worth committing. `arrDoc` is in bench/selectivity_test.go
now, with `BenchmarkArrayDepth` and `BenchmarkArrayDepthValid` beside the
object rows, and `TestTheDepthFixturesAreTheSizesTheRecordQuotes` pins the two
sizes every per-byte figure here divides by: `depthDoc(256)` is 1,543 bytes
and `arrDoc(256)` is 513, so 3251/513 = 6.337 and 1509/1543 = 0.978. The
cross-library agreement check lives in the TEST, not in the benchmark body,
because a check inside a benchmark runs only under `-bench` — which is how
`BenchmarkSelectivity`'s own check came to prove nothing.

A stale comment went with it: bench/selectivity_test.go said "89 KB for a
1.8 KB document" beside a fixture that is 1,543 bytes. It now states the
fixture's own number, and the test fails if the fixture changes size.

| mutation | verdict |
|---|---|
| `{"BenchmarkReadme", "streaming"}` deleted from parentPrefixes | killed — 54 lines red, was RC=0 |
| `{"BenchmarkSmall", "parse"}` deleted | killed — two gates red |
| `jsonparser` added to knownLibraries (a pinned exemption resolves) | killed |
| longest-prefix match reverted to first match | killed |
| the roadmap's count block reworded and its numbers fabricated | killed — was RC=0 |
| `FuzzSetPath` dropped from FUZZ_LIST | killed |
| a name in FUZZ_LIST that nothing declares | killed |
| `arrDoc` changed to emit one more byte | killed |
| all three `strictSkip` branches jump instead of validating | killed — three tests, not two |

**NOT FIXED, and named so the next reader does not have to rediscover it.**
The unmarshal, marshal and streaming collisions are still there — 92 cells
across the three — and the published figures are still rendered through them.
They are counted now rather than blessed, which stops the number growing, and
nothing more. The two sonic configurations still share the `sonic` legend
entry on marshal-*.svg and `sonic-default-NOT-comparable` is still drawn;
both need benchmark renames, which move bars on published figures.
(Pointer, 2026-08-22, sign-off round: "legend entry" names the wrong axis — a
library is an X-axis category; see wrong.md:3505 and the entry "A label pinned
apart from what it measures".)
No figure
was re-rendered in this round — `make bench-charts` needs a snapshot and a
quiet machine, and the machine was at load 5-8 throughout, so no benchmark was
run and no performance number here is new. `bench/huge_test.go` and
`huge_test.go`'s `SIMDJSON_HUGE` tests are still reachable only by hand: they
want 1.5 GiB of input and about 16 GiB of heap, and an unattended `make`
target that allocates 16 GiB is the wrong default on the machine whose OOM
history wrote the memory-cap rule. `bench/jsonv2_test.go` holds one benchmark
and no tests, so `make bench-v2` passing `-run '^$'` costs nothing; what no
gate did was COMPILE it, and `make vet-v2` now does.

## A published figure rescaled under a disclosure that said no bar would move

A second independent review of the round above, on the same uncommitted tree.
Its finding is that the round's measured core holds — the collision counts, the
676 snapshot names, the classification diff, the `{marshal, "", other}` file
order — and that the sentence the round wrote to DISCLOSE its own change to a
published figure is wrong about that figure.

**THE DISCLOSURE SAID "NO EXISTING BAR MOVES". THE Y AXIS RESCALES.**
Reproduced by rendering both mappers against `docs/bench/compare-2026-08-08.json`
into scratch directories — never into `docs/figures`, which needs a quiet
machine and a snapshot — and comparing SVG to SVG:

	HEAD mapper       vs committed docs/figures    10 of 10 byte-identical
	working tree      vs committed docs/figures     8 of 10 byte-identical
	  parse-throughput.svg    8 of 88 <path> differ   <- exactly the eight new bars
	  parse-ratio.svg        75 of 86 <path> differ   <- the axis

The cause is three lines apart in one function and neither is new.
`main.go` sets `p.Y.Min = 0.5` BEFORE `p.Add(bar)`, and
gonum/plot@v0.17.0 `plot.go:130` then runs, for every plotter added:

	p.Y.Min = math.Min(p.Y.Min, ymin)

So `Y.Min` is a floor only for as long as no bar goes under it. Instrumented,
both mappers, same snapshot:

	family      HEAD Y.Min     tree Y.Min     maxRatio (both)
	parse       0.5            0.2659091      17.62550625688055
	validate    0.5            0.5            1031.2254594367728
	unmarshal   0.008447222    0.008447222    5.7394503459701784
	marshal     0.5            0.5            9.639365334404498
	streaming   0.5            0.5            2.9317381971928635

`maxRatio` is identical, so `Y.Max` did not move; the bottom of the axis did.
On a log scale that restretches everything: the dashed 1.0 reference line goes
from `M89.896,79.832` to `M89.896,104.15`, and its tick label from y=-77.547 to
y=-101.87.

The new floor is a measurement, and it is worth saying out loud rather than
leaving inside an SVG diff. On `BenchmarkSmall`'s two smallest documents:

	corpus       ours-Parse    fastjson    ratio      the other way round
	tiny-64B     145.2 ns      38.61 ns    0.2659x    fastjson is 3.76x faster
	small-200B   235.9 ns      100.9 ns    0.4277x    fastjson is 2.34x faster

**Not the first bar under the author's intended floor, and the round's
correction should not claim it is.** `unmarshal-ratio.svg` has been drawn with
`Y.Min = 0.008447` all along, at HEAD and in the tree alike, and that number is
itself an artifact of a collision: `{unmarshal, "", stdlib}` is
`BenchmarkColdStartUnmarshal/stdlib` at 3,546 ns and `{unmarshal, "", this}` is
`BenchmarkUnmarshalScanned/ours-Parse+Unmarshal` at 419,783 ns, both the last
writer of their cell. A cold-start row divided by a parse-plus-unmarshal row,
drawn as though it were one library against another. What is new is that it now
happens on `parse-ratio.svg` too.

The kept entry is otherwise sound. `bench/small_test.go:69-107` uses
`fastjson.Parser.ParseBytes` and `msj.Parse(data, reuse)` — byte-identical API
to the already-drawn `bench/corpus_test.go:39-60`. There is no configuration
mismatch in the rows themselves.

**`vet-v2` WAS A TARGET NO GATE LIST RAN — one target over from the last
round's finding.** `bench/jsonv2_test.go` is behind
`//go:build goexperiment.jsonv2`, so no ordinary gate COMPILES it; the previous
round added `make vet-v2` for exactly that, put it in `.PHONY` and in
`docs/verification.md`, and put it in neither `verify:` nor CLAUDE.md's gate
list nor AGENTS.md's. Reproduced by planting a gofmt-clean undefined identifier
in that file:

	make fmt-check    RC=0        make vet-vs       RC=0
	make vet          RC=0        make test-nested  RC=0
	make vet-v2       RC=2   vet: ./jsonv2_test.go:71:41: undefined: thisIdentifierIsNotDefinedAnywhere

That is the shape the last round diagnosed for `bench-vs-test`, recreated one
target over. `vet-v2` is in `verify` now, immediately after `vet-vs` so it
fails in seconds rather than after the race and tier lanes; with the identifier
still planted, `make verify` is **RC=2 at vet-v2**.

**THE MAPPER GATE'S SCOPE WAS A HAND-COPY OF THE THING IT GATED.**
`chartedFamiliesUnderTest` was a map literal carrying the comment "is main.go's
`chartedFamilies`", and nothing held the two together — in a test file that is
`package main` and could always have read the real slice. Both directions were
green:

	main.go:50 += "text"          make bench-charts writes text-ratio.svg and
	                              text-throughput.svg: two NEW published figures
	                              built on 24 colliding cells.        RC=0
	main.go:50 -= "streaming"     streaming-ratio.svg and
	                              streaming-throughput.svg stay committed, stale,
	                              and no longer regenerated.          RC=0

It reads `chartedFamilies` now, so the collision accounting reaches both
mutations by itself, and `TestTheChartedFamiliesAreThePinnedOnes` names the
figures that appear or go stale. Adding "text" is now red in three tests;
removing "streaming" in three.

**A PINNED EXEMPTION WITH NO REVERSE CHECK.** `chartedRowsWithNoLibrary` has
one — "a stale exemption is a hole in the gate", in the previous entry's own
words — and its sibling `chartedParentsWithNoCorpus` did not. Adding a parent
that produces no rows at all was green, and so was adding `BenchmarkShapeValid`,
which is the source of the published validate figures: the exemption switches
"every parse and validate row names a corpus" off for that whole parent. Ten
lines, mirroring the sibling; both mutations are red now.

**WHAT THE SNAPSHOT GATES CANNOT SEE, STATED AND THEN CLOSED.** All four
mapper mechanisms read the frozen `docs/bench/compare-*.json`. That makes them
a gate on the MAPPER and on nothing else: the benchmark names live in `bench/`,
and a change there reaches a published figure by way of the next
`make bench-suite`. Three mutations, each moving or withholding bars, each
RC=0 through `make test-nested`, `make vet-vs` and the four mapper tests:

	A  bench/stream_test.go:206  s.name+"/sonic" -> s.name+"/configstd-sonic"
	   {streaming, tweet-2KB, sonic} becomes {streaming, tweet-2KB, other}:
	   two sonic bars leave streaming-*.svg and merge into the shared `other` bar
	B  a new BenchmarkDecodeShapes/twitter/{ours,sonic,stdlib} in bench/
	   classifies to {other, twitter, *} -- a three-library comparison drawn nowhere
	C  map.go:45  "jsoniter": "jsoniter" -> "jsonv2"
	   relabels 10 rows across marshal-* and unmarshal-*; `jsoniter` is an
	   X-axis label on the committed marshal-ratio.svg today

**Harvested, not run, and here is why.** Measured:
`cd bench && go test -list 'Benchmark.*' .` prints 43 names and not one
sub-benchmark — 43 and not 44, because `BenchmarkJSONv2Native` is behind
`//go:build goexperiment.jsonv2`. The sub-names a figure is made of come from
`b.Run` and exist only while the benchmark runs, and running this harness is
minutes on a quiet machine, which is the one thing `make verify` must not need.
So the names are read out of the SOURCE with `go/parser`: 44 benchmark
functions and 147 `b.Run` call sites, in milliseconds, with no build. The rule is three tiers,
each reached only when the one above names no library `knownLibraries` knows:
the literals in the `b.Run` argument; failing that every literal in the
enclosing function (`BenchmarkColdStartUnmarshal`'s `libs` table,
`BenchmarkStreamEncode`'s `run(...)` helper); failing that every literal in the
file's package-level `var`s (`selectivity_test.go`'s `unmarshalers`,
`shapes_test.go`'s library list — which is what the PUBLISHED validate figure
is made of). A and B are red against it. C is a mapper edit and is killed
instead by pinning each figure's X axis and legend.

**THE FIGURE'S OWN LABELS, PINNED.** The gates checked where a row LANDS and
nothing checked what the reader ends up looking at. `chartedAxes` now pins, per
family, the X-axis categories, the throughput chart's legend, the ratio chart's
legend — they are not the same list, because `renderRatio` draws only corpora
where this library has a baseline — and the X labels the ratio chart draws
nothing under. Both committed snapshots produce identical axes; the gate
asserts that rather than assuming it.

**51 OF 92 COLLIDING BARS CHANGE WHICH BENCHMARK THEY DRAW, SNAPSHOT TO
SNAPSHOT.** The previous entry recorded the counts (unmarshal 52, marshal 32,
streaming 8) and one example. The example is the general case:

	colliding charted cells per snapshot                92
	  same winning benchmark in both snapshots          41
	  DIFFERENT winning benchmark                       51

`buildRows` is last-write-wins and the snapshot is measured under `-shuffle=on`,
so "which benchmark this bar is" is decided at measurement time by a coin toss.
`main` now returns that name beside the cell, and the fifteen corpus-less
colliding cells are pinned per snapshot — those are the bars where the chart
gives the reader nothing at all, the label being a bare library name. The worst
is unchanged and now gated:

	compare-2026-08-07.json  {marshal, "", other}  BenchmarkMarshalStruct/sonic-default-NOT-comparable  27,463 ns
	compare-2026-08-08.json  {marshal, "", other}  BenchmarkMarshalStructGenerated/ours-generated-MarshalTo  44,447 ns

44447/27463 = **1.618x on one published bar**, decided by run order.

**FOUR MAKE TARGETS STILL RAN UNBOUNDED, UNDER A COMMENT SAYING NONE MAY.**
`test`, `test-race`, `test-tiers` and `test-purego` carried no `-timeout`, and
`test` and `test-race` no `-count=1`, while the comment above `test-nested` —
written by the round that added it — says "no test or build command in this
repository is allowed to run unbounded". Reproduced directly:

	$ go test -timeout 540s ./internal/...          ok ... 1.191s   ok ... 0.317s
	$ go test -timeout 540s ./internal/...          ok ... (cached) ok ... (cached)

All four carry `-timeout` now and the two that could be cached carry `-count=1`.

**THE 16 GiB LANE IS A TARGET NOW, AND STILL NOT IN `verify`.** `huge_test.go`'s
three `SIMDJSON_HUGE` tests and `bench/huge_test.go`'s four `-huge` tests were
reachable only by someone who read `docs/verification.md` and reconstructed the
flags — which means the person who eventually wants them types a bare `go test`,
and a bare `go test` on a lane that allocates about 16 GiB is how this machine's
OOM killer took the desktop. `make test-huge` writes the flags down once with
the cap attached: `ulimit -v` (24 GiB of address space by default),
`GOMEMLIMIT=18GiB` so the GC fights rather than grows, and `timeout`. It is in
no gate list and is a prerequisite of nothing. **It was not run in this
session** — the machine was at load 4-8 throughout.

**Also fixed, small:** `corpusOf` in `main.go` was dead code and is gone. The
`map_test.go` branch that reports "this family collides and no count is pinned"
could not fire while `chartedFamiliesUnderTest` was a hand-copy of the five
charted families; reading the real slice is what makes it reachable, and it is
one of the three tests the "text" mutation now turns red.

| mutation | verdict |
|---|---|
| a gofmt-clean undefined identifier in `bench/jsonv2_test.go` | killed — `make verify` RC=2 at vet-v2, was RC=0 |
| `chartedFamilies += "text"` | killed — 3 tests red, was RC=0 |
| `chartedFamilies -= "streaming"` | killed — 3 tests red, was RC=0 |
| a parent that produces no rows added to `chartedParentsWithNoCorpus` | killed — was RC=0 |
| `BenchmarkShapeValid` added to `chartedParentsWithNoCorpus` | killed — was RC=0 |
| `map.go` `"jsoniter" -> "jsonv2"` | killed — X-axis pin red on both snapshots, was RC=0 |
| `bench/stream_test.go` `"/sonic" -> "/configstd-sonic"` | killed — harvest red, was RC=0 |
| a new `BenchmarkDecodeShapes` in `bench/` | killed — 4 error lines, was RC=0 |
| `parentPrefixes` moves `BenchmarkMarshalIndentRow` out of marshal | killed — winner pin red |
| the `{marshal, "", other}` winner pin set to the other snapshot's answer | killed |
| `BenchmarkWhy` dropped from `benchmarkFunctionsInBench` | killed |

**NOT FIXED, and each one named so the next reader does not have to
rediscover it.**

**The `-is-a-decode` disclosure does not survive the mapper, and the previous
round pinned its removal.** `classify` strips `-is-a-decode` before splitting,
which is right — without it the row classifies as other/other and DISAPPEARS
from the validate chart, the exact silent deletion the strip exists to prevent
— and the cost is that `-Valid` becomes the op and `goccy` the library, with
nothing left in the name saying the row is not comparable. Measured on the
committed `validate-ratio.svg`, which `README.md:608` embeds under the title
"Validate — time relative to this library": every cell of the X-axis category
`goccy` is fed by `BenchmarkShapeValid/*/goccy` (`bench/shapes_test.go:32`) or
`BenchmarkSmall/*/goccy-Valid` (`bench/small_test.go:81`), and both call
`goccyValidIsADecode`. The whole column is a decoder drawn in the validate
chart.

**The page is not silent about it, and a first draft of this paragraph said it
was.** `README.md:610-619` carries a blockquote immediately under
`validate-ratio.svg` — "The `goccy` series in both validate charts is a DECODE,
not a validation", with the allocation count and a pointer to
`bench/goccyvalid_test.go` and to this file's entry "The 1.66x behind goccy
that was goccy not doing the work". What carries no disclosure is the FIGURE:
`validate-throughput.svg` is embedded twenty lines further down with nothing
beside it, and an SVG travels on its own the moment anyone links to it.
`TestEveryHarnessBenchmarkNameClassifies` now ASSERTS the stripping, so the
name-level disclosure's removal is pinned rather than accidental; putting it
back inside the figure means either a per-row footnote the renderer does not
have or leaving goccy off the validate chart, and both move bars and need a
re-render. Written at the `TrimSuffix` in map.go and here.

**`BenchmarkEasyjson`'s six rows are on no figure, and the obvious repair is a
trap.** `easyjson` is in `knownLibraries` and resolves on zero snapshot rows:
this file puts the library in the PARENT and the operation and corpus in the
sub-name, so `BenchmarkEasyjson/unmarshal-twitter` splits into op "twitter" and
library "unmarshal", neither known, and lands in `{other, "", other}`. A
measured cross-library unmarshal AND marshal comparison, invisible. The obvious
rename to `parent/corpus/library` is not the fix it looks like:

	{unmarshal, twitter, this}  already collides -- BenchmarkShapeDecodeMap/twitter/ours
	                            and BenchmarkUnmarshalAny/twitter/ours
	{unmarshal, canada,  this}  already collides three ways, including
	                            BenchmarkUnmarshalCanadaStruct/ours at 2.588e6 ns
	                            against the two any-decodes at ~4.51e6 -- 1.74x apart

Both winning rows decode into `any`; these rows decode into a STRUCT. A renamed
easyjson bar would have its ratio computed against an any-decode baseline
picked by file order — a cross-library comparison with a destination mismatch
inside it, which is the shape this repository has already published a wrong
number from once. Recorded at the top of `bench/easyjson_rows_test.go`.

**Unchanged from the previous entry:** the 92 unmarshal/marshal/streaming
collisions are still there and the published figures are still rendered through
them; they are counted, and now their corpus-less winners are pinned, and
nothing more. The two sonic configurations still share the `sonic` legend entry
on `marshal-*.svg` and `sonic-default-NOT-comparable` is still drawn.

> **Correction (2026-08-22, sign-off round): "legend entry" is the wrong axis
> again.** The `sonic` the two configurations share is an X-AXIS CATEGORY —
> `p.NominalX(libOrder...)`. See the correction at wrong.md:3505 and the entry
> "A label pinned apart from what it measures" at the end of this file.

(Correction, same day, from the sign-off round that followed: "still there and
counted" understates it. Counting the collisions never reached the
DENOMINATORS, and on `marshal-ratio.svg` the denominator is what makes three
bars overstate this library by 2.82x each. The next entry is the record; the
baselines are pinned now.) No figure
was re-rendered in this session and no benchmark was run: `make bench-charts`
rewrites committed SVGs and is owed only on a quiet machine, and the machine
was at load 4-8 throughout. Every render here went to a scratch directory, and
`git diff --stat -- docs/figures/` is empty.

**What the new gates still do not see**, stated so the next round does not have
to measure it again: the values substituted into `%s`/`%d` verbs and any `+`
operand that is not a literal (in almost every row the verb is the corpus and
the library is in the literal, which is the way round that matters for the X
axis); whether a harvested name is ever MEASURED (`BenchmarkScale` is in the
source and in no snapshot, because the runner skips it past its discovery
threshold); and anything about the NUMBERS — every gate here is about which
cell a row lands in and what the label under it says, never about whether the
value is right.

## An indented marshal drawn over a plain one, and the axis nobody pinned

A third independent review, on the same uncommitted tree. Its measured core —
the collision counts, the 676 snapshot names, `{marshal, "", other}`'s file
order, the `Y.Min` rescaling — reproduces. What it found is that the round
above pinned the NUMERATOR of every corpus-less bar and left the denominator,
the Y axis, and the corpus tables unpinned, and that one of those denominators
is drawing a published bar 2.82x too tall.

No benchmark was run and no figure was re-rendered. Every number below comes
out of `docs/bench/compare-2026-08-08.json`, the snapshot all ten committed
figures carry in their footnote, and every render went to a scratch directory.
`git diff --stat -- docs/figures/` is empty.

**THE MOST USER-VISIBLE DEFECT: `marshal-ratio.svg`, EMBEDDED AT README.md:634,
OVERSTATES THIS LIBRARY BY 2.82x ON THREE OF ITS SEVEN X CATEGORIES.** The
series with no legend label draws `BenchmarkMarshalIndentRow/<lib>` over
`BenchmarkMarshalStruct/ours-opts=both` — an INDENTED marshal divided by a
PLAIN one:

	library      drawn    numerator                                    like-for-like   overstated
	stdlib       9.6394x  BenchmarkMarshalIndentRow/stdlib    479,944  3.4183x         2.820x
	segmentio    9.4447x  BenchmarkMarshalIndentRow/segmentio 470,251  3.3492x         2.820x
	sonic        7.7818x  BenchmarkMarshalIndentRow/sonic     387,458  2.7596x         2.820x

The denominator drawn is `BenchmarkMarshalStruct/ours-opts=both`, 49,790 ns.
The like-for-like column divides by `BenchmarkMarshalIndentRow/ours`, **140,406
ns — measured, in the same file, and it lost the cell to
`ours-opts=both` on file order.** 140406/49790 = 2.820x is the whole
overstatement, identical on all three bars because it is one denominator. A
plain-against-plain figure was available too: `BenchmarkMarshalStruct/stdlib`
is 112,031 ns, 2.250x.

9.6394x is also `maxRatio`, so it sets `Y.Max = 11.0853` for the entire figure.

**`streaming-ratio.svg` has the same shape one bar over.** sonic is drawn at
2.3271x from `BenchmarkStreamDecode/sonic` (13,668,407) over
`BenchmarkStreamEncode/ours` (5,873,635) — a decode over an encode. Encode
against encode is 9,137,578/5,873,635 = **1.5557x**; decode against decode is
13,668,407/9,659,657 = **1.4150x**. Both like-for-like answers are under 1.6x
and the figure draws 2.33x.

**On `unmarshal-ratio.svg` it runs the other way and costs this library.**
stdlib at 0.0084x and goccy at 0.0110x are `BenchmarkColdStartUnmarshal/<lib>`
over `BenchmarkUnmarshalScanned/ours-Parse+Unmarshal` (419,783 ns), so the
figure says **stdlib unmarshals 118x faster than this library and goccy 91x**.
Against `BenchmarkColdStartUnmarshal/ours` (3,205 ns) they are 1.1064x and
1.4443x.

**This is configuration mismatch — the exact shape this file's sonic entry says
produced a wrong published claim here once already — and until now no document
in the tree named it.** `TestEveryCorpuslessRatioBarNamesItsOperationMismatch`
pins all seventeen of them, per snapshot, as
`"<drawn>x  <numerator parent> ÷ <baseline parent>"`. It cannot fix them: the
fix is renaming benchmark rows so they stop sharing a cell, which moves bars on
four published figures and needs a re-render.

**THOSE TWO unmarshal BARS ARE ALSO 61.3% OF THE FIGURE'S PLOT HEIGHT.** The
log axis runs 0.008447222 to 6.600368, which is
log10(6.600368/0.008447222) = **2.8929 decades**. With the intended 0.5 floor
it would run 1.1206 decades. So 61.3% of `unmarshal-ratio.svg`'s height exists
to hold two bars and every real bar is compressed into the remaining 38.7%.
And the two moved 751x and 82x **between the two committed snapshots with no
code change at all**:

	cell                      compare-2026-08-07          compare-2026-08-08
	{unmarshal, "", stdlib}   6.3473x  UnmarshalStruct    0.008447x  ColdStartUnmarshal
	{unmarshal, "", goccy}    0.8990x  UnmarshalStruct    0.011027x  ColdStartUnmarshal

**`main.go`'s `p.Y.Min = 0.5` WAS PINNED BY NOTHING, IN THE ROUND WHOSE OWN
HEADLINE FINDING WAS THAT `Y.Min` SILENTLY RESCALES A FIGURE.** It pinned the X
axis, the throughput legend and the ratio legend, and left the Y axis out.
Mutation `0.5 -> 0.2`, gofmt-clean, every gate RC=0, rendered into a scratch
directory against the published snapshot:

	figure                paths differing
	validate-ratio.svg     94 of 107
	parse-ratio.svg        75 of 86
	marshal-ratio.svg      84 of 95
	streaming-ratio.svg    30 of 34
	                      283 of 322 across four published figures
	unmarshal-ratio.svg     0 of 149   (its floor is already 0.008447)

Not one bar changes value. The bottom of a log axis moves and every bar in the
figure is redrawn at a new height. The literal is `const ratioYFloor` now,
`renderRatio` is split so `buildRatioPlot` returns the plot `p.Save` is handed,
and `TestTheChartedAxesAreThePinnedOnes` READS `p.Y.Min` and `p.Y.Max` off it
rather than recomputing the formula — recomputing would leave the gate green
for any change to the formula. Ten pins, five families times two snapshots,
because an axis end is a measured number and the two snapshots disagree:

	family      compare-2026-08-07              compare-2026-08-08
	parse       0.2640796703296704  20.17325641051951    0.2659090909090909  20.26933219541263
	validate    0.5                 822.2649755682461    0.5                 1185.9092783522885
	unmarshal   0.4742063492063492    8.825485124951898  0.008447221540653138  6.600367897865705
	marshal     0.3172514619883041   13.637173763832077  0.5                  11.085270134565173
	streaming   0.5                   3.284341303857622  0.5                   3.371498926771793

Nine of the ten go red under `0.5 -> 0.2`, and
`TestTheRatioFloorIsTheOneTheFiguresWereDrawnWith` says which number moved and
what it costs.

**"ALL FIGURES ARE REPRODUCIBLE FROM THE COMMITTED SNAPSHOT" WAS FALSE IN THIS
TREE.** README.md:602. Rendering the tree's mapper against
`docs/bench/compare-2026-08-08.json` into a scratch directory:

	8 of 10 byte-identical
	parse-throughput.svg    8 of 88 <path> differ   the eight new BenchmarkSmall bars
	parse-ratio.svg        75 of 86 <path> differ   the axis under them

The committed ten are HEAD's render, from before `{"BenchmarkSmall", "parse"}`
entered `parentPrefixes`. The sentence is replaced by the counts.
**THE RE-RENDER IS OUTSTANDING and affects exactly those two figures** —
`parse-ratio.svg` and `parse-throughput.svg`. It rewrites committed SVGs, so it
is owed on a quiet machine and is the user's call; the machine was at load 4-8
throughout this session.

**21 OF 30 RATIO BASELINES ARE SHUFFLE-PICKED, AND COUNTING THE COLLISIONS
NEVER REACHED THEM.** The round above counted 92 colliding cells and pinned the
15 corpus-less winners. A winner is a NUMERATOR. `renderRatio` divides every
cell of a corpus by that corpus's `this` cell, so one shuffle-picked
denominator moves every bar in the column at once:

	family      ratio baselines that collide
	parse        0 of 10
	validate     0 of 12
	unmarshal   13 of 17
	marshal      7 of 10
	streaming    1 of 3
	            21 of 30 on the three figures that have any, in both snapshots

`{unmarshal, citm, this}` FLIPPED between the two committed snapshots:

	compare-2026-08-07  BenchmarkUnmarshalCitmStruct/ours  1,070,652 ns   into a STRUCT
	compare-2026-08-08  BenchmarkUnmarshalAny/citm/ours    2,137,303 ns   into `any`

2.0x, so every bar in the citm column halved with no code change — and goccy
reversed from **3.7182x slower to 0.4519x faster**, a change of who wins,
printed on a figure README.md embeds. segmentio went 1.1665x -> 0.5731x,
jsoniter 2.0237x -> 1.0067x, stdlib 7.6743x -> 3.9317x, all for the same
reason. `TestEveryCollidingRatioBaselineIsPinned` holds all 21, per snapshot.

**THREE RATIO FIGURES DRAW A BAR SERIES WITH NO LEGEND ENTRY.**
`main.go`'s `p.Legend.Add(corpus, bar)` is called once per corpus and the
corpus is `""` for every row whose benchmark name carries no corpus segment:
`unmarshal-ratio.svg` has 17 series and 16 readable labels, `marshal-ratio.svg`
10 and 9, `streaming-ratio.svg` 3 and 2. `chartedAxes` pinned `""` as a legend
entry and nothing said it renders as a swatch with nothing beside it. **The
unlabelled series is exactly the one holding every operation mismatch above.**
Said at both `Legend.Add` calls and on `chartedAxis`. Naming it moves a legend
on four published figures, so it is not fixed here.

**`bench/shapes_test.go:16`'s `shapeNames` WAS INVISIBLE TO THE HARNESS GATE.**
The three-tier harvest reaches a file's package-level `var`s only when tiers 1
and 2 name no library, and `BenchmarkShapeValid`'s body names four — so twelve
corpus names, the legend of both published validate figures, were read by
nothing. Tier 3 also read `token.VAR` only, so a table written as a `const` was
invisible by construction, and it read the current file's vars, so a table used
across files was invisible from every file but its own. Both mutations were
RC=0 through `make test-nested`, `make vet-vs` and every mapper test:

	"canada" -> "canada2"    renames a legend entry on validate-ratio.svg and
	                         validate-throughput.svg, and splits
	                         {unmarshal, canada, *} on both unmarshal figures
	+ "brand-new-corpus"     adds a legend entry and a bar group to four figures

`benchCorpusTables` pins every string literal in a composite-literal element or
key, at package level (VAR and CONST, every file) and inside functions — 30
tables, including `smallDocs` and `BenchmarkSmall`'s tiny-64B/small-200B/
config-2KB/list-20KB, `BenchmarkStreamShapes`' batch-50KB/tweet-2KB, `corpus`,
`smlCases`, and `BenchmarkMarshalStruct`'s four `opts=` rows, which are the
four that collide into the denominator of every corpus-less marshal bar. A
fixture blob, a `%s` format string and a `b.Fatalf` message are call operands,
not composite-literal positions, so the pinned tables stay readable.

**A `b.Run` INSIDE A METHOD WAS NEVER ENTERED, AND A NON-IDENT RECEIVER WAS
DROPPED IN SILENCE.** `harvestBench` skipped every `FuncDecl` with a receiver,
and inside the ones it did walk it returned early when the `.Run` receiver was
not a plain identifier — no `oddRecv` report either way. So a
`subRunner{b}.sub("jsoniter", ...)` helper adds an X-axis category to both
parse figures at RC=0, and so does `s.b.Run(...)`. Both are reported now;
`bench/` has neither today, and the gate says so out loud rather than by
silence. (The renamed-receiver case `p.Run` was already caught.)

**A CONFIGURATION SWAP UNDER AN UNCHANGED LABEL WAS INVISIBLE TO EVERY GATE
HERE.** Every other mechanism in this repository is about NAMES — which cell a
row lands in, what the legend says, which benchmark a bar is drawn from. None
of them sees a benchmark keep its label and change what it calls:

	bench/shapes_test.go:31  sonic.ConfigStd.Valid -> sonic.Valid, label still "sonic"   RC=0

The sonic column of both published validate figures then measures a different
configuration under the same legend entry, the same X-axis category and the
same benchmark name. This is the marshal `sonic-std`/`sonic` problem made
invisible instead of merely unlabelled.

> **Pointer (2026-08-22, sign-off round):** the sonic COLUMN is the X-axis
> category and nothing else; naming the legend entry beside it attributes half
> of sonic's identity to the axis that holds corpora. This is a FIFTH instance
> of the axis error, beside the four the entry "A label pinned apart from what
> it measures" lists at wrong.md:3516, 3636, 3913 and 4170. See the correction
> at wrong.md:3505. `benchLibraryEntryPoints` pins the
whole selector chain per file, 41 files, so `ConfigStd` dropping out of the
middle is a diff — and the table states as data that `text_test.go` calls
`sonic.Valid` while `shapes_test.go` and `selectivity_test.go` call
`sonic.ConfigStd.Valid`, which is why `map.go` routes `BenchmarkTextOps` to the
undrawn "text" family instead of letting it collide with the published validate
cells.

| mutation | verdict |
|---|---|
| `main.go` `ratioYFloor` 0.5 -> 0.2 | killed — 9 of 10 Y pins red plus the floor test, was RC=0 |
| `parentPrefixes` moves `BenchmarkMarshalIndentRow` out of marshal | killed — 10 mismatch-pin errors |
| the `{unmarshal, citm}` baseline pin set to the other snapshot's answer | killed |
| `parentPrefixes` moves `BenchmarkShapeDecodeMap` out of unmarshal | killed — baseline pins red |
| `bench/shapes_test.go` `"canada" -> "canada2"` | killed — was RC=0 |
| `bench/shapes_test.go` `+ "brand-new-corpus"` | killed — was RC=0 |
| `bench/shapes_test.go` `sonic.ConfigStd.Valid -> sonic.Valid`, label unchanged | killed — was RC=0 |
| a `subRunner{b}.sub(...)` method helper in `bench/` | killed — was RC=0 |
| an `s.b.Run(...)` field receiver in `bench/` | killed — was RC=0 |

**NOT FIXED, and why.**

**The three overstated marshal bars are still drawn, and so is the sonic
legend entry they sit under.** `marshal-ratio.svg` still shows stdlib at
9.6394x, segmentio at 9.4447x and sonic at 7.7818x where like-for-like is
3.4183x, 3.3492x and 2.7596x; `streaming-ratio.svg` still shows sonic at
2.3271x where encode-against-encode is 1.5557x; `unmarshal-ratio.svg` still
shows stdlib at 0.0084x and goccy at 0.0110x, and still spends 61.3% of its
height on those two. The two sonic configurations still share the `sonic`
legend entry on `marshal-*.svg` and `sonic-default-NOT-comparable` is still
drawn.

> **Pointer (2026-08-22, sign-off round):** "legend entry" is the wrong axis; a
> library is an X-axis category. See the correction at wrong.md:3505 and the
> entry "A label pinned apart from what it measures" at the end of this file.

Fixing any of it means renaming benchmark rows so they stop sharing a
cell, which moves bars on four published figures and needs a snapshot and a
quiet machine. Every one of them is pinned instead, by name and by number.

**A reader looking at these figures today should not trust:** any corpus-less
bar on `marshal-ratio.svg`, `streaming-ratio.svg` or `unmarshal-ratio.svg` —
those are the ones in the unlabelled series; the citm column of both unmarshal
figures, whose baseline is decided by run order; and the vertical position of
anything on `unmarshal-ratio.svg`, whose axis is stretched over two cold-start
bars. The parse and validate figures have no colliding baselines at all, and
their bars are what they say they are, with the standing exception that the
`goccy` column of both validate charts is a decode.

**The `-is-a-decode` disclosure still dies in the mapper**, unchanged from the
entry above and for the same reason: the alternative deletes the column.

**`BenchmarkEasyjson`'s six rows are still on no figure**, and the obvious
rename is still the trap the entry above describes — now with a second reason,
since `{unmarshal, twitter, this}` and `{unmarshal, canada, this}` are both in
the 21 shuffle-picked baselines.

**What these gates still do not see:** the values substituted into `%s`/`%d`
verbs and any non-literal `+` operand; whether a harvested name is ever
MEASURED; and — the standing one — anything about whether a NUMBER is right.
Every gate in this repository is about which cell a row lands in, what the
label under it says, which benchmark it is drawn from, what it is divided by,
and where the axis ends. None of them can tell a correct measurement from a
wrong one.

---

## The door beside the one that was closed: a b.Run in a func literal, and a table element that was not a literal

A sign-off on the entry above found six defects, all of them cheap. Four are
gates that could not see a mutation; two are sentences that said the wrong
thing about a published figure.

**THE METHOD DOOR WAS CLOSED AND THE FUNC-LITERAL DOOR BESIDE IT WAS LEFT
OPEN.** `harvestBench` walks `af.Decls` twice: once for `*ast.FuncDecl` with a
receiver, which is the `methodRun` report, and once for `*ast.FuncDecl` without
one, which is the fragment harvest and the `b.Run` count. A package-level `var`
holding a func literal is neither:

	var runExtra = func(b *testing.B, name string, data []byte) { b.Run(name, ...) }

Moving one sub-benchmark of `BenchmarkStreamShapes` into that shape and calling
it from the benchmark body was `go vet` RC=0 and every gate in
`tools/benchchart` RC=0. The control — the same bar written as a plain `b.Run`
— was RC=1 twice: `harvested 148 b.Run call sites, benchRunCallSites says 147`,
and the pinned-name diff. The invisible version puts a `jsoniter` X-axis
category on `streaming-ratio.svg` and `streaming-throughput.svg` measuring
`ours.NewDecoder`. The round that closed the method door wrote the words "adds
sub-benchmarks — and X-axis categories on published figures — that no pin here
can see" and did not look one declaration kind further. Every package-level
`var`/`const` value is now walked for `.Run(` and reported as `litRun`, the way
a dropped receiver is reported as `oddRecv`.

**`tableLits` DROPPED A NON-LITERAL TABLE ELEMENT IN SILENCE**, which is the
mirror image of the dropped receiver it was written beside. It collected
`*ast.BasicLit` out of `cl.Elts` and let a `CallExpr`, an `Ident` or a
`SelectorExpr` fall through the switch with no report. Two mutations of
`bench/shapes_test.go:16`'s `shapeNames`, both gofmt-clean, both `go vet` RC=0,
both every gate RC=0:

	[]string{..., fmt.Sprintf("shape-%s", "brandnew")}
	const extraShape = "shape-brandnew"; []string{..., extraShape}

Either one adds a 13th corpus: a legend entry and a bar group on both validate
figures and 13 new cells on both unmarshal figures — the same damage as the
`+ "brand-new-corpus"` mutation the entry above lists as killed. `tableLits`
now returns those elements rendered with `go/types.ExprString`, and
`benchTableNonLiterals` pins the 34 that `bench/` holds today. Twelve of the 34
are the PAYLOAD half of a table whose label half was already pinned —
`shapes_test.go:30`'s `ours.Valid`, `goccyValidIsADecode` and `json.Valid` sit
beside "ours", "goccy" and "stdlib" — so a rename on the payload side, which
moves no label and changes what the bar under it measures, is now a diff.

> **Pointer (2026-08-22, sign-off round):** "Twelve of the 34" is corrected in
> the entry "Five more doors of the same shape" below — it is not derivable,
> and the boundary the sentence describes gives 25. The claim that a payload
> rename "is now a diff" is corrected in "A label pinned apart from what it
> measures" at the end of this file: the label and the payload were pinned in
> two independently sorted lists, so a payload rename was a diff and a LABEL
> SWAP was not.

**THE `const` CLAIM BESIDE IT WAS IMPOSSIBLE, AND THE REACHABLE `const` CASE
WAS THE ONE NOBODY SAW.** The entry above says tier 3 "read `token.VAR` only,
so a table written as a `const` was invisible by construction", and
`harness_test.go` walks `token.CONST` beside `token.VAR` because of it.
Removing `&& gd.Tok != token.CONST` leaves every gate green: a Go constant's
value is a constant expression and a composite literal is not one, so no corpus
TABLE can be declared in a `const` block and none ever was. What a `const` can
do is supply one ELEMENT of a `var`'s table — the second mutation above — and
that was invisible until now. The walk is kept for the shape of the declaration
list; the claim is corrected here rather than edited there, because the entry
is a record.

**"Seven of the 21" WAS NINE.** `map_test.go`'s `ratioBaselineWinners` comment
listed seven corpora and then added "and the corpus-less marshal and streaming
cells" without moving the number, so the two corpus-less cells were both
excluded from the count and named in the list. Counted off the two maps:
unmarshal `apache_builds`, `citm`, `gsoc-2018`; marshal `""`, `n=16`, `n=64`,
`sorted`, `unsorted`; streaming `""`. Nine. The corpus-less UNMARSHAL cell is
the one that holds still — both snapshots pick
`BenchmarkUnmarshalScanned/ours-Parse+Unmarshal`.

**TWO OF THE THREE README REFERENCES IN `map.go`'s `-is-a-decode` COMMENT WERE
WRONG THE DAY THEY WERE WRITTEN.** All three are new in the round above; the
first, `validate-ratio.svg` at README.md:619, was right. The second put the
goccy prose at 610-619 when it was at 621-630, and the third called
`validate-throughput.svg` "twenty lines lower" when 619 to 642 is twenty-three.
After this round's README edit the set is 631, 633-642 and 654 — still
twenty-three apart — and the `grep` that re-derives all of them is written
beside the numbers.

**README.md NAMED THE WRONG CAUSE FOR THE OUTSTANDING RE-RENDER AND
CONTRADICTED THE TWO PLACES THAT NAME IT RIGHT.** It said `parse-ratio.svg` and
`parse-throughput.svg` "were rendered before the chart mapper began routing
bench/small_test.go's rows into the parse family". The committed pair already
carries `config-2KB`, `list-20KB`, `small-200B` and `tiny-64B` in its legend,
fed by `BenchmarkSmall/*/ours-Parse`, which the `-Parse` operation suffix has
always routed to parse. `{"BenchmarkSmall", "parse"}` rescued the BARE-library
rows: `fastjson` and `minio` on those four corpora, eight cells that classified
as `other` and were drawn nowhere. `map.go:69-72` says exactly that, and so
does the entry above; only the README did not.

**AND THE EIGHT WERE NOT MISSING FROM THE COMMITTED FIGURE. THEY WERE DRAWN AT
ZERO.** The same paragraph said "nothing on the committed pair is wrong for the
rows it was drawn from". `renderThroughput` paints a cell it has no measurement
for as `v = 0`, and all eight differing paths have this shape:

	committed  M158.11,38.372L158.11,38.372L164.35,38.372L164.35,38.372Z
	re-render  M158.11,38.372L158.11,192.55L164.35,192.55L164.35,38.372Z

The snapshot has 1594.68, 826.38, 1122.23, 500.17, 1119.67, 340.57, 854.65 and
174.99 MB/s for them. An unmeasured cell and a measured zero make the same
mark, and **35 of that figure's 60 bars are zero-height today**, 27 after the
re-render. Counted twice, off the SVG and off the snapshot's missing cells,
which agree.

**THREE OF THE FOUR SNAPSHOT-KEYED PIN MAPS HAD NO DEAD-PIN CHECK.** Each of
them walks the snapshots that EXIST and asks for a pin, which catches a new
snapshot with nothing pinned for it. The other direction — a pin naming a
snapshot that is gone — was checked in `TestTheChartedAxesAreThePinnedOnes`
alone. Measured: moving `compare-2026-08-07.json` out of `docs/bench` produced
5 dead-pin reports, all of them `chartedAxes`, one per family, while
`corpuslessCollisionWinners`, `corpuslessRatioOperationMismatches` and
`ratioBaselineWinners` kept 15, 8 and 21 entries that can never run again, in
silence. With the shared `noDeadSnapshotPins` helper the same move produces 8
reports.

**`benchchart` PRINTED `wrote 8 families` WHILE WRITING 10 FILES FOR 5.**
`len(rows)` is every family `classify` produced — `other`, `text` and `index`
included, none of which is drawn. A render that skipped a charted family
entirely would have printed 8 just the same. It prints
`wrote 10 files for 5 of 5 charted families` now, counting the files it
actually saved.

**What these gates still do not see.**

**59 of the 92 colliding charted cells carry only a count.** 92 cells collide in
both committed snapshots — unmarshal 52, marshal 32, streaming 8. 15 are pinned
by name as corpus-less winners and 21 as ratio baselines, and 3 of those are the
same cell (`{unmarshal, "", this}`, `{marshal, "", this}`, `{streaming, "",
this}`), so 33 are held by name and **59 by nothing but `pinnedCollisions`'
aggregate 52/32/8**. A count does not move when a cell changes hands. Measured:
swapping the file positions of `BenchmarkUnmarshalAny/twitter/sonic` (924,117
ns) and `BenchmarkShapeDecodeMap/twitter/sonic` (1,174,365 ns) inside
`compare-2026-08-08.json` is RC=0 through every gate in `tools/benchchart` and
moves 1 of 149 `<path>` elements on `unmarshal-ratio.svg` and 1 of 126 on
`unmarshal-throughput.svg`.

> **Pointer (2026-08-22, sign-off round):** it is 13 of 13; the derivation
> below uses UnmarshalAny-vs-ShapeDecodeMap as the definition of "mix" and the
> corpus-less cell does not match it while still being one of them. Corrected
> in the entry "Five more doors of the same shape" below, under "The numbers
> that are not derivable from what they count".

**12 of the 13 colliding `{unmarshal, *, sonic}` cells mix two sonic
configurations.** `bench/unmarshal_test.go:41` calls `sonic.Unmarshal`, the
default configuration; `bench/shapes_test.go:59` calls
`sonic.ConfigStd.Unmarshal`. Both are labelled `sonic`, both feed the same
cells, and which one is drawn is decided per corpus by file order. From
`compare-2026-08-08.json`:

	corpus          default (UnmarshalAny)  ConfigStd (ShapeDecodeMap)  drawn
	apache_builds          183,251                  244,125             ConfigStd
	github_events           78,591                  107,601             default
	twitter                924,117                1,174,365             ConfigStd

1.37x between the two halves of the `github_events` bar. It also flips between
snapshots: `github_events` drew ConfigStd's 103,204 in `compare-2026-08-07.json`
and the default's 78,591 in `compare-2026-08-08.json`, a 1.31x move with no code
change. `benchLibraryEntryPoints` holds both halves as data — `sonic.Unmarshal`
under `unmarshal_test.go` and `sonic.ConfigStd.Unmarshal` under
`shapes_test.go` — and nothing joins either to the label. The comment beside
that table and the entry above name the *Valid* and the *Marshal* instances of
this shape and not the *Unmarshal* one, which is the one that is DRAWN.

| mutation | verdict |
|---|---|
| a package-level `var runExtra = func(b *testing.B, ...) { b.Run(...) }` in `bench/` | killed — was RC=0 |
| `shapeNames` gains `fmt.Sprintf("shape-%s", "brandnew")` | killed — was RC=0 |
| `shapeNames` gains a `const extraShape` identifier | killed — was RC=0 |
| `compare-2026-08-07.json` moved out of `docs/bench` | 8 dead-pin reports, was 5 |
| two `{unmarshal, twitter, sonic}` rows swapped inside the snapshot | **NOT killed** — RC=0, and 2 paths move |

**Not fixed, and why.** The 59 count-only cells and the two sonic
configurations both need the colliding rows to stop sharing a cell, which
renames benchmarks and moves bars on published figures. The parse re-render is
still owed and still needs a quiet machine — this session ran no benchmarks and
re-rendered only into a scratch directory. `renderThroughput` still cannot tell
an unmeasured cell from a measured zero, and giving it a way to would move bars
on all five throughput figures.

## Five more doors of the same shape, and two guarantees the tree shipped without

A review of the entry above found five more positions the source gates walk
past in silence, and four numbers that are not derivable from what they claim
to count. All five were reproduced here before anything was changed. They are
the same defect the last two rounds were about: a shape the harvest cannot read
is skipped rather than reported, and a skip looks exactly like a clean tree.

**Every mutation below was gofmt-clean, `cd bench && go vet` RC=0, and RC=0
through all four gates in `tools/benchchart` before this round.** Each moves or
adds a bar on a figure README.md embeds.

**A `b.Run` REACHED AS A VALUE IS IN NO CALL POSITION, AND EVERY CHECK STARTED
FROM A CALL.** `harness_test.go`'s harvest opened with

	sel, ok := ce.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Run" { return true }

so `oddRecv`, `methodRun` and `litRun` all begin at a `*ast.CallExpr` whose
`Fun` is a selector. A method VALUE is not one. Measured on
`bench/stream_test.go:175`, two forms:

	run := b.Run; run(s.name+"/jsoniter", …)                    was RC=0, now RC=1
	runExtraShape(b.Run, s.name+"/jsoniter", data) + a helper   was RC=0, now RC=1
	control: the same bar written as a plain b.Run              RC=1, both

The control is RC=1 for a reason the two green forms do not reach: `harvested
148 b.Run call sites, benchRunCallSites says 147`, plus the pinned-name diff.
`benchRunCallSites` stayed 147 in both green cases. A `jsoniter` X-axis
category appears on `streaming-ratio.svg` and `streaming-throughput.svg`
measuring `ours.NewDecoder` — word for word the damage `litRun`'s own error
message says it prevents, and `docs/verification.md` shipped the sentence "A
`.Run` the harvest cannot enter is reported rather than skipped" over it. Now
every `*ast.SelectorExpr` named `Run` that is not the `Fun` of a `CallExpr` is
reported as `valueRun`; both forms are RC=1, and `bench/` has none today.

**THE VALUE HALF OF A KEY-VALUE ELEMENT REACHED NEITHER RETURN OF `tableLits`.**
`case *ast.KeyValueExpr:` read `v.Key` and dropped `v.Value` — for a map and
for a keyed struct literal alike. In a map the key is the LABEL and the value
is the DOCUMENT, so the drop covered exactly the swap a label cannot show.
Measured on `bench/small_test.go:20`, `"tiny-64B": tinyDoc` with `var tinyDoc`
a ~550-byte document: RC=0, including `cd bench && go test`. Editing the
document in place, `"tiny-64B": ` + a longer literal, was RC=0 too. The
`tiny-64B` legend entry on `parse-ratio.svg`, `parse-throughput.svg` and
`validate-throughput.svg` then measures a different document with no label
moving. This contradicted the round's own invariant, in the comment
directly above the function: "AND A TABLE ELEMENT THAT IS NOT A LITERAL IS
REPORTED, NOT DROPPED". The `oddRecv` mirror was fixed in the ELEMENT position and re-created
in the KEY-VALUE position beside it.

**AND A NON-STRING BASIC LITERAL WAS DROPPED THE SAME WAY, WHICH IS A CORPUS.**
`case *ast.BasicLit:` collected `token.STRING` and let every other kind fall
out of the switch with no report. `bench/maps_test.go:49`'s
`[]int{4, 16, 64, 256}` is `n=4`, `n=16`, `n=64` and `n=256` — four of the ten
legend entries on `marshal-ratio.svg` and `marshal-throughput.svg`, and four of
`ratioBaselineWinners`' pinned cells. Measured: `256 -> 512` was RC=0 through
all four gates. `readme_test.go`'s `{100, 1000, 10000}` are `n=100`/`n=1000`/
`n=10000` on the parse and streaming figures, and `selectivity_test.go`'s
`depths` and `selWidths` are the `d%d` and `w%d` segments.

`tableLits` now has one rule for every position — a string literal is a label
in `benchCorpusTables`, everything else is source text in
`benchTableNonLiterals` — and the only thing reaching neither is a nested
composite or func literal, which `ast.Inspect` enters on its own. **Counting
boundary:** `benchTableNonLiterals` went from 12 keys and 34 entries to 37 keys
and 150 entries; 17 of those keys also carry a `benchCorpusTables` entry, and
73 of the 150 sit under such a key.

**A TABLE CAN BE BUILT INSTEAD OF DECLARED, AND EVERY PIN READ DECLARATIONS.**
`tableLits` walks composite literals; nothing walked an assignment. Appended to
`bench/shapes_test.go`:

	func init() { shapeNames = append(shapeNames, "brandnew") }

RC=0 through gofmt, `go vet`, `cd bench && go test` and all four gates. It adds
a 13th corpus to `shapeNames`, which is the damage the entry above derives for
its own two `shapeNames` mutations — a legend entry and a bar group on both
validate figures, 13 new cells on both unmarshal figures — and those two rows
of its table are marked **killed**. The shape they kill is an ELEMENT of the
declaration; this is not one.

**`bench/` already contained one such write, and it is not a mutation.**
`small_test.go`'s `init` puts a ~2 KB config document and a ~20 KB list into
`smallDocs` under the keys `config-2KB` and `list-20KB`. The map has four
corpora; the `small_test.go:smallDocs` pin has named two since the day it was
written. Both of the unnamed two are legend entries on `parse-ratio.svg`,
`parse-throughput.svg` and `validate-throughput.svg`. They survived only
because `BenchmarkSmall`'s own local table names all four, which is luck and
not a gate. `benchTableWrites` pins writes whose target is rooted at a
package-level `var` and whose shape can carry a table — an `append`, an index
assignment, or a composite literal. A plain scalar assignment cannot carry one
and is not reported, which is why the benchmark sinks (`sinkF`, `sinkB`,
`sinkN2` — 40 assignments across eight files) stay out.

**`benchLibraryRoots` WAS AN ALLOWLIST NOTHING CHECKED.**

	i := strings.IndexByte(c, '.')
	if i < 0 || !benchLibraryRoots[c[:i]] { return true }

A root that is not in the map is not a finding, it is nothing — the same
silent-skip shape as the two closed in the entry above, one level further out —
and nothing compared the map against what `bench/` imports. Three JSON
libraries were imported and measured with no root: `jsonv2` (`encoding/json/v2`,
the whole of `bench/jsonv2_test.go`, which had **no `benchLibraryEntryPoints`
row at all**), and `jlexer`/`jwriter`, easyjson's generated lexer and writer.
`TestEveryImportInBenchIsClassified` now walks every import in `bench/` — **37
distinct identifiers**, counting one per binding name and not per import
statement, so `json` and `stdjson` are two and both name `encoding/json` — and
requires each to be in `benchLibraryRoots` (18) or in `benchNonLibraryImports`
(19) with a reason, in both directions.

### The numbers that are not derivable from what they count

**"12 of the 13 colliding `{unmarshal, *, sonic}` cells mix two sonic
configurations" (wrong.md:4356; it was 4309 before the pointers were added
above it, so the sentence moved 47 lines and not the 36 first written here)
IS 13 OF 13.** Classifying every row of both
committed snapshots and grouping by `{family, corpus, library}`: 17
`{unmarshal, *, sonic}` cells, 13 of them colliding, in `compare-2026-08-07`
and `compare-2026-08-08` alike. The 13th is the corpus-less one, and its two
parents are `BenchmarkUnmarshalStruct/sonic` (`bench/struct_test.go:95`,
`sonic.Unmarshal`, the default configuration) and
`BenchmarkColdStartUnmarshal/sonic` (`bench/coldstart_test.go:38`,
`sonic.ConfigStd.Unmarshal`) — the same two configurations, in the same cell.
`corpuslessCollisionWinners` pins ColdStart as the winner in both snapshots, so
the ConfigStd row is drawn and the default-config row is discarded; that bar is
the `sonic` column of `unmarshal-ratio.svg` and `unmarshal-throughput.svg`. The
derivation used UnmarshalAny-vs-ShapeDecodeMap as the definition of "mix",
which the corpus-less cell does not match while still being one of them.

**"Twelve of the 34" (wrong.md:4249; it was 4216 before the pointers were
added above it, so the sentence moved 33 lines and not the 22 first written
here) IS NOT DERIVABLE, AND THE BOUNDARY IT
NEEDED WAS 25.** 34 was exact: the old `benchTableNonLiterals` held 12 keys and
34 entries. Twelve reproduces only by counting the three shared entries in each
of the four keys whose values are `{goccyValidIsADecode, json.Valid,
ours.Valid}` — `BenchmarkArrayDepthValid`, `BenchmarkDepthValid`,
`BenchmarkShapeValid` and `TestTheDepthFixturesAreTheSizesTheRecordQuotes` —
which is 4x3 and says nothing about the other eight keys. The comment beside
the table in `harness_test.go` (at :792-796 before this round rewrote it) named
a different set of three examples, which is 8. Counting every payload entry sitting under a key that also has a
`benchCorpusTables` entry — the boundary the sentence describes — gives **25**
of the 34, across nine keys. The same count on the table as it stands now is 73
of 150 across 17 keys.

**THE ZERO/UNMEASURED COLLISION IS NOT ONLY IN `renderThroughput`.** The entry
above scopes it to that function; `renderRatio` has it in its own form.
`main.go:271-273` appends `0` for a missing cell onto a stack anchored at 1.0,
and a measured ratio of exactly 1.0 makes the same mark, because
`vals = v - 1.0`. Counted off the committed SVGs, `<path>` elements with four
points all at one Y, denominator = series x categories:

	figure                bars  zero-height   `this` at parity   unmeasured
	parse-ratio.svg         60           45                 10           35
	unmarshal-ratio.svg    102           39                 17           22
	marshal-ratio.svg       70           29                 10           19
	validate-ratio.svg      60           21                 12            9
	streaming-ratio.svg     24           14                  3           11

148 of 316 bars on the five ratio figures are that mark and 52 of them are the
reference line, so **96 unmeasured cells are drawn as parity** on figures whose
subtitle reads "1.0 = this library". On `parse-ratio.svg` the 35 are exactly
the seven corpora that are not twitter, citm or canada, times the five
libraries that are not `this`. A measured ZERO is a different mark on a ratio
chart — `v = 0` gives `vals = -1.0`, a full-height bar clipped at the log floor
— so the collision here is between UNMEASURED and PARITY, which is the one that
is 96 bars wide.

> **Correction (2026-08-22, sign-off round): there is no full-height bar and no
> clipping — the figure does not render at all.** Measured through the real
> `buildRatioPlot` and the real `p.Save`, one measured zero in the family:
> `v = 0` gives `vals = -1.0`, the stacked bar's data minimum is 0,
> gonum/plot@v0.17.0 `plot.go:130` lowers `p.Y.Min` from 0.5 to 0, and `p.Save`
> then PANICS — "Values must be greater than 0 for a log scale.",
> `axis.go:589` on this path, the same text as `axis.go:199`. Controls in the
> same run: an all-measured family and one with an unmeasured cell both saved,
> both with `Y.Min` still 0.5. (This sentence carried two byte counts, 2911 and
> 3448; they are withdrawn — see the note under "The three corrections this
> round owes the record".) The CONCLUSION above is unaffected —
> the collision that is 96 bars wide is between UNMEASURED and PARITY — but the
> mechanism it rests on is false: a measured zero on a ratio chart is not a bar,
> it is a crash. What a measured zero does silently is on the THROUGHPUT
> renderer, and there is one live today: see the entry "A label pinned apart
> from what it measures" at the end of this file.

**`docs/roadmap.md`'s closed-table preamble carried three ungated numbers, two
of them contradicting the gated block twenty lines below.** The block
`docs_counts_test.go` checks is exact. The prose above it said, in the present
tense, that wrong.md "carries **72** `##` entries, of which about **46** record
a killed idea", and the paragraph below it said "walking all **45**" — a number
that matches nothing that was ever counted. This is the section whose whole
thesis is that these numbers rotted twice. The two historical figures are now
dated as historical and the 45 is replaced by a pointer to the gated block, so
there is one live number and it is checked.

> **Correction (2026-08-22, sign-off round): "matches nothing that was ever
> counted" is false — 45 matches wrong.md:3191,** "68 `##` entries, ~45
> recording a killed idea, 22 rows", which is this file's own earlier count of
> the same thing. The roadmap's replacement wording is narrower and true; the
> paraphrase above overstates it. And "the two historical figures are now dated
> as historical" is no longer the resolution: 72/46/21 and 68/~45/22 cannot both
> be true, and neither is derivable from any commit. See "A label pinned apart
> from what it measures" at the end of this file.

| mutation | verdict |
|---|---|
| `run := b.Run; run(…)` in `bench/stream_test.go` | killed — was RC=0, `benchRunCallSites` still 147 |
| `runExtraShape(b.Run, …)` + a helper taking `func(string, func(*testing.B)) bool` | killed — was RC=0 |
| `smallDocs["tiny-64B"]` re-pointed at a `var tinyDoc` | killed — was RC=0 |
| `smallDocs["tiny-64B"]`'s document edited in place | killed — was RC=0 |
| `func init() { shapeNames = append(shapeNames, "brandnew") }` | killed — was RC=0 |
| `BenchmarkMarshalMap`'s `[]int{4, 16, 64, 256}` -> `{4, 16, 64, 512}` | killed — was RC=0 |
| a JSON library imported under a root absent from `benchLibraryRoots` | killed — `jsonv2`, `jlexer`, `jwriter` were in that state |

**Not fixed, and why.**

**The 96 unmeasured-as-parity bars are still drawn**, and so are the 35 on
`parse-throughput.svg` the entry above records. Giving either renderer a way to
tell an absent cell from a real one moves bars on all ten published figures and
needs a re-render on a quiet machine; this session ran no benchmarks and
rendered nothing into `docs/figures`.

**The two sonic configurations still share the `sonic` X-AXIS CATEGORY on both
unmarshal figures**, and the corpus-less bar is still ColdStart's ConfigStd row
with `BenchmarkUnmarshalStruct`'s default-config row discarded. Separating them
renames benchmarks, which moves bars.

> **Correction (2026-08-22, sign-off round):** this sentence said "legend
> entry" when it was written, which is the axis this file had already corrected
> for itself at wrong.md:3382 one entry earlier. A library is an X-axis
> category; the legend holds corpora. Corrected in place here because the
> sentence names a state of the tree rather than a measurement; the other
> instances, at wrong.md:3636, wrong.md:3913 and wrong.md:4170, and in
> `tools/benchchart/map.go`, carry pointers.

**What a pinned expression EVALUATES to is still unread.**
`fmt.Sprintf("shape-%s", x)` is pinned as that expression and not as the corpus
it produces; `smallDocs["config-2KB"] = cfg` is pinned as that text and not as
the document `cfg` holds; a `const` whose value changes under an unchanged
identifier still moves a bar with the pin green. All three would mean
type-checking `bench/`, which means building it, which is the one thing these
gates exist to avoid.

**A `b.Run` reached through an interface method set would still be invisible.**
`valueRun` reports a syntactic `X.Run` outside call position; a value obtained
from a method set through an interface is neither. `bench/` has no such shape,
and saying so is the whole of the coverage there.

> **Correction (2026-08-22, sign-off round): false, and false in both
> directions.** Measured in one gofmt-clean, `cd bench && go vet` RC=0 build
> appended to `BenchmarkSmall`: an interface VARIABLE (`var r runner = b;
> r.Run(…)`), an interface PARAMETER (`func sub(r runner, …) { r.Run(…) }`), an
> EMBEDDED `*testing.B` field (`wrapB{b}.Run(…)`) and the METHOD EXPRESSION
> `(*testing.B).Run(b, …)` — all four came back RED from `oddRecv` in the same
> run, because the receiver in each is either a plain identifier that is not a
> `*testing.B` or not an identifier at all. The position that WAS invisible is
> the receiver named `t`, which this bullet does not mention. See "A label
> pinned apart from what it measures" at the end of this file.

## A label pinned apart from what it measures, and the axis this file corrected once and then wrote wrong three more times

2026-08-22, the sign-off round after the one above. Nothing was benchmarked and
nothing was rendered into `docs/figures`; every measurement here is a source
mutation, a gate exit code, or a count taken off the committed artifacts.

**A LABEL AND ITS PAYLOAD WERE PINNED SEPARATELY, WHICH IS PINNING NEITHER.**
`tableLits` sent a positional composite-literal element that is a string to
`out` (`benchCorpusTables`) and its non-string sibling to `odd`
(`benchTableNonLiterals`), and both lists are sorted and deduped
INDEPENDENTLY. Only `*ast.KeyValueExpr` ever kept `key: value` together. So
exchanging two labels over their functions left both lists byte-identical.
Measured at `bench/shapes_test.go:30-33`, `"sonic"` and `"goccy"` swapped over
`sonic.ConfigStd.Valid` and `goccyValidIsADecode`: gofmt-clean, `cd bench &&
go vet` RC=0, and all four gates in `tools/benchchart` RC=0. On re-render
`validate-ratio.svg`'s `sonic` column would carry goccy's decode numbers —
including the 1031x gsoc-2018 bar that sets that figure's `Y.Max` — and
README.md's sentence that the `goccy` series is a DECODE would point at the
wrong column. **Twenty-four** pinned tables held both halves; three of them
were already paired, because their elements are key-value pairs and only
`*ast.KeyValueExpr` was ever kept together. **The other twenty-one were
unpaired**, `sml_rows_test.go:smlCases` among them, and its three entries are
X-axis categories on four figures.

> **Correction (2026-08-22, the sign-off round after this one): this paragraph
> said seventeen and fourteen, `harness_test.go:524` said "NINE of the
> seventeen", and `docs/verification.md:224-225` shipped "Nine of the
> seventeen" into reference documentation — three numbers for one quantity, and
> none of them the tree's.** Intersecting the keys of the two pinned maps:
> `benchCorpusTables` has 30 keys, `benchTableNonLiterals` 44, and **24** keys
> are in both. Three of those are already paired, so 21 were unpaired and 18
> carry a `"label": payload` pin now. All four places are corrected.

The label is now found from the row's own elements before any payload is
emitted, and every payload of that row is pinned under it — the shape a
key-value element always had. A row whose elements are all strings is a list of
corpus names, has no payload, and gets no prefix. Two neighbouring positions
had to close with it, and neither would have:

- a payload that is a FUNC LITERAL. `types.ExprString` renders every one of
  them as `(func(d []byte) bool literal)`, so `"sonic": (func literal)` beside
  `"goccy": (func literal)` is the same swap made invisible one position over.
  Six of `bench/`'s tables are rows of func literals. They are rendered with
  `go/printer` instead, whitespace collapsed to one line. Red probe: the same
  swap inside `BenchmarkShapeDecodeMap`, whose four payloads are all func
  literals — RC=1.
- a payload that is a NESTED COMPOSITE LITERAL. `ast.Inspect` enters it and its
  own key-value elements are pinned, deduped across the whole table — so
  `{"opts=validate", ours.Options{SortMapKeys: true, ValidateStrings: true}}`
  becoming `ours.Options{SortMapKeys: true, EscapeHTML: true}` left the pinned
  set `{EscapeHTML: true, SortMapKeys: true, ValidateStrings: true}` unchanged,
  because `opts=both` still carries both. That is word for word the swap
  `benchTableNonLiterals`' own comment claims to have closed. Red probe: RC=1
  now.

**A `b.Run` UNDER THE RECEIVER NAME `t` WAS SKIPPED BY NAME.** The harvest
counted `.Run` on the identifier `b` and silently skipped it on `t`, so that
`bench/`'s one genuine subtest (`crosslib_test.go:69`) would not be reported.
A name is not a type. Inside `BenchmarkSmall`:

	t := b
	t.Run(name+"/jsoniter", func(b *testing.B) { … ours.Parser … })

is gofmt-clean, `cd bench && go vet` RC=0, all four gates RC=0, and
`benchRunCallSites` still **147** — while classifying to
`{parse, tiny-64B, jsoniter}`: a new `jsoniter` X-axis category on both parse
figures, measuring THIS library. The receiver is now judged by the type its
name is DECLARED with, over the FuncDecl and every func literal inside it — a
`*testing.B` parameter under any name is counted, a `*testing.T` parameter is a
subtest and exempt, a `*testing.T` parameter whose name is reassigned anywhere
in the body is reported, and everything else is reported. `runSites` is still
147 on the clean tree and `oddRecv` is still empty.

The file's own not-fixed list said the remaining hole was "a `b.Run` reached
through an interface method set". Measured, in one build: an interface
variable, an interface parameter, an embedded `*testing.B` field and the method
expression `(*testing.B).Run` are **all four RED already**, and were before
this round. The one silent position was `t`, and it was named nowhere. The
method-expression report also rendered as the bare text `()`, because
`selectorChain` returns "" for a receiver that is not rooted at an identifier;
it falls back to `types.ExprString` now.

**`benchTableWrites` RECOGNISED THREE SPELLINGS AND CALLED IT A CLASS.** It
took an `append(…)` right-hand side, a composite-literal right-hand side, or an
`*ast.IndexExpr` left-hand side, each rooted at a package-level var, and it
walked `*ast.FuncDecl` only. Five mutations, every one gofmt-clean and
`cd bench && go vet` RC=0, every one RC=0 through all four gates before this
round and RC=1 after it:

| mutation | what it does to a published figure |
|---|---|
| `overwrite(smallDocs)` with `func overwrite(m map[string]string) { m["config-2KB"] = m["list-20KB"] }` | the table reached through a PARAMETER; `config-2KB` silently becomes the 20 KB list on three figures |
| `func init() { shapeNames = shapeNames[:11] }` | a SliceExpr right-hand side; drops `canada` from four benchmarks — the damage the `append` mutation is already recorded as killing |
| `smallDocs = buildDocs()` | a plain CallExpr right-hand side; all four small corpora become `{"ok":true}` |
| `var _ = func() bool { shapeNames = append(shapeNames, "brandnew"); return true }()` | a write in a package-level VAR INITIALISER, which is an `*ast.GenDecl` and not a function declaration |
| `delete(smallDocs, "tiny-64B")` | `delete`, `clear` and `copy` were invisible entirely |

Whether a write can carry a table is now answered from the DECLARATION of the
target — a package-level var whose type or initialiser is a map, a slice or an
array — and not from the spelling of the right-hand side, so every write rooted
at one is reported however it is written. An index write, `delete`, `clear` or
`copy` through a map- or slice-typed PARAMETER is reported too, and
package-level var initialisers are walked beside function bodies. A scalar
target is still not reported: 40 `sinkF = v` benchmark sinks stay out, because
a scalar cannot hold a corpus. The clean tree gains exactly one pin from all of
this — `copy(p, r.src[r.off:])` in `huge_test.go`'s repeatReader, where `p` is
the `io.Reader` buffer and names no corpus — pinned rather than filtered, for
the same reason the fragment tiers pin their noise.

**THE TABLE PINS WERE KEYED BY BARE FUNCTION NAME, AND `init` IS THE ONE NAME
GO LETS A PACKAGE REPEAT.** `bench/` has three: `small_test.go:25`,
`sml_gen.go:11`, `simdjson_gen.go:11`. Measured with a table in two of them:
under the old key the gate reported **one** finding and the other's entries
vanished with no message; under `file.go:func` it reports both.
`h.tableWrites`, written the same round as the other two, was already keyed
that way. All three are now. All 30 keys in `benchCorpusTables` and all of
`benchTableNonLiterals` were re-derived and re-pinned as `file.go:name`;
`benchTableNonLiterals` went from 37 keys to 44, because the pairing reaches
seven tables whose payloads produced no entry at all before, and
`benchTableWrites` went from 1 key to 2. Eighteen of the twenty-one unpaired
tables carry a `"label": payload` pin now; the other three —
`stream_test.go:BenchmarkStreamEncode`, `stream_test.go:ndjson` and
`fair_marshal_test.go:TestEncodersAgree` — hold their payloads in rows with no
string literal at all, so there is nothing to pair them with, and they keep the
struct-field pins they had.

**Those three are legend or axis entries for nothing, which is why nothing can
be paired with them.** Two of them, `BenchmarkStreamEncode` and `ndjson`, pin
`{"alpha", "beta", "gamma"}` — the `Tags` field of an `srow{…}` fixture — while
the X-axis categories those benchmarks actually draw are `run("ours", …)`,
`run("stdlib", …)`, `run("goccy", …)` and `run("sonic", …)`, which are CALL
ARGUMENTS and sit in no composite literal, so `benchCorpusTables` never sees
them. The third, `TestEncodersAgree`, pins `{"ours", "goccy", "sonic",
"sonic-std"}` from a `[]string{…}` that orders four `t.Logf` lines in a Test,
against payloads that are the three fields of a `doc{S: …, N: …, U: …}` literal
elsewhere in the same body. In all three the two halves are in different
composite literals and neither half is on a figure.

**THE IMPORT MAPS WERE KEYED ON THE LAST PATH SEGMENT, WHICH IS NOT THE
IDENTIFIER.** `math/rand/v2` binds `rand`; `"v2"` is what
`benchNonLibraryImports` carried. So `rand` — written at `bench/b_test.go:19` —
was in neither map and reported by nothing, and `"v2"` was a wildcard exemption
over every unaliased `/vN` module path. Two measurements:

	rand "math/rand/v2"                     the no-op alias Go already implies
	                                        OLD: RC=1, twice over
	                                        NEW: RC=0
	"github.com/klauspost/cpuid/v2", used   an unclassified library under /vN
	                                        OLD: RC=0 — the wildcard
	                                        NEW: RC=1

The identifier is now taken from the path with a `vN` final segment skipped.
`"v2"` became `"rand"`; the map still holds 19 entries against 18 roots, 37
identifiers in all.

### The three corrections this round owes the record

**"a full-height bar clipped at the log floor" (wrong.md, the ratio-collision
entry) IS FALSE.** Run through the real `buildRatioPlot` and the real `p.Save`
with one measured zero in the family: `Y.Min` drops from 0.5 to 0 at
gonum/plot@v0.17.0 `plot.go:130`, and `p.Save` PANICS — "Values must be greater
than 0 for a log scale.", reached at `axis.go:589` on this path, the same text
as `axis.go:199`. Controls in the same run: all-measured saved, and one with an
unmeasured cell saved, both with `Y.Min` still 0.5. No clipping, no bar, no
figure.

> **Correction (2026-08-22, the sign-off round after this one): the two byte
> counts these controls carried — 2911 for all-measured and 3448 for one
> unmeasured cell — are withdrawn.** The pair is structurally impossible in
> that direction. Taking a measured cell OUT of a family cannot make the SVG
> larger: the path count is identical either way, because an absent cell is
> drawn as a parity bar, and the only thing that can move is `Y.Max`, which can
> only shrink. Swept across 1830 shape × footnote-length combinations the delta
> ran in [−514, 0] and was never positive, and neither 2911 nor 3448 appeared
> anywhere in the sweep. The fixture that produced them was not kept, so they
> cannot be republished. **What the controls establish is unchanged and is not
> a byte count**: both saved, and `Y.Min` stayed at 0.5 in both — which is the
> whole of the comparison the panic result rests on. The panic itself is
> reproduced and stands: `Y.Min` 0.5 → 0 at `plot.go:130`, `p.Save` panics with
> "Values must be greater than 0 for a log scale.", reached at `axis.go:589`. The conclusion the sentence supports — that the 96-wide
collision is UNMEASURED against PARITY and not against a measured zero — is
right, and the mechanism it gave for it is not.

**"the two sonic configurations share the `sonic` LEGEND ENTRY" NAMES THE WRONG
AXIS, AND THIS FILE HAD ALREADY CORRECTED ITSELF ON EXACTLY THAT ONE ENTRY
EARLIER.** `main.go:298` is `p.Legend.Add(corpus, bar)` and `main.go:311` is
`p.NominalX(libOrder...)`: the legend holds CORPORA, the X axis holds
libraries, on both renderers. The correction at wrong.md:3382 says so in those
words, and the next entry wrote "legend entry" again. Uncorrected instances
were at wrong.md:3516, wrong.md:3636, wrong.md:3913 and wrong.md:4170, and in
shipped
code documentation at `tools/benchchart/map.go:33`. All four now say X-axis
category or carry a pointer to this entry.

> **Pointer (2026-08-22, sign-off round): there was a FIFTH, and this list is
> the thing that hid it.** "a different configuration under the same legend
> entry, the same X-axis category and the same benchmark name" — the
> configuration-swap entry, now at wrong.md:4133 — was not in the four, and an
> enumeration that reads as exhaustive is the reason nobody looked again. It
> carries a pointer of its own now. No shipped reference document has ever
> carried the error, and `tools/benchchart/harness_test.go` and
> `tools/benchchart/map.go` are correct.

**"45 … matches nothing that was ever counted" IS FALSE.** It matches
wrong.md:3191 — "68 `##` entries, ~45 recording a killed idea, 22 rows" — this
file's own earlier count of the same thing. `docs/roadmap.md`'s replacement
wording is narrower and true; the paraphrase overstated it.

### Two counts that cannot both be true, and are not recoverable

`docs/roadmap.md` says the closed-table pass counted **72** `##` entries, about
**46** recording a killed idea, and **21** rows. wrong.md:3191 says **68**,
**~45**, **22**. Both files only grow, so a state with more entries cannot have
fewer rows: (72, 21) cannot follow (68, 22).

Neither pair is derivable from a commit. Walking every commit that touched
`docs/wrong.md`: the entry count runs 4 → 65 at HEAD and the roadmap's closed
table is 10 rows there; the tree today is 76 entries, this one included, and 33
rows. **No commit ever had 68 or 72 entries.** Both pairs describe uncommitted
intermediate states of this same working tree, taken in different sessions.

The roadmap's own resolution was to date its pair as historical fact. That is
not a resolution — it makes one of two irreconcilable numbers authoritative by
formatting. Neither is restated as fact in either file, and the gated block
(76 / loss-worded / 33, read out of the files by `docs_counts_test.go`) is the
only live count.

> **Correction (2026-08-22, the sign-off round after this one): "8 → 65" is
> 4 → 65, the gated block is 76 and this paragraph said 75, and
> "unrecoverable" was overstated — the ENTRY COUNTS reconstruct exactly.** Both
> uncommitted mid-file insertions into `docs/wrong.md` add zero `##` headings,
> so the eleven entries this tree has beyond HEAD's 65 sit in the appended tail
> in order, and truncating the file at a heading walks back through every
> intermediate count:
>
>	**68 entries = HEAD + the first three appended**, `docs/wrong.md`
>	truncated before line 3144.
>	**72 entries = HEAD + the first seven**, truncated before line 3941.
>
> `wrong.md:3191`, the sentence that says 68, sits inside the **69th** entry
> (which begins at 3144) — 68 is exactly the count immediately before its own
> heading was appended, which is what a count written while an entry is being
> drafted looks like. The roadmap's closed table has checkpoints at 10, 11, 21,
> 27, 31 and 33, so **21 is one of them and 22 is not**: 22 can only be a
> mid-pass state one row into the six-row pass that ended at 27.
>
> **Only the PAIRING is unrecoverable** — which count went with which row
> total in which session. Exhausted without a result: the reflog, `git fsck
> --dangling` (57 dangling commits, none above 65 entries), `ORIG_HEAD`,
> stashes, the index, the nvim undo directory, `docs/plans/`, sibling
> repositories, and opencode's stores including two shadow git directories,
> which top out at 65 entries and 10 rows.

### A measured zero drawn as an unmeasured cell, live, on a published figure

`renderThroughput` writes `v = 0` for a cell that is absent and `v = c.mbps`
for a cell that is present, so a benchmark that never called `b.SetBytes` draws
the same zero-height bar as one that was never run. There is one on the
committed `unmarshal-throughput.svg` today: `BenchmarkColdStartUnmarshal` sets
no bytes, and `corpuslessCollisionWinners` pins it as the winner of
`{unmarshal, "", *}`. Classifying every row of both committed snapshots:

	snapshot                   measured-zero charted cells   never-measured
	compare-2026-08-07.json    1   {unmarshal, "", sonic}    22
	compare-2026-08-08.json    3   {unmarshal, "", goccy}    22
	                               {unmarshal, "", sonic}
	                               {unmarshal, "", stdlib}

All in the unmarshal family, all from `BenchmarkColdStartUnmarshal`, all drawn
identically to the 22 cells in the same family that were never measured at all.
No other charted family has one. This is the throughput half of the collision
the entry above scoped to the ratio renderer, and unlike the ratio half it is
not a crash — it is a bar a reader cannot tell from an absence.

**96 IS THE COUNT ON THE COMMITTED FIGURES AND NOT ON THE TREE.** Counted off
the committed SVGs, `<path>` elements whose four points share one Y:
45 + 39 + 29 + 21 + 14 = 148, of which 52 are the `this` reference column, so
96 unmeasured-as-parity. Re-deriving the same rows from the snapshots:

	figure               committed   HEAD's mapper   the tree's mapper
	parse-ratio.svg          35            35              27
	unmarshal-ratio.svg      22            22              22
	marshal-ratio.svg        19            19              19
	validate-ratio.svg        9             9               9
	streaming-ratio.svg      11            11              11
	total                    96            96              88

Both committed snapshots give the same numbers, so the spread is the mapper and
not the data. Only the parse row moves, and only under the uncommitted
`{"BenchmarkSmall", "parse"}` routing. **A full re-render on the tree as it
stands draws 88, not 96 and not 103.**

> **Correction (2026-08-22, the sign-off round after this one): the two mapper
> columns were 21 and 14 for validate and streaming, totalling 111 and 103, and
> both of those are counts of a DIFFERENT quantity.** `buildRatioPlot` draws a
> corpus only where `this` was measured (`tools/benchchart/main.go:211`,
> `corpora := sortedKeys(thisNs)`), so validate draws 12 corpora and streaming
> 3 — pinned as `legendRatio` at `tools/benchchart/map_test.go:750` and `:794`.
> 21 is validate's 12 `this` bars plus its 9 unmeasured ones and 14 is
> streaming's 3 plus 11: the FLAT-path count, which is what the 45 + 39 + 29 +
> 21 + 14 = 148 line above counts and not what the table's other three rows
> hold. The arithmetic says so on its own — 111 = 96 + 12 + 3 and
> 103 = 88 + 12 + 3.
>
> Re-derived twice, from both committed snapshots, by grouping every classified
> row into `{family, corpus, library}` and counting the cells a drawn corpus
> has no measurement for: **HEAD's `map.go` gives 35 + 22 + 19 + 9 + 11 = 96
> and flat paths 45 + 39 + 29 + 21 + 14 = 148; the tree's gives 27 + 22 + 19 +
> 9 + 11 = 88 and flat paths 37 + 39 + 29 + 21 + 14 = 140.** Validate and
> streaming are 9 and 11 under both mappers and on the committed figures.
>
> **The staleness story was therefore false as well.** All TEN committed
> figures re-render byte-identical — md5, every one — from HEAD's
> `tools/benchchart` and `docs/bench/compare-2026-08-08.json`, rendered into a
> scratch directory. `validate-ratio.svg` and `streaming-ratio.svg` are not
> from a state older than HEAD; nothing here is. Under the TREE's mapper the
> same render moves `parse-ratio.svg` and `parse-throughput.svg` and no other
> file, which is what `README.md:606-627` already says — and that passage
> already carries 88's components correctly: 8 of 88 `<path>` elements on the
> parse throughput chart, 75 of 86 on the parse ratio chart, and 35 zero-height
> bars becoming 27. The record contradicted the README and the README was
> right.

**Not fixed.**

**The 88 unmeasured-as-parity bars and the measured zeros beside them are
still drawn.** Telling an absent cell from a real one moves bars on all ten
published figures and needs a re-render on a quiet machine; this session ran no
benchmarks and rendered nothing into `docs/figures`.

**What a pinned expression EVALUATES to is still unread**, and one more limit
is now stated with it: a table assigned from a call under no declared type
(`var shapeNames = mustLoad()`) is not recognised as a table at all, so no
write to it is watched. All of them would mean type-checking `bench/`.

| mutation | verdict |
|---|---|
| `"sonic"`/`"goccy"` labels swapped over their functions in `BenchmarkShapeValid` | killed — was RC=0 through all four gates |
| the same swap where both payloads are func literals (`BenchmarkShapeDecodeMap`) | killed — the neighbouring position |
| `opts=validate` re-pointed at the `opts=html` configuration | killed — the neighbouring position |
| `t := b; t.Run(name+"/jsoniter", …)` in `BenchmarkSmall` | killed — was RC=0, `benchRunCallSites` still 147 |
| the table written through a `map[string]string` helper parameter | killed — was RC=0 |
| `shapeNames = shapeNames[:11]` | killed — was RC=0 |
| `smallDocs = buildDocs()` | killed — was RC=0 |
| a write inside `var _ = func() bool {…}()` | killed — was RC=0 |
| `delete(smallDocs, "tiny-64B")` | killed — was RC=0 |
| an unclassified library imported unaliased under a `/vN` path | killed — was RC=0 under the `"v2"` wildcard |
| `rand "math/rand/v2"`, the no-op alias | now RC=0 — it was RC=1 twice, which was the defect |
| a table in a second `init` | killed — one of the two used to vanish with no message |

### The position beside the fix: the sign-off round after the one above

2026-08-22, the second sign-off round on the same entry. Nothing was
benchmarked and nothing was rendered into `docs/figures`; two renders went to a
scratch directory and are named where they are used. Every mutation below is
gofmt-clean with `cd bench && go vet ./...` RC=0, and every one is red now.
Fifteen of the eighteen were RC=0 through every gate in `tools/benchchart`
before this round; two are controls that were red before and after, and the
last one is red nowhere and is recorded rather than fixed.

**THE FIX FOR A SHAPE LEFT THE POSITION BESIDE IT OPEN, INSIDE THE FIX FOR THAT
SHAPE.** The round above judged a `.Run` receiver by the type its name is
declared with, and read re-binding out of `*ast.AssignStmt` and nothing else. A
declaration and a range clause bind a name too:

	var report func(t *testing.T)   // puts "t" in testIdents
	_ = report
	var t = b                       // an *ast.DeclStmt, not an AssignStmt
	t.Run(name+"/jsoniter", func(b *testing.B) { … ours.Parser … })

	var bs []*testing.B
	bs = append(bs, b)
	for _, t := range bs { t.Run(name+"/jsoniter", …) }

Both left `benchRunCallSites` at 147 and put a `jsoniter` X-axis category on
`parse-ratio.svg` and `parse-throughput.svg` measuring THIS library — word for
word the damage the `t := b` row of the table above records as killed. The
control, the same mutation with the `func(t *testing.T)` line dropped, was RC=1
both before and after, so `rebound` was exactly the cause. Every position that
binds a name inside a body is read now; a type switch and a select clause each
bind through an assignment already, and a func literal's parameters are read
into `benchIdents`/`testIdents` by the walk above.

**"EVERY WRITE ROOTED AT A PACKAGE-LEVEL MAP, SLICE OR ARRAY IS REPORTED
HOWEVER IT IS WRITTEN" WAS FALSE SEVEN WAYS.** `containerType` accepted only
`*ast.MapType` and `*ast.ArrayType`, and a parameter was watched only where the
left-hand side was itself an `*ast.IndexExpr`:

| mutation | what it moves |
|---|---|
| `func grow(p *[]string) { *p = append(*p, "brandnew") }` + `init(){ grow(&shapeNames) }` | a 13th corpus: a legend entry and a bar group on both validate figures, 13 new cells on both unmarshal figures |
| `type shapeList []string; func bump(p shapeList) { p[0] = "brandnew" }` | the same, one type declaration away |
| `var shapeAlias = shapeNames` + `init(){ shapeAlias[0] = "brandnew" }` | a package-level slice var — the exact thing the sentence promises — whose initialiser is an `*ast.Ident` |
| `var docsPtr = &smallDocs` + `(*docsPtr)["config-2KB"] = (*docsPtr)["list-20KB"]` | `config-2KB` becomes the 20 KB list on three figures |
| `reflect.ValueOf(smallDocs).SetMapIndex(…)` in an `init` | the same, with no assignment statement anywhere in it |
| `type docHolder struct{ m map[string]string }` + `func (h *docHolder) swap()` | the write loop DOES walk methods; `FuncDecl.Recv` is inside no `FuncType.Params`, so the receiver was in neither set |
| `init(){ corpusCache.Store("canada", []byte(…)) }` | `bench/corpus.go:38`'s `sync.Map` is the corpus cache for EVERY figure; `canada` becomes a 12-byte document on four of them |

What can REACH a table is decided by exclusion now — everything but a
predeclared scalar, a func and a chan, which in `bench/` rules out the 40
benchmark sinks (`sinkF float64` 36, `sinkN2 int` 2, `sinkB bool` 2) and
nothing else. A pointer is followed, an alias of a table is resolved to a
fixpoint, a receiver is watched like a parameter, a deref counts as a write
through, and a table handed to a call by name or by address is reported as an
escape. That last one is why `benchTableWrites` went from 2 keys to 5: the
documents `BenchmarkWidgetGet` and `BenchmarkColdStartUnmarshal` measure, and
`corpus.go:loadCorpus`'s two `corpusCache` calls, are pinned as writes because
the bodies that receive them are not read here.

**A LABEL BOUND ITS PAYLOADS AND NOT THE STRINGS BESIDE IT.** Every string in a
row other than the first went to `benchCorpusTables` unprefixed, sorted and
deduped across the whole table, so two of them could be exchanged between rows
with the set unchanged. Two tables where that is a swap nobody can see:

- `bench/editing_rows_test.go:23-24` — `path` and `spath` exchanged between the
  `shallow` and `deep` rows. `BenchmarkSetPathRow`'s shallow/ours and
  shallow/sjson bars then measure the DEEP edit and the deep bars the shallow
  one, and the benchmark's own cross-check still passes because it hands both
  libraries the same path.
- `bench/getpath_rows_test.go:83-87` — the `keys` table's rows 2 and 3 replaced
  by row 1, so `jsonparser` is measured on `widget.window.name` three times
  while ours and gjson cycle three paths. The set is unchanged because `segs`
  at `:98-102` is in the same FUNCTION, and so under the same pin key, and
  still holds the missing strings.

Each row's strings are pinned in source order, numbered, in a third map
`benchTableRows` — 11 keys. The row index makes a reordering a diff and two
identical rows two entries. Held separately from the other two maps so the
"tables holding both halves" count above stays the count it names.

**AN IMPORT IDENTIFIER IS A NAME THE FILE CHOOSES, AND NOTHING HELD IT TO A
PATH.** `simd "github.com/bytedance/sonic"` added to `bench/why_test.go`, with
`gjson.Valid(s)` changed to `simd.ConfigStd.Valid(data)` and a
`var _ = gjson.Valid` left behind: `simd` is classified "not a JSON library",
so sonic's entry points stay invisible to `benchLibraryEntryPoints` and the
`gjson.Valid` bar on both parse figures measures sonic under its old label.
Re-pointing `stdjson` at `github.com/goccy/go-json` in every file that binds it
is the same finding with no collision to hide behind. And two paths under one
identifier — `"math/rand"` beside `"math/rand/v2"`, which Go accepts across two
files of one package — were recorded in the map VALUE, `prev + " and " + path`,
where nothing looked. `benchImportPaths` pins all 37 identifiers to their
paths, and a collision is its own finding.

**THE IDENTIFIER IS A GUESS, AND `docs/verification.md` CALLED IT THE ONE GO
BINDS.** Go binds the package name declared inside the imported package, which
is readable only by loading it. What is derived here is the last path segment
with a `/vN` suffix skipped: an unaliased `"github.com/json-iterator/go"` binds
`jsoniter` and is recorded as `go`. `bench/` aliases that one explicitly, so
every derived identifier is right today and no live mis-key exists. The
sentence is corrected rather than the derivation.

**WHAT A CORPUS NAME MAPS TO IS PINNED NOWHERE.** `bench/corpus.go:49`'s
`loadCorpus` turns a name into bytes, and

	if name == "canada" { name = "twitter" }

at the top of it is RC=0 through every gate in this repository: every `canada`
bar on four figures then measures twitter. The gates pin the NAMES — in
`benchCorpusTables`, in `benchTableRows`, in the snapshot legends — and nothing
pins name → bytes. Reading it would mean opening `../testdata/bench/corpus/`
from a gate that today parses source and nothing else. **Not fixed**, and the
only one of this round's findings that is not.

| mutation | verdict |
|---|---|
| `var t = b` beside the closed `t := b` | killed — was RC=0, `benchRunCallSites` still 147 |
| `for _, t := range bs` over `[]*testing.B` | killed — was RC=0, `benchRunCallSites` still 147 |
| `*p = append(*p, …)` through a `*[]string` parameter | killed — was RC=0 |
| `p[0] = …` through a named slice-type parameter | killed — was RC=0 |
| `var shapeAlias = shapeNames` then `shapeAlias[0] = …` | killed — was RC=0 |
| `var docsPtr = &smallDocs` then `(*docsPtr)[k] = …` | killed — was RC=0 |
| `reflect.ValueOf(smallDocs).SetMapIndex(…)` | killed — was RC=0 |
| a table field written from a METHOD receiver | killed — was RC=0 |
| `corpusCache.Store("canada", …)` | killed — was RC=0 |
| `path`/`spath` exchanged between two rows of `BenchmarkSetPathRow` | killed — was RC=0 |
| `getpath_rows_test.go`'s three `keys` rows collapsed onto one | killed — was RC=0 |
| `simd "github.com/bytedance/sonic"` over a classified identifier | killed — was RC=0 |
| `stdjson` re-pointed at `github.com/goccy/go-json` everywhere | killed — was RC=0 |
| `"math/rand"` beside `"math/rand/v2"` | killed — was RC=0, the collision was in the map value |
| `type docsAlias = map[string]string` over `smallDocs` | killed — was RC=0 |
| a write in `TestMain` | RC=1 before and after — the control |
| `t := b` with no `*testing.T` anywhere in scope | RC=1 before and after — the control |
| `loadCorpus` remapping `canada` to `twitter` | **still RC=0** — name → bytes is pinned nowhere |

## The gate that had grown too broad to read, and three more doors beside this round's own fixes

**Twenty-first consecutive round in which the position BESIDE a closed door was
open.** Three of the four new holes reproduce damage this file already records
as killed, and the fourth is the same shape one scope in. What is different is
the other half: **the gate had also become too broad, and nine ordinary correct
constructs turned it red.** Ten of the thirteen live pins in `benchTableWrites`
were READS, filed under a message saying a corpus had been "appended or
assigned at run time" — including all three keys the previous round added.

**A LOCAL BINDING OF A PACKAGE TABLE IS THE SAME TABLE, AND `:=` WAS READ AS "A
NEW LOCAL, NOT A WRITE TO THE TABLE".** A slice header and a map value ALIAS.
Four mutations, each gofmt-clean, `cd bench && go vet` RC=0 and RC=0 through
every gate in `tools/benchchart/harness_test.go`:

| mutation | what it moves |
|---|---|
| `c := &corpusCache` then `c.Store("canada", …)` in an `init` | the kill table's own last row reached through a local pointer: `loadCorpus` returns the cached value first, so every `canada` bar on four published figures measures a 12-byte document |
| `s := shapeNames; s[0] = "brandnew"` | a renamed legend entry on both validate figures and a split `{unmarshal, numbers, *}` on both unmarshal figures |
| `var s = shapeNames; s[0] = "brandnew"` | the same, as a declaration — the damage the named-slice-parameter row above records as killed |
| `m := smallDocs; m["config-2KB"] = m["list-20KB"]` | `config-2KB` measures the 20 KB list on three figures |

The round before this one resolved PACKAGE-level aliases to a fixpoint and left
the LOCAL alias, which is the same statement one scope in. A local bound to a
table is now the same table for the rest of that body, resolved to a fixpoint,
through any ALIAS-PRESERVING right-hand side: a plain identifier, an
address-of, a deref, a re-slice, a field selection, a type assertion. An INDEX
is deliberately not one — `s := tbl[0]` is a string in a `[]string` and a slice
in a `[][]string`, and telling those apart means type-checking `bench/`. The
control, `s := shapeNames[0]; s = "other"`, is RC=0 and stays RC=0.

**A RE-SLICE AND A TYPE ASSERTION ARE THE SAME HAND-OFF THE BARE IDENTIFIER
WAS.** The escape arm matched `*ast.Ident` and `*ast.UnaryExpr` and nothing
else, and the exclusion was written down as deliberate — "`r.src[r.off:]` is a
read of a window". It is not a read when the callee writes:

	reflect.ValueOf(shapeNames).Index(0).SetString("brandnew")       RC=1 before and after
	reflect.ValueOf(shapeNames[0:]).Index(0).SetString("brandnew")   was RC=0

`shapeNames[0]` is `numbers`. The same arm had no `*ast.TypeAssertExpr` case in
`assignRoot`, and `any` is deliberately a holder, so

	var probeAny any = smallDocs
	func init() { probeAny.(map[string]string)["config-2KB"] = probeAny.(map[string]string)["list-20KB"] }

was RC=0 as well — the one way to write through an `any` is to assert it back.
`r.src[r.off:]` stays green because `r` is a receiver and the escape arm reports
package-level and local roots only.

**A FUNC-LITERAL PARAMETER BINDS A NAME, `rebound` COULD NOT SEE IT, AND THE
COMMENT SAYING OTHERWISE WAS FALSE.** The walk that fills `benchIdents` and
`testIdents` took `p.Type.(*ast.StarExpr)` and `continue`d on anything else, so
the name entered NEITHER set — and the comment concluded from that that it "is
already reported". It is not: the exemption is keyed on `testIdents`, which can
already hold the name from another declaration.

	type probeRunner interface{ Run(string, func(*testing.B)) bool }
	func probeRunIface(b *testing.B) {
		var report func(t *testing.T)   // puts "t" in testIdents
		_ = report
		sub := func(t probeRunner) {    // binds t: not Assign, not Decl, not Range
			t.Run("tiny-64B/jsoniter", func(b *testing.B) { for b.Loop() {} })
		}
		sub(b)
	}

RC=0 with `benchRunCallSites` still 147 — a `jsoniter` X-axis category on both
parse figures measuring THIS library, word for word the `t := b` damage. A
parameter is a binding position like any other and joins `rebound` now. The
control, `t.Run("ok", func(t *testing.T) { … })`, is RC=0 before and after.

**A ZERO-ARGUMENT METHOD CALL WAS EXEMPT FOR NO STATED REASON, AND `sync.Map`
HAS HAD A ZERO-ARGUMENT `Clear()` SINCE Go 1.23.** `if len(v.Args) == 0 {
return true }` at the top of the call arm meant `corpusCache.Store(name, data)`
was reported and `corpusCache.Clear()` — which empties the corpus cache for
every figure — was not. RC=0 before, RC=1 after. `mu.Lock()`, `wg.Wait()` and
`buf.Reset()` are RC=0 after, because a `sync.Mutex`, a `sync.WaitGroup` and a
`bytes.Buffer` are not corpus tables.

**THE STATED REASON FOR THE PARAMETER EXCLUSION HAD STOPPED BEING TRUE.** "A
map and a slice have no methods, so a method call on a map- or slice-typed
PARAMETER cannot be a write to it" was true of `containerType`'s answer and
false the moment `params` started being built with `holderType`:
`func probeCacheStore(c *sync.Map) { c.Store("canada", …) }` was RC=0. The real
reason is narrower and still stands — `params` is keyed by NAME across every
func literal in the scope — so only parameters whose type is NAMED, and which
therefore have a method set at all, are watched for a method call. The control
is the collision the exclusion exists for, `func(v []byte)` in one literal and
`func(v gjson.Result)` in another under one benchmark: RC=0.

**A KEYED ROW WAS IN NO ROW PIN.** `tableLits` skipped `*ast.KeyValueExpr`
elements when building a row, so `bench/coldstart_test.go:23-29`'s
`[]reflect.StructField{{Name: "F1", Type: reflect.TypeOf(""), Tag: …}, …}`
produced no row at all. Exchanging `Type:` between the `F1` and `F2` rows was
RC=0: `benchTableNonLiterals` sorts and dedupes `Name:`/`Type:`/`Tag:` across
the whole table, so the set does not move, and there was no row to change. That
is the `editing_rows_test.go` swap `benchTableRows` exists to catch, written
with field names instead of positions, over the five struct fields every
coldstart bar decodes into. A keyed row is pinned as its `field: value` pairs in
source order; a MAP literal is left as it was, because there the key is the
LABEL and the pair is already held together. **`benchTableRows` went from 11
keys and 20 entries to 19 keys and 38 entries.** The cost is stated rather than
avoided: reordering `BenchmarkSetPathRow`'s two rows wholesale is red although
the mapper sorts corpora and no bar moves. Accepted — the row index is what
makes two IDENTICAL rows two entries instead of one, and `getpath_rows_test.go`
has three distinct paths repeated three times.

**TWO BLANK IMPORTS ARE NOT A COLLISION.** `import _ "embed"` beside
`import _ "unicode"` was reported as "one import identifier bound to TWO paths:
[_ -> embed and unicode] … so the second path is measured under the first one's
classification", and every clause of that is false: `_` binds no identifier,
nothing can be called through it, and both would then have to be pinned in
`benchImportPaths` under the single key `"_"`, which cannot hold two paths. A
blank import is skipped now; a DOT import is not, and is red on the ordinary
path. `rand "math/rand"` beside `math/rand/v2` — two paths under one REAL
identifier — is RC=1 after, as before.

### The other half: a gate so broad it fires on correct code

`holderType` decided by exclusion — everything but a predeclared scalar, a func
and a chan — so **every package-level non-scalar var in `bench/` was a corpus
table**. Nine ordinary constructs, in one gofmt-clean `cd bench && go vet` RC=0
build, produced nine findings and turned `TestEveryTableWriteInBenchIsPinned`
red:

	var probeSB strings.Builder;      probeSB.WriteString("hello")     call:
	var probeBuf bytes.Buffer;        probeBuf.WriteString("hello")    call:
	var probeFile *os.File;           probeFile, _ = os.Open(…)        assign:
	var probeWG sync.WaitGroup;       probeWG.Add(1)                   call:
	type probeConfig struct{ n int }; probeCfg.n = 5                   assign:
	fmt.Println(shapeNames)                                            escape:
	b.Log(shapeNames)                                                  escape:
	strings.Join(shapeNames, ",")                                      escape:
	dst = append(dst, shapeNames...)                                   escape:

None of the nine can move a corpus. A contributor adding a `strings.Builder` or
logging a fixture was blocked until they added a line apiece to a map whose
message said a corpus had been appended or assigned at run time. A gate that
fires on correct code is a gate contributors learn to feed rather than read,
and it costs the same attention the real findings need. All nine are RC=0 now:

- a named type is RESOLVED — to its underlying type for one `bench/` declares,
  so `type shapeList []string` is a table and `type probeConfig struct{ n int }`
  is not, and to `benchExternalTableTypes` for one it does not, which holds
  `sync.Map` and is checked against `bench/` in both directions. An interface,
  `any` included, stays a holder, because an `any` holds a map and the type
  assertion that writes through it is now followed;

  > "In both directions" is false of that map as this entry left it: only the
  > stale direction was checked, and `var probeAV atomic.Value` walked through
  > the gap. See "The two spellings the escape arm never read" below.

- `append`, `len`, `cap`, `close`, `min`, `max`, `new`, `make`, `print`,
  `println`, `panic`, `recover`, `complex`, `real` and `imag` are answered as
  builtins that cannot write through an argument. `delete`, `clear` and `copy` are the
  three that can, and are still reported by name;
- a callee pinned in `benchTableReadOnlyCalls` — `fmt`'s printing and
  formatting, `strings.Join`, and `testing`'s own output on a `*testing.B` or
  `*testing.T` — does not make a hand-off. That is an allowlist, which is the
  shape five rounds of this file were spent removing, and it is checked:
  `benchImportPaths` holds every import identifier in `bench/` to an exact path
  in both directions, so `fmt` here provably names `fmt` and the
  `simd "github.com/bytedance/sonic"` mutation is red before it reaches the
  map; each key must carry a reason and name a package `bench/` imports.

The exemption never applies to a table handed out by ADDRESS, and
`sort.Strings(shapeNames)`, which sorts in place, is RC=1 after.

**THE MAP IS CALLED `benchTableTouches` NOW, BECAUSE THAT IS WHAT IT HOLDS.**
Of its 14 entries, three are writes to a corpus table
(`smallDocs["config-2KB"] = cfg`, `smallDocs["list-20KB"] = list`,
`corpusCache.Store(name, data)`), one is a `copy` into an `io.Reader` buffer
that names no corpus, and ten are hand-offs that only READ —
`escape: gjson.GetBytes(widgetFixture, p)`, `call: corpusCache.Load(name)`,
`escape: l.f(coldDoc, v)`. A `call:` or `escape:` entry says something narrower
than a write and still worth a pin: from there on, what happens to the table is
decided inside a body this gate does not read. The key count and entry count
did not move — 5 keys, 14 entries, before and after — because `bench/` contains
none of the nine constructs; what moved is that the message is now true of the
line it is attached to. `benchCorpusTables` is unchanged at 30 keys and
`benchTableNonLiterals` at 44.

| mutation | verdict |
|---|---|
| `c := &corpusCache; c.Store("canada", …)` | killed — was RC=0 |
| `s := shapeNames; s[0] = "brandnew"` | killed — was RC=0 |
| `var s = shapeNames; s[0] = "brandnew"` | killed — was RC=0 |
| `m := smallDocs; m["config-2KB"] = m["list-20KB"]` | killed — was RC=0 |
| `reflect.ValueOf(shapeNames[0:]).Index(0).SetString(…)` | killed — was RC=0 |
| `var probeAny any = smallDocs` written through the type assertion | killed — was RC=0 |
| a func-literal parameter shadowing a `*testing.T` name | killed — was RC=0, `benchRunCallSites` still 147 |
| `corpusCache.Clear()` | killed — was RC=0 |
| `c.Store(…)` through a `*sync.Map` PARAMETER | killed — was RC=0 |
| `Type:` exchanged between two keyed rows of `coldType` | killed — was RC=0 |
| `import _ "embed"` beside `import _ "unicode"` | **narrowed** — was RC=1 on a false message, now RC=0 |
| the nine ordinary constructs above | **narrowed** — was RC=1 nine ways, now RC=0 |
| `sort.Strings(shapeNames)` | RC=1 before and after — the control |
| `reflect.ValueOf(shapeNames).Index(0).SetString(…)` | RC=1 before and after — the control |
| `s := shapeNames[0]; s = "other"` | RC=0 before and after — the control |
| `t.Run("ok", func(t *testing.T){…})`, a genuine subtest | RC=0 before and after — the control |
| `mu.Lock()`, `wg.Wait()`, `buf.Reset()` | RC=0 after — the control for the zero-argument widening |
| `func(v []byte)` beside `func(v gjson.Result)` in one benchmark | RC=0 after — the control for the parameter method rule |
| `rand "math/rand"` beside `math/rand/v2` | RC=1 before and after — the control for the blank-import narrowing |

### Then the position beside each of THESE fixes, which is where the last twenty-one findings came from

Three more, all RC=0 before and RC=1 after, each one the same shape as the fix
it sits beside:

| mutation | what it is |
|---|---|
| `for _, row := range probeRows { row["config-2KB"] = … }` over a `[]map[string]string` | the local-alias fix took an assignment and a declaration and not a RANGE clause. The element of a table of tables is the same memory |
| `reflect.ValueOf(probeH.m).SetMapIndex(…)` over a `docHolder` package var | the escape arm gained a re-slice and a type assertion and not a FIELD SELECTION, which is the hand-off one level in |
| `func() (t probeRunner) { t.Run("tiny-64B/jsoniter", …) }` beside a `var report func(t *testing.T)` | the parameter fix read `FuncType.Params` and not `FuncType.Results`. A named result binds a name exactly as a parameter does |

A range value and an index-rooted local join the THROUGH-only set beside the
parameters rather than `tables`, because the two cases are one syntax:
`for _, s := range shapeNames { s = "x" }` writes a loop variable and nothing
else. What separates them is the WRITE — `s[0] = …` does not compile when `s`
is a string — so an index or a deref write through such a local can only reach
something that aliases. `for _, s := range shapeNames { s = "x" }` is RC=0
after.

What is still not reported, stated rather than left to be found: a table handed
to a call inside a COMPOSITE LITERAL argument (`f([]any{shapeNames})`), and a
table reached through an INDEX argument (`f(smallDocs["tiny-64B"])`), which is
every ordinary decode call in `bench/` and would be noise at the volume of the
suite. An external named type that holds a corpus and is not in
`benchExternalTableTypes` is not a table either; that map holds `sync.Map` and
is checked against `bench/` in both directions.

> All three sentences of that paragraph are false and the next entry measures
> each one. `f([]any{shapeNames})` is RED, through `tableLits` rather than the
> escape arm. The INDEX argument is TWO entries in the whole of `bench/`, not
> the volume of the suite, and it is closed. `benchExternalTableTypes` was
> checked in ONE direction. See "The two spellings the escape arm never read"
> below.

**"Every write rooted at a package-level map, slice or array" was still false
SIX ways in `docs/verification.md` and SEVEN in this file**, over one set of
rows. The missing one was the named slice-type parameter,
`type shapeList []string; func bump(p shapeList) { p[0] = "brandnew" }` — the
item found at the beside-position of the same round's own fix.
`docs/verification.md` now says seven and lists seven, and carries the three
further ways this round found.

**THE POINTERS ADDED ABOVE MOVED FIVE CITATIONS, AND A CITATION THAT NO LONGER
RESOLVES IS THE SAME KIND OF FALSE NUMBER AS THE REST OF THIS FILE.** The
fifth-instance pointer inserted seven lines above `wrong.md:4163`, so the three
references to it — in that pointer, in the correction at the "A label pinned
apart from what it measures" entry, and in that entry's own list — are
re-pointed to `wrong.md:4170`, and the two sentences cited from "The numbers
that are not derivable from what they count" moved from `4242` and `4349` to
`4249` and `4356`. The "it was N before" clauses beside those two are kept and
their line deltas re-derived, because the drift is the record. Every citation
in this file and in `docs/roadmap.md` was resolved against the line it names
after the move. The `total 96 96 88` line quoted in the sign-off brief as
`wrong.md:4921` is at `wrong.md:4937` for the same reason; nothing in it
changed, and this round did not re-derive it.

## The two spellings the escape arm never read, the element that binds to .Key, and a classification map checked in one direction

An independent sign-off returned NOT MERGEABLE on the round recorded at
`wrong.md:5136`. Six must-fixes and five smaller items, every one of them at
the beside-position of a fix that round had made, and every mutation below
compiles, is gofmt-clean and leaves `cd bench && go vet ./...` at RC=0.

**THE ESCAPE ARM NAMED FOUR SPELLINGS AND assignRoot FOLLOWS SEVEN.** The arm
that reports a table handed to a body this walk cannot read matched a bare
identifier, an address-of, a re-slice, a field selection and a type assertion.
A DEREF and an INDEX were not on the list, and both of them reach a table
without naming it:

| mutation | verdict |
|---|---|
| `var probeSlicePtr = &shapeNames` + `reflect.ValueOf(*probeSlicePtr).Index(0).SetString("brandnew")` | killed — was RC=0 |
| `var probeMapPtr = &smallDocs` + `reflect.ValueOf(*probeMapPtr).SetMapIndex(…)` | killed — was RC=0 |
| `reflect.ValueOf(probeSlicePtr)…` without the deref | RC=1 before and after — the control |
| `reflect.ValueOf(*p)` over a `*[]string` PARAMETER | RC=0 after — the control for the package-level-roots-only rule |
| `bp := &buf; reflect.ValueOf(*bp)` over a local `buf` | RC=0 after — the control |

`shapeNames[0]` is `numbers`: a renamed legend entry on both validate figures
and a split `{unmarshal, numbers, *}` on both unmarshal figures.

**THE INDEX ARGUMENT WAS WRITTEN OFF WITHOUT BEING COUNTED, AND THE COUNT IS
TWO.** `wrong.md:5354-5360` says closing it "is every ordinary decode call in
`bench/` and would be noise at the volume of the suite". Measured, with
`*ast.IndexExpr` added to the arm — EXACTLY TWO new entries in the whole
directory:

	small_test.go:BenchmarkSmall             escape: []byte(smallDocs[name])
	getpath_rows_test.go:BenchmarkWidgetGet  escape: d.Path(widgetPaths[i % 3])

because `data := []byte(smallDocs[name])` is the only decode call in `bench/`
that indexes a package-level table in the argument itself; every other one
takes a fixture var by name, which was already reported, or a local built
before the loop, which is not a table. Both are pinned.
`bench/small_test.go:59`'s one-word mutation — `smallDocs[name]` ->
`smallDocs["tiny-64B"]`, which makes all four `BenchmarkSmall` corpora measure
the 32-byte document while `tiny-64B`, `small-200B`, `config-2KB` and
`list-20KB` keep their labels on `parse-ratio.svg`, `parse-throughput.svg` and
`validate-throughput.svg` — is RC=1 now and was RC=0. The exemption still
applies here: `fmt.Sprintf("%s", smallDocs["tiny-64B"])` is RC=0 after, and an
index rooted at a local is too.

**THE SAME PARAGRAPH IS WRONG ABOUT THE COMPOSITE LITERAL AND ABOUT THE
EXTERNAL TYPE.** `f([]any{shapeNames})` is RC=1 and always was — not through
the escape arm but through `tableLits`, which wants a `benchTableNonLiterals`
pin for the literal's non-string element. Correct behaviour, wrong
description. And `benchExternalTableTypes` "checked against `bench/` in both
directions" was checked in one; see below. A correction pointer is on the
older paragraph.

**A RANGE-OVER-FUNC BINDS ITS ELEMENT TO `RangeStmt.Key`.** The round before
this one taught the alias pass that the element of a range over a table of
tables is the same memory, and read `.Value` to find it. Go 1.23's
range-over-func gives a one-value iterator's element to `.Key`, and this module
is `go 1.26.5`. The element position is read as `.Value`, or `.Key` where there
is no `.Value`, and a range over a func `bench/` DECLARES joins `reaches` as a
root: the value comes out of a body this walk does not read, which is the
escape arm turned around. Reading the same position in the one-variable form
over a map or a slice costs nothing, because what binds there is a key, and a
string or an int is a thing no index or deref write compiles against.

| mutation | verdict |
|---|---|
| `for row := range probeSeq { row["config-2KB"] = "{}" }`, `probeSeq` a `func(yield func(map[string]string) bool)` | killed — was RC=0 |
| the same over `probeAnySeq.(func(func(map[string]string) bool))` | killed — was RC=0 |
| `for _, row := range probeRows { row[…] = … }` | RC=1 before and after — the control |
| `for name := range smallDocs { n += len(smallDocs[name]) }` | RC=0 after — the control |
| `for i, row := range probeSeqPairs { n += i + len(row) }`, read-only | RC=0 after — the control |

**A FIELD REPLACEMENT IS A WRITE, AND IT COST TWO NARROWINGS TO SAY SO.**
`writesThrough` answered for an INDEX and a DEREF, so `h.m["config-2KB"] = …`
on a `docHolder` was red and `h.m = make(map[string]string)` — the whole table
replaced, through a parameter or through a receiver — was not. That is the
exact shape the struct arm of `holderType` was added for one round earlier.
Closing it naively fires on correct code, twice over, and both were measured:

	r.off = 0        huge_test.go's repeatReader — an io.Reader's own
	                 bookkeeping in a struct whose `src` happens to be a
	                 []byte. Killed by resolving the FIELD's declared type; a
	                 scalar field is not a write through anything.
	out.Statuses =   easyjson_types_easyjson.go — the GENERATED DECODER filling
	  append(…)      its decode target. Fifteen findings over three functions,
	                 every one of them a container field, and the gate went red
	                 on an unmodified tree. Killed by resolving the ROOT's type:
	                 a corpus a figure reads has to be reachable from package
	                 scope, which is the premise `tables` is built on, and no
	                 package-level var is declared with `ejGeoJSON`.

So a field write counts when the FIELD can hold a table and a package-level
VAR is declared with the ROOT's named type. `probeReplaceField(h *probeHolder)`
and `(*probeHolder).probeReset` are RC=1 now and were RC=0; `h.n = n` on the
same struct is RC=0 after, and so is the whole of the generated easyjson
decoder. What that costs, stated: a corpus held in a struct that no
package-level var is declared with is invisible on this arm, and is reported at
the call that hands it over instead.

[Corrected 2026-08-22. `ejGeoJSON` is a type `bench/` never declares. The four
easyjson decode targets are `ejUser`, `ejStatus`, `ejSearch` and `ejCanada`
(`bench/easyjson_types.go:10,26,42,54`), and `Features` is `ejCanada`'s field:
`out.Features` is a write through `*ejCanada` in
`easyjson91b376aDecodeGithubComSebishogunSimdjsonBench3`, `out.Statuses` one
through `*ejSearch` in `...Bench2`. The paragraph above is the justification
for gating a field write on `holderVars`, so naming a type that does not exist
left a reader with nothing to check the argument against -- the same defect
class as the "13 findings" this entry's later section corrects. The two live
copies in `tools/benchchart/harness_test.go` were fixed in place; this record
keeps what it said.]

**`benchExternalTableTypes` WAS CHECKED IN THE DIRECTION THAT CANNOT LET
ANYTHING THROUGH.** A pin `bench/` no longer names was red; a `pkg.Type`
`bench/` DOES name that nothing classifies was not, which is the silent-skip
shape this file spent five rounds removing and the exact shape
`benchLibraryRoots` was caught in. `var probeAV atomic.Value` with
`probeAV.Store([]byte(`+"`"+`{"ok":true}`+"`"+`))` in an `init` and
`probeAV.Load().([]byte)` beside it was gofmt-clean, `go vet` RC=0 and RC=0
through every gate: `atomic.Value` was in neither map, so `holderType` answered
false and the store was reported by nothing. `h.extTypes` was already harvested
for the stale direction and now feeds both. `bench/` names 27 `pkg.Type` in a
type position; one of them is a table and the other 26 are in
`benchExternalNonTableTypes` with a reason apiece, exactly as
`benchLibraryRoots` and `benchNonLibraryImports` divide the imports.

**A GENERIC TYPE PARAMETER IS IN NO MAP OF DECLARED TYPE NAMES.** `named` is
filled from `*ast.TypeSpec`; a type parameter is an `*ast.Field` in
`FuncType.TypeParams`, so `func bump[T ~[]byte](b T) { b[0] = 'X' }` had a
parameter whose type resolved to nothing at all and was not watched. Type
parameters are bound into a COPY of the package's type names, scoped to the
function, and `~T` and a `|` union answer through to the type they name.
`bump([]byte(smallDocs["tiny-64B"]))` is RC=1 now and was RC=0 — it composes
with the index argument above — and `func scalar[T ~int](n T) T` is RC=0 after.

**THE TENTH FALSE POSITIVE: `runtime.KeepAlive(tbl)` WAS RED.** `runtime` is
imported by `bench/` already, `KeepAlive` is a no-op intrinsic that reads
nothing and retains nothing — its whole effect is on the optimizer — and
stopping a fixture being elided is ordinary benchmark code. The message it
produced was false of the line it was attached to, which is the same fault the
round before this one spent its length on. It is exempt now, and
`runtime.KeepAlive(&shapeNames)` is RC=1 after, because the address-of arm is
checked first and no exemption reaches it.

**THE GUARD ON THAT EXEMPTION LIST CHECKED THE ROOT AND NOT THE CALLEE.** It
asked for a non-empty reason and for `bench/` to import the package, so
`"fmt.Sscanf"` — with `fmt` imported and a plausible sentence beside it —
passed the guard and exempted the one family in `fmt` that fills its operands
in. It also indexed on the first `.` without asking whether there was one, so a
dotless key panicked the gate rather than failing it. Both are RC=1 now: a key
must be a two-segment `pkg.Func`, and the callee name must not be in the
scan/decode/sort family. That is not a completeness claim — a writing callee
under some other name still gets in — and what stands behind it is the
address-of arm, which reports `f(&shapeNames)` whatever the callee is.

**TWO DOCUMENTS GAVE TWO ACCOUNTINGS OF ONE MAP AND NEITHER REACHED THE ENTRY
COUNT.** `docs/verification.md` said "three entries are writes and ten are
hand-offs" — 13 of 14, with the `copy: copy(p, r.src[r.off:])` entry dropped —
and `harness_test.go`'s own explanation of why writes and hand-offs share one
map said "a false statement in ten of thirteen lines", dropping it a second
time. `wrong.md:5300` had it right: three writes to a corpus table, one `copy`
into an io.Reader buffer that names no corpus, ten hand-offs, 3 + 1 + 10 = 14.
The trio is `smallDocs["config-2KB"] = cfg`, `smallDocs["list-20KB"] = list`
and `corpusCache.Store(name, data)`; the `copy` writes a buffer and names no
corpus, which is what keeps it out of the trio and in the total. With the two
index pins above the map holds 16 entries under 6 keys — 3 writes, 1 copy, 12
hand-offs — and all three places say that. The same sentence read "it is called
benchTableTouches and not benchTableTouches": the rename had eaten the contrast
word, `benchTableWrites`, out of the file's own explanation of itself.

**THE COUNTS THIS ROUND RE-PINS**

| map | before | after |
|---|---|---|
| `benchTableTouches` | 5 keys, 14 entries | 6 keys, 16 entries |
| `benchTableReadOnlyCalls` | 19 | 20 |
| `benchExternalTableTypes` | 1 | 1 |
| `benchExternalNonTableTypes` | — | 26 |
| `readOnlyCallDenied` | — | 38 |
| `readOnlyBuiltins` | 15 | 15 |
| `benchCorpusTables` | 30 | 30 |
| `benchTableNonLiterals` | 44 | 44 |
| `benchTableRows` | 19 keys, 38 entries | 19 keys, 38 entries |

**AND THE POSITION BESIDE EACH SWITCH THIS ROUND TOUCHED, WHICH IS WHERE THE
LAST TWENTY-FOUR FINDINGS CAME FROM.** Two were open questions and both are
already covered, measured rather than reasoned:

	switch v := probeAnyTbl.(type) { case map[string]string: v[…] = … }
	    RC=1 — a TypeSwitchStmt's Assign IS an *ast.AssignStmt, so the alias
	    pass reads it beside `s := shapeNames`
	probeSink(probeIdent(shapeNames))
	    RC=1 — the escape arm has no CallExpr case and needs none; ast.Inspect
	    reaches the inner call and reports it at its own position

The rest of each switch is stated where it stands: `writesThrough` now answers
for the three shapes Go allows as an addressable assignment target that are not
a bare name, `holdsATable` covers every type expression the language has, and
the escape arm carries every spelling `assignRoot` follows.

## The exemption guard that denied the wrong hazard, and six doors one statement from a fix

The read-only exemption was guarded against **writers**. The hazard is a callee
that **returns an alias**, and the two halves of the previous round pointed at
each other without either covering it.

One line added to `benchTableReadOnlyCalls` was enough:

	"reflect.ValueOf": "reflect -- builds a Value header and returns it; it writes nothing",

Two-segment key, non-empty reason, `reflect` imported by `bench/`, callee
absent from the 38-entry denylist. **Gate RC=0, twice.** With it,
`reflect.ValueOf(shapeNames).Index(0).SetString("brandnew")` -- the mutation
this file records as "RC=1 before and after, the control" -- is green. And the
reason text is TRUE: `ValueOf` writes nothing. It hands back a handle that
writes everything.

`benchExternalNonTableTypes["reflect.Value"]` had already written the other
half: "the hand-off is reported at the call that produces it -- so the value it
returns needs no second report." Each map assumed the other was holding it.

### The guard now asks a different question, and defaults to deny

`readOnlyCallResults` means **the result shares nothing with the argument** --
the property `fmt.Sprintf` and `strings.Join` actually have. An exemption whose
callee has no result judgement is REFUSED rather than allowed, so the failure
mode of forgetting is a red gate instead of a hole. `readOnlyCallAliases` (23)
names the returners that can never be exempted: `ValueOf`, `Indirect`,
`String`, `Slice`, `SliceData`, `StringData`, `Pointer`, `Bytes`, `Data`, the
splitters, `Keys`/`Values`/`All`/`Elem`/`Index`.

	probe                                              before   after
	"reflect.ValueOf" exemption + the control mutation  RC=0     RC=1
	"reflect.TypeOf" exemption, in no denylist          RC=0     RC=1  (default-deny)
	dead readOnlyCallResults key                          -      RC=1
	"strings.Split" + a matching result entry             -      RC=1, both arms
	"strings.EqualFold" + its result judgement          RC=1     RC=0  (the green control)

### Five more, each one statement from something already closed

	the comma-ok assignment      `v, ok := any.(map[string]string)` -- the alias
	                             pass bailed on `len(Lhs) != len(Rhs)` while the
	                             write loop 220 lines below already knew the
	                             shape. Two lines apart from the type-switch form
	                             measured RED. Only `Lhs[0]` binds now: binding
	                             `Lhs[1]` would make `ok = !ok` a corpus write.
	the channel                  no `SendStmt` arm existed at all, and
	                             `case *ast.FuncType, *ast.ChanType: return false`
	                             was one line. The range-over-func arm had been
	                             added the round before because "the value comes
	                             out of a body this walk does not read" -- a
	                             channel is that with a different keyword. Both
	                             ends now, gated on the ELEMENT type, so
	                             `chan struct{}` and `chan int` bind nothing.
	the func-typed value         the range arm rooted on `pkgFuncs`, which is
	                             `*ast.FuncDecl` only -- the same `litRun` shape
	                             this file closed on the `b.Run` side and left
	                             open on the range side.
	`return shapeNames`          the hand-off with no keyword. `rows := probeGet();
	                             rows[0] = ...` was silent in both halves.
	`append(tbl[:0], x)`         overwrites `tbl[0]` in place and lands on a `:=`
	                             the assign arm skips. Re-slice FIRST OPERAND
	                             only -- `append(dst[:0], doc...)` on a local is
	                             green.
	`row := m["k"]`              over a table-of-tables PARAMETER: `m["k"][0] = x`
	                             was reported and the two-statement form was not.

### The easyjson kill was one ordinary `var` from coming back

Gating the field-replacement arm on "did anyone declare a package-level var of
this type" is not a property of the corpus. `var probeSearch ejSearch` -- which
is what tenet 1 asks for, reuse the decode target -- turned the gate RED with
**five findings**, all of them `out.Statuses`, all in ONE generated function
(`easyjson91b376aDecodeGithubComSebishogunSimdjsonBench2`) of
`bench/easyjson_types_easyjson.go`, which is `easyjson -all` output.

[Corrected 2026-08-22. This paragraph said "**13 findings**: `out.Statuses`
five times and `out.Features` five times ... plus the scratch cases below",
and 13 is not a number any single declaration produced. `ejSearch`
(`bench/easyjson_types.go:42`) has no `Features` field at all -- `Features` is
`ejCanada`'s -- so `out.Features` needs `ejCanada` declared, and the 13
conflated three separate declarations. Re-measured twice: `var probeSearch
ejSearch` alone is 5, all four decode targets declared is 10 over two
functions (5 + 5), and the two scratch declarations below are 2 more under
their own names. The code beside the prose was right the whole time --
`harness_test.go` states 5 and 10 in the two places it states them.]

`benchNonCorpusVars` replaces it with one written judgement per declaration.
The guard is the interesting part: **it cannot launder a corpus.** Exempting
`shapeNames` is RED because `benchCorpusTables` pins the same var's contents;
exempting `smallDocs` is RED twice over, as a contradiction and as two dead
touch pins. A key naming no container var, a key naming a `float64`, and an
empty reason are each RED.

[Corrected 2026-08-22. "It cannot launder a corpus" was true only of a corpus
made of STRINGS. The guard read `benchCorpusTables` and `benchTableRows` and
not `benchTableNonLiterals`, which is where an INTEGER corpus lives, so
exempting `scale_gen.go:scaleSizes` -- with `scaleSizes[5] = 1 << 10` in an
`init` -- was RC=0 through every gate and turned the 512 MB point of the scale
sweep into 1 KB. Closed by reading the third content map; see the entry below.
The three `[]byte(`...`)` fixtures remain uncovered, because a single string
literal is in no content map at all, and that residual is now stated beside
the check.]

The eleventh and twelfth false positives went with it, both the canonical
reuse-the-buffer shape:

	var probeScratch = make([]byte, 0, 1024)     append: + assign:
	var probeCounts  = map[string]int{}          incdec: probeCounts[k]++

`map[string]int` cannot hold a document at all, which is a counterexample to
the stated discriminator "a scalar cannot hold a corpus" -- here the value type
IS a scalar and the map still counted.

### A disclosure that was false, and a harvest that read three node kinds

"reported at the call that hands it over instead" was measured RC=0 twice:
`probeReplace(&h)` is reported by nothing, because the address-of arm needs
`tables[assignRoot]` and `h` is a struct local. Replaced with the measurement
and with why it stays open -- reporting `f(&local)` is `f(data, &v)`, which is
every generated easyjson decoder.

`noteType` read `TypeSpec`, `ValueSpec` (only with an explicit type) and
`Field`. It now also reads composite-literal types, type-assertion types,
type-switch case lists, and `make`/`new` first arguments. **On the unmodified
tree that found two real unclassified types**, now pinned: `reflect.StructField`
(`coldstart_test.go:23`) and `simdjson.Delim` (`huge_test.go:269`).
Stated remaining gap: a conversion `pkg.T(x)` is the same `*ast.CallExpr` as
`pkg.F(x)`.

### Counts

	map                              before   after
	benchTableTouches                6 / 16   7 / 17
	benchExternalNonTableTypes         26       28
	readOnlyCallResults                 -       19
	readOnlyCallAliases                 -       23
	benchNonCorpusVars                  -        0   (route only; bench/ needs none)
	harvested extTypes                 27       29
	harvested tableVars                 -       16

The seventeenth entry is real: `huge_test.go`'s `targets()` returns the
package-level `hugeTargets` slice ITSELF when `-huge-target` is unset -- the
filtered branch returns a local -- and its three names are X-axis categories
already pinned in `benchCorpusTables`.

### WHAT THIS CLOSES

Three positions that turned a documented kill green on code that compiles,
vets, gofmt's clean and passes every gate in the repository; two false
positives on shapes this repository's own tenets mandate; one false sentence in
a disclosure; and a harvest blind to four of the seven places Go lets a type
name appear.

### NOT FIXED

`aliasRoot` stops at a call, so `for row := range maps.Values(m)` is not rooted
by the range arm.

[Corrected 2026-08-22. As written this understates what still fires, which
makes the residual sound like a one-step door. Measured on
`for row := range maps.Values(smallDocs) { … }` in `bench/`: the CALL is
reported -- `escape: maps.Values(smallDocs)` -- and the `maps` import is red
twice over until it is classified, once for `benchImportPaths` and once for
`benchLibraryRoots`/`benchNonLibraryImports`. What is missing is only the
rooting of the LOOP VARIABLE, so reaching a corpus this way costs two pins,
one of which spells the corpus out.]
The index arm consults neither the field type nor `holderVars`, so
`func probeDecodeInto(out *probeTarget, ...) { out.M[k] = v }` is reported with
no package-level var anywhere. Deliberate -- the `docHolder` kill rests on it --
and `benchNonCorpusVars` cannot reach it.
A conversion to an external type is not harvested.

## Five must-fixes on the guard round, and the position beside each one

An independent sign-off on the exemption-guard round returned NOT MERGEABLE.
Every mutation below compiles, is gofmt-clean and leaves `cd bench && go vet`
at RC=0; each is measured against the four gates in
`tools/benchchart/harness_test.go`, and each GREEN result was run twice.

### The record's easyjson number was three declarations added together

`wrong.md` said `var probeSearch ejSearch` "turned the gate RED with **13
findings**: `out.Statuses` five times and `out.Features` five times ... plus
the scratch cases below". `ejSearch` (`bench/easyjson_types.go:42`) has no
`Features` field -- `Features` is `ejCanada`'s -- so no declaration of
`ejSearch` alone can produce one. Re-measured:

	declaration                                       findings
	var probeSearch ejSearch                             5   one function, all out.Statuses
	all four (ejUser, ejStatus, ejSearch, ejCanada)     10   two functions, 5 + 5
	probeScratch + probeCounts                           2   under their own names

The code beside the prose had it right in both places it states it
(`harness_test.go` says 5, then 10). 13 was three separate declarations added
together, and 5 + 5 + 3 decomposes nothing that was measured.

[Corrected 2026-08-22, in the table this entry exists to correct. Row 3 is
wrong in BOTH readings and the sentence after the table is wrong with it.
Re-derived on the tree, twice:

	probeScratch + probeCounts, DECLARATIONS ALONE          0   RC=0, every gate green
	  var probeScratch = make([]byte, 0, 1024)
	  var probeCounts  = map[string]int{}
	the same two WITH the writes harness_test.go names        3   RC=1
	  append: probeScratch = append(probeScratch, b...)
	  assign: probeScratch = probeScratch[:0]
	  incdec: probeCounts[k]++

A declaration is not a finding; the write is. So the row's "2" is neither the
declarations' number (0) nor the writes' number (3), and "the code beside the
prose had it right in BOTH places it states it" is false of this row -- the
code says two findings for `probeScratch` and one for `probeCounts`, which is
three. Rows 1 and 2 were re-derived and are correct: `var probeSearch ejSearch`
alone is 5 in `...Bench2`, all `out.Statuses`; all four decode targets is 10
over two functions, the other five being `out.Features` in `...Bench3`.]

### The accounting the paragraph exists to protect went stale in the round that added an entry

The `*ast.ReturnStmt` arm found `return: hugeTargets` and took
`benchTableTouches` from 6 keys / 16 entries to 7 / 17. Three places still read
`3 + 1 + 12 = 16` afterwards: the sentence above `tableWritesIn`, the paragraph
above the map, and `docs/verification.md`. The paragraph is there because two
documents once gave two different accountings and neither reached the entry
count -- the same failure, reintroduced by the entry that was added. Correct
decomposition of the 17: **3 writes** (`small_test.go:init` twice,
`corpusCache.Store`), **1 copy** (`copy(p, r.src[r.off:])`, an io.Reader buffer
that names no corpus), **13 hand-offs**.

### "It cannot launder a corpus" never read the map an integer corpus lives in

The contradiction check under `benchNonCorpusVars` asked `h.tables` and
`h.tableRows` -- the two maps of STRING elements -- and never `h.tableOdd`,
which is `benchTableNonLiterals`, 44 keys, and where a size sweep is pinned.
NINE of the sixteen harvested table vars are in neither of the two, and they
are not one group:

	var                                          lits  rows  odd
	coldstart_test.go:coldDoc                      0     0     0   held
	corpus.go:corpusCache                          0     0     0   held
	getpath_rows_test.go:widgetFixture             0     0     0   held
	scale_gen.go:scaleSizes                        0     0     6   closed
	selectivity_test.go:depths                     0     0     4   closed
	selectivity_test.go:selWidths                  0     0     4   closed
	sml_fixtures.go:{small,medium,large}Fixture    0     0     0   residual

The first three are held by something other than their contents: each is named
in a `benchTableTouches` pin, so exempting it takes the var out of `pkgTables`,
the harvest under that key comes back short or empty and the pin goes dead --
measured, all three at once, RC=1 with three messages.

	var benchNonCorpusVars = map[string]string{
	    "scale_gen.go:scaleSizes":      "a sweep of byte counts, not a corpus",
	    "sml_fixtures.go:largeFixture": "a fixture ported from jsonparser; a payload, not a corpus table",
	}
	// bench/:
	func probeMF3Writes() { largeFixture = []byte(`{"ok":true}`); scaleSizes[5] = 1 << 10 }

Control, the two writes with no exemptions: RC=1, `assign: largeFixture = ...`
and `index: scaleSizes[5] = 1 << 10`. With the two exemptions and the old
two-map check: **RC=0** -- every `large` bar on the SML figures measuring a
12-byte document, and the 512 MB point of the scale sweep 1 KB. Reading
`h.tableOdd` too is RED on `scale_gen.go:scaleSizes`.

GREEN, twice: exempting `zzprobe_test.go:probeSink`, a package-level
`[]string` no content map pins, with `probeSink = append(probeSink, "x")` and
`probeSink[0] = "y"` in `bench/` -- RC=0 with the exemption and RC=1 without
it, so the exemption is doing work and the widened check does not block it.

**RESIDUAL, and it is stated beside the check.** The three
`[]byte(`...`)` fixtures are one string literal, not a composite literal with
elements, so no content map pins them and nothing contradicts an exemption that
names one. Measured after the fix: exempting all three is RC=0 twice, and
RC=0 again with `largeFixture = []byte(`{"ok":true}`)` in `bench/`. What
stands behind them is that the judgement has to be written and read: "a
payload, not a corpus table" is a false sentence about a var three bars on two
published figures are named after.

### The canonical clone idiom was reported as a write

The append arm asked whether the first operand was an `*ast.SliceExpr` and
nothing else. `append(t[:0:0], t...)` has cap 0: the append always reallocates
and can never touch the original backing array. It is the one-line way to give
a parallel worker a private copy of the corpus, and the only green route was a
pinned line under a message saying a corpus table was written in place, which
is false of that line.

	before the fix, all five RC=1                       after
	append(shapeNames[:0:0], shapeNames...)             GREEN
	append(shapeNames[:n:n], shapeNames...)             GREEN
	append(shapeNames[1:], "x")   writes index len(t)   GREEN
	copy(shapeNames[:0], src)     copies zero elements  GREEN
	copy(shapeNames[i:i], src)    copies zero elements  GREEN

The rule is whether the append can write an index BELOW `len(t)`: `High != nil`
and (`Max == nil` or `exprText(Max) != exprText(High)`); for `copy`, a
destination whose low and high bounds have the same text has length zero and
writes nothing. Still RED after the narrowing:
`append(shapeNames[:0], "brandnew")`, `append(shapeNames[:2], "x")`,
`append(shapeNames[:0:cap(shapeNames)], "x")` and `copy(shapeNames[:], src)`.

### A conversion-rooted var was neither a table nor an alias

`declaresATable` answered a conversion with `containerType(v.Fun)`, true only
for a SYNTACTIC `[]T` or `map[K]V`. `aliasOf` could not help either --
`assignRoot` stops at a `CallExpr`.

	type probeList []string
	var probeTbl = probeList(shapeNames)
	func init()   { probeTbl[0] = "brandnew" }

One step: RC=1, `escape: probeList(shapeNames)`, and **the write in `init` is
not among the findings**. Two steps: pin that one escape -- a TRUE pin, on a
line that really does hand a table out -- and it is **RC=0 through every gate,
twice**. `shapeNames[0]` is `numbers`: a renamed legend entry on both validate
figures and a split `{unmarshal, numbers, *}` on both unmarshal figures. A pin
a reviewer accepts because it is true carries no signal.

`holderType(v.Fun, named)` answers it: false for an ordinary function name,
since `named` holds type names and `mustLoad()` is not one, and true for a
declared type that resolves to a container. After the fix the same true pin
leaves `index: probeTbl[0] = "brandnew"` red. GREEN twice: `var probeFromCall =
probeLoad()` with `probeFromCall[0] = "x"`, and `var probeF =
float64(len(shapeNames))` with `probeF++`.

### THE POSITION BESIDE THE FIX

Asked at each of the five, it found four more, three of them the same shape as
the fix beside them.

**`scalarTypeNames` is the second door of must-fix 5, one map over.** It is the
other map `holderType` reads and it was unguarded in the same way. One line:

	scalarTypeNames["probeList"] = true

takes `index: probeTbl[0] = "brandnew"` away and leaves only the `escape:` at
the conversion, so pinning that single TRUE line is **RC=0 through every gate,
twice** -- the same two-step, through a different map. Guarded now on
`goPredeclaredTypes`, with `"any"` refused by name because the paragraph above
the map has always said it may not be listed and nothing checked. RED on both;
GREEN twice on dropping `"complex128"`, since completeness is not a property
this map claims either.

**`clear` is the position beside `copy`.** Over a slice it zeroes elements
0..len-1, so `clear(shapeNames[:0])` zeroes none and was RC=1 for the same
reason. `delete` is not the same position: its first argument is a map, never a
re-slice. RED after the change on `clear(shapeNames[:])`, `clear(shapeNames)`
and `clear(smallDocs)`; GREEN twice on `clear(shapeNames[:0])`.

**Nine vars, not six, are in neither string content map**, and the three that
are neither closed nor residual are held by a mechanism nobody had written
down: `coldDoc`, `corpusCache` and `widgetFixture` are each named in a
`benchTableTouches` pin, so exempting one takes the var out of `pkgTables` and
the pin goes dead. Measured, all three at once: RC=1, three messages.

**And a conversion to an EXTERNAL named type is still neither.**
`var probeRaw = json.RawMessage(largeFixture)` with `probeRaw[0] = 'x'` in an
`init`: `holderType` answers false for an unclassified `pkg.Type`, `noteType`
does not harvest a conversion, so nothing forces a classification and the write
is invisible. It is not free -- the conversion is `escape:
json.RawMessage(largeFixture)`, and because `json` is a library root the
entry-point gate names it too, so two pins stand in front of it -- but the
residual is real and it is what must-fix 5 leaves behind.

**`make` was the only other caller of `containerType`**, and it is the same
question one spelling over:

	type probeMap map[string]string
	var probeCorpus = make(probeMap)
	func init() { probeCorpus["brandnew"] = "{}" }

RC=0 before, RC=1 after -- verbatim the `small_test.go:init` shape the same
file calls "a legend entry and a bar group added to four published figures".
`containerType` has no caller left and is gone; its measured pointer arm
(`func grow(p *[]string)`) is stated in `holderType`, which is where the
`*ast.StarExpr` case now lives. GREEN twice: `make(chan []string, 1)` is still
not a table -- `holderType` is false for a `ChanType`, which is what
`chanElemMade` is for -- and `make([]byte, 0, 16)` is unchanged, both halves
of the channel hand-off still reported.

### Four smaller ones

`readOnlyBuiltins` was the unguarded twin of the map that had just been given
a result judgement, a dead-pin check and two denylists. It is read at a
bare-`Ident` callee, which after the conversion fix above is bench-local funcs
AND conversions to bench-local named types. One line, `"probeHelper": true`,
takes `escape: probeHelper(shapeNames)` to **RC=0** through every gate.
Guarded now on the one property the language fixes: `goPredeclaredFuncs`, all
eighteen builtins, and the three that write -- `delete`, `clear`, `copy` --
may never be exempted. RED on `"probeHelper"` and on `"copy"`; GREEN twice on
read-only builtins over a table and on dropping `"min"`, since completeness is
not a property this map claims.

`"Slice"` is in both `readOnlyCallAliases` (`unsafe.Slice`) and
`readOnlyCallDenied` (`sort.Slice`), and nothing cross-checked the two. Both
refuse, so there is no hole -- but exempting `"sort.Slice"` produced **two
error messages for one cause**, and the overlap was written down nowhere. It
is `readOnlyCallBothDenied` now, checked in both directions, and the denied arm
stops at one message.

Two residuals of `readOnlyCallResults`, both properties of the key, and neither
exploitable in bench/'s import set today. The key is a BARE NAME, so a
judgement written for one package licenses every other package's function of
that name: adding `"bytes.Join"` is RC=0 on `Join`'s sentence, which was
written about `strings.Join`, and `"slog.Error"` would pass on `Error`'s
"nothing -- the harness's own output has no result", which is true of what
`slog.Error` returns while `slog` keeps its arguments in a `Record`. And RETURN
IS NOT ESCAPE: a callee that returns nothing and retains an argument satisfies
all nineteen sentences.

A `chan chan []string` binds nothing, because `holderType` is false for a
`ChanType` and the element of that channel is one. `inner := <-outer; row :=
<-inner; row[0] = "x"` is silent. Measured, it costs a pin anyway: the source
half is reported, `send: inner <- shapeNames` and nothing else, so the shape
still buys a pinned line whose text names the corpus.

## Six must-fixes on the guard round, and the doors were in the guards

An independent sign-off on the round that added the exemption guards returned
NOT MERGEABLE with six must-fixes and five notes. Every mutation below
compiles, is gofmt-clean, leaves `cd bench && go vet` and `cd bench && go test
./...` at RC=0, and is measured against the four gates in
`tools/benchchart/harness_test.go`; every GREEN result was run at least twice.

The shape of the round is the finding. Rounds one through nine found doors in
the WALK -- AST shapes nobody had read. Four of these six are in the GUARDS:
the meta-level the previous round introduced, one map above the thing it was
protecting.

### Two lines widen a language-fixed set, and nothing looked

`goPredeclaredFuncs` is the guard on `readOnlyBuiltins` and `goPredeclaredTypes`
is the guard on `scalarTypeNames`. Both were map literals in the same file as
the maps they guard, so the guard was one edit away from the edit it exists to
stop:

	harness_test.go: readOnlyBuiltins["zzHelper"]   = true
	                 goPredeclaredFuncs["zzHelper"] = true
	bench/:          func zzHelper(rows []string) {
	                     reflect.ValueOf(rows).Index(0).SetString("brandnew") }
	                 func init() { zzHelper(shapeNames) }

RC=0 through every gate, twice, with no pin anywhere. The type twin --
`scalarTypeNames["zzList"]` beside `goPredeclaredTypes["zzList"]`, on
`type zzList []string; var zzTbl = zzList(shapeNames)` with
`func init() { zzTbl[0] = "brandnew" }` -- takes the `index:` finding away and
leaves one `escape: zzList(shapeNames)` that is TRUE of its line, so the whole
price is a pin a reviewer would accept. RC=0 twice as well.

Both maps are fixed by the Go language, so they are now read OUT OF the
language: `go/types.Universe`'s `*types.Builtin` objects are the eighteen
builtin functions and its `*types.TypeName` objects the twenty-two predeclared
types, checked in BOTH directions and BY SIZE. RED on `"zzHelper"`, RED on
`"zzList"`, RED on dropping `"recover"`.

**The size is pinned as a literal on purpose, and that is what closes the last
route.** `types.Universe.Insert` is exported. `zzList` cannot be forged as a
`*types.Builtin` -- `types.NewBuiltin` is unexported -- but it can as a
`*types.TypeName`, and then the derived set agrees with the widened map.
Measured: insert plus both map edits plus the true pin is RED on the count,
`Universe declares 23 predeclared types and this file is written against 22`.
A Go release that changes the predeclared set turns this red, which is correct
rather than unfortunate: `clear` arrived in Go 1.21 and it writes through its
argument.

### `declaresATable` had a `make` arm and no `new` arm

Three lines in `bench/`, no pin and no edit to any map in the gate:

	var zzP = new([]string)
	func init() { *zzP = shapeNames; (*zzP)[0] = "brandnew" }

RC=0 twice. `holderType` answers from `named`, which holds TYPE names, so
`Ident "new"` resolved to nothing and the answer was false. The argument of
`new` is a type exactly as `make`'s first argument is, so it is the same
question and gets the same answer. RED after on both writes; GREEN twice on
`new(int)` and `new(struct{ n int })`, which are not containers.

### `error` was in `scalarTypeNames`, and `error` is an interface

The paragraph above that map states the property -- "cannot hold a corpus" --
and gives `any`'s exclusion as the reason: an `any` holds a map. An `error`
holds whatever implements it. Measured, no pin and no gate edit:

	type zzErr struct{ rows []string }
	func (e zzErr) Error() string { return "" }
	func zzMake() error { var e zzErr; e.rows = shapeNames; return e }
	var zzE error = zzMake()
	func init() { zzE.(zzErr).rows[0] = "brandnew" }

RC=0 twice. **The control is the identical five lines with `any` for `error`,
which is RC=1** on `index: zzE.(zzErr).rows[0] = "brandnew"` -- so the
interface was never the problem, the map's entry for it was. `shapeNames[0]` is
`numbers`: a legend entry on both validate figures and a split `{unmarshal,
numbers, *}` on both unmarshal figures.

`goPredeclaredInterfaces` is the two predeclared types that are interfaces,
`any` and `error`; `comparable` is not one because it may appear only as a
constraint, so no var is ever declared with it. `holdsATable` answers TRUE for
both at a bare `Ident`, `scalarTypeNames` may list neither, and the new map is
held to `goPredeclaredTypes`, which is held to `types.Universe`. It costs
nothing: the whole unmodified `bench/` is RC=0 with `error` answering true, and
`error` as a parameter, a local and a return value is GREEN twice.

### `case *ast.CompositeLit: return true` never read the type

It answered TRUE for `var x = T{...}` whatever T is, which is the
answer-by-exclusion `holderType` replaced -- reachable one spelling over. All
five false positives the file records as closed reopen by writing the
declaration as a literal:

	var zzWG  = sync.WaitGroup{}   call: zzWG.Add(1), zzWG.Done(), zzWG.Wait()
	var zzSB  = strings.Builder{}  call: zzSB.WriteString("hello"), zzSB.String()
	var zzBuf = bytes.Buffer{}     call: zzBuf.WriteString("hello"), zzBuf.String()

Seven findings on correct code, and it blocks `var buf = bytes.Buffer{}` behind
a pin whose message says a corpus was handed out. `if v.Type != nil { return
holderType(v.Type, named) }` is the whole fix: the seven vanish, the only
message left is the ordinary "classify `sync.WaitGroup`" line, and a real
`map[string]string{...}` write stays RED -- `index: zzDocs["brandnew"] =
smallDocs["tiny-64B"]` and `index: zzRows[0] = "brandnew"` both reported.

### The residual was FIVE fixtures, not three, and it needed no exemption

The disclosure beside `benchNonCorpusVars` named three uncovered table vars.
Six of the sixteen are in no content map: `coldDoc`, `corpusCache`,
`widgetFixture`, `smallFixture`, `mediumFixture`, `largeFixture`. Two of the
three it did not name were filed under "held: a dead touch pin" -- and **a
touch pin holds the VAR against an EXEMPTION, not its BYTES.** Editing the
literal in place needs no exemption at all:

	sml_fixtures.go:249   largeFixture  28 123 bytes -> 41
	coldstart_test.go:20  coldDoc       51 bytes     -> 2

Each gofmt-clean, `cd bench && go vet` RC=0, bench tests RC=0, and **RC=0
through every gate THREE TIMES.** `largeFixture` is the `large` group on
`marshal-ratio.svg`, `marshal-throughput.svg`, `unmarshal-ratio.svg` and
`unmarshal-throughput.svg`, all four embedded in README.md; on a THROUGHPUT
figure a 41-byte document does not lower the bar, it inverts the ranking.
`coldDoc` is four more rows on the unmarshal pair (`BenchmarkColdStartUnmarshal`
-> family `unmarshal`, `map.go:69`). `widgetFixture` is drawn on nothing --
`BenchmarkWidgetGet` has no row in `map.go` -- and is pinned anyway, because
that is a fact about the mapper and is one line away from being false.

**The asymmetry that made three look like the whole of it was undisclosed
too:** `smallDocs`'s two documents ARE pinned byte-for-byte, because they are
map-literal VALUES and the element harvest reads them. The five `[]byte(`...`)`
fixtures have no elements to read.

`benchFixtureBytes` is the fourth content map and pins all five by size and
digest. RED on 28 123 -> 41, RED on a SAME-LENGTH edit of `coldDoc` (51 bytes,
different digest), RED on a new unpinned fixture, RED on exempting
`largeFixture` in `benchNonCorpusVars` as a contradiction. Beside it, a
coverage loop makes "in no content map" a red result rather than a paragraph.

**The trigger is derived, not judged, and that is what keeps it off correct
code.** It fires only on a table var whose initialiser mentions a string at
all, so the two canonical reuse-the-buffer declarations this record lists as
the eleventh and twelfth false positives -- `make([]byte, 0, 1024)` and
`map[string]int{}` -- are silent, GREEN twice, and so is `var corpusCache
sync.Map`, whose bytes come from `../testdata` under a `benchTableTouches` pin.

### Fourteenth false positive: `testing.Run`

`for i := range shapeNames { t.Run(shapeNames[i], func(t *testing.T) {}) }` is
`escape: t.Run(shapeNames[i], ...)`; the range-value form beside it is green.
It blocks rewriting a range loop as an index loop, and eight `testing.` methods
were already exempted one map entry away. Neither parameter of `Run` can be a
corpus -- the first is a `string`, the second a function, both fixed by the
testing package's signature -- so this is not a judgement about what the callee
does. RED before, GREEN twice after, and **a write inside the closure is still
reported**: `index: shapeNames[0] = "brandnew"` in the sub-benchmark's body is
RC=1, because `tableWritesIn` walks func literals under the same key.

### `string(table)` had no exemption route at all

`strings.Count(string(largeFixture), "{")` is `escape: string(largeFixture)`
and there was nowhere to put it. `readOnlyBuiltins` cannot hold `string` -- the
guard beside it refuses any name Go does not predeclare as a FUNCTION, and
`string` is a type -- and `benchTableReadOnlyCalls` is keyed `pkg.Func`, which
a bare `Ident` never matches. The only green route was a pin whose message says
a corpus left the walk's sight, which is false of the line. A `[]byte` ->
`string` conversion COPIES.

Answered from the language in three derived conditions: Go predeclares the name
as a TYPE, it is not one of the two predeclared INTERFACES, and `bench/`
declares no type of that name. What survives is `string` and the scalars, and a
conversion to a scalar cannot take a corpus and compile. GREEN twice on
`string(largeFixture)`; RED on `zzList(shapeNames)`, which ALIASES, RED on
`any(shapeNames)`, and RED on `string(shapeNames)` when a probe file declares
`type string []int` -- that shadow does not compile in `bench/`, but the gate
only parses, so the answer does not rest on it.

### Two stale line references and a date that was not true

`CLAUDE.md` and `AGENTS.md` cited `(Makefile:17)` for the `verify:` target,
which is `Makefile:29`; `docs/verification.md` had it right. Two more of the
same class, both older than this round: `docs/verification.md:21` cited
`Makefile:38-44` for `test-cross`, which is at `Makefile:74`, and
`docs/verification.md:114` cited `Makefile:60-63` for the minimum-estimator
rule, which the Makefile does not state anywhere -- `60-63` is `test-tiers`.
All four corrected.

`docs/roadmap.md:222` said `bench/selectivity_test.go` was "committed
2026-08-22"; `git ls-files --error-unmatch bench/selectivity_test.go` does not
match it. The sentence now says the fixture was written into the tree that day,
which is what can be checked from the tree.

### What is still open

`benchUnpinnedContentVars` is the written-judgement route for a fixture built
by a call rather than declared -- `[]byte(strings.Repeat(...))` is RED with no
other green route. It is EMPTY on the tree, which means the route exists and
has never been used; an empty exemption map is not a checked one.

`readOnlyCallResults`' two residuals are unchanged, and `testing.Run` inherits
the first: the key is a BARE NAME, so `Run`'s sentence licenses every other
package's `Run` reached through an identifier `testingIdents` holds.

`immutableConversion` reads a NAME and not a resolved type. It is right for
every predeclared name because those are fixed by the language, and the
shadowing case is checked inline; what it cannot see is a conversion to an
EXTERNAL named type, which is the residual the previous round already recorded
for `json.RawMessage(largeFixture)`.
## The gate covered the names and the data and not the measurement, and four must-fixes beside it

An independent sign-off on the round that closed the guards returned NOT
MERGEABLE with four must-fixes, six notes, and an answer to "is this gate done?"
that mattered more than any of them. Every mutation below compiles, is
gofmt-clean, leaves `cd bench && go vet` at RC=0, and is measured against the
gates in `tools/benchchart/harness_test.go`; every GREEN result was run at least
twice.

The headline is not a hole in the walk. It is a whole QUANTITY the walk never
looked at.

### `b.SetBytes` was pinned by nothing, and it sets the height of every bar

`docs/figures/*-throughput.svg` is drawn from the snapshot's `mbps`.
`tools/benchrunner/parse.go:159-168` reads `mbps` out of the benchmark's own
`MB/s` column, and Go prints that column only when the benchmark called
`b.SetBytes`. So one argument, in one line of `bench/`, is the number every
throughput bar in its group divides by -- and no map in this file held it:

	bench/sml_rows_test.go:63
	  b.SetBytes(int64(len(c.data))) -> b.SetBytes(int64(len(c.data)) * 4)
	    every BenchmarkSMLUnmarshal bar reports 4x MB/s        RC=0 twice
	  n := int64(len(c.data)); if l.name == "ours" { n *= 4 }; b.SetBytes(n)
	    `ours` ALONE shows 4x on marshal-throughput.svg and
	    unmarshal-throughput.svg, and the ratio figures do not
	    move, so nothing on the page disagrees with it         RC=0 twice

The gate covered the NAMES a figure is made of and the DATA under those names,
and after the last round it covered them well. It did not cover the
MEASUREMENT: what the benchmark counts, what it divides by, and how much work
sits inside `b.Loop()`.

**The three quantities were already in hand and nothing multiplied them
together.** Go computes `MB/s` and `ns/op` from one `r.T` and one `r.N`
(`testing.BenchmarkResult.mbPerSec` over `r.T.Seconds()`), so for any row that
called `SetBytes`:

	mbps * nsMin / 1000 == the number the benchmark handed to SetBytes

with `nsMin` and `mbps` in `docs/bench/compare-*.json` and the byte count in
`benchFixtureBytes`. Two checks are built on that identity and it takes both,
because a source edit does not move a frozen snapshot and a frozen snapshot does
not know what the source now says:

	TestEverySetBytesDivisorInBenchIsPinned
	  benchThroughputDivisors: the ARGUMENT SOURCE of all 117 SetBytes call
	  sites, under 35 keys of the form "file.go:function", grouped by text
	  with a count.
	TestSnapshotThroughputDividesByThePinnedFixture
	  benchFixtureThroughput: the argument RESOLVED to a fixture, derived
	  from bench/ and pinned both ways; then the snapshot's two columns
	  multiplied back out against benchFixtureBytes.

Results. Both mutations are RED twice over: the first changes the argument text
AND stops resolving, the second replaces the argument with a local AND stops
resolving. A snapshot re-rendered under the mutation -- the state in which the
damage actually reaches a figure -- is RED on the arithmetic, naming the row,
the implied byte count and the pin: `BenchmarkSMLUnmarshal/large/jsoniter
reports 2078.68 MB/s at 54117 ns, which is 112491.9 bytes per operation, and
sml_fixtures.go:largeFixture pins 28123`. GREEN twice on the tree, and GREEN
twice on a new benchmark that legitimately divides by a pinned fixture once its
two lines are pinned.

**The tolerance, derived and then measured.** `testing.prettyPrint`'s bands each
bottom out at four significant figures, so a printed `ns/op` carries at most
0.050% of relative rounding error; `%7.2f` on `MB/s` adds 0.0036% at the
smallest value in the committed snapshots. Over the 36 `BenchmarkSMLUnmarshal`
rows the largest deviation from the pinned size is 0.030%, inside that bound.
Two rows elsewhere in the same files are not:
`BenchmarkSMLMarshal/small/ours` and `BenchmarkSMLMarshal/medium/jsoniter` in
`compare-2026-08-08.json` sit 0.37% and 0.32% from what their own five sibling
rows agree the divisor is, and printing does not account for it. No explanation
for those two is offered here; what they establish is that the pair can be
further apart than the rounding allows, so the band is set above them at 1% --
33x the largest deviation among the rows this check reads, 2.7x the largest
unexplained one anywhere in the snapshots, and 300x inside the 4x it exists to
catch. Nothing sits between those two scales, so the band has no boundary case
to get wrong.

**What it still cannot see, exactly.** The divisor is one of the two numbers a
throughput bar is made of and the other is the TIME. Moving a `c.mk()` out of
`b.Loop()`, hoisting an allocation into the setup, or dropping a validation pass
makes the bar taller with the divisor untouched and both checks green: nothing
in this repository reads the body of a benchmark loop. Nor does the arithmetic
reach the marshal rows -- `BenchmarkSMLMarshal` divides by `len(want)`, the
re-encoded output, 134/186/2616 bytes against the same three fixtures'
189/2329/28123. `bench/` has 117 SetBytes call sites under 35 function keys
and exactly ONE of them resolves to a pinned fixture; the other 116 divide by a
corpus read from `../testdata`, by a generated document, or by the re-encoded
output, and are covered by the argument pin alone.

### `benchFixtureBytes` was blind to a `const`-hoisted document

	const mediumDoc = `{"person":{"id":"1234"}}`
	var mediumFixture []byte = []byte(mediumDoc)

plus deleting one line from `benchFixtureBytes`: RC=0 on THREE runs. 2329 bytes
to 24, on the `medium` group of all four marshal/unmarshal figures, every one
embedded in README.md -- the damage this file already records for `largeFixture`
at 28123 to 41. The twin, same pin deletion and no declared type --

	var mediumFixture = append([]byte(`{"person":{"id":`), []byte(`"1234"}}`)...)

-- was RC=0 twice: `declaresATable` had arms for `make`, `new` and a conversion
and none for `append`, so the var was not a table and its initialiser was read
by nothing.

**Where the reasoning stopped is the lesson.** The justification for harvesting
only `token.VAR` sits in `harvestBench`: *"a Go constant's value is a constant
expression and can never be a composite literal, so that arm has never yielded a
table and cannot."* That is TRUE of a corpus TABLE. It is FALSE of a FIXTURE --
a fixture is exactly a string constant expression, which is the one thing a
`const` CAN hold. A sentence that was true of the old question was inherited
into a new gate without being re-derived against the new one.

Fixed by resolving package-level string constants in `constStringExpr` and
`mentionsAString`, by an `append` arm in `declaresATable`, and by a fifth
content map: `benchPkgConsts` pins the VALUE of every package-level constant,
by text below 96 bytes and by size and digest above it. It is EMPTY on the tree
and that is the right state -- every `const` in `bench/` is function-local --
with both guards per-entry and both directions checked.

RED after: mutation A on two independent messages (`24 bytes sha256:cc35a324d234`
against the pin, and an unpinned constant), the twin on the content-coverage
check, twice each. GREEN twice on the same `const` with both pins written
correctly. The five shapes that had to stay RED all did:
`[]byte(strings.Repeat("x",100))` and its typed twin, `[]byte{0x7b,0x22,...}`,
a fixture behind `//go:build zzneverset`, and a fixture assigned in `init` from
`os.ReadFile`.

The pin covers numeric constants too, and not as padding. `maps_test.go:49`'s
`[]int{4, 16, 64, 256}` is four of the ten legend entries on
`marshal-ratio.svg` and `marshal-throughput.svg`; hoisting one -- `const nBig =
256`, then `{4, 16, 64, nBig}` -- leaves `tableLits` pinning the identifier
`nBig` and nothing at all pinning the 256.

### `readOnlyCall` normalised `testing.` by NAME, one arm over from where that was removed

The paragraph above `testingIdents` claimed *"the receiver is judged by the type
its name is declared with, never by the name."* It was not, the moment the name
was shadowed:

	type zzSink struct{}
	func (zzSink) Logf(format string, rows []string) {}
	func zzHelperSink(b *testing.B) {
	    { b := zzSink{}                 // local shadow
	      b.Logf("%v", shapeNames) }
	    _ = b
	}

Named `s`: RC=1, `escape: s.Logf("%v", shapeNames)`. Named `b`: RC=0, twice.
`shapeNames` is the corpus list behind both validate figures, and the hand-off
went unreported purely because the identifier was `b`. The laundered set is the
NINE `testing.` names in `benchTableReadOnlyCalls`; `.Run` has the
`benchRunCallSites` counter as a backstop and `Log/Logf/Error/Errorf/Fatal/
Fatalf/Skip/Skipf` have none.

`testingIdentsIn` now binds from parameters and receivers and UNBINDS on any
`:=`, `var` or range clause in the scope. RED after on the `b` spelling as well
as the `s` one; GREEN twice on unshadowed `b.Logf("%v", shapeNames)` and
`t.Logf("%v", shapeNames)`. The removal is scope-blind, which is the
conservative direction and free on the tree: `bench/` shadows `b` and `t` in
four places and none of them is in a function with a `*testing.B` or
`*testing.T` of that name.

### The fifteenth false positive: an alias re-sliced onto itself

	d := largeFixture
	d = d[:16]    RC=1  assign: d = d[:16]
	d = d[1:]     RC=1  assign: d = d[1:]
	e := d[:16]   RC=0  (the control)

Neither writes anything: `d[:16]` is a shorter view of the same array and
assigning it rebinds the local. The only green route was a pin under a message
saying a corpus was built or assigned at run time, which is false of the line --
verbatim the shape closed as the thirteenth (`string(largeFixture)`) and as
`append(shapeNames[:0:0], ...)`. Trimming a fixture to a prefix is ordinary
benchmark code.

Closed by three conditions, each load-bearing and each probed: the target is a
plain identifier (a write through a container stays reported), it is a LOCAL
alias and not a package table (`shapeNames = shapeNames[:2]` truncates the
corpus every figure reads and is still RC=1), and the right-hand side is a slice
expression rooted at the SAME name (`d = append(d[:0], mediumFixture...)` is
still RC=1, with both an `append:` and an `inplace:` entry).

### Four cheap corrections, and one of them was a message about a mechanism that does not exist

**The `readOnlyBuiltins` refusal gave the wrong reason.** It said *"this
exemption is checked first, so the arm that reports `copy(smallDocs, ...)` would
be switched off from here."* Measured: moving `"copy"` into `readOnlyBuiltins`
leaves `copy: copy(shapeNames, ...)` still reported, RED twice.
`tableWritesIn` puts `delete || clear || copy` at the top of its bare-Ident
switch and `case readOnlyBuiltins[...]` at the bottom -- the exemption is
checked LAST. The refusal is right and now says why: the map is defined as the
builtins that can neither write through an argument nor retain one, `copy` is a
counterexample to that sentence, and the case order is the only thing between
the two. The same fact is why `builtinWriters` being an unguarded literal is
harmless -- nothing is exempted through it.

**`types.NewBuiltin` being unexported proved nothing.**
`types.DefPredeclaredTestFuncs()` IS exported and inserts `assert` and `trace`
into the universe as `*types.Builtin`. An `init` calling it is RED --
*"declares 20 builtin functions and this file is written against 18"* -- and it
is the COUNT LITERAL that closes it, not the constructor's visibility. Both
halves of that guard rest on the count and neither rests on a name being
impossible to make.

**A count mismatch told the maintainer 20 != 18 and never which name arrived.**
The loop `continue`s past both direction checks, which is right, and those were
the only two loops that would have printed the difference. It now prints the set
difference before the `continue`: `In the language and not in
goPredeclaredFuncs: [assert trace]`.

**`incdec:` was absent from the taxonomy its own message enumerated.** The
`benchTableTouches` failure listed `index:`/`assign:`/`append:` and the walk had
emitted `incdec:` since the `*ast.IncDecStmt` arm landed -- `probeCounts["k"]++`
is one, and this file's twelfth false positive is exactly that entry. The
message is now built from two lists, `benchTouchWriteKinds` and
`benchTouchHandOffKinds`, and every harvested prefix is checked against them, so
an arm that emits a prefix no list holds is RED rather than a maintainer sent
looking for an arm the message does not mention. RED on dropping `"index"` from
the list; RED on a `builtinWriters` key missing from it.

### A fourth stale Makefile reference, and a fifth

`docs/verification.md:90` cited `(Makefile:101-103)` for *"compare against
encoding/json and demand the same bytes and the same error-or-not"*; that text
is at `Makefile:169-171`, and `101-103` is `HUGE_BYTES ?= 1e9`, a blank line and
`test-huge:`. It was a context line in the diff of the round that corrected
`17`->29, `38-44`->74-80, removed `112-114` twice and `107-109`, and rewrote
`60-63`.

Sweeping every `Makefile:` citation in the docs afterwards found a fifth, in a
file that round did not touch: `docs/architecture.md:44` cited
`(Makefile:132-135)` for *"`bench/` is a separate module so `go get` of this
library pulls none of sonic, goccy, gjson and the rest"* -- lines that are
`BENCH_OUT ?= ...`, a blank line, a `.PHONY` line and another blank. The
sentence it is quoting is at `Makefile:208-210`. Both corrected. The other four
citations check out: `Makefile:29` for `verify:`, `74-80` for `test-cross`,
`1-8` at `docs/verification.md:409`, and the `60-63` at `:115`, which is a
correction describing itself.

## A pin on the spelling of a value is not a pin on its value

A fourth independent review, on the same uncommitted tree, returned NOT
MERGEABLE with seven must-fixes. Its measured core reproduces in full: the 117
`b.SetBytes` sites under 35 keys, the single one that resolves, the
`{small→189, medium→2329, large→28123}` fixtures, `len(want)` at 134/186/2616,
the 0.0304% worst unmarshal deviation, the 33x/2.7x/300x band ratios, and the
`519.67 × 4 = 2078.68 → 112491.9` red probe row.

No benchmark was run and no figure was re-rendered. Every number below comes
out of the two committed snapshots, out of `bench/` as it stands, or out of a
render to a scratch directory. `git diff --stat -- docs/figures/ docs/bench/`
is empty.

**The one sentence the round is about.** The argument pin grouped SetBytes
calls by TEXT, so it held the spelling of a divisor and nothing anywhere held
its value:

	b.Run(fmt.Sprintf("%s/ours-Parse", name), func(b *testing.B) {
	    var p ours.Parser
	    src := data
	    data := make([]byte, 4*len(src))   // added
	    b.SetBytes(int64(len(data)))       // TEXT UNCHANGED
	    for b.Loop() { p.Parse(src) }
	})

gofmt-clean, `cd bench && go vet` RC=0, and RC=0 through every gate in
`tools/benchchart/harness_test.go` **twice** — and RC=0 after a re-render too,
because nothing resolves `len(data)` to a number for `BenchmarkCorpus`: its
divisor is a corpus read at run time, so the numeric half has no opinion about
it and never will. The `this` column of `parse-throughput.svg`, embedded at
README.md:652, would have read 4x for good. Entry 82's *"the argument pin is
the whole of their cover"* was false against this shape, and so was the gate's
own failure message.

Fixed by resolving the BINDING of the argument's root and pinning it beside the
text: `int64(len(data)) [data := loadCorpus(b, name)]`. `ancestorsAt` builds the
ancestor chain `ast.Inspect` does not give, and `bindingAt` walks it from the
innermost scope out — parameters, named results, receivers, `:=`, `var`, range
clauses, `if`/`for`/`switch` init, type-switch and select clauses — stopping at
the first declaration, which is what shadowing means. RED after; GREEN twice
before.

**The resolver resolved PAST a shadow and answered with confidence.** `spans`
matched the SetBytes root by NAME against the enclosing range variable, so an
inner `c := c` was invisible:

	src := c.data
	c := c
	c.data = make([]byte, 4*len(src))
	b.Run(c.name+"/"+l.name, func(b *testing.B) {
	    b.SetBytes(int64(len(c.data)))     // TEXT UNCHANGED
	    for b.Loop() { v := c.mk(); l.f(src, v) }
	})

GREEN twice. `benchFixtureThroughput` went on reporting
`small -> sml_fixtures.go:smallFixture` — confidently wrong, the run-time
divisor being 756 rather than 189 — and all eighteen `BenchmarkSMLUnmarshal`
bars read 4x. A span is now used only when it IS the declaration `bindingAt`
finds; the same guard closes the `fixtureKey` arm, where a local in front of a
package-level fixture had the same effect. RED after, on both halves.

**`setBytesDivisors` skipped every method.** `fd.Recv != nil` sat in the guard
beside `fd.Body == nil`, so a receiver was enough to leave the walk:

	type scaler struct{}
	func (s scaler) set(b *testing.B, n int) { b.SetBytes(int64(n) * 4) }
	...
	    b.SetBytes(int64(len(c.data)))   // pinned, unchanged
	    var sc scaler
	    sc.set(b, len(c.data))           // last write wins

GREEN twice. The control matters: a package-level FUNC with the same body is
RED, and `var fourx = scaler{4}` is RED via `benchTableNonLiterals`. Only the
receiver form escaped, one word away from two shapes that did not. Methods are
now keyed `"file.go:(recv).name"`, the spelling the tableTouches harvest
already used; they contribute no resolved row label, because `resolved` is
keyed by benchmark function name and a method's name is not one.

**The by-NAME laundering was open one binding form over.** `testingIdentsIn`
joined a name from a parameter and left it again on `:=`, `var` and a range
clause — and a func literal's PARAMETER is a binding position that wrote to
neither half:

	func zzHelperSinkB(b *testing.B) {
	    func(b zzSink) { b.Logf("%v", shapeNames) }(zzSink{})
	    _ = b
	}

	parameter named `s`   RED   escape: s.Logf("%v", shapeNames)
	parameter named `b`   GREEN, twice

Identical bodies, one identifier apart. A NAMED RESULT and a METHOD RECEIVER of
a non-testing type were the same hole in the next field list over; all three
measured, all three RED after. The receiver one became reachable the moment the
method fix above landed. `switch b := x.(type)` and `select { case b := <-ch: }`
do unbind — verified RED, those claims held.

**"bench/ shadows `b` and `t` in four places" was wrong twice over.** Running
`testingIdentsIn`'s own rules over every `FuncDecl` in `bench/` reports NINE
under the three statement forms — five of them unlisted: `huge_test.go:303`,
`scale_gen.go:61`, `selectivity_test.go:161`, `:308`, `stream_test.go:25` — and
THIRTEEN once the parameter form is counted, the four new ones being
`handwritten_test.go`'s `appendStr`, `appendUser`, `appendStatus` and
`appendSearch`. The substance held: not one of the thirteen is in a function
that has a `*testing.B` or `*testing.T` of that name to lose, so the removal
stays free on the tree. Only the count and the enumeration were wrong, and a
count nobody derived is the shape this file exists to catch.

**The 1% band was not "what printing can produce".** It was derived as 0.050%
from `testing.prettyPrint` plus 0.0036% from `%7.2f` *"at the smallest MB/s in
the committed snapshots (140.17)"* — and then set at 1%, twenty times its own
derivation, to sit above two rows that did not fit and had no explanation.
140.17 is not the smallest MB/s: the smallest is **11.10**,
`BenchmarkShapeValid/gsoc-2018/goccy` in compare-2026-08-08.json, and **34** of
the 1 180 rows with an MB/s column sit below 140.17. At the true minimum the
absolute 0.005 of `%7.2f` is **0.045%**, 12.5x the figure quoted. The 0.050%
prettyPrint half is exact and stands.

Applying the DERIVED bound to all 1 180 rows finds **four** deviant rows, not
two, and compare-2026-08-07.json has none of them:

	row                                        ns    MB/s     implied  siblings
	BenchmarkSMLMarshal/small/ours             91   1467.11   133.507     134
	BenchmarkSMLMarshal/medium/jsoniter       229    809.63   185.405     186
	BenchmarkMarshalMap/int/n=4/sonic-std     282    293.85    82.866      83
	BenchmarkMarshalMap/struct/n=4/sonic-std  436    639.11   278.652     279

The two that had been missed are in `BenchmarkMarshalMap`, whose `n=4` group
entry 82 itself calls a legend entry on `marshal-ratio.svg` and
`marshal-throughput.svg`.

**And there is a better test than comparing with siblings.** `b.SetBytes` takes
an `int64`, so `mbps * nsMin / 1000` must recover an INTEGER. For these four the
print-rounding window contains none — [133.4992, 133.5148], [185.3636,
185.4469], [82.8496, 82.8818], [278.6178, 278.6861]. **They are not deviant,
they are arithmetically impossible**: no single `testing.BenchmarkResult` can
print such a pair. The tolerance is replaced by that window, which needs no
fixture pin and reads every row rather than the 36 one benchmark contributes.
Over the 36 it does read, the tightest fit is
`BenchmarkSMLUnmarshal/medium/goccy` at [2327.5002, 2329.0840] against a pinned
2329 — inside, and 0.0304% out. A +0.5% perturbation of one MB/s column was
GREEN twice under the 1% band and is RED under the window.

**The cause of the four is unexplained, and is written down as unexplained.**
Ruled out: `tools/benchrunner/parse.go`'s `minSample` pairs the MB/s with the
minimum's own line and the commit that made it do so predates both snapshots;
`BenchmarkResult.String` and `mbPerSec` derive both columns from one `r.T` and
one `r.N`; the snapshot carries no third column that could disagree. All four
have an exactly-integer `nsMin`, which is a coincidence with no mechanism
behind it rather than a lead. `benchImpossibleSnapshotRows` names them in both
directions, so a re-render either clears them — and the entry has to go, or the
gate is red — or reproduces them with something to look at. Guessing at a
mechanism and widening a band to fit the guess is what produced the 1%.

**A7: the other of the two numbers a bar is made of.** Three mutations were
RC=0 through every gate and would have stayed RC=0 through a re-render, each
making a published bar taller with the divisor untouched: `v := c.mk()` moved
out of `b.Loop()`; `var v canadaFC` hoisted into the setup; and
`p.Parse(data)` → `p.Scan(data)` under the `ours-Parse` label, which
`benchLibraryEntryPoints` cannot see because `p.Parse` is a method on a local
rather than a `pkg.Func` selector. `benchRunClosureBodies` pins the whole
`*ast.FuncLit` body of every `b.Run` closure as source text — 147 closures over
42 keys, the same 147 `benchRunCallSites` counts — grouped by
`countedSorted` so a body appearing twice is two bars. The whole closure and
not the `for` body: a hoist moves a statement ACROSS the loop boundary, so one
string catches both directions with no boundary logic to get wrong. All three
RED after, GREEN twice before; the third collapses `ours-Parse` and `ours-Scan`
to one distinct body and is caught by the count.

`nsMin` and `benchFixtureBytes` are the wrong material for this class and A7
had to be source-side. Nothing in the tree pins an expected TIME, and the one
measured quantity a hoisted allocation certainly moves is not in the snapshot
at all: `tools/benchrunner/main.go`'s `bench` struct stores `name`, `nsMin`,
`mbps` and an error, and nothing else — no `allocs/op`, no `B/op`, though
`bench/` calls `b.ReportAllocs()`. The cost, stated: any benchmark-body edit is
red until re-pinned, which is the contract `benchTableNonLiterals` already
carries one table over.

### Five more, taken

**`benchPkgConsts` could not see position inside an `iota` block.**
`pinConstValue` rendered specs 2..n as *"(no value of its own: repeats the
previous spec)"* with no index. One blank spec — three characters —

	const ( nSmall = 4 << (2*iota); nMid; nBig )    //  4, 16, 64
	const ( nSmall = 4 << (2*iota); _; nMid; nBig ) //  4, 64, 256

takes `nMid` 16→64 and `nBig` 64→256 with every pin unchanged: the specs still
repeat the previous one and its expression is untouched. Two of the ten legend
entries on two figures renamed, and the figure grows two identical `n=256`
groups. GREEN twice before, RED after — the spec's `iota` index is rendered, so
a spec that MOVES is red though its text did not change.

**`len(want)` is correct behaviour AND an unpinned second divisor.**
`BenchmarkSMLMarshal` divides by the re-encoded output, which is right — a
marshal benchmark measures the encoder over what the encoder writes. 134, 186
and 2616 are not properties of the fixture files but of `SmallPayload`,
`MediumPayload` and `LargePayload`. One emitted field added to `SmallPayload`
takes 134 to 144 with every `tools/benchchart` gate green, because the source
still says `int64(len(want))` and no snapshot pin reads a marshal row. Pinned in
`bench/`, where the number can be computed, following
`selectivity_test.go:TestTheDepthFixturesAreTheSizesTheRecordQuotes`, which
pins `len(depthDoc(256)) == 1543` for the same class of divisor. RED after,
GREEN twice before.

**The sixth kind of content: the on-disk corpora.** Every pin in
`harness_test.go` reads Go source. The documents the benchmarks actually run on
are not in Go source — `loadCorpus` opens
`../testdata/bench/corpus/<name>.json.gz` — and `len()` of those bytes is the
divisor for most of the 117 SetBytes sites and for every corpus bar on five
published throughput figures. Nothing held them. `benchCorpusFiles` pins all
twelve by decompressed size and digest and by gzip size and digest, so a
recompression is visible as itself and a corrupt archive cannot hide behind the
size. Replacing `twitter.json.gz` with a quarter-size document — 631515 →
140170 bytes — is RED after and GREEN twice before.

**Three false-positive messages named the wrong cause.** `switch b := x.(type)`,
`select { case b := <-ch: }` and `b := b` anywhere in a throughput benchmark
redden two tests with a message saying the benchmark *"was renamed or deleted,
or it stopped reporting throughput at all"*. The scope-blind removal is by
design; the message was not. Both now name the shadow as the third cause and
point at `testingIdentsIn`, and the A7 message says the same.

**Left alone, deliberately.** Rewriting `for _, c := range smlCases()` as an
index loop reddens `TestSnapshotThroughputDividesByThePinnedFixture` — a
behaviour-preserving refactor blocked. It is correctly messaged and it is the
conservative direction.

### What a re-render would do to the ten committed figures

Rendered `compare-2026-08-08.json` — the snapshot all ten figures carry in
their footnote — through the working tree's mapper into a scratch directory.
**Two of the ten change, and no bar is added or removed from any of them:**
`<path>`, `<rect>` and `<text>` counts are identical in all ten.

	figure                     paths   changed
	parse-throughput.svg          88   8 bars, all currently drawn at ZERO
	parse-ratio.svg               86   all 60 bars move; the log axis rescales
	the other eight               —    byte-identical

The eight are `fastjson` and `minio` against the four `BenchmarkSmall` corpora
— `config-2KB`, `list-20KB`, `small-200B`, `tiny-64B`. `BenchmarkSmall` had no
`parentPrefixes` entry, so its rows fell to family `other` and were drawn
nowhere; the op suffix rescued `ours-Parse`, `goccy-Valid` and `stdlib-Valid`,
and the eight bare rows had nothing to rescue them. On `parse-ratio.svg` the
same eight arriving moves the decade span from 137.72 to 114.35 units, so every
one of the 60 bars is repositioned by an axis rescale.

**The `marshal-ratio.svg` 2.82x overstatement is NOT fixed.** The figure
re-renders byte-identical, `corpuslessRatioOperationMismatches` still records
`{marshal, stdlib} = "9.6394x BenchmarkMarshalIndentRow ÷
BenchmarkMarshalStruct"` for this snapshot, and the mapper's own comment says
the fix is renaming benchmark rows. A re-render today reproduces it exactly.

**And a fresh run would not reproduce it exactly — which is worse.** `buildRows`
is last-write-wins over the snapshot's row order, and `bench-suite` passes no
`-shuffle-seed`, so the seed is time-based and "later in the file" is a coin
toss taken at measurement time. Re-derived independently: **92 of 257 charted
cells have more than one benchmark in them, and 51 of the 92 change winner
between the two committed snapshots** with no code change. Fifteen of the
colliding cells are corpus-less — the bars labelled by library alone, where
nothing on the chart hints that several benchmarks are in play — and eight of
those fifteen flip. The marshal-ratio denominator is the worst of them:

	cell {marshal, "", this}   10 candidates    37529 .. 140406 ns   3.74x spread
	cell {marshal, "", sonic}   2 candidates    35226 .. 387458 ns  11.00x spread
	cell {marshal, "", segmentio} 2 candidates  95285 .. 470251 ns   4.94x spread
	cell {marshal, "", stdlib}  2 candidates   112031 .. 479944 ns   4.28x spread

A single corpus-less `marshal-ratio.svg` bar is a quotient of two of those
lotteries and can land anywhere across roughly **41x** between two runs of
identical code on identical hardware. `{marshal, "", this}` already flipped
`ours-MarshalTo` → `ours-opts=both` between the two committed snapshots, and
`{unmarshal, "", stdlib}` flipped `UnmarshalStruct` → `ColdStartUnmarshal`,
which is the 751x move entry 82 recorded. Until the colliding rows are renamed,
the corpus-less bars on `marshal-ratio.svg`, `streaming-ratio.svg` and
`unmarshal-ratio.svg` are not reproducible measurements and no re-render makes
them so.

## The chart mapper was wrong in five ways, and the figure design in two more

**2026-08-22.** Entry 83 said the 2.82x marshal overstatement was not fixed and
that a re-render reproduced it exactly. This is the round that fixed it. Every
number below was rendered to a scratch directory against BOTH
`compare-2026-08-08.json` and the fresh `compare-2026-08-22.json`; nothing in
`docs/figures/` was written.

**What the mapper was doing.** `classify` read `segs[len-2]` as the corpus and
dropped everything else in the name, split the library at the LAST `-`, and
`buildRows` then took last-write-wins over a shuffled snapshot.

	snapshot                 charted cells   colliding   worst spread in one cell
	compare-2026-08-08.json            257          92   13,593x {streaming,"n=10000",gjson}
	compare-2026-08-22.json            305         124   12,565x {streaming,"n=10000",gjson}

The 08-22 row read `722x {unmarshal,"",stdlib}` when this entry was written,
and 722x is that cell's value on 08-08, not on 08-22. Re-derived on the
pre-round mapper — HEAD's `classify` with only the seven new parent prefixes
added, the baseline that reproduces 257/92, 305/124 and 13,593x exactly —
`{unmarshal,"",stdlib}` is **695x** on 08-22 (3,721 ns against 2,587,766) and
722x on 08-08, and the worst cell on 08-22 is the same one as on 08-08.

Decomposed: 30 collisions from the dropped name segment
(`MarshalMap/int/n=16/ours` and `MarshalMap/struct/n=16/ours` were one bar), 48
from `BenchmarkShapeDecodeMap` and `BenchmarkUnmarshalAny` measuring the same
decode over the same twelve shapes with the same four libraries, 32 from the
`BenchmarkArrayDepth*` twins sharing `d4`..`d256` with `BenchmarkDepth*`, and
about a dozen from two parents measuring different OPERATIONS: an indented
marshal over a plain one, a decode over an encode, a cold start over a warm one.

**The 2.82x, exactly.** `{marshal, "", stdlib}` was fed by
`BenchmarkMarshalIndentRow/stdlib` and divided by
`BenchmarkMarshalStruct/ours-opts=both`, and `BenchmarkMarshalIndentRow/ours`
— 140,406 ns, in the same file — lost the denominator cell on file order.
140406/49790 = 2.820, which is why stdlib, segmentio and sonic were all
overstated by the identical factor. 9.6394x was also `maxRatio`, so it set
`Y.Max = 11.0853` for the whole figure.

**Five mapper changes.** The corpus is the whole path between parent and
library; `splitLibrary` finds the library on either side of a dash, in a
dash-prefix or in any field (`unsorted-ours` was library `other`, and 24 of the
26 rows in the `other` column of `marshal-*.svg` were that); a variant that is
not an operation qualifies the X CATEGORY, so `sonic` and `sonic-std` are two
columns instead of one bar; `parentCorpusTags` names what a parent measures
when its sub-names do not (`indent`, `decode`, `encode`, `coldstart`, `any`,
`array`, `twitter`); and `buildRows` returns an error naming the cell and every
candidate instead of picking one.

**A mapper tag reaches the 2.82x and a rename does not.** Two independent
reviews both said the operation mismatches could only be fixed by renaming rows
in `bench/`. A rename only reaches names measured AFTER it, and every committed
snapshot holds the old ones — so a rename alone fixes the next run and leaves
the two committed figures still drawing the old cell. The tags are applied
idempotently and `bench/` carries the segment as well, so the old and new names
land in the same cell; `TestEveryRenamedBenchRowLandsWhereTheOldNameDid` is
what says so.

**Measured and REVERTED: `sorted`/`unsorted` as an x-axis qualifier.** Moving
those two path segments out of the corpus halves the marshal legend, 41 series
to 29. It also empties `{marshal, "decoded/twitter", this}` — the baseline for
that corpus becomes `this-sorted`, `buildRatioPlot` drops a corpus with no
plain `this`, and **72 measured rows vanished from the figure with nothing
saying they had.** Reverted; configuration path segments stay in the corpus.

**What no mapper change can fix: 183 cells do not go in one 8x5-inch chart.**
Drawn honestly the marshal family is 41 legend series against 18 x categories,
and the bars come out a fifth of a millimetre wide — rendered and looked at,
not assumed. The published figure fitted only because the mapper collapsed 36
`MarshalDecoded` rows into the two bars `sorted` and `unsorted` and 36
`MarshalMap` rows into four bars `n=4`..`n=256`. Both parents are routed to
`other`: that removes six bars which stood for 144 measurements and no bar that
was ever its own measurement. They are owed their own figure pair, which is a
new file in `docs/figures` and a new README embed — not done here.

**Two renderer defects found while looking at the output.** The legend is drawn
INSIDE the plot at top-left, which is where the `this` column is: on the
committed `unmarshal-ratio.svg` it covers the baseline column. And the title
carries the machine, the Go version, the tier and the date, and is clipped at
both ends on every committed figure — `marshal-ratio.svg` reads "rshal — time
relative to this library (1.0 = this library; omarchy, go version go1.26.2 …".
The legend now draws into a strip the plot does not use and the title shrinks
until it fits. First attempt at the title measured `Rectangle(...).Max.X`,
which for an XCenter style is HALF the width, so the loop was a no-op and the
title stayed clipped; the SVG's own `font-size` attribute is what caught it.

**`streaming-throughput.svg`'s Y axis ran to 2e+07.** `BenchmarkReadme/n=10000/
gjson-Get` is a lazy path lookup that stops at the first match while
`b.SetBytes` claims the whole document: 22,155,773 MB/s, a rate nothing ran at,
and it won its cell and flattened every real throughput on the figure into the
baseline. `jsonparser` was the same operation at 247,447 MB/s, drawn in the
`other` column because it was missing from `knownLibraries`. Both now carry a
`Get` suffix that routes them off the charts. The axis is 1,800 MB/s.

**The goccy validate disclosure.** Every `goccy` row in the validate family
goes through `goccyValidIsADecode`, and README.md says so only under
`validate-ratio.svg`; `validate-throughput.svg` sits twenty-three lines lower
with nothing beside it, and an SVG travels alone once anyone links to it. Not
fixed by a per-series footnote (the renderer has none) and not fixed by
dropping the column (that deletes four measured columns to fix a caption): the
x-axis LABEL of both validate figures now carries it, which moves no bar.

**After.** 0 colliding charted cells in all three committed snapshots, 0
charted rows with an unknown library where there were 33, 0 charted series with
an empty legend label where there were three — this entry said four, and the
three examples it gives are all of them: `marshal`, `streaming` and
`unmarshal` each drew exactly one corpus-less series, and `parse` and
`validate` drew none. 43 charted rows keyed on the empty corpus, in three
families. `marshal-ratio.svg`'s `Y.Max` on
`compare-2026-08-08.json` falls from 11.085 to 3.931; `unmarshal-ratio.svg`'s
RISES from 6.600 to 307.68, because the cold-start rows were being divided into
a warm baseline and drawing at 0.0084x, and sonic's first call really is 281x
its steady state. All ten figures change on a re-render, where before this
round eight of the ten were byte-identical.

## The mapper was right and the drawing was ungated: four defects a reader sees and five mutations nothing caught

**2026-08-22.** Entry 84 fixed the mapper and an independent sign-off confirmed
it: every charted cell unique on all three snapshots, every row resolving to a
real library and corpus, 36/36/20 renamed benchmarks landing in the same cell
under both names, the 2.82x gone. It also said all ten figures were ready to
render. Three were. This is what the other seven needed, and every number below
was rendered to a scratch directory and looked at; `docs/figures/` was not
written.

**The x-axis labels were painted over by the bars.** gonum's
`horizontalAxis.draw` anchors a tick label `descent` ABOVE the axis line,
`NominalX` zeroes the tick length so nothing pushes it back down, and
`Plot.Draw` draws tick labels BEFORE the plotters. A rotated label therefore
reaches `Rectangle(label).Max.Y + descent` up into the figure and the bars are
drawn on top of it. Measured against the 5 pt of `Axis.Padding` that was the
entire clearance, on `compare-2026-08-22.json`:

	figure         longest label                  rise    inside the plot
	marshal-*      sonic-default-NOT-comparable   31.8    +26.8
	unmarshal-*    this-Parse+Unmarshal           22.6    +17.6
	streaming-*    gjson-Valid+Get                16.8    +11.8
	parse-*        fastjson                        5.3     +0.3
	validate-*     goccy                           4.0     -1.0

On the re-rendered `marshal-throughput.svg` a reader saw
`sonic-default-NOT-compar`: the last eight characters gone under the
`sonic-std` and `stdlib` bar groups. THIS DEFECT IS NEW WITH THE MAPPER FIX —
under the old mapper that column was `other`, five characters at 0.4 rad, and
nothing rose far enough to notice. The comment in `tickRotation` asserted the
opposite in so many words: "0.6 separates `sonic-default-NOT-comparable` from
`sonic-std` and stays below them."

Rotating cannot fix it, because every angle rises and a bigger one rises
further. `Axis.Padding` is added to the x axis's reserved height in
`horizontalAxis.size()` and to nothing `horizontalAxis.draw()` positions, so it
moves the bottom of the DATA canvas up and leaves the labels where they are:
`xTickPadding` sets it to the measured rise plus gonum's own default, and
`figureSize` adds the difference to the canvas height so no bar loses room.

**A legend where one colour named two series.** `palette` had ten entries and
`bar.Color = palette[i%len(palette)]`. Separating every corpus took unmarshal
from 17 series to 32 and validate from 12 to 24, so on the re-rendered
`validate-ratio.svg` ALL TEN colours were doubled: `apache_builds`/`d64` both
`#1F77B4`, `array/d16`/`github_events` both `#FF7F0E`,
`array/d256`/`gsoc-2018` both `#2CA02C`, down the whole legend. Four figures
were in that state — unmarshal 32 series with 22 sharing, validate-throughput
24 with 14, validate-ratio 20 with 10. The palette is tab10 then tab20's ten
light companions then tab20b: forty distinct fills, the first ten byte-identical
to the old ones so a legend that fits in ten is drawn as it always was.

**A render that failed left `docs/figures/` half-updated.** The collision error
is raised before any write — `buildRows` runs first — but no other error path
was. Reproduced twice, `nsMin` set to 0 for `BenchmarkUnmarshalStruct/ours` in a
scratch snapshot:

	2026/08/22 18:55:10 unmarshal ratio: plotter: NaN data point
	RC=1
	files left: parse-ratio parse-throughput validate-ratio validate-throughput

Against `make bench-charts`, whose `-out` is `docs/figures`, that is a README
carrying four figures from one snapshot and six from another, each with its own
machine and date in its own title. Everything is drawn into a temp directory
inside `out` and renamed in only after the last one is written.

**FIVE MUTATIONS TO THE RENDERER, EVERY GATE GREEN.** `chartedAxes` pins the
data thoroughly: every mutation to the classifier goes red, most with four to
six failing tests. Nothing pinned the drawing. Each of these compiles, is
gofmt-clean, and was RC=0 across the whole repository:

	main.go  barWidth: delete the cap, `return max`               6/10 SVGs
	main.go  tickRotation: `_ = longest; return 0.4`              6/10
	main.go  the title loop: `r.Max.X-r.Min.X` -> `r.Max.X`       5/10
	main.go  save: legend strip and crop -> `p.Draw(dc)`         10/10
	main.go  familyXLabels: empty the map                         2/10

The third is this command's own disclosed first-attempt bug — "the loop was a
no-op and the title stayed clipped" — reintroducible with nothing red.
Three names moved to make that possible, and the older entries above still use
the old ones: `renderThroughput` is `buildThroughputPlot` and returns the plot
instead of saving it, `renderRatio` is gone into `render`, and `save`'s canvas
sizing and title shrink are `figureSize` and `fitTitle` so a gate can read the
numbers they produce.

`render_test.go` is the other half of `chartedAxes`: `chartedDrawing` pins the
tick rotation, the x padding, both bar widths, both canvases and the title's
font size after `fitTitle`, per family per snapshot, and beside it
`TestNoTickLabelIsDrawnInsideThePlot`, `TestThePaletteHasAFillForEverySeries`,
`TestTheRenderedFigureKeepsTheLegendAndTheDisclosure` (which reads the written
SVG) and `TestARenderThatFailsLeavesTheFiguresAlone`. All five mutations are
red, and so are four more written as the red probes of the new gates: the
padding assignment deleted, the palette cut back to ten, one palette entry
duplicated, and the temp directory removed.

**Four errors in the record and the inventory, corrected above and in
`docs/verification.md`.** Entry 84's worst-spread row for `compare-2026-08-22`
said `722x {unmarshal,"",stdlib}`; 722x is that cell's value on 08-08, the
08-22 value is 695x, and the worst cell on 08-22 is `{streaming,"n=10000",
gjson}` at 12,565x — the same cell as the row above it. The baseline for that
is `HEAD`'s `classify` with the seven new parent prefixes added and nothing
else; it reproduces 257/92, 305/124 and 13,593x exactly. "Four empty legend
labels" is three: `marshal`, `streaming` and `unmarshal` each drew exactly one
corpus-less series and the entry's own three examples are all of them.
`docs/verification.md` listed `TestTheWinnerOfEveryCorpuslessCollidingCellIsPinned`
among the snapshot gates and no such function exists anywhere in the tree —
removing it was right, the inventory kept the name — and it said "Eight tests
in that file" where `harness_test.go` declares eleven. And `familyXLabels`'
comment listed `BenchmarkScale` among the parents feeding the goccy column:
all three snapshots carry `"skipped":[{"name":"BenchmarkScale",...}]` and zero
`BenchmarkScale` rows, so it feeds nothing.

**Nothing was deleted, and the dangling gate name is the only trace.** The
claim that three collision-pin tests were deleted in entry 84's round is false:
`git diff` contains no deleted `func Test` and `git status` no `D`. HEAD's
`map_test.go` held two tests and both survive. What changed is two fabricated
cases inside `TestClassify`, replaced with names all three snapshots really
hold, which is right. The three pins the inventory named went out with the
thing they pinned in an earlier round.

**Recorded, not fixed: `streaming-throughput.svg`'s tallest bar is still a lazy
path get, and `this` has no bar beside it.** `gjson-Get` at 22,155,773 MB/s is
gone, but `gjson-Valid+Get` at about 1,700 MB/s now wins the figure against
this library's 420–650 — and in the `n=100`/`n=1000`/`n=10000` series this
library has no bar at all, because its Readme rows carry `-Parse` and `-Scan`
suffixes and land in the parse and index families. On `streaming-ratio.svg`
three of seven x categories are labelled and empty. `xWithNoRatioBar` pins it,
so the gate knows; nothing on the figure told the reader. Measured across the
snapshots: **26 charted cells per snapshot, the identical set on all three,
are drawn on a throughput figure and silently absent from the matching ratio
figure** — the eighteen streaming ones above and eight validate cells on
`config-2KB`, `list-20KB`, `small-200B` and `tiny-64B` where only goccy and
stdlib were measured. The blockquote below is what says so to a reader; it
costs one paragraph and moves no bar, which is the same trade the goccy
validate disclosure took.

The mirror of it is on `parse-ratio.svg`: `n=100`, `n=1000` and `n=10000` are
three legend entries under which nothing is drawn at all. Those corpora have a
`this` baseline — `BenchmarkReadme/n=*/ours-Parse` — and no rival, because
every other library's Readme row is a stream decode and lands in the streaming
family, and a bar at exactly 1.0 has zero height. Three coloured swatches
naming three empty series. Not fixed here: it needs the renderer to drop a
series with no bar, which changes the legend on a published figure.

**Two comments described the pre-round tree in the present tense, both
corrected.** `bench/easyjson_rows_test.go` said
`BenchmarkEasyjson/unmarshal-twitter` classifies to `{other,"",other}`;
measured, it is `{other,"unmarshal-twitter",other}`, because the corpus is the
whole path now. It also described a `{unmarshal, twitter, this}` collision that
no longer exists. `bench/text_test.go` had the right conclusion and the wrong
reason: `BenchmarkTextOps/twitter/Valid/goccy-Valid-is-a-decode` is
`{validate,"twitter/Valid",goccy}`, not the ShapeValid cell
`{validate,"twitter",goccy}` — twelve NEW baseline-less singleton cells, one
per shape, not a collision with the published figures.

**`map.go`'s dash-prefix pass is unexercised, and now says so.** No key in
`knownLibraries` contains a dash, so the longest-dash-prefix loop can only ever
succeed at n=1, which is what the any-field pass below it would have done.
Measured: reversing it to shortest-first compiles, every gate stays green and
0 of the 10 SVGs differ. It is kept for the first `go-json`-style name added to
the table, which would otherwise read as library `go` with variant `json`.

**The README paragraph that becomes false on the re-render.** The text under
the figures currently ends "the re-render is owed and needs a quiet machine;
until it lands, the figures below are the old mapper's output and the numbers
in the tables above are the ones to read." That is accurate until
`docs/figures/` is written and false the moment it is. The replacement, to land
in the same commit as the render:

> `tools/benchchart` no longer draws any of them: a cell two benchmarks
> classify into stops the render and names both. The figures below are the
> fixed mapper's output, re-rendered from
> `docs/bench/compare-2026-08-22.json`, and the ten titles name the machine,
> the tier and the date they were measured on. The whole account, with the
> counts and what was measured and reverted, is in
> [docs/wrong.md](docs/wrong.md).

and the first sentence of the block above it — "**The ten committed figures
were drawn by a chart mapper that has since been fixed, and all ten change on a
re-render.**" — becomes "**The ten figures below were re-rendered after the
chart mapper was fixed; the account of what it was doing is kept because the
numbers in it are what the old figures showed.**"

A second blockquote lands with it, under `streaming-throughput.svg`, for the
26 cells that are on a throughput figure and on no ratio figure:

> **The tallest bar on the streaming throughput chart is a lazy path lookup,
> and this library has no bar beside it.** `gjson-Valid+Get` validates the
> batch and then reads one field, which stops at the first match while
> `b.SetBytes` claims the whole document; it is kept because a caller who
> reaches for that API is doing exactly this, but it is not a streaming decode.
> In the `n=100`, `n=1000` and `n=10000` series this library's rows carry
> `-Parse` and `-Scan` suffixes and are drawn on the parse chart instead, so
> those three groups have no baseline — which is also why three x categories on
> `streaming-ratio.svg` are labelled with nothing under them. Eight cells on
> `validate-throughput.svg` are in the same position, on the four corpora where
> only goccy and stdlib were measured.

## Nothing read a bar: five mutations that changed a drawn pixel and no pinned number

**2026-08-22.** Entry 85 pinned the frame the figures are drawn in — the tick
rotation, the x padding, both bar widths, both canvases, the title's font size
— and an independent sign-off found that it had left the middle out. Five more
mutations compile, are gofmt- and vet-clean, change a DRAWN PIXEL, and left the
whole repository at RC=0 across three runs each:

	buildThroughputPlot plots `c.ns`, not `c.mbps`   nanoseconds under an axis
	                                                 reading "MB/s (higher is
	                                                 faster)"            5/10
	buildRatioPlot: rotate `vals` by one             every library's bar shows
	                                                 the NEXT library's  5/10
	save: the legend at -3.0*vg.Inch                 its tail leaves the
	                                                 canvas             10/10
	the bar offsets reversed inside every group      the wrong bar under every
	                                                 label               5/10
	save: the legend's top reserve removed           drawn over the title 10/10

A sixth was found writing the gate: **deleting `p.Y.Scale = plot.LogScale{}`
from `buildRatioPlot`.** Every bar on all five ratio figures moves and no
pinned number changes at all, because `chartedAxes` pins `Y.Min` and `Y.Max`
and the scale is neither. And a control that SHOULD stay green did: swapping
`palette[1]` and `palette[2]` keeps every bar and its swatch in the same
colour as each other, and a gate that fired there would be over-broad.

**The cause: `chartedAxes` had `yMin`/`yMax` for the RATIO chart only, and no
gate anywhere read a value out of a rendered bar.** The throughput chart's Y
axis was unheld end to end — that is half of why nanoseconds under a "MB/s"
label was green.

**A pin cannot close this class.** `chartedDrawing` is keyed by snapshot file
NAME, so a new benchmark makes a new snapshot, which takes the explicit "no
pinned geometry for this snapshot" branch and is then filled in by transcribing
whatever the code just drew. Pinning the output of the code under test holds
nothing, and it costs a forty-number transcription per snapshot to hold it.

**What replaced it: the SVG is read back and every bar is decoded.**
`TestEveryBarDrawsTheNumberInTheSnapshot` renders all thirty figures, and for
each one:

- gonum strokes exactly ONE vertical line per figure, and `verticalAxis.draw`
  strokes it from `c.Min.Y` to `c.Max.Y` of a canvas whose Y extent is the data
  canvas's. So the two ends of that line in the file are where `Y.Min` and
  `Y.Max` landed. `Y.Min` and `Y.Max` come from `chartedAxes` — which now
  carries `tMin`/`tMax` for the throughput chart beside `yMin`/`yMax` — so
  nothing in the calibration is read from the code under test.
- a ratio bar is stacked on a baseline of 1.0, so its far end is at
  `Y(ns ÷ thisNs)` and its near end at `Y(1.0)`, on a log axis; a throughput
  bar runs from `Y(0)` to `Y(MB/s)` linearly. The value is decoded and compared
  with the number in the snapshot. **2,753 bars across the thirty figures.**
  Bisected: the whole gate — bar ends, bar widths, tick positions, the dashed
  line and the legend's drop — passes at a tolerance of 0.01 pt; at 0.009 one
  comparison fails and at 0.008 one bar does. vgsvg writes five significant
  figures, so that is the file's own rounding and nothing else. The tolerance
  in the gate is 0.05 pt.

Beside the height, the two mappings that decide what a reader attributes to
what: the fill says which corpus the legend gives the series, the position
along x says which library the tick is labelled with, and the left-to-right
order inside a group is the order the legend lists. Then the width each bar is
actually drawn at, that a group fits inside its category pitch, the y-axis
label, that every number printed up the side sits where this figure's axis puts
it, that the dashed 1.0 line is at `Y(1.0)` and that the throughput charts have
none, and the legend: one swatch per series, in the legend's order, each with
its name beside it, all of it on the canvas, none of it over the title.

**The x categories are read off the tick labels, and sorting them by their `x`
attribute is wrong.** gonum right-aligns a rotated tick label, so a long one
starts further left: sorted by `x`, `marshal-*.svg` reads
`this, goccy, jsoniter, segmentio, sonic-default-NOT-comparable, sonic,
sonic-std, stdlib`, with the longest label two places early. The `y` attribute
in the rotated frame steps evenly along the axis and is glyph-independent —
`FillText` moves a label by `Height(txt)`, which counts lines and not
descenders — so that is the order that is drawn.

**The legend hangs from the top of the canvas by 42.19 pt on all thirty
figures.** `save` reserves 0.55 inch of the strip for the title and gonum insets
the swatch inside its entry box by the rest, and neither depends on the figure.
One constant, so both legend mutations are red once: `-3.0*vg.Inch` puts it
218.59 pt down and removing the reserve puts it 2.59.

**The atomic render moved the files ONE AT A TIME.** Entry 85 added the temp
directory and a comment reading "A failure leaves docs/figures exactly as it
was". It did not. The loop under it was `for _, name := range written {
os.Rename(...) }` with a `return` inside it. Failing the 6th of the 10 renames:

	render -> files=5 drawn=5 err=rename .../unmarshal-throughput.svg: file exists
	   parse-ratio NEW  parse-throughput NEW  validate-ratio NEW
	   validate-throughput NEW  unmarshal-ratio NEW
	   marshal-ratio OLD  marshal-throughput OLD
	   streaming-ratio OLD  streaming-throughput OLD

Five figures from one snapshot beside four from another — the exact README the
temp directory was added to prevent, one step further down the same function.
`TestARenderThatFailsLeavesTheFiguresAlone` could not see it: it breaks the
snapshot at BUILD time, with a NaN in `buildRatioPlot`, and returns before the
move loop runs at all. POSIX has no atomic multi-file rename, so `placeAll` is
the two-phase version — everything already in `out` under a name this render
will write is moved ASIDE first, then the new files are moved in, and any
single failure undoes every move made so far. There is no portable way to make
a real `os.Rename` fail on the sixth call and not the fifth, so `main.go` has
one seam, `var renameFile = os.Rename`, and the gate substitutes a counter.
`defer os.RemoveAll(tmp)` was already covering every error path; that half was
fine.

**AND A RENDER THAT SUCCEEDS COULD LEAVE A STALE FIGURE, SILENTLY.**
`buildRatioPlot` returns `(nil, nil)` for a family with no `this` baseline and
`render` skipped a family with no rows, and neither is an error. Rendering
`compare-2026-08-08.json` and then `compare-2026-08-22.json` with the streaming
`this` rows dropped:

	second render -> files=9 drawn=5 err=<nil>
	   streaming-ratio.svg   title date=2026-08-08
	   (the other nine)      title date=2026-08-22

RC=0, no message. Not hypothetical: entry 85 records that streaming's README
rows already moved family once, which is what left it four `this` rows. Both
are errors now, named, and `figureNames()` — the ten — is the whole output or
there is none. `placeAll` also sweeps a `<family>-ratio.svg` from a family that
is no longer charted, because a figure nothing re-renders keeps its old
snapshot's date forever.

**A 27th throughput-only cell appeared with nothing to say so.** Entry 85
counted 26 cells drawn on a throughput figure and absent from the matching
ratio figure, and pinned nothing. `xWithNoRatioBar` is not that check: it is per
X CATEGORY — a library with nothing anywhere on the ratio chart — and it is
pinned for `streaming` alone, so the eight validate cells were never held by it
either. Measured: adding `BenchmarkSmall/config-2KB/sonic-Valid` to the 08-22
snapshot classifies `{validate, config-2KB, sonic}`, draws it on
`validate-throughput.svg`, leaves it off `validate-ratio.svg`, and the whole
suite came back RC=0 three runs running. `throughputOnlyCells` is the 26,
written down as cells, and the set is **identical on all three snapshots**,
which is itself worth holding: it says the gap is in what the harness measures
and not in any one run.

**The empty-swatch gate covered one half of a pair, and there was a fourth
empty series nobody had seen.** `TestNoChartedCellHasAnEmptyCorpus` fires on a
swatch with no LABEL. The other half is a swatch WITH a label and no bar, which
`parse-ratio.svg` has three of. Measured: dropping the five non-`this`
`parse/canada` rows makes `canada` a fourth, and `chartedAxes`, the figure
geometry and both drawing invariants all stayed green across three runs.
`ratioSeriesWithNoBar` and `throughputSeriesWithNoBar` pin them, checked from
the rows and again off the written file — and the throughput half found one
entry 85 did not record: **`unmarshal-throughput.svg` draws a `coldstart`
swatch with four zero-height bars on all three snapshots.** The four
`BenchmarkColdStartUnmarshal` rows never call `SetBytes`, so the corpus has no
MB/s at all. Entry 85's "three coloured swatches naming three empty series" is
three on `parse-ratio.svg`; this is a fourth, on the other chart of another
family.

**The seed in entry 85 was real and unverifiable, and the runner now records
it.** `1787413909122484507` is not in any snapshot and not anywhere in the
tree. It came from the runner's own stdout — `benchrunner` prints "order seed N
(reproduce with -shuffle-seed N)" and writes it nowhere — and it is a
`time.Now().UnixNano()`, so it decodes to **2026-08-22 16:51:49 local**, 45
minutes before `compare-2026-08-22.json`'s mtime of 17:36:36. That is
consistent with the run it claims and it is not evidence: a terminal line is
not an artifact. `run.Seed` goes into the JSON as `"seed"` from now on, omitted
when it is zero so the three committed snapshots do not gain a `"seed":0` that
reads like a seed somebody chose. The three snapshots already committed cannot
be replayed in their own order and never will be.

**The README block was true, and applying entry 85's replacement now would
make it false.** `docs/figures/` still holds the 08-08 render; the re-render is
owed and did not happen in this session. The replacement entry 85 wrote is also
incomplete: it rewrites the opening sentence and the closing paragraph and
leaves between them "`docs/bench/compare-2026-08-08.json` — the snapshot all
ten carry in their footnote" and a present-tense paragraph about the current
files ("the figure draws 9.6394x, 9.4447x and 7.7818x",
"`streaming-ratio.svg` has a decode over an encode at 2.33x"), every word of
which is false the moment the render lands. A leading sentence saying the block
is history does not repair a claim a reader can check by opening the file.
The complete replacement, anchored on quoted text rather than line numbers
because entry 85's line numbers were already off by one:

- "**The ten committed figures were drawn by a chart mapper that has since been
  fixed, and all ten change on a re-render.**" becomes "**The ten figures below
  were re-rendered after the chart mapper was fixed; the account of what it was
  doing is kept because the numbers in it are what the OLD figures showed.**"
- "92 of the 257 charted cells in `docs/bench/compare-2026-08-08.json` — the
  snapshot all ten carry in their footnote — held" becomes "92 of the 257
  charted cells in `docs/bench/compare-2026-08-08.json`, the snapshot the old
  figures were drawn from, held".
- the paragraph beginning "The bar that costs this library's credibility most
  is on `marshal-ratio.svg`" goes into the past tense throughout: "the figure
  DREW 9.6394x, 9.4447x and 7.7818x", "`streaming-ratio.svg` HAD a decode over
  an encode at 2.33x", "`unmarshal-ratio.svg` HAD a cold start over a warm
  one".
- "The re-render is owed and needs a quiet machine; until it lands, the figures
  below are the old mapper's output and the numbers in the tables above are the
  ones to read." becomes "The figures below are the fixed mapper's output,
  re-rendered from `docs/bench/compare-2026-08-22.json`, and the ten titles
  name the machine, the tier and the date they were measured on."

**And the tables and the figures must move together, which is now enforced
rather than said.** The replacement deletes "the numbers in the tables above
are the ones to read" while the Performance section still sources its tables
from `compare-2026-08-08.json`: figures from 08-22, tables from 08-08, two Go
versions, nothing on the page saying so. The decision is that they are one
snapshot or the README says which half is from where, and
`docs_counts_test.go` reads the snapshot the Performance section links and the
footnote of every one of the ten SVGs and requires the machine, the Go version,
the tier and the date to agree. It is green today, both halves on 08-08, and it
is RED the moment the figures are re-rendered and the tables are not. Measured:
pointing the link at `compare-2026-08-22.json` fails on all ten, twice for each
— once on the date and once on the Go version. The same gate holds both
directions of the embed list, which nothing did either: a figure in
`docs/figures` the README does not show is a figure nobody looks at and nothing
re-renders, and an embed with no file behind it is a broken image in the first
thing anyone reads. Measured: deleting one of the ten `![...](...)` lines is
red on the name.

**Two ratio charts number a single gridline.** `marshal-ratio.svg` and
`streaming-ratio.svg` span less than a decade above 1.0, so `plot.LogTicks`
labels only the 1.0 line on them. Recorded, not fixed: it is what the data is.

**The inventory row beside the subsection.** `docs/verification.md`'s `nested
tests` row named `map_test.go` and `harness_test.go` and not `render_test.go`,
whose five gates the same target runs — the round that added them corrected two
other inventory errors in that file and added the subsection at line 190, and
left the summary row above it. Counts there now: `map_test.go` 16 tests,
`render_test.go` 9, `harness_test.go` 11.

---

## An oracle derived from the code under test is not an oracle: seven must-fixes and the shape behind three of them

An independent sign-off on the round above returned NOT MERGEABLE. Its own
lanes were green and its `diff -rq` was clean; the finding was that green did
not mean what the entry said it meant. Three of the seven had one shape:
**the gate's expected value came out of the same call the code under test
makes, so a defect moved both sides at once.**

### 1. The figures/tables gate captured the machine and never compared it

`docs_counts_test.go`'s footnote regex captures four groups — machine, Go
version, tier, date — and the previous round's `field()` was called three
times. `f[2]`, `f[3]` and `f[4]` were compared; **`f[1]`, the machine, was
captured and dropped.** Entry 86 above and `docs/verification.md` both say the
gate "requires the machine, the Go version, the tier and the date to agree".
Measured, one edit at a time in `docs/figures/parse-ratio.svg`'s footnote:

	omarchy -> otherbox     RC=0, twice
	go1.26.2 -> go1.26.5    RC=1
	tier avx512 -> avx2     RC=1
	2026-08-08 -> 2026-08-22 RC=1

A re-render on a different box is the widest of the four differences — a
different core count, a different cache, possibly a different tier — and the
likeliest way the pairing breaks in practice. It was the one case that passed.
Fixed: `wantMachine := field("machine")` and a comparison beside the other
three. Red probe `omarchy -> otherbox` is now RC=1 with the message naming both
machines; green twice on the tree.

### 2. The gate held the LINK and the FIGURES, and nothing held the TABLES

The same gate compares each SVG footnote with the snapshot the Performance
section links. That is a check on the link. Measured, with an 08-22 render in
`docs/figures`:

	link left on compare-2026-08-08.json    RC=1, 21 messages
	link repointed to compare-2026-08-22.json,
	  not one table cell edited             RC=0, twice

and `README.md` still printed `canada, 2.25 MB | 1,136 µs` against a snapshot
measuring that row at 1,080,050 ns — 1,080 µs, 4.9% out — while another line
still read "The snapshot records Go 1.26.2" over a snapshot recording go1.26.5.
Nothing else covered it: `make bench-check` compares a fresh run to
`testdata/bench/*.txt`, which is the root module's own regression baseline and
has no README in it. **And the overstatement was on the front page**: the
paragraph the previous round added said "a re-render from a newer run is red
until the tables are re-derived from that same run". It was red until the link
was edited.

Fixed: `TestEveryREADMETableNumberIsInTheCitedSnapshot`. `readmeSnapshotTables`
maps a README table — by its header row, verbatim and unique — to a benchmark
name per row per column. The value comes out of `docs/bench/compare-*.json` by
that name, is converted into the unit the cell prints, and is rounded to the
number of decimals the cell prints; it has to come out equal. Exact
re-derivation, not a tolerance. **167 cells** across twelve tables, plus the
prose Go version. Nothing in it goes through `tools/benchchart`: not
`classify`, not `buildRows`, not a rendered figure.

	green on the tree, twice                              RC=0, 167 cells
	link repointed to 08-22, no table edited              RC=1, 162 messages
	                                                      (160 cells + the Go
	                                                      sentence + the count)

The README paragraph was corrected to say which gate does which half.

### 3. `TestEveryBarDrawsTheNumberInTheSnapshot` took its answer from `buildRows`

The gate did `rows, _, err := buildRows(r.Benches)` — the same call `render`
makes on the same slice — and compared the drawn bar to `fm[corpus][lib]`. A
missing cell draws a zero-height bar (1.0 on the ratio axis, 0 on throughput)
and `want()` returns exactly that for a cell it cannot find. **Both sides move
together.** Measured: one `continue` in `buildRows` for
`BenchmarkShapeDecodeMap/twitter/goccy` removes `{unmarshal, any/twitter,
goccy}` entirely, `unmarshal-ratio.svg` and `unmarshal-throughput.svg` each
lose a bar, and the whole suite was **RC=0, twice**. The legend sets, the x
categories, the four pinned axis numbers and the bar count all stayed put.

Fixed two ways.

- `cellsFromClassify` folds the snapshot into `(family, corpus, library)`
  itself, one pass, stopping at `classify`. Every VALUE the gate compares comes
  from it; `buildRows` is used only for the legend strip's width, which is
  geometry. The same `continue` is now **RC=1 with 6 messages**, one per figure
  per snapshot, naming the bar and the number.
- the bar count was a `t.Logf` with `bars == 0` as the only assertion, and 2,753
  was quoted as coverage in `docs/verification.md` and in entry 86 with nothing
  behind it. It is now
  `Σ len(x) · (len(legendRatio) + len(legendThroughput))` over the pinned
  `chartedAxes` — a number the pins produce, not the code. Isolating probe:
  counting only the ratio bars leaves 1,315 of them, every value still checked,
  every other assertion green — **RC=1, exactly one message**. Under
  `bars == 0` it was green.

`figures != 2*len(chartedFamilies)*3` hardcoded the snapshot count and is now
`len(snapshotRuns(t))`.

### 4. `coldstart` was found and recorded, and not fixed

`bench/coldstart_test.go` never calls `b.SetBytes`, so its four rows carry no
`mbps` on any snapshot, and `unmarshal-throughput.svg` drew a coloured swatch
labelled `coldstart` over a series every bar of which is 0 MB/s. Verified off
the written file, rendering each committed snapshot with the mapper as it
stood:

	OLD renderer, 2026-08-07 / 08-08 / 08-22   1 / 1 / 1 `coldstart` label
	NEW renderer, same three                   0 / 0 / 0

86 rows across the snapshots carry no MB/s, from ten functions;
`BenchmarkColdStartUnmarshal` is the only one reaching a charted figure. The
alternative was `b.SetBytes(len(coldDoc))` — 50 bytes over a per-TYPE
construction cost, a rate the run never achieved — and it would have reached
only the next snapshot, leaving all three committed ones drawing the empty
swatch. **Decided in the chart**: `throughputCorpora` leaves out a corpus no
row of which has MB/s, and `buildThroughputPlot`, the two gates that compare a
legend against a pin, and `buildFigures`' bar-width derivation all share that
one split rather than each carrying a copy of the rule. The rows stay measured,
stay in the JSON, and stay on the ratio chart, where a ratio of two times is
what they are.

What moved with it, all transcribed and pinned: `chartedAxes` unmarshal
`legendThroughput` loses `coldstart` on all three snapshots and
`throughputSeriesWithNoBar` is empty everywhere; `chartedDrawing` unmarshal
`throughputBarWidth` 2.923228346456693 -> 3.0770824699544135 on 08-07 and
08-08 and 1.827017716535433 -> 1.8859537719075439 on 08-22, and the 08-22
throughput canvas height 427.70200377357384 -> 417.51841002357384. The bar
count falls **2,753 -> 2,729** — 24 bars, being `coldstart` × 8 x-categories ×
3 snapshots — and `docs/verification.md` was corrected.

**And the second half of the message.** The gate told the reader that a
labelled series with no bar has to be "written down in `chartedAxes` **and said
out loud in README.md**", and only the first half was checked; `grep -n
coldstart README.md` gave three hits, none about the empty series. It now
requires a paragraph of README.md to name both the figure and the series.
What is left after the throughput fix is `parse-ratio.svg`'s `n=100`, `n=1000`
and `n=10000` — measured rows that come out at exactly 1.0, which on an
anchored chart has no height — and README.md now says so. Red probe: deleting
that paragraph is **RC=1, 9 messages**, three series × three snapshots.

### 5. `placeAll`'s rollback swallowed its errors and then deleted the originals

`undo()` ignored what `renameFile` returned and `defer os.RemoveAll(bak)` ran
regardless. Injecting a failure on the 6th forward move AND on every move out
of the aside directory:

	render -> files=0 drawn=5 err=moving unmarshal-throughput.svg into place:
	          injected failure on move 6
	docs/figures now holds (0 entries):
	  of the ten that were there, 10 are not what they were: ... all ten (GONE)

An empty output directory, an error naming only move 6, and nothing saying ten
committed figures had just been destroyed — under a comment reading "if any
single move fails every move made so far is undone".
`TestAFailedMoveLeavesTheFiguresExactlyAsTheyWere` could not see it, because
the rollback it triggers succeeds. Fixed: `undo` returns what it could not put
back; on any failure the aside directory is KEPT and the error names it and
every file in it. New gate
`TestARollbackThatCannotFinishSaysSoAndKeepsTheOriginals`; red probe (the
swallowing `undo` and the unconditional `RemoveAll` put back) is **RC=1, 2
messages** — the error text and the empty directory — and the older gate stays
green under it, which is the point.

Two smaller things in the same area. The failed-move gate restored `renameFile`
by assignment and not by `defer`, so a panic or a `t.Fatal` left the seam
swapped for every later test in the package; both gates now defer it. And a
kept aside directory must not be swept: `staleFigures` skips directories, which
is what makes keeping it survivable.

### 6. Entry 86's tolerance bisection is wrong, and this is the correction

Entry 86 and the comment on `svgTol` said "every comparison this gate makes
passes at 0.01 pt, one fails at 0.009 and one bar fails at 0.008". Re-bisected
on the tree:

	0.05, 0.03, 0.02, 0.01   green
	0.009                    17 fail, every one of them legendDrop
	0.008                    19: those 17, plus one y tick label and one bar

Not one comparison — seventeen, and all of them the legend-start check.
`vgsvg` writes the `<svg>` width and height to TWO DECIMALS and path
coordinates to five significant figures, which is also two decimals at 300-400
pt; the drop is the difference of two independently rounded numbers and comes
out 42.20 on 17 of the thirty figures and 42.19 on the other 13, while
`legendDrop` is a two-decimal literal. The gap is
`|42.19999999999999 - 42.19| = 0.00999999999999801`, one unit of the last
written decimal. **What 0.05 absorbs is the constant's own precision, not
vgsvg's grid.** The two that appear at 0.008 are the grid: `parse-throughput.svg`'s
"3000" tick at 0.0080 pt and its `citm/minio` bar at 0.0080 pt. "One bar fails
at 0.008" was right; the step before it was not.

**What the tolerance leaves invisible**, measured rather than assumed. On a log
ratio axis 0.05 pt is 0.050-0.208% of a bar's value, so a 1% error in a
headline ratio is red. The linear throughput axis is where the blind spot is
absolute: `validate-throughput.svg` on 08-22 runs `tMax = 11615.42` MB/s over
an axis line **310.877 pt** long, so 0.05 pt is **1.868 MB/s anywhere on the
figure** — **15.7%** of its smallest bar, `BenchmarkShapeValid/gsoc-2018/goccy`
at 11.91 MB/s. Tightening does not answer it: at 0.01 the same bar could still
be 3.1% wrong, and at 0.009 the gate is red on seventeen legend positions that
are not errors. **Recorded, not chased with a smaller number.**

### 7. The preamble note about stale line numbers was itself stale

The previous round added a note to the top of this file giving the CURRENT
lines of README.md's figure block. Every checkable claim in it was false:

	claim                       tree as this round   after this round's
	                            found it             README edits
	the "eight of the ten       no such phrase in    606 is still that
	  figures" paragraph        README.md; 606 is    paragraph
	  at README.md:606          "The figures and the
	                            tables above come
	                            from the same
	                            snapshot…"
	parse-ratio.svg at 629      640                  656
	validate-ratio.svg at 631   642                  658
	goccy blockquote 633-642    644-653              660-669
	marshal-ratio.svg at 646    657                  673
	validate-throughput at 654  665                  681
	the -is-a-decode comment    it carries no line   unchanged: no .go file
	  in map.go keeps a README  number; `grep -rn    in the tree carries one
	  line number current       'README.md:[0-9]'
	                            --include='*.go' .`
	                            is empty

All six numbers were exactly eleven low: the same commit inserted eleven lines
into README.md above them and the note was not re-read. **A note whose whole
subject is that line numbers go stale, itself stale, is worse than no note** —
it is the one place a reader trusts.

Rewritten, and the numbers are no longer remembered:
`TestTheWrongMdPreambleFindsTheFigureBlock` reads the note's
`README.md:N — "text"` rows and opens README.md at each line. Both probes:
inserting two lines above the Performance section is **RC=1 on 6 of the 7
anchors**, and adding a `README.md:660` to a comment in
`tools/benchchart/map.go` is **RC=1 on the claim that no `.go` file carries
one**.

### The gap the sign-off measured and this round closed: a bar's x against its tick's x

A uniform `+5 pt` — and then `+7 pt` — added to every `bar.Offset` in both
builders was **GREEN twice**. Every bar group slides along x; nothing moved
that the gate reads. It held the bars' ORDER inside a group (relative), the
group's SPREAD against the category pitch (relative) and the bar WIDTH
(relative), and **never compared a bar's position to the position of the tick
it belongs to** — which is the "position says which library" claim the whole
figure rests on.

The anchor is in the file: `buildRatioPlot` draws the dashed 1.0 line from data
x=0 to data x=`len(libOrder)`, so its two ends are the first category's tick
and one past the last, and category j's tick is
`x0 + j·(x1-x0)/n`. Nothing about it comes from the bars. On the fifteen
committed ratio figures the worst residual between a group's centre and its
tick is **0.0072 pt** against a 0.05 pt tolerance. Probes:

	+5 pt on both builders        RC=1, 129 messages (43 categories × 3 snapshots)
	+7 pt on both builders        RC=1, 129 messages
	+5 pt on buildRatioPlot only  RC=1, 129 messages
	+5 pt on buildThroughputPlot only  RC=0 — STILL INVISIBLE

**The throughput chart has no such anchor and this does not claim one.** It
draws no reference line, gonum's `padX` derives the axis margins from the
plotters' own glyph boxes — so the mapping moves when the bars move — and the
rotated tick labels are aligned by a rule that leaves one unknown per figure:
`tx.y` is affine in the tick's page x with slope `-sin θ`, which gives the
PITCH and not the origin. Attempting to recover the origin from the label
anchor plus the string's width was measured and abandoned: the implied axis y
disagrees by 1.39 pt on validate and **18.30 pt on marshal**, so the model is
wrong. A uniform slide applied only to `buildThroughputPlot` is unheld.

### WHERE EVERY GATE'S EXPECTED VALUE COMES FROM

This table is the deliverable that ends must-fixes 1, 2 and 3 as a class. "the
code under test" means the expected value is produced by calling the thing
being checked; "metamorphic" means the gate compares the code against itself
under a transformation that must not change the answer, which is a real
property and not an oracle; everything else names an independent source.

`docs_counts_test.go` (5)

	gate                                          expected value from
	TestTheRoadmapsRecordCountsAreReal            docs/wrong.md + docs/roadmap.md, both read
	TestEveryFuzzTargetIsInTheFuzzList            the Makefile + the *_test.go files
	TestTheREADMEsFiguresAndTablesComeFromOneSnapshot  the snapshot JSON + the SVG files
	TestEveryREADMETableNumberIsInTheCitedSnapshot     the snapshot JSON, by a hand-written name pin
	TestTheWrongMdPreambleFindsTheFigureBlock     README.md itself

`tools/benchchart/map_test.go` (16)

	TestClassify                                  hand-written expected cells
	TestClassifyUnknownLibrary                    hand-written
	TestEveryHarnessBenchmarkNameClassifies       bench/ source + hand-written cells
	TestTheLibraryIsReadFromEitherSideOfTheDash   hand-written
	TestTheChartedFamiliesAreThePinnedOnes        chartedFamilyPins, a deliberate second copy
	TestEverySnapshotRowLandsInThePinnedFamily    snapshotFamilies, hand-written
	TestCommittedSnapshotClassifiesCleanly        hand-written pins + the snapshots
	TestTheParentPrefixOrderDoesNotMatter         METAMORPHIC: classify against itself under rotation
	TestTheChartedAxesAreThePinnedOnes            chartedAxes, hand-written; the axes are READ OFF the plot on purpose
	TestTheRatioFloorIsTheOneTheFiguresWereDrawnWith  a literal 0.5
	TestNoChartedCellHoldsMoreThanOneBenchmark    no oracle: buildRows must not error
	TestBuildRowsRefusesTwoBenchmarksInOneChartedCell  hand-built input, error text asserted
	TestEveryRenamedBenchRowLandsWhereTheOldNameDid    METAMORPHIC: old name vs new name
	TestEveryLegacyRowOpStillMatchesASnapshotRow  the snapshots
	TestNoChartedCellHasAnEmptyCorpus             no oracle: a corpus must be non-empty
	TestEveryThroughputOnlyCellIsPinned           throughputOnlyCells, hand-written

`tools/benchchart/render_test.go` (10)

	TestNoTickLabelIsDrawnInsideThePlot           gonum's own default clearance + the written SVG
	TestTheFigureGeometryIsThePinnedOne           chartedDrawing, hand-written
	TestThePaletteHasAFillForEverySeries          the palette against the largest legend any snapshot makes
	TestTheRenderedFigureKeepsTheLegendAndTheDisclosure  the written SVG + chartedFamilies' own labels
	TestARenderThatFailsLeavesTheFiguresAlone     the files on disk before and after
	TestAFailedMoveLeavesTheFiguresExactlyAsTheyWere     the files written before the render
	TestARollbackThatCannotFinishSaysSoAndKeepsTheOriginals  the same, plus the error text
	TestARenderThatCannotDrawAFamilyRefusesToWriteAnyOfIt    the files on disk + an asserted error
	TestEveryBarDrawsTheNumberInTheSnapshot       the snapshot JSON via cellsFromClassify, and chartedAxes/chartedDrawing for the calibration — NO LONGER buildRows
	TestALabelledSeriesWithNoBarIsSeen            hand-written expected series, both halves

`tools/benchchart/harness_test.go` (11) — every one of these compares a
hand-written pin map against an AST walk of `bench/`, except where noted:

	TestEveryBenchmarkFunctionInBenchIsPinned     benchmarkFunctionsInBench
	TestEveryBenchRunNameFragmentIsPinned         benchRunNameFragments
	TestEveryCorpusTableInBenchIsPinned           benchCorpusTables
	TestEveryTableTouchInBenchIsPinned            benchTableTouches
	TestEverySnapshotThroughputRowRecoversAnIntegerByteCount  ARITHMETIC on the snapshot: nsMin × mbps must recover an integer byte count
	TestEverySetBytesDivisorInBenchIsPinned       benchThroughputDivisors
	TestEveryBenchCorpusFileIsPinned              benchCorpusFiles (hashes of the corpus files)
	TestEveryBenchRunClosureBodyIsPinned          benchRunClosureBodies
	TestSnapshotThroughputDividesByThePinnedFixture  the snapshot ÷ benchFixtureBytes, both pinned
	TestEveryImportInBenchIsClassified            benchImportPaths
	TestEveryLibraryEntryPointInBenchIsPinned     benchLibraryEntryPoints

**One gate in forty-two took its expected value from the code under test, and
it was the one that reads every number a reader takes off a figure.** The two
`docs_counts_test.go` gates that failed were not that shape — they compared the
right things to the right sources and simply did not compare everything they
had captured, which is the same outcome by a different route.

### WHAT THE FINAL COMMIT MUST CONTAIN, IN ORDER

Not made here. Every item is a precondition for it being correct.

1. `git add docs/bench/compare-2026-08-22.json`. **It is untracked today.** Every
   footnote and every table pin would point at a file that is not in the
   repository.
2. Re-render all ten figures from `compare-2026-08-22.json`
   (`go run ./tools/benchchart -in docs/bench/compare-2026-08-22.json -out
   docs/figures`) — with the mapper AND the `coldstart` fix in this commit, so
   `unmarshal-throughput.svg` does not ship a named swatch with no bar.
3. Repoint README.md's Performance link to
   `docs/bench/compare-2026-08-22.json`.
4. Re-derive the table cells from that snapshot. **160 of the 167 move.**
   `TestEveryREADMETableNumberIsInTheCitedSnapshot` names each one by line,
   column, row label, table, the benchmark behind it and the value at the
   printed precision, which is everything the edit needs. It does NOT check the
   bold markers: which library a row marks as the winner is a judgement about
   the 8.3% noise floor and has to be re-read by hand once the numbers move.
5. README.md's "The snapshot records Go 1.26.2, while the root module now
   requires Go 1.26.5" becomes false on 08-22, which records go1.26.5. Delete
   the clause or reword it; the gate above reads the sentence.
6. Entry 86's replacement item 3 — the marshal paragraph "goes into the past
   tense throughout" — leaves its three worked examples in the present: "Like
   for like they are 3.4183x, 3.3492x and 2.7596x". On 08-22 those become
   **2.8652x, 2.7585x and 2.2349x** (`indent/stdlib` 490,925 ns,
   `indent/segmentio` 472,639 ns and `indent/sonic` 382,918 ns, each over
   `BenchmarkMarshalIndentRow/ours` at 171,339 ns). The sentence becomes "Like
   for like they WERE 3.4183x, 3.3492x and 2.7596x on the 08-08 snapshot the
   old figures were drawn from" — the old numbers belong to the old figures and
   must not be swapped for the new ones under the old sentence.
7. `docs/wrong.md`'s preamble anchors move with every README edit above them;
   `TestTheWrongMdPreambleFindsTheFigureBlock` names each stale one.
8. `docs/roadmap.md`'s derived-counts block, which
   `TestTheRoadmapsRecordCountsAreReal` reads.

Everything above item 1 is in the tree now. Items 1 to 8 are the commit.

**The whole of it was rehearsed on a copy of the tree under the scratchpad, and
it is green.** Render the ten from `compare-2026-08-22.json`; repoint the link;
apply the 160 cell edits the gate names; delete the Go-version clause; move the
seven preamble anchors (which drop by one line, because deleting that clause
takes a line out of README.md above them). Then `go test ./...` at the root,
in `bench/` and in `tools/benchchart/` are all RC=0. Along the way, with the
new gates in place: figures on 08-22 with the link still on 08-08 is RC=1 with
21 messages, and the link repointed with no cell edited is RC=1 with 162 — the
state that was RC=0 twice before this round.

---

## A count taken from the list it is counting, three times over — and the registered encoders that had quietly stopped running

An independent sign-off on the round above returned NOT MERGEABLE with five
must-fixes. Its baseline was green and it left the repository byte-identical.
Three of the five are one shape, and it is the shape entry 87's own table was
written to end:

**A GATE WHOSE SCOPE IS A HAND-WRITTEN LIST, AND WHOSE COUNT COMES FROM THAT
SAME LIST, REPORTS COVERAGE OF ITSELF.** "167 cells checked" while 77 more
existed is the same defect as "26 pages compared" while 1,140 were skipped.
The census has to come from the SOURCE — the document, the map in `map.go`,
the files on disk — and the gate has to assert it reached all of it.

A fourth finding is not a documentation defect at all: **every generated
encoder in the tree had stopped being called eight days before the last
snapshot was measured**, and the only test that could have seen it was written
so that it could not.

### 1. `RegisterEncoder` stored under a key nothing looked up

`BenchmarkSMLMarshal/large/ours` is **1,064 → 1,263 → 2,338 ns** across the
three committed snapshots while `SMLUnmarshal/large/ours` is flat. The
sign-off asked for the cause. It is one line:

	register.go:55   encoderCache.Store(t, ...)              // reflect.Type
	marshal.go:269   encoderCache.Load(encKey{t, addr})      // a struct

`0e6ae2b` (2026-08-14, "marshal: a pointer-receiver MarshalJSON only where Go
can reach it") made addressability part of the compile key, because a type
needs two encoders — one for positions where a pointer-receiver marshaler is
reachable and one for positions where the language says it is not. It changed
every `encoderCache` access in `marshal.go` and did not change the one in
`register.go`. From that commit on, **a registration is written to a key no
lookup ever forms**, and `Marshal` silently compiles the reflective encoder
instead.

No error. No wrong byte. Only the cost. Probed on a copy of the tree, with an
encoder registered to emit a sentinel the compiled path cannot produce:

	position              before               after
	the top level         {"A":7}              "registered-encoder-reached"
	a struct field        {"F":{"A":7}}        {"F":"registered-…"}
	a slice element       [{"A":7}]            ["registered-…"]
	an array element      [{"A":7}]            ["registered-…"]
	a map value           {"k":{"A":7}}        {"k":"registered-…"}
	a pointer target      {"A":7}              "registered-…"
	inside an interface   {"F":{"A":7}}        {"F":"registered-…"}
	MarshalTo             {"A":7}              "registered-…"

**The data separates on exactly the right line.** `bench/sml_gen.go` registers
`SmallPayload` and `LargePayload` and NOT `MediumPayload`:

	row                              08-08 -> 08-22   registered
	BenchmarkSMLMarshal/small/ours      91 -> 113.3   yes   +24.5%
	BenchmarkSMLMarshal/medium/ours  168.4 -> 175.4   no     +4.2%
	BenchmarkSMLMarshal/large/ours   1,263 -> 2,338   yes   +85.1%

The other five libraries' `large` rows moved between -2.2% and +12.9% over the
same fourteen days and the same Go bump (go1.26.2 → go1.26.5), which is the
drift these two are measured against. README.md calls Marshal small "the
generated-encoder row (`tools/structgen`)" in as many words.

**`TestRegisteredEncoderMatchesMarshal` could not see it, by construction.**
It asserts `Marshal(registered(v))` equals `Marshal(v)` equals
`encoding/json.Marshal(v)` — identical bytes, which is the property a
registered encoder owes and exactly the property that is unchanged when the
registration is dropped on the floor, because `genRegistered` is written to
produce what the compiled path produces. It stays GREEN under the red probe.
That is the whole lesson: **an equality test between a fast path and a slow
path cannot tell you which one ran.**

Fixed: the registration is stored under `encKey{t,false}` and `encKey{t,true}`.
A registered encoder is one `AppendFunc` over an `unsafe.Pointer` and knows
nothing about addressability, so it is the encoder for T in both positions —
which is what `RegisterEncoder`'s own documentation already promises ("a struct
field, a slice element or a map value" spans both). New gate
`TestARegisteredEncoderIsTheOneThatRuns`; red probe (the bare-type store put
back) is **RC=1 with 8 messages**, one per position, and the equality test
above stays green under it.

**The snapshot consequence.** `docs/bench/compare-2026-08-22.json` was measured
on 2026-08-22, eight days after `0e6ae2b`. Every `ours` marshal row in it is
the reflective encoder's number. It is not the snapshot to publish; the
commit recipe at the end says so.

### 2. Ten of the twenty-two README tables were outside the gate

`readmeSnapshotTables` is sound INSIDE: a one-character header change is RC=1
with two messages, an added row is RC=1. But a table absent from the map
contributes 0 to both `pinned` and `checked`, so `checked != pinned` — the
backstop — is satisfied by a map covering nothing at all. Six cells set to
nonsense in the ten unmapped tables left the root suite **RC=0 twice**, still
logging *"167 README table cells re-derived"*.

Counted out of README.md itself: **22 tables. 12 mapped, 10 not.** Of the ten,
**five are snapshot-derivable and are now mapped** — not six, and not the six
the sign-off named:

	README line   table                                        cells   source
	105   | one field on 1.17 MB | gjson | jsonparser | this |   9   BenchmarkAccessShape/*
	435   | | 10,000 items | |                                   5+4  EquivalentWork + GetField/n=10000/*
	464   | | gjson | this | |                                   4+2  BenchmarkEquivalentWork/*
	473   | reading the whole document once | time | result |    3+1  the same
	482   | queries | gjson | this | |                           8+4  BenchmarkRepeatedLookups/*

**Two corrections to the sign-off's list, both measured.**

`| | 10,000 items | |` is NOT `BenchmarkReadme/n=10000/*`. That benchmark
measures the same document under a different operation and gives 0.802 ms and
1.307 ms where the page prints 0.805 and 1.345. The rows are
`BenchmarkEquivalentWork/validating/ours-Parse+Get` and
`BenchmarkGetField/n=10000/{fastjson,minio,sonic,goccy}` — which is what the
paragraph under the table has said all along ("the validating equivalent-work
row and matching field-get rows"). Pinned to the sign-off's names it would
have been five wrong pins.

**`` | `Marshal`, decoded, sorted keys | `` is not snapshot-derivable at all.**
The sign-off called it 12 cells of `BenchmarkMarshalDecoded/*/sorted/*`. Not
one of its twelve cells is any row of any committed snapshot:

	twitter row      this    sonic    goccy   stdlib
	README.md         237      829    1,824    2,217   µs
	08-08 sorted    255.8    790.3  1,712.0  2,169.7
	08-07 sorted    241.9    799.0  1,711.0  2,122.3

Its own paragraph says why — *"Re-measured after that change, two passes of
five, worse of the minima"*, against the snapshot's eight shuffled samples and
the minimum. It is a different protocol, disclosed on the page, and it goes in
the exempt list with that reason rather than being pinned to twelve
benchmarks it does not come from.

The other four have no source either: the snapshot format carries `name`,
`nsMin` and `mbps` and no allocation counters (the bytes/allocs table), the
gjson-returns table has no numbers in it, and the 1 GB and 10 GB runs are not
in the bench harness.

**What replaced the count.** `TestEveryREADMETableAndCellIsAccountedFor` scans
README.md for markdown tables — header row followed by a separator row — and
requires every one of them to be in `readmeSnapshotTables` or in
`readmeTablesWithNoSnapshotSource`, which now carries a REASON and a
DISCLOSURE: text the page itself must carry within twelve lines above the
table, saying where its numbers come from. Inside a mapped table every cell is
a value pinned to a benchmark, a multiplier pinned to a quotient, or prose
with no digits in it; a fourth kind is an error naming the line and column.

	README.md holds 22 tables: 17 snapshot-backed, 5 with no snapshot source.
	In the snapshot-backed ones, 218 cells carry something:
	196 numbers, 20 multiplier cells, 2 prose.

Probes, each on a copy of the tree:

	the sign-off's six nonsense cells        RC=1, 7 messages  (was RC=0 twice)
	a 23rd table added to README.md          RC=1, 2 messages
	the sorted-marshal disclosure deleted    RC=1, 1 message
	the link repointed to 08-22, no edit     RC=1, 207 messages

### 3. Twenty-three multipliers, and none of them was derived from anything

Every `N×` on the page is a number a reader quotes, and a ratio moves with BOTH
of its ends. Twenty-three of them — `**1.21×**`, `**4.6–15.2×**` (two claims in
one cell), `1.67×`, `gjson 1.09× — at the noise floor`, `gjson ~3,200×`, the
query table's four — were prose. They are pinned as numerator ÷ denominator in
the snapshot field the table's unit selects, rounded to the decimals the cell
prints. A `~` cell is checked to 5% instead, because "gjson ~3,200×" is an
order-of-magnitude statement and rounding it to the printed digit would be a
precision the sentence does not claim.

Repointing the link to 08-22 moves **16 of the 23 exactly and one past the ~
tolerance**: the query table's `4.3×`, `6.6×` and `6.8×` become 3.62, 5.65 and
5.70, and the `Scan`+`Get` row's `4.3×` becomes 4.09 — all four past the 8.3%
floor, none of them in a cell the value pins can see.

**Three cells were already wrong against the snapshot the page links**, found
by pinning them:

	line 214  | citm, 1.73 MB |   1.20×  ->  1.19×   654,826 ÷ 548,377 = 1.19412
	line 109  every item's score  1,539 µs -> 1,538   AccessShape/many/gjson 1,538.481
	line 486  | 100 |            20,359 µs -> 20,358  RepeatedLookups/q=100/gjson 20,358.391

The first is the interesting one: 1.20 is what you get dividing the two
ROUNDED cells beside it (655 ÷ 548), and 1.19 is what the measurement says. A
ratio computed off a printed table is a third measurement nobody made.

### 4. A bold marker is a claim, and two of them invert on the next snapshot

Thirty-seven bold cells sit on values this gate derives. On
`compare-2026-08-08.json` every one is its row's best. On
`compare-2026-08-22.json` two are not, and they are the two rows §1 is about:

	Marshal small   ours 113.3   goccy 107.7   ours 1.05x SLOWER, bold
	Marshal large   ours 2,338   goccy 1,473   ours 1.59x SLOWER, bold

Entry 87's recipe said the markers "have to be re-read by hand once the
numbers move". `TestEveryBoldREADMECellIsItsRowsBest` reads them: a bold cell
must be its row's best in the cited snapshot, compared in the snapshot's own
unit so that a row printing µs in one column and ms in another is not judged
on two scales. One direction only — the converse is a style, not a fact, and
the page deliberately leaves some winners unmarked. Red probe: moving the bold
marker on `Marshal medium` from goccy to ours is RC=1 with one message naming
both.

**And the paragraph under that table was 59% prose.** Twelve claims in it are
now derived — six MB/s figures, the gap to goccy on citm, the small decode
row's ns, the 3.3% behind goccy on Marshal large, and three statements about
who won a row ("now the row's best", "ours in front", "past sonic"). Six were
1-2% out, taken from a run older than the table above them:

	segmentio's 1,388 MB/s -> 1,410      191 and 404 on canada -> 192 and 409
	trails our 1,463       -> 1,537      213 and 484 on []float64 -> 217 and 489
	cut from 41% to 22%    -> 16%

The `22%` is not a rounding difference: `UnmarshalCitmStruct` ours ÷ goccy is
1.1635 on 08-08, so the gap is 16%, and the sentence had been carrying a
number from before two rounds of work on that path. On 08-22, "ours in front"
on Marshal large is false outright.

### 5. `knownLibraries` decides which tick a bar stands under, and nothing read it

`cellsFromClassify` and `buildRows` both bottom out in `classify`, so
everything below `classify` is shared between the gate and the code. Swapping
the VALUES of two entries —

	"jsoniter":  "segmentio",
	"segmentio": "jsoniter",

— is **RC=0 twice**, and `marshal-ratio.svg`, `marshal-throughput.svg`,
`unmarshal-ratio.svg` and `unmarshal-throughput.svg` all differ between the two
renders. Two reasons, both the same shape: `chartedAxes.x` pins the SET of x
labels and the set is SORTED, so a permutation of the values is invariant
under it; and `TestClassify` pinned ten names, none of them a jsoniter or a
segmentio row. The control says the hole is specific to this map: the same
swap on `parentCorpusTags` is RC=1, because those values are corpus names and
the corpus is pinned per cell.

`TestEveryKnownLibraryDrawsUnderTheXCategoryItIsPinnedTo` pins all thirteen
segments to their x category and checks BOTH directions against
`knownLibraries` itself — the census comes from `map.go`, not from the pin
list — and reads the value back THROUGH `classify`, so `splitLibrary`'s
longest-match walk is on the path. Red probe: the swap is **RC=1 with 2
messages**, one per library, naming the tick each bar now stands under.

### 6. Three gates took their expected value from the code under test, not one

Entry 87's headline — *"One gate in forty-two took its expected value from the
code under test"* — is **false as written**, and this is the correction.

**`TestTheRenderedFigureKeepsTheLegendAndTheDisclosure` called `xLabel(fam)`.**
Probe: `return "library"` → `return "corpus"` in `main.go`. **RC=0 twice**, and
eight of the ten figures relabel their x axis; the two validate figures survive
only because the guard beside it looks for "DECODES" in the same string the
mutation left alone. Fixed with `familyXLabelPins`, hand-written. The probe is
now **RC=1 with 24 messages** — 8 figures × 3 snapshots.

**The same gate asked `buildRows` which legend labels to look for.** Now
`chartedAxes.legendRatio` / `legendThroughput`, which are hand-written per
family per snapshot and are the lists two other gates already compare against.

**`TestThePaletteHasAFillForEverySeries` is the third, and its failure mode is
the worst of the shape: a mapper defect that COLLAPSES series makes it
GREENER.** The bound `worst` was `buildRows` + `throughputCorpora` — fewer
series, a smaller bound, a palette that comfortably covers it, and a collapsed
legend nobody looked at. Measured, with `buildRows` dropping every
`BenchmarkShapeDecodeMap/*/ours` row:

	pinned bound                    32   (08-22 unmarshal-ratio.svg)
	derived from buildRows          31   (08-22 unmarshal-throughput.svg)

The bound is `chartedAxes` now. The classic red probe — cut the palette to its
first ten entries — still fires, and still reports the biggest legend as 32.

Counted this round: **47 gates** — `docs_counts_test.go` 9, `map_test.go` 17,
`render_test.go` 10, `harness_test.go` 11 — of which **none** now takes its
expected value from the code under test. `harness_test.go` calls nothing in the
code under test at all.

### 7. The throughput chart's x anchor: closed, not recorded

Entry 87 recorded `+5 pt` on `buildThroughputPlot` alone as unheld and gave
the reason: the chart draws no reference line, gonum's `padX` derives the axis
margins from the plotters' own glyph boxes so the mapping moves when the bars
move, and the rotated tick labels are aligned by a rule that leaves one unknown
per figure — `tx.y` is affine in the tick's page x with slope `-sin θ`, which
gives the PITCH and not the origin.

**"Recorded, not claimed closed" is not "cannot be closed".** Four candidate
anchors were ruled out first, each by reading the file: `NominalX` sets
`p.X.Width = 0` so there is no horizontal axis stroke; the y-axis line's x is
the pre-`padX` data edge, which is one point and not a data-x anchor;
`Tick.Length = 0` means no x tick marks are drawn at all; and the legend
strip's left edge is `w − legendW`, outside `padX` entirely.

What works is the one the ratio chart already had. `buildThroughputPlot` now
draws a dashed line from data x=0 to data x=`len(libOrder)` **at y=0**, where
the bars already start: it lies on the bar baselines, adds no ink a reader has
to account for, and its two ends give the whole nominal axis in page
coordinates off the written file. Category j's tick is `x0 + j·(x1−x0)/n`, with
nothing read from the bars.

	state                                   worst residual over 15 figures
	clean, throughput                       0.004176 pt  (08-07 marshal-throughput, this-MarshalTo)
	clean, ratio                            0.007235 pt  (08-07 marshal-ratio, this-opts=none)
	+5 pt on buildThroughputPlot only       4.9960 - 5.0070 pt, RC=1, 129 messages
	+5 pt on buildRatioPlot only (control)  RC=1, 129 messages

129 is 43 categories × 3 snapshots. The bar count is unchanged at **2,729**,
and so is every pinned canvas, bar width and title size: the line is added
after the bars and after `NominalX`, and a bar chart's data already reaches 0.
The "the throughput chart has no baseline to draw one at" assertion is now
"both charts draw exactly one dashed line, at 1.0 and at 0 respectively".

(Disclosed, because it cost a build: the first attempt used `5*vg.Points` and
does not compile — `vg.Points` is a function. `vg.Length(5)` is the mutation
that runs.)

### 8. Five sentences on the front page, directly above ten figures they describe

	"The ten committed figures were drawn by a chart mapper that has since been
	 fixed, and all ten change on a re-render."
	"92 of the 257 charted cells in compare-2026-08-08.json — the snapshot all
	 ten carry in their footnote"
	"Like for like they are 3.4183x … the figure draws 9.6394x, 9.4447x and
	 7.7818x"
	"streaming-ratio.svg has a decode over an encode at 2.33x, and
	 unmarshal-ratio.svg has a cold start over a warm one"
	"The re-render is owed … until it lands, the figures below are the old
	 mapper's output and the numbers in the tables above are the ones to read."

Every one is true today and false the moment the re-render lands. An eight-step
commit was rehearsed with all three modules at RC=0 and the front page reading
all five above ten freshly re-rendered figures. Nothing could see it: the
figures/tables gate compares FOOTNOTES, and a re-render leaves prose alone.

**The discriminator is in the file.** The old mapper had no entry for
buger/jsonparser and did not separate sonic's configurations, so everything it
could not name went into one x category called `other`. `marshal-ratio.svg`'s x
axis today reads `this, goccy, jsoniter, other, segmentio, sonic, stdlib`; the
fixed mapper never draws that category — it draws `jsonparser`, `sonic-std` and
`sonic-default-NOT-comparable` by name. Four of the ten committed figures carry
an `other` tick label (`marshal-ratio`, `marshal-throughput`,
`streaming-ratio`, `streaming-throughput`).

`TestTheFigureBlockDescribesTheFiguresThatAreThere` reads that off
`docs/figures/*.svg` and requires the block to be the old-mapper wording while
any figure carries it and entry 86's replacement wording once none does. Both
probes, each on a copy: re-rendering the ten from 08-22 with the prose left
alone is **RC=1 with 5 messages**, one per sentence, each naming its
replacement; applying the replacement without re-rendering is **RC=1 with 5
messages** the other way. Whitespace is collapsed before matching, so
reflowing the paragraph is not a failure.

**Entry 87 §4's `coldstart` marker would not have worked.** It says
`unmarshal-throughput.svg` "used to carry" a `coldstart` swatch on all three
snapshots. `grep -c coldstart docs/figures/*.svg` is **0 on all ten**: that
mapper state was measured in a temp directory and never shipped, so no
committed figure has ever carried the swatch. The sentence in that entry
describes a state of the code, not a state of the repository.

### 9. Six smaller things, and what was checked and left alone

- **"86 rows across the snapshots carry no MB/s"** (entry 87 §4 and the same
  wording in `main.go`) is 86 **per snapshot**: the identical 86 names, from
  the same ten functions, on all three — **258** rows across the three.
  `main.go`'s comment said "across the two committed snapshots" and there are
  three. Corrected in `main.go`; corrected here rather than in entry 87.
- **`map_test.go:720` pointed at a test that does not exist.**
  `TestEveryCorpuslessRatioBarNamesItsOperationMismatch` was one of the three
  per-snapshot collision pins deleted a round earlier, and the forward
  reference to it went with the wrong half of that edit. The other mention, at
  `:1149`, is in the past tense and names all three as deleted, which reads
  correctly; only the forward reference is fixed.
- **A summary line after a failure is a negative read as a positive.**
  `TestTheWrongMdPreambleFindsTheFigureBlock` logged *"7 README anchors in
  docs/wrong.md's preamble check out"* AFTER seven `t.Errorf`s saying the
  opposite, and `TestEveryKnownLibraryDraws…` did the same thing the day it
  was written. Fourteen summary `t.Logf`s across four files are now guarded by
  `if !t.Failed()`. A count is evidence the gate reached something, and it is
  only evidence when nothing failed.
- **Entry 87 §6 writes `indent/stdlib` and `BenchmarkMarshalIndentRow/ours` in
  one sentence.** `indent` is a corpus tag the mapper assigns, not part of any
  benchmark name in any snapshot; the three rows are
  `BenchmarkMarshalIndentRow/{stdlib,segmentio,sonic}`. The arithmetic in that
  item re-derives exactly either way and is correct.
- **The preamble's seven README anchors moved** with this round's README edits:
  618→620, 656→658, 658→660, 660→662, 673→675, 681→683. Line 606 did not move.
- Checked and left alone: `TestClassify`'s ten cases, the interior of
  `readmeSnapshotTables`, `throughputCorpora` dropping `coldstart` and nothing
  else, the tolerance ladder, `chartedDrawing`'s pins (unchanged by the anchor),
  and the 2,729 bar count.

### THE HAND-WRITTEN LISTS, WHAT THEY COVER, AND WHAT TIES THEM

This is the deliverable that ends must-fixes 2, 5 and 6 as a class. Every gate
whose scope is a list, the SOURCE the census must come from, and the assertion
that ties the two together. A row with no assertion is the defect.

	list                          the source it must cover        the assertion
	readmeSnapshotTables          the tables in README.md         TestEveryREADMETableAndCellIsAccountedFor:
	  (17 tables, 196 cells)                                      every table scanned out of the document is in
	                                                              this list or in the exempt list; nMapped+nExempt
	                                                              == tables found; every numeric cell of a mapped
	                                                              table is pinned
	readmeTablesWithNoSnapshot-   the same                        the same test, plus: the disclosure string must
	  Source (5 tables)                                           be in README.md within 12 lines above the header
	readmeTable.mult (23)         the × tokens in a mapped row    per row, len(printed) == len(pinned), in reading
	                                                              order, ranges counted as two
	readmeProseClaims (12)        the sentences under the tables  each pattern must match README.md exactly once
	knownLibraryXCategories (13)  knownLibraries in map.go        both directions + len() == len(), and the value
	                                                              is read back through classify
	familyXLabelPins (5)          chartedFamilies                 a missing entry is an error, and the label is
	                                                              then looked for in the written SVG
	chartedAxes                   chartedFamilies × the snapshot  noDeadSnapshotPins + a missing pin is an error;
	  (5 × 3)                       files on disk                 the bar count is Σ len(x)·(legends) = 2,729
	chartedDrawing (5 × 3)        the same                        the same
	readmeFigureBlockClaims (5)   docs/figures/*.svg              which wording is required is decided by the
	                                                              files, not by the list
	benchmarkFunctionsInBench     an AST walk of bench/           harness_test.go, 11 gates, both directions
	  and the ten beside it
	the fuzz list                 the Makefile + *_test.go        TestEveryFuzzTargetIsInTheFuzzList, both ways
	figureNames()                 docs/figures + README embeds    both directions; a figure not embedded and an
	                                                              embed with no file are each an error

The three that were broken all failed the same way: the count in the message
was `len(list)`, and nothing compared `len(list)` to the source.

### WHAT THE FINAL COMMIT MUST CONTAIN, IN ORDER

Not made here. Anchored on quoted text, because line numbers go stale between
writing this and running it. Steps 0-2 are new in this round.

0. **Decide which snapshot ships.** `compare-2026-08-22.json` was measured on
   2026-08-22, eight days after `0e6ae2b`, so every `ours` marshal row in it is
   the reflective encoder's number and `SMLMarshal/large/ours` is 2,338 ns
   against 1,263 in the run before. With §1 fixed, a fresh run on a quiet
   machine is the snapshot to publish. Publishing 08-22 as it stands ships the
   regression on the front page under a bold winner marker — which is now
   RC=1, not silent, but it is still the wrong number to publish. If it ships
   anyway, the two bold markers on Marshal small and Marshal large come off and
   the paragraph under that table is rewritten first.
1. `git add docs/bench/compare-<date>.json` for whichever snapshot step 0
   picks. **08-22 is untracked today**; every footnote and table pin would
   point at a file not in the repository.
2. **Re-run the root suite before rendering.** With §1 fixed the encoders are
   live again, so `make bench-check` against `testdata/bench/*.txt` is the
   first thing that sees the marshal path move.
3. Re-render all ten figures:
   `cd tools && go run ./benchchart -in ../docs/bench/compare-<date>.json -out ../docs/figures`.
   The mapper fix, the `coldstart` fix and the throughput baseline are all in
   this commit, so no figure ships a named swatch with no bar and every
   throughput figure carries the anchor its gate reads.
4. Repoint README.md's Performance link to that snapshot.
5. Re-derive the table cells. Against 08-22 that is **186 of the 196 cells**
   and **17 of the 23 multipliers**; `TestEveryREADMETableNumberIsInTheCitedSnapshot`
   names each one by line, column, row label, table, the benchmark behind it
   and the value at the printed precision.
6. Re-read the **bold markers**. `TestEveryBoldREADMECellIsItsRowsBest` names
   the two that invert; it does not fix them.
7. Re-derive the **prose under the tables**.
   `TestEveryProseClaimUnderTheTablesIsDerivable` names all twelve claims,
   including the two that are statements about who won a row.
8. Delete or reword README.md's *"The snapshot records Go 1.26.2, while the
   root module now requires Go 1.26.5"*, and the *"the 2026-08-08 snapshot"*
   written out in the paragraph under the field-get table. Both are read by a
   gate; the second was named nowhere in the previous recipe.
9. Replace the **five figure-block sentences**, anchored on quoted text:

	"**The ten committed figures were drawn by a chart mapper that has since
	  been fixed, and all ten change on a re-render.**"
	   -> "**The ten figures below were re-rendered after the chart mapper was
	      fixed; the account of what it was doing is kept because the numbers
	      in it are what the OLD figures showed.**"
	"the snapshot all ten carry in their footnote"
	   -> "the snapshot the old figures were drawn from"
	"Like for like they are 3.4183x, 3.3492x and 2.7596x; the figure draws
	  9.6394x, 9.4447x and 7.7818x"
	   -> "Like for like they were 3.4183x, 3.3492x and 2.7596x on the 08-08
	      snapshot the old figures were drawn from; the figure drew 9.6394x,
	      9.4447x and 7.7818x"
	"`streaming-ratio.svg` has a decode over an encode at 2.33x, and
	  `unmarshal-ratio.svg` has a cold start over a warm one"
	   -> the same sentence with "had" twice
	"The re-render is owed and needs a quiet machine; until it lands, the
	  figures below are the old mapper's output and the numbers in the tables
	  above are the ones to read."
	   -> "The figures below are the fixed mapper's output, re-rendered from
	      `docs/bench/compare-<date>.json`, and the ten titles name the
	      machine, the tier and the date they were measured on."

   All five were applied on a copy over a real re-render and the gate is green;
   applied without the re-render it is red, which is what keeps them in step.
10. Update the sentence *"the second re-derives 196 cells and 23 multipliers"*
    if either count moved; it is read by the gate that produces it.
11. Move `docs/wrong.md`'s **preamble anchors**;
    `TestTheWrongMdPreambleFindsTheFigureBlock` names each stale one.
12. Update `docs/roadmap.md`'s derived-counts block, which
    `TestTheRoadmapsRecordCountsAreReal` reads.

Everything above step 0 is in the tree now. Steps 0-12 are the commit.

## The coverage set was chosen by the person writing the gate, three times over — and a registered encoder that reached four of seven positions

An independent sign-off on the round above returned NOT MERGEABLE with eight
must-fixes. Its lanes were green, `make verify` was RC=0 and it left the tree
byte-identical.

Three of the eight are one shape, and it is not the shape entry 88 closed. That
one was **a count taken from the list it is counting**. This one is one level
out:

**THE THING BEING COVERED HAS MORE SHAPES THAN THE PERSON WRITING THE GATE
LISTED.** The reachability probe used the one `reflect.Kind` that cannot fail.
The number census stopped at table cells and never looked at the prose. The
table scanner recognised one markdown dialect out of five. In each case the
list was complete against itself and the SPACE it was a census of was never
enumerated.

So the deliverable at the end of this entry is the enumeration: for every gate
whose subject has a KIND, a FORM or a DIALECT, the shapes the language or the
format actually admits, and which of them the gate covers.

### 1. `reachProbe` is `struct{ A int }` — the one kind that cannot exhibit the bug

Entry 88 §1 fixed `RegisterEncoder` storing under a key nothing looked up, and
proved it at seven positions with a struct. A struct reaches the encoder cache
from all seven. **Four positions do not, for other kinds**, and every one of
them is a fast path that writes the value without ever asking for an encoder:

	path                        writes inline                      kinds
	encLeafOf -> the field loop  string/int/int64/uint/uint64/      8
	                             uintptr/bool/float64 fields
	encLeafOf -> compileLeaf-    the same, one element at a time    8
	  SliceEncoder
	compileSliceEncoder's        []byte as base64                   1 (uint8)
	  base64 arm
	compileInterfaceEncoder's    every scalar, straight off the     15
	  scalar arm                 reflect.Value, to avoid ptrOf

`type leafID int64` registered to write `"LEAF-REGISTERED"`: `Marshal` wrote
`{"F":7}` at a struct field, `[7]` at a slice element and `{"F":7}` inside an
interface, against a registration that says otherwise. Top level, array
element, map value and pointer target passed. The shipped doc says "a struct
field, a slice element or a map value" in as many words.

**The probe is now the whole matrix.** One named type per `reflect.Kind` that
can be marshalled — 26 of them — times the seven positions, in
`TestEveryMarshallableKindReachesItsRegisteredEncoder`. Against the tree as the
sign-off found it: **RC=1 with 32 messages**, 8 at a struct field, 9 at a slice
element (the eight leaf kinds plus `uint8`, which was being written as base64)
and 15 inside an interface. Green after the fix, twice.

Each arm has its own red probe, each on a copy:

	the encLeafOf registry check removed        RC=1,  8 messages (struct field)
	the interface wrapper removed               RC=1, 15 messages (inside an interface)
	the base64 registry guard removed           RC=1,  1 message  (`[]uint8` -> "Bw==")

**The fix moved the registry out of the encoder cache.** `RegisterEncoder` no
longer writes `encoderCache`; it writes `registeredEncoders`, a separate
`sync.Map` that `compileEncoder` reads as INPUT. That is what makes one answer
reach every position that resolves an encoder, and `encLeafOf` now returns
`leafNone` for a registered type for the same reason a `MarshalJSON` method
makes one not a leaf.

**The interface arm is the only one that costs anything, and it costs nothing
unless a registration asks for it.** `registeredInline` is set only when a
registered type's kind is one of the fifteen that arm writes inline, and it is
read ONCE, when an interface encoder is compiled — a program with no such
registration compiles exactly the closure that shipped. `BenchmarkGateMarshal`
walks `[]gateRow` and `BenchmarkGateMarshalFloats` goes through `encodeAny`;
neither reaches `compileInterfaceEncoder` at all.

### 2. Register-after-marshal was inconsistent, and the fix is a panic

Entry 88's fix made `RegisterEncoder`'s own paragraph false. "Registering after
a type has been encoded once has no effect" was true while the key was never
read; with the registration written into the cache under both keys, three
positions picked it up (top level, map value, inside an interface) and three
could not, because they had frozen a func value into a compiled encoder
(`encField.fn`, `compileSliceEncoder`'s `inner`, `compilePointerEncoder`'s
`inner`). **One type, two serialisations, in one program.**

Moving the registry out of the cache does not fix that by itself; it moves it.
A late registration still reaches every encoder compiled after it and no
encoder compiled before it, and a leaf type inside an interface compiles
nothing until the registration arrives — so the same type would still print two
things.

So the registration is refused instead. `compileEncoder` sets
`anyEncoderCompiled` (one store per type, never per value) and
`RegisterEncoder` panics if it is already set. The rule is one sentence,
enforceable, and the same at all seven positions: **a registration must arrive
before anything is encoded.** Red probe, the refusal removed: **RC=1, 1
message**. All in-tree registrations are in `init()`, in four files
(`register_test.go`, `bench/sml_gen.go`, `bench/simdjson_gen.go`,
`internal/gentest/simdjson_gen.go`).

This also closes the `LoadOrStore(waiter)` … `Store(k, f)` race the sign-off
raised as a lower-priority item: the trailing `Store` cannot clobber a
registration any more, because the registration is not in that map, and a
`RegisterEncoder` concurrent with a compile hits the panic rather than
disappearing.

### 3. Registering a builtin was shadowed inconsistently, and is now refused

`encodeAny` writes `string`, `bool`, `float64`, `int`, `int64`,
`json.Number`, `[]any` and `map[string]any` from a type switch, ahead of every
encoder and without reflect, because going through the compiled encoders for a
decoded document is an allocation per key and per value —  44,960 of them to
marshal a decoded twitter.json. `RegisterEncoder[int64]` was honoured as a map
value and ignored at the top level.

Putting a registry lookup in front of that switch would put it on every element
of every decoded document to serve a registration nobody makes; `canada` is
thousands of thousand-element rings and entry 23 is what per-element overhead
costs there. So those eight types are refused at the one moment anybody can see
it. Red probe, the refusal removed: **RC=1, 8 messages**, one per type. A named
type of the same kind is still registrable and is checked at all seven
positions by §1's matrix.

### 4. Two unguarded summary logs in the round's own newest gate, and six more beside them

`docs_counts_test.go:1720` and `:1724` — in
`TestTheFigureBlockDescribesTheFiguresThatAreThere`, written by the round that
guarded fourteen others. Changing one word in README's figure-block opening
prints *"…README.md's five figure-block claims are checked against that"*
immediately above `--- FAIL`.

Guarding them one at a time does not work, because the list of them is written
by whoever is looking. `TestEveryTrailingCountLogIsGuardedByTFailed` derives the
rule instead: **a `t.Log`/`t.Logf` that is the last statement of a `Test…`
function and prints a `%d` must be inside `if !t.Failed()`.** A count is a claim
about how much the gate reached; a trailing log with no count is a report of a
value and is left alone.

Over the repository: **353 `Test` functions in 120 files; 21 end in a guarded
summary, 0 in an unguarded count.** It found six the round had not:
`jsontestsuite_test.go:53`, `parallel_index_test.go:195`, `steady_test.go:32`
and `syntaxerror_test.go:52` are now guarded — the last prints *"%d offsets
agree with encoding/json"* directly under its own `t.Errorf` — and
`bench/escdist_test.go:70` (`%.2f` average) and `bench/invalid_test.go:30`
(`%q  same=%v`) are reports of values, not counts, and are not failures here.

Both probes, each on a copy: the bare form (`syntaxerror_test.go` unguarded)
**RC=1, 1 message**; the `if`/`else` form that escaped last round (the figure
block put back as it was) **RC=1, 1 message**, naming line 1724.

### 5. Twenty-three multipliers were pinned INSIDE cells; 83 numbers sit outside them

Outside every table and every fence, README.md prints 24 `×` tokens and 59
numbers carrying a unit or a percent. Nothing read one of them.
`TestEveryNumberInTheREADMEsProseIsAccountedFor` scans the page and requires
every token to fall inside a claim already pinned by `readmeProseClaims` or
inside a `readmeProseNumbers` entry that either DERIVES it from the cited
snapshot or says where it comes from instead:

	83 number tokens in README.md's prose:
	  26 derived from docs/bench/compare-2026-08-08.json
	  52 disclosed as coming from somewhere else
	   5 covered by a pinned prose claim
	   0 orphaned

The 52 are not a shrug: each names its source — the allocation table, whose
column the snapshot format does not carry; the sorted-keys re-measurement,
which is two passes of five and worse-of-the-minima; the at-scale rows, which
are not in the bench harness; corpus sizes; threshold constants; the 8.3% noise
floor; and the before-halves of before/after pairs, which no snapshot holds
because a snapshot holds the implementation that shipped.

**One number was already stale against the snapshot the page cites, with no
repoint involved.** `Valid` is 7,763.26 MB/s against sonic's 3,030.98 on
apache_builds — **2.5613×** — and the page said 2.5×. Corrected to 2.6×.

Red probes, each on a copy:

	a new unpinned `3.7×` in a sentence          RC=1,  1 message
	`0.169 ms` -> `0.170 ms`                     RC=1,  2 messages
	an anchor reworded, nothing else             RC=1,  2 messages
	the link repointed to 08-22, no other edit   RC=1, 23 messages

Both lines the sign-off named are in those 23:

	README                                       08-08          08-22
	`Scan` on the same three documents  µs       50/194/331     50/186/314
	the non-validating Scan+Get row     ms       0.169          0.163

and so are `268×` (coldstart, 267.5 -> 281.2), `1.11×` (indent, 1.110 -> 1.362),
`27.8 GB/s` (parallel twitter, 27.82 -> 26.41) and seventeen more.

### 6. Entry 88 §2's repoint count is 205, not 207 — and the whole suite says 238

Corrected here rather than in entry 88, which is a historical record. Under the
repoint with no other edit, on the tree as the sign-off found it,
`TestEveryREADMETableNumberIsInTheCitedSnapshot` emits **205** messages: 186
value cells, 16 exact multipliers, 1 past the `~` tolerance, the Go-version
sentence and the written-out date. Three runs, stable, and §3 and §5 of entry 88
already add to 205.

The number entry 88 §2 prints is the count for that one gate, not for the suite.
The suite total under the same repoint is **238** on that tree and **261** on
this one — the 23 above being the whole difference.

### 7. "Thirty bold markers" and the gate that reports 37

`docs_counts_test.go:1234`, in the comment over
`TestEveryBoldREADMECellIsItsRowsBest`. The gate prints "37 bold cells checked".
Corrected to thirty-seven.

### 8. The 12-step recipe does not compile

Steps 6 and 7 of entry 88's recipe say to re-read the inverted bold markers and
re-derive the prose. The three inverted claims cannot be corrected on the page
without also repointing their patterns in `readmeProseClaims`, because two of
the three capture the WORDS ("now the row's best", "ours in front") and the
third captures a percentage inside a sentence that has to be rewritten. Measured
here: rewriting those two sentences to say what 08-22 measures leaves

	the sentence carrying "how far Marshal large is from goccy"     0 matches
	the sentence carrying "Marshal small is the row's best"         0 matches
	the sentence carrying "Marshal large has ours in front of goccy" 0 matches

The recipe never says to touch `docs_counts_test.go`. The one at the end of this
entry does, and now also has to, for `readmeProseNumbers`.

### 9. Two markdown table forms escaped the census, and one that should have

`readmeTablesInDocument` tested `strings.HasPrefix(lines[i], "|")` on the RAW
header line while testing rows on the TRIMMED line, and tracked no fences at
all. Measured with a 23rd table added to README.md, before and after:

	form                              before  after
	plain                             RC=1    RC=1
	inside <details>                  RC=1    RC=1
	indented one space                RC=0    RC=1
	GFM, no leading/trailing pipes    RC=0    RC=1
	HTML <table>                      RC=0    RC=1  (refused, not parsed)
	inside a ``` fence                RC=1    RC=0  (it is not a table)

The separator regex now carries both pipe dialects, the header is tested
trimmed, rows are any following line with a pipe in it, fences are tracked, and
an HTML `<table>` anywhere in README.md is an error in its own right — the
census reads cells out of markdown and cannot read them out of HTML, so a table
of numbers written that way would carry every value past every pin in the file.
Unchanged on today's page: 22 tables, 17 backed, 5 exempt, 218 cells = 196 + 20
+ 2, 196 cells and 23 multipliers re-derived, 37 bold.

### THE ENUMERATION: EVERY GATE WHOSE SUBJECT HAS A KIND, A FORM OR A DIALECT

This is the deliverable that ends must-fixes 1, 5 and 9 as a class. The space
the gate is a census of, how large it is, and how much of it the gate covers.

	gate                          the space                       size  covered
	TestEveryMarshallableKind-    reflect.Kind past Invalid       26     26
	  ReachesItsRegisteredEncoder   x the 7 positions            x7    180 of 182
	                                                                  (2 unreachable)
	TestEveryNumberInTheREADMEs-  × tokens, and numbers with      83     83
	  ProseIsAccountedFor           ns/µs/ms/MB-s/GB-s/KB/MB/
	                                GB/B/% on them, outside
	                                tables and fences
	readmeTablesInDocument        markdown table dialects          6      6
	                                (plain, <details>, indented,        (5 read,
	                                 GFM bare, HTML, fenced)             1 refused,
	                                                                     1 excluded)
	TestEveryTrailingCountLog-    Test functions in the repo     353    353
	  IsGuardedByTFailed            x 2 trailing-log forms
	inlineWrittenKind             the kinds encLeafOf and         15     15
	                                compileInterfaceEncoder
	                                write with no encoder
	readmeSnapshotTables          the tables in README.md         22     17 + 5 exempt
	readmeTable.mult              × tokens inside mapped rows     23     23
	readmeProseClaims             the sentences under the tables  12     12
	knownLibraryXCategories       knownLibraries in map.go        13     13
	chartedAxes / chartedDrawing  families x snapshots on disk   5x3    5x3

The three rows that were broken were broken the same way: the size column was
never computed. `inlineWrittenKind` is the new hand-written list in this round,
so it is gated against its own source —
`TestInlineWrittenKindIsTheKindsTheFastPathsWrite` parses `marshal.go`, reads
the `reflect.X` cases out of `encLeafOf`'s and `compileInterfaceEncoder`'s
switches, and compares BOTH DIRECTIONS against the list over all 26 kinds.
Dropping `reflect.Float32` from the list: **RC=1, 1 message**.

### THE KIND x POSITION MATRIX

26 kinds, 7 positions, 182 cells. `.` = the registered encoder runs, and it is
this round's gate that says so. `X` = it did not, before this round. `-` =
unreachable by construction.

	kind           top  field  slice  array  map  ptr  iface
	Bool            .     X      X      .     .    .     X
	Int             .     X      X      .     .    .     X
	Int8            .     .      .      .     .    .     X
	Int16           .     .      .      .     .    .     X
	Int32           .     .      .      .     .    .     X
	Int64           .     X      X      .     .    .     X
	Uint            .     X      X      .     .    .     X
	Uint8           .     .      X      .     .    .     X
	Uint16          .     .      .      .     .    .     X
	Uint32          .     .      .      .     .    .     X
	Uint64          .     X      X      .     .    .     X
	Uintptr         .     X      X      .     .    .     X
	Float32         .     .      .      .     .    .     X
	Float64         .     X      X      .     .    .     X
	Complex64       .     .      .      .     .    .     .
	Complex128      .     .      .      .     .    .     .
	Array           .     .      .      .     .    .     .
	Chan            .     .      .      .     .    .     .
	Func            .     .      .      .     .    .     .
	Interface       -     .      .      .     .    .     -
	Map             .     .      .      .     .    .     .
	Pointer         .     .      .      .     .    .     .
	Slice           .     .      .      .     .    .     .
	String          .     X      X      .     .    .     X
	Struct          .     .      .      .     .    .     .
	UnsafePointer   .     .      .      .     .    .     .

32 X, which is the red probe's message count exactly. `Uint8` at a slice
element is the base64 arm and not `encLeafOf`; `Int8`/`Int16`/`Int32` and their
unsigned twins and `Float32` are missing from the field and slice columns
because `encLeafOf` requires the in-memory shape the writer wants, which is
eight bytes. The two `-` are the interface kind at the top level and inside
another interface: assigning to `any` keeps the DYNAMIC type, so no value
handed to `Marshal` can carry a named interface type as its own. `Invalid` is
the 27th `reflect.Kind` and is not a type.

The eight types `encodeAny` writes — `string`, `bool`, `float64`, `int`,
`int64`, `json.Number`, `[]any`, `map[string]any` — are outside the matrix
entirely: they cannot be registered at all (§3).

### WHAT IS STILL OPEN, JUDGED AND WRITTEN DOWN

- **The exactly-once prose gate fires on an innocent duplication.** Quoting one
  of the twelve pinned sentences into a highlights block makes its pattern
  match twice and the gate red. That is the design — a pattern matching twice
  cannot say which occurrence it checked — and the cost is that those twelve
  sentences may not be repeated verbatim on the page. Accepted: a highlight can
  paraphrase, and a paraphrase that states the same number gets its own entry in
  `readmeProseNumbers`.
- **`docs/bench/compare-2026-08-22.json` is still untracked**, and is still not
  the snapshot to publish. Its marshal rows are three measurements of a
  registration that had been dead for eight days; with §1 and entry 88 §1 both
  fixed, they are measurements of code that no longer runs.

### WHAT THE FINAL COMMIT MUST CONTAIN, IN ORDER

Not made here. Anchored on quoted text. Steps 0-2 replace entry 88's, and step 6
is the one entry 88's recipe left out.

0. **Re-benchmark. Do not publish 08-22.** `make bench-suite` on a quiet
   machine, load average under 1, and that is the snapshot every step below
   works from. Publishing 08-22 is strictly more editing than re-running: 186
   of 196 cells and 17 of 23 multipliers change, 23 of the 26 derived prose
   numbers change, both bold markers come off, and three prose claims invert.
1. `git add docs/bench/compare-<date>.json`. **It is untracked until this
   step**; every footnote and table pin would otherwise point at a file not in
   the repository.
2. `make bench-check` against `testdata/bench/*.txt` BEFORE rendering anything.
   With the registered encoders live again the marshal path moves, and this is
   the first gate that sees it.
3. Re-render all ten figures:
   `cd tools && go run ./benchchart -in ../docs/bench/compare-<date>.json -out ../docs/figures`.
4. Repoint README.md's Performance link to that snapshot — three occurrences.
5. Re-derive the table cells.
   `TestEveryREADMETableNumberIsInTheCitedSnapshot` names each one by line,
   column, row label, table, the benchmark behind it and the value at the
   printed precision.
6. **Edit `docs_counts_test.go` in the same commit.** Two lists move:
   - `readmeProseNumbers` — `TestEveryNumberInTheREADMEsProseIsAccountedFor`
     names every prose number whose derivation moved, by anchor;
   - `readmeProseClaims` — the three claims that invert cannot be corrected on
     the page without repointing their patterns, and the gate reports them as
     "matches README.md 0 times", not as a wrong number.
7. Re-read the **bold markers**. `TestEveryBoldREADMECellIsItsRowsBest` names
   the ones that invert; it does not fix them.
8. Re-derive the **prose under the tables**, including the two claims that are
   statements about who won a row.
9. Delete or reword README.md's *"The snapshot records Go 1.26.2, while the
   root module now requires Go 1.26.5"* and the *"the 2026-08-08 snapshot"*
   written out under the field-get table. Both are read by a gate.
10. Replace the **five figure-block sentences** with the replacements entry 88
    §9 quotes; `TestTheFigureBlockDescribesTheFiguresThatAreThere` is red both
    ways until the prose and the files agree.
11. Update *"the second re-derives 196 cells and 23 multipliers"* if either
    count moved.
12. Move `docs/wrong.md`'s **preamble anchors**;
    `TestTheWrongMdPreambleFindsTheFigureBlock` names each stale one.
13. Update `docs/roadmap.md`'s derived-counts block.

Everything above step 0 is in the tree now. Steps 0-13 are the commit.

## The hook beside the hook: a marshaler ignored in one position out of eight, and the harness that found four more nobody had asked about

An independent sign-off on the round above returned NOT MERGEABLE with five
must-fixes. Its lanes were green and it left the tree byte-identical.

Entry 89 said the shape was **the thing being covered has more shapes than the
person writing the gate listed**, and enumerated the KINDS. It enumerated the
wrong axis. Four times in one week a matrix covered the hook it was written for
and not the hook beside it:

	entry 88   a registration reaches seven positions      proved with a STRUCT,
	                                                       the one kind that
	                                                       cannot fail
	entry 89   every KIND reaches its registration         never asked what
	                                                       happens to a
	                                                       MarshalJSON at the
	                                                       same seven
	entry 90   MarshalJSON inside an interface             wrong the whole time
	§1
	entry 90   MarshalText on a map KEY, and `,string`     nobody had asked at
	§8         over four shapes                            all

The kinds were the columns. **The hooks were never a column at all**, and the
positions stopped at the seven `RegisterEncoder`'s own doc comment listed. So
the deliverable at the end of this entry is not another enumeration of kinds:
it is ONE differential harness whose axes are shapes x positions x hooks, every
cell compared against `encoding/json`'s own output — 1,406 cells — and it is
what found §8.

### 1. `MarshalJSON` and `MarshalText` were IGNORED inside an interface

`compileInterfaceEncoder`'s scalar arm writes fifteen kinds straight off the
`reflect.Value` to avoid `ptrOf`, which is a `reflect.New` per value. It did so
with **no marshaler check**, so a type that decides its own representation was
honoured at every position except that one:

	                                            simdjson        encoding/json
	MarshalJSON, string kind, in an interface   {"F":"x"}       {"F":"MJ"}
	MarshalJSON, int64 kind,  in an interface   {"F":7}         {"F":"MJI"}
	MarshalText,  int64 kind, in an interface   {"F":7}         {"F":"TM"}
	a []any struct field                        {"F":["x"]}     {"F":["MJ"]}
	a map[string]any struct field               {"F":{"k":"x"}} {"F":{"k":"MJ"}}

Reproduced in an external program with **zero registrations**, so
`registeredInline` never gated it: RC=1, five mismatches, twice.
`README.md:115` and `docs/lld/marshal-and-codegen.md:55` both say `Marshaler`
and `encoding.TextMarshaler` are honoured.

**The fix is a two-stage test, and the first stage is what makes it affordable.**
A type with NO METHODS cannot implement a one-method interface, and that is
every type a decoded document is made of — `string`, `float64`, `bool`,
`json.Number`, `[]any`, `map[string]any` all answer `NumMethod() == 0`. So
`Implements` is asked only of a type that has methods at all. Measured per
interface value, minimum of three runs of 2,000,000 iterations over six values:

	the switch on el.Kind() alone                     3.15 ns
	+ el.Type()                                       3.50 ns   (+0.35)
	+ el.Type().NumMethod()                           5.23 ns   (+1.72)  <- taken
	+ Implements on every value, no pre-filter       11.60 ns   (+8.10)
	+ a five-way compare against the builtin types    5.70 ns   (+2.20)

End to end, on 2,000 rows x 3 `any` fields — a payload that is 100% interface
values, which is the worst case and not a typical one — the gate costs
**1.066x and 1.071x** in two rounds of twelve interleaved repetitions,
**+2.15 and +2.26 ns per interface value**. `allocs/op` and `B/op` are
unchanged: 3 allocs/op, 81,979 B/op, in every arm.

Red probe, the gate removed, on a copy: the differential harness goes **RC=1
with 32 messages**.

### 2. The prose census printed ENTRY counts as TOKEN counts

`docs_counts_test.go` printed *"83 number tokens … 26 derived, 52 disclosed, 5
covered by a pinned prose claim"*. `derived` and `disclosed` counted entries in
`readmeProseNumbers`; the third term was the residual after subtracting them
from 83, so it absorbed the error and the line always added up.

	                 the gate said   the tokens are
	derived               26               24
	disclosed             52               52
	pinned claim           5                7

**Seventeen of the 83 tokens are covered by more than one entry** — three
entries all anchor on the sentence carrying `50 / 194 / 331 µs` and each claims
one of its three numbers — and the dead-entry check passed because it marks
EVERY covering span. Every token is now classified by the strongest span over
it, derived outranking disclosed outranking a claim, and the entry counts are
printed beside the token counts and named as a different thing.

	on the tree as the sign-off found it   83 tokens: 24 / 52 / 7 / 0 orphaned
	                                       from 78 entries, 26 deriving

Two red probes, each on a copy. **One token, two provenances** — the entry
deriving `331 µs` turned into one that discloses it: **RC=1, 1 message**,
naming both entries. **The class tally dropped**: RC=1, 1 message, *"the
classification accounts for 0 tokens and the page holds 83"*.

The same wrong split was published in **entry 89 §5** — corrected here, not
there, because that file is a record — and in `docs/verification.md:30`, which
is corrected in place because it is a reference page.

### 3. The refusal had a check-then-store window, and -race cannot see it

`RegisterEncoder` loaded `anyEncoderCompiled` and stored into
`registeredEncoders` twenty lines later. A compile of the same type inside that
interval neither panicked nor was reached.

Probe, on two copies, with the window widened by a 200 ms sleep at the exact
point the mutation opens — a registration in one goroutine, a `Marshal` of the
same type 20 ms later in another:

	BEFORE   RC=0   panicked=false   Marshal wrote {"A":1}
	AFTER    RC=1   panics

`-race` is silent on both: a `sync.Map` and an `atomic.Bool` are race-free at
the memory model whatever they are used for, so no detector finds this and only
the ordering argument does.

**The fix is store-then-check, with the first check kept.** The check ahead of
the store is the whole answer for a program that registers and encodes in
sequence, and it is the one that leaves the registry untouched. The check AFTER
the store closes the window: for the compile to miss the entry its read of the
registry must precede the `Swap`, and for this call to stay quiet its load of
the flag must precede the compile's store of the flag — which is ahead of that
read. The two orderings contradict each other.

The panic path puts back what the `Swap` displaced. Red probe, the restore
removed, on a copy: a recovered panic leaves ONE TYPE WITH TWO SERIALISATIONS
in one program —

	                     with the restore    without it
	a struct field       {"R":{"A":1}}       {"R":{"A":1}}
	a slice element      [{"A":1}]           ["REGISTERED-ENCODER-RAN"]
	a map value          {"k":{"A":1}}       {"k":{"A":1}}
	through **T          {"A":1}             "REGISTERED-ENCODER-RAN"

which is exactly the defect entry 89 §2 closed, reopened by the error path of
its own fix.

### 4. The panic fired on a benign pattern and its message misadvised

Go runs a package's variable initialisers BEFORE its `init` functions, so

	var warm = func() string { b, _ := simd.Marshal(v); return string(b) }()
	func init()              { simd.RegisterEncoder[T](enc) }

panics at program start with *"…called after something was already encoded…
**Register from an init function**"* — which is what the author did. The panic
itself is right: the registration genuinely cannot reach the encoder already
compiled. The advice sent the reader to rewrite the line that was already
correct.

The message now names the boundary that is really there: **before the first
encode anywhere in the process, package-level `var` initialisers included**, and
says why. So does the doc comment. `TestRegisteringAfterTheFirstEncodePanics…`
now reads the message for all three of those phrases; red probe, the old
message put back, on a copy: **RC=1, 3 messages**.

### 5. The interface wrapper cost 1.35x, and the shape the sign-off proposed is not the cheapest one

`withRegisteredInterfaceElems` did a `sync.Map.Load` on a `reflect.Type` for
every value reached through an interface. Measured on 2,000 rows x 3 `any`
fields, one registration differing only in KIND, two rounds of twelve
interleaved repetitions, minimum, `GOMAXPROCS=1`, both binaries rebuilt in the
same session:

	                              wrapper off   wrapper on   ratio   ns/value
	HEAD, sync.Map                    194,910      259,665   1.332      10.79
	HEAD, sync.Map (round 2)          189,950      259,611   1.367      11.61
	final, kind mask + frozen list    207,814      234,813   1.130       4.50
	final (round 2)                   203,521      232,340   1.142       4.80

**The wrapper is 2.4x cheaper per interface value and the on/off penalty falls
from 1.35x to 1.14x.** `allocs/op` and `B/op` are identical in all four arms:
3 allocs/op, 81,979 B/op.

**The sign-off proposed a plain read-only `map[reflect.Type]encodeFn` frozen at
first compile. Measured, it is WORSE than the `sync.Map` it replaces.** Per
interface value over the loop baseline, minimum of three runs of 2,000,000
iterations over six values:

	sync.Map.Load, a miss                    4.9 ns
	a plain frozen map, a miss               6.3 ns   <- the proposed shape
	a frozen map behind a kind mask          2.0 ns
	a frozen SLICE behind a kind mask        0.9 ns   <- taken

and end to end, one earlier session of nine interleaved runs, the same four
shapes as on/off ratios: sync.Map 1.306, frozen slice + mask 1.181, frozen map
+ mask 1.171, frozen map with NO mask 1.249. **The mask is what wins, not the
map.** Hashing a `reflect.Type` costs more than testing one bit: a registration
for a named `int64` cannot possibly be the encoder for a `string` or a
`float64`, and two thirds of the values in this payload are answered by
`mask & (1 << kind)` without a type compare. The list is a slice because the
registrations of an inline kind are one or two, and a linear scan of one entry
is one compare.

Both pieces are captured in the closure AT COMPILE TIME. That is safe for the
same reason the panic in §3 is: `compileEncoder` sets `anyEncoderCompiled`
before it gets here, and after that flag is set a registration cannot arrive.

### 6. Two disclosed README numbers were wrong, and one of them was a LABEL rather than a number

**`canada is 94% number bytes`**, disclosed as *"a property of canada.json"*.
Counting number literals outside strings over the corpus in the tree:

	total bytes            2,251,051
	number literals          111,126
	number bytes           2,027,678    90.08%
	digits alone           1,861,035    82.67%
	numbers plus commas    2,083,241    92.55%

**No definition of "number bytes" yields 94.** The 94 is real and it is not a
property of the document: it is `numberDense`'s OWN reading of the first 2 KB
over the set `0123456789.+-eE,[]` — **1,917 of 2,048 bytes, 93.60%**. The two
numbers beside it in `valid.go`'s comment settle it, because they match the same
column and nothing else: mesh reads **90.2%** on that head and the comment says
90, `numbers` reads **100.0%** and the comment says 100. Three probe readings
were written down as three document properties.

So the number stays and the sentence says what it measures, on the page and in
`valid.go`, with the document's own 90% beside it. This is entry 62's shape —
*a label pinned apart from what it measures* — at one remove: the label was
pinned, and it named the wrong quantity.

**`Streaming, 50,000 newline-delimited records, 6.5 MB`**, disclosed as *"the
size of the streaming input"*. `bench/stream_test.go`'s `ndjson(50000)` builds
**4,070,372 bytes = 4.07 MB (3.88 MiB)**.

**And it did not have to be disclosed at all.** Every streaming benchmark calls
`b.SetBytes(len(data))`, so the fixture's size is `mbps x nsMin` in the
snapshot the page already cites, and all eight rows agree:

	BenchmarkStreamDecode/ours     4,070,386      BenchmarkStreamEncode/ours     4,070,370
	BenchmarkStreamDecode/goccy    4,070,354      BenchmarkStreamEncode/goccy    4,070,372
	BenchmarkStreamDecode/sonic    4,070,315      BenchmarkStreamEncode/sonic    4,070,334
	BenchmarkStreamDecode/stdlib   4,070,454      BenchmarkStreamEncode/stdlib   4,070,396

It is now a DERIVED entry, not a disclosed one. A disclosure is a promise that
a number cannot be re-derived, and this one could be, from the file the page
links.

**A SEVENTH markdown dialect.** `readmeTablesInDocument` and
`readmeProseSpans` both toggled a fence on ` ``` ` alone. CommonMark has two
fence characters, and a `~~~` block was a fence to neither of them. Entry 89 §9
enumerated six dialects and reported six covered out of six; the format admits
seven. Measured with a 23rd table and a `3.7×` added to README.md inside a
`~~~` block:

	                                      before   after
	a pipe table inside a ~~~ fence       RC=1     RC=0   (it is not a table)
	a number inside a ~~~ fence           RC=1     RC=0   (it is not prose)
	the same table with no fence at all   RC=1     RC=1
	the same inside a ``` fence           RC=0     RC=0

Three messages before, none after, and the two reverse probes hold. A fence is
now closed only by the character that opened it, which is CommonMark, so a
` ``` ` line inside a `~~~` block is content.

The census on today's page is unchanged — 22 tables, 218 cells, 196 + 20 + 2,
37 bold — and the prose census moved only by the two sentences this section
rewrote: **85 tokens, 25 derived, 53 disclosed, 7 covered by a pinned claim, 0
orphaned, from 80 entries**.

### 7. "At every position T can appear" is an over-claim, and a map key is the counter-example

`RegisterEncoder`'s doc comment said it is used *"at every position T can
appear"* and then listed six. A map KEY is a position T can appear in and is
not one of them: a key is written by the map encoder out of the key's own text
and no encoder for T is consulted. Nor is T's appearance as a field of another
registered type, whose `AppendFunc` writes the whole of it.

The comment now says "wherever a value of type T is written from its type",
lists the seven, and names the two exclusions. The harness asserts the map-key
exclusion over **22 kinds** rather than leaving it out, because a position left
out cannot be told from a position that passes.

### 8. WHAT THE HARNESS FOUND ON ITS FIRST RUN: four more divergences, none of them in any must-fix

The harness is `differential_test.go`: every shape x every position x every
hook, each cell compared against `encoding/json`'s own output.

	axis        what it enumerates                                    size
	positions   top level, struct field, slice element, array          8
	            element, map value, pointer target, inside an
	            interface, and a map KEY
	hooks       none, MarshalJSON value receiver, MarshalJSON          8
	            pointer receiver, MarshalText value receiver,
	            MarshalText pointer receiver, `,string`,
	            `omitempty`, RegisterEncoder
	kinds       one named type per reflect.Kind                       26

	TestTheDifferentialMatrix              942 cells   833 byte-identical,
	                                                   109 refused by both
	TestTheDifferentialTagMatrix           267 cells   236 byte-identical,
	                                                    31 refused by both
	TestTheDifferentialRegistrationMatrix  175 cells + 22 map-key cells
	TestTheDifferentialMatrixCoversEveryKind            26 of 26 kinds
	                                     1,406 cells

Two cells failed on the first run and two more failed as soon as the tag hooks
were crossed with the marshaler hooks — the same cell-beside-the-cell move that
opened this entry, applied to the harness itself. All four are this library
disagreeing with `encoding/json`, all four are fixed, and all four were
reproduced in an external program with zero registrations before anything was
changed:

	                                     simdjson                 encoding/json
	MarshalText on a STRING-kind map key {"TMV":1}                {"s":1}
	`,string` on a MarshalJSON type      {"f":"{\"o\":1}"}        {"f":{"o":1}}
	`,string` on a MarshalText type      {"f":"\"TT\""}           {"f":"TT"}
	`,string` on a nil pointer           {"f":"null"}             {"f":null}

**The map key is `resolveKeyName`'s order, and it is backwards from every other
position.** `encoding/json` tests `k.Kind() == reflect.String` FIRST and asks
for a `TextMarshaler` second, so a named string type with a `MarshalText`
method is written through the method everywhere in a document except as a map
key, where it is written as its own text. `compileMapEncoder` had
`keyIsString := !keyText && kt.Kind() == reflect.String` — the method first —
and `mapKeyString` had the same order. An integer-kind or bool-kind key with
`MarshalText` does go through the method, in both libraries, and did before.

**`,string` is three rules, and the encoder was using the DECODER's.** `quotable`
in `errcontext.go` is the decoder's test: it asks about `Unmarshaler` and it
strips every level of pointer. The encode side needs three different things,
all of which `encoding/json` gets from where it puts the quoting rather than
from a predicate:

  - a type that decides its own representation IGNORES `,string`, because
    `marshalerEncoder` and `textMarshalerEncoder` never read `opts.quoted`;
  - `typeFields` follows ONE pointer and only an UNNAMED one, so `**int` and a
    named `type P *int` are not quoted at all;
  - a nil pointer writes a bare `null`, because `ptrEncoder` returns before the
    encoder that reads `opts.quoted` ever runs.

`encQuoted` is those three, next to the encoder that uses them. Red probes,
each on a copy: the map-key order put back, **RC=1, 1 message**; `encQuoted`
reverted to `quotable` and the nil-pointer check removed, **RC=1, 36 messages**.

The exemption list `diffDeclared` is EMPTY, and that is the finding. Every cell
the harness disagreed on was a defect and not a difference of opinion.
`RegisterEncoder` is the one hook `encoding/json` has no counterpart for and is
checked against its own oracle instead. An exemption that stops suppressing
anything is an error in its own right — red probe, an entry added for a cell
that agrees: **RC=1, 1 message** — so a list of exemptions cannot outlive what
it exempts.

### THE COUNTS THIS ROUND MOVED

	                                        entry 89   here
	## entries in docs/wrong.md                  89       90
	entries with a loss word                     52       53
	Test functions / files                  353/120  357/121
	  guarded trailing summaries                 21       25
	README prose number TOKENS                   83       85
	  derived / disclosed / pinned claim    26/52/5  25/53/7
	  readmeProseNumbers entries                  78       80
	markdown table dialects enumerated          6/6      7/7

The prose split moved twice: 26/52/5 was never the token split at all and the
tree as the sign-off found it reads 24/52/7 (§2); §6 then added two tokens to
the page. README table cells, multipliers, tables and bold markers are
unchanged — 196, 23, 22, 37 — because nothing this round touched a table.

### THE PROBES, IN ONE PLACE

Every one on a full copy of the tree, never in it.

	probe                                        result
	the interface marshaler gate removed         RC=1, 32 messages
	the map-key order put back                   RC=1,  1 message
	encQuoted -> quotable, nil check removed     RC=1, 36 messages
	a diffDeclared entry that suppresses nothing RC=1,  1 message
	the interface registration wrapper removed   RC=1, 15 messages
	one token derived AND disclosed              RC=1,  1 message
	the token classification not tallied         RC=1,  1 message
	the old panic message put back               RC=1,  3 messages
	the §3 window widened, before the fix        RC=0, silent divergence
	the §3 window widened, after the fix         RC=1, panics
	the §3 restore removed                       two serialisations, one program
	a pipe table and a number in a ~~~ fence     RC=1 -> RC=0, 3 messages -> 0
	the same with no fence                       RC=1, 3 messages, both trees

### WHAT IS STILL OPEN, JUDGED AND WRITTEN DOWN

- **The `,string` fix narrows what this library quotes, and that is a behaviour
  change on a v1 surface.** It is a change toward `encoding/json`, which is the
  documented contract — `README.md:115` and the LLD both promise the stdlib's
  semantics — so the previous output was the defect and not the promise. Four
  shapes move: a `,string` field whose type has `MarshalJSON` or `MarshalText`,
  a named or multi-level pointer, and a nil pointer.
- **`docs/bench/compare-2026-08-22.json` is still untracked and still not the
  snapshot to publish**, for the reason entry 89 gives.
- **The interface marshaler gate is 2.2 ns per interface value and nothing
  hoists it.** The type inside an interface is not known until the value
  arrives, and the three cheaper predicates measured above are all wrong or
  slower. A per-`encodeState` memo was not tried: the types in a decoded
  document cycle, and a one-entry cache over a cycle is a miss every time.

### WHAT THE FINAL COMMIT MUST CONTAIN, IN ORDER

Not made here. Anchored on quoted text. Steps 0-13 are entry 89's, with 6 and
12 already true of this tree and step 5 unchanged; everything in §1-§8 above is
in the tree now.

0. **Re-benchmark. Do not publish 08-22.** `make bench-suite` on a quiet
   machine, load average under 1, and that is the snapshot every step below
   works from. Publishing 08-22 is strictly more editing than re-running.
1. `git add docs/bench/compare-<date>.json`. **It is untracked until this
   step**; every footnote and table pin would otherwise point at a file not in
   the repository.
2. `make bench-check` against `testdata/bench/*.txt` BEFORE rendering anything.
3. Re-render all ten figures:
   `cd tools && go run ./benchchart -in ../docs/bench/compare-<date>.json -out ../docs/figures`.
4. Repoint README.md's Performance link to that snapshot — three occurrences.
5. Re-derive the table cells.
   `TestEveryREADMETableNumberIsInTheCitedSnapshot` names each one by line,
   column, row label, table, the benchmark behind it and the value at the
   printed precision.
6. **Edit `docs_counts_test.go` in the same commit.** Two lists move:
   `readmeProseNumbers`, which
   `TestEveryNumberInTheREADMEsProseIsAccountedFor` names by anchor, and
   `readmeProseClaims`, whose three inverting claims the gate reports as
   *"matches README.md 0 times"* rather than as a wrong number.
   **One entry in that list is newly derived and moves with the snapshot rather
   than with the prose**: the `4.07` in
   *"50,000 newline-delimited records, 4.07 MB:"* is `mbps x nsMin` of
   `BenchmarkStreamDecode/ours`, and round 5 renamed that benchmark to
   `BenchmarkStreamDecode/decode/ours` — so this entry is RED against the new
   snapshot until its key is repointed, and it is the only prose number whose
   derivation depends on a benchmark NAME that changed.
7. Re-read the **bold markers**. `TestEveryBoldREADMECellIsItsRowsBest` names
   the ones that invert; it does not fix them.
8. Re-derive the **prose under the tables**, including the two claims that are
   statements about who won a row.
9. Delete or reword README.md's *"The snapshot records Go 1.26.2, while the
   root module now requires Go 1.26.5"* and the *"the 2026-08-08 snapshot"*
   written out under the field-get table. Both are read by a gate.
10. Replace the **five figure-block sentences** with the replacements entry 88
    §9 quotes; `TestTheFigureBlockDescribesTheFiguresThatAreThere` is red both
    ways until the prose and the files agree.
11. Update *"the second re-derives 196 cells and 23 multipliers"* if either
    count moved.
12. Move `docs/wrong.md`'s **preamble anchors** again if step 9 or step 10
    changes README.md's line count.
    `TestTheWrongMdPreambleFindsTheFigureBlock` names each stale one. They were
    moved here, by two lines each, for §6's rewrite of the density sentence.
13. Update `docs/roadmap.md`'s derived-counts block.

## An oracle that returns early on a shared outcome is not an oracle for that outcome: 150 cells, a window closed in one direction, and nine pins where the recipe named one

An independent sign-off on the round above returned NOT MERGEABLE with two
must-fixes. Its lanes were green and it left the tree byte-identical. It called
the byte-level work of that round the cleanest it had checked — 0 divergences
across 120 `,string` cells and 42 deterministic map-key cells — and **neither
must-fix is in the emitted bytes**. One is in the concurrency argument the
entry wrote down, one is in the recipe at the end of it, and the three findings
beside them are all in the HARNESS: cells that counted themselves as checked
and checked nothing.

Entry 90 said the shape was *the hooks were never a column at all*. This
round's shape is one remove further in:

	entry 88   a registration reaches seven positions   proved with the one
	                                                    kind that cannot fail
	entry 89   every KIND reaches its registration      never asked about the
	                                                    hook beside it
	entry 90   shapes x positions x hooks, 1,406 cells  150 OF THEM ASSERTED
	                                                    NOTHING
	entry 91   every early return gets an assertion     and one of them was
	                                                    hiding a divergence

**150 of 1,406 cells could not fail.** 140 because `diffOne` returned the
moment both libraries refused, and 10 because `diffRegNotAKey` returned the
moment `Marshal` did. Both counted the cell. Both printed it in a summary. A
cell that cannot fail is indistinguishable in every log from a cell that
passes, which is the same defect as a position left out — entry 90 §7 said so
about positions and then shipped it about outcomes.

### 1. THE CONCURRENT WINDOW WAS CLOSED IN ONE DIRECTION, AND THE ENTRY WROTE THE ARGUMENT DOWN AS IF IT CLOSED BOTH

Entry 90 §3 replaced check-then-store with store-then-check and argued:

> for the compile to miss the entry its read of the registry must precede the
> `Swap`, and for this call to stay quiet its load of the flag must precede the
> compile's store of the flag — which is ahead of that read. The two orderings
> contradict each other.

Every clause of that is true. It establishes *"either the compile sees the
registration or this panics"*. **It does not establish the converse, and both
happen.** The `Swap` lands; a concurrent `compileEncoder` reads the registry
and builds the registered encoder into `encoderCache`; the second
`anyEncoderCompiled.Load()` then panics and the restore **deletes the registry
entry — the cache keeps it**, and so does any struct or slice encoder that
froze the func value.

Probe, on a copy, two env-gated sleeps at the two points the window opens
(`compileEncoder` after `anyEncoderCompiled.Store(true)`; `RegisterEncoder`
between the `Swap` and the second check), an external program with a `replace`
directive, `-race`, `PROBE_REGISTER_SLEEP=500ms`, **3 of 3 runs identical**:

	compile goroutine: Marshal(T) = "REGISTERED-ENCODER-RAN"
	registration panicked=true      <- the caller recovered and was told it
	                                   did not take
	after the race:
	  T on its own        "REGISTERED-ENCODER-RAN"
	  a struct field      {"R":"x"}
	  a slice element     ["x"]
	  a map value         {"k":"REGISTERED-ENCODER-RAN"}
	  through **T         "x"
	  inside an interface {"F":"x"}

**One type, two serialisations, after a recovered panic** — the shape of §3's
own red probe, produced by the fixed code, and the defect entry 89 §2 closed
reopened by the error path of entry 90 §3's fix. `-race` is silent, as §3 says
it must be. Control, neither window widened: `panicked=false`, the registration
wins at all six positions, 2 of 2.

**The fix is a lock, not a third ordering of the atomics.** `registryMu` is an
`RWMutex`. `RegisterEncoder` holds it for WRITING across ONE check and its two
stores. `freezeRegistryFor` — new, and now the only place `anyEncoderCompiled`
is set and the only place `compileEncoder` reads the registry — holds it for
READING across both. A registration is then either wholly before a compile
records itself, and is in the registry that compile reads, or wholly after it,
and panics **having stored nothing at all**. There is nothing to put back, so
the restore is gone, and with it the `Swap`/`prev`/`hadPrev` bookkeeping and
entry 90's own note that `registeredInline` was set before the `Swap` and never
restored: both stores are inside the critical section and neither happens on
the panic path.

**It does not cost the hot path.** The read lock is taken once per (type,
addressability) COMPILE — never per value — and the write lock once per
registration. Nothing on the encode path takes it. `BenchmarkGateMarshal`,
`GOGC=off`, `GOMAXPROCS=1`, three interleaved repetitions, minimum:
158,536,852,342 instructions against 158,538,925,340, which is 0.999987 and is
the two binaries being the same binary on that path.

The symptom needs an interleaving no in-package test can force — by the time
any test runs, `anyEncoderCompiled` is set and every registration is refused
before it can store — so the two in-tree gates assert the FIX, each from one
side of the lock:

	TestARegistrationWaitsForACompileReadingTheRegistry
	    holds RLock, asserts RegisterEncoder does not complete inside it
	    RED with the write lock deleted from RegisterEncoder: RC=1, 1 message
	TestACompileWaitsForARegistrationStoringIntoTheRegistry
	    holds Lock, asserts freezeRegistryFor does not complete inside it
	    RED with the read lock deleted from freezeRegistryFor: RC=1, 1 message

Each also asserts the reverse — that the waiting side finishes once the lock is
released — so a gate that passes by deadlocking is a gate that fails. Green
probe, the fix in place, the same external program: with the registration's
store first, `panicked=false` and all six positions registered, 3 of 3; with
the compile first, `panicked=true` and all six positions plain, 3 of 3. **One
serialisation in every arm.**

### 2. THE RECIPE NAMED ONE REPOINT AND NINE PINS NEED IT

Entry 90's step 6 says the `4.07` in *"50,000 newline-delimited records, 4.07
MB"* is

> the only prose number whose derivation depends on a benchmark NAME that
> changed

which is literally true and therefore misleading. It is the only one in
`readmeProseNumbers`. `docs_counts_test.go`'s `readmeTables` pins **eight more**
README cells to the same old names:

	"`Decoder`": {"BenchmarkStreamDecode/ours", ".../goccy", ".../sonic", ".../stdlib"}
	"`Encoder`": {"BenchmarkStreamEncode/ours", ".../goccy", ".../sonic", ".../stdlib"}

and `bench/stream_test.go` now emits `BenchmarkStreamDecode/decode/<lib>` and
`BenchmarkStreamEncode/encode/<lib>`. Those eight are step 5's, not step 6's,
and step 5 says only "re-derive the table cells".

**Nine pins, ten occurrences** — the prose entry names its benchmark twice, once
for `mbps` and once for `ns`. Rehearsed on a copy by renaming the eight stream
rows inside `compare-2026-08-08.json`:

	gate                                          before repoint   after
	TestEveryREADMETableNumberIsInTheCitedSnapshot  RC=1, 10 msgs   RC=0
	  8 x "pinned to BenchmarkStreamDecode/ours
	      and the snapshot has no such row; the
	      pin is dead" (README 407, 408)
	  "it reached 188 and 23"
	  "188 compared and 196 are pinned"
	                                                                196 cells,
	                                                                23 multipliers
	TestEveryNumberInTheREADMEsProseIsAccountedFor  RC=1, 1 msg     RC=0, 85 tokens

**The repoint is not made here**, because the snapshot the page cites today
still holds the old spelling and the pins are right until that link moves. What
is made here is the warning, at the two places the edit happens: a comment on
the `Decoder`/`Encoder` rows and one on `readmeProseNumbers`' entry, each
naming the other and both naming the count. The corrected recipe at the end of
this entry puts all nine in the step that owns them.

`parentCorpusTags` is idempotent and handles both name forms, so step 3 is
safe, and `make bench-check` runs only `BenchmarkGate` and is unaffected.

### 3. TEN OF THE TWENTY-TWO MAP-KEY CELLS ASSERTED NOTHING

`diffRegNotAKey` did

	got, err := Marshal(map[T]int{v: 1})
	if err != nil {
		return 1 // the key kind is one encoding/json refuses too
	}

— counted, no oracle. Instrumented on a copy of the tree as the sign-off found
it: **12 asserted, 10 early-returned** — `bool float32 float64 complex64
complex128 array chan pointer struct unsafepointer`. The summary line said all
22 *"did not [reach the registered encoder], which is the contract"*, and for
ten of them **the map did not encode at all**. A sentinel cannot be found in
output that does not exist.

The comment even said why it was safe — *"the key kind is one encoding/json
refuses too"* — which is a claim about encoding/json that nothing asked
encoding/json about. It is now asked: the cell goes through `diffOne`, so the
oracle is what encoding/json wrote or the error it refused with, and the
sentinel check runs on top of it as the one assertion encoding/json cannot
make. **12 byte-identical and 10 refused by both with the same message.**

### 4. AN ORACLE THAT RETURNS EARLY ON A SHARED OUTCOME IS NOT AN ORACLE FOR THAT OUTCOME

`diffOne` had the same shape at the top:

	if ours.failed && std.failed {
		tally.bothFail++
		return
	}

**109 cells of the matrix and 31 of the tag matrix — 140 — asserted only that
neither library produced bytes.** A refusal is an output: it is the part of the
result a caller reads, and two libraries refusing for different stated reasons
have not agreed. `diffResult` now carries the message and `diffOne` compares
it, with `bothFail` redefined to mean *refused AND said the same thing*.

**On its first run the new comparison went RC=1 with 34 messages, every one of
them a map KEY.** An unsupported key type was refused per ENTRY, from
`mapKeyString`, against the KEY's type:

	                              this library                    encoding/json
	map[dp_bool]int    json: unsupported type: simdjson.dp_bool   json: unsupported
	                                                              type: map[simdjson.dp_bool]int

Two things follow from where the refusal was made rather than from what it
said. `encoding/json`'s `newMapEncoder` refuses the whole map TYPE at compile
time, so the error names the map — and **an empty map of that type is refused
too**, where this library wrote `{}` and never reached a key. The check is now
at compile time against the same predicate stdlib uses (string kind, integer
and unsigned kinds including `uintptr`, or a value-receiver `TextMarshaler`),
returning `UnsupportedTypeError` for the map type. 34 messages to 0.

**150 cells changed from unasserted to asserted**: 109 + 31 in `diffOne` and 10
in `diffRegNotAKey`. Twelve more — the map-key cells that did reach the
sentinel check — went from a one-sided assertion (the sentinel is absent) to
encoding/json's own bytes.

### 5. THE WRONG METHOD NAME IN A USER-VISIBLE ERROR, AT EVERY POSITION

`json.MarshalerError` takes the method name it prints from an **unexported**
field, and a zero one reads `MarshalJSON` whichever method failed. Every
composite literal built outside `encoding/json` is a zero one. This package
built five, and two are on the `MarshalText` path:

	a failing MarshalText, top level, this library
	  json: error calling MarshalJSON for type simdjson.derrtv_string: ...
	encoding/json
	  json: error calling MarshalText for type simdjson.derrtv_string: ...

`marshalerError(t, err, srcFunc)` sets the field through `reflect` behind
`IsValid`/`Kind`/`CanAddr` guards, so a future Go that renames or drops it
leaves the error reading exactly as it does today. The error's TYPE is
unchanged, which matters: `compat.go` aliases `MarshalerError` and callers
type-assert and unwrap it.

**And a map key's failure was not wrapped at all.** stdlib's `mapEncoder`
wraps whatever `resolveKeyName` returns as
`json: encoding error for type "map[K]V": "..."`; this returned the method's
error bare, so the same failure read differently depending on whether the value
was a map key.

The hook that reaches all of this is new, and it is a hook rather than a kind:
six types — `MarshalJSON` and `MarshalText`, value and pointer receiver, string
kind and int kind — through all eight positions and both struct tags. The kind
axis is deliberately not crossed, and the reason is stated in the file: the
message is a property of the METHOD, and what varies by kind is which BRANCH
reaches it. There are two, a string-kind key never calling `MarshalText` at all
and an integer-kind key reaching it through `mapKeyString`, and both are
covered.

Red probes, each on a copy:

	the two MarshalText sites reverted to a zero MarshalerError   RC=1, 20 msgs
	the map-key wrapper removed                                   RC=1,  1 msg

The 20 are 7 positions x 2 kinds for the value receiver, 2 addressable
positions for the pointer receiver, and 2 under each tag. **None of them was
reachable before this round**, because every one of those cells ended in "both
refused" and returned.

### 6. `el.Type()` THREE TIMES, AND WHAT ENTRY 90 §1'S RATIO IS A PROPERTY OF

`compileInterfaceEncoder` scoped `et` inside the marshaler-gate `if`, so the
`numberRType` compare in the String arm and the fallback lookup at the bottom
each called `el.Type()` again. The disassembly of the closure:

	                                    before   after
	CALL reflect.Value.Type             3        1
	instructions in the function        429      420

`reflect.Value.Type` is a call the compiler cannot common up, and the profile
shows why it matters at all: it is 1.65% of this payload before the hoist.

Measured on a benchmark **added to the tree in this round** — 2,000 rows x 3
`any` fields, the payload entry 90 §1 and §5 both used and neither had in the
repository. `GOGC=off` (with the collector on, instructions retired swing 6%
run to run and nothing is measurable), `GOMAXPROCS=1`, both binaries built in
one session, three interleaved repetitions, minimum:

	payload                      before          after           ratio
	3 short strings              28,231,212,780  28,003,474,407  0.99193
	string / float64 / bool      28,808,086,383  28,727,414,045  0.99720
	BenchmarkGateMarshal         158,538,925,340 158,536,852,342 0.999987

**−0.81% and −0.28% instructions**, and the control is the same binary.
`B/op` and `allocs/op` are 81,947 and 2 in both arms. Wall-clock is not quoted:
the load average was above 8 and the delta is an order of magnitude under the
8.3% floor.

Per interface value the two payloads agree on what was removed: 12,000,000
values, 227,738,373 instructions saved on the string payload — **19.0 per
value** — and 80,672,338 on the mixed one, **6.7 per value**, which is one
third of it because only one of its three fields takes the String arm.

**ENTRY 90 §1's `1.066x` AND `1.071x` ARE A PROPERTY OF THE PAYLOAD, NOT OF THE
GATE, AND THE ENTRY DOES NOT SAY SO.** Measured here with the three gate lines
deleted, same method, same three repetitions:

	payload                      gate on         gate off        ratio
	3 short strings              28,002,591,443  27,498,485,235  1.01834
	string / float64 / bool      28,726,893,388  28,228,668,433  1.01765

**1.018x on two payloads that are also 100% interface values**, against §1's
1.066x/1.071x. The per-value cost is the number that carries: **42.0 and 41.5
instructions per interface value**, and it is stable across the two payloads
where the ratio is not. A ratio needs its denominator named, and §1 named
neither the payload's baseline nor the binary's.

**The binary matters as much as the payload, and that is a second finding.**
This measurement runs in the root test binary, where `frozenInlineRegistrations`
returns **30** inline-kind registrations — the 15 `dre_*` types
`differential_test.go` registers and 15 more from `register_test.go` — so
`withRegisteredInterfaceElems` wraps the encoder and every scalar interface
value walks a 30-entry linear scan of `reflect.Type` compares. The profile of
the string payload:

	runtime.ifaceeq                          24.18% flat
	withRegisteredInterfaceElems.func1       23.08% flat
	compileInterfaceEncoder.func5             6.59% flat
	reflect.Value.Type                        1.65% flat

Entry 90 §5 chose a slice over a map because *"the registrations of an inline
kind are one or two, and a linear scan of one entry is one compare"*. That is
right about a consumer and wrong about this repository's own test binary, which
has thirty — and the ratios above are measured against a baseline inflated by
that scan. It is not a defect in shipped code and nothing is changed for it; it
is recorded because it is the denominator of every interface-path ratio anyone
measures in this package's own tests.

### THE COUNTS THIS ROUND MOVED

	                                        entry 90    here
	## entries in docs/wrong.md                  90       91
	Test functions / files                  357/121  359/121
	  guarded trailing summaries                 25       25
	differential cells                        1,406    1,466
	  matrix / tag / registration / map key  942/267    990/279
	                                        /175/22   /175/22
	  cells that assert nothing                 150        0
	README prose number TOKENS                   85       85
	  derived / disclosed / pinned claim     25/53/7  25/53/7
	README table cells / multipliers         196/23   196/23

The two new Test functions are §1's pair of lock gates. The cell count moved by
60 — 48 positions and 12 tag cells for §5's failing-marshaler hook — and the
one that matters is the last row of the cell block.

### THE PROBES, IN ONE PLACE

Every one on a full copy of the tree, never in it.

	probe                                          result
	the §1 window widened at both points, before   one type, two
	  the fix                                      serialisations, 3 of 3
	the same, control, neither window widened      registration wins, 2 of 2
	the same, after the fix, store first           registration wins, 3 of 3
	the same, after the fix, compile first         all plain, panicked, 3 of 3
	the write lock deleted from RegisterEncoder    RC=1, 1 message
	the read lock deleted from freezeRegistryFor   RC=1, 1 message
	the 8 stream rows renamed in the snapshot      RC=1, 10 msgs -> RC=0
	  and then all nine pins repointed                    RC=1, 1 msg -> RC=0
	diffRegNotAKey instrumented, pre-change tree   10 of 22 with no oracle
	the error-message oracle, first run            RC=1, 34 msgs, all map keys
	the two MarshalText sites left zero-valued     RC=1, 20 messages
	the map-key error wrapper removed              RC=1, 1 message
	the interface marshaler gate deleted           1.018x instructions

### WHAT IS STILL OPEN, JUDGED AND WRITTEN DOWN

- **The map-key refusal is a behaviour change on a v1 surface.** A
  `map[K]V` whose key kind nothing can write now fails at the first encode
  rather than at the first entry, so an EMPTY map of that type is an error
  where it used to be `{}`, and the error names the map type rather than the
  key type. It is a change toward `encoding/json`, which is the documented
  contract, so the previous output was the defect and not the promise.
- **The `MarshalText` name and the map-key wrapper are also user-visible error
  text.** Anything matching on the string `error calling MarshalJSON` for a
  failing `MarshalText` will stop matching. Matching on the type is unchanged.
- **`marshalerError` writes an unexported field of a stdlib struct through
  `reflect`.** The guards make a future Go that renames it a silent return to
  today's behaviour rather than a panic, and the differential harness is what
  would notice: the `MarshalText`-that-fails cells go red the moment the field
  stops being set.
- **`docs/bench/compare-2026-08-22.json` is still untracked and still not the
  snapshot to publish**, for the reason entry 89 gives.
- **`withRegisteredInterfaceElems`' linear scan is 24% of this repository's own
  interface benchmark**, because the test binary makes 30 inline-kind
  registrations. Nothing is changed for it and no consumer looks like that. The
  measurement is above; the reason it is written down is that it is the
  baseline of every ratio measured on that path in this package's tests.
- **The interface marshaler gate is 42 instructions per interface value** and
  the three cheaper predicates entry 90 §1 measured are all wrong or slower. A
  27-entry per-kind memo on `encodeState` was built and measured by the
  sign-off and is worse.

### WHAT THE FINAL COMMIT MUST CONTAIN, IN ORDER

Not made here. Anchored on quoted text. This is entry 90's list with step 5
corrected — **it is where all nine repoints land** — and step 6 narrowed to
the one that is genuinely its own.

0. **Re-benchmark. Do not publish 08-22.** `make bench-suite` on a quiet
   machine, load average under 1, and that is the snapshot every step below
   works from. Publishing 08-22 is strictly more editing than re-running.
1. `git add docs/bench/compare-<date>.json`. **It is untracked until this
   step**; every footnote and table pin would otherwise point at a file not in
   the repository.
2. `make bench-check` against `testdata/bench/*.txt` BEFORE rendering anything.
3. Re-render all ten figures:
   `cd tools && go run ./benchchart -in ../docs/bench/compare-<date>.json -out ../docs/figures`.
   `parentCorpusTags` is idempotent and handles both stream-benchmark name
   forms, so nothing here moves with step 5.
4. Repoint README.md's Performance link to that snapshot — three occurrences.
5. Re-derive the table cells, **AND REPOINT THE EIGHT STREAM PINS IN
   `readmeTables` IN THE SAME EDIT.** `bench/stream_test.go` emits
   `BenchmarkStreamDecode/decode/<lib>` and `BenchmarkStreamEncode/encode/<lib>`;
   the `"`Decoder`"` and `"`Encoder`"` rows still name
   `BenchmarkStreamDecode/ours` and `BenchmarkStreamEncode/ours`.
   `TestEveryREADMETableNumberIsInTheCitedSnapshot` reports each as
   *"pinned to ... and the snapshot has no such row; the pin is dead"* and then
   reports *"188 compared and 196 are pinned"*, which is 10 messages, not 8 —
   the coverage line and the multiplier line are the last two.
6. **Edit `docs_counts_test.go` in the same commit.** Two lists move:
   `readmeProseNumbers`, which
   `TestEveryNumberInTheREADMEsProseIsAccountedFor` names by anchor, and
   `readmeProseClaims`, whose three inverting claims the gate reports as
   *"matches README.md 0 times"* rather than as a wrong number.
   **The `4.07` in *"50,000 newline-delimited records, 4.07 MB:"* is the NINTH
   pin on a renamed benchmark and the only one in this list** — it derives
   `mbps x nsMin` of `BenchmarkStreamDecode/ours` and names it TWICE, so nine
   pins are ten occurrences. It is red against the new snapshot until step 5's
   eight and this one are all repointed.
7. Re-read the **bold markers**. `TestEveryBoldREADMECellIsItsRowsBest` names
   the ones that invert; it does not fix them.
8. Re-derive the **prose under the tables**, including the two claims that are
   statements about who won a row.
9. Delete or reword README.md's *"The snapshot records Go 1.26.2, while the
   root module now requires Go 1.26.5"* and the *"the 2026-08-08 snapshot"*
   written out under the field-get table. Both are read by a gate.
10. Replace the **five figure-block sentences** with the replacements entry 88
    §9 quotes; `TestTheFigureBlockDescribesTheFiguresThatAreThere` is red both
    ways until the prose and the files agree.
11. Update *"the second re-derives 196 cells and 23 multipliers"* if either
    count moved.
12. Move `docs/wrong.md`'s **preamble anchors** again if step 9 or step 10
    changes README.md's line count.
    `TestTheWrongMdPreambleFindsTheFigureBlock` names each stale one.
13. Update `docs/roadmap.md`'s derived-counts block.

## 2026-09-14: blocked kernel workers are not an I/O attribution

The first monitored scratch-layout comparison was canceled with no accepted
groups. Fourteen benchmark processes produced valid output, but every sample
was marked contaminated solely because an `events_unbound` kernel worker was
in state D. The first sample's measured external CPU peak was 0.274 core;
system I/O pressure averages were zero. No timing result from this session
supports a performance claim.

Linux defines D as an uninterruptible wait, not evidence that a particular
process is performing disk I/O ([kernel /proc documentation](https://docs.kernel.org/filesystems/proc.html)).
The process-state rule conflated those observations. Kernel task observations
must remain available, while an I/O-contamination decision needs stall evidence
and explicit attribution limits. The interrupted session is preserved at
`.bench/sessions/scratch-focus-20260914` in the release checkout. A corrected
monitor requires fresh measurements; none of these samples are rehabilitated.

## 2026-09-14: the default huge-test cap is not a peak-memory measurement

`TestBracketStackOverflow` exceeded the 24 GiB virtual-memory cap with
GOMAXPROCS=32. The runtime reported 20,546,715,648 bytes in use while requesting
another 3,502,243,840-byte block in `enumerateTopContainers`. That allocation
failure does not measure peak resident memory or establish a parser defect.

The identical test binary passed all three whole-document boundary checks with
`ulimit -v 67108864` and `GOMEMLIMIT=48GiB`, within this host's available memory.
The reference commands now explain the explicit override. Defaults remain a
conservative process cap, not a claim that every input shape fits it. Logs are
preserved under `.bench/gates/huge-boundary*`; the intervening missing-`time`
launcher error ran no tests. Parser code was unchanged between these runs.

## 2026-09-14: a short exit interval is not a full CPU sample

The encoder comparison at `.bench/sessions/encoder-final-20260914T2328`
accepted no groups. The monitor took a final CPU reading immediately after
each child exited, even when its preceding reading was only a few milliseconds
old. Those intervals did not match the configured 250 ms observation window.

In group 0, attempt 1, job 10, the final interval was 34.452643 ms. Four
10 ms CPU ticks across Chromium, a network kernel thread, and the desktop shell
became 1.161 cores when divided by that short interval. The whole-process
external CPU estimate was 0.241 core. Tick granularity and short bursts made
this peak unsuitable for the intended full-window check. A synthetic test
retains this exact shape: 40 ms of CPU over a complete 250 ms window is
0.16 core. This does not establish that the original host was otherwise idle.

Other exclusions had independent evidence. Attempt 2, job 12 recorded two
`omarchy-agent-u` processes consuming about two cores through consecutive
observations. Attempt 3, job 2 observed a blocked Chromium thread and an I/O
pressure increase. Correcting the exit interval does not clear those findings.
All samples from this interrupted session remain excluded. Fresh measurements
must use a monitor that preserves the child's actual exit time, checks for
surviving children immediately, and completes its CPU observation window
without adding that extension to the benchmark's operation timer.

## 2026-09-15: the per-process quiet-start gate stopped an idle-host comparison

The corrected monitor's encoder session at
`.bench/sessions/encoder-restart-20260915T0002` completed 42 benchmark
processes and accepted one of seven comparison groups. The first attempt of
the ordinary-encoder control was discarded for a measured external CPU peak;
its second attempt supplied eight clean samples per source version. The
minimum times were 51,701 ns before the float-error correction and 51,861 ns
for the candidate, a 0.31% difference within the 8.3% timing floor.

The next group stopped progressing between its tenth and eleventh samples.
Its 20-minute quiet-start wait expired with load 1.11. A host observation
during that wait showed 99.3% CPU idle and one blocked kernel worker. This
illustrates the distinction between CPU use and Linux load; it does not
identify the kernel worker's underlying cause. No heavy application was
identified for termination. The remaining session was canceled after the
bounded wait failed, and the paused services were restored.

The controller currently applies load below 1 before every individual
process. The user was asked whether a complete comparison should instead
be the quiet-start unit, with background monitoring throughout. That
clarification remains pending; this session's policy and evidence are
unchanged. The accepted control is not a certification of the unfinished
encoder, parser, peer-comparison, or release work. The validated partial
report is `.bench/reports/encoder-restart-final.json`.
