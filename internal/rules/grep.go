package rules

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// RunGrep executes a grep-engine rule against files matching its scope.
func RunGrep(rule Rule, projectRoot string, allowedFiles []string) ([]RuleViolation, error) {
	files, err := ExpandScope(rule.Scope, rule.Exclude, projectRoot, allowedFiles)
	if err != nil {
		return nil, fmt.Errorf("expand scope for rule %s: %w", rule.ID, err)
	}

	var patternRe, mustContainRe, mustNotContainRe, fileMustContainRe *regexp.Regexp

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

	for _, relPath := range files {
		absPath := filepath.Join(projectRoot, relPath)

		data, err := os.ReadFile(absPath)
		if err != nil {
			violations = append(violations, notChecked(rule, relPath))
			continue
		}

		if isBinary(data) {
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

	scanner := bufio.NewScanner(stringReader(data))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()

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

// isBinary checks if data appears to be a binary file by looking for null bytes
// in the first 512 bytes.
// isBinary reports whether a file is binary, by git's test: a zero byte near its
// start. A byte that is not UTF-8 does not make it binary. That test skipped a
// script with one accented letter in an old encoding, and any file with a
// multi-byte character across the limit.
func isBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 512)], 0) >= 0
}

// notChecked is the violation for a file in a rule's scope that the rule did not
// read. Without it, such a file would look the same as one with nothing in it.
func notChecked(rule Rule, file string) RuleViolation {
	return RuleViolation{
		RuleID:      rule.ID,
		Engine:      "grep",
		Description: "this file is in the rule's scope and was not checked: it could not be read",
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

type byteReader struct {
	data []byte
	pos  int
}

func stringReader(data []byte) *byteReader {
	return &byteReader{data: data}
}

func (r *byteReader) Read(p []byte) (n int, err error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("EOF")
	}
	n = copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
