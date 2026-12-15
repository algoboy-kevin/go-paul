---
id: "S1"
title: "The registry schema"
summary: "registry schema filename is .paul/registry.json, one row per data point with a row half and a per-source half; derived from the seven contracts in DOC4"
state: "draft"
requirements: [R1, R4, R9, R11, R12, R13]
needs: []
paths: [schema/registry.schema.json]
blocked: false
body: ""
---

## Contract

One JSON object per data point, keyed by name. A row has a **row half** (what the data point is) and a **source half**
(where it physically lives, once per home). Splitting them is what lets one catalog answer both "what data do we have"
and "where does it live" — the two questions a developer and a data engineer ask first.

### The row

| group | fields | written by |
|---|---|---|
| generated | `producer`, `producer_group` | `paul gen`, every run, overwritten |
| authored | `shape`, `stability`, `unit`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`, `retention`, `sample_rate`, `row_estimated`, `schema`, `ev`, `external` (facts only, 0.2.2) | a human, never overwritten |

- `shape` ∈ `series` (a number at a time), `fact` (something that happened once), `snapshot` (a table of current rows).
  It decides the contract and is **never derived from the store** — deriving it was the defect that made an event outside
  Parquet unrepresentable.
- `stability` ∈ `public`, `internal`, `experimental` — **what we promise a consumer**, not where the data lives and not
  who owns it. It is the only axis the seven domains in DOC2 share.
- `unit` is the **canonical** unit of the row: `seconds`, `bytes`, `count`, `ratio`, `major_currency_units`. Required for
  every shape, because "what is this number" must have one answer even when the physical homes disagree about scale.
- `sample_rate` is a number in `(0, 1]`, default `1.0` — never a string. Sampled data read as complete gives a wrong
  denominator, so this is validated by `check`, and a **change** on an `active` row is flagged by `check`/`diff` the way a
  unit change is. An unchecked sample rate is worse than none: change 1:100 to 1:10 in code and the registry keeps a clean
  pass while every denominator is 10× wrong.
- `row_estimated` is the approximate row count for a `snapshot`; `retention` records how long the data is kept.
- `aggregation` ∈ `instant`, `cumulative`, `rolling`, `ewma`, `max`, `min`, `sum` with `window` where it has one; without
  them an instantaneous sample, an EWMA and a cumulative sum all read the same and evaluate differently.
- `producer` is generated provenance and has exactly two shapes:
  - `file:line` — the declaration paul read from source;
  - `hand:file:line` — a name paul **could not** read (assembled at runtime) and a human declared in
    `naming.dynamic_names`, pointing at the construction that produces it. The `hand:` prefix is load-bearing: it is how a
    reader tells a catalogue entry that was parsed from one that was vouched for. It is never stripped from a report, and
    every run prints how many rows carry it, so the exemption cannot grow quietly.
- `producer_group` is generated: the module or package that declares the data point, used by R3.2 to notice a `public`
  promise living inside a module that also holds an experiment.
- `definition` is a measurement, not a code symbol: `rows_processed / max(elapsed_seconds, 1)`, never `stats.PerSecond()`.

### The sources

`sources` is a non-empty list, one entry per physical home. It carries its own generated/authored split:

| group | fields | written by |
|---|---|---|
| authored | `store`, `locator`, `role`, `unit_scale`, `cardinality_bound`, `cardinality_note`, `why` | a human |
| generated | `type`, `labels`, `series_observed`, `columns`, `verdict`, `verdict_as_of`, `evidence_run_id`, `rows_observed`, `ev_observed`, `seq_gap_count` (0.2.0) | `paul gen` / the evidence adapter |

Two constraints make the rest well-defined:

- **exactly one `primary` source per row.** A data point has one authoritative home and any number of `replica` copies.
  With two primaries `gen` has no single target and "the row's verdict" is ambiguous.
- **every source of a row shares the row's `shape`.** A stream and a snapshot of the same fact are two data points, not
  one row with two shapes.

Fields:

- `store` ∈ the open list in `.paul/rules.yaml` (`prometheus`, `parquet`, `postgres`, `clickhouse`, `kafka`, `s3`,
  `bigquery`, `redis`, …). An unknown store is a **config** error naming the value and the list, not a schema error.
- `locator` is coordinates in the store's own dialect and is never parsed beyond a shape check: `metrics: http_requests`,
  `public.orders`, `s3://bucket/fills/dt=*/`, `topic: order-events`. Required unless `store` is `prometheus`, where the
  name is already the locator.
