# paul

`paul` keeps a service's telemetry and the contract it promises in step.

A service emits hundreds of data points — metrics on `/metrics`, rows in an event store, tables in a database, files in
an object store. Nothing in the compiler checks that they are named consistently, that their units mean anything, that
the ones documented still exist, or that the ones which exist are documented. That gap is where a series silently
disappears while the dashboard keeps showing its last value, and where a document claims a number exists that was never
written once.

`paul` closes it with one committed artifact — the **registry** — and one check that compares it against reality. It is
not tied to one store or one industry: it is scored against seven unrelated domains in
[.paul/docs/supporting/DOC2-use-cases.md](.paul/docs/supporting/DOC2-use-cases.md).

## Shape, store and locator

Three questions, three fields, deliberately kept apart — conflating them is what makes a tool usable by one service only.

| axis | values | answers |
|---|---|---|
| **shape** | `series` · `fact` · `snapshot` | what kind of thing is it? |
| **store** | `prometheus` · `parquet` · `postgres` · `clickhouse` · `kafka` · `s3` · `bigquery` · … | where does it live? |
| **locator** | `metrics: http_requests`, `public.orders`, `s3://bucket/fills/dt=*/`, `topic: order-events` | how do I find it? |

The shape decides the contract — a `series` carries a type, a unit and labels; a `fact` carries an envelope and typed
promoted columns; a `snapshot` carries columns — wherever it lives. The store is a deployment choice. See
[.paul/docs/supporting/DOC3-the-store-model.md](.paul/docs/supporting/DOC3-the-store-model.md).

## The registry

`.paul/registry.json` is committed and reviewable. Each row is one data point, in three groups:

- **generated** — `type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`. `paul gen` owns these.
- **authored** — `shape`, `store`, `locator`, `stability`, `definition`, `consumer`, `owner`, `status`, `aggregation`,
  `window`, `cardinality_bound`. Written by a human, never overwritten.
- **event only** — `promoted_columns`, each with a Parquet type.

The verdict is per store and has three values, because paul cannot see inside every store and pretending otherwise is
how a tool starts lying:

| verdict | means |
|---|---|
| `verified` | an evidence adapter looked at that store and found it |
| `declared` | nobody could look — documented, unproven |
| `missing` | an adapter looked and it was not there |

`declared` is the difference between "we do not know" and "it is gone". Conflating those two is the failure this product
exists to prevent.

## Stability

| level | means | rule |
|---|---|---|
| `public` | promised to a consumer outside the team: a status page, an SLO, a published report | may not depend on `experimental`, and may not share a `producer_group` with it |
| `internal` | used to operate the service; free to change with the runbook | may depend on anything, but must still be documented |
| `experimental` | a flag, a model, a rollout; expected to change or disappear | namespaced, off by default, never load-bearing for a promise |

Stability is deliberately not named after a domain's nouns. "Core" and "strategy" described a trading service exactly
and would have meant nothing in the other six use cases.

## Commands

```
paul gen --evidence prometheus=./metrics.txt     build or refresh the registry from code and evidence
paul check                                       conformance: drift, stability, units, cardinality, dead rows
paul check --diff <rev>                          the ratchet: only violations this change introduces
paul report                                      regenerate .paul/docs/INVENTORY.md and EVENTS.md
paul inventory --json --by-store                 the registry as JSON, and what exists in which store
paul diff <revA> [<revB>]                        what appeared, vanished, changed unit, type or stability
```

## Status

Pre-release, in active development on `wave/1-v0.1.0`. Read [.paul/docs/PRD.md](.paul/docs/PRD.md) for what it is meant
to become, and [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## Install

```
go install github.com/algoboy-kevin/go-paul/cmd/paul@latest
```

## Licence

MIT. See [LICENSE](LICENSE).
