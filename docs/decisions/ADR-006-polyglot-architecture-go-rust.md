# ADR-006: Polyglot Architecture — Go Orchestrator + Embedded Rust Analysis Engine

**Status:** accepted
**Date:** 2026-03-09
**Deciders:** Daniel Gomes
**Amended:** 2026-08-15 (scope of the clean cut), 2026-12-17 — see *Amendment: what Rust owns* below

## Context

verikt's roadmap targets 7 architectures across multiple languages (Go, TypeScript, Python, Java). The current analysis engine uses `go/ast` and `go/packages`, which are Go-only. Scaling to N languages means either:

1. Reimplementing analyzers per language in Go (0% shareability for detection)
2. Using a universal parser that works across all languages

Research evaluated Go (with CGo tree-sitter), Rust, Zig, OCaml, TypeScript, and Python for the analysis engine. Key findings:

- **Tree-sitter** is the industry standard for cross-language parsing (100+ grammars)
- **Go + CGo tree-sitter**: ~3.9x slower parsing than native, breaks easy cross-compilation, ~69ns per FFI call adds up across millions of AST node traversals
- **Rust**: Native tree-sitter bindings (zero FFI overhead), `enum` types ideal for multi-language AST, proven by ast-grep and Semgrep's migration
- **Zig**: Best C interop (zero overhead to tree-sitter's C API) but pre-1.0, no ecosystem (no CLI frameworks, no YAML parsing, no TUI libraries). In a separate-binary architecture, Zig's C interop advantage disappears — Rust has the same zero-cost access plus a mature ecosystem.
- **Go CLI stack** (Cobra + Bubbletea + Viper) is unmatched and already built

No single language is best at everything. Go excels at CLI/TUI/config/templates. Rust excels at parsing/analysis/rule engines.

## Decision

Adopt a **polyglot architecture**: Go orchestrator + Rust analysis engine, communicating via **protobuf over stdin/stdout**. The Rust binary is embedded inside the Go binary via `//go:embed`.

```
┌─────────────────────────────────────────────┐
│  verikt (Go)                               │
│  CLI, TUI, config, scaffold, templates      │
└──────────────┬──────────────────────────────┘
               │ stdin/stdout (protobuf, length-prefixed)
       ┌───────▼───────────────────────┐
       │  verikt-engine (Rust)        │
       │  tree-sitter + rules engine   │
       │  analyze | check | detect     │
       └───────────────────────────────┘
```

**Go owns:** CLI (Cobra), TUI wizard (Bubbletea), config (Viper), template rendering, scaffold composition, verikt.yaml generation, output formatting.

**Rust owns:** Code parsing (tree-sitter), import graph analysis, architecture detection, anti-pattern checking, rule engine, structural queries.

**Distribution:** Rust binary embedded in Go binary via `//go:embed`. Extracted to cache on first run. Single `verikt` binary — users don't know it's polyglot. GoReleaser builds Rust engine per target platform first, then Go embeds the right one.

### Internal Protocol: Protobuf

The Go orchestrator and Rust engine communicate via **protobuf** over stdin/stdout with length-prefixed framing.

**Why protobuf over JSON/YAML/MessagePack:**

| Concern | Protobuf | JSON | MessagePack |
|---|---|---|---|
| Schema enforcement | `.proto` generates Go + Rust types — compile-time safety | Hand-maintained structs can silently drift | Same as JSON |
| Parse speed | 5-10x faster than JSON | Baseline | 2-3x faster |
| Streaming | Length-prefixed messages, natural incremental delivery | Needs NDJSON workaround | Possible but awkward |
| Debugging | `--debug` flag dumps as JSON | Human-readable by default | Binary, needs tooling |

**Protocol design:**

```protobuf
// engine.proto — the contract between Go and Rust

message AnalyzeRequest {
  string project_path = 1;
  string language = 2;
  string architecture = 3;
  repeated Rule rules = 4;
}

message EngineMessage {
  oneof payload {
    ProgressUpdate progress = 1;
    Finding finding = 2;
    AnalysisComplete complete = 3;
    EngineError error = 4;
  }
}

message ProgressUpdate {
  uint32 files_parsed = 1;
  uint32 total_files = 2;
}

message Finding {
  string file = 1;
  uint32 line = 2;
  string rule = 3;
  Severity severity = 4;
  string message = 5;
}

message AnalysisComplete {
  string architecture_detected = 1;
  float confidence = 2;
}
```

The `.proto` file generates matching types on both sides. A field rename or type change breaks compilation in both Go and Rust — mismatches are caught at build time, not runtime.

**Streaming:** The Rust engine sends length-prefixed `EngineMessage` packets as findings are discovered. Go reads and displays them incrementally — progress bars, real-time findings on large codebases.

**User-facing formats remain YAML:** verikt.yaml, rule definitions, manifests — all human-readable YAML. Protobuf is purely internal, invisible to users.

## Consequences

### Positive

- **~85% shareability** across language providers. Engine and rule framework are 100% shared. Per-language tree-sitter queries are needed for language-specific anti-patterns (~10 query files per language).
- **Zero FFI overhead** for analysis — Rust calls tree-sitter natively
- **Keep the entire Go CLI stack** — no rewrite of wizard, renderer, config
- **Compile-time contract enforcement** — protobuf schema prevents Go/Rust struct drift
- **Streaming support** — progress and findings delivered incrementally
- **Proven model** — Semgrep (OCaml + C + Rust), Hugo (Go + embedded Dart Sass), Turborepo (Go + Rust)
- **Each component uses the best language for its job**

### Negative

- **Two build toolchains** — CI needs both Go and Rust, cross-compilation for Rust per GOOS/GOARCH. This is the highest-risk item — every release touches it.
- **Two languages for contributors** — CLI contributors need Go, engine contributors need Rust. Clear boundary mitigates this.
- **Protobuf toolchain** — adds `protoc` + `prost` (Rust) + `protoc-gen-go` to the build. One-time setup cost.
- **Embedded binary size** — adds ~5-10MB to the verikt binary (total ~20-25MB)
- **Anti-pattern queries are per-language work** — 12 of 14 current detectors are Go-semantic (goroutines, `init()`, nil maps, type assertions, exported-symbol counts). Only `domain_imports_adapter` and `mvc_in_hexagonal` are structural and carry over. Each new language needs its own anti-pattern query set.

### Timeline

- **v1.x** — Pure Go. Ship with `go/ast`. No Rust yet.
- **v2.0** — Introduce Rust engine. Protobuf protocol + tree-sitter + YAML rules. Clean replacement of `go/ast` analysis (no fallback — clean cut).
- **v3.0** — TypeScript provider via new tree-sitter grammar + queries in the Rust engine. Go CLI unchanged.

## Scope of the clean cut (amended 2026-08-15)

The clean cut applies to **code analysis**: dependency graphs, anti-patterns and
function metrics. `verikt check` fails with `ErrEngineRequired` rather than
analysing Go with a second implementation, because two implementations
disagreed silently and which one ran depended on whether a binary resolved.

**Proxy grep rules are excluded from it.** `internal/rules/grep.go` keeps a Go
implementation, for one reason: a platform with no engine build — Windows today
— must still be able to evaluate rules at all, and a literal clean cut would
make `verikt check --proxy-rules` unusable there rather than degraded.

Two conditions make that safe, and both are enforced:

- **Which implementation ran is reported.** `RunResult.GrepEngine` records it and
  the terminal output says so when it was the Go one. The original harm was not
  that two implementations existed; it was that nothing said which had answered.
- **They must agree.** `TestGrepFindingParityBetweenGoAndEngine` runs the same
  rules through both and compares findings, not merely statuses. It failed when
  their directory skip lists drifted apart, which is how that divergence was found.

An engine that is present but *fails* is not a reason to run the other one:
`RunRules` returns `ErrGrepEngineFailed`. The fallback exists for absence, not
for failure.

## Amendment: what Rust owns

*2026-12-17.* "Rust owns" above lists architecture detection. It does not: architecture and
convention detection stay in Go, in `internal/analyzer/detector/` against `go/packages`,
because they need type information tree-sitter does not give. ADR-011 records this and sets
the boundary as syntax versus semantics, not Go versus Rust. The Rust engine owns parsing,
import graphs, anti-patterns, metrics and grep rules.

The engine embedding and `verikt check` wiring described above as the plan have shipped:
`internal/engineclient/embed_engine*.go` embeds the engine, and `verikt check` fails with
`ErrEngineRequired` where no engine resolves.

## Alternatives Considered

| Alternative | Why rejected |
|---|---|
| Pure Go + CGo tree-sitter | 3.9x parse slowdown, breaks cross-compilation, no sum types for AST |
| Pure Rust rewrite | Loses Cobra + Bubbletea CLI stack, massive rewrite cost |
| Pure Zig | Pre-1.0, no ecosystem (CLI, YAML, TUI). C interop advantage irrelevant in separate-binary model |
| OCaml | Semgrep is leaving it for Rust, tiny contributor pool |
| Go shelling out to ast-grep | External dependency, less control over rule engine |
| Rust as C shared library (.so/.dylib) | Back to CGo cross-compile pain |
| JSON for internal protocol | No schema enforcement, Go/Rust structs can drift silently, slower parsing |
| MessagePack for internal protocol | No schema enforcement (same drift risk as JSON), not human-debuggable |
