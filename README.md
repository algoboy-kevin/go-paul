# paul

`paul` keeps a service's telemetry and the contract it promises in step.

A service emits hundreds of data points — metrics on `/metrics`, rows in an event store. Nothing in the compiler
checks that they are named consistently, that their units mean anything, that the ones documented still exist, or that
the ones which exist are documented. That gap is where a metric silently disappears while the dashboard keeps showing
its last value, and where a criterion claims "kappa is exported" while kappa has never been written once.

`paul` closes it with one committed artifact — the **registry** — and one check that compares it against reality.

## The two-store law

| store | holds | the test |
|---|---|---|
| **metrics** (Prometheus) | every number that has a value at a time: state, rates, invariants, exposure, mid | *"what was it at 14:03?"* |
| **events** (Parquet) | every thing that happened once, as `(ts_ns, type, payload)` | *"did this occur, and what were the numbers then?"* |

Two stores, one rule each. A datum that is a series is a metric; a datum that is a fact is an event. Nothing belongs to
both, and nothing lives only in a log line.

## The registry

`.paul/registry.json` is committed and reviewable. Each row is one data point:

```
name, type, unit, labels, cardinality, tier, definition, consumer, owner, status, producer
```

- **generated** — `name`, `type`, `unit`, `labels`, `cardinality`, `producer`. `paul gen` owns these and rewrites them.
- **authored** — `tier`, `definition`, `consumer`, `owner`, `status`. Written by a human, never overwritten.

## Tiers

| tier | who may read it | rule |
|---|---|---|
| 0 core | anyone | no strategy vocabulary: `mm_side_live`, never `mm_gms_pick_bps` |
| 1 portfolio | the book | the invariants and their inputs |
| 2 strategy | one strategy family | namespaced, opt-in, must not be required by tier 0 |
| 3 event | the event store | envelope + typed payload |

If a tier-0 dashboard breaks when a tier-2 namespace disappears, the tiering was violated.

## Commands (planned; this repository is a scaffold)

```
paul gen [--lang go|scrape]   build or refresh the registry from code and exposition
paul check                    conformance: drift, tiers, units, cardinality, dead rows
paul report                   regenerate .paul/docs/CORE.md, STRATEGY.md, EVENTS.md
paul diff                     violations against a merge base (the ratchet)
paul lint                     the authored half only
```

## Status

Pre-release. The repository carries the scaffold — CLI skeleton, product documents under `.paul/docs/`, gates, CI —
and no feature code yet. Read [.paul/docs/PRD.md](.paul/docs/PRD.md) for what it is supposed to become, and
[CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## Install

```
go install github.com/algoboy-kevin/go-paul/cmd/paul@latest
```

## Licence

MIT. See [LICENSE](LICENSE).
