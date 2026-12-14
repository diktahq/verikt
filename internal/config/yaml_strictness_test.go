package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// yamlDecodeAllowlist names decode sites that may legitimately accept a key the
// schema does not define, with the reason. A file is listed here only when the
// document being read belongs to somebody else.
//
// Empty is the goal. Every entry is a place where verikt cannot tell a typo from
// a field it simply does not model.
var yamlDecodeAllowlist = map[string]string{}

// TestEveryYAMLDecodeRejectsUnknownKeys is the guard for the rule that a key the
// schema does not define is never silently discarded.
//
// `yaml.Unmarshal` cannot reject one — there is no option for it — so the rule is
// mechanical: production code decodes through `yaml.NewDecoder(...)` with
// `KnownFields(true)`, or it appears in the allowlist above with a reason.
//
// This exists because the same defect was found four times in one audit, in four
// different schemas, and each instance read as configuration and behaved as
// nothing:
//
//   - verikt.yaml carried `root: apps/api` and `custom_rules:`. Neither exists.
//     That project's Go module lives under apps/api, so verikt analysed the
//     repository root, walked no Go files, reported no anti-patterns on a real
//     service and exited 0.
//   - A proxy rule carried `must_not_contain:` where the schema says
//     `must-not-contain:`. The rule loaded as valid and then flagged, at error
//     severity, the very line its author wrote the key to exclude.
//   - Every architecture manifest declares a `components:` block that
//     scaffold.Manifest has no field for, so three of four Go architectures
//     scaffold projects that fail their own first `verikt check`.
//   - `extends:` was a declared field with no reader anywhere in the tree, so it
//     passes validation precisely because it exists.
//
// Fixing them one at a time leaves the fifth. This test is what makes the class
// unrepresentable, which is the standard the component-coverage fix set.
func TestEveryYAMLDecodeRejectsUnknownKeys(t *testing.T) {
	root := moduleRoot(t)

	var offenders []string
	for _, path := range productionGoFiles(t, root) {
		data, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)

		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			switch {
			case strings.Contains(line, "yaml.Unmarshal("):
				if reason, ok := yamlDecodeAllowlist[path]; ok {
					t.Logf("allowed: %s:%d — %s", path, i+1, reason)
					continue
				}
				offenders = append(offenders, formatOffender(path, i+1,
					"yaml.Unmarshal cannot reject an unknown key; use yaml.NewDecoder(...).KnownFields(true)"))

			case strings.Contains(line, "yaml.NewDecoder("):
				if reason, ok := yamlDecodeAllowlist[path]; ok {
					t.Logf("allowed: %s:%d — %s", path, i+1, reason)
					continue
				}
				if !hasKnownFieldsNearby(lines, i) {
					offenders = append(offenders, formatOffender(path, i+1,
						"decoder does not call KnownFields(true) within the next 5 lines"))
				}
			}
		}
	}

	require.Empty(t, offenders,
		"every YAML decode in production code must reject unknown keys:\n%s",
		strings.Join(offenders, "\n"))
}

// TestYAMLStrictnessGuardActuallyScans keeps the guard above from passing
// vacuously. A path filter that stops matching, or a walk that finds nothing,
// would report success over an empty set — which is the shape of failure this
// whole invariant is about.
func TestYAMLStrictnessGuardActuallyScans(t *testing.T) {
	root := moduleRoot(t)
	files := productionGoFiles(t, root)

	require.NotEmpty(t, files, "the walk found no production Go files")
	require.Greater(t, len(files), 50, "the walk found implausibly few files: %d", len(files))

	var decoders int
	for _, path := range files {
		data, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)
		if strings.Contains(string(data), "yaml.NewDecoder(") ||
			strings.Contains(string(data), "yaml.Unmarshal(") {
			decoders++
		}
	}
	require.NotZero(t, decoders, "no YAML decode sites found; the guard is not guarding anything")
}

// hasKnownFieldsNearby reports whether a KnownFields(true) call follows the
// decoder's construction closely enough to be its configuration.
//
// Five lines rather than one, because the decoder is sometimes built and
// configured either side of a comment.
func hasKnownFieldsNearby(lines []string, start int) bool {
	for i := start; i < len(lines) && i <= start+5; i++ {
		if strings.Contains(lines[i], "KnownFields(true)") {
			return true
		}
	}
	return false
}

func formatOffender(path string, line int, why string) string {
	return "  " + path + ":" + itoa(line) + " — " + why
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// productionGoFiles returns the module-relative paths of Go files that ship as
// verikt's own implementation.
//
// Excluded, and why each is not verikt's code to hold to this rule:
//   - _test.go — a fixture loader reading a hand-written document may be lenient.
//   - testdata/ — fixtures, deliberately including malformed ones.
//   - experiments/ — scaffolded output from experiment runs, not verikt's source.
//   - website/, engine/ — not Go, or not this module.
func productionGoFiles(t *testing.T, root string) []string {
	t.Helper()

	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") ||
				name == "testdata" || name == "experiments" ||
				name == "website" || name == "engine" ||
				name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	require.NoError(t, err, "walking the module for Go files")
	return files
}

// moduleRoot walks up from the test's working directory to the module root.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found above the test directory")
		dir = parent
	}
}
