---
id: F6
title: "Declared type registry enforced by require_declared_type"
layer: "internal"
state: planned
needs: []
optional_needs: []
specs: [S4, S1]
requirements: [R11]
paths: [internal/check, internal/registry, cmd/paul/check.go, .paul/schema/type-registry.schema.json]
blocked: false
body: ""
---

## Outcome

`paul check --type-registry <path>` reads a declared type registry (per type: schema
string, declared typed columns, closed ev enum — the rec1 `TypeSpec` shape) and
enforces `rules.events.require_declared_type`: every fact row must name a declared
schema (`event.schema-missing`, `event.undeclared-type`), its declared columns must
come from the type entry (`event.column-undeclared`), and its authored `ev` enum must
equal the entry's enum (`event.ev-mismatch`, a failing violation). With the registry
supplied the 0.1.0 "not enforced" notice is not emitted.

## Boundary

Does not read a Go source tree for type registries (the JSON file is the input).
Does not validate the type registry against a store. Does not enforce anything when
`require_declared_type` is false. Does not remove the no-registry notice path.
