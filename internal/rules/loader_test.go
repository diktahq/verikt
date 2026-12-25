package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadRules_ValidRule(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "valid.yaml", `
id: test-rule
engine: grep
description: "Test rule"
severity: error
pattern: "badPattern"
scope:
  - "**/*.go"
`)
	// Create a .go file so scope is not stale.
	writeFile(t, dir, "main.go", "package main\n")

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Len(t, rules, 1)
	assert.Len(t, statuses, 1)
	assert.Equal(t, "valid", statuses[0].Status)
	assert.Equal(t, "test-rule", rules[0].ID)
}

func TestLoadRules_InvalidNoEngine(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "bad.yaml", `
id: bad-rule
description: "Missing engine"
severity: error
pattern: "something"
scope:
  - "**/*.go"
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Len(t, statuses, 1)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "unknown engine")
}

func TestLoadRules_InvalidNoScope(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "bad.yaml", `
id: no-scope
engine: grep
description: "Missing scope"
severity: error
pattern: "something"
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Len(t, statuses, 1)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "scope")
}

func TestLoadRules_InvalidRegex(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "bad-regex.yaml", `
id: bad-regex
engine: grep
description: "Invalid regex"
severity: error
pattern: "[invalid"
scope:
  - "**/*.go"
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "pattern regex")
}

func TestLoadRules_StaleScope(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "stale.yaml", `
id: stale-rule
engine: grep
description: "Stale rule"
severity: error
pattern: "something"
scope:
  - "nonexistent/**/*.go"
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Len(t, rules, 1) // stale rules are still returned
	assert.Equal(t, "stale", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "0 files")
}

