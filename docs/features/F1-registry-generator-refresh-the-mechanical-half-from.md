---
id: "F1"
title: "Registry generator: refresh the mechanical half from code and exposition"
layer: "internal"
state: "planned"
needs: []
optional_needs: []
specs: [S1]
requirements: [R1, R4, R5]
paths: [internal/registry, internal/extract]
blocked: false
body: ""
---

## Outcome

`paul gen` writes `.paul/registry.json`: for every data point it finds, the mechanical fields come from the source
(provenance) and the exposition (existence), and every authored field already in the file is preserved.

Every run also writes a snapshot stamp — `git_sha`, `registry_sha256`, `exposition_sha256` — archived with the run
manifest, so a tape from last month resolves against the contract that produced it instead of today's. A saved
exposition is enough to prove existence at an instant; it is not enough to interpret a month-old range query, and that
difference is why the stamp exists.

`emitted` (`exists`/`absent`) is generated and never authored: the exposition decides it. `status` (`active`, `idle`,
`deprecated`, `proposed`) is authored and never generated. The first draft of this feature conflated the two.

Two extractors ship: `go` (AST walk over `prometheus.NewDesc` and the recorder row structs, adds `producer: file:line`)
and `scrape` (reads a `/metrics` text exposition or a saved fixture, language-blind).

The **schema, the checks and the reports** are identical whichever extractor produced the rows. **The row sets are not**,
and that difference is a fact about Prometheus rather than a flaw: an unobserved `GaugeVec` writes nothing to `/metrics`
— no series, no HELP, no TYPE — so a scrape-only run cannot see a declared-but-never-observed metric at all, while the Go
extractor can. A scrape-only run therefore declares itself a **partial view** in its output and may never mark a row
absent or dead; a strict absence check requires source plus exposition, or an explicit `--expected` list. Absence can
only be proven by something that could have seen the series and did not.

## Boundary

Does not decide stability, stores, definitions, aggregation or consumers — those are authored. Does not resolve a
revision from a month ago: it stamps the current one, and `diff` (F4, 0.2.0) compares two. Does not start a service, and does not query a
Prometheus server: it reads an exposition file or a URL the operator passes.

## Acceptance

Given two saved expositions of the same service, one from before a family stopped emitting and one from after, the same
input produces rows that differ exactly in `emitted` and `series_observed` — which is the failure this tool exists to catch.
