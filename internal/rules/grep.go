package rules

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/diktahq/verikt/internal/project"
)

// RunGrep executes a grep-engine rule against the files of p in its scope.
func RunGrep(rule Rule, p project.Project) ([]RuleViolation, error) {
	var patternRe, mustContainRe, mustNotContainRe, fileMustContainRe *regexp.Regexp
	var err error

	if rule.Pattern != "" {
		patternRe, err = regexp.Compile(rule.Pattern)
		if err != nil {
			return nil, fmt.Errorf("compile pattern for rule %s: %w", rule.ID, err)
		}
	}
	if rule.MustContain != "" {
		mustContainRe, err = regexp.Compile(rule.MustContain)
		if err != nil {
			return nil, fmt.Errorf("compile must-contain for rule %s: %w", rule.ID, err)
		}
	}
	if rule.MustNotContain != "" {
		mustNotContainRe, err = regexp.Compile(rule.MustNotContain)
		if err != nil {
			return nil, fmt.Errorf("compile must-not-contain for rule %s: %w", rule.ID, err)
		}
	}
	if rule.FileMustContain != "" {
		fileMustContainRe, err = regexp.Compile(rule.FileMustContain)
		if err != nil {
			return nil, fmt.Errorf("compile file-must-contain for rule %s: %w", rule.ID, err)
		}
	}

	var violations []RuleViolation

	for _, relPath := range ExpandScope(rule.Scope, rule.Exclude, p.Files) {
		data, text, err := readText(filepath.Join(p.Root, relPath))
		if err != nil {
			violations = append(violations, notChecked(rule, relPath, "it could not be read"))
			continue
		}
		if !text {
			continue
		}

		// File-level check: file-must-contain.
		if fileMustContainRe != nil {
			if !fileMustContainRe.Match(data) {
				violations = append(violations, RuleViolation{
					RuleID:      rule.ID,
					Engine:      "grep",
					Description: rule.Description,
					Severity:    severity(rule.Severity),
					Ref:         rule.Ref,
					File:        relPath,
					Line:        0,
					Match:       fmt.Sprintf("file does not contain pattern: %s", rule.FileMustContain),
				})
			}
		}

		// Line-level check: pattern + must-contain + must-not-contain.
		if patternRe != nil {
			lineViolations := scanLines(rule, relPath, data, patternRe, mustContainRe, mustNotContainRe)
			violations = append(violations, lineViolations...)
		}
	}

	return violations, nil
}

func scanLines(rule Rule, relPath string, data []byte, patternRe, mustContainRe, mustNotContainRe *regexp.Regexp) []RuleViolation {
	var violations []RuleViolation

	lineNum := 0
	for raw := range strings.Lines(string(data)) {
		lineNum++
		line := strings.TrimSuffix(strings.TrimSuffix(raw, "\n"), "\r")

		if !patternRe.MatchString(line) {
			continue
		}

		// Pattern matched. Now check must-contain / must-not-contain.
		if mustContainRe != nil && !mustContainRe.MatchString(line) {
			// Line matches pattern but does NOT contain required pattern → violation.
			violations = append(violations, RuleViolation{
				RuleID:      rule.ID,
				Engine:      "grep",
				Description: rule.Description,
				Severity:    severity(rule.Severity),
				Ref:         rule.Ref,
				File:        relPath,
				Line:        lineNum,
				Match:       matchText(line),
			})
			continue
		}

		if mustNotContainRe != nil && mustNotContainRe.MatchString(line) {
			// Line matches pattern AND contains forbidden pattern → violation.
			violations = append(violations, RuleViolation{
				RuleID:      rule.ID,
				Engine:      "grep",
				Description: rule.Description,
				Severity:    severity(rule.Severity),
				Ref:         rule.Ref,
				File:        relPath,
				Line:        lineNum,
				Match:       matchText(line),
			})
			continue
		}

		// If neither must-contain nor must-not-contain, the pattern match itself is the violation.
		if mustContainRe == nil && mustNotContainRe == nil {
			violations = append(violations, RuleViolation{
				RuleID:      rule.ID,
				Engine:      "grep",
				Description: rule.Description,
				Severity:    severity(rule.Severity),
				Ref:         rule.Ref,
				File:        relPath,
				Line:        lineNum,
				Match:       matchText(line),
			})
		}
	}

	return violations
}

// notChecked is the violation for a file in a rule's scope that the rule did not
// read. Without it, such a file would look the same as one with nothing in it.
func notChecked(rule Rule, file, why string) RuleViolation {
	return RuleViolation{
		RuleID:      rule.ID,
		Engine:      rule.Engine,
		Description: "this file is in the rule's scope and was not checked: " + why,
		Severity:    "error",
		Ref:         rule.Ref,
		File:        file,
	}
}

func severity(s string) string {
	if s == "" {
		return "error"
	}
	return s
}

// matchText is the source line a finding echoes: trimmed, and cut at 120 bytes.
// The engine produces the same text (grep.rs match_text); the parity tests
// compare them.
func matchText(line string) string {
	return truncate(strings.TrimSpace(line), 120)
}

// truncate cuts s to at most maxLen bytes, backing up to a rune boundary: a cut
// inside a multi-byte rune is not valid UTF-8, and JSON output turns it into a
// replacement character.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	end := maxLen
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "..."
}