func TestLoadRules_MalformedYAML(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "malformed.yaml", `
id: [this is not valid yaml
  broken: {{}
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "invalid YAML")
}

func TestLoadRules_ASTRule(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "ast.yaml", `
id: ast-rule
engine: ast
description: "AST rule"
severity: error
detector: global-mutable-state
scope:
  - "**/*.go"
`)
	writeFile(t, dir, "main.go", "package main\n")

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Len(t, rules, 1)
	assert.Equal(t, "valid", statuses[0].Status)
	assert.Equal(t, "ast", rules[0].Engine)
}

func TestLoadRules_ASTMissingDetector(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "bad-ast.yaml", `
id: bad-ast
engine: ast
description: "Missing detector"
severity: error
scope:
  - "**/*.go"
`)

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "detector")
}

func TestLoadRules_SkipsNonYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "README.md", "# Not a rule\n")
	writeFile(t, dir, "notes.txt", "just notes\n")

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Empty(t, statuses)
}

func TestLoadRules_EmptyDir(t *testing.T) {
	dir := t.TempDir()

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Empty(t, statuses)
}

func TestValidateRule_DefaultSeverity(t *testing.T) {
	r := Rule{
		ID:      "test",
		Engine:  "grep",
		Pattern: "foo",
		Scope:   []string{"**/*.go"},
	}
	status := ValidateRule(r, "test.yaml")
	assert.Equal(t, "valid", status.Status)
}

func TestLoadRules_NumericID(t *testing.T) {
	dir := t.TempDir()
	writeRule(t, dir, "numeric.yaml", `
id: 123
engine: grep
description: "Numeric ID rule"
severity: error
pattern: "badPattern"
scope:
  - "**/*.go"
`)
	writeFile(t, dir, "main.go", "package main\n")

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Len(t, rules, 1)
	assert.Equal(t, "valid", statuses[0].Status)
	assert.Equal(t, "123", rules[0].ID)
}

func TestValidateRule_EmptyScope(t *testing.T) {
	r := Rule{
		ID:      "test",
		Engine:  "grep",
		Pattern: "foo",
		Scope:   []string{},
	}
	status := ValidateRule(r, "test.yaml")
	assert.Equal(t, "invalid", status.Status)
	assert.Contains(t, status.Error, "scope")
}

func TestValidateRule_PatternAndFileMustContain(t *testing.T) {
	r := Rule{
		ID:              "test",
		Engine:          "grep",
		Pattern:         `SELECT`,
		FileMustContain: `package`,
		Scope:           []string{"**/*.go"},
	}
	status := ValidateRule(r, "test.yaml")
	assert.Equal(t, "valid", status.Status)
}

func TestValidateRule_ASTValidDetectorInvalidSeverity(t *testing.T) {
	r := Rule{
		ID:       "test",
		Engine:   "ast",
		Detector: "global-mutable-state",
		Severity: "critical", // invalid
		Scope:    []string{"**/*.go"},
	}
	status := ValidateRule(r, "test.yaml")
	assert.Equal(t, "invalid", status.Status)
	assert.Contains(t, status.Error, "severity")
}

func TestLoadRules_DirectoryWithNoYAML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "readme.txt", "not a yaml file\n")
	writeFile(t, dir, "config.json", "{}\n")

	rules, statuses, err := LoadRules(dir, dir)
	require.NoError(t, err)
	assert.Empty(t, rules)
	assert.Empty(t, statuses)
}

func TestValidateRule_EmptyProjectRootSkipsStaleCheck(t *testing.T) {
	r := Rule{
		ID:      "test",
		Engine:  "grep",
		Pattern: "foo",
		Scope:   []string{"nonexistent/**/*.go"},
	}
	// With empty projectRoot, stale check is skipped → should be valid.
	status := ValidateRule(r, "test.yaml")
	assert.Equal(t, "valid", status.Status)
}

// --- helpers ---

func writeRule(t *testing.T, dir, name, content string) {
	t.Helper()
	err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644)
	require.NoError(t, err)
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	require.NoError(t, err)
	err = os.WriteFile(path, []byte(content), 0o644)
	require.NoError(t, err)
}

func TestValidateRule_RejectsAnInvalidScopeOrExcludePattern(t *testing.T) {
	cases := []struct {
		rule Rule
		want string
	}{
		{Rule{ID: "a", Engine: "grep", Pattern: "x", Scope: []string{`internal\**\*.go`}}, `scope[0]`},
		{Rule{ID: "b", Engine: "grep", Pattern: "x", Scope: []string{"**/*.go"}, Exclude: []string{`gen\**`}}, `exclude[0]`},
		{Rule{ID: "c", Engine: "grep", Pattern: "x", Scope: []string{"[abc/**"}}, `scope[0]`},
		{Rule{ID: "d", Engine: "grep", Pattern: "x", Scope: []string{"**/*.go"}, Exclude: []string{"/abs/**"}}, `exclude[0]`},
		// Both bad: scope is reported, every time.
		{Rule{ID: "e", Engine: "grep", Pattern: "x", Scope: []string{"/abs/**"}, Exclude: []string{`gen\**`}}, `scope[0]`},
	}
	for _, c := range cases {
		for run := 0; run < 20; run++ {
			got := ValidateRule(c.rule, c.rule.ID+".yaml")
			if got.Status != "invalid" || !strings.Contains(got.Error, c.want) {
				t.Fatalf("rule %s: want invalid naming %s, got %s %q", c.rule.ID, c.want, got.Status, got.Error)
			}
		}
	}
}

// A linked rule is not read (INV-002), so it did not run, so the check may not
// pass. Leaving it out without a word would look the same as a rule that found
// nothing.
func TestLoadRulesReportsALinkedRuleAsInvalid(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	rulesDir := filepath.Join(project, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))
	shared := filepath.Join(outside, "shared.yaml")
	require.NoError(t, os.WriteFile(shared,
		[]byte("id: shared\nengine: grep\nseverity: error\npattern: x\nscope: [\"**\"]\n"), 0o644))
	require.NoError(t, os.Symlink(shared, filepath.Join(rulesDir, "shared.yaml")))

	loaded, statuses, err := LoadRules(rulesDir, project)

	require.NoError(t, err)
	assert.Empty(t, loaded)
	require.Len(t, statuses, 1)
	assert.Equal(t, "shared.yaml", statuses[0].Filename)
	assert.Equal(t, "invalid", statuses[0].Status)
	assert.Contains(t, statuses[0].Error, "is a symlink")
}

// A linked folder of rules stopped the whole check, and with -o json nothing was
// printed. Its rules do not run, so the check must fail, but with its results.
func TestALinkedRulesFolderIsReportedAsInvalid(t *testing.T) {
	for _, linked := range []string{".verikt", ".verikt/rules", ".verikt/rules/shared"} {
		t.Run(linked, func(t *testing.T) {
			project := t.TempDir()
			link := filepath.Join(project, filepath.FromSlash(linked))
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(t.TempDir(), link))

			loaded, statuses, err := LoadRules(filepath.Join(project, ".verikt", "rules"), project)

			require.NoError(t, err)
			assert.Empty(t, loaded)
			require.Len(t, statuses, 1)
			assert.Equal(t, "invalid", statuses[0].Status)
			assert.Contains(t, statuses[0].Error, "is a symlink")
		})
	}
}

func TestLoadRulesReadsEveryRuleOrSaysWhyNot(t *testing.T) {
	project := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(project, "a.go"), []byte("package a\n"), 0o644))
	rulesDir := filepath.Join(project, ".verikt", "rules")
	const rule = "id: %s\nengine: grep\nseverity: error\npattern: x\nscope: [\"**\"]\n"
	for name, content := range map[string]string{
		"top.yaml":       fmt.Sprintf(rule, "top"),
		"team/deep.yml":  fmt.Sprintf(rule, "deep"),
		"two.yaml":       fmt.Sprintf(rule, "one") + "---\n" + fmt.Sprintf(rule, "two"),
		"ends.yaml":      fmt.Sprintf(rule, "ends") + "---\n",
		"builtin.yaml":   "id: god\nengine: ast\nseverity: error\ndetector: god-package\nscope: [\"**\"]\n",
		"team/again.yml": fmt.Sprintf(rule, "top"),
	} {
		writeFile(t, rulesDir, name, content)
	}

	loaded, statuses, err := LoadRules(rulesDir, project)

	require.NoError(t, err)
	ids := make([]string, 0, len(loaded))
	for _, r := range loaded {
		ids = append(ids, r.ID)
	}
	why := map[string]string{}
	for _, s := range statuses {
		if s.Status != "valid" {
			why[s.Filename] = s.Error
		}
	}
	assert.ElementsMatch(t, []string{"top", "deep", "ends"}, ids)
	assert.Len(t, why, 3)
	assert.Contains(t, why["two.yaml"], "more than one YAML document")
	assert.Contains(t, why["builtin.yaml"], "runs it on its own")
	assert.Contains(t, why["team/again.yml"]+why["top.yaml"], `the id "top" is taken by`)
}
