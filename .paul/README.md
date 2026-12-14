# `.paul/` — everything of paul's own

One directory, so the tool's material can be listed, archived or diffed as a unit. Nothing of paul's belongs at the
repository root or in a top-level `docs/`.

```
.paul/
  docs/            david's docs root: PRD, requirements/, features/, specs/
  rules.yaml       the rule set paul enforces (naming, units, tiers, cardinality budget)
  registry.json    the contract: one row per data point (generated + authored halves)
  schema/          the registry schema and the event-envelope schema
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

The material is a contract, not documentation for browsing: it is read by the tool, by CI and by an agent, and it
should be obvious at a glance which files belong to the product's own machinery. `david` follows the same convention
with `.david/`, and the product documents it manages live here rather than in `docs/`.
