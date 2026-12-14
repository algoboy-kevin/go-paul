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

Two extractors ship: `go` (AST walk over `prometheus.NewDesc` and the recorder row structs, adds `producer: file:line`)
and `scrape` (reads a `/metrics` text exposition or a saved fixture, language-blind). The registry, the checks and the
reports are identical whichever produced the rows.

## Boundary

Does not decide tiers, definitions or consumers — those are authored. Does not start a service, and does not query a
Prometheus server: it reads an exposition file or a URL the operator passes.

## Acceptance

A registry generated from the go-mm-driver tree records the six `mm_portfolio_*` series that exist and leaves the six
that never emit out of `exists`, which is exactly the failure this tool exists to catch.
