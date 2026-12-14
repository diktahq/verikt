package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// TestLoadVeriktYAML_RejectsUnknownTopLevelKey is the regression test for a
// config key that did nothing and said nothing.
//
// `yaml.Unmarshal` ignores a key with no matching field, so a real project's
// verikt.yaml carried `root: apps/api` and `custom_rules:` — neither of which
// exists in the schema — and loaded clean. The consequence was not cosmetic:
// that project's Go module lives under apps/api, so verikt analysed the
// repository root instead, walked zero Go files, reported zero anti-patterns on
// a real service, and exited 0. A pass indistinguishable from never having
// looked is the failure INV-007 exists to prevent: a value that reads as
// configuration and behaves as nothing is a defect, not a convenience.
func TestLoadVeriktYAML_RejectsUnknownTopLevelKey(t *testing.T) {
	path := writeVeriktYAML(t, `language: go
architecture: hexagonal
root: apps/api
components:
  - name: domain
    in: [domain/**]
`)

	_, err := LoadVeriktYAML(path)

	require.Error(t, err, "an unknown key must not load silently")
	assert.Contains(t, err.Error(), "root", "the error must name the key that was not understood")
	assert.Contains(t, err.Error(), "line 3", "and where it is")

	// The reader is a user editing YAML, not someone reading verikt's source.
	// yaml.v3 phrases this as "field root not found in type config.VeriktConfig",
	// which names a Go type the user has no way to look up.
	assert.NotContains(t, err.Error(), "config.VeriktConfig")
	assert.NotContains(t, err.Error(), "field root not found")
}

// TestLoadVeriktYAML_RejectsUnknownNestedKey covers the same defect below the
// top level, where a typo is likelier and just as silent.
func TestLoadVeriktYAML_RejectsUnknownNestedKey(t *testing.T) {
	path := writeVeriktYAML(t, `language: go
architecture: hexagonal
rules:
  functions:
    max_line: 50
`)

	_, err := LoadVeriktYAML(path)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "max_line")
}

// TestLoadVeriktYAML_AcceptsEveryDocumentedKey guards the other direction: the
// strictness must not reject a config that only uses the schema. Every key here
// is one verikt itself documents or scaffolds.
func TestLoadVeriktYAML_AcceptsEveryDocumentedKey(t *testing.T) {
	path := writeVeriktYAML(t, `language: go
architecture: hexagonal
capabilities:
  - http-api
components:
  - name: domain
    in: [domain/**]
    may_depend_on: []
rules:
  functions:
    max_lines: 50
    max_params: 3
    max_return_values: 2
  structure:
    required_dirs: [domain/]
    forbidden_dirs: [utils/]
check:
  exclude:
    - vendor/**
  fail_on: warning
  allowed_entrypoints: [cmd/tool/main.go]
  silent_ci_swallow:
    extra_commands: [deno test]
templates:
  source: verikt/api
guide:
  mode: passive
  hooks: false
decisions:
  - topic: persistence
    tier: 1
    status: decided
    choice: postgres
    decided-by: team
severity_overrides:
  mvc_in_hexagonal:
    - severity: should
      reason: "legacy controllers, migrating one route at a time"
      paths: [internal/controllers/**]
`)

	cfg, err := LoadVeriktYAML(path)

	require.NoError(t, err, "a config using only documented keys must load")
	assert.Equal(t, "hexagonal", cfg.Architecture)
	assert.Equal(t, 50, cfg.Rules.Functions.MaxLines)
	assert.Len(t, cfg.Components, 1)
}

