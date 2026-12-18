# Agent Skills Guidelines

## In plain terms

verikt reaches an agent through the `verikt guide` output and the CLI commands it names. A skill or slash command that verikt ships is the exception to that: it exists only for a task whose prompt an engineer would not think to write and that the guide cannot route the agent to on its own. `verikt:init` is the one such skill today.

**Purpose:** Keeps verikt's shipped skills and slash commands from growing into a second interface that duplicates what the guide and the CLI already give the agent.

## Rules

- A skill or slash command shipped by verikt (embedded from `internal/cli/skills/` and installed by `verikt setup`) MUST NOT be added for an action the agent can reach from the `verikt guide` output and the CLI commands it names.

## Examples

### Correct

`verikt:init` is a skill. `verikt init` opens a TUI that does not run in an agent session, and a project without a `verikt.yaml` has no guide to route the agent, so the architecture interview has no other way to reach it.

### Incorrect

A `/verikt:add-capability` slash command that runs `verikt add <capability> && verikt guide`. The guide already names `verikt add`, and an engineer asking "add kafka" gets the same result with no skill.

## When NOT to apply

When both hold: (a) the prompt an engineer would need is non-obvious, and (b) the `verikt guide` output alone does not route the agent to the right action, as with a project that has no `verikt.yaml` yet.

## Provenance

Replaces ADR-009 (CLI as Agentic Engineering Infrastructure), whose one editing-time rule this is. The 2026-12-17 governance audit classified ADR-009 as a guideline: it weighed no alternatives, and its other statements were product positioning.
