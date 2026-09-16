# Withdrawn README claims and the snapshot they were pinned to

This file records claims removed from `README.md` because a later measurement
already committed to this repository contradicts them. Nothing here is a
current claim. The withdrawn sentences are reproduced verbatim so that a
re-measurement has something to compare against.

## The pinned snapshot is not the newest one

`README.md` derives its tables from
[`docs/bench/compare-2026-08-08.json`](../bench/compare-2026-08-08.json). Two
newer snapshots are committed and are not cited:

| snapshot | date | Go | benchmarks |
|---|---|---|---:|
| `compare-2026-08-07.json` | 2026-08-07 | — | — |
| `compare-2026-08-08.json` — **cited by the README** | 2026-08-08 | go1.26.2 | 676 |
| `compare-2026-08-22.json` | 2026-08-22 | go1.26.5 | 756 |
| `compare-2026-08-23.json` | 2026-08-23 | go1.26.5 | 756 |

The cited snapshot is the only one taken on Go 1.26.2; the root module now
requires Go 1.26.5, which is what both newer snapshots ran on. The README
states the Go-version mismatch but does not state that newer snapshots exist.

## 1. `Marshal large`, "ours in front"

Withdrawn. The claim holds on the pinned snapshot and on no other.

`BenchmarkSMLMarshal/large`, ns/op, minimum of eight, from the three snapshots
as committed:

| library | 2026-08-08 | 2026-08-22 | 2026-08-23 |
|---|---:|---:|---:|
| ours | **1263** | 2338 | 1478 |
| goccy | 1305 | **1473** | **1338** |
| sonic | 1391 | 1555 | 1357 |
| segmentio | 1575 | 1588 | 1475 |
| jsoniter | 2732 | 2672 | 2585 |
| stdlib | 3438 | 3574 | 3386 |

Our position in that row is 1st, then 5th, then 4th. The value itself moves
1263 → 2338 → 1478, a spread of 1.85x, far outside this project's 8.3%
code-layout noise floor. A row that unstable does not support a ranking claim
in either direction.

The withdrawn sentence read:

> Marshal small is the generated-encoder row (`tools/structgen`), now the
> row's best, and Marshal large is level with goccy at 3.3%, ours in front.

The `Marshal small` half of that sentence is unaffected and stays in the
README; only the `Marshal large` half is withdrawn. Two entries were removed
from `readmeProseClaims` in `docs_counts_test.go` at the same time, because
that gate requires each pinned pattern to match the README exactly once:

- `"how far Marshal large is from goccy"` — the 3.3% figure.
- `"Marshal large has ours in front of goccy"` — the ranking.

Both derived correctly from the pinned snapshot. They were removed because the
sentence they read was removed, not because the derivation was wrong.

## 2. "Everything else in the column beats every library except goccy at every size"

Withdrawn. This was false on the pinned snapshot's own table, in three of its
six rows.

Reading the `ours` column against the others in
`compare-2026-08-08.json`:

| row | ours | beaten by, other than goccy |
|---|---:|---|
| Unmarshal small (190 B) | 416 | segmentio 359, jsoniter 390 |
| Unmarshal medium (2.2 KB) | 2,055 | segmentio 1,974 |
| Unmarshal large (28 KB) | 20,522 | — |
| Marshal small | 91 | — |
| Marshal medium | 168 | segmentio 126 |
| Marshal large | 1,263 | — |

The sentence was never gated: no entry in `readmeProseClaims` read it, and it
contains no number for the prose-number census to account for. It sat directly
under a table that contradicted it.

## What has to happen before either claim returns

A snapshot taken under the discipline in `docs/verification.md` — eight samples
per row, shuffled, one process per row, minimum of each, on an idle
amd64/AVX-512 machine — with the README repointed to it and every table
re-derived. Repointing the README to an existing newer snapshot is not
sufficient on its own: all twenty-two tables move together, and the census gate
in `docs_counts_test.go` checks every cell of every one of them.
