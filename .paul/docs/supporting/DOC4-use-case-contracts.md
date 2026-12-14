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
  "producer": "internal/webhook/metrics.go:41", "producer_group": "internal/webhook",
  "sources": [{"store": "prometheus", "locator": "metrics: webhook_failures", "role": "primary",
               "type": "counter", "labels": ["plan"],
               "series_observed": 4, "cardinality_bound": 4, "verdict": "verified"},
              {"store": "s3", "locator": "s3://lake/crm/metrics/webhook_failures/", "role": "replica",
               "verdict": "declared"}]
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
  "sources": [{"store": "postgres", "locator": "public.authorisations", "role": "primary", "verdict": "declared"},
              {"store": "parquet", "locator": "s3://lake/pay/authorisations/dt=*/", "role": "replica", "verdict": "declared"}],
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

**Change: `sources: [ {store, locator, role, …} ]`** — one entry per physical home, `role` ∈ `primary` | `replica`, with
two constraints that make the rest well-defined:

- **exactly one `primary` source per row.** With two, `gen` has no single locator to write to and "the row verdict" is
  ambiguous. A data point has one authoritative home and any number of copies.
- **every source of a row shares the row's `shape`.** A stream and a snapshot of the same fact are two data points, not
  one row with two shapes; without this rule nothing downstream can tell which it is reading.

The verdict is per source (`verified` / `declared` / `missing`); the row verdict is the primary's verdict, and a replica
that is `missing` is a finding about the copy, not about the data point.

### 2.2 Physical facts belong to the source, not the row

`type` (counter/gauge/histogram) is a Prometheus fact. `labels` and `series_observed` belong to the Prometheus source.
Column lists belong to a table or a file. A row-level `type` is wrong for six of the seven domains.

**Change:** move `type`, `labels`, `series_observed` down into the source entry. A `postgres` source has none of them.

### 2.3 `cardinality_bound` must be a number the checker can enforce

It is currently a free-text expression (`shards(4) * methods(6) = 24`). No check can evaluate that; it will silently
become documentation, which is exactly what the tool exists to replace.

**Change:** `cardinality_bound` is an **integer**, and an optional `cardinality_note` holds the expression for humans.
No evaluator: an expression small enough to be honest is small enough to be written as a number, and an integer can grow
into an object later without a migration.

The integer is only worth having if `check` **fails when `series_observed > cardinality_bound`, per source**. That
comparison is the whole reason the field exists — §1.4 (a per-match family nobody deleted) and §1.6 (a version label that
is really a hash) both depend on it, and without the rule the bound is decoration with a number in it.

### 2.4 Sampling is a first-class property, and an unchecked one is false comfort

Three domains sample: impressions (1:100), device heartbeats (1:10). Sampled data read as complete gives a wrong
denominator.

`sample_rate` is authored, **a number in `(0, 1]`, default `1.0`** — not a string, so it can be validated and compared.
Declaring it and never checking it would be worse than leaving it out: change the code from 1:100 to 1:10 without
touching the registry and an unchecked value gives a 10x denominator error with a clean `check` pass. So `check`
validates the type and range, and `check`/`diff` flag a **change** of `sample_rate` on an `active` row the same way a
unit change is flagged.

### 2.5 What to cut

`promoted_columns` (R7.3) and "snapshot columns" are the same idea twice. **Change:** one field, `columns: [{name,
type}]`, used by every `fact` and `snapshot` source.

### 2.6 Field matrix, by shape and by domain

The first version of this table marked fields `✓` across all seven domains. That was wrong: `aggregation` appears in no
`fact` or `snapshot` row, `columns[]` in no `series` row, and `producer_group` in none of the examples at all. The honest
cut is to separate **which shape a field belongs to** from **which domains use that shape**.

| field | series | fact | snapshot | domains using it |
|---|---|---|---|---|
| shape | ✓ | ✓ | ✓ | all seven |
| stability | ✓ | ✓ | ✓ | all seven |
| definition / owner / consumer / status | ✓ | ✓ | ✓ | all seven |
| sources[].store / locator / role / verdict | ✓ | ✓ | ✓ | all seven |
| producer / producer_group | ✓ | ✓ | · | the four with source code (quant, crm, social, game) |
| type, labels, series_observed, cardinality_bound | ✓ | · | · | quant, crm, social, game, pay, iot, batch — every series |
| aggregation / window | ✓ | · | · | every `series` row that is not a raw counter |
| columns[] (typed) | · | ✓ | ✓ | crm, social, game, pay, iot, batch, quant (fills) |
| sample_rate | · | ✓ | ✓ | social, iot, pay, batch |
| row_estimated | · | · | ✓ | crm, pay, iot, batch |

