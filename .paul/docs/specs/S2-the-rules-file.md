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

`.paul/rules.yaml` carries the policy half, and every default in it is domain-free:

| block | holds | whose job |
|---|---|---|
| `naming` | counter suffix, unit suffixes, dimensionless allowed | paul ships generic units, the project extends |
| `stability` | levels, forbidden dependencies, producer-group rule | paul |
| `stability.forbidden_words_in_public_names` | the words this project does not want in a public name | **the project** — paul ships an empty list |
| `budget` | labels per family, series per family, unbounded label names | paul |
| `events` | required envelope, declared types, typed promoted columns | paul |
| `status` | allowed authored values | paul |
| `ratchet` | `strict` or `new_only`, and the dead-count ratchet | paul |

That split is the whole point of DOC2: a word like `tenant` or `symbol` means something to one domain and nothing to
another, so it is configuration a project writes, never a default paul ships.

Unknown keys are an error, not a warning: a rule that silently does nothing is worse than no rule.

## Verification

Table-driven tests load a rules fixture per violation and assert the checker names the rule and the row. An unknown key
fails to load.
