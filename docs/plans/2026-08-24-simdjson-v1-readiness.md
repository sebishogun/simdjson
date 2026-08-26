# simdjson v1 readiness: v0.8 stabilization and the v1 compatibility/release path

> **Status:** a wave-0 planning record, dated 2026-08-24. Nothing in this
> document is shipped. Current state is described only as it is recorded in
> this repository's own documents or in the family design record's 2026-08-24
> snapshot; everything recorded here is future work to be executed through this
> repository's executing-plans workflow, task by task, from the ledger below.
>
> **For Claude:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to
> implement this plan task-by-task. A task moves only by its ledger state
> transition; nothing in this file is a promise of a date or of a release.

**Goal:** preserve and organize the dirty v0.8 candidate in full, stabilize it
to a v0.8 release from the dirty-tree state as it stands, record exactly what
it changes against the previous release, hold the compatibility surface frozen
through a patch cycle, and take the workload-backed decisions that gate the
v1.0 path - with every step evidence-gated and recorded in this ledger.

**Architecture:** the dirty working tree is the current state, not a starting
point to be rebuilt. The ledger below (JSON-V1-01..08) records the work in
dependency order; every task is executable from the dirty-tree state as-is
(JSON-V1-02), so no task's precondition is "a clean checkout". Measurement
work (JSON-V1-03, JSON-V1-05) runs under the quiet-host protocol recorded in
Section 6 of the family design record and restated here; tagging v0.8
(JSON-V1-06) stops at the evidence checkpoint until the user separately
requests the operation.

**Tech Stack:** Go 1.26.5+ (README.md:872), the existing `make` gates
(docs/verification.md), the bench harness (`bench/`, `tools/benchrunner`,
`tools/benchchart`, `testdata/bench/`), `tools/benchcheck` with
`-maxload 1`. No cgo, no build tags required.

**Design docs:** the family design record
(`github.com/sebishogun/simd/docs/plans/2026-08-24-simd-family-production-readiness-design.md`,
Sections 5-9) and the wave-0 implementation plan
(`github.com/sebishogun/simd/docs/plans/2026-08-24-simd-family-documentation-implementation.md`,
Task 7).
The historical plan `docs/plans/2026-08-13-simdjson-production.md` is a
completed record and stays untouched.

---

## 1. Current state: the R2 snapshot

- **Maturity: R2.** v0.7.0 is released; the v0.8 candidate is the large dirty
  stabilization tree (family design record, Section 5.1 snapshot, 2026-08-24;
  wave-0 plan Task 7). The README Status section (README.md:871-872) still
  names older tags and the API remains pre-1.0; release identity
  reconciliation belongs to the JSON-V1-06 task, not to this record.
- **The dirty tree is the source state.** The pre-plan wave-0 snapshot has
  34 modified and 10 untracked candidate paths (Section 3), preserved in
  full. This readiness plan is an eleventh live untracked path created by
  wave 0 and is accounted for separately. Nothing is reverted, rebuilt, or
  restaged from a clean checkout.

## 2. Product boundary and the compatibility oracle

**Boundary:** an `encoding/json`-compatible SIMD JSON library: decode,
encode, streaming, token, path, and edit operations over a two-stage index,
with the drop-in bar held byte- and error-identical to `encoding/json`
(AGENTS.md:280-281; docs/verification.md:13).

**Oracle scope.** `encoding/json` is the oracle **only within that drop-in
promise**: the vendored stdlib decode/encode/stream/tag suites
(`internal/stdlibtest`), the nine `encoding/json`-differential fuzz targets
(docs/verification.md:83-106), and the differential matrix
(`differential_test.go`). goccy/go-json, sonic, fastjson, segmentio,
minio/simdjson-go, C++ simdjson, and Rust serde_json are **workload and
performance peers, never behavioral oracles** (wave-0 plan Task 7; family
design record Section 6). A competitor's behavior is a contract only where
compatibility is promised; a gap is a workload, an allocation, a dispatch, or
a measurement, never a feature count.

