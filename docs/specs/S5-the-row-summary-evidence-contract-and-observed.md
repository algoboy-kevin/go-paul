---
id: S5
title: "The row-summary evidence contract and observed fact fields"
summary: "the manifest evidence shape gains an optional per-object rows block; the registry records rows_observed, ev_observed and seq_gap_count; gen verifies a fact only when rows were counted and check compares the declared ev enum with the counts"
state: draft
requirements: [R12]
needs: [S1]
paths: [".paul/schema/evidence.manifest.schema.json", ".paul/schema/registry.schema.json", internal/evidence, internal/registry, internal/check, cmd/paul]
blocked: false
body: ""
---

## Contract

A fact's existence comes from rows, not from a schema. The evidence shape carries an
optional row summary; the registry records what was observed; check compares the
declared enum with the counts.

### Evidence shape: manifest (`.paul/schema/evidence.manifest.schema.json`)

The manifest evidence shape (`--evidence s3=<file>` or `--evidence parquet=<file>`,
adapter `manifest`) gains one optional per-object block. A sixth adapter is not added:
`evidence.resolve` maps a store name to exactly one adapter
(`internal/evidence/evidence.go`), and manifest already serves parquet and s3.

Each object may carry:

```json
{
  "path": "s3://bucket/rec1/orders/",
  "columns": {"schema": "string", "seq": "int64"},
  "rows": {
    "row_count": 1000,
    "ev": {"intent_place": 100, "result": 900},
    "min_seq": 1,
    "max_seq": 1000,
    "seq_gap_count": 0
  }
}
```

- `rows.row_count`: required integer >= 0 once `rows` is present.
- `rows.ev`: optional object of value -> integer >= 0 (the closed enum observed; a
  declared value with zero rows may be omitted or 0).
- `rows.min_seq`, `rows.max_seq`, `rows.seq_gap_count`: optional integers >= 0.
- An unknown key inside `rows` is a config error naming the object path and the key.

### Registry fields (S1 amended)

Row half, authored (fact rows only; validate refuses them on a non-fact row):

| field | type | meaning |
|---|---|---|
| `schema` | string | the fact type's schema identifier, e.g. `rec1.orders.v1` |
| `ev` | list of string | the closed set of values of the fact's `ev` column |

Source half, generated (written by gen; absent when the run had no row summary):

| field | type | meaning |
|---|---|---|
| `rows_observed` | int | rows the row summary counted for this home |
| `ev_observed` | object value -> int | rows per observed `ev` value (keys sorted in JSON) |
| `seq_gap_count` | int | gaps the row summary reported for this home |

`schema_version` stays 2: the members are additive and no existing field changes
shape.

### gen: merge and verdict

- A fact home whose evidence carries a `rows` block records `rows_observed`,
  `ev_observed`, `seq_gap_count`, `verdict`, `verdict_as_of` and `evidence_run_id`
  (the manifest artefact digest: the same run identity the prometheus reading writes).
- `row_count > 0` gives `verdict: verified`; `row_count == 0` gives `verdict: missing`
  (something looked and counted nothing).
- No `rows` block keeps the 0.1.0 behaviour: columns from the listing, verdict as
  today; `rows_observed`, `ev_observed` and `seq_gap_count` absent.

### check: declared enum vs observed counts

Judged only when the row declares `ev` and at least one of its homes records
`ev_observed`:

- a declared value whose observed count is absent or 0 gives `event.ev-unobserved`,
  row = the fact, subject = the value;
- an observed value not in the declared list gives `event.ev-undeclared`, row = the
  fact, subject = the value.

Each home that records `ev_observed` is judged on its own counts against the row's declared
enum, so a finding names the home's store and a value one home never counted is reported even
when a sibling home observed it (ruling 2026-12-14, parent review of PD-18). When the row declares `ev` but no home records `ev_observed`, no ev finding is
raised: silence is not evidence (R5.4). `seq_gap_count` is recorded, not judged in
this release.

### Multi-object homes (ruling 2026-12-14, parent review of PD-17)

A home is a set of objects (partitions), so its row summary is folded from the objects of that
home: `row_count` and `ev` counts sum, `seq_gap_count` sums, and `min_seq`/`max_seq` span the
union. A listing where only some objects of one home carry a `rows` block is refused, naming both
objects: a partial sum written as the home's row count is a guess, not a reading. A `rows` block on
a home whose row is not a `fact` stops the run, naming the row, the source and the shape.
`min_seq` and `max_seq` are parsed and validated but not written to the registry (S1 names three
generated fields); `seq_gap_count` is written only when the artefact reported it.

### Out of scope

- `sample_rate` comparison: the row summary carries no sampling fraction; an owner
  ruling on a producer-side field is needed before check can compare it.
- A `seq_gap_count` threshold or ratchet.
- A sixth evidence adapter (a rows-only artefact keyed by store name).

## Verification

- gen over a fact manifest carrying `rows` with `row_count: 1000`: the registry row
  shows `rows_observed: 1000`, `ev_observed`, `seq_gap_count`, `verdict: verified`,
  and `evidence_run_id` equal to the manifest digest; the same manifest with no
  `rows` writes none of the three fields.
- gen with `row_count: 0`: the source is `verdict: missing`.
- check: declared `ev: [a, b]` with `ev_observed: {a: 5}` gives one
  `event.ev-unobserved` naming `b`; `ev_observed: {a: 5, c: 1}` gives one
  `event.ev-undeclared` naming `c`; no `ev_observed` gives no ev finding.
- The seven contract fixtures (`testdata/contracts/*/`) still parse.
- `gofmt -l .`, `go vet ./...`, `go build ./...`, `go test -race ./...`,
  `david validate`, `david check` all clean.
