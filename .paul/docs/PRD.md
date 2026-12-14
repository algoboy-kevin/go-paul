---
id: DOC1
title: "paul - product requirements"
kind: prd
state: current
summary: "Why paul exists, the two-store law, the registry contract, stability, the commands and the success measures - validated against seven unrelated domains in DOC2"
links: []
body: ""
---

# PRD: paul v0.1.0

## The problem

A service emits hundreds of data points. Nothing in the compiler checks that they are named consistently, that their
units mean anything, that the ones the documents promise still exist, or that the ones which exist are documented.

Three failures follow, and all three are silent:

1. **A documented series that was never written.** A dashboard shows an empty panel, the document says the number is
   there, and the criterion that was supposed to prove it cited a line of code instead of a scraped series. This is the
   case that started the tool, in a trading service — the same shape appears in a CRM whose status-page metric stopped
   emitting, and in a nightly job whose freshness metric only exists on the nights it ran.
2. **A promise resting on an experiment.** A number published to consumers is kept alive by a subsystem that is
   explicitly temporary. Delete the subsystem and the promise breaks — and nobody finds out until a panel goes blank.
3. **An unbounded label.** One series per customer, per device, per match, per order. The process is fine until it is
   not, and the failure is memory exhaustion an hour after a deploy.

None of these is caught by tests, because a test proves what the code does, not what the telemetry promises. None is
specific to one industry: `.paul/docs/supporting/DOC2-use-cases.md` holds seven unrelated domains — trading, CRM, social
feed, multiplayer games, payments, IoT, batch pipelines — and the model below has to fit all seven with no field, rule or
word invented for any of them.

## The two-store law

| store | holds | the test |
|---|---|---|
| **metrics** (Prometheus) | every number that has a value at a time: state, rates, invariants, exposure, latency, freshness | *"what was it at 14:03?"* |
| **events** (Parquet) | every thing that happened once, as `(ts_ns, mono_ns, seq, run_id, type, payload)` | *"did this occur, and what were the numbers then?"* |

A datum that is a series is a metric. A datum that is a fact is an event. Nothing is both, and nothing lives only in a
log line.

## What paul is

A static Go CLI that keeps a service's telemetry and its committed registry in step.

| command | does |
|---|---|
| `gen` | builds or refreshes the mechanical half of the registry from the code (provenance) and the exposition (existence) |
| `check` | compares code and exposition against the registry and fails on drift, plus the naming, stability, cardinality, dead-row and event rules |
| `report` | regenerates the human tables (`INVENTORY.md`, `EVENTS.md`) from the registry, so a document cannot rot |
| `inventory` | exports the same rows as versioned JSON, so a notebook or a script reads the contract instead of parsing Markdown |
| `diff` | classifies what appeared, vanished, changed unit, changed type or changed stability between two revisions (0.2.0) |
| `check --diff <rev>` | the ratchet — fail only on violations this change introduces, so an existing estate can be adopted without a big-bang cleanup |

## The registry contract

`.paul/registry.json` is committed and reviewable, one row per data point. It is half generated, half authored:

| half | fields | who writes it |
|---|---|---|
| generated | `type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`, `emitted` | `paul gen`, every run, overwritten |
| authored | `stability`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`, `cardinality_bound` | a human, never overwritten |

The split is the whole design: the code cannot drift from the inventory, and the judgement stays a reviewable diff
instead of something a generator invents. Emission (`emitted`: `exists` or `absent`) is a generated fact, granted by the
exposition alone and never by finding a declaration in source. Status (`active`, `idle`, `deprecated`, `proposed`) is
authored intent. They are separate fields because they answer separate questions.

A registry snapshot is stamped per run (`git_sha`, `registry_sha256`, `exposition_sha256`), so a tape produced last month
resolves against the contract as it was then.

## Stability

| level | means | rule |
|---|---|---|
| `public` | promised to a consumer outside the team: a status page, an SLO, a published report | may not depend on `experimental`, and may not share a producer group with it |
| `internal` | used to operate the service; free to change with the runbook | may depend on anything, but must still be documented |
| `experimental` | a flag, a model, a rollout; expected to change or disappear | namespaced, opt-in, never load-bearing for a promise |

The **store** (`prometheus` or `parquet`) is orthogonal to stability. There is no separate level for events: the event
store is a place, not a layer, and a fill, an impression, a payment and a heartbeat all carry the same axis.

Stability is deliberately not named after a domain's nouns. Calling the top level "core" and the bottom "strategy"
described a trading service exactly, and would have meant nothing in the other six use cases.

## Language neutrality

The contract, the checks and the reports are language-agnostic. Only the extractors know a language: `scrape` reads the
Prometheus text exposition and is blind to what produced it, `go` walks Go source and adds `producer: file:line`. Adding
a language adds a file, not a check.

A scrape-only run is a **partial view**: an unobserved `GaugeVec` writes nothing to `/metrics`, so silence alone can never
prove a series is dead. Absence needs a source that could have declared it, or an explicit expectation list.

## Non-goals

paul is not a collector, not a time-series database, not a dashboard, and not a documentation site. It reads a repository
and an exposition; it writes the registry and the reports. No network at runtime, no daemon, no model.

## Success

- A name that exists in code but not in the registry fails; so does the reverse.
- A report can be regenerated and diffs clean.
- `check` runs on an estate it has never seen using only the exposition, with no language-specific extractor.
- The seven use cases in DOC2 map onto the same schema, the same rule keys and the same commands, with no domain word in
  paul's defaults.
- The three failures at the top of this document are caught by `check` rather than by a reader noticing an empty panel, a
  vanished dashboard, or an OOM an hour after a deploy.
- A tape from last month resolves against the registry revision that produced it, not against today's.