## 3. The dirty v0.8 candidate: exact pre-plan inventory (JSON-V1-01)

Captured by wave-0 Task 1 from the live tree on 2026-08-24, before this plan
was created: `git status --short`, the full `git diff`, and the untracked
inventory. **34 modified, 10 untracked candidate paths.** The plan itself is
the additional governance artifact, not part of the candidate baseline.

Modified (34):

- candidate code: `register.go` (+213/-10), `marshal.go` (+319/-66)
- root tests: `jsontestsuite_test.go`, `marshal_test.go`,
  `parallel_index_test.go`, `register_test.go`, `steady_test.go`,
  `syntaxerror_test.go`
- bench module (10): `bench/coldstart_test.go`,
  `bench/easyjson_rows_test.go`, `bench/marshalindent_row_test.go`,
  `bench/readme_test.go`, `bench/scale_test.go`, `bench/shapes_test.go`,
  `bench/small_test.go`, `bench/sml_rows_test.go`, `bench/stream_test.go`,
  `bench/text_test.go`
- bench tools (5): `tools/benchchart/main.go`, `tools/benchchart/map.go`,
  `tools/benchchart/map_test.go`, `tools/benchrunner/main.go`,
  `tools/benchrunner/parse_test.go`
- docs: `README.md`, `docs/architecture.md`, `docs/cpp-baseline.md`,
  `docs/lld/marshal-and-codegen.md`, `docs/lld/value-and-ownership.md`,
  `docs/roadmap.md`, `docs/verification.md`, `docs/wrong.md`
- governance/build: `AGENTS.md`, `CLAUDE.md`, `Makefile`

Untracked candidate paths (10), exactly:

- `bench/crosslib_test.go` (the twelve-document cross-library conformance
  table), `bench/goccyvalid_test.go`, `bench/selectivity_test.go`
  (the depth and selectivity fixtures)
