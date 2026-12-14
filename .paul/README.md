# `.paul/` — the tool's own artifacts

This directory holds only what the `paul` tool itself reads, writes and generates. The product documents it describes —
the PRD, requirements, features, specs, the supporting documents and the two generated reports — live in `docs/`,
david's docs root (`.david/config.yaml`).

```
.paul/
  rules.yaml             the rule set paul enforces (naming, units, stability, cardinality budget)
  registry.json          the contract: one row per data point (generated + authored halves)
  registry.stamp.json    the commit and digest the last `paul gen` wrote
  schema/                the registry schema and the documented evidence shapes
```

## The two halves of the registry

`registry.json` is half generated, half authored, and the tool enforces the split:

| half | fields | who writes it |
|---|---|---|
| generated | `type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`, `verdict` | `paul gen`, every run, overwritten |
| authored | `shape`, `store`, `locator`, `stability`, `definition`, `consumer`, `owner`, `status` | a human, never overwritten |

That split is what makes the artifact trustworthy: the code cannot drift from the inventory, and the judgement stays a
reviewable diff instead of something a generator invents.

## Why a dot-directory

The material here is a contract, not documentation for browsing: it is read by the tool, by CI and by an agent. Keeping
it in a dot-directory says at a glance which files belong to the product's own machinery, and leaves `docs/` to the
product documents `david` manages.
