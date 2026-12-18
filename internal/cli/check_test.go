package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/diktahq/verikt/internal/checker"
	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/rules"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// captureStdout redirects os.Stdout, runs fn, and returns what was printed.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	fn()

	_ = w.Close()
	os.Stdout = old

	var buf bytes.Buffer
	_, err = buf.ReadFrom(r)
	require.NoError(t, err)
	return buf.String()
}

// --- filterRuleResult ---

func TestCheckFilterRuleResult_MatchingViolationsAndStatuses(t *testing.T) {
	result := &rules.RunResult{
		Duration: 100 * time.Millisecond,
		Violations: []rules.RuleViolation{
			{RuleID: "rule-a", File: "a.go", Severity: "error"},
			{RuleID: "rule-b", File: "b.go", Severity: "warning"},
			{RuleID: "rule-a", File: "c.go", Severity: "warning"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "rule-a"}, Filename: "rule-a.yaml", Status: "valid"},
			{Rule: rules.Rule{ID: "rule-b"}, Filename: "rule-b.yaml", Status: "valid"},
		},
	}

	filtered, err := filterRuleResult(result, "rule-a")
	require.NoError(t, err)

	assert.Len(t, filtered.Violations, 2)
	assert.Len(t, filtered.Statuses, 1)
	assert.Equal(t, result.Duration, filtered.Duration)
	for _, v := range filtered.Violations {
		assert.Equal(t, "rule-a", v.RuleID)
	}
	assert.Equal(t, "rule-a", filtered.Statuses[0].Rule.ID)
}

// A rule ID that matches nothing is an error, not an empty pass. This asserted
// the empty-result behaviour, which is what let `--rule <typo>` print "All proxy
// rules pass" and exit 0.
func TestCheckFilterRuleResult_NoMatch(t *testing.T) {
	result := &rules.RunResult{
		Duration: 50 * time.Millisecond,
		Violations: []rules.RuleViolation{
			{RuleID: "rule-a", File: "a.go"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "rule-a"}, Status: "valid"},
		},
	}

	_, err := filterRuleResult(result, "nonexistent")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "nonexistent")
	assert.Contains(t, err.Error(), "rule-a", "the error names the rules that do exist")
}

// --- printProxyRuleSection ---

func TestCheckPrintProxyRuleSection_AllPass(t *testing.T) {
	result := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Status: "valid"},
			{Rule: rules.Rule{ID: "r2"}, Status: "valid"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "PROXY RULES (2 valid, 0 invalid, 0 stale)")
	assert.Contains(t, out, "All proxy rules pass")
}