// TestLoadVeriktYAML_SuggestsTheIntendedKey separates the two reasons a key is
// unknown, because the remedy differs. A near-miss is a typo the user meant as
// enforcement and got none of — naming the intended key is the whole fix. A key
// with no near match is a feature verikt does not have, and a suggestion there
// would be a wrong guess.
func TestLoadVeriktYAML_SuggestsTheIntendedKey(t *testing.T) {
	tests := []struct {
		name          string
		body          string
		wantSuggested string
		wantNoHint    bool
	}{
		{
			name:          "nested typo",
			body:          "language: go\nrules:\n  functions:\n    max_line: 50\n",
			wantSuggested: "max_lines",
		},
		{
			name:          "top-level typo",
			body:          "language: go\ncomponent:\n  - name: domain\n",
			wantSuggested: "components",
		},
		{
			name:          "plural slip",
			body:          "language: go\ncapability:\n  - http-api\n",
			wantSuggested: "capabilities",
		},
		{
			// `root:` was written by a real project. verikt has no such feature,
			// so there is nothing to suggest and pretending otherwise sends the
			// user to rename a key that would still do nothing.
			name:       "not a typo — an absent feature",
			body:       "language: go\nroot: apps/api\n",
			wantNoHint: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadVeriktYAML(writeVeriktYAML(t, tt.body))
			require.Error(t, err)

			if tt.wantNoHint {
				assert.NotContains(t, err.Error(), "did you mean",
					"no near match, so no guess: %s", err.Error())
				return
			}
			assert.Contains(t, err.Error(), `did you mean "`+tt.wantSuggested+`"`)
		})
	}
}

// TestUnknownFieldPhrasingIsStillYAMLsPhrasing pins the upstream message the
// rewrite depends on.
//
// readableYAMLErrorFor turns yaml.v3's "field x not found in type T" into a
// sentence a user can act on. That match is against prose in a dependency, so a
// library upgrade could stop it matching — and the failure mode would be silent:
// the user gets the raw Go type name back and nothing says why. This test makes
// that a build failure instead. If it breaks after a yaml.v3 bump, update
// unknownFieldPattern; do not delete the test.
func TestUnknownFieldPhrasingIsStillYAMLsPhrasing(t *testing.T) {
	var target struct {
		Known string `yaml:"known"`
	}
	dec := yaml.NewDecoder(strings.NewReader("known: a\nstranger: b\n"))
	dec.KnownFields(true)
	err := dec.Decode(&target)

	require.Error(t, err)
	var typeErr *yaml.TypeError
	require.ErrorAs(t, err, &typeErr, "yaml.v3 still reports unknown fields as a TypeError")
	require.Len(t, typeErr.Errors, 1)
	assert.Regexp(t, unknownFieldPattern, typeErr.Errors[0],
		"unknownFieldPattern no longer matches yaml.v3's phrasing: %q", typeErr.Errors[0])
}

// TestKnownConfigKeys_DerivedFromTheSchema guards the suggestion source. The
// candidate list is reflected off the config structs rather than hand-written,
// because a hand-written list drifts from the schema silently — which is exactly
// how the verikt.yaml reference came to document function-rule keys that matched
// nothing.
func TestKnownConfigKeys_DerivedFromTheSchema(t *testing.T) {
	keys := knownConfigKeys()

	for _, want := range []string{
		"language", "architecture", "capabilities", "components", "rules",
		"check", "templates", "guide",
		"severity_overrides", "may_depend_on", "max_lines", "max_params",
		"max_return_values", "required_dirs", "forbidden_dirs", "exclude",
		"severity", "reason", "paths",
	} {
		assert.Contains(t, keys, want, "every schema key is a suggestion candidate")
	}
	assert.NotContains(t, keys, "", "a field with no yaml tag must not become a candidate")
	assert.NotContains(t, keys, "omitempty", "tag options are not keys")
}

// Every verikt.yaml in the repository, this repository's own included, loads
// under strict decoding. A shipped example with a dead key would teach users to
// write one.
func TestRepositoryVeriktYAMLFilesLoadStrictly(t *testing.T) {
	root := moduleRoot(t)
	var n int
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "target") {
			return filepath.SkipDir
		}
		if d.IsDir() || d.Name() != "verikt.yaml" {
			return nil
		}
		_, loadErr := LoadVeriktYAML(path)
		assert.NoError(t, loadErr, "%s", path)
		n++
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, n, 1, "found %d verikt.yaml files; the walk is not finding them", n)
}

