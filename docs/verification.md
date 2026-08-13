# Verification

The exact gates, their commands, and the known blockers. This document exists
because a gate that "passes" for the wrong reason is worse than no gate: the
repository has been burned by piped exits, contaminated baselines, and a noise
floor nobody believed until it was measured ([testdata/bench/README.md](../testdata/bench/README.md);
docs/wrong.md). Read CLAUDE.md for the discipline, this file for the commands.

## The suites

| gate | command | what it covers |
|---|---|---|
| unit + conformance | `go test ./...` | package, `internal/gentest` (structgen differential + drift check), `internal/stdlibtest` (vendored stdlib decode/encode/stream/tag suites) |
| race | `go test -race ./...` | the package under the race detector |
| vet | `go vet ./...` | root module |
| purego | `go test -count=1 -tags purego ./...` | against simd's portable reference |
| tiers | `GOSIMD=scalar\|sse2\|avx2\|avx512 go test -count=1 ./...` | once per dispatch tier (`make test-tiers`) |
| fmt | `make fmt-check` | `gofmt -l .` empty |
| no-cgo promise | `CGO_ENABLED=0 go build ./... && CGO_ENABLED=0 go test -count=1 .` | CI does this (ci.yml); the package must build and test without cgo |
| fuzz | `make fuzz` (`FUZZ_LIST`, Makefile:112-114) | the ten fuzz targets below (eight encoding/json-differential, two narrower gates) |
| cross | `make test-cross` | linux/arm64, s390x, ppc64le under docker+qemu, `-short` only — manual lane, not in `make verify` or CI (Makefile:38-44) |
| README gate | `go test -run TestREADMENamesExist` | every API name in the README resolves to something exported (readme_test.go) |

`make verify` chains `fmt-check vet vet-vs test test-race test-tiers
test-purego` (Makefile:17).

### The known blocker: `make verify` does not pass in this docs session

`make verify` fails at `vet-vs`:

```
cd bench && go vet ./...
go: module .. requires go >= 1.26.5 (running go 1.26.2)
make: *** [Makefile:169: vet-vs] Error 1
```

