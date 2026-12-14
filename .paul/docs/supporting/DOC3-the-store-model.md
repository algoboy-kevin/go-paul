---
id: DOC3
title: "paul - the store model: what exists, and where does it live"
kind: design
state: current
summary: "Three orthogonal axes (shape, store, locator) and a three-valued evidence verdict, so the inventory answers a data engineer's question for every store and not only Prometheus"
links: []
body: ""
---

# the store model

## The question this answers

A data engineer joins and asks two things:

1. **What data does this service have?**
2. **Where does it live** — Prometheus, Postgres, Parquet, ClickHouse, Kafka, S3, BigQuery, a Redis cache?

The first paul answers. The second it could not: `store` was a two-value field (`prometheus`, `parquet`) and the *shape*
of a data point was derived from the store (`IsEvent()` returns true when `store == "parquet"`). That conflation is the
defect. It makes an event outside Parquet unrepresentable, a metric inside Postgres unrepresentable, and every store
other than Prometheus unverifiable.

## Three axes, not two

| axis | values | written by | answers |
|---|---|---|---|
| **shape** | `series` (a number at a time) · `fact` (something that happened once) · `snapshot` (a table of current rows) | authored | *what kind of thing is it?* |
| **store** | open list, default `prometheus`, `parquet`, `postgres`, `clickhouse`, `kafka`, `s3`, `bigquery`, `redis` | authored | *where does it live?* |
| **locator** | coordinates inside that store | authored | *how do I find it?* |

`locator` is a single string in the store's own dialect, never parsed by paul beyond a shape check:

| store | locator example |
|---|---|
| prometheus | `metrics: http_requests` |
| postgres | `public.orders` |
| parquet | `s3://bucket/fills/dt=*/` |
| kafka | `topic: order-events` |
| clickhouse | `analytics.events` |
| redis | `keys: session:*` |

The two-store law survives and gets sharper: **the shape decides the contract, the store is a deployment choice.** A
`series` needs `type`, `unit` and `labels` whatever its store. A `fact` needs an envelope and typed promoted columns
whatever its store.

## Evidence is per store, and the verdict has three values

paul cannot see inside every store, and pretending otherwise is how a tool starts lying. So the verdict replaces the old
two-valued `emitted`:

| verdict | means | when |
|---|---|---|
| `verified` | an evidence adapter looked at that store and found it | an adapter for that store ran and the data point was present |
| `declared` | nobody could look | no adapter for that store ran — the row is documented and unproven |
| `missing` | somebody looked and it was not there | an adapter ran and the data point was absent |

`declared` is the honest answer for a store paul has no adapter for, and it is the difference between "we do not know" and
"it is gone". Conflating those two is the failure that started this product: a documented series that was never written
looked exactly like a series nobody checked.

An evidence adapter is a *file or a dump the operator produces*, never a live connection — paul stays static and offline
by design:

| adapter | reads | proves |
|---|---|---|
| `prometheus` | a saved `/metrics` text exposition | series existence and observed cardinality |
| `catalog` | a JSON dump of `information_schema` (or any table catalogue) | table and column existence |
| `manifest` | a Parquet/object-store file listing with schemas | dataset existence and columns |
| `topics` | a Kafka topic/partition listing | topic existence |

A store with no adapter is legal and normal. Its rows are `declared`, and `check` says so in one line rather than
inventing a verdict.

## What the data engineer sees

`paul inventory --by-store` (and the matching sections of `INVENTORY.md`) answer the question in one screen:

```
store        shape     verified  declared  missing
prometheus   series         280        12        6
postgres     snapshot         0        41        0
parquet      fact             0        18        0
kafka        fact             0         7        0
```

with the per-row view underneath:

| name | shape | store | locator | stability | verdict | owner | consumer |
|---|---|---|---|---|---|---|---|
| `http_requests_total` | series | prometheus | `metrics: http_requests` | public | verified | platform | status page |
| `orders` | snapshot | postgres | `public.orders` | internal | declared | growth | dashboards |
| `fills` | fact | parquet | `s3://bucket/fills/dt=*/` | public | declared | trading | audit |

That is the whole point: **80 of 364 data points were never verified, and the table says which.** Today's model cannot
express six of those seven rows.

## Rules that follow

- `stores.allowed` is configuration, not a closed enum; an unknown store is a config error, not a schema error.
- `locator` is required as soon as `store` is not `prometheus`, and its shape is validated per store prefix.
- `check --strict` fails a `public` row whose verdict is `declared`, because a promise nobody can verify is weaker than a
  promise that is missing — one is unknown, the other is known-broken.
- `diff` classifies a store change (`prometheus` → `postgres`) as breaking, alongside unit and type.
- Every use case in DOC2 gains a store column; a model that cannot describe a nightly batch job writing Parquet to S3, a
  CRM reading Postgres tables, and a game emitting Kafka facts is not the general tool this is meant to be.