// The reference page's full example is what users copy. It documented
// `rules.max_function_lines` and friends, which verikt never read (#70): under
// strict decoding that example would no longer load.
func TestReferencePageFullExampleLoads(t *testing.T) {
	page, err := os.ReadFile(filepath.Join(moduleRoot(t), "website", "src", "content", "docs", "reference", "verikt-yaml.mdx"))
	require.NoError(t, err)
	_, after, ok := strings.Cut(string(page), "## Full Example")
	require.True(t, ok, "the page has no Full Example section")
	_, block, ok := strings.Cut(after, "```yaml\n")
	require.True(t, ok, "the Full Example has no yaml block")
	block, _, ok = strings.Cut(block, "```")
	require.True(t, ok)

	_, err = LoadVeriktYAML(writeVeriktYAML(t, block))
	require.NoError(t, err, "the documented example must load")
}

// A suggestion names a key valid where the unknown one sits. Drawn from every
// level, `id:` at the top of verikt.yaml was answered with "in" (a component
// key) and `path:` with "paths" (a severity-override key): both renames still
// fail, which is the wrong suggestion INV-007 says is worse than none.
func TestStrictDecode_SuggestsOnlyKeysOfTheSectionTheKeyIsIn(t *testing.T) {
	for name, tc := range map[string]struct {
		doc     string
		target  any
		suggest string
	}{
		"top-level id":      {"language: go\nid: svc\n", &VeriktConfig{}, ""},
		"top-level go":      {"language: go\ngo: \"1.24\"\n", &VeriktConfig{}, ""},
		"top-level path":    {"language: go\npath: apps/api\n", &VeriktConfig{}, ""},
		"top-level target":  {"language: go\ntarget: claude\n", &VeriktConfig{}, ""},
		"component path":    {"components:\n  - name: a\n    path: [x]\n", &VeriktConfig{}, ""},
		"limit outside fns": {"rules:\n  max_line: 3\n", &VeriktConfig{}, ""},
		"limit inside fns":  {"rules:\n  functions:\n    max_line: 3\n", &VeriktConfig{}, "max_lines"},
		"guide target":      {"guide:\n  target: [claude]\n", &VeriktConfig{}, "targets"},
		"capability":        {"capability: [http-api]\n", &VeriktConfig{}, "capabilities"},
	} {
		t.Run(name, func(t *testing.T) {
			err := StrictDecode([]byte(tc.doc), tc.target)
			require.Error(t, err)
			if tc.suggest == "" {
				assert.NotContains(t, err.Error(), "did you mean", "no key of this section is close")
				return
			}
			assert.Contains(t, err.Error(), `did you mean "`+tc.suggest+`"`)
		})
	}
}

// Two-letter keys are one or two edits from almost any short word, so a fixed
// distance turned `if:` in a rule into "did you mean "id"?".
func TestClosestKey_ShortKeysNeedACloserMatch(t *testing.T) {
	known := []string{"id", "in", "label", "max_lines", "severity"}
	assert.Empty(t, closestKey("if", known))
	assert.Empty(t, closestKey("go", known))
	assert.Equal(t, "label", closestKey("lable", known))
	assert.Equal(t, "max_lines", closestKey("max_line", known))
	assert.Equal(t, "severity", closestKey("severty", known))
}

// A swapped pair of letters is one slip. Counted as two edits, it fell under
// the short-key bound, so `naem` was not answered with "name".
func TestClosestKey_NamesTranspositionsOfShortKeys(t *testing.T) {
	known := []string{"id", "in", "mode", "name", "ref", "tier", "type", "when"}
	for typo, want := range map[string]string{"naem": "name", "tyep": "type", "mdoe": "mode", "teir": "tier", "rfe": "ref"} {
		assert.Equal(t, want, closestKey(typo, known), typo)
	}
	assert.Empty(t, closestKey("if", known))
	assert.Empty(t, closestKey("go", known))
}

type inlineInner struct {
	MaxLines int `yaml:"max_lines"`
}

type inlineOuter struct {
	Inner inlineInner `yaml:",inline"`
	Name  string
}

