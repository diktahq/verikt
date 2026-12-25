# Contributing to verikt

verikt is a Go CLI with an embedded Rust analysis engine. The engine binary is not
committed, so a fresh clone does **not** build until you produce it — that is the one
setup step that is not obvious, and it is first below.

## Setup

Tool versions are pinned in `.mise.toml`.

```bash
mise install                  # Go, Rust, Bun, golangci-lint, lefthook, shellcheck
mise run build-engine         # builds the Rust engine and places it for //go:embed
go build ./...
mise exec -- lefthook install # git hooks, once per clone
```

GitHub Actions does not run for this repository, so nothing checks a change after it
leaves your machine. The hooks in `lefthook.yml` are the enforcement: pre-commit runs
gofmt, golangci-lint and `go test -short` on the packages you staged (a few seconds
with a warm cache), and pre-push runs `mise run verify`. Install them. The heavy suite
runs before a release, not on every push.

### Why the second step is required

`internal/engineclient/embed.go` embeds the engine with `//go:embed`, and
`internal/engineclient/bin/` is gitignored — binaries do not belong in git. The embed
directive needs the file to exist at compile time, so without it you get:

```
pattern bin/verikt-engine-darwin-arm64: no matching files found
```

That is a missing build artefact, not a broken checkout. `mise run build-engine`
compiles the engine and copies it to the path for your platform.

The step is mandatory, not a nicety: `//go:embed` failing is a **compile** error, so
until you run it `go build`, `go vet` and `go test` all fail across the module. The
runtime fallback to Go-native analysis only covers platforms with no engine build at
all (`embed_other.go`), not a local checkout that has not produced one.

## Verifying a change

During development, run the fast gates (pre-push runs the same):

```bash
mise run verify
```

It builds, vets, checks formatting and `go mod tidy -diff`, runs `go test ./...` and
golangci-lint, and lints and tests the installer. It takes seconds with a warm cache.

Before tagging a release, run the full suite:

```bash
mise run release-check
```

It rebuilds the engine and runs its own gates (fmt, clippy, tests), re-embeds it, runs
`verify`, the race detector, a compile of freshly scaffolded projects, and verikt's check
of itself against the debt baseline. The engine is rebuilt first because measuring
against a stale embedded engine produces a passing run of the wrong binary, which has
already happened twice here: once with an older golangci-lint reporting no issues on code
a newer one rejected, once with a debt baseline measured four findings short. Nothing
else runs this suite, so a release must not skip it. `make check` runs `verify`.

The individual gates, if you need them separately:

```bash
mise run check-engine          # cargo fmt --check, clippy -D warnings, cargo test
mise run build-engine          # rebuild and re-embed before measuring anything
go test -race ./... && go vet ./...
CGO_ENABLED=0 VERIKT_BUILD_SCAFFOLDS=1 go test -count=1 -run TestScaffoldBuilds ./internal/cli
VERIKT_BUILD_SCAFFOLDS=1 go test -count=1 ./providers/golang
golangci-lint run              # the version pinned in .mise.toml
verikt check                   # verikt governs itself — see verikt.yaml
```

`TestScaffoldBuilds` scaffolds every architecture with several capability sets and runs
`go build`, `go vet` and the generated streaming tests on each result. `verikt check`
never compiles anything, so this is the only gate that catches a template combination
that does not build. It downloads the modules the generated projects import, so it
needs network access and is skipped unless `VERIKT_BUILD_SCAFFOLDS=1` is set.

`verikt check` exits non-zero only for **error**-severity findings. Warning-level
findings are real debt and are ratcheted: `.github/verikt-debt-baseline` holds the
current count, and `mise run release-check` fails if it rises. Lower it when you pay debt down. Raising it
needs a reason in the commit message.

The docs site is separate:

```bash
cd website && bun install && bun run build
```

## Changing a detector

Anti-pattern detectors live **only** in the Rust engine
(`engine/crates/engine-bin/src/antipatterns.rs`). There is no Go implementation, and
adding one is forbidden — see ADR-011. Two implementations disagreed silently for a
release, and which one ran depended on whether the embedded binary resolved.

`detectorSeverities` in `internal/engineclient/severity.go` is the single source of truth
for severity: the engine stamps every finding with the requesting rule's severity, so a
detector without an entry there is reported as a warning whatever its real severity.
`TestDetectorSeverityCoversEveryEngineDetector` fails if you add an engine detector and
forget it.

After changing the engine, rebuild and re-embed it with `mise run build-engine` —
otherwise you are still testing the previously embedded binary.

`verikt check` requires the engine for Go projects. Without it you get a clear error, not
a partial answer. `verikt analyze` is different: architecture and convention detection are
Go-side (`internal/analyzer/detector/`) because no Rust equivalent exists.

## Architecture decisions and invariants

`docs/decisions/` holds ADRs, `docs/invariants/` holds constraints that must not be
violated. Both are compiled into `.claude/rules/governance.md`, which is generated —
do not edit it by hand.

Read the invariants before changing analysis behaviour. Two are easy to break by
accident:

- **INV-002** — directory walks must skip symlinks, in Go *and* in Rust. `path.is_dir()`
  follows symlinks, so the entry itself has to be tested.
- **INV-004** — detectors never see test files. Test code legitimately does things that
  are defects in production code.

## Commits

Conventional commits, with `!` and a `BREAKING CHANGE:` trailer for anything that
changes output shape, exit codes, or configuration semantics. Release notes are
generated from commit messages, so explain *why* the change was needed — a reader six
months from now needs the reasoning, not a restatement of the diff.

Add an entry to `CHANGELOG.md` under `[Unreleased]` for anything user-visible.
