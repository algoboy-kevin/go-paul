---
id: DOC1
title: "paul - product requirements"
kind: prd
state: current
summary: "Why paul exists, the two-store law, the registry contract, tiers, the four commands and the success measures"
links: []
body: ""
---

# PRD: paul v0.1.0

## The problem

A service emits hundreds of data points. Nothing in the compiler checks that they are named consistently, that their
units mean anything, that the ones the documents promise still exist, or that the ones which exist are documented.

Two failures follow, and both have already happened in a sibling repository:

1. **A documented series that was never written.** A requirement said *"kappa is exported as a diagnostic"* and the
   criterion passed on a code citation while `kappa` had no producer at all. Six series in that tree are declared and
   never emitted; the dashboard shows empty panels and the evaluation reads nothing.
2. **Strategy knowledge leaking into core.** One strategy family supplies roughly 1 470 of the ~2 100 Prometheus series
   in a driver whose portfolio logic uses about 600. A core dashboard cannot be reasoned about without knowing which
   strategy is deployed.

Neither failure is caught by tests, because a test proves what the code does, not what the telemetry promises.

## The two-store law

| store | holds | the test |
|---|---|---|
| **metrics** (Prometheus) | every number that has a value at a time: state, rates, invariants, exposure, mid | *"what was it at 14:03?"* |
| **events** (Parquet) | every thing that happened once, as `(ts_ns, type, payload)` | *"did this occur, and what were the numbers then?"* |

A datum that is a series is a metric. A datum that is a fact is an event. Nothing is both, and nothing lives only in a
log line.

## What paul is

A static Go CLI that keeps a service's telemetry and its committed registry in step.

| command | does |
|---|---|
| `gen` | builds or refreshes the mechanical half of the registry from the code (provenance) and the exposition (existence) |
| `check` | compares code and exposition against the registry and fails on drift, plus the naming, unit, cardinality, tier and dead-row rules |
| `report` | regenerates the human tables (`CORE.md`, `STRATEGY.md`, `EVENTS.md`) from the registry, so a document cannot rot |
| `inventory` | exports the same rows as versioned JSON, so a notebook reads the contract instead of parsing Markdown |
| `diff` | classifies what appeared, vanished, changed unit, changed type or changed tier between two revisions (0.2.0) |
| `check --diff <rev>` | the ratchet — fail only on violations this change introduces, so an existing estate can be adopted without a big-bang cleanup |

## The registry contract

`.paul/registry.json` is committed and reviewable, one row per data point. It is half generated, half authored:

| half | fields | who writes it |
|---|---|---|
| generated | `type`, `unit`, `labels`, `cardinality`, `producer`, `emitted` | `paul gen`, every run, overwritten |
| authored | `tier`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window` | a human, never overwritten |

The split is the whole design: the code cannot drift from the inventory, and the judgement stays a reviewable diff
instead of something a generator invents. Emission (`emitted`: `exists` or `absent`) is a generated fact, granted by the
exposition alone and never by finding a declaration in source. Status (`active`, `idle`, `deprecated`, `proposed`) is
authored intent. They are separate fields because they answer separate questions, and the first draft of S1 wrongly put
both in the authored half.

A registry snapshot is stamped per run (`git_sha`, `registry_sha256`, `exposition_sha256`), so a tape produced last
month resolves against the contract as it was then.

## Tiers

| tier | who may read it | rule |
|---|---|---|
| 0 core | anyone | no strategy vocabulary: `mm_side_live`, never `mm_gms_pick_bps` |
| 1 portfolio | the book | the invariants and their inputs |
| 2 strategy | one strategy family | namespaced, opt-in, never required by tier 0 |

The **store** (`prometheus` or `parquet`) is orthogonal to the tier. There is no tier 3: the event store is a place, not
a layer, and it carries the same core-versus-strategy boundary inside it — a fill is core, a strategy's shadow pick is
tier 2.

If a tier-0 dashboard breaks when a tier-2 namespace disappears, the tiering was violated.

## Language neutrality

The contract, the checks and the reports are language-agnostic. Only the extractors know a language: `scrape` reads the
Prometheus text exposition and is blind to what produced it, `go` walks Go source and adds `producer: file:line`.
Adding a language adds a file, not a check.

## Non-goals

paul is not a collector, not a time-series database, not a dashboard, and not a documentation site. It reads a
repository and an exposition; it writes the registry and the reports. No network at runtime, no daemon, no model.

## Success

- A metric name that exists in code but not in the registry fails the build; so does the reverse.
- A report can be regenerated and diffs clean.
- `check` runs on an estate it has never seen using only the exposition, with no language-specific extractor.
- Adding a second strategy family requires no change to paul and no new core series.
- The six dead series in the sibling repository are caught by `check` rather than by a reader noticing an empty panel.
- A tape from last month resolves against the registry revision that produced it, not against today's.
- No gauge family needs the reader to guess whether it is instantaneous, rolling or cumulative: `aggregation` and
  `window` say so.
