# Changelog

All notable changes to `paul`. Versions are `MAJOR.MINOR.PATCH`.

## Unreleased (0.1.0) — the generalised row model

The row model was written first for a trading service, and the first draft of it showed: `tier` 0/1/2 meant core /
portfolio / strategy, words that fit one domain and say nothing in the other six in
`.paul/docs/supporting/DOC2-use-cases.md`. They are replaced.

- `tier` (integers 0, 1, 2) becomes `stability`, an authored string: `public` (promised outside the team),
  `internal` (used to operate the service), `experimental` (a flag, a model, a rollout). It says what we promise a
  consumer — not where the data lives and not who owns it — which is the only axis the seven domains share.
  `gen` never writes it, and an unknown value fails to load with an error naming the row and the value.
- `producer_group` is a new generated field: the module, package or component that declares the data point. The `go`
  extractor sets it to the declaring package's path relative to the tree it read (`internal/obs`), or the package name
  when the file sits at the root of that tree; `scrape` cannot know it and leaves it empty. R3.2 reads it to notice a
  public promise living inside a component that also holds an experiment.
- `.paul/schema/registry.schema.json` follows: `tier` leaves the schema, `stability` joins the authored group as an
  enum, `producer_group` joins the generated group, and a key the schema does not name is still refused.
- The goldens under `testdata/` and `.paul/registry.json` with its stamp are regenerated from the same inputs, so
  `gen` still reproduces them byte for byte.

## Unreleased (0.1.0) — `paul gen`

`paul gen [--lang go|scrape] [--exposition PATH|URL]` writes `.paul/registry.json` from a source tree and a
Prometheus text exposition, and `.paul/registry.stamp.json` beside it.

- A row carries three groups: generated (`type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`,
  `emitted`), authored (`stability`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`,
  `cardinality_bound`) and, on an event row, `promoted_columns`. `gen` rewrites the generated half every run and
  never overwrites an authored field; the only authored field it ever writes is `status: proposed`, on a row that
  has no status at all.
- `emitted` (`exists`/`absent`) is the exposition's verdict and nothing else: a family declared in source but
  absent from the exposition is `absent`, because a source scan never grants `exists` (R4).
- `cardinality` is two fields: `series_observed` is generated (what the exposition had at scrape time) and
  `cardinality_bound` is authored (an expression over the label domains, which the `max_series_per_family` budget
  is checked against). `gen` never writes the bound.
- Two extractors behind one interface. `go` walks source with the standard library's `go/parser` and `go/ast`,
  records `producer: file:line`, and exits non-zero listing every metric name it cannot resolve statically rather
  than skipping the row. `scrape` reads a saved `/metrics` file or an http(s) URL and is language-blind.
- A scrape-only run is a **partial view**: its output says so and marks no row absent or dead, because an
  unobserved vector writes nothing to the exposition and silence is not proof of absence (R5.4).
- `.paul/schema/registry.schema.json` is the row contract and is validated on every run;
  `testdata/golden/` holds the registries `gen` reproduces byte for byte.
- `.paul/registry.stamp.json` records `git_sha`, `registry_sha256`, `exposition_sha256` and the run timestamp,
  read from git's plumbing without needing `git` installed.

## Unreleased (0.1.0) — the scaffold

No feature code yet. This is the repository bootstrap: the Go module and a `cobra` surface with `paul version`, the
product documents under `.paul/docs/` managed by `david`, the CI gates, and the convention that everything of paul's own
lives under `.paul/`.

Nothing here is a released behaviour. The first release lands when `paul gen` and `paul check` exist.
