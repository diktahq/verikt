package rules

import (
	pb "github.com/diktahq/verikt/internal/engineclient/pb"
	"github.com/diktahq/verikt/internal/project"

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

// A narrowed run ignores the engine's STALE only for a rule with no checked
// file in its scope. When Go puts a checked file in the rule's scope and the
// engine still matched nothing, the two disagree about the scope, and passing
// silently would hide a violation in that file.
func TestApplyEngineStatuses_NarrowedRunKeepsStaleWhenACheckedFileIsInScope(t *testing.T) {
	dir := setupTestProject(t, map[string]string{"main.go": "package main\n"})
	rule := Rule{ID: "r", Engine: "grep", Scope: []string{"**/*.go"}}
	result := &RunResult{Statuses: []RuleStatus{{Rule: rule, Status: "valid"}}}

	applyEngineStatuses(result, map[string]pb.RuleStatus_Status{"r": pb.RuleStatus_STALE}, narrowedTo(t, dir, "main.go"), true)

	assert.Equal(t, "stale", result.Statuses[0].Status)
}

func TestApplyEngineStatuses_NarrowedRunIgnoresStaleWhenNoCheckedFileIsInScope(t *testing.T) {
	dir := setupTestProject(t, map[string]string{"main.go": "package main\n", "README.md": "# x\n"})
	rule := Rule{ID: "r", Engine: "grep", Scope: []string{"**/*.go"}}
	result := &RunResult{Statuses: []RuleStatus{{Rule: rule, Status: "valid"}}}

	applyEngineStatuses(result, map[string]pb.RuleStatus_Status{"r": pb.RuleStatus_STALE}, narrowedTo(t, dir, "README.md"), true)

	assert.Equal(t, "valid", result.Statuses[0].Status)
}

func narrowedTo(t *testing.T, dir string, files ...string) project.Project {
	t.Helper()
	p, err := filesIn(dir, files)
	require.NoError(t, err)
	return p
}
