---
id: F4
title: "Registry diff: what appeared, vanished or changed meaning"
layer: "internal"
state: "planned"
needs: []
optional_needs: []
specs: [S1]
requirements: [R8]
paths: [internal/diff]
blocked: false
body: ""
---

## Outcome

`paul diff <revA> [<revB>]` compares two registry revisions and prints one classification per data point: appeared,
vanished, unit-changed, type-changed, stability-changed or unchanged. `--json` emits the same classification for a notebook;
`--strict` turns a removal, a type change or a unit change into a failure.

This is the answer to the question a data scientist actually asks — *why does this tape disagree with the documents?* —
without reading a diff of every changed hunk in `registry.json`.

## Boundary

Does not read the code or the exposition: it compares two committed registries, so it works on a revision from last
month with no checkout of the code that produced it.

## Acceptance

Between two tagged revisions of a real repository, `diff` must classify a never-emitted family as `unchanged` (absent
then, absent now) rather than confusing it with a removal, and must classify a renamed series as `vanished` plus
`appeared`. Phased 0.3.0 (PM ruling 2026-12-14, owner delegated): 0.2.0 is the events-evidence wave (R10-R12).