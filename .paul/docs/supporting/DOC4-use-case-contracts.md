---
id: DOC4
title: "paul - use-case contracts and the schema derived from them"
kind: design
state: current
summary: "Seven domains written as real registry rows first, then the schema derived from the union - field matrix, rule matrix, cut and add candidates, open decisions"
links: []
body: ""
---

# use-case contracts, then the schema

## Why this document exists

DOC2 lists seven domains. DOC3 proposed a store model. Both were written as prose next to a schema that already existed,
and twice in a row that produced a model change mid-development: first the quant tiers, then the store axis. Each change
cost a stopped card and a closed PR.

So this document reverses the order. Every domain is written out as **actual registry rows** in the proposed schema,
before any code. Then the schema is derived from the union — every field must earn its place by being used in more than
one domain, and every domain need must be covered by a field.

Nothing here is code. The build stays frozen until the decisions at the end are settled.

---

## 1. Seven contracts

### 1.1 Market-making service

```json
"spread_income_quote": {
  "shape": "series", "stability": "internal", "status": "active",
  "definition": "sum of captured spread in quote terms over the run",
  "aggregation": "cumulative", "unit": "usd_value", "owner": "trading", "consumer": "daily review",
  "sources": [{"store": "prometheus", "locator": "metrics: spread_income", "role": "primary",
               "type": "counter", "labels": ["symbol"],
               "series_observed": 30, "cardinality_bound": 30, "verdict": "verified"}]
}
```
Traps: `symbol` × `side` × `venue` multiplies; a per-order-id label is unbounded. Facts (`fills`) are the audit trail
and live in Parquet on S3, joined to metrics only by time window.
Check must catch: a documented series with no exposition behind it. **Must not flag:** a series legitimately `idle`
before its first observation.

### 1.2 CRM SaaS (multi-tenant)

```json
"webhook_delivery_failures_total": {
  "shape": "series", "stability": "public", "status": "active",
  "definition": "failed webhook deliveries in the window, per plan bucket",
  "aggregation": "cumulative", "unit": "count", "owner": "integrations", "consumer": "status page",
  "sources": [{"store": "prometheus", "locator": "metrics: webhook_failures", "role": "primary",
               "type": "counter", "labels": ["plan"],
               "series_observed": 4, "cardinality_bound": 4, "verdict": "verified"}]
}
```
```json
"public.tenants": {
  "shape": "snapshot", "stability": "internal", "status": "active",
  "definition": "one row per tenant account", "owner": "growth", "consumer": "admin console",
  "row_estimated": 18400,
  "sources": [{"store": "postgres", "locator": "public.tenants", "role": "primary", "verdict": "declared"}],
  "columns": [{"name": "id", "type": "string"}, {"name": "plan", "type": "string"}, {"name": "created_at", "type": "int64"}]
}
```
Traps: `tenant_id` as a label is the cardinality bomb — it is a column in a snapshot, never a Prometheus label.
Check must catch: a `public` status-page metric that stopped emitting. **Must not flag:** the tenant table, which paul has
no evidence adapter for — it is `declared`, not `missing`.

### 1.3 Social feed

```json
"impressions": {
  "shape": "fact", "stability": "internal", "status": "active",
  "definition": "one row per impression, sampled 1:100 with a correction weight",
  "sample_rate": "0.01", "owner": "feed", "consumer": "ranking analysis",
  "sources": [{"store": "parquet", "locator": "s3://feed/impressions/dt=*/", "role": "primary", "verdict": "declared"}],
  "columns": [{"name": "ts_ns", "type": "int64"}, {"name": "content_id", "type": "string"},
              {"name": "position", "type": "int32"}, {"name": "weight", "type": "float64"}]
}
```
Traps: `user_id`/`content_id` unbounded; `experiment` bounded until somebody adds the variant hash. Sampled data read as
complete gives a wrong denominator.
Check must catch: an experiment metric promoted into a `public` row. **Must not flag:** the sample rate — it is authored,
declared, and documented.

### 1.4 Multiplayer game backend

