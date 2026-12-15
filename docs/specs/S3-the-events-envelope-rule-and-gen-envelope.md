---
id: S3
title: "The events envelope rule and gen envelope proposal"
summary: "the envelope is project policy: rules.yaml ships it commented as an example, check refuses an unset envelope when a fact home exists, gen derives or accepts the project's own list without writing the rules file, and an external fact row may satisfy the envelope through a declared, verified mapping"
state: draft
requirements: [R10, R13]
needs: [S2]
paths: [".paul/rules.yaml", internal/check/rules.go, internal/check/check.go, internal/check/events.go, internal/report, cmd/paul/gen.go, testdata]
blocked: false
body: ""
---

## Contract

`.paul/rules.yaml` owns the fact envelope. paul ships no envelope of its own.

### The shipped rule set

- The shipped `.paul/rules.yaml` carries `events.required_envelope` only as a
  commented example. Copying the file leaves the key unset.
- The comment names the example as an illustration and both ways to get the project's
  own list: `paul gen --evidence ...` derives it, `paul gen --envelope k1,k2,...`
  states it.
- `events.required_envelope` stays mandatory where it is judged: a rules load accepts
  the unset key (so a repository with no fact home can keep the shipped file), and
  `check` refuses an estate that has a fact home while the key is unset.

### check

- An estate with at least one `shape: fact` row and `events.required_envelope` unset
  gets one failing violation:
  - code `event.envelope-unset`, row empty, subject `events.required_envelope`;
  - detail names the key, says the shipped value is an example paul does not impose,
    and gives both fixes: write the columns your recorder writes, or get the list
    from `paul gen`.
- An estate with no fact row raises no `event.envelope-unset` finding.
- `event.envelope-field` (R7.1) keeps its code, row, subject (the missing column) and
  exit semantics; its Rule and detail name the project's own
  `events.required_envelope` list from the loaded rule set, never a built-in list.
- `paul report` renders the event envelope table from the project's declared list,
  and says no envelope is declared when the key is unset; `docs/EVENTS.md` is
  regenerated to match (`paul report` then `git diff --exit-code` clean).

### External fact overrides (R13)

A fact type produced outside the project — an exchange connector's fill record, a venue's
tape — carries its own wire shape and cannot be reshaped here. Such a row may declare
`external: true` (S1) and the rule set may map the envelope fields it does not carry:

```yaml
events:
  required_envelope: [schema, run_id, seq, wall_ns, mono_ns]
  envelope_overrides:
    rec1_fills:
      wall_ns: ts_ns                        # a substitution: a column the row declares
      schema: { constant: "rec1.fills.v1" } # a constant the fact type guarantees
      mono_ns: { waived: "the venue stamps no monotonic clock" }
```

- The key maps a **row id** to envelope-field → mapping. `envelope_overrides` absent or
  empty states no overrides; a row it does not name is judged exactly as R7.1 judges it.
- A mapping is exactly one of: a bare string naming a column **the row's sources
  declare**; `{constant: "<value>"}`; `{waived: "<why>"}`. Exactly one: a value that is
  two of these, an object with an unknown key, or a value of another shape is a finding,
  not a coercion.
- Resolution order, per fact source and per envelope field: (1) the source declares the
  column — nothing to resolve, no notice; (2) the row is `external: true` and the field
  has a mapping — the mapping is applied and announced; (3) otherwise `event.envelope-field`
  as R7.1 states it, unchanged in code, row, subject, detail and fix.
- A substitution is verified, never assumed: the named column must be declared by the row's
  sources. A column that is not there is `event.envelope-override-invalid`, so a mapping
  that stops resolving re-fails instead of skipping the field.
- The same source column may satisfy at most one field per row: two fields mapped to one
  column is `event.envelope-override-invalid` on the field that repeats the column, naming
  the column and the field already using it, because one column cannot be two different
  envelope fields.
- Only an `external: true` row may be named. An override for a non-external row, or for a
  row the registry does not declare at all, is `event.envelope-override-invalid`: the check
  must not become a general escape hatch, and an override that names nothing is a policy
  nobody can review.
- A field named by an override must be in `events.required_envelope`. Overriding a field the
  project does not require states a mapping nothing consumes.
- A waiver carries a written reason: `{waived: ""}` (or whitespace) is
  `event.envelope-override-invalid`. The reason is printed on every run.
- A mapping that does not verify leaves one finding for its field and no
  `event.envelope-field` beside it: the fix is the mapping, not a column, and one defect
  with two fixes is two findings nobody can act on. A field with no mapping at all on an
  external row is `event.envelope-field`, exactly as R7.1 states it.
- A field written with no value at all (`wall_ns:` with nothing after it) decodes to no
  mapping and is `event.envelope-override-invalid`, never a silent empty waiver.