// yaml.v3 reports an inlined key against the outer struct, and names an
// untagged field by its lowercased name; suggestions follow both.
func TestStrictDecode_SuggestsInlinedAndUntaggedKeys(t *testing.T) {
	err := StrictDecode([]byte("max_line: 1\n"), &inlineOuter{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `did you mean "max_lines"`)

	err = StrictDecode([]byte("naem: x\n"), &inlineOuter{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `did you mean "name"`)
}

func TestSameSingular_RelatesTheSchemasPlurals(t *testing.T) {
	for _, pair := range [][2]string{{"rules", "rule"}, {"features", "feature"}, {"templates", "template"}, {"capabilities", "capability"}, {"components", "component"}} {
		assert.True(t, sameSingular(pair[0], pair[1]), "%s/%s", pair[0], pair[1])
	}
	assert.False(t, sameSingular("rules", "rul"))
}

// A key yaml.v3 quotes or spaces must still come out as a key, not as
// yaml.v3's sentence with a Go type name in it.
func TestStrictDecode_NamesKeysWithSpacesWithoutTheGoType(t *testing.T) {
	err := StrictDecode([]byte("rules:\n  functions:\n    \"max lines\": 3\n"), &VeriktConfig{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown key "max lines"`)
	assert.Contains(t, err.Error(), `did you mean "max_lines"`)
	assert.NotContains(t, err.Error(), "config.")

	var anon struct {
		Known string `yaml:"known"`
	}
	err = StrictDecode([]byte("stranger: x\n"), &anon)
	require.Error(t, err)
	assert.Equal(t, `line 1: unknown key "stranger"`, err.Error())

	err = StrictDecode([]byte("rules:\n  functions:\n    \"max\\nlines\": 3\n"), &VeriktConfig{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown key")
	assert.NotContains(t, err.Error(), "config.")
}

// A second document is configuration nothing reads; so is everything after an
// empty first one.
func TestStrictDecode_RefusesMoreThanOneDocument(t *testing.T) {
	for name, doc := range map[string]string{
		"trailing document":    "language: go\n---\nroot: apps/api\n",
		"empty first document": "---\n---\nlanguage: go\n",
	} {
		t.Run(name, func(t *testing.T) {
			err := StrictDecode([]byte(doc), &VeriktConfig{})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "one YAML document")
		})
	}
	require.NoError(t, StrictDecode([]byte("---\nlanguage: go\n"), &VeriktConfig{}), "a leading --- is one document")
	// A trailing marker opens a document that holds nothing; there is nothing
	// in it to ignore. Editors and generators leave one.
	for _, doc := range []string{"language: go\n---\n", "language: go\n---\n# note\n", "language: go\n---\n---\n"} {
		require.NoError(t, StrictDecode([]byte(doc), &VeriktConfig{}), "%q", doc)
	}
	require.Error(t, StrictDecode([]byte("language: go\n---\n---\nroot: x\n"), &VeriktConfig{}), "content after empty documents")
	for name, doc := range map[string]string{
		"document end marker":   "language: go\n...\n",
		"comment after the end": "language: go\n...\n# note\n",
		"byte order mark":       "\ufefflanguage: go\n",
		"windows line endings":  "language: go\r\narchitecture: flat\r\n",
	} {
		require.NoError(t, StrictDecode([]byte(doc), &VeriktConfig{}), name)
	}
	require.Error(t, StrictDecode([]byte("language: go\n---\n[unclosed\n"), &VeriktConfig{}), "a malformed second document")
	require.NoError(t, StrictDecode([]byte("# only a comment\n"), &VeriktConfig{}))
}

func TestStrictDecode_NilTargetIsAnError(t *testing.T) {
	assert.Error(t, StrictDecode([]byte("bad: ["), nil))
	assert.Error(t, StrictDecode([]byte("a: 1\n"), nil))
	var typedNil *VeriktConfig
	assert.Error(t, StrictDecode([]byte("a: 1\n"), typedNil))
	assert.Error(t, StrictDecode([]byte("language: go\n"), VeriktConfig{}), "not a pointer: nothing could be set")
}

// From a subdirectory the verikt.yaml that failed is an ancestor's; the
// message names which one.
func TestLoadVeriktYAML_ErrorNamesTheFile(t *testing.T) {
	path := writeVeriktYAML(t, "language: go\nroot: apps/api\n")
	_, err := LoadVeriktYAML(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), path)
}
