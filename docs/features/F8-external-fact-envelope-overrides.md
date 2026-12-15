---
id: F8
title: "External fact envelope overrides"
layer: "internal"
state: planned
needs: [F5]
optional_needs: []
specs: [S1, S3]
requirements: [R13]
paths: [".paul/schema/registry.schema.json", internal/registry, internal/check, cmd/paul, testdata]
blocked: false
body: ""
---

## Outcome

A registry row whose shape is `fact` may declare `external: true`, and
`.paul/rules.yaml` may map that row's envelope fields to something the row does carry:
a bare column name (a substitution), `{constant: "<value>"}`, or `{waived: "<why>"}`.
`check` resolves each mapping for a field the row's sources do not declare, passes the
envelope judgement for it, and prints a notice naming the row, the field and what
satisfied it (`wall_ns <- ts_ns`, `schema = "rec1.fills.v1"`, `mono_ns waived: <why>`),
also under `notices` in `--json`. A mapping that cannot be verified — an unknown row, a
row that is not `external: true`, a field outside `required_envelope`, a column no
source declares, a source column mapped twice, a waiver with no reason, or a value of
another shape — is `event.envelope-override-invalid`, naming row, field and reason. A
row with no overrides and every non-external row are judged exactly as before.

## Boundary

Does not weaken R7.1 for any row the project produces, and offers no per-field escape
hatch without a mapping. Does not change a recorder's wire shape, and does not write
`.paul/rules.yaml` (the mapping is authored policy). Does not infer an override from a
fact type's own declaration or from the evidence.
