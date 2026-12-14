---
id: "F2"
title: "Conformance checker with a ratchet"
layer: "internal"
state: "planned"
needs: []
optional_needs: []
specs: [S2]
requirements: [R2, R3, R7]
paths: [internal/check]
blocked: false
body: ""
---

## Outcome

`paul check` compares the registry against the source and the exposition and fails on drift: a descriptor with no row,
a row with no descriptor, a public row that carries a word the project forbids, or that shares a producer group with an experimental one, a unit or label that breaks the rules, a
cardinality over budget, and an event payload that breaks the envelope — plus an absent series whose authored status
is not `idle`, and any growth in the dead count.

`--diff <rev>` is the ratchet: violations present at the merge base are reported as grandfathered and do not fail the
gate, so an existing estate can be adopted instead of being blocked on day one.

Dead rows are the exception and are never grandfathered silently: every run prints `dead_count`, and
`fail_on_dead_delta` makes it a one-way ratchet that may only fall. A backlog that is published can be paid down; one
that is grandfathered becomes invisible, and an absent series a consumer still trusts is the failure this tool exists
to catch.

## Boundary

Does not fix anything and does not write the registry. Read-only, exit code is the verdict.

## Acceptance

Against an estate with three known violations and no change, `check --diff origin/development` exits 0 and lists them;
introducing a fourth exits 1 and names only the new one.
