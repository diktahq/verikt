# INV-007: A Config That Does Not Mean What It Says Invalidates the Run

**Status:** active
**Date:** 2026-09-05 (recorded); enforced 2026-12-14

A key verikt does not understand MUST fail the load. It MUST NOT be discarded, and
the run MUST NOT proceed on the remainder.

The error MUST name the key and its line, and MUST suggest the intended key when one
is close enough to be a plausible typo.

## What This Means

- **Every YAML schema verikt owns decodes strictly.** `verikt.yaml`, proxy rules,
  architecture manifests, capability manifests, the feature matrix, the wizard,
  through one `config.StrictDecode`. A type that decodes itself (`FlexOption`)
  checks its own keys, because `yaml.Node.Decode` does not inherit `KnownFields`.
  A second YAML document in a file is refused: nothing would read it.
  There is no schema where an unknown key is tolerated.
- **Partial application is refused, not reported.** Findings produced from a config
  verikt only half understood are not a partial result; they are an unlabelled one.
- **The error is addressed to the person who wrote the key.** Naming a Go type the
  reader cannot look up is not an error message.
- **A suggestion is offered only when it is likely to be right.** A wrong suggestion
  is worse than none: it sends the reader to edit a key that was never the problem.

## Why

Every real configuration examined contained at least one key that did nothing.

| Project | Dead key | Consequence |
|---|---|---|
| a monorepo | `root: apps/api`, `custom_rules:` | verikt analysed the wrong tree, walked **0 Go files**, reported **0 anti-patterns on a real service**, and **exited 0** |
| a 236k-line Go service | `must_not_contain:` on a naming rule | an architecture rule that has never run |

The first is the whole argument. The user had told verikt where their code was.
verikt discarded the instruction, analysed a directory containing no Go, found
nothing, and reported success. Every part of that output was true of the tree verikt
looked at, and none of it was true of the project.

**Reporting findings from a partially-applied config is the same defect as a
swallowed exit code**: output that reads as complete when it is not. Refusing to run
is correct, not merely strict.

A check that ran against the wrong inputs and reports a pass cannot be told apart
from a real pass. Silence would have served the reader better than the tick.

## The cost, recorded

A load-time error means the user cannot run `verikt check` until they edit the config.
That converts "part of your config is dead" into "the tool does not run", which is a
worse first experience and will be some people's first experience of verikt.

Accepted, because **you cannot tell an additive unknown key from a scope-changing
one — that is what unknown means.** `custom_rules:` adds nothing if ignored;
`root:` silently redirects the entire analysis. Both are unknown keys, and verikt has
no way to sort them at load time.

The mitigation is the message, not the tolerance: name the key, name its line, and
suggest the intended spelling when there is a plausible one.

**Where the mitigation does not reach.** The suggestion threshold is two edits, and
under half the longer key, or the same word in a different grammatical number.
Candidates come only from the section the key sits in, since a key valid elsewhere
would still fail where it was written. Keys further away get no suggestion.
verikt's own published `verikt.yaml` reference documented `max_function_lines` where
the schema says `rules.functions.max_lines` — five keys wrong on the reference page
for the file every user must write, none close enough to trigger a suggestion. The
docs were fixed; the gap in the mitigation is real and is stated here rather than
implied.

## Proven by

- `internal/config/yaml_strictness_test.go` — the enumerating guard. It parses the
  Go source of production code. Only `StrictDecode`'s file and the wizard, each
  listed with its reason, may import a YAML package, so no other file can build a
  lenient decode of any kind. `yaml.Unmarshal` is banned outright. A
  `yaml.NewDecoder` may appear only inside `StrictDecode`, which must call
  `KnownFields(true)`. Every `UnmarshalYAML` method must be listed with how it
  checks its keys. A companion test feeds it each known evasion, and a
  non-vacuity check requires the walk to find more than 50 files and every
  `StrictDecode` caller, so it cannot pass by scanning nothing.
- `internal/config/unknown_keys_test.go` — that the suggestion candidates are
  derived from the schema by reflection rather than hand-listed, so a new key becomes
  a candidate without anyone remembering to add it.
- `internal/scaffold/strict_manifests_test.go` — every manifest, capability,
  feature matrix and wizard the providers ship loads through the strict parsers,
  and a misspelt key inside a wizard option is refused.
- `TestRepositoryVeriktYAMLFilesLoadStrictly` and `TestReferencePageFullExampleLoads`
  — every `verikt.yaml` in the repository, and the example users copy from the
  reference page, load.
