# Reproducible benchmarks

The benchmark workflow is implemented in Go under [tools/](../tools/).
Go's `testing.B` times Go operations; the [C++ peer](../bench/cpp/baseline.cpp)
times original C++ simdjson operations. The Go session controller schedules
processes, records machine conditions, and validates their output. It does not
enter either library's timed loop.

## Commands

Run these from the repository root. The module files pin the Go dependencies;
`CPP_VERSION` pins the downloaded C++ release. C++ compilation requires
`clang++` by default, plus `curl` and `sha256sum` for its source cache.
The library itself remains pure Go and does not require a C++ compiler.
Measured sessions require Linux for process and machine monitoring.

| Command | Work performed |
|---|---|
| `make bench-root` | Root benchmark inventory, including public operations and separately named component experiments |
| `make bench-generated` | Generated encoders compared with the ordinary encoder and standard library |
| `make bench-go` | Go library comparisons from the comparison-module inventory |
| `make bench-cpp-suite` | Go and C++ on matching inputs and operations; Go uses one processor by default |
| `make bench-jsonv2` | Experimental `encoding/json/v2` API and the standard-library compatibility surface built with that experiment |
| `make bench-repeat` | The five timing suites above, sequentially; stops between suites on failure |
| `make bench-report BENCH_REPORT_SESSION=.bench/sessions/RUN` | Validate a saved session and print result tables |
| `make test-huge HUGE_BYTES=10000000000` | Whole-document boundary checks and generated 10 GB streaming checks, with memory and time limits |

The root and comparison inventories are [root-manifest.txt](../testdata/bench/root-manifest.txt)
and [go-manifest.txt](../testdata/bench/go-manifest.txt). C++ cases are prepared
from independently checked corpus references. Experimental Go rows have a
separate [inventory](../testdata/bench/jsonv2-manifest.txt). Generated encoders
have their own [inventory](../testdata/bench/generated-manifest.txt).
Preparation discovers actual child names using a separate instrumented test
binary that skips every benchmark leaf before its work runs. It requires
exact agreement with the saved inventory. Added, missing, or renamed children
fail preparation; unsupported benchmark delegation also fails explicitly.
The discovery binary is never used for performance measurement.

`test-huge` is a correctness and streaming experiment, outside `bench-repeat`.
It generates bytes incrementally and does not measure SSD, network, or S3
throughput. Its reported heap is sampled Go-managed memory, not total process
memory. The whole-document boundary lane can exceed the default 24 GiB
address-space cap when parallel parsing builds metadata for many containers;
the streaming lane does not hold the entire input at once. On a host with
enough available memory, select larger limits explicitly:

```sh
make test-huge HUGE_BYTES=10000000000 HUGE_MEM_KB=67108864 HUGE_MEMLIMIT=48GiB
```

These are a 64 GiB virtual-memory cap and a 48 GiB soft Go memory limit,
not measured peak memory. The boundary tests passed with these limits on the
32-logical-CPU release host; the default cap stopped the first boundary test.

## Preparation and inspection

Each timing target first builds its executables and prepares a JSON plan.
The corresponding `bench-root-prepare`, `bench-generated-prepare`, `bench-go-prepare`,
`bench-cpp-prepare`, and `bench-jsonv2-prepare` targets perform only that
preparation. No performance results are produced during preparation.

```sh
make bench-cpp-prepare
.bench/bin/benchsession -plan .bench/plans/cpp.json -dry-run > .bench/cpp-dry-run.json
```

The dry run validates paths, hashes executables and inputs, and lists the
seeded execution order. It starts no benchmark processes. To execute that
prepared plan without rebuilding:

```sh
.bench/bin/benchsession -plan .bench/plans/cpp.json
```

All default preparation and measurement artifacts stay under ignored `.bench/`:

| Path | Contents |
|---|---|
| `.bench/bin/` | Go tools and compiled test executables |
| `.bench/cpp/` | Versioned C++ source, checksums, and executable |
| `.bench/corpus/` | Decompressed vendored C++ comparison inputs |
| `.bench/scale/` | Large Go comparison inputs regenerated from the vendored corpus |
| `.bench/inventory/` | Guarded name discovery, source overlays, and completeness checks |
| `.bench/references/` | Independent expected-result checks |
| `.bench/plans/` | Repeatable, versioned execution plans |
| `.bench/sessions/` | A new directory for each measured session |
| `.bench/fuzz/` | Full output from each fuzz target |

