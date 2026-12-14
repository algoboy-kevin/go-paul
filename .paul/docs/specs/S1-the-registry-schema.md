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

One JSON object per data point, keyed by name, holding:

| group | fields | written by |
|---|---|---|
| generated | `type`, `unit`, `labels`, `cardinality`, `producer` | `paul gen`, every run |
| authored | `tier`, `definition`, `consumer`, `owner`, `status` | a human, never overwritten |

`status` is one of `exists`, `dead`, `proposed`. `tier` is `0`..`3`. `definition` is a measurement, not a code symbol:
`sum(abs(q_i)) / max(sum(abs(q_i)), x_eff)`, never `s.book.Gross()`.

## Verification

The schema lives in `.paul/schema/registry.schema.json`; a golden registry in `testdata/` is validated against it, and
`gen` on the golden input must reproduce it byte for byte.
