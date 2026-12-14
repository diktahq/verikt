// Package pathglob matches project-relative paths against the glob patterns used
// in verikt.yaml (check.exclude, severity_overrides paths) and in proxy rule
// scopes.
//
// It exists because the same matcher was reimplemented per package and the copies
// disagreed. checker.isExcluded tested `strings.Contains(path, "gen")` for the
// pattern "gen/**", so excluding generated code also silently dropped every
// finding in internal/agent — including SQL injection — while config.matchesPaths,
// whose comment claimed to use "the same glob strategy", anchored the prefix
// correctly, and internal/rules had a third implementation with yet another set of
// behaviours. The same pattern string written in two places meant two things.
package pathglob

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Match reports whether a project-relative, slash-separated path matches pattern.
//
// Semantics, matching what globset does on the Rust side:
//
//	"*"       any run of characters within one path segment
//	"?"       any single character within one path segment
//	"**"      any number of segments, including none
//	"dir/**"  the directory itself and everything beneath it
//	"dir/"    same as "dir/**" — a trailing slash means a directory
//	"dir"     a bare name with no metacharacters also matches the tree below it
//
// Matching is anchored at the start of the path: "gen/**" matches "gen/a.go" but
// not "internal/gen/a.go", because a pattern that matched anywhere would silence
// findings the author never named. Use a leading "**/" for "at any depth".
func Match(pattern, path string) bool {
	pattern = strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	path = strings.TrimPrefix(filepath.ToSlash(path), "./")

	// A trailing slash, or a bare name carrying no metacharacters, names a
	// directory and so covers the tree below it. Both are how people write
	// directory patterns by habit, and both previously reached filepath.Match and
	// matched nothing.
	if trimmed, ok := strings.CutSuffix(pattern, "/"); ok {
		pattern = trimmed + "/**"
	} else if !strings.ContainsAny(pattern, "*?[") && !strings.Contains(pattern, "/") {
		if path == pattern || strings.HasPrefix(path, pattern+"/") {
			return true
		}
		return false
	}

	return matchSegments(strings.Split(pattern, "/"), strings.Split(path, "/"))
}

// matchSegments matches pattern segments against path segments, where a "**"
// segment consumes any number of path segments including none.
//
// This replaced a chain of special cases keyed on where the "**" appeared, which
// handled a leading "**/" and a trailing "/**" and silently matched nothing for
// every other position — so "internal/**/testdata/**" and "src/**/*_test.go",
// the forms people reach for first, did nothing at all.
func matchSegments(pattern, path []string) bool {
	// Both exhausted: a match. Pattern exhausted with path left over: not a
	// match, since anchoring is at both ends unless "**" says otherwise.
	if len(pattern) == 0 {
		return len(path) == 0
	}

	if pattern[0] == "**" {
		// Trailing "**" absorbs whatever remains, including nothing.
		if len(pattern) == 1 {
			return true
		}
		// Otherwise try consuming 0, 1, 2 … path segments.
		for i := 0; i <= len(path); i++ {
			if matchSegments(pattern[1:], path[i:]) {
				return true
			}
		}
		return false
	}

	if len(path) == 0 {
		return false
	}

	matched, err := filepath.Match(pattern[0], path[0])
	if err != nil || !matched {
		return false
	}
	return matchSegments(pattern[1:], path[1:])
}

// MatchAny reports whether path matches any of the patterns. An empty pattern
// list matches nothing — callers that treat "no patterns" as a catch-all must say
// so themselves, because the two readings are not interchangeable.
func MatchAny(path string, patterns []string) bool {
	for _, pattern := range patterns {
		if Match(pattern, path) {
			return true
		}
	}
	return false
}