A session records source identifiers, executable and input hashes, build
information, effective environment, machine conditions, execution order,
individual samples, and process outcomes. `summary.json` gives completion
status; per-group and per-job files retain failures and discarded attempts.
`plan-original.json` preserves the exact input plan bytes; provenance records
their hash, original path, and the normalized plan in execution order.
Prepared plans pin executable and input hashes. Changing those bytes makes
the old plan fail validation. Relevant inputs are checked again around each
job, outside its timer. An existing session directory is never overwritten.
Reference preparation
and builds may replace their cached outputs; do not rebuild or edit inputs
while a measured session is running.

`bench-report` checks the session's saved evidence before summarizing accepted
samples. The default Markdown output goes to the terminal. Select JSON with
`BENCH_REPORT_ARGS='-format json'`, or write a new file outside the session
with `-out PATH`. Existing files cannot be overwritten. Incomplete sessions
fail; `-partial` prints diagnostic results but still returns a failing status.
Discarded and failed attempts remain visible and do not enter accepted minima.

## Samples and machine conditions

The default is eight independent processes per row and variant. A complete
comparison is one plan group containing all samples of every compared variant.
A compared group has equal sample counts for every variant. Groups and the jobs within
them are shuffled using the recorded seed. Ordinary Go cases use `250ms`
per sample; cold-start cases use exactly one operation in a fresh process
so a preceding sample cannot populate the type cache.

Each complete comparison attempt waits for one-minute load average below 1
before starting. Its individual samples run without further load waits.
Throughout the comparison, including the gaps between samples, the controller
distinguishes its process group from other work. Total load may exceed 1 when
the benchmark itself uses several cores. A repeated comparison starts with a
new quiet check.
The plan records the background-CPU threshold, sampling interval, quiet-wait
limit, and maximum attempts. The defaults are half a CPU core, 250 ms,
20 minutes, and three attempts respectively. The half-core threshold applies
to the whole comparison's mean external CPU; a single sampled window above it
is retained as disclosed evidence and does not by itself discard the attempt,
so desktop or orchestration bursts do not invalidate an otherwise quiet
comparison. The controller and the programs that launch it — the
orchestrating agent, its shell wrappers, and the terminal that renders it —
are excluded from external CPU accounting and recorded in the monitor
evidence: that is fixed overhead present identically in every variant.
Everything else, including editor language servers and build tools, remains
counted. Monitoring and input checks are outside the operation's timer, but
their host overhead is part of the test environment.

CPU observations use complete sampling intervals. When a process exits, the
controller records that time and immediately checks machine state and surviving
children, then completes the current observation interval. This can extend
monitoring by up to one interval plus observation overhead. Background CPU and
I/O during that extension can invalidate the comparison. Per-operation timing
still comes from the benchmark itself; the extension is never added to it.
The job records separate process-finish and monitoring-finish times, the exit
snapshot, and the duration after exit. Telemetry identifies each interval's
start and its final observation. Whole-span background CPU covers the complete
monitored interval, including this extension. The report validates these bounds
for sessions using the `full-interval-through-exit-v1` monitoring policy.

Blocked kernel tasks are recorded separately: an uninterruptible wait alone
does not identify disk activity. Unrelated blocked userspace tasks invalidate
the group. The controller also records Linux I/O pressure counters and their
interval changes. By default, an unexplained stall fraction above 5% invalidates
the group. Per-job monitoring attributes an interval to the benchmark when an
owned blocked task is seen at either endpoint or at process exit; the
comparison-level monitor attributes a window to the benchmark when any of its
observations contains an owned blocked task. Sampling cannot identify every
short I/O event, and attribution is not proof that all of a stall was the
benchmark's own. Missing pressure data is recorded as unavailable, never as
zero activity.
Available counter changes across only part of a completed interval are retained
as lower bounds, divided by the full interval duration. They can still identify
material contention; missing coverage cannot establish that the host was quiet.
CPU usage observed at process exit is likewise retained if that background
process disappears before the final observation.

Unrelated activity invalidates the entire compared group. Discarded samples
remain in the evidence. Only environmental contamination permits a repeated
group; a failed, timed-out, malformed, or incomplete process is not retried.
Other planned groups still run. Success requires every group to be accepted.
A per-user lock prevents two session controllers from measuring at once.
The controller never stops desktop applications or services. Cancellation
and timeouts signal only its own child process groups.

