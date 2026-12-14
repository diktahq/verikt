package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestShippedSchemasDecodeStrictly loads every manifest, capability, feature
// matrix and wizard the providers ship through the strict parsers (INV-007).
// A key a parser has no field for was silently dropped before; now it fails the
// load, so a shipped file carrying one would break `verikt new` for everyone.
func TestShippedSchemasDecodeStrictly(t *testing.T) {
	root := filepath.Join("..", "..", "providers")
	parsers := map[string]func([]byte) error{
		"manifest.yaml":   func(b []byte) error { _, err := ParseManifest(b); return err },
		"capability.yaml": func(b []byte) error { _, err := ParseCapabilityManifest(b); return err },
		"features.yaml":   func(b []byte) error { _, err := ParseFeatureMatrix(b); return err },
		"wizard.yaml":     func(b []byte) error { _, err := ParseProviderWizard(b); return err },
	}
	counts := map[string]int{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Template output under files/ is scaffolded content, not a schema.
		if d.IsDir() && d.Name() == "files" {
			return filepath.SkipDir
		}
		parse, ok := parsers[d.Name()]
		if d.IsDir() || !ok || !strings.Contains(filepath.ToSlash(path), "/templates/") {
			return nil
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, parse(data), "%s", path)
		counts[d.Name()]++
		return nil
	})
	require.NoError(t, err)
	// Non-vacuity: a walk that matched nothing would pass over an empty set.
	for name := range parsers {
		require.NotZero(t, counts[name], "no %s files found; the test is guarding nothing", name)
	}
	require.Greater(t, counts["capability.yaml"], 50)
}

func TestParseCapabilityManifest_RejectsAnUnknownKey(t *testing.T) {
	_, err := ParseCapabilityManifest([]byte("name: redis\ncategory: data\nsuggest: [docker]\n"))
	require.Error(t, err)
	require.Contains(t, err.Error(), `unknown key "suggest"`)
	require.Contains(t, err.Error(), `did you mean "suggests"`)
}

// FlexOption decodes itself, and a custom unmarshaler's node.Decode does not
// inherit the decoder's KnownFields, so its keys need their own check.
func TestParseProviderWizard_RejectsAnUnknownOptionKey(t *testing.T) {
	doc := "steps:\n  - id: s\n    questions:\n      - variable: v\n        prompt: p\n        type: select\n        options:\n          - lable: Foo\n            value: foo\n"
	_, err := ParseProviderWizard([]byte(doc))
	require.Error(t, err)
	require.Contains(t, err.Error(), `"lable"`)
	require.Contains(t, err.Error(), "line 8")
}
