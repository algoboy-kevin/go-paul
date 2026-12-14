---
id: "S2"
title: "The rules file"
summary: "policy is data, not code: strictness is tuned in .paul/rules.yaml without a build"
state: "draft"
requirements: [R2, R3]
needs: []
paths: [.paul/rules.yaml]
blocked: false
body: ""
---

## Contract

`.paul/rules.yaml` carries the policy half: `naming` (counter suffix, unit suffixes), `tiers` (levels, forbidden
dependencies, forbidden words for tier 0), `budget` (labels, series per family, unbounded label names), `events`
(required envelope, declared types), `status` (allowed values) and `ratchet` (`strict` or `new_only`).

Unknown keys are an error, not a warning: a rule that silently does nothing is worse than no rule.

## Verification

Table-driven tests load a rules fixture per violation and assert the checker names the rule and the row. An unknown key
fails to load.
