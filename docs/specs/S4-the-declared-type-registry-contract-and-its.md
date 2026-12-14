---
id: S4
title: "The declared type registry contract and its check findings"
summary: "check --type-registry reads a JSON type registry (schema, typed columns, closed ev enum per type) and enforces require_declared_type over every fact row; without the flag the 0.1.0 notice stands"
state: draft
requirements: [R11]
needs: [S1]
paths: [.paul/schema/type-registry.schema.json, internal/check, cmd/paul/check.go]
blocked: false
body: ""
---

## Contract

A declared type registry is an input to `paul check`, never a product of paul.

### Invocation

    paul check --type-registry <path>

- Without `--type-registry`: unchanged from 0.1.0. With
  `rules.events.require_declared_type: true`, check emits today's notice that the
  rule is not enforced in v0.1.0 and R7.2 has no artifact, and raises no
  type-registry finding.
- With `--type-registry`: the file is read and validated; a malformed file is a
  config error naming the path, the entry and the fix. When `require_declared_type` is
  false the rule is off and no finding is raised.
- Exit-code note (PD-19 review, 2026-12-14): the landed binary exits 1 for every
  error because `cmd/paul/main.go` maps all errors to `os.Exit(1)`; the config-error
  message is correct and the 0/1/2 split is tracked as issue #28 / card PD-21. This
  spec's contract (and S3's) asks for exit 2 on a config error; PD-21 makes the
  binary honour it.

### The file shape

`.paul/schema/type-registry.schema.json` documents the file. Decoding is strict, as
every other evidence shape: an unknown key is an error.

```json
{
  "types": [
    {
      "type": "R1",
      "schema": "rec1.orders.v1",
      "columns": [
        {"name": "schema", "type": "string"},
        {"name": "run_id", "type": "string"},
        {"name": "seq", "type": "int64"}
      ],
      "ev": ["intent_place", "result"]
    }
  ]
}
```

- `types`: non-empty array. Each entry's `schema` is a non-empty string, unique in
  the file; a duplicate is a config error naming both entries.
- `type`: optional label (the recorder's type id, e.g. `R1`); display only.
- `columns`: optional typed list in the registry's `{name, type}` column shape;
  `type` is one of the registry's Parquet column types (`int64`, `float64`,
  `string`, `bool`).
- `ev`: optional list of non-empty unique strings: the closed enum of the fact's
  `ev` column.

### What check enforces, per fact row

For every registry row whose `shape` is `fact`:

1. the row's authored `schema` (S1) must be present: absent gives
   `event.schema-missing`;
2. the schema must name a registry entry: absent gives `event.undeclared-type`;
3. for each source that declares `columns`, every column name must appear in the
   entry's `columns` when the entry states them: otherwise `event.column-undeclared`;
4. the row's authored `ev` list must equal the entry's `ev` list as sets (one side
   absent or empty while the other is non-empty is a mismatch): otherwise
   `event.ev-mismatch`.

Rows whose shape is not `fact` are not judged by this registry.

### Findings table

| code | row | subject | when |
|---|---|---|---|
| `event.schema-missing` | fact row | — | registry supplied, require_declared_type true, row has no `schema` |
| `event.undeclared-type` | fact row | the schema | row's schema has no entry in the registry |
| `event.column-undeclared` | fact row | the column | declared column not in the type entry's columns |
| `event.ev-mismatch` | fact row | the schema | row's `ev` enum differs from the entry's `ev` enum |

Every finding is a failing violation (never a notice); each detail names both sides
of the disagreement and the fix (the row or the type registry).

### The notice's retirement

With `--type-registry` supplied and `require_declared_type` true, the 0.1.0 notice
("rules.events.require_declared_type is not enforced in v0.1.0") is not emitted:
the rule is enforced. Without the flag the notice is emitted unchanged.

## Verification

- Fact row whose schema is in the registry and whose columns and `ev` match the
  entry: check exits 0 with no notice and no type finding.
- Unknown schema: `event.undeclared-type`, exit 1.
- Fact row without `schema`: `event.schema-missing`, exit 1.
- Declared column absent from the entry: `event.column-undeclared` naming the column
  and schema.
- Declared `ev: [a, b]` against an entry `ev: [a, b, c]`: `event.ev-mismatch` naming
  both sets, exit 1.
- Duplicate `schema` entries in the file: config error exit 2 naming both.
- No `--type-registry`: today's notice emitted, exit code unchanged.
- One table-driven case built from go-mm-driver's rec1 registry shape (R1 with 10 ev
  values, R8 with 4).
