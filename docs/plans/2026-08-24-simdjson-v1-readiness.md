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
point to be rebuilt. The ledger below (JSON-V1-01..09) records the work in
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

## 5. Ledger: JSON-V1-01..09

Columns are `ID | state | work | evidence | exit`. JSON-V1-01..08 are `open`
(recorded, not staged). JSON-V1-09 was staged by explicit user approval on
2026-08-26. The seven-state vocabulary and transition rules are the family
design record's Section 5.2: a transition is an edit to the status column here,
plus the changelog or `docs/wrong.md` for `shipped`/`rejected`; `rejected` is
terminal without a documented reopen condition. Historical task text and IDs
are never edited for status.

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
| JSON-V1-09 | `in-progress` | Evidence-first representative-bottleneck optimization: from the preserved v0.8 candidate, use the Section 7 workload matrix and a current source-identified baseline to select one material bottleneck, disassemble and profile it, then evaluate one minimal implementation hypothesis at a time without changing the public or compatibility contract | the approved design, a path-exercising benchmark and behavior gate, before/after disassembly, raw interleaved A/B samples with provenance, allocation results, applicable counters, full gates, and a `docs/wrong.md` record for every measured rejection | one representative bottleneck has either a green measured improvement committed locally or a rejection record with the experimental code removed; no push, tag, release, or blanket fastest claim |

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

## 2026-09-14 execution checkpoint

JSON-V1-09 is in progress in the isolated branch
`release/v080-no-regressions-20260914`, based on preservation commit
`14dc088e8506f3c7342b99ae3dab3b01b6c54d8c`. The original checkout and
its tracked and untracked changes are preserved. Evidence is retained under
`/var/tmp/simdjson-release-evidence-r_c7lmrr`; a recovery copy is saved under
`/home/sebishogun/Work/Development/simdjson-release-recovery-2026-09-14`.

The user has requested completion of the candidate, current scientific
documentation, comparison with the original C++ simdjson, and a new release.
The user also requires the full benchmarks and a report before any commit or
release, with no confirmed regressions accepted. That checkpoint remains open.
The earlier design's local-only release restriction does not override this
new authorization; release still requires the complete evidence and review.

The current experiment reuses stage-one carry/result scratch through a lazily
allocated parser-owned object. Disassembly confirms the allocation sites;
focused behavior/race checks and the standard verification target pass.
Performance acceptance is pending. Measurement-tool fixes preserve raw samples
and reject incomplete, skipped, or malformed results. The C++ comparison
prerequisite adds matched operations and records the latest verified upstream
version, v4.6.11. These are evidence prerequisites for this experiment and the
release work, not claims that an optimization or release has shipped.

The first cross-platform command is excluded from simdjson gate evidence: its
Makefile used inherited `PWD` and mounted the SIMD repository. The target now
uses make's `CURDIR` and disables the Go test cache. The corrected command is
recorded separately. No performance baseline has been moved.

Ruling: on 2026-09-14 the user explicitly approved requiring load below 1
before each run and monitoring unrelated background work during the run.
Benchmark-generated load may exceed 1. This supersedes the whole-run total-load
condition in Section 9 and the earlier experiment design for this execution.
Total load, benchmark process identity, and sampled background CPU activity
remain recorded; unrelated work invalidates the affected comparison.

The active checkout now resides at
`/home/sebishogun/Work/Development/simdjson-release-v080`. Reusable Go tools
prepare and execute the root, generated-encoder, Go-peer, C++-peer, and json/v2
inventories through `make bench-repeat`; raw results and machine observations
reside in `.bench/`. Earlier preparation evidence is preserved in
`.bench/history/preparation-20260914/` as well as its original location above.
The current verification target, cross-platform checks, 386 tests, and all
fourteen 60-second fuzz targets have passed. These are correctness checks;
performance acceptance and the pre-commit report remain pending.

The three full-size whole-document boundary checks passed against the compiled
candidate with a 64 GiB virtual-memory cap and a 48 GiB soft Go memory limit.
The initial 24 GiB cap stopped the container-overflow fixture during parallel
container enumeration. Both runs remain in `.bench/gates/huge-boundary*`;
the larger cap changes the test environment, not parser code. A separate
launcher attempt failed because `/usr/bin/time` is absent and ran no tests.

