# paul

`paul` keeps the data a service emits — metrics, events, tables and files — **lean, auditable and contractually
correct**.

A service emits hundreds of data points across stores: counters on `/metrics`, rows in an event store, tables in a
database, files in an object store. Nothing in the compiler checks that they are named and typed consistently, that
they stay bounded and are declared once, that the ones a document promises still exist, or that the ones which exist
are documented and owned. That gap is where telemetry grows and rots silently — an unbounded label, a second copy of a
quantity, a series that disappears while a dashboard shows its last value, a table whose columns drift, a document
claiming a number that was never written once.

`paul` closes it with one committed artifact — the **registry** — and one check that compares it against reality: every
data point declares where it lives, who produces it and what it promises a consumer, and every claim carries a dated
verdict (`verified`, `declared` or `missing`) instead of a guess. It is not tied to one store or one industry: it is
scored against seven unrelated domains in
[docs/supporting/DOC2-use-cases.md](docs/supporting/DOC2-use-cases.md).

## Shape, store and locator

Three questions, three fields, deliberately kept apart — conflating them is what makes a tool usable by one service only.

| axis | values | answers |
|---|---|---|
| **shape** | `series` · `fact` · `snapshot` | what kind of thing is it? |
| **store** | `prometheus` · `parquet` · `postgres` · `clickhouse` · `kafka` · `s3` · `bigquery` · … | where does it live? |
| **locator** | `metrics: http_requests`, `public.orders`, `s3://bucket/fills/dt=*/`, `topic: order-events` | how do I find it? |

The shape decides the contract — a `series` carries a type, a unit and labels; a `fact` carries an envelope and typed
promoted columns; a `snapshot` carries columns — wherever it lives. The store is a deployment choice. See
[docs/supporting/DOC3-the-store-model.md](docs/supporting/DOC3-the-store-model.md).

## The registry

`.paul/registry.json` is committed and reviewable. Each row is one data point, in three groups:

- **generated** — `type`, `unit`, `labels`, `series_observed`, `producer`, `producer_group`. `paul gen` owns these.
- **authored** — `shape`, `store`, `locator`, `stability`, `definition`, `consumer`, `owner`, `status`, `aggregation`,
  `window`, `cardinality_bound`. Written by a human, never overwritten.
- **event only** — `promoted_columns`, each with a Parquet type.

The verdict is per store and has three values, because paul cannot see inside every store and pretending otherwise is
how a tool starts lying:

| verdict | means |
|---|---|
| `verified` | an evidence adapter looked at that store and found it |
| `declared` | nobody could look — documented, unproven |
| `missing` | an adapter looked and it was not there |

`declared` is the difference between "we do not know" and "it is gone". Conflating those two is the failure this product
exists to prevent.

## Stability

| level | means | rule |
|---|---|---|
| `public` | promised to a consumer outside the team: a status page, an SLO, a published report | may not depend on `experimental`, and may not share a `producer_group` with it |
| `internal` | used to operate the service; free to change with the runbook | may depend on anything, but must still be documented |
| `experimental` | a flag, a model, a rollout; expected to change or disappear | namespaced, off by default, never load-bearing for a promise |

Stability is deliberately not named after a domain's nouns. "Core" and "strategy" described a trading service exactly
and would have meant nothing in the other six use cases.

## Commands

| command | does | flags |
|---|---|---|
| `gen` | write `.paul/registry.json` from the source tree and the evidence dumps | `--evidence <store>=<path>` (repeatable), `--lang go\|scrape`, `--root`, `--registry`, `--rules`, `--schema`, `--git-sha`, `--verdict-as-of` |
| `check` | verify the registry against the evidence and the rules | `--diff <rev>`, `--lang`, `--root`, `--registry`, `--rules`, `--schema`, `--json`, `--strict` |
| `report` | render `INVENTORY.md` and `EVENTS.md` from the registry | `--docs`, `--registry`, `--rules` |
| `inventory` | print the catalog as JSON, or per-store coverage | `--json`, `--by-store`, `--registry` |
| `version` | print the build you are running | — |

`--exposition` still works as a deprecated alias for `--evidence prometheus=…` and warns once; it is removed in the
next release.

Every command takes the same three paths by default — `.paul/registry.json`, `.paul/rules.yaml` and
`.paul/schema/registry.schema.json` — so from the repository root none of them needs a flag:

```
paul gen --lang go --root . --evidence prometheus=./metrics.txt
paul check
paul report
paul inventory --by-store
```

## Help

```
paul --help              every command, the model in one paragraph, and the exit codes
paul <command> --help    the flags and the behaviour of one command
paul version             the build, as the toolchain recorded it
```

Exit codes are the same for every command, so a pipeline needs no parser: **0** nothing to report, **1** findings
(drift, a rule broken), **2** a usage or configuration error. `check --json` emits the same findings as one document
when a script would rather not parse the text.

What `diff` will add in 0.3.0 — what appeared, vanished, or changed unit, type or stability between two registry
revisions — is **not** in this release, and the command does not exist yet.

## Continuous integration

`.github/workflows/gates.yml` runs four jobs on every pull request:

| job | what it enforces |
|---|---|
| `documents, gofmt, vet, build, tests` | `gofmt -l .` prints nothing, `go vet`, `CGO_ENABLED=0 go build`, `go test`, `actionlint` on the workflows, `bash -n` on `scripts/*.sh`, `david validate` and `david check` (0 errors **and** 0 warnings) |
| `paul self-check, report freshness, contract fixtures` | builds `./cmd/paul` and uses it: `paul check` over the committed catalog, `paul report` then `git diff --exit-code` on the generated documents, and `paul inventory --json` over all seven `testdata/contracts/` fixtures |
| `tests under the race detector` | `go test -race ./...` |
| `wave acceptance (david gate --phase)` | only on a pull request whose base is `development`: the head must be `wave/*`, the phase is read off the branch name (`wave/N-vX.Y.Z`), and `david gate --phase` must accept |

The local equivalent is one command:

```
make check        # gofmt, vet, build, go test -race, david validate, david check
```

Two rules the workflow encodes, both deliberate:

- **Only a `wave/*` branch may merge into `development`.** A task branch keeps the code gates but gets no release
  verdict, because a single card is supposed to be incomplete until the wave is whole.
- **A stale document fails the build.** `paul report` is generated from the registry, so a registry change that nobody
  re-rendered fails the diff step instead of rotting in the tree.

`main` requires those checks with a strict status check, admins included, and no force-push or deletion. The wave
acceptance job is deliberately not required, so a skipped job cannot block a release pull request.

## Status

`v0.2.0`. Read [docs/PRD.md](docs/PRD.md) for what it is meant to become, and [CONTRIBUTING.md](CONTRIBUTING.md) for
the branch, gate and review rules.

## Install

```
go install github.com/algoboy-kevin/go-paul/cmd/paul@v0.2.0    # pinned
go install github.com/algoboy-kevin/go-paul/cmd/paul@latest    # newest
paul version
```

Release archives (`paul_<version>_<os>_<arch>.tar.gz` plus `checksums.txt`) are built by `scripts/release.sh` through
[GoReleaser](https://goreleaser.com): static binaries for macOS and Linux on arm64 and amd64, with the version stamped
into `paul version`. `make snapshot` builds all four targets locally without a tag.

## Licence

MIT. See [LICENSE](LICENSE).