func TestCheckPrintProxyRuleSection_ViolationsWithLineNumbers(t *testing.T) {
	result := &rules.RunResult{
		Violations: []rules.RuleViolation{
			{RuleID: "cap-sql", Severity: "error", File: "db.go", Line: 42, Description: "raw SQL detected"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "cap-sql"}, Status: "valid"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "1 errors, 0 warnings")
	assert.Contains(t, out, "db.go:42")
	assert.Contains(t, out, "raw SQL detected")
}

func TestCheckPrintProxyRuleSection_ViolationsWithoutLineNumbers(t *testing.T) {
	result := &rules.RunResult{
		Violations: []rules.RuleViolation{
			{RuleID: "cap-no-utils", Severity: "warning", File: "utils.go", Line: 0, Description: "avoid utils package"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "cap-no-utils"}, Status: "valid"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "0 errors, 1 warnings")
	// Without line number, uses " — " separator.
	assert.Contains(t, out, "utils.go")
	assert.Contains(t, out, "avoid utils package")
	assert.NotContains(t, out, "utils.go:0")
}

func TestCheckPrintProxyRuleSection_ViolationWithMatch(t *testing.T) {
	result := &rules.RunResult{
		Violations: []rules.RuleViolation{
			{RuleID: "r1", Severity: "error", File: "x.go", Line: 10, Description: "bad", Match: "fmt.Println(secret)"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Status: "valid"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "> fmt.Println(secret)")
}

// A rule that matched no files has not passed — it did not run. Reporting
// "All proxy rules pass" alongside a stale count is the same "couldn't run
// rendered as passed" failure that verikt exists to catch.
func TestCheckPrintProxyRuleSection_InvalidAndStaleRules(t *testing.T) {
	result := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Filename: "r1.yaml", Status: "valid"},
			{Rule: rules.Rule{ID: "r2"}, Filename: "r2.yaml", Status: "invalid", Error: "missing id field"},
			{Rule: rules.Rule{ID: "r3"}, Filename: "r3.yaml", Status: "stale", Error: "scope glob matches no files"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "1 valid, 1 invalid, 1 stale")
	assert.NotContains(t, out, "All proxy rules pass")
	// Invalid and stale rules are always reported, violations or not.
	assert.Contains(t, out, "r2.yaml")
	assert.Contains(t, out, "missing id field")
	assert.Contains(t, out, "r3.yaml")
	assert.Contains(t, out, "scope glob matches no files")
}

// With every rule valid and no violations, the pass message is still correct.
func TestCheckPrintProxyRuleSection_PassMessageOnlyWhenNothingStaleOrInvalid(t *testing.T) {
	result := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Filename: "r1.yaml", Status: "valid"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "All proxy rules pass")
}

// --- exit code severity gating ---

// check --help and ErrCheckFailed both promise "error-severity violations", but
// the gate counted every violation, including warnings. An unsuppressable
// warning-level anti-pattern (god_package) made exit 0 unreachable.
func TestEvaluateCheck_OnlyErrorSeverityFailsByDefault(t *testing.T) {
	tests := []struct {
		name    string
		result  *checker.CheckResult
		want    bool
		comment string
	}{
		{
			name:   "no findings",
			result: &checker.CheckResult{},
			want:   false,
		},
		{
			name: "warning anti-pattern does not block",
			result: &checker.CheckResult{
				AntiPatternViolations: []checker.AntiPattern{
					{Name: "god_package", Severity: "warning", File: "internal/core", Message: "50 exported symbols"},
				},
			},
			want: false,
		},
		{
			name: "error anti-pattern blocks",
			result: &checker.CheckResult{
				AntiPatternViolations: []checker.AntiPattern{
					{Name: "sql_concatenation", Severity: "error", File: "db.go", Message: "raw SQL"},
				},
			},
			want: true,
		},
		{
			name: "warning dependency violation does not block",
			result: &checker.CheckResult{
				DependencyViolations: []checker.Violation{{Severity: "warning", Message: "soft"}},
			},
			want: false,
		},
		{
			name: "error dependency violation blocks",
			result: &checker.CheckResult{
				DependencyViolations: []checker.Violation{{Severity: "error", Message: "domain imports adapters"}},
			},
			want: true,
		},
		{
			name: "error in any category blocks",
			result: &checker.CheckResult{
				NamingViolations: []checker.Violation{{Severity: "error", Message: "bad name"}},
			},
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, evaluateCheck(checkOutcome{Checker: tt.result}, config.FailOnError).Failed)
		})
	}
}

func TestEvaluateCheck_NilResultPasses(t *testing.T) {
	assert.False(t, evaluateCheck(checkOutcome{}, config.FailOnError).Failed)
}