The generated-encoder audit also found that non-finite floats reached a
finite-only formatter. The candidate now rejects NaN and infinities through
the registered encoder's error path, including float32 overflow after narrowing.
Focused cases cover output rollback, buffer reuse, parallel calls, user panics,
both nil-panic runtime modes, and `runtime.Goexit`. The final runtime passed
`make verify`, all fourteen 60-second fuzz targets, and the arm64, s390x, and
ppc64le cross-platform checks. Logs are retained in
`.bench/gates/verify-final-v3.log`, `.bench/gates/fuzz-final-v2.log`, and
`.bench/gates/cross-final-v2.log`. A finite-value control preserves the preceding
encoder for performance comparison; its known invalid-float behavior excludes
it from release consideration. Performance acceptance remains open.

The first encoder comparison was interrupted with no accepted groups after
the monitor's short final CPU interval proved inconsistent with its configured
sampling window. Its raw evidence remains at
`.bench/sessions/encoder-final-20260914T2328`; the finding is recorded in
`docs/wrong.md`. The corrected monitor requires a new session. No rejected
timing is promoted into the release evidence.

## 2026-09-15 benchmark-workflow checkpoint

The reusable Go workflow has passed its tool tests, affected race checks,
vet, and independent reviews. It prepares and runs all five timing
inventories, preserves original plans and raw results under `.bench/`, and
validates saved results before reporting them. The 10 GB command uses the
integer argument `HUGE_BYTES=10000000000` and prints successful streaming
measurements. Its final 10 GB execution remains pending.

The corrected exit monitor preserves observed CPU from disappearing processes
and partial I/O evidence across a complete sampling interval. Review probes
and focused normal/race checks passed; the runtime sources still match the
passing correctness gates recorded above. The source used for this timing
attempt is preserved in the recovery directory's
`20260915T000145Z-source.tar.gz`, with a verified checksum.

The encoder session `.bench/sessions/encoder-restart-20260915T0002`
accepted one of seven groups before a 20-minute quiet-start wait expired.
Its accepted ordinary-encoder control differed by 0.31%, inside the timing
floor. The remaining session was canceled; raw outcomes and the validated
partial report remain saved. All eight paused build services and the extra
agent-usage timer were restored. AuroraKey remains stopped. No commits or
release have been made, and JSON-V1-09 remains in progress. The meaning of
the quiet-start unit is awaiting user clarification; the current rule has
not been relaxed.

## 2026-09-15 comparison-start policy

The user explicitly selected a quiet check before each complete comparison,
with unrelated CPU and I/O monitored throughout all of its samples. This
supersedes the per-process interpretation used by the preceding session.
Each comparison attempt, including a retry after environmental contamination,
must start with one-minute load below 1. Its individual samples do not wait
for load to decay again. Monitoring must also cover the gaps between samples;
the existing background-activity thresholds remain unchanged.

JSON-V1-09 remains in progress. The controller and saved-evidence validator
are being updated to record and enforce this policy. Earlier sessions retain
their original acceptance decisions; this approval does not retroactively
accept incomplete or contaminated measurements. No runtime source, benchmark
baseline, commit, or release changes as part of this policy clarification.

## 2026-09-15 handover checkpoint

The user requested a handover before the comparison-start implementation was
finished. Work is stopped with all changes preserved and no benchmark, test,
or build process left running by this session. JSON-V1-09 remains in progress;
no commit, tag, push, release, or benchmark-baseline update has been made.

The partial controller adds `tools/benchsession/comparison.go` and changes
`engine.go`, `host.go`, `io.go`, `artifacts.go`, `main.go`, `measure.go`,
`platform_other.go`, and `process_linux.go` in that directory. Formatting ran;
these edits have not been compiled or tested. The reporter has not been
adapted to the new policy, and the new regression tests are unwritten. This
controller must not produce accepted release evidence until those steps and
independent review pass. The saved compiled tools still implement the earlier
per-process quiet check. The last passing runtime checks do not certify this
unfinished tooling change.

Current benchmark instructions state the user-approved comparison boundary.
The C++ reference page now describes the matched operations and commands;
its previous contents are preserved verbatim in
`docs/archive/cpp-baseline-history-2026-09-15.md`. That reference rewrite has
not received its final review or documentation checks. No new performance
figures have been published from the incomplete sessions.

The eight build services and the extra usage-update timer were restored;
AuroraKey remains stopped. During preparation, stopping these services left
runner children alive because their units use `KillMode=process`. Sending
TERM to all processes in the eight exact service groups removed the leftovers.
Chrome, Ghostty, and the coordinator were not stopped. State records are in
`.bench/gates/comparison-start/`. The handover report and a fresh source
recovery archive are saved under `/home/sebishogun/Work/Development/`.

