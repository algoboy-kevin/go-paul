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

`paul inventory --json` emits the same rows as one stable, versioned JSON object, so a notebook or a script reads the
registry directly instead of parsing Markdown.

Rendering is deterministic: the same registry produces byte-identical files, so a regenerated report is either a
no-op or a reviewable diff.

## Boundary

Does not edit the registry and does not decide what belongs in which tier; it renders what the registry says. The
JSON export is a view of the registry, not a second contract: it carries no field the registry does not have.

## Acceptance

Running `report` twice leaves `git status` clean on the second run.
