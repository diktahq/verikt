package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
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

func TestParseManifest_RejectsAnUnknownKey(t *testing.T) {
	_, err := ParseManifest([]byte("name: x\nlanguage: go\narchitectur: flat\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown key "architectur"`)
}

func TestParseFeatureMatrix_RejectsAnUnknownKey(t *testing.T) {
	_, err := ParseFeatureMatrix([]byte("featurez: {}\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown key "featurez"`)
}

func TestParseWizard_RejectsAnUnknownKey(t *testing.T) {
	_, err := ParseWizard([]byte("steps:\n  - id: a\n    question: []\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown key "question"`)
}

func wizardWithOptions(options string) []byte {
	return []byte("steps:\n  - id: a\n    questions:\n      - variable: V\n        prompt: p\n        type: select\n        options:\n" + options)
}

// node.Decode into a string rejected a list or a map; reading Node.Value by
// hand turned either into a blank option. A duplicated key kept the last.
func TestFlexOption_RefusesWhatDoesNotDecodeToAString(t *testing.T) {
	for name, options := range map[string]string{
		"list label":    "          - {label: [A, B], value: a}\n",
		"map value":     "          - {label: A, value: {x: 1}}\n",
		"duplicate key": "          - {label: A, label: B, value: a}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseWizard(wizardWithOptions(options))
			require.Error(t, err)
		})
	}
}

func TestFlexOption_FollowsAnAlias(t *testing.T) {
	cfg, err := ParseWizard(wizardWithOptions("          - &o {label: A, value: a}\n          - *o\n"))
	require.NoError(t, err)
	opts := cfg.Steps[0].Questions[0].Options
	require.Len(t, opts, 2)
	assert.Equal(t, FlexOption{Label: "A", Value: "a"}, opts[1])
}
