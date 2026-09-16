# Evidence-first representative-bottleneck optimization

Date: 2026-08-26. Status: approved design for JSON-V1-09. This record stages
one bounded optimization wave from the preserved v0.8 candidate at `14dc088`.
It does not authorize a push, tag, release, public performance claim, or API
change.

## Goal

Find one material bottleneck on a representative workload, explain its machine
cost, and either commit a correctness-preserving measured improvement or record
why the attempted design lost. The work improves a real caller shape rather
than tuning a synthetic leaderboard row.

The wave stops at one bottleneck. It does not broaden into simultaneous parser,
decoder, encoder, benchmark-tool, or API redesigns. A second bottleneck needs a
separate staged task.

## Source and isolation

The implementation starts from the local preservation commit `14dc088`, plus
this design and its JSON-V1-09 ledger row. It runs in a dedicated worktree on a
dedicated branch; the existing `main` worktree remains unchanged. The agent
records the base commit, branch, dirty state, Go version, dependency graph, CPU
model, active SIMD tier, kernel, logical CPU count, affinity, governor,
`GOMAXPROCS`, and load averages before accepting a measurement.

The branch is local. It is not pushed and does not open a pull request. It does
not create or move a tag or release. It never rewrites `14dc088` and never uses
reset, clean, stash, checkout-over-files, rebase, or force operations to remove
work it did not create.

## Workload selection

Selection uses the concrete matrix in the v1-readiness plan: named corpora,
operations, destination shapes, and peers. Existing published numbers are not
treated as a baseline for the candidate. The agent first runs a current,
source-identified shape sweep and selects the largest repeatable gap for which:

- the operation and materialization semantics are comparable;
- the workload represents a documented caller shape;
- a repository benchmark exercises the exact production path;
- correctness has an `encoding/json` oracle where the drop-in contract applies;
- the candidate is not a terminal design in `docs/wrong.md` or the roadmap's
  closed table.

Peer libraries are performance references only. `encoding/json` is the
behavioral oracle. The selected bottleneck, benchmark, call path, and reason for
selection are written down before implementation begins.

## Investigation and implementation

The agent builds the current source and reads the relevant disassembly before
proposing a cause. A profile and counters then test that cause at the scale and
data distribution used by the selected workload. The investigation identifies
the order of magnitude of the hot loop, bytes and arrays touched per iteration,
allocation sites, branch behavior, and whether the cost is compute, front-end,
branch, or memory limited.

Before production code changes, the agent names the existing compatibility gate
that pins the path and adds a focused failing test if the required invariant is
not already covered. It also adds or identifies a benchmark that proves the
production path is reached, consumes every result, reports allocations, and
keeps setup and correctness checks outside the timed body where appropriate.

Only one implementation hypothesis is active at a time. The smallest layout or
control-flow change capable of testing the measured cause is preferred. There
are no per-element allocations, repeated scans, map conversions, formatting,
or pointer-rich layouts on a hot path. SIMD is used only when contiguous bulk
work exists and runtime dispatch to the intended kernel is demonstrated.

## Measurement

Correctness gates run before performance measurement. Publishable measurements
use Go's benchmark machinery and the repository runner, not an ad hoc timer.
Variants are separate builds, interleaved in one session with equal sample
counts and shuffled order. The estimator is the repeatable minimum, accompanied
by raw samples and a distribution view.

The benchmark window is exclusive. The delegated agent requests a host handoff
and does not begin until the primary coordinator confirms that every other
agent, test, build, generator, and benchmark is paused. The one-minute load
average must remain below 1 before and throughout the run. Every command has an
explicit timeout. If load, affinity, governor, source identity, or another
workload changes, the affected samples are discarded and named as discarded;
the agent does not hide or average them into the result.

A wall-clock delta inside the repository's 8.3 percent code-layout floor is not
evidence by itself. Such a result requires before/after disassembly and at least
`instructions:u,cycles:u`; branch or cache events are added when the hypothesis
depends on them. More wall-clock samples do not resolve a layout-sized delta.

## Acceptance and outcomes

A winning implementation must satisfy all of these conditions:

- the standard-library differential and repository contract remain unchanged;
- the selected benchmark reaches the changed production path;
- `-benchmem` shows no unexplained allocation regression;
- the improvement clears the wall-clock floor or has counter and disassembly
  evidence for a smaller gain;
- `benchcheck` and the representative neighboring workload cells do not show a
  material regression;
- the full repository gate set and release gates pass bare with explicit outer
  timeouts.

The accepted change is committed locally with its focused test and benchmark.
The ledger moves to `evidence-complete`, not `shipped`, and the report names the
commit and evidence. README performance tables and claims change only if the
full snapshot protocol independently supports them; one optimization does not
justify a blanket "fastest" statement.

If a hypothesis loses, its production change is removed and the measurement,
mechanism, and reopen condition are appended to `docs/wrong.md`. If the selected
bottleneck has no supported winning design, JSON-V1-09 moves to `rejected` and
the rejection record is the deliverable. No speculative performance code is
committed.

## Failure handling and report

A timeout is a failed run, not a reason to launch a loop. A hung test process is
a leak alarm. A red correctness gate stops performance work. An unavailable
quiet host pauses at the handoff rather than producing provisional numbers. An
unknown user-owned process is not killed.

The final report contains source and machine provenance, the selected workload,
the measured call path, before/after disassembly, raw A/B results, minima and
distributions, allocations, counters, accepted and discarded runs, every gate
command and result, local commit hashes, and the remaining known losing rows.