// Validate reports why pattern can never mean what was written, or nil.
//
// It refuses what Match would silently match nothing with, or what the engine's
// globset would read differently:
//
//   - "\", which both matchers read as a glob escape, never as a separator, so
//     "internal\domain\**" matched nothing (a bracket class such as "[[]"
//     matches a metacharacter literally on both sides);
//   - an empty pattern, including a bare "./", and whitespace around one,
//     which neither matcher trims;
//   - an absolute pattern, a drive letter, or an empty, "." or ".." segment,
//     since paths are clean and project-relative;
//   - a malformed bracket class: unclosed, empty, a reversed range, or a "-"
//     that is not between two characters; and "[!", which negates in globset
//     but not in Go ("[^" negates in both). filepath.Match alone misses these
//     after a "*", and globset refuses to compile them.
//
// internal/pathglob/testdata/parity-cases.txt lists these as "invalid" rows.
func Validate(pattern string) error {
	if strings.Contains(pattern, `\`) {
		return backslashError(pattern)
	}
	if strings.TrimSpace(pattern) != pattern {
		if strings.TrimSpace(pattern) == "" {
			return errors.New("pattern is empty")
		}
		return errors.New("pattern has spaces around it, which are matched literally")
	}
	p := strings.TrimPrefix(pattern, "./")
	if p == "" {
		return errors.New("pattern is empty")
	}
	if strings.HasPrefix(p, "/") || hasDriveLetter(p) {
		return errors.New("patterns are relative to the project root and must not be absolute")
	}
	// "dir/" means the tree under dir; any other empty segment is "//".
	for _, seg := range strings.Split(strings.TrimSuffix(p, "/"), "/") {
		if err := validateSegment(seg); err != nil {
			return err
		}
	}
	return nil
}

func backslashError(pattern string) error {
	msg := `patterns use "/" between directories, not "\"`
	// "dir\**" is a separator before "**"; offer the "/" form whenever it is
	// itself valid, and the bracket class only when it is not.
	if slash := strings.ReplaceAll(pattern, `\`, "/"); Validate(slash) == nil {
		return fmt.Errorf("%s (write %q)", msg, slash)
	}
	if escapesMetachar(pattern) {
		return errors.New(msg + `; to match a metacharacter literally, put it in a bracket class: "[[]" matches "["`)
	}
	return errors.New(msg)
}

// escapesMetachar reports whether a "\" in pattern precedes a glob
// metacharacter, so it was meant as an escape, not a separator.
func escapesMetachar(pattern string) bool {
	for i := 0; i+1 < len(pattern); i++ {
		if pattern[i] == '\\' && strings.ContainsRune("[]*?{}", rune(pattern[i+1])) {
			return true
		}
	}
	return false
}

func hasDriveLetter(p string) bool {
	return len(p) >= 2 && p[1] == ':' && (p[0] >= 'a' && p[0] <= 'z' || p[0] >= 'A' && p[0] <= 'Z')
}

func validateSegment(seg string) error {
	switch seg {
	case "":
		return errors.New(`pattern has an empty segment ("//")`)
	case ".":
		return errors.New(`pattern has a "." segment; project paths never contain one`)
	case "..":
		return errors.New(`patterns are relative to the project root and must not contain ".."`)
	}
	if err := validateClasses(seg); err != nil {
		return fmt.Errorf("segment %q: %w", seg, err)
	}
	if _, err := filepath.Match(seg, ""); err != nil {
		return fmt.Errorf("segment %q does not parse: %w", seg, err)
	}
	return nil
}

// validateClasses checks every bracket class in seg the way filepath.Match
// parses one, plus the reversed range globset refuses.
func validateClasses(seg string) error {
	r := []rune(seg)
	for i := 0; i < len(r); i++ {
		if r[i] != '[' {
			continue
		}
		end, err := classEnd(r, i+1)
		if err != nil {
			return err
		}
		i = end
	}
	return nil
}

// classEnd returns the index of the "]" closing the class whose body starts at
// j, or why the class is malformed.
func classEnd(r []rune, j int) (int, error) {
	if j < len(r) && r[j] == '!' {
		// globset negates on "!" and "^"; filepath.Match only on "^".
		return 0, errors.New(`"[!" means "not" in the engine but a literal "!" in Go; write "[^" instead`)
	}
	if j < len(r) && r[j] == '^' {
		j++
	}
	for n := 0; ; n++ {
		if j >= len(r) {
			return 0, errors.New(`unclosed "["`)
		}
		if r[j] == ']' && n > 0 {
			return j, nil
		}
		if r[j] == ']' || r[j] == '-' {
			return 0, fmt.Errorf("%q must not start a bracket class or range", r[j])
		}
		lo := r[j]
		j++
		if j >= len(r) || r[j] != '-' {
			continue
		}
		if j+1 >= len(r) || r[j+1] == ']' || r[j+1] == '-' {
			return 0, errors.New(`"-" must sit between two characters`)
		}
		if r[j+1] < lo {
			return 0, fmt.Errorf("range %c-%c is reversed", lo, r[j+1])
		}
		j += 2
	}
}
