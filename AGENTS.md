# AGENTS.md

Instructions for AI coding agents working in this repository. The full rules are in [CONTRIBUTING.md](CONTRIBUTING.md);
this file is the short version. The product requirements are in [.paul/docs/PRD.md](.paul/docs/PRD.md).

## What this repository is

`go-paul` builds `paul`, a Go CLI that keeps a service's telemetry and its committed registry in step. It is
pre-release: the design is being written and there is no feature code yet. Do not invent requirements; if the PRD does
not say it, it is not required. When the PRD is ambiguous or two parts conflict, stop and report it; do not pick
silently.

## Where things live

Everything of paul's own lives under **`.paul/`**:

```
.paul/docs/       the product documents (david's docs root: PRD, requirements, features, specs)
.paul/rules.yaml  the rule set paul enforces
.paul/registry.json  the contract (committed, generated + authored halves)
.paul/schema/     the registry and event-envelope schemas
```

Do not create a top-level `docs/` directory. Do not add a second dot-directory for product material.

## Workflow rules (read before touching anything)

- **Docs-only changes** (`.paul/docs/**`, root `*.md`, `LICENSE`) go straight to the `development` branch.
- **Code changes** (anything else — including `go.mod`, `.paul/rules.yaml`, `.paul/registry.json`, `.github/**`,
  `internal/**`, `cmd/**`) need a pull request into `development`: one PR per task, from a branch `pd/PD-<n>-<slug>`.
- Never push to `main`. Never push code directly to `development`. Never use `--no-verify`.
- Change only the files your task card names (its write roots). Do not do tempting adjacent cleanups; note them in your
  report.
- Do not commit, push or open a PR unless your card says you may. By default the parent reviews your work and does the
  git steps.
- Do not create plan, progress or report files in the repository. Your report is your final message or goes on your card.
- Commit message and PR title: `type(scope): summary (PD-<n>)`.

## Go rules (short)

- The CLI surface uses `cobra`; that is the ruled choice, as in `go-david`. Inside `internal/**`, standard library
  first, and every new dependency is justified in the PR (purpose, licence, last release, why the standard library is
  not enough).
- Do not depend on any other personal or private repository. `paul` is standalone; copy a small helper instead.
- No network, database, daemon or language model at runtime; static binary (`CGO_ENABLED=0`).
- Pure logic in packages with no I/O; no package-level mutable state; wrap errors with context; user-facing errors name
  the file, the field and the fix.
- Table-driven tests; prove a new test is discriminating by breaking the code under test.

## Gates (all must pass before a PR)

```
gofmt -l .
go vet ./...
go build ./...
go test -race ./...
david validate
david check
```

Never loosen an assertion, skip a test or edit a gate to get green. A failing gate is a finding: report the real output.

## When you are unsure

Report instead of improvising: a false premise in your card, a gate you cannot satisfy, a path outside your write
roots, or a conflict between the card and the PRD.

<!-- david:begin template=1 sha256=b3ff0dd027ae0dde -->
# Working in this repository with david

This text is managed by `david`: `init` refreshes everything between its
markers. Your task card is the authority for which files you may change.

## What is where

Product files live under the docs root named in `.david/config.yaml` — read
that file first (`docs_root` defaults to `docs`). One item is one file whose
name starts with its ID: `R` requirements, `F` features, `S` specs, `REV`
reviews, `DOC` supporting documents. IDs are a kind letter and a number, such
as `R12`; a child is `R12.1`. The config also names active card statuses,
approval gates and phases. Schemas are in `.david/schema/`.

## Read the files, not your memory

`ls`, `grep` and `cat` are enough: `grep -R '^id: R12' docs`, then `cat` the
file. Read the requirement's statements and criteria; read a feature's needs
and criteria. Evidence is quoted text plus `file:line` at a named revision —
the word `passed` alone is never evidence. Shortcuts such as `david show R12`,
`list`, `graph`, `trace` and `check` are optional; the files are the truth.

## The loop: validate, check, decide

1. `david validate` — fix the field and fix named in each error, then re-run.
2. `david check` — resolve broken references, duplicate IDs, cycles and
   state gates. A pending high-severity review blocks the items it names.
3. Decide what is unblocked from `david next` and the rules in the docs.
   Work one card. By default edit no product file unless the card names it.
4. Re-run `validate` and `check`. Never write a state such as `verified`
   without its evidence, and never rewrite a state silently.

## When to stop

If docs and code disagree, a card is ambiguous, a choice is irreversible or
outside your write roots, or a review item is pending: stop and raise a
review item instead of choosing. Do not invent evidence, loosen an assertion
or skip a gate to get green. Do not create plan, progress or report files;
report in the card or your final message.

For depth, read `.david/guides/items.md`, `reviews.md` and `workflow.md`.
<!-- david:end -->
