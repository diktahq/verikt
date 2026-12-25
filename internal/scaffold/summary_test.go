package scaffold_test

import (
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/scaffold"
	golangprovider "github.com/diktahq/verikt/providers/golang"
	typescriptprovider "github.com/diktahq/verikt/providers/typescript"
)

func TestEveryManifestFillsTheProjectSummary(t *testing.T) {
	for language, templates := range map[string]fs.FS{
		"go":         (&golangprovider.GoProvider{}).GetTemplateFS(),
		"typescript": (&typescriptprovider.TypeScriptProvider{}).GetTemplateFS(),
	} {
		manifests := loadCapabilityManifests(t, templates)
		for name, manifest := range manifests {
			assert.Equal(t, name, manifest.Name, "%s: a capability is found by its folder", language)
			assert.NotEmpty(t, manifest.WhenToUse, "%s/%s has no when_to_use", language, name)
		}
		architectures, err := fs.Glob(templates, "templates/architectures/*/manifest.yaml")
		require.NoError(t, err)
		require.NotEmpty(t, architectures)
		for _, architecture := range architectures {
			var b strings.Builder
			names := slices.Sorted(maps.Keys(manifests))
			require.NoError(t, scaffold.WriteCompositionTable(&b, templates, path.Base(path.Dir(architecture)), "Language | Row", names))
			assert.Len(t, strings.Split(strings.TrimSpace(b.String()), "\n"), len(manifests)+4, "one row for each capability")
			assert.NotContains(t, b.String(), "|  |", "%s: a title or a description is empty", language)
		}
	}
}

func TestProjectSummaryRefusesACategoryNobodyLists(t *testing.T) {
	templates := fstest.MapFS{
		"templates/architectures/flat/manifest.yaml":     {Data: []byte("name: flat\ntitle: Flat\ndescription: One package\n")},
		"templates/capabilities/sundial/capability.yaml": {Data: []byte("name: sundial\ntitle: Sundial\ncategory: garden\ndescription: Shows the time\n")},
	}
	err := scaffold.WriteCompositionTable(&strings.Builder{}, templates, "flat", "Language | Row", []string{"sundial"})
	require.ErrorContains(t, err, `unknown category "garden"`)
}
