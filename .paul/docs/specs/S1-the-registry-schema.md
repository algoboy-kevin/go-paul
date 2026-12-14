---
id: "S1"
title: "The registry schema"
summary: "registry schema filename is .paul/registry.json, generated and authored halves by field name"
state: "draft"
requirements: [R1, R4]
needs: []
paths: [schema/registry.schema.json]
blocked: false
body: ""
---

## Contract

One JSON object per data point, keyed by name. **Three** groups, not two — emission is a fact about the code and the
exposition, status is a judgement about intent, and conflating them was a defect in the first draft of this spec:

| group | fields | written by |
|---|---|---|
| generated | `type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`, `emitted` | `paul gen`, every run, overwritten |
| authored | `stability`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`, `cardinality_bound` | a human, never overwritten |
| event only | `promoted_columns` (name plus Parquet type) | a human; shape generated from the schema |

- `emitted` ∈ `exists`, `absent` — the exposition's verdict, never a source scan (R4). It is what a scraper saw.
- `status` ∈ `active`, `idle`, `deprecated`, `proposed` — intent. `idle` is the only value that exempts an absent series
  from the R2.2 failure, and it needs a `why` line saying when the series first emits; `check` prints the idle count so
  the exemption cannot grow quietly.
- `store` is orthogonal to `stability`: stability says what we promise, the store says where it lives. See DOC3 for the
  open store list, the `locator` that goes with it, and the three-valued verdict that replaces the old `emitted`.
- `stability` ∈ `public`, `internal`, `experimental` — **what we promise a consumer**, not where the data lives and not
  who owns it. It is the only axis the seven domains in DOC2 share, which is why it is named after a promise rather than
  after a trading book, a team or a datastore.
- `producer_group` is generated: the module, package or component that declares the data point, used by R3.2 to notice a
  public promise living inside a module that also holds an experiment.
- `aggregation` ∈ `instant`, `cumulative`, `rolling`, `ewma`, `max`, `min`, `sum` and `window` gives its span where it has
  one. Without these a `_usd` gauge is ambiguous: an instantaneous 1 Hz sample, an EWMA, and a cumulative sum all print
  as `_usd` and evaluate differently.
- **`series_observed` and `cardinality_bound` are two fields, not one.** `series_observed` is generated: the number of
  series that family actually had in the exposition at scrape time, which is how an exploded label shows up. The bound
  is authored: an expression over the label domains, e.g. `shards(4) * methods(6) = 24`, which is what
  `.paul/rules.yaml`'s `max_series_per_family` budget is checked against *before* a new deployment can add values. One field
  cannot do both jobs — an observed count cannot enforce a pre-run budget, and a declared bound cannot notice that a
  label took on a hundred values in production.
- `definition` is a measurement, not a code symbol: `rows_processed / max(elapsed_seconds, 1)`, never
  `stats.PerSecond()`.
- A snapshot of the registry is archived per run with `git_sha` and `registry_sha256` (F1), so a tape resolves against
  the contract that produced it rather than today's.

## Verification

The schema lives in `.paul/schema/registry.schema.json`; a golden registry in `testdata/` is validated against it, and
`gen` on the golden input must reproduce it byte for byte. A row with a generated field that no source supplies, or an
authored field that `gen` overwrites, fails validation.
