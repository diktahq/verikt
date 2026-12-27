## In short

<!-- 1–2 plain-English sentences: what changes and why (active present tense). -->

## Summary

<!-- Explain the goal and seams changed. For multi-file or multi-layer changes, use a compact ```diff behavior map (neutral line = existing behavior, `+` = added, `-` = removed). -->

## Tradeoffs

<!-- Include when design or product trade-offs apply (bold-lead bullets); delete this section if none. -->

## Evidence

<!-- Required: exact verified head SHA and actual checks run.
- UI / screen changes: embed a screenshot or video (or Feature Map run proof), or write `No visual: <why>` (never "taken locally").
- Bug fixes: write `Red test: <command and failing output before the fix>` or `No red test: <why>`.
- State machines / formal specs: embed a generated Mermaid `/statechart` (<= 20 arrows, operator words) or `No diagram: <why>`.
- State anything still unverified honestly. -->

- Commit verified:
- Checks run:

## User docs

<!-- Path to updated user-facing docs, or `None: <why>` (delete if pure internal change with no user-facing impact). -->

## Merge Danger

**Door:** <!-- one-way | two-way (and why) -->

**Blast Radius:** <!-- exact users, flows, or services affected — and what stays unaffected -->

**Steps by hand:** <!-- manual deploy, migration, or secret step and who does it (or `None`) -->

<!-- Optional sections — include ONLY when they apply; delete unused comments:

## Attention (reviewed by <other-vendor-model>)
- Verdict: SIGN | REVISE | REFUTE
- Core safety fact (`file:line`):
- Blocking defects: None
- Copyable-template / slop flags: No flags

## Seams to walk (3–5 files)
- `path/to/file`: invariant or boundary living here
-->
