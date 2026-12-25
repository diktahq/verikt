package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/diktahq/verikt/internal/treewalk"
	"go.yaml.in/yaml/v3"
)

// LoadRules reads all .yaml files from rulesDir, parses them, and validates each rule.
// Returns the parsed rules and their validation statuses.
func LoadRules(rulesDir, projectRoot string) ([]Rule, []RuleStatus, error) {
	rel, err := filepath.Rel(projectRoot, rulesDir)
	if err != nil {
		return nil, nil, fmt.Errorf("read rules directory %s: %w", rulesDir, err)
	}
	entries, links, err := treewalk.ReadDir(projectRoot, rel)
	if err != nil {
		return nil, nil, fmt.Errorf("read rules directory %s: %w", rulesDir, err)
	}

	allRules := make([]Rule, 0, len(entries))
	// A linked rule is not read, and a rule that does not run must not pass.
	statuses := linkedRules(links)

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !isRuleFile(name) {
			continue
		}

		path := filepath.Join(rulesDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			statuses = append(statuses, RuleStatus{
				Filename: name,
				Status:   "invalid",
				Error:    fmt.Sprintf("cannot read file: %v", err),
			})
			continue
		}

		var rule Rule
		if err := yaml.Unmarshal(data, &rule); err != nil {
			statuses = append(statuses, RuleStatus{
				Filename: name,
				Status:   "invalid",
				Error:    fmt.Sprintf("invalid YAML: %v", err),
			})
			continue
		}

		status := ValidateRule(rule, name, projectRoot)
		statuses = append(statuses, status)

		if status.Status == "valid" || status.Status == "stale" {
			allRules = append(allRules, status.Rule)
		}
	}

	return allRules, statuses, nil
}

func isRuleFile(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// linkedRules reports every rule file that is a symlink as invalid.
func linkedRules(links []string) []RuleStatus {
	var statuses []RuleStatus
	for _, name := range links {
		if isRuleFile(name) {
			statuses = append(statuses, RuleStatus{
				Filename: name,
				Status:   "invalid",
				Error:    "is a symlink, and verikt reads nothing outside the project: put the rule itself here",
			})
		}
	}
	return statuses
}

// ValidateRule checks a single rule for correctness and returns its status.
//
// The returned status carries the rule with its defaults applied, and that is
// the rule to run. The severity default used to be set on this function's
// by-value copy after the status was built, so it reached neither the caller
// nor the status: the engine read the empty severity as info, and a rule
// documented to fail the check passed it.
func ValidateRule(r Rule, filename, projectRoot string) RuleStatus {
	if r.Severity == "" {
		r.Severity = "error"
	}
	status := RuleStatus{
		Rule:     r,
		Filename: filename,
		Status:   "valid",
	}

	// Required fields.
	if strings.TrimSpace(r.ID) == "" {
		status.Status = "invalid"
		status.Error = "missing required field: id"
		return status
	}

	if r.Engine != "grep" && r.Engine != "ast" {
		status.Status = "invalid"
		status.Error = fmt.Sprintf("unknown engine %q (must be grep or ast)", r.Engine)
		return status
	}

	if r.Severity != "error" && r.Severity != "warning" {
		status.Status = "invalid"
		status.Error = fmt.Sprintf("invalid severity %q (must be error or warning)", r.Severity)
		return status
	}

	if len(r.Scope) == 0 {
		status.Status = "invalid"
		status.Error = "missing required field: scope"
		return status
	}
	// Before the stale check: a pattern that cannot match makes the scope
	// empty, and "scope matches 0 files" would name the symptom, not the cause.
	if err := validateScopePatterns(r); err != nil {
		status.Status = "invalid"
		status.Error = err.Error()
		return status
	}

	// Engine-specific validation.
	switch r.Engine {
	case "grep":
		if r.Pattern == "" && r.FileMustContain == "" {
			status.Status = "invalid"
			status.Error = "grep engine requires at least one of: pattern, file-must-contain"
			return status
		}
		// Validate regex compilation.
		if r.Pattern != "" {
			if _, err := regexp.Compile(r.Pattern); err != nil {
				status.Status = "invalid"
				status.Error = fmt.Sprintf("invalid pattern regex: %v", err)
				return status
			}
		}
		if r.MustContain != "" {
			if _, err := regexp.Compile(r.MustContain); err != nil {
				status.Status = "invalid"
				status.Error = fmt.Sprintf("invalid must-contain regex: %v", err)
				return status
			}
		}
		if r.MustNotContain != "" {
			if _, err := regexp.Compile(r.MustNotContain); err != nil {
				status.Status = "invalid"
				status.Error = fmt.Sprintf("invalid must-not-contain regex: %v", err)
				return status
			}
		}
		if r.FileMustContain != "" {
			if _, err := regexp.Compile(r.FileMustContain); err != nil {
				status.Status = "invalid"
				status.Error = fmt.Sprintf("invalid file-must-contain regex: %v", err)
				return status
			}
		}

	case "ast":
		if strings.TrimSpace(r.Detector) == "" {
			status.Status = "invalid"
			status.Error = "ast engine requires: detector"
			return status
		}
		if !IsKnownDetector(r.Detector) {
			status.Status = "invalid"
			status.Error = fmt.Sprintf("unknown detector %q", r.Detector)
			return status
		}
	}

	// Check for stale scope (matches 0 files).
	if projectRoot != "" {
		files, err := ExpandScope(r.Scope, r.Exclude, projectRoot, nil)
		if err == nil && len(files) == 0 {
			status.Status = "stale"
			status.Error = "scope matches 0 files"
		}
	}

	return status
}

// validateScopePatterns refuses a scope or exclude pattern pathglob.Validate
// refuses. Both are globs, not regular expressions.
func validateScopePatterns(r Rule) error {
	// A slice, not a map: with both fields bad, scope is reported every run.
	for _, group := range []struct {
		field    string
		patterns []string
	}{{"scope", r.Scope}, {"exclude", r.Exclude}} {
		for i, p := range group.patterns {
			if err := pathglob.Validate(p); err != nil {
				return fmt.Errorf("%s[%d] %q: %w", group.field, i, p, err)
			}
		}
	}
	return nil
}