// A stale rule could not run, so it must not leave the exit code at 0.
func TestCheckRuleResultBlocks_StaleCountsAsBlocking(t *testing.T) {
	stale := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Filename: "r1.yaml", Status: "stale", Error: "scope matches 0 files"},
		},
	}
	assert.True(t, evaluateCheck(checkOutcome{Rules: stale}, config.FailOnError).Failed)

	invalid := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Filename: "r1.yaml", Status: "invalid", Error: "missing id"},
		},
	}
	assert.True(t, evaluateCheck(checkOutcome{Rules: invalid}, config.FailOnError).Failed)

	warningOnly := &rules.RunResult{
		Violations: []rules.RuleViolation{{RuleID: "r1", Severity: "warning", File: "x.go", Description: "soft"}},
		Statuses:   []rules.RuleStatus{{Rule: rules.Rule{ID: "r1"}, Status: "valid"}},
	}
	assert.False(t, evaluateCheck(checkOutcome{Rules: warningOnly}, config.FailOnError).Failed)

	errorViolation := &rules.RunResult{
		Violations: []rules.RuleViolation{{RuleID: "r1", Severity: "error", File: "x.go", Description: "hard"}},
		Statuses:   []rules.RuleStatus{{Rule: rules.Rule{ID: "r1"}, Status: "valid"}},
	}
	assert.True(t, evaluateCheck(checkOutcome{Rules: errorViolation}, config.FailOnError).Failed)

	assert.False(t, evaluateCheck(checkOutcome{Rules: nil}, config.FailOnError).Failed)
}

func TestCheckPrintProxyRuleSection_InvalidStaleWithViolations(t *testing.T) {
	result := &rules.RunResult{
		Violations: []rules.RuleViolation{
			{RuleID: "r1", Severity: "error", File: "x.go", Line: 1, Description: "bad"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Filename: "r1.yaml", Status: "valid"},
			{Rule: rules.Rule{ID: "r2"}, Filename: "r2.yaml", Status: "invalid", Error: "missing id"},
			{Rule: rules.Rule{ID: "r3"}, Filename: "r3.yaml", Status: "stale", Error: "no matches"},
		},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "r2.yaml")
	assert.Contains(t, out, "invalid")
	assert.Contains(t, out, "missing id")
	assert.Contains(t, out, "r3.yaml")
	assert.Contains(t, out, "stale")
	assert.Contains(t, out, "no matches")
}

// --- printCombinedJSON ---

func TestCheckPrintCombinedJSON_PassNoChecker(t *testing.T) {
	ruleResult := &rules.RunResult{
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "r1"}, Status: "valid"},
		},
	}

	out := captureStdout(t, func() {
		err := printCombinedJSON(checkOutcome{Rules: ruleResult}, checkVerdict{FailOn: config.FailOnError})
		require.NoError(t, err)
	})

	var parsed map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &parsed))

	// result should be "pass"
	var result string
	require.NoError(t, json.Unmarshal(parsed["result"], &result))
	assert.Equal(t, "pass", result)

	// violations[] is present and empty even with no checker result. It carried
	// omitempty, so the key vanished on a passing project and the gate published
	// in the docs — jq '[.violations[], .anti_patterns[]] | ...' — died with
	// "Cannot iterate over null" on exactly the projects that were clean.
	assertEmptyJSONArray(t, parsed, "violations")
	assertEmptyJSONArray(t, parsed, "anti_patterns")

	// proxy_rules should be present.
	_, hasProxy := parsed["proxy_rules"]
	assert.True(t, hasProxy)
}

// assertEmptyJSONArray fails unless key holds [] — not null, and not absent.
func assertEmptyJSONArray(t *testing.T, parsed map[string]json.RawMessage, key string) {
	t.Helper()
	raw, ok := parsed[key]
	require.True(t, ok, "%s must always be present so consumers can iterate it", key)
	var items []json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &items), "%s must be an array, got %s", key, raw)
	assert.Empty(t, items)
}

func TestCheckPrintCombinedJSON_FailWithCheckerViolations(t *testing.T) {
	checkerResult := &checker.CheckResult{
		DependencyViolations: []checker.Violation{
			{Category: "dependency", File: "a.go", Message: "illegal import"},
		},
		AntiPatternViolations: []checker.AntiPattern{
			{Name: "global_state", File: "b.go", Message: "global var"},
		},
	}

	out := captureStdout(t, func() {
		err := printCombinedJSON(checkOutcome{Checker: checkerResult}, checkVerdict{FailOn: config.FailOnError, Failed: true})
		require.NoError(t, err)
	})

	var parsed map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &parsed))

	var result string
	require.NoError(t, json.Unmarshal(parsed["result"], &result))
	assert.Equal(t, "fail", result)

	var violations []json.RawMessage
	require.NoError(t, json.Unmarshal(parsed["violations"], &violations))
	assert.Len(t, violations, 1)

	var antiPatterns []json.RawMessage
	require.NoError(t, json.Unmarshal(parsed["anti_patterns"], &antiPatterns))
	assert.Len(t, antiPatterns, 1)
}

