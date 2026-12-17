# ADR-005: Project Structure — internal/ + providers/ Layout

**Status:** accepted
**Date:** 2026-02-14
**Deciders:** Daniel Gomes
**Amended:** 2026-12-17 — the file-by-file tree in the Decision was replaced by the four placements it encoded; the tree had drifted from the code

## Context

verikt needs a Go project structure that supports: CLI entry point, multiple internal packages (analyzer, scaffolder, config, output), language providers with embedded templates, and a clean public API surface. The structure must accommodate growth from 1 provider (Go) to many.

## Constraints

- Must follow Go conventions (cmd/, internal/, pkg/)
- Embedded templates (embed.FS) require specific directory placement
- Provider code must be isolatable for future plugin extraction (ADR-001)
- internal/ packages are not importable by external code (private)
- pkg/ packages are the public API (if any)

## Decision

Four placements, each with its reason under Rationale:

```
verikt/
  cmd/verikt/   # CLI entry point: main.go only calls the CLI root
  internal/     # every core package, command logic in internal/cli/
  providers/    # one package per language at the root, each with its embedded templates
```

There is no `pkg/`. The file-level layout lives in the repository; this record holds only
the placements above.

## Rationale

### Why `internal/` for core packages?

Core packages (cli, config, analyzer, scaffold, engineclient, output) are implementation details. They should not be imported by external consumers. This gives us freedom to refactor without breaking external users.

### Why `providers/` at root (not `internal/providers/`)?

Providers are designed for future extraction to separate binaries (ADR-001). Keeping them at root level makes the extraction path clear: `providers/golang/` becomes its own module. Additionally, `providers/golang/templates/` needs embed.FS directives that are cleaner at a dedicated package level.

### Why not `pkg/`?

No public Go API is planned for v1. If we add one later (e.g., for programmatic embedding of verikt), it would go in `pkg/verikt/`. Not creating it now avoids premature abstraction.

### Why `internal/cli/` separate from `cmd/verikt/`?

`cmd/verikt/main.go` is minimal (just calls CLI root). All command logic lives in `internal/cli/` so it can be tested without building the binary. Each command is a separate file for easy navigation.

## Consequences

- All core logic is in `internal/` — maximum refactoring freedom
- Provider code at `providers/` level signals intentional extraction boundary
- embed.FS directives in `providers/golang/templates/` keep template loading clean
- New languages add a new directory under `providers/` (e.g., `providers/php/`)
- No public Go API initially — add `pkg/` only if external consumption is needed
