# The C++ simdjson baseline

What the original does on this machine, same corpus bytes, single thread,
minimum of eight. simdjson 4.6.4 amalgamation, clang -O3 -march=native;
`make bench-cpp` reproduces it (the amalgamation is fetched on demand, not
committed). Our numbers are the same session's `BenchmarkCorpus` minima.

| MB/s, single thread | C++ parse (validated tape) | ours `Parse` (validated) | ours `Scan` (index only) |
|---|---|---|---|
| twitter | 6,997 | 3,189 | 12,537 |
| citm | 6,856 | 3,150 | 8,902 |
| canada | 1,602 | **1,982** | 6,808 |

Reading it honestly:

- **C++ leads validated parsing 2.2× on the string-heavy corpora.** Its tape
  build fuses structure, UTF-8 and value validation into one branch-free
  pass; our `Parse` is the index plus a grammar descent. That is the
  architectural bill for a navigable `Doc` with encoding/json's exact error
  surface, in Go, with no cgo.
- **canada is ours, against the original.** 1,980 vs 1,602: the SWAR digit
  runs in the number validator outrun their float parse on the corpus that
  is nothing but floats.
- `Scan` is a different contract (no validation) and is not comparable to
  their parse; the row is there because its consumers exist.
- Their `ondemand` two-field read measures 14,048 MB/s on twitter — the
  never-materialize design at its best; our `GetPath` class serves the same
  use.
- **Past 8 MB it inverts on numbers and does not invert on strings.** C++
  simdjson does not parallelize a single document (one worker thread pipelines
  stage 1 of the *next* batch; ceiling 2× and only for many-document streams).
  This library shards one. Measured 2026-08-23, same machine, same bytes, both
  engines interleaved in one session at load average 1.2–1.7, minimum of the
  runs, our `Parse` against their `dom::parser::parse`:

  | 64 MB document | C++ | ours | |
  |---|---|---|---|
  | numbers-heavy (`canada` ×30) | 1,552 | **14,670** | ours **9.45×** |
  | string-heavy (`twitter.statuses` repeated) | 6,110 | 3,414 | C++ 1.79× |

  Sharding **amplifies the per-corpus gap; it does not reverse it.** canada was
  already ours at 2 MB and 32 cores turn 1.24× into 9.45×; twitter was theirs
  by 2.2× and 32 cores get us to 1.79× behind, not ahead. On the string-heavy
  shape the gap converges rather than closing: 2.50× at 8 MB, 1.85× at 64 MB,
  1.81× at 512 MB, both curves flat by then (ours ~3.4 GB/s, theirs ~6.2).

  C++ is number-bound, not size-bound — 1,555 MB/s on a 2.15 MB canada and
  1,552 MB/s on a 64 MB one. Our `Scan` at 64 MB is 40.2 GB/s, above the
  31 GB/s the README quotes, but it is the index-only contract and is not
  comparable to their parse.

  What this replaces: the sentence here said the comparison inverts past 8 MB,
  unconditionally, citing `Parse` 11.5 GB/s. **Nobody had run the C++ baseline
  above 2.84 MB** — `make bench-cpp` hardcodes twelve corpora, the largest
  `marine_ik` — so the inversion was an inference from their threading model,
  not a measurement. It is right for numbers and wrong for strings.

The gap statement for the README stays what it is: fastest **Go** JSON
library; the original C++ remains faster at single-threaded validated
parsing of string-heavy documents, and this table is the size of that gap.
