---
id: DOC2
title: "paul - use cases that force the model to stay general"
kind: use-cases
state: current
summary: "Seven unrelated domains scored against the same schema, rules and commands, with the quant case kept only as one of them"
links: []
body: ""
---

# use cases

paul is not a tool for one product. The model has to hold for a service that trades, one that sells software, one that
streams video to millions of phones, one that runs matches, one that moves money, one that watches a factory, and one
that only runs batch jobs at night.

The test of generality is not a design review. It is this document: every use case below must be expressible with the
**same schema** (S1), the **same rule keys** (S2) and the **same commands**, with no new field, no special case, and no
word from one domain appearing in another. Any place where that fails is a defect in paul, not in the use case.

The trading case is here because it is where the tool came from — and it appears **first only because it was first in
time**. It gets no field, no rule and no vocabulary of its own.

---

## 1. Market-making service (the origin case)

| | |
|---|---|
| data points | spread capture per symbol, quote presence, order refusals, position limits |
| **public** | account equity, venue connectivity, order-refusal rate — anyone on call needs these |
| **internal** | per-quote presence ratio, margin headroom |
| **experimental** | per-strategy edge estimates, model offsets, arm/block decisions |
| cardinality trap | `symbol` × `side` × `venue`; a per-`cloid` label is unbounded and must be rejected |
| events | fills, order intents, refusals — each with a monotonic timestamp so causality survives a clock step |
| what a generic model must catch | a strategy family owning 70% of the exposition while the account-level dashboard depends on it |

## 2. CRM SaaS (multi-tenant)

| | |
|---|---|
| data points | API request rate, queue depth per tenant, sync lag, seat usage, webhook delivery failures |
| **public** | API availability and latency — published on a status page with a written SLO |
| **internal** | per-tenant queue depth, worker concurrency |
| **experimental** | a new sync engine behind a flag, per-customer rollout percentages |
| cardinality trap | `tenant_id` is a label bomb: one series per customer, thousands of customers. It belongs in an event, or in a bounded bucket label (`plan`), never raw |
| events | every webhook attempt, every sync run with its outcome |
| what a generic model must catch | a status-page metric that silently stopped emitting while the SLO page kept last value |

## 3. Social feed

| | |
|---|---|
| data points | feed render latency, impressions, candidate counts, cache hit ratio, ranking-score distributions |
| **public** | latency and error rate — the SLO a consumer of the API is promised |
| **internal** | cache hit ratio, candidate volume per request |
| **experimental** | a new ranking model, a per-experiment multiplier |
| cardinality trap | `user_id` and `content_id` are unbounded; `experiment` is bounded and fine until someone adds the variant hash |
| events | impressions, clicks, hides — sampled, with a weight so downstream can correct |
| what a generic model must catch | an experiment metric that was promoted to a public dashboard, so the public promise now depends on a flag that gets deleted |

## 4. Multiplayer game backend

| | |
|---|---|
| data points | tick duration, match duration, players per match, region latency, server allocation time |
| **public** | matchmaking success rate, join latency — what a player experiences |
| **internal** | per-region allocation, tick jitter |
| **experimental** | a new matchmaking algorithm, a new map rotation |
| cardinality trap | `match_id` is unbounded and dies in minutes; `region` is small and stable; `map` grows with content |
| events | match start, match end with result, player disconnect with reason |
| what a generic model must catch | a per-match series that was never cleaned up, so cardinality grows every match forever |

## 5. Payments and billing

| | |
|---|---|
| data points | authorisation rate, settlement lag, chargeback count, invoice generation time, retry outcomes |
| **public** | authorisation success rate and settlement delay — a contractual number reported to merchants |
| **internal** | retry queue depth, provider failover state |
| **experimental** | a new fraud model, a new provider integration |
| cardinality trap | `merchant_id`, `card_id`, `invoice_id` are all unbounded; `currency` is bounded at ~180 and is fine |
| events | every authorisation attempt, every settlement, every refund — these are the audit trail and may never be dropped |
| what a generic model must catch | a money metric whose unit silently changed from minor to major units, so a dashboard multiplies by 100 without anyone noticing |

## 6. IoT fleet / factory

| | |
|---|---|
| data points | device online ratio, telemetry lag, firmware version distribution, sensor error counts |
| **public** | fleet availability — the number in the customer contract |
| **internal** | per-gateway buffering, backfill rate |
| **experimental** | a new firmware rollout cohort |
| cardinality trap | `device_id` is the worst case in this document — one series per device across millions; `firmware` and `cohort` are bounded and useful |
| events | device heartbeat gaps, firmware updates, sensor faults |
| what a generic model must catch | a firmware-version label that is really a build hash, so every deploy creates new series forever |

## 7. Nightly batch pipeline

| | |
|---|---|
| data points | rows processed, job duration, input freshness, failed partitions, output lag |
| **public** | data freshness and completeness — what downstream analysts are promised |
| **internal** | per-partition timing, worker utilisation |
| **experimental** | a new partitioning scheme |
| cardinality trap | `partition` (date) grows without bound if kept as a label; `table` is bounded and useful |
| events | one row per job run: started, finished, failed, with input and output counts |
| what a generic model must catch | a freshness metric that only exists if a job ran, so a job that stopped running looks healthy by being absent |

---

## What the use cases force

Read the seven together and the model has to be domain-free. Concretely:

1. **The stability axis is about the promise, not the technology.** Every one of the seven distinguishes *what we promise
   a consumer* from *what we use to operate the thing* from *what we are still deciding about*. That is the only axis all
   seven share. Naming it after a trading book, a team, or a datastore would fit one and fail six.
2. **No project's words may live in paul.** `tenant_id` matters to a CRM and means nothing to a game; `symbol` matters to
   a market maker and means nothing to a CRM. Whatever a project wants to forbid in a public name — a subsystem, a model
   name, a deprecated spelling — is **configuration the project writes**, not a default paul ships.
3. **Cardinality is expressed in label domains, never in a domain's nouns.** `4 shards × 6 methods = 24` and
   `30 symbols × 2 sides × 1 venue = 60` are the same expression with different words. The rules file holds the shape, the
   project fills the words.
4. **The event envelope carries only what every domain needs.** A monotonic timestamp, a sequence, a run identity, a
   type, and a payload. `venue` and `symbol` are a trading project's promoted columns, not envelope fields.
5. **An absence must be detectable in every domain** — the status-page metric, the job that stopped running, the match
   series that grows forever. That is one check, and it cannot be written in terms of any single domain's nouns.
6. **The reports cannot be named after a domain's layers.** A `CORE.md` is meaningless to a CRM; the same table sorted by
   stability is meaningful to all seven.

If a future change to paul cannot be explained in the terms above, it is a change for one project, and it belongs in that
project's rules file.
