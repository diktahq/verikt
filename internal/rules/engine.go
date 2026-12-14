package rules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/diktahq/verikt/internal/engineclient"
	pb "github.com/diktahq/verikt/internal/engineclient/pb"
)

// ErrGrepEngineFailed reports that the Rust engine was available but could not
// evaluate the grep rules.
//
// It is deliberately not recoverable by running the Go implementation instead:
// two implementations that disagree, selected by whether a binary happened to
// work, is the failure mode this package spent a release removing elsewhere.
var ErrGrepEngineFailed = errors.New("grep engine failed")

// RunRules loads rules from rulesDir, validates them, and runs valid rules.
// If client is non-nil, all grep rules are batched into a single Rust engine
// call (faster, single file walk). If client is nil, the Go grep engine is used.
func RunRules(rulesDir, projectRoot string, allowedFiles []string, client *engineclient.Client) (*RunResult, error) {
	start := time.Now()

	result := &RunResult{}

	if _, err := os.Stat(rulesDir); errors.Is(err, fs.ErrNotExist) {
		result.Duration = time.Since(start)
		return result, nil
	}

	allRules, statuses, err := LoadRules(rulesDir, projectRoot)
	if err != nil {
		return nil, fmt.Errorf("load rules: %w", err)
	}
	result.Statuses = statuses

	// Separate grep rules from AST rules, skipping stale ones.
	staleIDs := staleRuleIDs(statuses)
	var grepRules, astRules []Rule
	for _, rule := range allRules {
		if staleIDs[rule.ID] {
			continue
		}
		switch rule.Engine {
		case "grep":
			grepRules = append(grepRules, rule)
		case "ast":
			astRules = append(astRules, rule)
		}
	}

	// Run grep rules — via the Rust engine, or the Go implementation when no
	// engine is available.
	//
	// An engine that *failed* is not a reason to run the other implementation.
	// That fallback existed and was silent, so a broken engine produced findings
	// from a second implementation the two had already been shown to disagree on,
	// with nothing in the output, the JSON or the exit code to say which had run.
	// checker.ErrEngineRequired exists to prevent exactly this, and its doc
	// comment described this situation while proxy rules kept doing it.
	//
	// With no engine at all the Go implementation still runs — otherwise a
	// platform with no engine build could not evaluate rules at all — but the
	// result records which one it was.
	if len(grepRules) > 0 {
		if client != nil {
			violations, engineStatuses, err := runGrepViaRust(client, grepRules, projectRoot, allowedFiles)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrGrepEngineFailed, err)
			}
			result.GrepEngine = GrepEngineRust
			result.Violations = append(result.Violations, violations...)
			applyEngineStatuses(result, engineStatuses, projectRoot, allowedFiles)
		} else {
			result.GrepEngine = GrepEngineGo
			result.Violations = append(result.Violations, runGrepFallback(grepRules, projectRoot, allowedFiles, result)...)
		}
	}

	// Run AST rules (Go only — Rust AST engine is v2.0).
	for _, rule := range astRules {
		violations, err := RunAST(rule, projectRoot, allowedFiles)
		if err != nil {
			markRuleError(result, rule.ID, err)
			continue
		}
		result.Violations = append(result.Violations, violations...)
	}

	result.Duration = time.Since(start)
	return result, nil
}

// runGrepFallback runs grep rules one-by-one using the Go engine.
func runGrepFallback(grepRules []Rule, projectRoot string, allowedFiles []string, result *RunResult) []RuleViolation {
	var violations []RuleViolation
	for _, rule := range grepRules {
		v, err := RunGrep(rule, projectRoot, allowedFiles)
		if err != nil {
			markRuleError(result, rule.ID, err)
			continue
		}
		violations = append(violations, v...)
	}
	return violations
}

// applyEngineStatuses updates result.Statuses with stale/invalid signals from the engine.
//
// allowedFiles is non-empty when the run covers only some files (--staged). The
// engine counts a rule's scope over the files it was given, so a rule whose
// scope holds none of them comes back STALE. Staleness of the rule against the
// whole project is LoadRules' decision, so that STALE is ignored. When Go puts
// a checked file in the rule's scope and the engine still matched nothing, the
// two disagree about the scope; that STALE stands, because passing silently
// would hide a violation in that file.
func applyEngineStatuses(result *RunResult, engineStatuses map[string]pb.RuleStatus_Status, projectRoot string, allowedFiles []string) {
	for i, s := range result.Statuses {
		engineStatus, ok := engineStatuses[s.Rule.ID]
		if !ok {
			continue
		}
		switch engineStatus {
		case pb.RuleStatus_STALE:
			if len(allowedFiles) > 0 && !scopeHoldsAny(s.Rule, projectRoot, allowedFiles) {
				continue
			}
			result.Statuses[i].Status = "stale"
			result.Statuses[i].Error = "scope matches 0 files"
		case pb.RuleStatus_INVALID:
			result.Statuses[i].Status = "invalid"
			result.Statuses[i].Error = "engine reported invalid rule"
		case pb.RuleStatus_VALID, pb.RuleStatus_STATUS_UNSPECIFIED:
			// The engine raised no objection; keep the status computed in Go.
		}
	}
}

// staleRuleIDs returns a set of rule IDs whose status is stale.
func staleRuleIDs(statuses []RuleStatus) map[string]bool {
	ids := make(map[string]bool, len(statuses))
	for _, s := range statuses {
		if s.Status == "stale" {
			ids[s.Rule.ID] = true
		}
	}
	return ids
}

// markRuleError sets a rule's status to invalid with the given error.
func markRuleError(result *RunResult, ruleID string, err error) {
	for i, s := range result.Statuses {
		if s.Rule.ID == ruleID {
			result.Statuses[i].Status = "invalid"
			result.Statuses[i].Error = fmt.Sprintf("execution error: %v", err)
			return
		}
	}
}

// scopeHoldsAny reports whether Go's scope matching puts any of files in the
// rule's scope. An error counts as a match, so the engine's STALE is kept.
func scopeHoldsAny(r Rule, projectRoot string, files []string) bool {
	matched, err := ExpandScope(r.Scope, r.Exclude, projectRoot, files)
	return err != nil || len(matched) > 0
}
