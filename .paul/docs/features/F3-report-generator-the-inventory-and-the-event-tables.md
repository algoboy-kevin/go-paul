---
id: "F3"
title: "Report generator: the inventory and the event tables"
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

`paul report` renders the human tables into `.paul/docs/`: `INVENTORY.md` (every metric, in one section per stability
level) and `EVENTS.md` (the envelope and the type registry). Sections are named after the promise (`public`, `internal`,
`experimental`), never after a domain's layers — a `CORE.md` is meaningless to a CRM and a `STRATEGY.md` to a game.

`paul inventory --json` emits the same rows as one stable, versioned JSON object, so a notebook or a script reads the
registry directly instead of parsing Markdown.

Rendering is deterministic: the same registry produces byte-identical files, so a regenerated report is either a
no-op or a reviewable diff.

## Boundary

Does not edit the registry and does not decide a row's stability; it renders what the registry says. The
JSON export is a view of the registry, not a second contract: it carries no field the registry does not have.

## Acceptance

Running `report` twice leaves `git status` clean on the second run.
