---
id: F5
title: "Events rule envelope is an example and gen proposes the project envelope"
layer: "internal"
state: planned
needs: []
optional_needs: []
specs: [S3]
requirements: [R10]
paths: [".paul/rules.yaml", internal/check/rules.go, internal/check/events.go, internal/report, cmd/paul/gen.go, docs/EVENTS.md]
blocked: false
body: ""
---

## Outcome

`.paul/rules.yaml` ships `events.required_envelope` as a commented example, not a live
default. A project copying the rule set either writes the columns its recorder writes
or asks `paul gen` for them: `gen --evidence ...` derives the line (the columns every
fact home shares) and `gen --envelope k1,k2,...` validates an operator-stated list.
check emits `event.envelope-unset` when an estate has a fact home and the rule set
states no envelope, and `event.envelope-field` names the project's own declared list.
`paul report` renders the envelope table from the project's list (or says none is
declared) and `docs/EVENTS.md` is regenerated.

## Boundary

Does not write `.paul/rules.yaml` (authored policy: gen proposes, the operator pastes).
Does not infer an envelope from Go structs. Does not reshape a recorder. Does not
change R7's requirement that every fact home carry every envelope column.
