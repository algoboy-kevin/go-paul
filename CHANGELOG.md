# Changelog

All notable changes to `paul`. Versions are `MAJOR.MINOR.PATCH`.

## 0.2.2 — external facts satisfy the envelope by a declared mapping

Scope: GitHub issue #37, R13/F8/S3. Phased `0.2.2` by owner ruling on 2026-12-15 — a patch that
carries a new requirement is an explicit, recorded exception to `MAJOR.MINOR.PATCH` here (commit
`d6b13e4`); the alternative was holding the fix to 0.3.0, where it does not belong.

### Features
- R13 / F8 / S3: a `shape: fact` row may declare `external: true` — a fact type produced outside
  this project whose wire shape cannot be reshaped here. `events.envelope_overrides` then maps each
  envelope field the row does not carry to a column it does declare, to `{constant: "…"}`, or to
  `{waived: "why"}`; `check` verifies every mapping against the row and its sources, passes the
  field it resolves, and prints one notice per applied mapping (`wall_ns <- ts_ns`,
  `schema = "rec1.fills.v1"`, `mono_ns waived: …`) in text and under `notices` in `--json`. An
  unverifiable mapping — unknown row, row not `external: true`, field outside `required_envelope`,
  column no source declares, one column mapped twice, waiver without a reason, value of another
  shape — is `event.envelope-override-invalid` naming row, field and reason. R7.1 is unchanged for
  every non-external row and for every row with no overrides (issue #37; PR #38 `805b5b5`, wave
  PR #39 `b29e084`).

### Notes
- Adoption in go-mm-driver (`rec1_fills`: `external: true`, the overrides block, retiring the
  five-finding ratchet) is tracked as go-mm-driver#53 and lands on this release.
- 0.3.0 is unchanged: R8/F4 (`paul diff`) remains its first planned item.
- No behaviour changes in this release beyond the new mapping; `paul check` on an estate with no
  external rows or no overrides produces the same findings and notices as `v0.2.1`.

## 0.2.1 — `paul check` reports flag and argument errors

### Fixes
- PD-22 (issue #31): `paul check --bogus` and `paul check extra` exited 2 silently because `SilenceErrors`
  swallowed the cobra error raised before `RunE`; both now print the error on stderr and still exit 2,
  while a failing verdict stays report-only with no duplicate `Error:` line (PR #34, commit `d336c14`).

### Notes
- Docs: README opening reframed as lean, auditable and contractually correct; Status and install pin
  updated to `v0.2.1`; the `diff` note names 0.3.0 (PD-24, commit `15b9bb3`).

## 0.2.0 — events evidence and the declared type registry

Scope: GitHub issues #22, #23 and #24, phased `0.2.0` in the product model (R10/F5/S3,
R11/F6/S4, R12/F7/S5), plus issue #28 (CLI exit codes).

### Features
- R12 / F7 / S5 — row-level fact evidence: the manifest evidence shape gains an optional per-object
  `rows` block; the registry records `rows_observed`, `ev_observed`, `seq_gap_count`; a fact home is
  `verified` only when rows were counted (issue #22; PR #25 `ede64d8`, PR #26 `04d4a70`).
- R11 / F6 / S4 — `paul check --type-registry` enforces `require_declared_type` against a declared
  type registry (schema, typed columns, closed ev enum) and retires the 0.1.0 notice when supplied
  (issue #23; PR #27 `8a2da01`).
- R10 / F5 / S3 — `.paul/rules.yaml` ships `events.required_envelope` as a commented example;
  `paul gen` derives the project's envelope from fact-home evidence or validates `--envelope`;
  check refuses an unset envelope when a fact home exists (issue #24; PR #29 `d3bee75`).

### Fixes
- cli: exit 2 for usage and configuration errors, as the root help promised — `cmd/paul/main.go`
  exited 1 for every error (issue #28; PD-21, PR #30 `0dfca82`).

### In scope not yet landed
- `sample_rate` compared against observed rows: the row summary carries no sampling fraction; needs
  an owner ruling on a producer-side field.
- `seq_gap_count` as a failure threshold: recorded only in 0.2.0.

### Known issues at cut
- PD-22 (issue #31): `paul check --bogus` / `paul check extra` exit 2 silently (SilenceErrors hides
  the cobra error). Card open, gated behind this release.

### Notes
- R8 / F4 (`paul diff`, the semantic diff) was phased `0.2.0` before this wave and is NOT part of
  0.2.0's scope: re-phased to `0.3.0` (PM ruling 2026-12-14, owner delegated), criteria unchanged.

## 0.1.1 — `paul version` tells the truth on an installed build

`go install github.com/algoboy-kevin/go-paul/cmd/paul@v0.1.0` produced a binary that answered `0.0.0-dev` to
`paul version`: only the GoReleaser build stamps the version, and the go command's own module version was ignored.

`version.String` now falls back to the module version the toolchain recorded in the binary before it reports the
development value, so a tagged `go install` says the tag it was installed from, a working-tree build still says
`0.0.0-dev` (or `+dirty`), and a release build keeps its stamp.

## 0.1.0

First release. A static CLI that keeps a service's telemetry and a committed registry in step, scored against seven
unrelated domains (market making, CRM, SaaS, social feed, multiplayer game, payments, IoT, batch pipeline) so no single
project's vocabulary shapes the model.

**The contract.** `.paul/registry.json` holds one row per data point: a row half (`shape`, `stability`, `unit`,
`definition`, `consumer`, `owner`, `status`, `aggregation`, `window`, `sample_rate`, `retention`, `row_estimated`) and a
source half per physical home (`store`, `locator`, `role`, `unit_scale`, `cardinality_bound`, plus the generated
`type`/`labels`/`series_observed`/`columns`/`verdict`/`verdict_as_of`/`evidence_run_id`). Exactly one `primary` source
per row; every source shares the row's shape. `gen` never writes an authored field.

**Verdicts have three values.** `verified` (an evidence adapter looked and found it), `declared` (nobody could look) and
`missing` (an adapter looked and it was not there). `declared` is never reported as `missing`: nobody looked is not the
same as looked and gone.

**Commands.** `gen` writes the registry from Go source plus evidence dumps; `check` fails on drift, stability
dependencies, budgets, dead rows and naming; `report` renders `docs/INVENTORY.md` and `docs/EVENTS.md`; `inventory`
emits the catalog as JSON and per-store coverage.

**Evidence.** Four file-based adapters — `prometheus` (a saved `/metrics`), `catalog` (a table catalogue dump),
`manifest` (an object-store listing), `topics` (a Kafka topic listing). No driver, no connection, no network at runtime.

**Static extraction.** The Go extractor follows a literal slice, a map-literal key set, a cross-file table and a
label list held in a variable; everything genuinely dynamic refuses with `file:line` instead of guessing. Two authored
escape hatches cover what a static read cannot: `naming.dynamic_names` for a name (and now its label set), and
`family: dynamic` where only the evidence can name the families a construction registers at run time. Every exemption
is counted and printed on every run, and a stale entry is an error.

**Coverage.** A run reports what its evidence could even speak to, so a narrow artefact cannot read as a dead estate,
and the dead-row ratchet only counts rows the artefact reached.

**CI.** Four jobs: the Go gates plus `david validate`/`check`, paul running on its own repository (check, report
freshness, the seven contract fixtures), the race detector, and a wave acceptance gate that refuses any branch other
than `wave/*` from merging into `development` and runs `david gate --phase`.

Known gaps, stated rather than hidden: `diff` (what appeared, vanished or changed unit/type/stability between two
registry revisions) is 0.2.0; `R7.2` is waived because a `fact` row is its own declared type, so there is no event-type
registry to disagree with, and `check` prints a notice saying so on every run; pointing paul at a new repository
produces a large first `check`, because the registry is half generated and half authored.

## 0.1.0 — evidence coverage, so a narrow artefact is not a dead estate

A run whose artefact holds one package of a service and not the rest wrote `18 verified, 67 missing`, and a reader
concluded the estate was dead. Those rows were not dead: the capture never reached them. `gen`, `inventory --json`
and `check` now report **coverage** beside the verdicts, and the dead-row machinery only counts rows the artefact
demonstrably reached.

- Coverage per store is `rows inside the artefact's span / rows that name the store`. A row is inside the span when
  the store showed it, when another family declared at the same producer position was shown (an artefact that reports
  one family from `metrics/portfolio.go` has shown it reaches that file), or when the row carries no producer position
  at all — nothing then says which file the evidence should have reached. It is arithmetic on what the run already
  knows: no new rule key, and per-row verdicts are unchanged.
- `gen`'s per-store line now prints `N verified, M missing of T rows`, and adds
  `this artefact covered K (P%): the rest are missing because the evidence is narrow, not because they stopped
  emitting` whenever K < T. A store no adapter ran for keeps the old `declared` line.
- `inventory --json --by-store` carries `covered` and `not_covered` per store beside `verified`, `declared` and
  `missing`.
- `check` counts an absent row the artefact never reached as `scoped_count` and prints the store's coverage with it,
  instead of failing it as a dead row; `dead_count` and its ratchet are computed from the rows inside the span, so a
  narrow run cannot move the count.
- `family: dynamic`: an unexercised deferral is stale only when the artefact demonstrably reaches the site. A capture
  that never reached it leaves the entry **deferred-unexercised** — printed with the run's coverage, counted in the
  run summary and carried in `check --json` — while the anti-rot refusal still fires when the evidence reached the
  site and named nothing.
- Fixtures: `testdata/coverage-partial/` (an artefact covering 2 of 5 declared rows) and `testdata/coverage-full/`
  (5 of 5); `testdata/family-dynamic-narrow/` with `family-dynamic-narrow.prom` (the artefact never reaches the site)
  and `family-dynamic-narrow-wide.prom` (it does).

## Unreleased (0.1.0) — a family set the evidence names: `family: dynamic`

`naming.dynamic_names` can now defer the family names themselves, not only their label set. An entry whose
construction builds the families at run time writes `family: dynamic`, and the evidence artefact is the only thing
that names them — so the registry stops carrying a family nobody can prove. go-mm-driver's strategy collector
(`metrics/strategy.go:106`, a `NewDesc(sp.Name, …)` in a loop over profiles) is that shape, and the name the previous
entry had to invent for it was exactly the row this removes.

- `family:` takes the existing full metric family name or the literal word `dynamic`. A deferred entry may carry
  `labels:` or not — the evidence states the names and the set both, so neither is required.
- Paul emits no row for a deferred site. `gen` records the site and attributes every family the evidence reports for
  that store that no declaration (parsed, or another `dynamic_names` entry) claims: each becomes its own row with
  `producer: hand:<file>:<line>`, `labels` from the exposition, its reported type and series count, and the site's
  package as `producer_group`. Every run prints `gen: N families attributed to dynamic sites` beside the hand-resolved
  count; the two answer different questions — one counts names a human wrote, the other names an artefact did.
- Two deferred sites for one store are refused, naming every `file:line`: the evidence says a family exists and never
  which construction built it, and picking one would put a name under a site that does not build it. A deferred site
  that receives nothing is refused too, in a complete view — no unclaimed evidence family, or every family it could
  have named already declared — because an exemption that names nothing is the same rot as a stale one. A position
  that names one family and defers the rest is refused, and a deferred entry pointing at a name paul can read is a
  stale entry like any other.
- Unlisted positions still refuse with the same `file:line`, and an explicit `family: <name>` entry behaves exactly as
  it did: only a site nobody could name has changed.
- `testdata/family-dynamic/` (one `NewDesc` taking `p.name` and `p.labels`, with a static counter as the control) and
  `testdata/family-dynamic-ambiguous/` (two such sites in one package) are the fixtures;
  `testdata/exposition/family-dynamic.prom` and `family-dynamic-claimed.prom` are the evidence that names two
  unclaimed families and none.
- Measured on `go-mm-driver` at `a77dd1c`, whole tree, one `family: dynamic` entry at `metrics/strategy.go:106`:
  **196 rows**, **0** names resolved by hand, **2 families attributed to dynamic sites** (both
  `hand:metrics/strategy.go:106`, labels and series from the exposition). Run against the checked-in golden, which
  shows no strategy family, the same entry refuses and names the site — so nothing is written until an artefact names
  the family.

## Unreleased (0.1.0) — a dynamic name's label set: authored or evidence-decided

`naming.dynamic_names` now states a label set, so a construction whose name *and* labels are built at run time can be
catalogued. go-mm-driver's last refusal — the strategy collector at `metrics/strategy.go:106` — was exactly that shape.

- An entry may carry `labels:`, and it takes two forms. A list (`labels: [symbol, venue]`) is the set the construction
  uses, in that order, standing in for a literal paul cannot read; a label named twice, an empty name and a name that is
  not a label name are errors that name the offending label. The literal word `labels: dynamic` says the set varies by
  the profile that supplies the name: the declaration then contributes no labels, the *evidence* states them, and a
  family no evidence speaks about keeps none.
- A deferred set is never quietly an empty one. `gen` prints `N families with evidence-decided labels` beside the
  hand-resolved count on every run, a deferred row keeps `producer: hand:file:line`, and `check` reports
  `naming.unknown-labels` by row for a deferred family whose label set nothing established — so a gap in the evidence
  cannot be read as a family that has no labels.
- An entry that states no `labels` changes nothing: the declaration's own list is still the only statement of the set,
  and a list paul cannot read still refuses with the same `file:line`. The exemption is per fact, not per position.
- `testdata/dynamic-labels/` is the fixture (one `NewDesc` taking `p.name` and `p.labels`) with
  `testdata/exposition/dynamic-labels.prom` as the evidence that establishes two of its three families.
- Measured on `go-mm-driver` at `a77dd1c`, whole tree: `paul gen --lang go --root …/go-mm-driver` now writes a registry
  — **196 rows**, **2** names resolved by hand, **1** family with evidence-decided labels. With the strategy series in
  the exposition, the deferred family's row carries the labels the store reported (`side, symbol, venue`, verified);
  without it the row keeps none and `check` reports it.

## Unreleased (0.1.0) — label lists held in a literal variable

`paul gen` now follows the same one level of indirection for a label list that it already follows for a name: a list
held in a variable whose initialiser is a literal slice is read, so go-mm-driver's label refusals stop stopping the
run.

- `lbl := []string{"symbol", "venue"}` handed to `NewDesc("mm_position", help, lbl, nil)` resolves to those labels in
  source order, in the spread (`lbl...`) form too, and for the `NewCounterVec`/`NewGaugeVec`-style constructors. The
  variable may be a local written once (`:=` or `var`), a package-level var, or a package-level var declared in another
  file of the package. Each row's `producer` is still the constructor's `file:line`, never the variable's.
- The list is followed only where the facts are in the file. A slice built by a call (`append(base, "x")`), a local
  reassigned anywhere in the same function — even after the use —, a package-level literal the package appends to or
  passes as a parameter, a package var assigned from a call, and a list received as a parameter keep failing with the
  same `file:line`: in each of those today's literal is not what the process registers.
- A label named twice in one list is an error that names the label. Prometheus refuses such a descriptor at
  registration, so the family would be a row whose series can never exist.
- `testdata/labels/` is the fixture (local `:=`, local `var`, cross-file package list, `lbl...`) and
  `testdata/labels-dynamic/` holds the five refusal shapes. `testdata/unresolved/`'s label list is now a package
  literal its `init` appends to, so that fixture still refuses a label list.
- Measured on `go-mm-driver` at `a77dd1c`: 36 refusals become one — the dynamic name at `metrics/strategy.go:106`.
  That declaration's own labels are built by `make`+`append` at run time and still refuse, so exempting its name
  through `naming.dynamic_names` surfaces a label refusal at the same line rather than producing the row.

## Unreleased (0.1.0) — names built from literal tables

`paul gen` now follows one level of static indirection: a name a loop builds from a package-level table of string
literals is read — one family per element — instead of stopping the run.

- `for _, n := range Names`, `for name := range map[string]string{...}` and `"pfx_" + n` over such a table resolve when
  the table is a package-level `var` whose every element (or key) is a static string: a literal or a package const. The
  table may live in another file of the same package. Each row's `producer` is still the construction site, `file:line`.
- The table is followed only where the facts are in the file. A slice built by a call, holding one element paul cannot
  read, assigned to or appended to anywhere in the package, or shadowed by a parameter of the same name keeps failing
  with `file:line`: in each of those today's literal is not what the process registers.
- A family is a name, not an iteration: a table holding the same name twice builds one row.
- `testdata/ranged/` is the fixture (table element, literal prefix, map keys, cross-file table, duplicate element) and
  `testdata/ranged-dynamic/` holds the four refusal shapes. `testdata/dynamic/`'s table now carries one computed key, so
  the allowlist fixture stays a name paul cannot read.
- Measured on `go-mm-driver` at `a77dd1c`: 89 families resolved where six declarations used to refuse the whole run
  (67 in `signals/`, 22 in `metrics/operations.go`). The declaration over runtime strategy profiles
  (`metrics/strategy.go:106`) is still refused, and the 35 variable-held label lists in `metrics/collector.go` are a
  separate gap.

## Unreleased (0.1.0) — dynamic names: an authored allowlist

`paul gen` can now catalogue a real codebase whose metric names are assembled at run time. A name paul cannot read is
still an error — it never guesses — but a human can declare that exact construction in `.paul/rules.yaml`, and the row
says so.

- `naming.dynamic_names` in the rule set is an authored list of `{file, line, family, why}` entries. Each vouches for
  one construction (`file:line`, the position the unresolved-name error already prints) and names the family it builds.
  Several families at one position are several entries: a loop over a table of names builds them all at one
  construction, and each name is one row. Every entry needs its `why`; an exemption without a justification is a
  comment nobody can review.
- An exempted row carries `producer: hand:file:line` instead of `file:line`, and the schema's `producer` pattern is
  widened to accept exactly those two shapes. The prefix is not formatting: `file:line` is a declaration paul parsed
  and `hand:file:line` is a name a human vouched for, and it is the only thing a reader of the committed registry has
  to tell them apart. It is never stripped from a report (S1).
- A hand-declared family is the **full** metric name and is used exactly as written; namespace and subsystem are not
  prefixed onto it. An entry that omits the namespace a declaration really applies stops the run and says which prefix
  the position builds, because the alternative is a row for a family no store ever shows.
- Every run prints `N names resolved by hand`, next to the row count, whether or not the number is zero — like
  `check`'s `idle_count`, so the exemption cannot grow quietly.
- An entry the source no longer matches is an **error**, not a silent pass: the code moved, the name became static, the
  file is not in the tree paul reads, or the entry is a typo. The message names the entry and says which of those it
  is, so the allowlist cannot rot into fiction.
- The unresolved-name error now names a remedy that works — write the name as a literal or a constant, or list the
  position under `naming.dynamic_names`. It no longer promises that hand-declaring the row in the registry helps,
  because `gen` fails before it reads the registry.
- `check --diff` resolves a `hand:` producer to its file before comparing it with the changed-file set. Without the
  strip, `hand:metrics.go:17` reads as the file `hand:metrics.go`, which no change touches, so every drift finding
  about a hand-resolved row would be silently grandfathered.
- `internal/extract/` gained no package-level state: the allowlist reaches the Go extractor through a copy-returning
  `WithDynamicNames` method, and `gen` reaches it through a language-agnostic interface it declares itself. The rule
  set is loaded before the source read, so the policy the run prints is the policy the walk honoured.
- `testdata/dynamic/` is the fixture (one table of names, one run-time suffix, one static control) and
  `testdata/golden/registry.dynamic.json` is the registry the run reproduces byte for byte.

## Unreleased (0.1.0) — evidence adapters: four stores, one verdict rule

`paul gen` now reads one dump per store instead of one exposition for the whole estate. `internal/evidence` holds one
adapter per dump shape and a registry, so a run can be handed `prometheus`, a table catalogue, a Parquet manifest and
a topic listing at once, and each store's rows get the verdict its own evidence supports: `verified` where an adapter
looked and found the data point, `missing` where it looked and did not, and `declared` everywhere no adapter ran.

- `--evidence <store>=<path>` (repeatable) replaces the single `--exposition`. The key is either a store name
  (`postgres`, `s3`, `parquet`, `kafka`, `prometheus`) or an adapter name; `--exposition` still works for one release,
  is read as exactly `--evidence prometheus=<path>`, and warns once per run.
- Four adapters, all file-based: `prometheus` (a saved `/metrics` body → series existence and observed cardinality),
  `catalog` (an `information_schema`-shaped dump → table and column existence for Postgres, MySQL, BigQuery and
  ClickHouse), `manifest` (an object listing with Parquet schemas → dataset existence and columns, partitions
  unioned), `topics` (a Kafka topic listing → topic existence). No driver, no client, no connection: paul reads dumps.
- A row is a row half plus its `sources[]`, so an adapter speaks only to the sources whose store it handles and never
  downgrades a home it cannot see. A row whose Prometheus source is verified and whose S3 replica was not read is
  `verified` on the first and `declared` on the second — never `missing` on either.
- A store with no adapter stays `declared`, and the run still prints one line per store with its verified, missing and
  declared counts (R4.5). The registry's own `view` and the per-source `verdict` say it in the file too.
- A declared column is checked against the columns the dump reports, by name, for a `fact` or a `snapshot`: a column
  the catalogue does not have stops the run and names the row, the column, and what the store does have. Existence is
  what is compared — the store's type dialect (`int8`, `LowCardinality(String)`) is reported, not compared with the
  row's canonical `int64`/`string`, because one column is spelled differently in every store.
- Verdicts are dated from the evidence: a dump that carries `as_of` dates its own verdicts rather than being stamped
  with the wall clock at write time. Dumps taken at different moments stop the run and ask for `--verdict-as-of`,
  because one run describes one moment (R4.6).
- Objects a dump shows that no row addresses are printed, not invented: a table's locator is authored material, so
  `gen` reports `public.invoices` as belonging to no row instead of writing a row with guessed coordinates.
- The documented dump shapes live in `.paul/schema/evidence.catalog.schema.json`, `…manifest…`, `…topics…` and
  `evidence.prometheus.md`; a test validates every fixture against the shape it claims to follow, so the docs cannot
  drift from the reader. No new dependency.

## Unreleased (0.1.0) — `paul report` and the inventory

`paul report` renders the human catalog from the committed registry and writes
`.paul/docs/INVENTORY.md` and `.paul/docs/EVENTS.md`; `paul inventory --json [--by-store]` emits the same rows as
one versioned object. Both are views of the registry, not a second contract: they decide no stability, no verdict
and no store, and `report` writes nothing else.

- `INVENTORY.md` lists every `series`, `snapshot` and not-yet-shaped row in **one section per stability level**
  (`public`, `internal`, `experimental`), never in sections named after a domain's layers. A row whose promise
  nobody has authored renders under a clearly-marked `unassigned` section with `unassigned` in its fields — a
  catalog that hides a row is worse than one that admits it is unauthored, and `check` is what fails it (R3).
- Per row the index shows name, shape, unit, `status` and `verdict` as **two columns**, owner and consumer, so a
  reader can tell "declared and idle" from "declared and dead" without opening the definition. The entry below it
  carries the definition, the generated provenance (`producer`, `producer_group`), the optional authored half
  (`aggregation`, `window`, `sample_rate` where it is not 1, `retention`, `row_estimated`), and one line per
  physical home: role, store, locator, verdict, `verdict_as_of`, `unit_scale`, and — for a series — type, labels,
  `series_observed` and `cardinality_bound`; a snapshot's typed `columns` get their own table per home.
- `EVENTS.md` lists every `fact` with the envelope (its fields come from `rules.events.required_envelope`, read
  through the loader `check` uses, so the document cannot drift from the rule the checker enforces), how many fact
  homes carry each field, and the typed columns of each home with the envelope ones marked: a reader can join a
  tape without opening the code.
- A Prometheus home renders its coordinates as the family the store knows (`metrics: <family>`) instead of a dash:
  Prometheus is the store whose name is already the locator, and a locator column that says "none" for the one
  store paul can verify defeats the point of the column.
- `paul inventory --json` writes `{inventory_version, registry_schema_version, view, rows}` — the rows are the
  registry's own, so no field appears that the registry does not declare — and `--by-store` adds, per store, how
  many data points are `verified`, `declared` and `missing`. A store with nothing verified is listed with a zero
  rather than omitted (R9.3), and the Markdown says the same sentence out loud.
- Rendering is deterministic: the same registry produces byte-identical files and JSON, so a regenerated report is
  either a no-op or a reviewable diff. Goldens under `testdata/report/` prove it, and a test re-renders the
  repository's own `.paul/docs/` so a stale catalog is a red test.
- No new dependency: the renderer is `internal/report` over `internal/registry`, and the two commands are thin.

## Unreleased (0.1.0) — the store model

A row is now a **row half** (what the data point is) plus a multi-home **`sources[]` half** (where it physically
lives, once per home). That is what lets one catalog answer both "what data do we have" and "where does it live",
and it is the change `.paul/docs/supporting/DOC4-use-case-contracts.md` derived from seven unrelated domains
rather than from a trading service.

- `shape` ∈ `series` | `fact` | `snapshot` is **authored** and never derived from the store. `IsEvent()` and the
  `store: parquet` ⇒ event inference are deleted: an event outside Parquet, and a metric inside Postgres, are now
  expressible. `gen` never writes a shape.
- `sources` is a non-empty list with **exactly one `primary`** and any number of `replicas`. Two primaries, no
  primary, a source whose `shape` disagrees with the row's, or two sources naming the same home fail validation
  naming the row and the source. Every source of a row shares the row's shape.
- `store` is validated against `stores.allowed` in `.paul/rules.yaml` — an open list, not a Go enum, so a new store
  is configuration. `locator` is required for every store except the one in `stores.name_is_locator`
  (`prometheus`), and is the one dialect paul reads (`metrics: <family>`), which is how a row named after the
  dashboard (`webhook_delivery_failures_total`) is matched to the family the store knows (`webhook_failures`).
- `type`, `labels`, `series_observed` and `columns` moved onto the source. `columns` (`{name, type}`) belongs to a
  `fact` or a `snapshot`; `promoted_columns` and a separate "snapshot columns" field are gone, because they were
  the same idea written twice.
- `unit` is the **canonical** unit on the row; `unit_scale` on a source states a physical difference (100 for a
  replica in minor currency units under a major-unit row) and defaults to 1. A store that reports a different unit
  with no scale declared fails the run, because the copy is otherwise off by that factor with a clean pass.
- `cardinality_bound` is an **integer**, `cardinality_note` keeps the human expression, and `check` fails when a
  source's `series_observed` exceeds its own bound. No expression evaluator.
- `emitted` is replaced by a three-valued, **dated** `verdict` per source: `verified` (an adapter looked and found
  it), `missing` (it looked and it was not there), `declared` (no adapter for that store ran). `gen` never writes
  `declared`, so an unlooked-at store is never reported as dead; `verdict_as_of` and `evidence_run_id` date the
  observation and name the artefact, and `gen` refuses to write a verdict it cannot date.
- `sample_rate` (a number in `(0, 1]`, never a string), `retention` and `row_estimated` join the row half
  alongside `stability`; the model refuses a `sample_rate` outside the range, an adopted row with no `shape` or no
  `unit`, and a `verdict` with no date.
- `gen` now reads `.paul/rules.yaml` (`--rules`) and takes `--verdict-as-of` so a run is reproducible; it prints one
  line per store with how many data points are verified, missing and declared. `.paul/registry.stamp.json` gains
  `registry_commit` next to `registry_sha256`, so a revision is one `git show` away.
- Schema version is **2**: a reader of the old file cannot read the new one, so `Load` refuses a `schema_version: 1`
  registry and `gen` refuses to overwrite it.
- `testdata/contracts/` carries the seven DOC4 §1 contracts (market making, CRM SaaS, social feed, multiplayer game,
  payments, IoT fleet, nightly batch) as real registries with the tree and exposition that produce them; `gen`
  reproduces each byte for byte.
- New dependency: `gopkg.in/yaml.v3` (MIT and Apache-2.0, v3.0.1), to read the rule set. The standard library has
  no YAML parser, and a hand-rolled one would be a second, worse truth for a file the conformance checker also
  reads.

## Unreleased (0.1.0) — the generalised row model

The row model was written first for a trading service, and the first draft of it showed: `tier` 0/1/2 meant core /
portfolio / strategy, words that fit one domain and say nothing in the other six in
`.paul/docs/supporting/DOC2-use-cases.md`. They are replaced.

- `tier` (integers 0, 1, 2) becomes `stability`, an authored string: `public` (promised outside the team),
  `internal` (used to operate the service), `experimental` (a flag, a model, a rollout). It says what we promise a
  consumer — not where the data lives and not who owns it — which is the only axis the seven domains share.
  `gen` never writes it, and an unknown value fails to load with an error naming the row and the value.
- `producer_group` is a new generated field: the module, package or component that declares the data point. The `go`
  extractor sets it to the declaring package's path relative to the tree it read (`internal/obs`), or the package name
  when the file sits at the root of that tree; `scrape` cannot know it and leaves it empty. R3.2 reads it to notice a
  public promise living inside a component that also holds an experiment.
- `.paul/schema/registry.schema.json` follows: `tier` leaves the schema, `stability` joins the authored group as an
  enum, `producer_group` joins the generated group, and a key the schema does not name is still refused.
- The goldens under `testdata/` and `.paul/registry.json` with its stamp are regenerated from the same inputs, so
  `gen` still reproduces them byte for byte.

## Unreleased (0.1.0) — `paul gen`

`paul gen [--lang go|scrape] [--exposition PATH|URL]` writes `.paul/registry.json` from a source tree and a
Prometheus text exposition, and `.paul/registry.stamp.json` beside it.

- A row carries three groups: generated (`type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`,
  `emitted`), authored (`stability`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`,
  `cardinality_bound`) and, on an event row, `promoted_columns`. `gen` rewrites the generated half every run and
  never overwrites an authored field; the only authored field it ever writes is `status: proposed`, on a row that
  has no status at all.
- `emitted` (`exists`/`absent`) is the exposition's verdict and nothing else: a family declared in source but
  absent from the exposition is `absent`, because a source scan never grants `exists` (R4).
- `cardinality` is two fields: `series_observed` is generated (what the exposition had at scrape time) and
  `cardinality_bound` is authored (an expression over the label domains, which the `max_series_per_family` budget
  is checked against). `gen` never writes the bound.
- Two extractors behind one interface. `go` walks source with the standard library's `go/parser` and `go/ast`,
  records `producer: file:line`, and exits non-zero listing every metric name it cannot resolve statically rather
  than skipping the row. `scrape` reads a saved `/metrics` file or an http(s) URL and is language-blind.
- A scrape-only run is a **partial view**: its output says so and marks no row absent or dead, because an
  unobserved vector writes nothing to the exposition and silence is not proof of absence (R5.4).
- `.paul/schema/registry.schema.json` is the row contract and is validated on every run;
  `testdata/golden/` holds the registries `gen` reproduces byte for byte.
- `.paul/registry.stamp.json` records `git_sha`, `registry_sha256`, `exposition_sha256` and the run timestamp,
  read from git's plumbing without needing `git` installed.

## Unreleased (0.1.0) — the scaffold

No feature code yet. This is the repository bootstrap: the Go module and a `cobra` surface with `paul version`, the
product documents under `.paul/docs/` managed by `david`, the CI gates, and the convention that everything of paul's own
lives under `.paul/`.

Nothing here is a released behaviour. The first release lands when `paul gen` and `paul check` exist.