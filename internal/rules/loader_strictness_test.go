package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRuleFileWithAnUnknownKeyIsInvalid is the regression test for a rule that
// read as valid and enforced the opposite of what its author wrote.
//
// The rule schema is tagged kebab-case (`must-not-contain`) while verikt.yaml is
// snake_case throughout (`may_depend_on`, `severity_overrides`, `max_lines`), so
// the wrong style is the natural guess rather than a typo. `yaml.Unmarshal`
// discarded the unmatched key, leaving MustNotContain empty — and an empty
// MustNotContain is indistinguishable from "no exclusion requested", so the rule
// loaded as valid and then flagged, at error severity, the very line its author
// had written the key in order to exclude.
//
// The run reported `PROXY RULES (1 valid, 0 invalid, 0 stale)` throughout.
func TestRuleFileWithAnUnknownKeyIsInvalid(t *testing.T) {
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rulesDir, "ctx.yaml"), []byte(
		`id: ctx-required
engine: grep
severity: error
description: pass a context
pattern: 'doWork\('
must_not_contain: "ctx"
scope:
  - "**/*.go"
`), 0o644))

	loaded, statuses, err := LoadRules(rulesDir, dir)
	require.NoError(t, err)

	require.Len(t, statuses, 1)
	assert.Equal(t, "invalid", statuses[0].Status,
		"a key the schema does not define must not load as a valid rule")
	assert.Contains(t, statuses[0].Error, "must_not_contain",
		"the error must name the key that was not understood")
	assert.Empty(t, loaded, "an invalid rule is not handed to the engine")
}

// TestRuleFileTypoNamesTheIntendedKey covers the other half: the suggestion must
// come from the rule schema, not from verikt.yaml's. A rule author who mistypes
// `severity` should be pointed at `severity`, not at a key from a different file.
func TestRuleFileTypoNamesTheIntendedKey(t *testing.T) {
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rulesDir, "typo.yaml"), []byte(
		`id: typo
engine: grep
severty: error
description: m
pattern: 'x'
scope:
  - "**/*.go"
`), 0o644))

	_, statuses, err := LoadRules(rulesDir, dir)
	require.NoError(t, err)
	require.Len(t, statuses, 1)

	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, `did you mean "severity"`)
}

// TestValidRuleFileStillLoads keeps the strictness from rejecting the schema it
// is meant to protect. Every key here is one the rule schema defines.
func TestValidRuleFileStillLoads(t *testing.T) {
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rulesDir, "ok.yaml"), []byte(
		`id: ctx-required
engine: grep
severity: error
description: pass a context
ref: docs/decisions/ADR-006-polyglot-architecture-go-rust.md
pattern: 'doWork\('
must-not-contain: "ctx"
scope:
  - "**/*.go"
exclude:
  - "**/*_test.go"
`), 0o644))

	loaded, statuses, err := LoadRules(rulesDir, dir)
	require.NoError(t, err)

	require.Len(t, statuses, 1)
	assert.NotEqual(t, "invalid", statuses[0].Status, "error: %s", statuses[0].Error)
	require.Len(t, loaded, 1)
	assert.Equal(t, "ctx-required", loaded[0].ID)
	assert.Equal(t, "ctx", loaded[0].MustNotContain,
		"the correctly spelled key populates the field the enforcement reads")
}