```json
"match_duration_seconds": {
  "shape": "series", "stability": "public", "status": "active",
  "definition": "wall duration of a completed match, histogram",
  "aggregation": "instant", "unit": "seconds", "owner": "gameplay", "consumer": "live ops",
  "sources": [{"store": "prometheus", "locator": "metrics: match_duration", "role": "primary",
               "type": "histogram", "labels": ["mode", "region"],
               "series_observed": 48, "cardinality_bound": 60, "verdict": "verified"}]
}
```
Traps: `match_id` dies in minutes but is unbounded while it lives; `region` is small and stable.
Check must catch: a per-match family nobody deleted, so cardinality grows every match forever (observed far above bound).
**Must not flag:** a histogram's bucket series — one family, not dozens.

### 1.5 Payments and billing

```json
"settlement_amount": {
  "shape": "series", "stability": "public", "status": "active",
  "definition": "settled amount in minor units, summed over the window",
  "aggregation": "rolling", "window": "1h", "unit": "minor_currency_units",
  "owner": "money", "consumer": "merchant reporting",
  "sources": [{"store": "prometheus", "locator": "metrics: settlement_amount", "role": "primary",
               "type": "gauge", "labels": ["currency"],
               "series_observed": 41, "cardinality_bound": 180, "verdict": "verified"}]
}
```
```json
"authorisations": {
  "shape": "fact", "stability": "public", "status": "active",
  "definition": "one row per authorisation attempt, never sampled, never dropped",
  "sample_rate": "1", "owner": "money", "consumer": "audit", "retention": "7y",
  "sources": [{"store": "postgres", "locator": "public.authorisations", "role": "primary", "verdict": "declared"}],
  "columns": [{"name": "ts_ns", "type": "int64"}, {"name": "amount_minor", "type": "int64"},
              {"name": "currency", "type": "string"}, {"name": "outcome", "type": "string"}]
}
```
Traps: a unit that silently changes from minor to major units makes every dashboard off by 100 — the unit field is the
only defence. An audit fact may never be sampled or dropped.
Check must catch: a unit change between revisions. **Must not flag:** a currency label at 180 values, which is bounded.

### 1.6 IoT fleet / factory

```json
"fleet_online_ratio": {
  "shape": "series", "stability": "public", "status": "active",
  "definition": "devices with a heartbeat in the last 5m / devices provisioned",
  "aggregation": "instant", "unit": "ratio", "owner": "fleet", "consumer": "customer contract",
  "sources": [{"store": "prometheus", "locator": "metrics: fleet_online_ratio", "role": "primary",
               "type": "gauge", "labels": ["cohort"],
               "series_observed": 6, "cardinality_bound": 12, "verdict": "verified"}]
}
```
Traps: `device_id` is the worst label in this document — millions of series. `firmware` is fine until it is a build hash.
Check must catch: a version label that is really a hash, so every deploy creates new series forever.
**Must not flag:** the cohort label, which is bounded by the fleet plan.

### 1.7 Nightly batch pipeline

```json
"pipeline_freshness_seconds": {
  "shape": "series", "stability": "public", "status": "active",
  "definition": "now - max(output timestamp) for the table",
  "aggregation": "instant", "unit": "seconds", "owner": "data", "consumer": "analyst SLAs",
  "sources": [{"store": "prometheus", "locator": "metrics: pipeline_freshness", "role": "primary",
               "type": "gauge", "labels": ["table"],
               "series_observed": 22, "cardinality_bound": 30, "verdict": "verified"}]
}
```
```json
"job_runs": {
  "shape": "fact", "stability": "internal", "status": "active",
  "definition": "one row per job run: started, finished, failed, with input and output counts",
  "sample_rate": "1", "owner": "data", "consumer": "on-call",
  "sources": [{"store": "parquet", "locator": "s3://lake/job_runs/dt=*/", "role": "primary", "verdict": "declared"}],
  "columns": [{"name": "ts_ns", "type": "int64"}, {"name": "job", "type": "string"},
              {"name": "outcome", "type": "string"}, {"name": "rows_in", "type": "int64"}]
}
```
Traps: the freshness metric only exists on the nights the job ran, so a job that stopped looks healthy by being absent —
the one case where absence *is* the finding.
Check must catch: freshness absent for a `public` row with status `active`. **Must not flag:** the job that did not run
last night but whose fact rows are still there.

---

## 2. What the seven contracts change

Writing them out surfaces four things the current schema cannot express, and one thing it carries for no reason.

