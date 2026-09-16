# Verification

The [Makefile](../Makefile) defines the executable gates. This page describes
their coverage and limits; a candidate's saved run output establishes which
gates passed. Benchmark preparation, execution, and artifacts are documented
in [Reproducible benchmarks](benchmarking.md). Earlier verification records
are preserved in the [dated archive](archive/verification-history-2026-09-14.md).

## Functional gates

Run `make verify` and `git diff --check` before committing code or documentation.
`make verify` includes all of the following targets:

| Target | Coverage |
|---|---|
| `fmt-check` | Requires `gofmt -l .` to report no files |
| `vet` | Vets the root module |
| `vet-vs` | Vets and checks formatting in the separate `bench/` module |
| `vet-v2` | Vets `bench/` with `GOEXPERIMENT=jsonv2`, including experiment-tagged source |
| `test` | Root tests, generated-encoder checks, and vendored standard-library conformance tests |
| `test-nested` | Tests both separate modules, `bench/` and `tools/` |
| `test-race` | Root tests under the race detector |
| `test-tiers` | Root tests with each `GOSIMD` request: `scalar`, `sse2`, `avx2`, `avx512` |
| `test-purego` | Root tests built with `-tags purego` |

The test targets use `-count=1`. `TEST_TIMEOUT` and `NESTED_TIMEOUT` default
to `600s`; `RACE_TIMEOUT` defaults to `1200s`. These are Go test timeouts,
not wall-clock limits on compilation or the complete Make invocation. Apply
an outer timeout when automating the gates. A requested SIMD tier alone does
not establish which instructions the host executed; retain the selected tier
with platform evidence.

Root `go test ./...` does not traverse the nested modules. `test-nested`
runs their ordinary tests; `test-race` covers the root module only. For a
change to a nested concurrent component, run its focused race tests as well.
`cd tools && go vet ./...` is the full tools-module vet command.

## What the tests establish

| Area | Sources and checks |
|---|---|
| Public compatibility | [internal/stdlibtest](../internal/stdlibtest/) and [differential_test.go](../differential_test.go): supported Go kinds, positions, tags, marshaler hooks, output bytes, and errors against `encoding/json` |
| Encoder registration | [register_test.go](../register_test.go), [register_release_audit_test.go](../register_release_audit_test.go): dispatch positions, registration boundaries, nil values, startup synchronization, and whole-value encoders |
| Generated encoders | [internal/gentest](../internal/gentest/): output against the ordinary encoder, option behavior, declined shapes, and committed output against fresh generation |
| Streaming and parallel paths | Stream, token, line-reader, and parallel-operation differential tests; see the [streaming LLD](lld/streaming-and-parallelism.md) for contracts and test links |
| README and reference evidence | [readme_test.go](../readme_test.go) and [docs_counts_test.go](../docs_counts_test.go): exported names, derived counts, snapshot-backed numbers, table coverage, winners, prose disclosures, figure provenance, and fuzz-list completeness |
| Benchmark implementation | [tools/benchchart/harness_test.go](../tools/benchchart/harness_test.go): benchmark declarations, child names, corpus definitions and mutations, byte divisors, imports, and entry points against explicit source pins |
| Figure generation | [tools/benchchart/map_test.go](../tools/benchchart/map_test.go) and [render_test.go](../tools/benchchart/render_test.go): row classification, plotted values and labels, disclosure, and output preservation on rendering or replacement failure |
| Session orchestration | [tools/benchsession](../tools/benchsession/): synthetic process and result fixtures exercise validation, contamination handling, bounded retries, cancellation, evidence retention, and locking |

Source and snapshot checks establish agreement with their inspected inputs.
They do not measure a new candidate or prove semantic equivalence beyond their
oracles and cases. When a fixture or benchmark changes, update its independent
expected evidence and retain coverage of missing or malformed results.

## Fuzzing

`make fuzz` runs each target in `FUZZ_LIST`. Its defaults are:

| Variable | Default | Meaning |
|---|---|---|
| `FUZZTIME` | `60s` | Fuzzing budget per target |
| `FUZZ_TIMEOUT` | `150s` | Go test timeout per target |
| `FUZZ_PROCESS_TIMEOUT` | `180s` | Outer process timeout, followed by a 20-second kill grace period |
| `FUZZ_PARALLEL` | `2` | Go fuzz worker parallelism |
| `FUZZ_LOG_DIR` | `.bench/fuzz/<UTC timestamp>` | Full stdout and stderr, one `<target>.log` per target |

The target continues through the list after a failure and exits nonzero if
any invocation fails. Logs survive failures. `TestEveryFuzzTargetIsInTheFuzzList`
checks that the default list and declared root fuzz targets agree.

| Targets | Oracle |
|---|---|
| `FuzzAgainstStdlib`, `FuzzUnmarshalAgainstStdlib`, `FuzzMarshalAgainstStdlib`, `FuzzTextOpsAgainstStdlib`, `FuzzDecoderAgainstStdlib`, `FuzzTokenAgainstStdlib` | The corresponding `encoding/json` operations |
| `FuzzWindowElements`, `FuzzWindowObject` | Streamed container traversal against `encoding/json` |
| `FuzzRenderMatchesStdlib` | Float rendering against `encoding/json` |
| `FuzzValidUTF8Gate` | `unicode/utf8.Valid` |
| `FuzzParseFloatFast` | Number grammar and extents against the package reader; numeric conversion against `strconv` |
| `FuzzAppendIntMatchesStrconv`, `FuzzSchubfachAgainstStrconv` | Integer and floating-point output against `strconv` |
| `FuzzSetPath` | Output validity and applicable path round trips through the package reader |

Increase both timeout bounds when extending a target's fuzzing budget, for
example:

```sh
make fuzz FUZZ_LIST=FuzzSetPath FUZZTIME=10m FUZZ_TIMEOUT=12m FUZZ_PROCESS_TIMEOUT=13m
```

A finite fuzz run supplies coverage and counterexamples; it does not prove
correctness for all inputs.

## Platform and large-input lanes

`make test-cross` runs root tests with `-short -count=1 -vet=off -timeout 1200s`
in Docker/QEMU containers for `linux/arm64`, `linux/s390x`, and
`linux/ppc64le`. It uses `CGO_ENABLED=0`. Execution coverage is limited to
those targets and the tests that remain enabled under `-short`. This manual
lane is outside `make verify`.

The [CI workflow](../.github/workflows/ci.yml) runs root tests, root and tools
vet, formatting, a root-package purego test, and no-cgo build/test checks.
It also builds and tests the root module for `linux/386`, running natively
on its amd64 host. CI does not execute the full local release gate set:
benchmark sessions, fuzzing, the forced-tier loop, root race tests, nested
module tests, and the QEMU lane remain separate checks.

`make test-huge` is an explicit large-input lane, outside `make verify` and
`make bench-repeat`. It runs the whole-document boundary tests in
[huge_test.go](../huge_test.go), then the streaming tests in
[bench/huge_test.go](../bench/huge_test.go). The default generated stream size
is `HUGE_BYTES=1000000000`; `HUGE_BYTES=10000000000` selects the 10 GB case.

The whole-document lane can exceed the default 24 GiB virtual-memory cap
with many top-level containers.
Each invocation applies
`HUGE_MEM_KB=25165824` as its virtual-address-space limit, the soft Go memory
limit `HUGE_MEMLIMIT=18GiB`, an outer limit of `HUGE_WALL=3600` seconds, and
`HUGE_GO_TIMEOUT=3300s`. Choose limits appropriate to the host before running
it. For the 32-logical-CPU release host, the boundary tests passed with
`HUGE_MEM_KB=67108864 HUGE_MEMLIMIT=48GiB`; the default address-space cap
stopped the first test. These limits are not measured peak memory.
The stream reader generates repeated input in memory; its results do
not establish disk, network, or S3 throughput. Sampled Go heap measurements
also do not establish total process memory.

## Performance evidence

The repository's measured code-layout noise floor is **8.3%**, documented in
[the baseline methodology](../testdata/bench/README.md) and
[the experiment record](wrong.md). A smaller timing difference alone does
not establish an improvement or regression. Inspect the tested binary's
disassembly and use `perf stat -e instructions:u,cycles:u` when assessing
small differences. Instruction counts describe executed work; equal counts
do not establish equal timing or explain a timing difference by themselves.

