package rules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// `verikt check --staged` passes only the staged files. A grep rule whose scope
// matches project files, none of them staged, has nothing to check in this run;
// it is not stale. Reporting it stale failed every commit that did not touch the
// rule's scope, though the guide tells agents to run `check --staged` before
// every commit.
func TestRunRules_NarrowedRunDoesNotMarkInScopeRuleStale(t *testing.T) {
	client := testEngineClient(t)
	dir := setupTestProject(t, map[string]string{
		"main.go":   "package main\n\nfunc main() {}\n",
		"README.md": "# demo\n",
	})
	rulesDir := setupRulesDir(t, dir)
	writeRule(t, rulesDir, "no-todo.yaml", `
id: no-todo
engine: grep
description: "No TODO comments"
severity: error
pattern: 'TODO'
scope:
  - "**/*.go"
`)

	result, err := RunRules(rulesDir, dir, []string{"README.md"}, client)
	require.NoError(t, err)

	require.Len(t, result.Statuses, 1)
	assert.Equal(t, "valid", result.Statuses[0].Status, "error: %s", result.Statuses[0].Error)
	assert.Empty(t, result.Violations)
}

// The control: a rule whose scope matches nothing in the whole project is stale,
// narrowed run or not.
func TestRunRules_NarrowedRunStillMarksUnmatchedScopeStale(t *testing.T) {
	client := testEngineClient(t)
	dir := setupTestProject(t, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})
	rulesDir := setupRulesDir(t, dir)
	writeRule(t, rulesDir, "no-todo-py.yaml", `
id: no-todo-py
engine: grep
description: "No TODO comments in Python"
severity: error
pattern: 'TODO'
scope:
  - "**/*.py"
`)

	result, err := RunRules(rulesDir, dir, []string{"main.go"}, client)
	require.NoError(t, err)

	require.Len(t, result.Statuses, 1)
	assert.Equal(t, "stale", result.Statuses[0].Status)
}