Post-handover continuation, 2026-09-15: the comparison-start controller and
reporter integration are implemented, tested, and reviewed. The controller
performs one quiet check per comparison attempt; individual jobs do not wait;
one comparison monitor spans preparation, samples, and the gaps between them;
unrelated CPU or I/O discards the whole attempt and a retry starts fresh. New
tests cover quiet-once behavior, external CPU and I/O discards, retry quiet
checks, bounded cancellation, owned process-group cleanup and CPU accounting,
and machine-state changes. The reporter validates the comparison-level quiet
proof, the contiguous monitor chain, job containment in the monitor span, I/O
availability, owned-stall corroboration, window bounds, and I/O counters,
while archived per-job-policy sessions still certify.

Two independent adversarial reviews found no blockers. Confirmed findings
were fixed: released owned processes were charged with their whole tick
history as external CPU because priors came from a filtered table (priors now
come from unfiltered tables with `(pid, start)` exclusion); job telemetry
emitted owned-stall attribution without the matching corroborating task list
(now the window-endpoint union); the reporter could refuse a whole session
over a monitor gap in an already-discarded attempt (now a reason on the
excluded attempt). I/O evidence presence, owned-task corroboration, window
upper bounds, counter equality, and quiet-proof freshness are enforced; the
evidence read cap is 256 MiB. Accepted without change: a quiet-wait expiry
remains terminal for the group; the post-exit extension has no lower bound
because it can legitimately be near zero; MeanBackground may subtract a small
amount of post-End controller CPU.

The rebuilt tools pass dry-run validation against all nine prepared plans
(artifact pins and source identity hold). `docs/benchmarking.md` now
describes the implemented per-job endpoint and comparison-window I/O
attribution. No commit, tag, release, or baseline update has been made;
accepted timings begin after a fresh quiet check.

Later on 2026-09-15 the user authorized one methodology change: the 0.5-core
external CPU threshold applies to the whole-comparison mean only. Per-window
peaks are recorded and disclosed in the report, but no longer disqualify an
attempt; sustained external CPU still discards. The measured reason is that
this workstation's benchmark orchestration and desktop processes are fixed
overhead present in every variant, and single 250 ms bursts were discarding
otherwise quiet comparisons. The change is implemented in both the controller
and the reporter, covered by new positive and corruption tests, and recorded
in `docs/benchmarking.md`.

A second user-authorized adjustment excludes the benchmark's own orchestrator
chain from external CPU accounting: the agent process, its shell wrappers and
the terminal that renders it, identified by walking the controller's parent
chain to the desktop-session boundary. This is fixed overhead present
identically in every variant; the identities are recorded in the monitor
evidence and disclosed by the report. Editor language servers, build tools,
browsers and every other process remain counted, and the 0.5-core mean limit
still applies to them.

First certified measurements with the completed tooling, 2026-09-15:
- `.bench/sessions/encoder-posttooling-20260915-008`, 7/7 groups accepted,
  8/8 samples per variant, largest accepted mean 0.018 cores (limit 0.5),
  largest single-window peak 0.16 (disclosed, not disqualifying). Report:
  `.bench/reports/encoder-posttooling-20260915-008.md`.
- `.bench/sessions/encoder-perf-posttooling-20260915-001`, matching
  instruction/cycle counters, 7/7 groups accepted. Report:
  `.bench/reports/encoder-perf-posttooling-20260915-001.md`.

The encoder comparison against the `before-nonfinite` control shows the
nonfinite handling costs on the registered-float paths, confirmed by
instructions and cycles (minimum of eight, interleaved):
- `BenchmarkRegisteredFloat/batch1024`: 31,922 -> 34,141 ns/op (+7.1%),
  7.841e9 -> 8.507e9 instructions (+8.5%), 1.623e9 -> 1.744e9 cycles (+7.4%).
- `BenchmarkRegisteredFloat/single`: 45.8 -> 48.4 ns/op (+5.7%), instructions
  +5.2%, cycles +5.4%.
- The other five groups are inside the 8.3% layout noise floor on ns, and
  `Registered/compiled` is slightly faster on this control.
Disassembly of the registered callback shows identical 91-instruction
callbacks in both controls; the change is `CALL appendFloat` becoming
`CALL AppendFloat`, whose guard body made the previously inlinable wrapper a
real frame. The control predates the whole nonfinite/registry series, so the
per-struct delta includes more than the guard; the regression remains open
and is to be investigated before release. No code change has been made for
it yet.