Prepare builds, generated files, input references, and functional checks
before measuring. Identify the source including local changes, binaries,
compiler, dependencies, input bytes, processor count, selected tier,
affinity, and governor. Interleave compared builds in one session using the
same operation semantics, inputs, sample counts, and timing budgets.
Preserve the execution order and every raw sample; report both the minimum
and the distribution.

Start each complete comparison attempt with one-minute load below 1. Run its
individual samples without further load waits. Throughout the comparison,
including the gaps between samples, record total load and attribute unrelated
CPU and I/O activity separately from the benchmark process group.
A multicore benchmark can raise total load
above 1. Unrelated builds, tests, or jobs invalidate the affected comparison;
discard compared groups together and retain the reason. The session plan
records the monitoring thresholds and bounded contamination retries. Failed,
timed-out, malformed, or incomplete processes are not retried as noise.

| Command | Role |
|---|---|
| `make bench-repeat` | Root, generated encoders, Go comparison, matched Go/C++, and experimental jsonv2 timing suites |
| `make bench-cpp-suite` | Matched Go/C++ operations with checked inputs, result fingerprints, and raw samples |
| `make bench-session BENCH_SESSION_PLAN=...` | Execute an explicit prepared plan; `BENCH_SESSION_ARGS=-dry-run` inspects it without measurement |
| `make bench-run` | Save stored-gate benchmark output; `BENCH_COUNT` defaults to 8 |
| `make bench-check` | Run the stored gate and compare with its architecture-specific baseline |
| `make bench-agree` | Compare two stored-gate runs in both directions with an explicit 5% threshold |
| `make bench-update` | Replace the stored baseline; requires a documented expected-change reason |
| `make bench-charts` | Render figures from the selected snapshot |

The preparation-only targets, complete commands, operation boundaries,
monitoring limits, and artifact formats are in
[Reproducible benchmarks](benchmarking.md). The `bench-suite` snapshot helper
uses discovery and can skip slow rows; it does not establish the completeness
required by the prepared session workflow.

The stored gate uses minima and fails when a baseline row is missing.
[tools/benchcheck](../tools/benchcheck/main.go) defaults to an 8% regression
threshold, with 18% for `BenchmarkGateStream/Encode`, 15% for
`BenchmarkGateStream/Decode`, and 12% for `BenchmarkGateUnmarshal`. An explicit
`-threshold` overrides these exceptions. These are gate tolerances, distinct
from the observed code-layout noise floor.

`make bench-check` uses the checker's default `-maxload 4`; it does not provide
the session controller's monitoring. Apply the below-1 startup policy to the
measurement and invoke the checker with `-maxload 1` for release evidence.
That checker examines load when it runs, so it cannot reconstruct the
conditions under which an earlier output file was measured. Refusal while
benchmark-generated load decays does not invalidate saved measurements; wait
for the checker to be eligible without repeating the completed comparison. Recorded
baselines live under [testdata/bench](../testdata/bench/); a missing
architecture baseline is an error. A baseline change needs an explained
expected change, equal sample counts, and a second quiet comparison. An
unexplained regression is not resolved by recording a new baseline.

## Release checks

A release requires saved evidence for `make verify`, `make test-cross`,
`make fuzz`, the stored benchmark gate under the measurement policy above,
and the complete `make bench-repeat` workload. Run the large-input lane when
making or revising its size and memory claims. Check documentation against
its cited artifacts and run `git diff --check` on the final candidate.

Keep source and binary identities fixed throughout the measured session.
Any subsequent implementation change requires the affected validation and
measurement to be repeated. Preserve failed and discarded runs alongside
accepted evidence. A prepared plan, a subset of rows, or CI alone does not
establish release readiness; unresolved failures prevent acceptance.

Run gates directly, or enable `pipefail` before using a pipeline. Preserve
their exit status and complete output. Release status and tag facts belong
in the [README](../README.md); this reference does not certify a particular
candidate or authorize publication.