Read down the three shape columns: `series` and `fact`/`snapshot` share identity, ownership and sourcing metadata, and
their shape-specific fields are otherwise disjoint. That is the property that lets one schema describe all seven without
a field being carried by a row that cannot use it.

Nothing here is used by exactly one domain, which is the test that the model is general rather than one project's
vocabulary with extra fields bolted on.

---

### 2.8 `unit` has the same problem `type` had, and a row-level one is not enough

§2.2's rule was "physical facts belong to the source". `unit` was exempted from that rule, and it fits neither side
cleanly: it is semantic, but the same business quantity is stored in two scales. §1.5 already shows it — a settlement
gauge in **major** currency units beside an authorisation table whose `amount_minor` is in **minor** units. A replica
written in minor units under a row whose `unit` says major is off by 100 with a clean `check` pass, and §1.5's stated trap
is precisely that unit mismatch.

| option | how | cost |
|---|---|---|
| **A. `unit` moves into every source** | each physical home declares its own unit | no canonical answer to "what is this number"; the row stops having a meaning |
| **B. `unit` stays canonical on the row, `sources[].unit_scale` declares the physical multiplier** | default `1`; a replica in minor units declares `unit_scale: 100` | one more field per source |

**Recommendation: B.** The row keeps one semantic truth (`unit: major_currency_units`) and a physical difference between
homes is *stated* rather than hidden — which is also what a reader of the Parquet copy needs in order to divide by 100.
Option A pushes the ambiguity into every consumer that aggregates across homes; B confines it to one number per source.

### 2.7 The tape must cite the registry revision it was produced under

`gen` already writes `.paul/registry.stamp.json` with `git_sha`, `registry_sha256` and `exposition_sha256` (F1). That
answers "which contract was current when this was generated" and nothing more: the **run** — the tape, the Parquet
manifest, the batch output — has to record the `registry_sha256` it was produced under, or a month-old tape will be
evaluated against today's registry. A unit or a `sample_rate` that changed last week silently mis-evaluates last month's
data, with no error anywhere.

Upstream job lineage ("which DAG task wrote this table") is *not* the same gap and is deferrable: offline work joins on
`run_id` and time window, not on a job name, and `sources[].locator` plus `producer_group` is enough to find the data.

So: the run manifest carries `registry_sha256`. That is a contract on the producer, not a new registry field.

## 3. Open decisions

1. **`sources[]` — adopt it?** It is a schema change, and it is the only way to answer "where does this live" when the
   answer is two places. Without it, replica copies become duplicate rows and the name is no longer unique.
   *Recommendation: adopt now.*
2. **`cardinality_bound` as an integer plus a note?** Adopt, otherwise the budget rule is unenforceable.
3. **`sample_rate` in v0.1.0?** Keep it, but **not unchecked**: a float in `(0, 1]`, validated by `check`, with a
   change on an `active` row flagged by `check`/`diff`. Declared-and-unchecked is false comfort — change 1:100 to 1:10
   in code and the registry keeps a clean pass while every denominator is 10x wrong.
   *Recommendation: adopt in this form.*
4. **`role` on every source?** A single-source row could omit it. *Recommendation: required, `primary` by default on
   write, so the matrix is uniform.*
5. **Run manifests record `registry_sha256` (§2.7).** Without it a tape has no contract version, and the whole point of
   the stamp is lost at the boundary. *Recommendation: adopt — a producer-side requirement, not a registry field.*
6. **`unit` per source: option A or B in §2.8?** *Recommendation: B — canonical `unit` on the row, `sources[].unit_scale`
   for a physical difference.* This axis was missing from the first three drafts; it is cheap now and a migration later.
7. **Environment (prod/staging) coordinates.** Not in scope, and the most likely next change: a staging Prometheus and a
   prod one hold the same series with different locators. *Recommendation: keep `locator` environment-agnostic (no
   hostnames, no db instance names) and leave the door open.*

## 4. What would force another RFAS change

Named honestly, so nobody is surprised:

- **environments** — the same data point in staging and prod (likely, above);
- **per-source shape** — a stream and a materialized snapshot of the same fact (possible, not yet needed);
- **retention windows** — payments needs `retention: 7y`; if a second domain needs it enforced, it becomes a checked
  field rather than a note;
- **lineage** — "which job produced this table" is the next question after "where does it live", and no field covers it.

`unit` per source (§2.8) was on none of these lists and is now decision 6 — found by a reviewer, not by me. That is the
argument for a review round instead of more drafting.

If any of these lands, the schema changes again. That is the cost of not having written the seven contracts first, and
the reason this document now exists before PD-6 is unblocked.