Cause, exactly: commit `4de840f` raised the root module's `go` directive to
1.26.5; `bench/go.mod` still declares `go 1.25.0` and replaces
`github.com/sebishogun/simdjson` with `..`, so the bench module inherits the
root's requirement. The `go` toolchain effective inside `bench/` stays 1.26.2
(bench's own directive needs no auto-switch), which is below the required
1.26.5. `cd bench && go test ./...` fails identically. The fix is an edit to
`bench/go.mod` (bump its `go` directive), which is a forbidden dependency
edit for the docs session that recorded this — the blocker is documented, not
fixed, here. It does not affect the root module's own gates, and CI never ran
the bench module (ci.yml runs `go vet ./...` and `cd tools && go vet ./...`
only).

## Fuzz targets

`FUZZ_LIST` (Makefile:112-114) has ten targets: `FuzzAgainstStdlib`,
`FuzzUnmarshalAgainstStdlib`, `FuzzMarshalAgainstStdlib`,
`FuzzTextOpsAgainstStdlib`, `FuzzDecoderAgainstStdlib`, `FuzzTokenAgainstStdlib`,
`FuzzWindowElements`, `FuzzWindowObject`, `FuzzValidUTF8Gate`,
`FuzzParseFloatFast`. Eight are differential against `encoding/json`
semantics: the six `*AgainstStdlib` fuzzers plus `FuzzWindowElements` and
`FuzzWindowObject`, which walk streamed arrays and objects (Token-then-Decode)
against the standard library (wrong.md, "Two green fuzzers either side of a
broken interaction"). The other two are gates with narrower oracles:
`FuzzValidUTF8Gate` checks the UTF-8 gate against `unicode/utf8.Valid`
(utf8gate_test.go:86-90), and `FuzzParseFloatFast` checks the fast float path
against the package's own `number()` grammar walk (strconv only for the
integer subset's value — float_fast_test.go:143-160). The encoding/json
targets "compare against encoding/json and demand the same bytes and the same
error-or-not, which is the only standard worth holding a JSON library to"
(Makefile:101-103).
The `make fuzz` target captures output rather than piping to tail, because a
piped exit laundered red runs green (Makefile:107-109) — run gates bare or
`set -o pipefail` (CLAUDE.md).

## Performance measurement discipline

- **The noise floor is 8.3 %** — code-layout noise from dead code moving
  symbols, measured four ways (wrong.md, "How much of a benchmark is the
  linker"; [testdata/bench/README.md](../testdata/bench/README.md):81-108).
  A wall-clock delta inside it is not evidence in either direction.
- **Below the floor, use counters**: `perf stat -e instructions:u,cycles:u`,
  which are layout-independent. If two builds retire the same instructions,
  no change caused the time difference (wrong.md entry 13; CLAUDE.md).
- **A/B builds must be interleaved** in one session, compared on the minimum,
  never across sessions; the machine must be quiet (load average < 1) for the
  whole run, including while nothing else runs — a control measured before
  interference certifies nothing after it (wrong.md entries 21, 23).
- **A benchmark's estimator is the minimum** of its samples, because layout
  noise is one-sided (Makefile:60-63; [testdata/bench/README.md](../testdata/bench/README.md):54-59).
- **Disassemble first**: `go test -c -o /tmp/x.test .` then
  `go tool objdump -s 'pkg\.fn' /tmp/x.test` — register pressure, bounds
  checks, inlining and branch layout are visible only there (CLAUDE.md).
- **Never pipe a gate through `tail`** (or anything else) without `pipefail`.
- **`benchcheck` refuses to record above a one-minute load average of 4** —
  a floor, not a standard ([testdata/bench/README.md](../testdata/bench/README.md):40-43).

## The bench gate

`testdata/bench/` holds the corpora and the per-arch baseline (`amd64.txt` is
the only one recorded; a missing one fails loudly rather than passing
vacuously — [testdata/bench/README.md](../testdata/bench/README.md):114-119).

| target | command | purpose |
|---|---|---|
| `bench-run` | `go test -run '^$' -bench 'BenchmarkGate' -count 8 -shuffle=on .` | raw output for the gate (default 8 samples) |
| `bench-check` | `bench-run` + `tools/benchcheck` | fail on anything slower than the baseline |
| `bench-agree` | two independent runs, must agree both directions | the control when a change touches every benchmark; `-threshold` tighter than the wideThreshold table wins (wrong.md entry 23) |
| `bench-update` | re-record the baseline | "Say why in the commit message. A baseline that gets updated without an explanation is a gate that has been switched off" ([testdata/bench/README.md](../testdata/bench/README.md):34-38) |
| `bench-suite` | one process per benchmark, shuffled, minima of 8 | the comparison harness snapshot (`docs/bench/compare-<date>.json`) |
| `bench-charts` | render the SVGs | figures are derived data; only meaningful with the snapshot |
| `bench-all` | suite + charts | full measurement plus render |
| `bench-v2` | `GOEXPERIMENT=jsonv2` in `bench/` | the jsonv2 engine's stdlib rows (Go 1.27's default) |
| `bench-cpp` | C++ simdjson 4.6.4 amalgamation | the C++ baseline table (fetches on demand, not committed) |
| `vet-vs` | `cd bench && go vet ./...` + gofmt | the comparison module's vet — **currently blocked**, see above |

The gate's per-benchmark thresholds: 8 % generally; `GateStream/Encode` 18 %,
`GateStream/Decode` 15 %, `GateUnmarshal` 12 % — the reflect-and-allocate
rows, each exemption about twice its measured spread, table `wideThreshold`
in `tools/benchcheck` ([testdata/bench/README.md](../testdata/bench/README.md):61-75). If one of them
allocates less, re-measure and tighten it — "a stale exemption is a hole in
the gate".

## The nested modules

- `tools/` (separate module): `cd tools && go vet ./...` and
  `cd tools && go test ./...` — CI runs the vet (ci.yml).
- `bench/` (separate module): `cd bench && go test ./...` and
  `cd bench && go vet ./...` — **both blocked** by the go-directive mismatch
  above; `vet-vs` also gofmt-checks the module.

## Support and release matrix

- Builds for amd64, arm64, riscv64, s390x, ppc64le and loong64, no cgo;
  performance numbers are amd64-only claims (README Status).
- Cross-arch correctness: `make test-cross` (qemu, `-short`, `-vet=off`).
- Big-endian is exercised deliberately: s390x reads masks with
  `binary.LittleEndian` and is "the kind of correct that stops being true
  after a refactor" (Makefile:1-8).
- Release: maintainer runs `make bench-check` and `make test-cross` before a
  release (ci.yml:6-8); see the production design record
  ([plans/2026-08-13-simdjson-production-design.md](plans/2026-08-13-simdjson-production-design.md)).

## Docs checks

- README API names must exist (`TestREADMENamesExist`).
- Documentation links: relative links between markdown files must resolve —
  checked by hand in the docs session that edits them; there is no automated
  link gate, so a link fix is part of any docs change.
- Every exact API/release/limit claim in the docs must be source-backed; a
  claim that cannot be sourced does not go in.
