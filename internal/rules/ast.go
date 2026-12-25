package rules

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/project"
)

// detectorFunc is a per-file AST detector that returns violations.
type detectorFunc func(file *ast.File, fset *token.FileSet, relPath string) []RuleViolation

// RunAST executes an AST-engine rule by parsing Go files and running the
// named detector against them.
func RunAST(rule Rule, p project.Project) ([]RuleViolation, error) {
	fn, ok := detectorRegistry[rule.Detector]
	if !ok {
		return nil, fmt.Errorf("unknown detector %q for rule %s", rule.Detector, rule.ID)
	}

	var violations []RuleViolation
	fset := token.NewFileSet()

	for _, relPath := range ExpandScope(rule.Scope, rule.Exclude, p.Files) {
		if strings.HasSuffix(relPath, "_test.go") {
			continue
		}
		if !strings.HasSuffix(relPath, ".go") {
			continue
		}

		absPath := filepath.Join(p.Root, relPath)
		file, err := parser.ParseFile(fset, absPath, nil, parser.AllErrors)
		if err != nil {
			violations = append(violations, notChecked(rule, relPath, "it could not be parsed"))
			continue
		}

		found := fn(file, fset, relPath)
		for i := range found {
			found[i].RuleID = rule.ID
			found[i].Engine = "ast"
			found[i].Description = rule.Description
			found[i].Severity = severity(rule.Severity)
			found[i].Ref = rule.Ref
		}
		violations = append(violations, found...)
	}

	return violations, nil
}

// detectorRegistry maps detector names to their per-file implementations.
var detectorRegistry = map[string]detectorFunc{
	"global-mutable-state":          detectGlobalMutableStateRule,
	"init-abuse":                    detectInitAbuseRule,
	"init-side-effects":             detectInitSideEffectsRule,
	"naked-goroutine":               detectNakedGoroutineRule,
	"swallowed-error":               detectSwallowedErrorRule,
	"context-background-in-handler": detectContextBackgroundRule,
	"sql-concatenation":             detectSQLConcatenationRule,
	"uuid-v4-as-key":                detectUUIDv4Rule,
	"fat-handler":                   detectFatHandlerRule,
}

// builtInOnly holds the detectors that look at a whole project. `verikt check` runs
// them itself. As a rule they did nothing, and the rule passed.
var builtInOnly = map[string]bool{
	"god-package":            true,
	"domain-imports-adapter": true,
	"mvc-in-hexagonal":       true,
}

// IsKnownDetector returns true if the detector name is recognized.
//
// The registry is the single source of truth. A parallel exported slice of the
// same names sat beside it, read by nothing — dead, and writable by any
// importing package, which is why global_mutable_state reported it. It was the
// one true finding among that detector's 22, and the fix is deletion rather than
// a waiver.
func IsKnownDetector(name string) bool {
	_, ok := detectorRegistry[name]
	return ok
}
