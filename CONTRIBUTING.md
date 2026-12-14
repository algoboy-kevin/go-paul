# Contributing to paul

This project builds `paul`, a CLI that keeps a service's telemetry and its committed registry in step. The product
requirements are in [.paul/docs/PRD.md](.paul/docs/PRD.md); read them first. Agents also read [AGENTS.md](AGENTS.md).

## Where the product documents live

Everything of paul's own lives under `.paul/`. That is deliberate and it is the convention the owner wants for the other
tools too: a tool's material is not scattered through `docs/`, it is one directory that can be listed, archived or
diffed as a unit.

```
.paul/docs/          david's docs root — PRD, requirements/, features/, specs/
.paul/rules.yaml     the rule set paul enforces
.paul/registry.json  the contract
.paul/schema/        registry and event-envelope schemas
```

`.david/` is david's own workspace (its config, guides and schema). Do not merge it into `.paul/`.

## Branches

| Branch | Holds | Who changes it |
|---|---|---|
| `main` | released code and docs; every commit is a tagged release or a patch on one | only by a release merge (below) |
| `development` | the next release | docs-only changes directly; code only by pull request |
| `wave/N-<slug>` | one release's worth of tasks, when a release is cut as a wave | pull requests from task branches; merged by the PM |
| `pd/PD-<n>-<slug>` | one task (one feature or one issue) | the task's branch, deleted after merge |

## What counts as docs-only

A change is **docs-only** when every changed path matches this allowlist:

- `.paul/docs/**`
- `*.md` in the repository root (`README.md`, `CONTRIBUTING.md`, `AGENTS.md`, `CHANGELOG.md`)
- `LICENSE`

Everything else is **code**, even when it is a Markdown, JSON or YAML file: `go.mod`, `go.sum`, `.github/**`,
`.paul/rules.yaml`, `.paul/registry.json`, `.paul/schema/**`, `cmd/**`, `internal/**`. When in doubt it is code.

## The rule

- **Docs-only changes** are committed directly to `development`.
- **Code changes** need a pull request into `development`: **one PR per task**, from a branch named
  `pd/PD-<n>-<slug>`, where `PD-<n>` is the task's card key on the `paul` kanban board.
- Nobody pushes code directly to `development` or `main`, and nobody uses `--no-verify` to get past a hook.
- A task is small enough to review in one sitting. Starting point to tune, not a law: keep a PR near 400 changed lines
  excluding tests and golden files, and split the task when it grows past that.

## A task, start to finish

1. The task card names the goal, the files the task may change (its write roots), the gates to run and the acceptance
   conditions. Change only those files.
2. Work on the task branch. Record the baseline of each gate before editing.
3. Run the gates (below) and keep their real output.
4. Open a pull request into `development`. Title: `type(scope): summary (PD-<n>)`. Body: the card key, the gates run
   with their results, and what the change does **not** prove.
5. After review and green gates the PR is **squash-merged**, so `development` has one commit per task.
6. The card closes with the merge commit.

Types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `build`.

## Releases

`development` is reviewed as a whole before a release:

1. Run all gates on `development`, plus `david gate --phase <version>` once the phase exists.
2. Open one pull request `development` to `main`. Its description is the release notes, the gate results and the list of
   what was not verified.
3. After approval, merge so the release is one visible merge, tag `vX.Y.Z` on `main`, and merge `main` back into
   `development`.
4. A fix to a released version is a patch: branch from the tag, merge to `main`, tag `vX.Y.(Z+1)`, merge back into
   `development`.

## Gates

Run from the repository root; all must pass before a PR is opened:

```
gofmt -l .            # prints nothing
go vet ./...
go build ./...
go test -race ./...
david validate        # 0 problems
david check           # 0 errors, 0 warnings
```

Additional gates a task names (for example golden-file or CLI tests) are listed on its card. Never loosen an assertion,
skip a test or edit a gate to make it pass; a failing gate is a finding to report.

## Go conventions

- **Framework at the surface, standard library inside pure packages.** For the CLI, `cobra` is the ruled choice for
  `cmd/paul`, as it is in `go-david`. Inside `internal/**` (pure logic), add a dependency only when it removes real
  complexity, and justify it in the PR: what it does, its licence, when it was last released, and why the standard
  library is not enough.
- **No dependency on other personal or private repositories.** `paul` is standalone. Copy a small helper rather than
  import it. The one exception is deliberate and narrow: a language extractor may use the language's own parser, which
  ships with the toolchain.
- **No network, no database, no daemon, no language model** at runtime. A command reads the repository it is pointed at
  and writes nothing outside `.paul/`.
- **Static binary:** build with `CGO_ENABLED=0`. Releases target macOS and Linux on arm64 and amd64.
- Pure logic (registry merge, conformance rules, report rendering) lives in packages with no I/O; the command layer does
  the I/O. No package-level mutable state.
- Wrap errors with context (`fmt.Errorf("read %s: %w", path, err)`). Every user-facing error names the file, the field
  and the fix.
- Tests are table-driven; command behaviour is covered by golden-file and CLI tests. Prove a new test is discriminating:
  break the code under test and watch it fail.
- Output is part of the public surface: compact one-line text by default and a versioned `--json` shape. Do not change
  either without a minor or major version bump.

## Product documents

This repository manages its own product model with `david`, rooted at `.paul/docs` (see `.david/config.yaml`). Do not
create plan, progress or report files in the repository; a task's report goes on its card.
