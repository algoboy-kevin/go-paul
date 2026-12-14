# Changelog

All notable changes to `paul`. Versions are `MAJOR.MINOR.PATCH`.

## Unreleased (0.1.0) — `paul gen`

`paul gen [--lang go|scrape] [--exposition PATH|URL]` writes `.paul/registry.json` from a source tree and a
Prometheus text exposition, and `.paul/registry.stamp.json` beside it.

- A row carries three groups: generated (`type`, `unit`, `labels`, `series_observed`, `producer`, `emitted`),
  authored (`tier`, `store`, `definition`, `consumer`, `owner`, `status`, `aggregation`, `window`,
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
