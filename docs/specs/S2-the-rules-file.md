---
id: "S2"
title: "The rules file"
summary: "policy is data, not code: strictness is tuned in .paul/rules.yaml without a build"
state: "draft"
requirements: [R2, R3, R9]
needs: []
paths: [.paul/rules.yaml]
blocked: false
body: ""
---

## Contract

`.paul/rules.yaml` carries the policy half, and every default in it is domain-free:

| block | holds | whose job |
|---|---|---|
| `naming` | counter suffix, unit suffixes, dimensionless allowed, identifier and column conventions, per-store overrides | paul ships generic units, the project extends per store |
| `stability` | levels, forbidden dependencies, producer-group rule | paul |
| `stability.forbidden_words_in_public_names` | the words this project does not want in a public name | **the project** — paul ships an empty list |
| `budget` | labels per family, series per family, unbounded label names | paul |
| `events` | required envelope, declared types, typed promoted columns | paul |
| `status` | allowed authored values | paul |
| `ratchet` | `strict` or `new_only`, and the dead-count ratchet | paul |

A naming convention is held against the **identifier the store knows the data point by** — the family in a
`metrics:` locator, the table in a `public.orders` locator, the topic in a `topic:` locator — not against the registry's
row name. A row may be named after the dashboard while the store spells it differently, and the convention is about what
the store holds. A locator that names no identifier (an `s3://…` path) has no identifier to hold to a convention, so a
rule stated for such a store is reported **inert** rather than silently skipped.

Every naming key must be written out, even when empty: a partially specified `naming` block is refused at load, so a
convention cannot be half-applied by omission.

That split is the whole point of DOC2: a word like `tenant` or `symbol` means something to one domain and nothing to
another, so it is configuration a project writes, never a default paul ships.

Unknown keys are an error, not a warning: a rule that silently does nothing is worse than no rule.

### Naming, per store

A name is a fact about a store, not about a data point: the same data point is a family name in Prometheus, a table name
in Postgres and a path in a lake. So `naming` holds a **shared default** that every store inherits, and under
`naming.stores` one block per store that overrides only the keys it states:

```yaml
naming:
  counter_suffix: _total          # the shared default, inherited by every store
  unit_suffixes: [_seconds, _bytes, _total]
  allow_dimensionless: true
  case: ""                        # no convention stated
  stores:
    prometheus: {allow_dimensionless: false}
    postgres: {case: snake_case, column_case: snake_case, require_created_at: true}
    parquet: {column_case: snake_case, require_partition_key: true}
    kafka: {topic_pattern: '^[a-z][a-z0-9-]*$'}
```

| key | holds | reaches |
|---|---|---|
| `counter_suffix` | what a counter's name ends in | any source whose `type` says counter |
| `unit_suffixes` | the endings that name a unit | any source whose `type` is set and is not counter |
| `allow_dimensionless` | a name with no unit and no unit suffix is legal | the same sources; while it is `true` the unit rule does not run |
| `case` | `snake_case`, `camelCase` or `PascalCase` | the name a store knows a data point by: a family, a table, a topic |
| `required_prefix` | the prefix that name must start with | the same name |
| `column_case` | the case convention for a column | a table, an object or a topic home, which are the homes that declare columns |
| `require_created_at` | a row-shaped home must declare a `created_at` column | the same homes |
| `require_partition_key` | an object-store locator must carry a `key=value` segment | a `parquet`/`s3` locator |
| `topic_pattern` | the regular expression a topic name matches | a `topic:` locator |
| `dynamic_names` | the authored exemptions for a name paul cannot resolve | Prometheus families |

Three rules make the per-store half safe to adopt:

- **A key in a store block must name a store in `stores.allowed`.** A convention for a store no row may name can never
  run, so it is refused at load rather than sitting in the file looking enforced.
- **A store block is an override, and an override that states nothing is refused.** `postgres: {case: ""}` and
  `postgres: {unit_suffixes: []}` are errors: the way to inherit is to omit the key, because a value that reads as "off"
  is how a rule goes quietly missing.
- **A rule that cannot run is reported on every run.** check prints a notice — not a finding — for a rule stated for a
  store whose homes have no such field (`naming.stores.prometheus.column_case is not enforced: a prometheus source has a
  family name and a label set, and no columns`), for a store block with no row to apply it to, and for
  `allow_dimensionless: true`, which stops the unit rule from firing. The last one is the one this mechanism exists for:
  before PD-10 the switch silently disabled the unit rule, so a project with dimensionless names believed it enforced
  units and did not. The notice uses the same shape as `rules.events.require_declared_type is not enforced in v0.1.0 …`.

A convention is keyed on the source's **store**, never on its `type`: a source with no generated type is still checked
for the shapes its store has (a table's name and columns, a topic's name), and a convention stated for one store never
reaches another. A violation names the store, the row and the field, because a reader fixing one home of a data point
needs to know which home.

## Verification

Table-driven tests load a rules fixture per violation and assert the checker names the rule and the row. An unknown key
fails to load, and so does a store block for a store `stores.allowed` does not list and an override that states nothing.
Every key above has a failing and a passing fixture, each failing one asserts the store, the row and the field it names,
and two cases state a convention for one store and prove it does not fire on a source in another.