- `unit_scale` is a positive number, default `1`, and declares a **physical** difference from the row's canonical `unit`:
  a replica storing minor currency units under a row whose unit is major declares `unit_scale: 100`. It is optional so it
  costs nothing when the homes agree, and required in practice whenever they do not — otherwise the copy is off by that
  factor with a clean `check` pass.
- `type` (`counter`, `gauge`, `histogram`, …) and `labels` are a **Prometheus** fact and live here, not on the row: a
  Postgres source has neither. `series_observed` is the observed series count — the number that shows an exploded label.
- `columns` is a typed list (`{name, type}`) for a `fact` or a `snapshot`, and is empty for a `series`. One field for both
  shapes: "promoted payload column" and "table column" were the same idea written twice.
- `schema` and `ev` are the fact's declared identity, both authored and refused on a row whose shape is not `fact`
  (0.2.0, S5): `schema` is the fact type's schema identifier (`rec1.orders.v1`) and `ev` is the closed set of values the
  fact's `ev` column may carry. `check --type-registry` compares them against the declared type registry (S4).
- `external` is authored, optional and refused on a row whose shape is not `fact` (0.2.2, S3): the fact type is produced
  outside this project, so its wire shape cannot be reshaped here. `true` is the only thing that lets
  `events.envelope_overrides` name the row (R13.3), and absent means `false` — an ordinary fact the project writes, judged
  by R7.1 with no exemption. It is authored like `status`/`owner`: `gen` never overwrites it and carries it across a
  rewrite, and the schema and the model both round-trip it.
- `rows_observed`, `ev_observed` and `seq_gap_count` are the row-level reading of a fact home, generated only when the
  evidence carried a row summary (0.2.0, S5): rows the artefact counted, rows per observed `ev` value, and the sequence
  gaps it reported. They are absent — never zero — when the run had no row summary.
- `cardinality_bound` is an **integer** and `cardinality_note` holds the expression for humans (`shards(4) * methods(6)`).
  No evaluator: an expression small enough to be honest is small enough to be a number, and a number can grow into an
  object later without a migration. `check` fails when `series_observed > cardinality_bound` — that comparison is why the
  field exists.
- `verdict` ∈ `verified` (an evidence adapter looked at that store and found it), `declared` (no adapter for that store
  ran — documented, unproven), `missing` (an adapter looked and it was not there). `declared` is the difference between
  "we do not know" and "it is gone", and conflating those two is the failure this product exists to prevent. `check`
  prints the `declared` count so it cannot grow quietly, and `--strict` fails a `public` row whose primary is `declared`.
- `verdict_as_of` and `evidence_run_id` date the observation. A verdict is a fact about a moment: a row that was
  `verified` when a tape was written and is `missing` today reads as a broken contract when the tape is fine and the
  sensor was lost since. For month-old data the date matters more than the value.
- `why` is the one-line justification an exempt source needs — a `status: idle` vector saying when it first emits.
- `status` ∈ `active`, `idle`, `deprecated`, `proposed` is authored intent on the row. `idle` is the only value that
  exempts an absent series from the R2.2 failure, and `check` prints the idle count so the exemption cannot grow quietly.

### Provenance

`gen` writes `.paul/registry.stamp.json` with `git_sha`, `registry_sha256`, `registry_commit` and `exposition_sha256`.
`registry_commit` exists because a hash proves *that* the contract changed, not how to get it back — resolving a revision
should be one `git show`, not a search through history for a blob. A producer of long-lived data records the same stamp
**per file** in its output metadata, so a window that spans a registry change shows two stamps instead of one wrong one.

## Verification

The schema lives in `.paul/schema/registry.schema.json`; a golden registry in `testdata/` is validated against it, and
`gen` on the golden input must reproduce it byte for byte. The seven contracts in DOC4 §1 are fixtures: if the schema
cannot express one of those seven domains without a special case, the schema is wrong.

A row with a generated field that no source supplies, an authored field that `gen` overwrites, two `primary` sources, a
source whose `shape` disagrees with its row, or an unknown `store`/`stability`/`verdict` value fails validation.