func TestCheckPrintCombinedJSON_MultipleViolationTypes(t *testing.T) {
	checkerResult := &checker.CheckResult{
		DependencyViolations: []checker.Violation{{Message: "dep"}},
		StructureViolations:  []checker.Violation{{Message: "struct"}},
		FunctionViolations:   []checker.Violation{{Message: "func"}},
		NamingViolations:     []checker.Violation{{Message: "name"}},
	}

	out := captureStdout(t, func() {
		err := printCombinedJSON(checkOutcome{Checker: checkerResult}, checkVerdict{FailOn: config.FailOnError, Failed: true})
		require.NoError(t, err)
	})

	var parsed map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &parsed))

	var violations []json.RawMessage
	require.NoError(t, json.Unmarshal(parsed["violations"], &violations))
	assert.Len(t, violations, 4)
}

// --- printCombinedTerminal ---

func TestCheckPrintCombinedTerminal_NilCheckerResult(t *testing.T) {
	cfg := &config.VeriktConfig{Architecture: "hexagonal"}
	flags := &checkFlags{}

	out := captureStdout(t, func() {
		printCombinedTerminal(checkOutcome{}, cfg, flags, checkVerdict{FailOn: config.FailOnError})
	})

	assert.Contains(t, out, "verikt check — hexagonal")
	// Should not contain component info when checkerResult is nil.
	assert.NotContains(t, out, "Components:")
}

func TestCheckPrintCombinedTerminal_NilRuleResult(t *testing.T) {
	cfg := &config.VeriktConfig{Architecture: "flat"}
	flags := &checkFlags{}

	out := captureStdout(t, func() {
		printCombinedTerminal(checkOutcome{}, cfg, flags, checkVerdict{FailOn: config.FailOnError})
	})

	assert.Contains(t, out, "verikt check — flat")
	assert.NotContains(t, out, "PROXY RULES")
}

func TestCheckPrintCombinedTerminal_StagedModeTip(t *testing.T) {
	cfg := &config.VeriktConfig{Architecture: "test"}
	flags := &checkFlags{staged: true}

	out := captureStdout(t, func() {
		printCombinedTerminal(checkOutcome{}, cfg, flags, checkVerdict{FailOn: config.FailOnError})
	})

	assert.Contains(t, out, "Tip: Add to .git/hooks/pre-commit:")
	assert.Contains(t, out, "verikt check --staged")
}

func TestCheckPrintCombinedTerminal_NoStagedTipByDefault(t *testing.T) {
	cfg := &config.VeriktConfig{Architecture: "test"}
	flags := &checkFlags{staged: false}

	out := captureStdout(t, func() {
		printCombinedTerminal(checkOutcome{}, cfg, flags, checkVerdict{FailOn: config.FailOnError})
	})

	assert.NotContains(t, out, "pre-commit")
}

func TestCheckPrintCombinedTerminal_EmptyArchitectureFallback(t *testing.T) {
	cfg := &config.VeriktConfig{Architecture: ""}
	flags := &checkFlags{}

	out := captureStdout(t, func() {
		printCombinedTerminal(checkOutcome{}, cfg, flags, checkVerdict{FailOn: config.FailOnError})
	})

	assert.Contains(t, out, "verikt check — project")
}

// --- getStagedFiles parsing ---

func TestCheckGetStagedFiles_ParsesOutput(t *testing.T) {
	// We can't easily mock exec.Command, but we test the parsing logic
	// by testing the function in a git repo with no staged files.
	tmp := t.TempDir()

	// Init a git repo so the command doesn't fail.
	initGitRepo(t, tmp)

	files, err := getStagedFiles(tmp)
	require.NoError(t, err)
	assert.Nil(t, files, "no staged files should return nil")
}

