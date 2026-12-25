package guide

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/config"
)

// The guide names the rules that `verikt check` enforces. A rule file that does not run
// was left out without a word.
func TestTheGuideSaysWhichRulesDoNotRun(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".verikt", "rules"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".verikt", "rules", "ok.yaml"),
		[]byte("id: ok\nengine: grep\nseverity: error\npattern: x\nscope: [\"**\"]\n"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "x.yaml"), filepath.Join(dir, ".verikt", "rules", "team.yaml")))
	var notices bytes.Buffer

	require.NoError(t, Generate(GenerateOptions{ProjectDir: dir, Target: "claude", Language: "go", Architecture: "flat",
		NoHooks: true, Notices: &notices}))

	assert.Equal(t, 1, strings.Count(notices.String(), "\n"), notices.String())
	assert.Contains(t, notices.String(), "team.yaml do not run")
}

// verikt cannot add a capability that a language does not have.
func TestSuggestionsNameOnlyCapabilitiesOfTheLanguage(t *testing.T) {
	var forGo, forTypeScript strings.Builder
	writeSmartSuggestions(&forGo, goTemplates())
	writeSmartSuggestions(&forTypeScript, tsTemplates())

	assert.Contains(t, forGo.String(), "**validation**")
	assert.NotContains(t, forTypeScript.String(), "**validation**")
	assert.Contains(t, forTypeScript.String(), "**health**")
}

func TestLayersInOtherFoldersAreNotDescribedAsTheStandardOnes(t *testing.T) {
	stock := []config.Component{{Name: "domain", In: []string{"domain/**"}}, {Name: "service", In: []string{"service/**"}}}
	moved := []config.Component{{Name: "domain", In: []string{"src/domain/**"}}, {Name: "service", In: []string{"src/service/**"}}}

	assert.True(t, describesStockLayers("hexagonal", stock))
	assert.False(t, describesStockLayers("hexagonal", moved))
}
