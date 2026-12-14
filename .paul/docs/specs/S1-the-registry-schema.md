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
| generated | `type`, `unit`, `labels`, `series_observed`, `producer`, `emitted` | `paul gen`, every run, overwritten |
| authored | `tier`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`, `cardinality_bound` | a human, never overwritten |
| event only | `promoted_columns` (name plus Parquet type) | a human; shape generated from the schema |

- `emitted` ∈ `exists`, `absent` — the exposition's verdict, never a source scan (R4). It is what a scraper saw.
- `status` ∈ `active`, `idle`, `deprecated`, `proposed` — intent. `idle` is the only value that exempts an absent series
  from the R2.2 failure, and it needs a `why` line saying when the series first emits; `check` prints the idle count so
  the exemption cannot grow quietly.
- `store` ∈ `prometheus`, `parquet` — orthogonal to `tier` (R3). The tier says who may read it; the store says where it
  lives.
- `tier` ∈ `0`, `1`, `2` — core, portfolio, strategy. There is no tier 3.
- `aggregation` ∈ `instant`, `cumulative`, `rolling`, `ewma`, `max`, `min`, `sum` and `window` gives its span where it has
  one. Without these a `_usd` gauge is ambiguous: an instantaneous 1 Hz sample, an EWMA, and a cumulative sum all print
  as `_usd` and evaluate differently.
- **`series_observed` and `cardinality_bound` are two fields, not one.** `series_observed` is generated: the number of
  series that family actually had in the exposition at scrape time, which is how an exploded label shows up. The bound
  is authored: an expression over the label domains, e.g. `symbols(30) * sides(2) * venues(1) = 60`, which is what
  `.paul/rules.yaml`'s `max_series_per_family` budget is checked against *before* a new symbol set runs. One field
  cannot do both jobs — an observed count cannot enforce a pre-run budget, and a declared bound cannot notice that a
  label took on a hundred values in production.
- `definition` is a measurement, not a code symbol: `sum(abs(q_i)) / max(sum(abs(q_i)), x_eff)`, never
  `s.book.Gross()`.
- A snapshot of the registry is archived per run with `git_sha` and `registry_sha256` (F1), so a tape resolves against
  the contract that produced it rather than today's.

## Verification

The schema lives in `.paul/schema/registry.schema.json`; a golden registry in `testdata/` is validated against it, and
`gen` on the golden input must reproduce it byte for byte. A row with a generated field that no source supplies, or an
authored field that `gen` overwrites, fails validation.
