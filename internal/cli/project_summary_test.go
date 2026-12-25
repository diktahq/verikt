package cli

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/provider"
)

// The table is written from the manifests. Nothing noticed when it was missing from the
// file that a new project gets.
func TestANewProjectSaysWhatItIsMadeOf(t *testing.T) {
	for language, file := range map[string]string{"go": "PROJECT.md", "typescript": "PROJECT_ANATOMY.md"} {
		p, err := provider.Get(language)
		require.NoError(t, err)
		root := filepath.Join(t.TempDir(), "svc")
		_, err = p.Scaffold(t.Context(), provider.ScaffoldRequest{
			ProjectName: "svc", ModulePath: "example.com/svc", TemplateName: "hexagonal", OutputDir: root,
			Options: map[string]string{"capabilities": "http-api,redis", "skip_hooks": "true", "NodeVersion": "24"},
		})
		require.NoError(t, err)

		summary := readIn(t, root, filepath.Join("docs", file))
		manifests := capabilityManifests(t, language)
		for _, name := range []string{"http-api", "redis"} {
			assert.Contains(t, summary, "| "+manifests[name].Title+" | "+manifests[name].Description+" |", "%s: %s", language, name)
		}
		assert.NotContains(t, summary, manifests["mongodb"].Title)
	}
}
