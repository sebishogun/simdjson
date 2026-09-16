# The C++ simdjson comparison

This comparison measures the original C++ simdjson and this Go library on
identical JSON bytes. The repository pins C++ simdjson **4.6.11**. The Go
workflow builds a small C++ executable for this comparison; consuming the Go
library still requires neither C++ nor cgo.

Run the complete comparison from the repository root:

```sh
make bench-cpp-suite
```

The default inventory has three operations on twelve vendored documents and
one targeted lookup on the Twitter document. Each case uses eight processes
per implementation, interleaved in one comparison. Go uses one processor by
default, and the C++ operation runs on one thread. The recorded executable,
compiler flags, library version, input checksums, process outcomes, individual
samples, and machine observations identify each result.

## Operations

| Operation | Work included in the timer | Interpretation |
|---|---|---|
| `parse` | Validate JSON and build a representation that supports navigation | C++ converts scalar values during parsing. Go retains offsets and converts values when accessed. |
| `walk` | Visit and count nodes in an already parsed document | This measures public navigation APIs. Go object iteration still decodes or copies keys; C++ performed that work during parsing. |
| `consume` | Parse, read every decoded key and scalar value, and calculate a common result fingerprint | This includes the work of accessing the complete document. The fingerprint checks that timed work contributes to the result. |
| `lookup` | Read integer `search_metadata.count` | Input is known valid and has unique, exact, unescaped target keys. This operation does not establish whole-document validation. |

The fingerprint is a simple aggregate of decoded bytes and values, not a
cryptographic hash or a proof of arbitrary JSON equivalence. Numeric values
use finite binary64, including its rounding of large integers; both signs
of zero normalize to positive zero. The standard Go JSON decoder provides
independent expected results during preparation. Both implementations check
their results outside the timed work.

Input loading, parser construction, preparation checks, and one explicit
warmup operation are outside the timer. Matched samples use the same fixed
operation count. The default repeats each in-memory document until at least
1 GiB has been processed per sample; it does not measure reading a 1 GiB file
from storage. C++ results have no Go allocation measurements.

## Larger inputs and parallel execution

```sh
# Repeat whole Canada documents into an array of at least 64 MiB.
make bench-cpp-suite CPP_PLAN_ARGS='-cpus 1 -cpp-repeat-corpus canada -cpp-repeat-bytes 67108864'

# Allow Go to use 32 processors on the same input shape.
make bench-cpp-suite CPP_PLAN_ARGS='-cpus 32 -cpp-repeat-corpus canada -cpp-repeat-bytes 67108864'
```

The repeated-input generator accepts `canada` or `twitter`. It retains whole
documents, so actual bytes round upward from the requested size. Repetition
count, actual size, and source and generated-file checksums are saved. The
`-cpus` setting permits Go parallelism; individual operations may still run
serially. The C++ operation remains single threaded. Compare these settings
as separate workloads with their processor counts stated.

Each complete comparison starts with one-minute load below 1. Background CPU
and I/O are monitored across all samples and the gaps between them. Only
accepted, complete comparisons contribute results. Report minima together
with the sample distribution; differences below the repository's 8.3% timing
floor require additional evidence. These workloads establish performance for
their operations and inputs, not a universal fastest JSON implementation.

See [Reproducible benchmarks](benchmarking.md) for preparation, custom inputs,
matching source versions, saved-result validation, and monitoring limits.
The [historical comparison record](archive/cpp-baseline-history-2026-09-15.md)
preserves earlier measurements and their stated conditions. The current
candidate's complete comparison remains an open release check.
