---
id: S3
title: "The events envelope rule and gen envelope proposal"
summary: "the envelope is project policy: rules.yaml ships it commented as an example, check refuses an unset envelope when a fact home exists, and gen derives or accepts the project's own list without writing the rules file"
state: draft
requirements: [R10]
needs: [S2]
paths: [".paul/rules.yaml", internal/check/rules.go, internal/check/events.go, internal/report, cmd/paul/gen.go]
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

### Exit codes

- gen: 0 proposal emitted, 1 unusable evidence or envelope, 2 usage.
- check: 0 no failing finding, 1 findings (including `event.envelope-unset`), 2 the
  rule set, schema or registry cannot be read.

### Not in this contract

- gen does not read a Go struct to infer the envelope; `--envelope` or the evidence
  answers it.
- No automatic rewrite of an existing `.paul/rules.yaml`.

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
- `go test -race ./...`, `gofmt -l .`, `go vet ./...`, `go build ./...`,
  `david validate`, `david check` all clean; `paul report` leaves `docs/INVENTORY.md`
  and `docs/EVENTS.md` unchanged in the committed tree.