### 2.1 One data point, several physical homes

The CRM's `webhook_delivery_failures_total` is scraped by Prometheus **and** exported to the lake. The payments
`authorisations` fact is a Postgres table **and** a Parquet copy. A single `store` + `locator` pair cannot say that, and
"where does this live?" is the data engineer's question.

**Change: `sources: [ {store, locator, role, …} ]`** — one entry per physical home, `role` ∈ `primary` | `replica`. The
verdict is per source. Row verdict = worst verdict among `primary` sources.

### 2.2 Physical facts belong to the source, not the row

`type` (counter/gauge/histogram) is a Prometheus fact. `labels` and `series_observed` belong to the Prometheus source.
Column lists belong to a table or a file. A row-level `type` is wrong for six of the seven domains.

**Change:** move `type`, `labels`, `series_observed` down into the source entry. A `postgres` source has none of them.

### 2.3 `cardinality_bound` must be a number the checker can enforce

It is currently a free-text expression (`shards(4) * methods(6) = 24`). No check can evaluate that; it will silently
become documentation, which is exactly what the tool exists to replace.

**Change:** `cardinality_bound` is an **integer**, and an optional `cardinality_note` holds the expression for humans.

### 2.4 Sampling is a first-class property, not a comment

Three domains sample: impressions (1:100), device heartbeats (1:10), and that is enough — sampled data read as complete
gives a wrong denominator. `sample_rate` is authored, optional, default `1`.

### 2.5 What to cut

`promoted_columns` (R7.3) and "snapshot columns" are the same idea twice. **Change:** one field, `columns: [{name,
type}]`, used by every `fact` and `snapshot` source.

### 2.6 Field matrix

| field | quant | crm | social | game | pay | iot | batch | verdict |
|---|---|---|---|---|---|---|---|---|
| shape | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| sources[].store | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | **add** |
| sources[].locator | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | **add** |
| sources[].role | ✓ | ✓ | ✓ | · | ✓ | · | ✓ | **add** (3 domains need it) |
| sources[].verdict | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | replace `emitted` |
| stability | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| definition | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| owner / consumer | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| aggregation / window | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| cardinality_bound (int) | ✓ | ✓ | · | ✓ | ✓ | ✓ | · | keep, numeric |
| sample_rate | · | · | ✓ | · | ✓ | ✓ | · | keep (3 domains) |
| columns[] | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep (merged) |
| row_estimated | · | ✓ | · | · | ✓ | ✓ | ✓ | keep (4 domains) |
| producer_group | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ | keep |
| **type (row level)** | | | | | | | | **cut — moves into sources[]** |

Nothing here is used by exactly one domain, which is the test that the model is general rather than one project's
vocabulary with extra fields bolted on.

---

## 3. Open decisions

1. **`sources[]` — adopt it?** It is a schema change, and it is the only way to answer "where does this live" when the
   answer is two places. Without it, replica copies become duplicate rows and the name is no longer unique.
   *Recommendation: adopt now.*
2. **`cardinality_bound` as an integer plus a note?** Adopt, otherwise the budget rule is unenforceable.
3. **`sample_rate` in v0.1.0, or defer to 0.2.0?** Three domains need it and its absence is silently wrong.
   *Recommendation: keep it as an optional authored field; no checker rule for it in v0.1.0.*
4. **`role` on every source?** A single-source row could omit it. *Recommendation: required, `primary` by default on
   write, so the matrix is uniform.*
5. **Environment (prod/staging) coordinates.** Not in scope, and the most likely next change: a staging Prometheus and a
   prod one hold the same series with different locators. *Recommendation: keep `locator` environment-agnostic (no
   hostnames, no db instance names) and leave the door open.*

## 4. What would force another RFAS change

Named honestly, so nobody is surprised:

- **environments** — the same data point in staging and prod (likely, above);
- **per-source shape** — a stream and a materialized snapshot of the same fact (possible, not yet needed);
- **retention windows** — payments needs `retention: 7y`; if a second domain needs it enforced, it becomes a checked
  field rather than a note;
- **lineage** — "which job produced this table" is the next question after "where does it live", and no field covers it.

If any of these lands, the schema changes again. That is the cost of not having written the seven contracts first, and
the reason this document now exists before PD-6 is unblocked.