- Every applied mapping is a **notice**, never a silent pass, in text and under `notices`
  in `--json`:

      wall_ns <- ts_ns
      schema = "rec1.fills.v1"
      mono_ns waived: the venue stamps no monotonic clock

  The notice names the row as well as the field, and it is printed once per row, field and
  source the mapping was applied to.
- The finding is reported once per row and field, not once per column: the fix is one line
  of `.paul/rules.yaml` or one column of one row.

### gen: --envelope and derivation

- `paul gen --envelope k1,k2,...` states the envelope: a comma-separated list of
  column names, order preserved; a duplicate is an error naming the column.
- With `--envelope`, gen validates the list against this run's fact homes: each
  source of each `shape: fact` row whose store this run has evidence for must declare
  every listed column in its observed columns. A missing column is an error naming
  the row, the home's store, the missing column, and the columns the home reports.
- Without `--envelope`, gen derives a proposal whenever it observed a fact home: the
  intersection of the observed fact homes' declared column names, in the order of
  the fact row whose name sorts first. When it observed no fact home the run is
  silent about the envelope (an estate that declares no fact has none to state).
  The derivation is a proposal, never persisted.
- `--propose-envelope` asks for the derivation explicitly: with no observed fact
  home it is an error naming that there is no fact home to derive from and that
  `--envelope k1,k2,...` states the list instead (R10.5). `--envelope` and
  `--propose-envelope` together are refused: two answers to one question.
- The derivation reads each observed fact home's declared column list (the
  evidence result hands gen declared columns, not raw dump columns; gen already
  refuses a declared column the store does not report, so a proposal can never
  name a column check would refuse).
- Output: one line on gen's standard output in both modes (accepted `--envelope`,
  derived):

      gen: events.required_envelope: [schema, run_id, seq, wall_ns, mono_ns]

- gen never writes `.paul/rules.yaml`: the value is authored policy and the operator
  pastes the proposed line.

### Findings table

| code | row | subject | when |
|---|---|---|---|
| `event.envelope-unset` | — | `events.required_envelope` | estate has a fact home and the rule set states no envelope |
| `event.envelope-field` | fact row | the missing column | existing code (R7.1); Rule and detail name the project's declared list |
| `event.envelope-override-invalid` | the row the override names | the envelope field | the mapping cannot be verified: unknown row, row not `external: true`, field outside `required_envelope`, column no source declares, one column mapped twice, waiver with no reason, or a value that is not a substitution, a constant or a waiver |

### Exit codes

- gen: 0 proposal emitted, 1 unusable evidence or envelope, 2 usage.
- check: 0 no failing finding, 1 findings (including `event.envelope-unset`), 2 the
  rule set, schema or registry cannot be read.

### Not in this contract

- gen does not read a Go struct to infer the envelope; `--envelope` or the evidence
  answers it.
- No automatic rewrite of an existing `.paul/rules.yaml`.
- No override is inferred: a mapping is authored policy, and gen neither proposes nor
  writes `events.envelope_overrides`.
- No per-field escape hatch: an override that cannot be resolved fails
  `event.envelope-override-invalid` rather than passing the field silently, and a row
  whose shape is not `fact` cannot carry `external: true`.

## Verification

- A rules fixture with `events.required_envelope` commented out plus one fact row:
  check emits one `event.envelope-unset` finding naming the key and both fixes and
  the command exits 1.
- The same fixture with zero fact rows: check exits 0 with no envelope finding.
- gen over a fixture with two fact homes sharing `[schema, run_id, seq, wall_ns,
  mono_ns]`: stdout carries the proposal line with exactly those columns; the rules
  file's bytes are unchanged (hash compared before and after).
- gen `--envelope` with a column one fact home lacks: exit 1; message names the row,
  the home, the missing column and the home's columns.
- gen `--envelope` on a conforming fixture: exit 0; the proposal line carries the
  given list.
- gen with no fact home and no `--envelope`: exit 1 naming `--envelope`.
- A fixture external fact row whose missing envelope fields are all mapped: check exits 0
  with one notice per applied field (`wall_ns <- ts_ns`, `schema = "rec1.fills.v1"`,
  `mono_ns waived: …`) and the same notices under `notices` in `--json`.
- The same fixture with the substituted column dropped from the row's declared columns:
  check exits 1 with `event.envelope-override-invalid` for that field, so the mapping is
  verified rather than skipped.
- One fixture per invalid mapping (unknown row, non-external row, field outside the
  envelope, unknown column, one column mapped twice, empty waiver, a value of another
  shape): each exits 1 with `event.envelope-override-invalid` naming row, field and reason.
- A registry row carrying `external: true` survives a `paul gen` round trip and validates
  against `.paul/schema/registry.schema.json`; an `external: true` on a non-`fact` row is
  refused by the model.
- `go test -race ./...`, `gofmt -l .`, `go vet ./...`, `go build ./...`,
  `david validate`, `david check` all clean; `paul report` leaves `docs/INVENTORY.md`
  and `docs/EVENTS.md` unchanged in the committed tree.
