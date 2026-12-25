package rules

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/diktahq/verikt/internal/project"
	"github.com/diktahq/verikt/internal/treewalk"
	"go.yaml.in/yaml/v3"
)

// LoadRules reads the rule files in rulesDir and the folders below it, and returns the
// rules that can run with the status of every file. A folder that does not exist holds
// no rules.
func LoadRules(rulesDir, projectRoot string) ([]Rule, []RuleStatus, error) {
	p, err := project.TextFiles(projectRoot)
	if err != nil {
		return nil, nil, err
	}
	loaded, statuses := loadRules(rulesDir, p)
	return loaded, statuses, nil
}

func loadRules(rulesDir string, p project.Project) ([]Rule, []RuleStatus) {
	var loaded []Rule
	// A linked rule is not read, and a rule that does not run must not pass.
	files, statuses := ruleFiles(rulesDir)
	fileOf := map[string]string{}
	for _, name := range files {
		rule, err := readRule(filepath.Join(rulesDir, filepath.FromSlash(name)))
		if err != nil {
			statuses = append(statuses, invalid(name, err.Error()))
			continue
		}
		status := ValidateRule(rule, name)
		if other := fileOf[rule.ID]; status.Status == "valid" && other != "" {
			status = invalid(name, fmt.Sprintf("the id %q is taken by %s", rule.ID, other))
		}
		if status.Status == "valid" {
			fileOf[rule.ID] = name
			if len(ExpandScope(rule.Scope, rule.Exclude, p.Files)) == 0 {
				status.Status, status.Error = "stale", "scope matches 0 files"
			}
			loaded = append(loaded, status.Rule)
		}
		statuses = append(statuses, status)
	}
	return loaded, statuses
}

// ruleFiles lists the rule files below rulesDir, relative to it. What it cannot list,
// and every symlink, comes back as an invalid rule: one shared folder that verikt does
// not follow must not take the results of all other checks along.
func ruleFiles(rulesDir string) (files []string, statuses []RuleStatus) {
	// The rules lie in .verikt/rules, and either of the two can be a symlink.
	root := filepath.Dir(filepath.Dir(rulesDir))
	base := filepath.Join(filepath.Base(filepath.Dir(rulesDir)), filepath.Base(rulesDir))
	var list func(dir string)
	list = func(dir string) {
		entries, links, err := treewalk.ReadDir(root, filepath.Join(base, dir))
		if errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err != nil {
			statuses = append(statuses, invalid(filepath.ToSlash(filepath.Join(base, dir)), "no rule in it ran: "+err.Error()))
			return
		}
		for _, name := range links {
			if !isRuleFile(name) && path.Ext(name) != "" {
				continue // no rule, and no folder of them
			}
			statuses = append(statuses, invalid(path.Join(dir, name),
				"is a symlink, and verikt reads nothing outside the project: put the rule itself here"))
		}
		for _, entry := range entries {
			name := path.Join(dir, entry.Name())
			if entry.IsDir() {
				list(name)
			} else if isRuleFile(name) {
				files = append(files, name)
			}
		}
	}
	list(".")
	return files, statuses
}

// readRule reads the one rule in a file. A key that no rule has and a second rule after
// a "---" are errors: both were dropped, and the rule checked less than it says.
func readRule(file string) (Rule, error) {
	var rule Rule
	data, err := os.ReadFile(file)
	if err != nil {
		return rule, fmt.Errorf("cannot read file: %w", err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&rule); err != nil && !errors.Is(err, io.EOF) {
		return rule, fmt.Errorf("invalid YAML: %w", err)
	}
	var next any
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) && (err != nil || next != nil) {
		return rule, errors.New("holds more than one YAML document: give each rule a file of its own")
	}
	return rule, nil
}

func invalid(filename, why string) RuleStatus {
	return RuleStatus{Filename: filename, Status: "invalid", Error: why}
}

func isRuleFile(name string) bool {
	return strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml")
}

// ValidateRule checks a single rule for correctness and returns its status.
//
// The returned status carries the rule with its defaults applied, and that is
// the rule to run. The severity default used to be set on this function's
// by-value copy after the status was built, so it reached neither the caller
// nor the status: the engine read the empty severity as info, and a rule
// documented to fail the check passed it.
func ValidateRule(r Rule, filename string) RuleStatus {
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
		if builtInOnly[r.Detector] {
			status.Status = "invalid"
			status.Error = fmt.Sprintf("detector %q looks at the whole project and is no rule: `verikt check` runs it on its own, so delete this file", r.Detector)
			return status
		}
		if !IsKnownDetector(r.Detector) {
			status.Status = "invalid"
			status.Error = fmt.Sprintf("unknown detector %q", r.Detector)
			return status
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