Report the minimum together with the sample distribution and the conditions
under which it was collected. The repository's measured code-layout noise
floor is 8.3%; a smaller timing difference alone cannot establish a speedup
or regression. Use disassembly and hardware counters for smaller effects.
Component experiments are bounds for their named component, not evidence
that a complete parser has reached a universal hardware limit.

For hardware counters, add `"perfEvents": ["instructions:u", "cycles:u"]`
to every job in a separate group. Go jobs must use a fixed operation count
such as `"benchtime": "1000000x"` and `"count": 1`; C++ jobs already have
fixed iteration counts. The optional top-level `perf` field selects the
executable; otherwise its absolute path is resolved from `PATH` and recorded.
The executable and version are retained in provenance. Unavailable counters
fail the job. Reports keep these instrumented runs separate from ordinary
timings and retain the raw CSV, scaled counts, and running percentages.
Counters cover the whole command, including descendants, setup, and warmup;
the fixed work must be large enough to dominate those costs.

## C++ operations

The default peer is C++ simdjson **4.6.11**. Inputs are loaded before timing,
checked against the standard Go JSON decoder, and checked again by each peer.
Both peers use one explicit warmup operation and identical fixed iteration
counts. By default a sample processes at least 1 GiB by repeating the same
document; this is an in-memory repetition, not a 1 GiB file scan.

| Operation | Timed work and interpretation |
|---|---|
| `parse` | Build a validated, queryable representation. C++ decodes scalars eagerly; Go retains offsets and converts scalars on access. |
| `walk` | Count nodes through the public API of a pre-parsed document. Go object iteration still decodes or copies keys; C++ paid that cost during parsing. |
| `consume` | Parse, then visit every decoded key and scalar and calculate the same result fingerprint. |
| `lookup` | Read integer `search_metadata.count` from a known-valid input with unique, exact, unescaped target keys. This does not claim full-document validation. |

The result fingerprint consumes every string byte and numeric value. It is
a cheap work check, not a cryptographic hash or proof of complete semantic
equivalence. Numbers use finite binary64 values, including rounding integers
outside binary64's exact range; both signs of zero normalize to positive zero.
C++ rows have no Go allocation measurements. Matching operations are compared
individually; these cases do not establish a fastest library for every workload.

## Select a case or compare source versions

```sh
# Gate rows only; retains the same measurement and completeness rules.
make bench-root BENCH_PLAN_ARGS='-filter ^BenchmarkGate'

# C++ comparison with Go allowed to use 32 processors.
make bench-cpp-suite CPP_PLAN_ARGS='-cpus 32'

# Matching large input: repeat complete Canada documents into a JSON array.
make bench-cpp-suite CPP_PLAN_ARGS='-cpus 1 -cpp-repeat-corpus canada -cpp-repeat-bytes 67108864'

# Reuse a prepared candidate binary and a separately built, matched baseline.
.bench/bin/benchplan -root . -suite root \
  -baseline-bin /path/to/baseline/root.test \
  -baseline-cwd /path/to/baseline \
  -baseline-id SOURCE_COMMIT_AND_DIRTY_ID
.bench/bin/benchsession -plan .bench/plans/root.json
```

Build both source versions with the same Go toolchain, benchmark source,
dependency versions, build flags, and corpus bytes. The baseline identifier
must identify the source that produced that binary, including local changes.
The session separately hashes the actual executables. Do not compare new
measurements with a different session and attribute the difference to source
changes.

The repeated-corpus option accepts `canada` or `twitter`. It writes whole
documents, so the actual file size rounds upward from the requested byte count.
Source and generated-file hashes, repetition count, and exact size are retained
in the plan and an input provenance file. Rounding past the whole-document
parser's size limit is rejected. The generator streams its writes and retains
only one source document in memory.

For a shared external C++ input, pass `-cpp-file /path/to/input.json` and
`-cpp-name NAME` in `CPP_PLAN_ARGS`. Preparation checks that input and makes
the matching Go/C++ cases. `-cpp-bytes` controls work per sample;
`-timeout` controls the hard per-process limit. Slow cases remain explicit
failures if that limit expires. `BENCH_SAMPLES` changes sample count;
`-seed` changes execution order. Full flag descriptions are available from
`.bench/bin/benchplan -h` and `.bench/bin/benchsession -h`.

Release acceptance also requires the functional and stored-baseline checks
listed in [verification](verification.md). Preparing a plan or completing a
subset does not certify a release.
