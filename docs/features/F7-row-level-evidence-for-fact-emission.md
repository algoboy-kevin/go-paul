---
id: F7
title: "Row-level evidence for fact emission"
layer: "internal"
state: planned
needs: []
optional_needs: []
specs: [S5, S1]
requirements: [R12]
paths: [internal/evidence, internal/registry, internal/check, .paul/schema/evidence.manifest.schema.json, .paul/schema/registry.schema.json, cmd/paul, testdata]
blocked: false
body: ""
---

## Outcome

The manifest evidence shape gains an optional per-object `rows` block (`row_count`,
`ev` counts, `min_seq`, `max_seq`, `seq_gap_count`). `paul gen` records
`rows_observed`, `ev_observed` and `seq_gap_count` on the fact source with the
artefact's digest, and a fact home is `verified` only when rows were counted
(`row_count > 0`); `row_count: 0` is `missing`. check compares a fact row's declared
`ev` enum with the observed counts and reports `event.ev-unobserved` and
`event.ev-undeclared`.

## Boundary

Does not add a sixth evidence adapter (one store resolves to one adapter; the row
summary rides on the manifest shape the parquet/s3 evidence already uses). Does not
read Parquet or JSONL files — the operator's artefact is the input. Does not compare
`sample_rate` (the artefact carries no sampling fraction; deferred pending an owner
ruling). Does not turn `seq_gap_count` into a threshold or ratchet.