func TestCheckGetStagedFiles_WithStagedFile(t *testing.T) {
	tmp := t.TempDir()
	initGitRepo(t, tmp)

	// Create and stage a file.
	require.NoError(t, os.WriteFile(tmp+"/test.go", []byte("package main\n"), 0o644))
	gitCmd(t, tmp, "add", "test.go")

	files, err := getStagedFiles(tmp)
	require.NoError(t, err)
	assert.Equal(t, []string{"test.go"}, files)
}

func TestCheckGetStagedFiles_MultipleStagedFiles(t *testing.T) {
	tmp := t.TempDir()
	initGitRepo(t, tmp)

	for _, name := range []string{"a.go", "b.go", "c.go"} {
		require.NoError(t, os.WriteFile(tmp+"/"+name, []byte("package main\n"), 0o644))
	}
	gitCmd(t, tmp, "add", "a.go", "b.go", "c.go")

	files, err := getStagedFiles(tmp)
	require.NoError(t, err)
	assert.Len(t, files, 3)
	assert.Contains(t, files, "a.go")
	assert.Contains(t, files, "b.go")
	assert.Contains(t, files, "c.go")
}

func TestCheckGetStagedFiles_NotAGitRepo(t *testing.T) {
	tmp := t.TempDir()

	_, err := getStagedFiles(tmp)
	assert.Error(t, err)
}

// --- ErrCheckFailed sentinel ---

func TestCheckErrCheckFailed_IsSentinelError(t *testing.T) {
	assert.EqualError(t, ErrCheckFailed, "architecture check failed")
	assert.True(t, errors.Is(ErrCheckFailed, ErrCheckFailed))
}

// --- Edge cases ---

func TestCheckFilterRuleResult_NilRunResult(t *testing.T) {
	// Passing a nil RunResult should not panic — the function dereferences r,
	// so this documents the current behavior (expected panic).
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when filterRuleResult receives nil, but got none")
		}
	}()
	_, _ = filterRuleResult(nil, "any-rule")
}

func TestCheckFilterRuleResult_EmptyRuleID(t *testing.T) {
	result := &rules.RunResult{
		Duration: 10 * time.Millisecond,
		Violations: []rules.RuleViolation{
			{RuleID: "rule-a", File: "a.go", Severity: "error"},
			{RuleID: "rule-b", File: "b.go", Severity: "warning"},
		},
		Statuses: []rules.RuleStatus{
			{Rule: rules.Rule{ID: "rule-a"}, Status: "valid"},
		},
	}

	_, err := filterRuleResult(result, "")

	// An empty rule ID matches nothing, which is the unknown-rule case.
	require.Error(t, err)
}

func TestCheckPrintCombinedJSON_NilBothResults(t *testing.T) {
	out := captureStdout(t, func() {
		err := printCombinedJSON(checkOutcome{}, checkVerdict{FailOn: config.FailOnError})
		require.NoError(t, err)
	})

	var parsed map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(out), &parsed))

	var result string
	require.NoError(t, json.Unmarshal(parsed["result"], &result))
	assert.Equal(t, "pass", result)

	// The finding arrays are always iterable; proxy_rules is genuinely absent
	// when no rules ran, which is a different statement from "no findings".
	assertEmptyJSONArray(t, parsed, "violations")
	assertEmptyJSONArray(t, parsed, "anti_patterns")
	assertEmptyJSONArray(t, parsed, "waived")
	_, hasProxy := parsed["proxy_rules"]
	assert.False(t, hasProxy)
}