- `differential_test.go` (the differential matrix)
- `docs_counts_test.go` (the docs-count and README-figure gates)
- `skip_validation_test.go` (the six-case jumping-skip fixture named by the
  roadmap's candidate-7 record)
- snapshot JSONs: `docs/bench/compare-2026-08-22.json`,
  `docs/bench/compare-2026-08-23.json`
- `tools/benchchart/harness_test.go`, `tools/benchchart/render_test.go`

**Note:** `skip_validation_test.go` and `docs_counts_test.go` are
**untracked**, not modified - they are part of the candidate and are
preserved as such. `register.go` +213/-10 and `marshal.go` +319/-66 are the
confirmed candidate-code hunk sizes (`git diff --numstat` on the live tree).
The live untracked count becomes 11 when this wave-0 readiness plan is
included; later wave-0 governance files are likewise tracked separately from
the source snapshot they document.

## 4. Known stale or unverified figures: quiet regeneration required

The dirty tree itself records figures that must not be quoted until they are
re-derived under the quiet-host protocol. This plan lists them as **evidence
requirements** for JSON-V1-03/05 and restates none of their numbers:

- **The ten committed figures were drawn by a chart mapper that has since
  been fixed, and all ten change on a re-render.** The mapper collapsed
  several benchmarks into one bar for a large share of the charted cells in
  the snapshot the figures' footnotes name, and a re-render is owed on a
  quiet machine; until it lands, the figures are the old mapper's output and
  the numbers in the README tables are the ones to read (dirty README.md,
  Performance section; `docs/wrong.md` holds the whole account).
- **The dirty `docs/cpp-baseline.md` carries new uncommitted C++ baseline
  measurements whose own record states a load-average range above the quiet
  threshold of 1** (measured 2026-08-23, interleaved, minimum of the runs) -
  a provenance gap. They are evidence requirements for JSON-V1-03/05, not
  citable numbers.
- **The roadmap's own sweep record says a re-measure is owed** for the
  selectivity comparison ("neither was taken on a verified-quiet machine and
  a re-measure is owed", dirty docs/roadmap.md), and the jumping-skip and
  depth readings were corrected in the same pass.
- The dirty README diff adjusts several competitive rows; those rows are
  re-derived from a snapshot by the README-number gates
  (docs/verification.md:25-31) and move only with the regenerated snapshot.

Rule for every task below: a figure is quoted only after it is read in the
source with its provenance, or produced by a JSON-V1-03/05 run. No number in
this plan is a performance claim.

## 5. Ledger: JSON-V1-01..08

Columns are `ID | state | work | evidence | exit`. All rows are `open`
(recorded, not staged). The seven-state vocabulary and transition rules are
the family design record's Section 5.2: a transition is an edit to the
status column here, plus the changelog or `docs/wrong.md` for
`shipped`/`rejected`; `rejected` is terminal without a documented reopen
condition. Historical task text and IDs are never edited for status.

| ID | state | work | evidence | exit |
|---|---|---|---|---|
| JSON-V1-01 | `open` | Preserve and organize the dirty v0.8 candidate: the Section 3 pre-plan inventory (34 modified + 10 untracked candidate paths, exact lists) is the record; every user change is preserved and later wave-0 governance artifacts are accounted for separately | the inventory section matching the wave-0 Task 1 baseline exactly, with subsequent governance artifacts listed separately | candidate organized |
| JSON-V1-02 | `open` | Commit-independent stabilization: every later task is executable from the dirty-tree state as-is, whether or not the candidate is committed first; no task's precondition is "a clean checkout" | this plan's per-task preconditions, none of which name a clean checkout | plan executable |
| JSON-V1-03 | `open` | Current snapshot/figure regeneration: first extend the benchrunner snapshot or a sidecar artifact to preserve every raw per-run sample required by Section 9.6, then use a quiet-host window to regenerate the benchmark snapshots (`docs/bench/compare-*.json`), distributions, and figures from the recorded dirty candidate with provenance (machine, commit plus dirty-state identity, harness, date) | raw-sample artifact or snapshot field, regenerated snapshots and distribution plots, and the provenance record | raw samples preserved; snapshots and distributions regenerated |
| JSON-V1-04 | `open` | Explicit deltas: record exactly what the candidate changes in `RegisterEncoder` behavior, error taxonomy, and stdlib compatibility against the previous release, including the map-key distinction (Section 6) | the delta record in this plan | deltas recorded |
| JSON-V1-05 | `open` | Full gates: the repository's full functional gate set bare with explicit timeouts, then `benchcheck -maxload 1` against the stored baseline in a quiet window; `bench-update` is never used to clear a failure and is allowed only after a recorded expected-change reason, equal sample counts, and a second quiet `benchcheck` (Section 8) | commands and green results | gates green |
| JSON-V1-06 | `open` | v0.8: the tag and changelog entry. This row stops at the evidence checkpoint and proceeds only when the user separately requests the operation - inclusion here is not permission to tag | tag and changelog | v0.8 released |
| JSON-V1-07 | `open` | Compatibility freeze and patch-cycle evidence: after v0.8 the compatibility surface is frozen and holds through at least one patch cycle (regression suite green across a patch release) before the v1.0 path proceeds | the patch-cycle run | freeze proven |
| JSON-V1-08 | `open` | Workload-backed ecosystem-gap decision: compare the supported boundary against the named Go, C++, and Rust peers on concrete corpora and operations (Section 7); classify each material gap as a v1 blocker, post-v1 work, or rejected with evidence; the roadmap records the decisions, not feature counts; implementation requires its own approved task | the decision record | decisions recorded |

## 6. The JSON-V1-04 delta record: what the candidate changes

Sourced to the dirty tree (`register.go`, `differential_test.go`,
`docs/verification.md`, `docs/wrong.md` entries 88-90). The candidate:

- **Separates registrations from the compile cache.** `RegisterEncoder`
  previously wrote the encoder cache directly; the candidate introduces a
  separate registry (`registeredEncoders`, `registryMu`,
  `freezeRegistryFor`) so a registration is input to compilation, and every
  position that resolves an encoder gets the same answer (register.go, the
  `registeredEncoders` comment).
- **Covers seven positions.** A registered type is used on its own (top
  level), as a struct field, a slice element, an array element, a map value,
  the target of a pointer, and inside an interface (register.go,
  `RegisterEncoder` doc comment).
- **Does not cover the map-key position, and that is the contract.** A map
  key is written by the map encoder as a string, out of the key's own text,
  and no encoder for T is consulted for it. The differential harness covers
  the map-key position separately, where `encoding/json`'s `TextMarshaler`
  does reach it (differential_test.go:22, 500-505, 1130-1153). The delta
  record must state both halves: the seven positions a registration reaches,
  and the map-key position it does not.
- **Late registration panics.** A registration made after anything has been
  encoded anywhere in the process - package-level `var` initialisers
  included, which run before `init()` - panics rather than reaching some
  positions and not others (register.go, `lateRegistrationMessage`).
- **Eight decoder-shape types are refused.** The types a JSON decode
  produces - string, bool, float64, int, int64, `json.Number`, `[]any`,
  `map[string]any` - are written by a type switch ahead of every encoder and
  cannot be registered at all (register.go, `decoderShapeTypes`).
- **The differential matrix holds it.** The dirty harness runs one named
  type per `reflect.Kind` through the seven positions plus a map key,
  byte for byte against `encoding/json` (docs/verification.md:36-39: the
  matrix, the tag matrix, the registration matrix, and the kind census).
- **The error taxonomy changes.** The two failure modes above have explicit
  messages naming the boundary crossed; the prior behavior was silent and
  partial, and the defects that motivated the change are recorded in
  `docs/wrong.md` entries 88-90 (registration keying, the split-cache
  serialisation, and the ordering windows).

The delta record is the JSON-V1-04 deliverable; this section is its
placeholder and grows the exact before/after statements from the diff when
the task runs.

## 7. Workload matrix

Concrete corpora and operations only; no feature counts, no parity claims.
The oracle column is populated only where the drop-in promise exists; every
other entry is a peer. Benchmarks named are in the tree (`bench/shapes_test.go`,
`bench/selectivity_test.go`, `bench/stream_test.go`, the gate in
`testdata/bench/`). Figures come only from the regenerated snapshot
(JSON-V1-03) or a JSON-V1-05 run; none are stated here.

| workload | this repo | peer | oracle-or-basis | gate |
|---|---|---|---|---|
| twitter, 0.63 MB: Parse into struct, Scan, Valid, Marshal, MarshalIndent | ours | goccy, sonic, encoding/json, segmentio, minio, fastjson, jsoniter | `encoding/json` only on the drop-in rows (byte- and error-identical); others peers | `make bench-check` (`testdata/bench/` twitter fixture); differential fuzzers; `make verify` |
| citm, 1.73 MB: same operation set | ours | goccy, sonic, encoding/json, segmentio | `encoding/json` on the drop-in rows | `make bench-check` citm fixture; differential matrix |
| canada, 2.25 MB, number-heavy: Parse, Valid, decode into `[]float64` and struct | ours | goccy, sonic, encoding/json, segmentio | `encoding/json` on the drop-in rows | `make bench-check` canada fixture; `BenchmarkShapeDecodeMap/canada` |
| number-heavy shapes: `numbers` corpus (100% number bytes) and canada (90% end-to-end) | ours | goccy, sonic | peers only | `BenchmarkShapeValid`/`BenchmarkShapeDecodeMap` on the `numbers` corpus (bench/shapes_test.go:16-17); the `numberDense` router fixtures (valid.go:58-71) |
| string-heavy shapes: gsoc-2018 (escape-heavy strings), and the string-heavy 64 MB C++ comparison shape | ours | sonic, goccy; C++ simdjson (64 MB shape) | peers only | `BenchmarkShapeValid/gsoc-2018`; the cpp-baseline comparison shape (regenerated under JSON-V1-03 with provenance) |
| depth fixtures: objects and arrays at d4/d16/d64/d256 | ours | stdlib, sonic, goccy | peers only | `BenchmarkDepthValid`, `BenchmarkArrayDepth` (bench/selectivity_test.go) |
| selectivity fixtures: widths w8/w32/w128/w512 over the twelve-document malformed conformance set | ours | goccy, sonic, stdlib | `encoding/json` on the drop-in rows (all twelve documents, the validating skip) | `BenchmarkShapeValid` width rows; `bench/crosslib_test.go` (twelve-document table); `skip_validation_test.go` (six-case jumping-skip fixture) |
| the twelve-corpus shape family: numbers, github_events, apache_builds, gsoc-2018, instruments, update-center, mesh, mesh.pretty, marine_ik, twitter, citm, canada | ours | goccy, sonic, stdlib | `encoding/json` on the drop-in rows | `BenchmarkShapeDecodeMap`, `BenchmarkShapeValid`, `BenchmarkTextOps` (Valid/Compact/Indent), `BenchmarkMarshalDecoded` (bench/shapes_test.go:16-17) |
| streaming: 50,000 newline-delimited records | ours | goccy, sonic, encoding/json | `encoding/json` on the drop-in rows | `make bench-check` GateStream rows; `bench/stream_test.go` |
| Rust serde_json: twitter, citm, and canada decode into `serde_json::Value` and matched typed fixtures; encode the same values | Parse/Unmarshal and Marshal over the same input or value shapes | serde_json `from_slice`/`to_vec`, version pinned by JSON-V1-08 | peers only; operation, materialization, and validation semantics recorded explicitly | versioned external harness on identical bytes, run under the Section 9 protocol; no borrowed upstream number |
| cross-library conformance: the twelve-document malformed/valid table | ours | goccy, sonic, stdlib | `encoding/json` is the oracle on all twelve; the table records which peers also accept/reject | `bench/crosslib_test.go` (nested module, in `make verify` via `test-nested`) |

## 8. Gates

The repository's gate set is `docs/verification.md`. Every command carries an
explicit `-timeout` and every one that could be answered from the test cache
carries `-count=1`; gates run bare (never piped through `tail` without
`set -o pipefail`), and a hung test binary is a leak alarm, not a retry
candidate (CLAUDE.md; docs/verification.md:46-50, 108-109, 136).

- `make verify` is the list: `fmt-check vet vet-vs vet-v2 test test-nested
  test-race test-tiers test-purego` (Makefile:29).
- Release additions: `make fuzz` (the fourteen targets,
  docs/verification.md:83-114), `make test-cross` (manual Docker/QEMU lane:
  arm64, s390x, ppc64le), `make bench-check` on an idle machine.
- The bench gate: `bench-run`/`bench-check`/`bench-agree`/`bench-update`/
  `bench-suite`/`bench-charts` (docs/verification.md:146-158). The stored
  baseline lives in `testdata/bench/` (per-arch; only amd64 is recorded and
  a missing one fails loudly). `bench-update` is never used to clear a
  failure and is allowed only after a recorded expected-change reason, equal
  sample counts, and a second quiet `benchcheck` (JSON-V1-05 row).
- The docs gates: README gate, docs counts, figures and tables, README
  numbers/census/winners/prose/figure block/prose numbers, summary logs
  (docs/verification.md:22-31, all in `docs_counts_test.go`).

## 9. Quiet-host protocol (recorded; not executed in wave 0)

Section 6 of the family design record, restated with this repository's
specifics. JSON-V1-03, JSON-V1-05, and any peer measurement under JSON-V1-08
run it; the primary coordinator runs it alone:

1. **One primary coordinator.** Every other agent, test, build,
   code-generation, and benchmark command is finished or paused before the
   window. No repository work runs in parallel with a measurement. Unknown
   user-owned processes are not killed; if they keep the host busy, wait
   with a bounded timeout or ask.
2. **Fixed source identity.** The dirty candidate is measured as an
   immutable recorded snapshot of the exact modified and untracked inputs
   (Section 3), never as a clean checkout that omits the candidate. Record
   commit, dirty-state identity, harness, and date beside every result.
3. **Load below 1.** The one-minute load average stays below 1 before and
   throughout every publishable run. The repository gate is
   `benchcheck -maxload 1`, overriding the tool's default of 4
   (`tools/benchcheck/main.go:106` sets the default; docs/verification.md,
   "Performance measurement discipline", calls that refusal "a floor, not a
   standard"). A wait loop is always bounded and
   every benchmark command carries an explicit timeout.
4. **Provenance.** Machine, CPU model and tier, Go version, kernel, logical
   CPU count, `GOMAXPROCS`, CPU affinity, governor, and the one-, five-, and
   fifteen-minute load averages are recorded with each accepted run. The
   benchrunner records the shuffle seed in the snapshot JSON
   (tools/benchrunner/main.go, the `Seed` field), so a run's order is
   reproducible.
5. **Contamination.** If load rises to 1 or higher, another workload starts,
   affinity or governor changes, or the fixed state changes, the affected
   run is discarded and the window restarts only after the host is quiet
   again. Compared variants stay interleaved with equal sample counts; the
   estimator is the minimum; a delta below the 8.3% noise floor is checked
   with `perf stat -e instructions:u,cycles:u`, not by more wall-clock.
6. **Benchmark validity and distributions.** Use Go's `testing.B` and the
   repository's existing runner rather than an ad hoc timer. Every measured
   result is consumed, correctness-checked outside the timed body where
   appropriate, and inspected in disassembly so compiler elision or a bypassed
   code path cannot masquerade as speed. Hot-cache, cold/working-set, and
   randomized branch/data shapes are separate named workloads, never blended.
   Preserve raw per-run samples and report the repeatable minimum together
   with a histogram or CDF; a simple average is not evidence. A claimed
   improvement needs a lower repeatable minimum and a leftward distribution,
   or counter/disassembly evidence explaining a noise-limited distribution.
   Hardware counters follow the hypothesis: at minimum instructions and
   cycles, plus branch misses and cache/LLC events when branch or cache effects
   are the proposed mechanism.
7. **Restore.** Every service or setting explicitly paused for the window is
   restored, even after timeout or failure. The coordinator reports the
   commands, provenance, accepted runs, and discarded runs in this
   repository's evidence record; temporary output does not become a
   published baseline by default.

This section records the protocol. Wave 0 performs no measurements.

## 10. Standing rules

- **Preserve the dirty tree.** Every user change stays; no revert, reset,
  stash, checkout, clean, or deletion in any repository. The historical plan
  `docs/plans/2026-08-13-simdjson-production.md` is a record and is never
  edited.
- **Tests first.** Each task writes or names its failing gate before the
  change; the differential matrix and the vendored stdlib suites are the
  ground for every compatibility claim (CLAUDE.md).
- **Disassemble before hypothesising** about performance
  (`go test -c -o /tmp/x.test .` + `go tool objdump -s 'pkg\.fn' ...`).
- **Outcome rule.** A change task keeps a green change or restores its own
  experiment; an evaluative task may close `rejected` only with its measurement
  and reopen condition in `docs/wrong.md`. Operational release steps stop at
  their evidence checkpoint until separately authorized. No task ends with
  code changed and the ledger unchanged.
- **One task at a time**, by ID from Section 5. A session touching
  implementation work names its task ID in its first message.
- **No invented numbers.** A figure is quoted only with its source and
  provenance (Section 4).
