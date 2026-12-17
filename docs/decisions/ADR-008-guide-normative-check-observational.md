# ADR-008: Guide Is Normative, Check Is Observational

**Status:** accepted
**Date:** 2026-03-14
**Deciders:** Daniel Gomes
**Amended:** 2026-12-15 — see *Amendment: where capability code lives* below

## Context

DT-006 (codebase mapping in guide) raised the question of whether `verikt guide` should scan the filesystem to show agents what directories currently exist and how they map to architectural layers. EXP-06d validated that explicit directory-to-layer mapping helps agents produce better brownfield refactoring — zero violations vs four without the mapping.

The design question: should the mapping come from the config (static, derived from `verikt.yaml` globs) or from the filesystem (dynamic, scanning actual directories at guide-generation time)?

## Decision

`verikt guide` is normative — it describes architectural intent. `verikt check` is observational — it reports what the code actually looks like. The guide does not scan the filesystem.

The codebase mapping in the guide is derived statically from `verikt.yaml` component definitions. The existing `writeLayerRules` already emits glob-based component rules (`domain/** → domain layer`). DT-006 enhances this with a human-readable mapping table, but the data source is always the config, never the filesystem (see the amendment below for verikt's embedded templates).

Unmapped directories — Go files that don't match any component — are the checker's domain, not the guide's. The guide references this with: "Run `verikt check` to identify directories not covered by any component."

## Consequences

- Guide output is reproducible: the same `verikt.yaml` and the same verikt version produce the same guide on any machine, branch, or CI environment
- Guide output is stable: adding files doesn't change the guide, only changing `verikt.yaml` or upgrading verikt does
- Guide works correctly on empty projects (just scaffolded, no code yet) — it describes the target architecture
- Token budget (INV-001) stays bounded by component count, not project size
- The SessionStart hook that regenerates the guide on `verikt.yaml` change remains correct for project changes — no need to watch for file changes. A verikt upgrade does not trigger it: re-run `verikt guide` after upgrading
- If filesystem coverage information is ever needed in the guide, it ships as an opt-in flag (`--with-coverage`), never as the default

## Amendment: where capability code lives

The category rule files `verikt guide` writes into a project (verikt-http.md and the rest) are scoped with `paths:` frontmatter, so they need to know which directories hold a capability's code. `verikt.yaml` does not say: it lists components and their globs, not which component a capability writes into.

Until this amendment, `verikt guide` answered with hand-kept maps of hexagonal directories (`adapter/httphandler/`, `adapter/postgresrepo/`). Those directories do not exist in layered, clean or TypeScript projects, so the http and data rules never loaded there.

`verikt guide` now reads a second source, embedded in the binary: verikt's own templates. Each capability's `files/` tree, mapped through the architecture manifest's `path_mappings`, says which files that capability writes. `verikt.yaml` still decides where they belong. A file is placed in the first declared component whose `in:` globs match it. When `verikt.yaml` declares no components, the architecture's default components stand in for them.

A category file's `paths:` are the globs that matched, plus the directories of the capability's files that sit outside every layer (a Dockerfile, `.github/`, `api/`). A file under a scaffolded layer that the project does not declare has no known location, so the guide names no path for it. When the project declares components and none of them owns any of a category's code, the guide writes no file for that category. An architecture with no components (flat) is scoped to the directories its templates write. When verikt ships no manifest for the architecture, only the quality file is written. The quality file is the exception: it is scoped to the language's test files (`**/*_test.go` and `testdata/**` for Go; `**/*.test.ts` and `**/*.spec.ts` for TypeScript).

This keeps the decision intact. The guide still never reads the project's tree, so it still works on an empty project. Two things change, and the Consequences above are qualified to match:

- Guide output depends on the verikt version as well as on `verikt.yaml`. A release that moves a capability's template files moves the paths the guide writes, including for projects scaffolded by an earlier release, whose files are still where that release put them. The component globs limit the damage: a path inside a scaffolded layer is named only if a declared component owns it. Files outside every layer are named by their own directory.
- Templates and their path mappings become guide input, so moving a template file is a change to guidance, not only to scaffolding.

## Alternatives Considered

**Dynamic scanning (rejected):** Scan the filesystem at `verikt guide` time, match files to components, report coverage. Rejected because: output varies by machine/branch (not reproducible), goes stale the moment a file is added (staleness inversion), token budget grows unboundedly with project size, useless on empty projects ("no directories found"), and duplicates what `verikt check` already does with orphan detection.

**Hybrid — static default + dynamic opt-in (deferred):** Static mapping always present, `--with-coverage` adds a compact coverage table from filesystem scan. Not rejected — deferred until there is evidence that coverage in the guide (vs in `verikt check`) provides value that justifies the complexity. EXP-06d validated static mapping, not dynamic.

## References

- EXP-06d: agent with explicit static mapping produced zero violations vs four without
- DT-006 design topic in Obsidian
- INV-001: rules file sizing constraints (at most 30 instructions and 1,500 tokens per file)