func TestCheckPrintProxyRuleSection_ZeroCounts(t *testing.T) {
	result := &rules.RunResult{
		Statuses: []rules.RuleStatus{},
	}

	out := captureStdout(t, func() { printProxyRuleSection(result) })

	assert.Contains(t, out, "PROXY RULES (0 valid, 0 invalid, 0 stale)")
	// No rules defined is not a pass. This asserted the green tick, which is why
	// the vacuous "✓ All proxy rules pass" for checks that do not exist survived.
	assert.NotContains(t, out, "All proxy rules pass")
	assert.Contains(t, out, "no proxy rules defined")
}

// helpers

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	gitCmd(t, dir, "init")
	gitCmd(t, dir, "config", "user.email", "test@test.com")
	gitCmd(t, dir, "config", "user.name", "Test")
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.CommandContext(context.Background(), "git", args...)
	c.Dir = dir
	// Ignore the developer's own git config (a global commit.gpgsign, say).
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestFilterCheckerResultByFiles(t *testing.T) {
	result := &checker.CheckResult{
		DependencyViolations: []checker.Violation{
			{File: "domain/order.go", Message: "bad import"},
			{File: "adapter/http/handler.go", Message: "wrong dep"},
			{File: "service/order.go", Message: "circular"},
		},
		FunctionViolations: []checker.Violation{
			{File: "domain/order.go", Message: "too long"},
			{File: "port/repo.go", Message: "too many params"},
		},
		AntiPatternViolations: []checker.AntiPattern{
			{File: "adapter/http/handler.go", Message: "naked goroutine"},
			{File: "cmd/main.go", Message: "init abuse"},
		},
	}

	filtered := filterCheckerResultByFiles(result, []string{"domain/order.go", "adapter/http/handler.go"})

	assert.Len(t, filtered.DependencyViolations, 2, "should keep domain + adapter dep violations")
	assert.Len(t, filtered.FunctionViolations, 1, "should keep only domain function violation")
	assert.Len(t, filtered.AntiPatternViolations, 1, "should keep only adapter anti-pattern")

	assert.Equal(t, "domain/order.go", filtered.DependencyViolations[0].File)
	assert.Equal(t, "adapter/http/handler.go", filtered.DependencyViolations[1].File)
	assert.Equal(t, "domain/order.go", filtered.FunctionViolations[0].File)
	assert.Equal(t, "adapter/http/handler.go", filtered.AntiPatternViolations[0].File)
}

func TestFilterCheckerResultByFiles_EmptyDiff(t *testing.T) {
	result := &checker.CheckResult{
		DependencyViolations: []checker.Violation{
			{File: "domain/order.go", Message: "bad import"},
		},
	}

	filtered := filterCheckerResultByFiles(result, nil)

	assert.Empty(t, filtered.DependencyViolations)
}

func TestFilterRuleResultByFiles(t *testing.T) {
	result := &rules.RunResult{
		Violations: []rules.RuleViolation{
			{File: "domain/order.go", RuleID: "cap-001"},
			{File: "service/svc.go", RuleID: "cap-002"},
			{File: "adapter/pg/repo.go", RuleID: "cap-003"},
		},
	}

	filtered := filterRuleResultByFiles(result, []string{"service/svc.go"})

	assert.Len(t, filtered.Violations, 1)
	assert.Equal(t, "service/svc.go", filtered.Violations[0].File)
}

func TestFunctionMetricSpec_CarriesConfiguredLimits(t *testing.T) {
	spec, err := functionMetricSpec(config.FunctionRules{MaxLines: 80, MaxParams: 4, MaxReturnValues: 2})
	require.NoError(t, err)
	assert.Equal(t, int32(80), spec.MaxLines)
	assert.Equal(t, int32(4), spec.MaxParams)
	assert.Equal(t, int32(2), spec.MaxReturns)
}

func TestFunctionMetricSpec_RejectsNegativeLimit(t *testing.T) {
	_, err := functionMetricSpec(config.FunctionRules{MaxParams: -1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max_params")
}

func TestFunctionMetricSpec_RejectsLimitAboveInt32(t *testing.T) {
	_, err := functionMetricSpec(config.FunctionRules{MaxLines: math.MaxInt32 + 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "max_lines")
}
