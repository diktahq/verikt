# Invariant 001: Rules File Sizing Constraints

**Status:** active
**Date:** 2026-03-10

## Constraint

Generated rules files (from `verikt guide`) MUST stay within these bounds:

- **At most 30 instructions** per file (aim for 15-25; 30 is the hard ceiling `TestGuideOutput_InstructionCount` enforces)
- **At most 1,500 tokens** per file
- Critical rules (NEVER/ALWAYS) placed at **start and end** of file
- Each instruction paired with **motivation** (why, not just what)

### Every output shape

`verikt guide` writes a file per target: `.claude/rules/verikt-index.md` (and
`verikt-<category>.md`) for Claude Code, verikt.mdc under .cursor/rules for Cursor,
copilot-instructions.md under .github for Copilot, `.windsurfrules`, and the verikt section of
`AGENTS.md`. The bounds above apply to each of them. `TestGuideOutput_InstructionCount`
and `TestGuideOutput_TokenBudget` in `internal/guide/budget_test.go` enforce them on every file; detail that
does not fit moves into `.verikt/references/`, which agents read on demand.

### Onboarding content does not belong in a normative guide

The scaffold interview is emitted **only** in catalog-only output — the shape a
project without a `verikt.yaml` receives. A guide generated *from* a `verikt.yaml`
describes an architecture that already exists, so instructions for scaffolding a new
service steer nothing. `verikt init --ai` and the `/verikt:init` skill compose the
protocol themselves, so leaving it out loses no capability.

## Rationale

Research on LLM instruction following (2025-2026 frontier models) shows:

1. **Compliance = f(instruction_count)** — more instructions exponentially reduces full compliance. At 10 instructions, GPT-4o achieves 15% full compliance. Even Gemini 2.5 Pro only achieves 68.9% at 500 instructions. (Source: IFScale, NeurIPS 2025 Workshop — https://arxiv.org/abs/2507.11538)

2. **Position matters** — "Lost in the Middle" effect: 20%+ performance drop for instructions in the middle of context. Start and end positions get highest attention. (Source: Liu et al., TACL 2023 — https://arxiv.org/abs/2307.03172)

3. **Agentic scenarios are hardest** — best models follow <30% of instructions perfectly in agentic contexts (exactly where coding agents operate). (Source: AgentIF, NeurIPS 2025 — https://arxiv.org/abs/2505.16944)

4. **Rephrasing fragility** — even GPT-5 drops 18% with subtle prompt variations. Consistent phrasing matters. (Source: IFEval++ — https://arxiv.org/abs/2512.14754)

## Consequences of Violation

- Bloated rules files (50+ instructions) will have lower total compliance than focused ones
- Users will experience inconsistent AI agent behavior
- The value proposition of `verikt guide` degrades

## Enforcement

- Review generated output token count in `internal/guide/guide.go`
- Count instructions in generated content during tests
- `TestGuideOutput_InstructionCount` fails if any generated file has more than 30 instructions, and `TestGuideOutput_TokenBudget` if any has more than 1,500 tokens (estimated as bytes / 4, which over-counts)
- `TestGuideOutput_CriticalRulesAtStartAndEnd` fails if a generated file does not open with its agent instructions and close with `## Before You Finish`
- The motivation rule has no test; it is checked in review

## Falsifiable by

- A generated file with more than 30 instructions or more than 1,500 tokens
- A generated file whose critical guidance sits only in the middle, with neither the opening section nor the closing `## Before You Finish` carrying it
- A generated instruction with no reason stated for it
- A guide generated from a `verikt.yaml` that contains the scaffold interview
