---
id: "F3"
title: "Report generator: CORE, STRATEGY and EVENTS from the registry"
layer: "internal"
state: "planned"
needs: []
optional_needs: []
specs: [S1]
requirements: [R6]
paths: [internal/report]
blocked: false
body: ""
---

## Outcome

`paul report` renders the human tables into `.paul/docs/`: `CORE.md` (tier 0 and 1, the strategy-agnostic estate),
`STRATEGY.md` (tier 2, one section per family) and `EVENTS.md` (tier 3, the envelope and the type registry).

Rendering is deterministic: the same registry produces byte-identical files, so a regenerated report is either a
no-op or a reviewable diff.

## Boundary

Does not edit the registry and does not decide what belongs in which tier; it renders what the registry says.

## Acceptance

Running `report` twice leaves `git status` clean on the second run.
