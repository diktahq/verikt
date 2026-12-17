package scaffold_test

import (
	"io/fs"
	"slices"
	"testing"

	golangprovider "github.com/diktahq/verikt/providers/golang"
	typescriptprovider "github.com/diktahq/verikt/providers/typescript"
)

// A default outside its own choices is refused at compose time, with an error
// that blames the user for a value they never set. Capabilities that share a
// variable must agree on its default too: the first one selected supplies it,
// so a disagreement makes the outcome depend on the order of --cap.
func TestCapabilityDefaultsAreAmongTheirChoicesAndAgree(t *testing.T) {
	for lang, fsys := range map[string]fs.FS{
		"go":         (&golangprovider.GoProvider{}).GetTemplateFS(),
		"typescript": (&typescriptprovider.TypeScriptProvider{}).GetTemplateFS(),
	} {
		defaults := map[string]string{}
		owner := map[string]string{}
		for name, cm := range loadCapabilityManifests(t, fsys) {
			for _, v := range cm.Variables {
				if len(v.Choices) > 0 && !slices.Contains(v.Choices, v.Default) {
					t.Errorf("%s %s: %s defaults to %q, outside its choices %v", lang, name, v.Name, v.Default, v.Choices)
				}
				if v.Default == "" {
					continue
				}
				if prev, ok := defaults[v.Name]; ok && prev != v.Default {
					t.Errorf("%s: %s defaults %s to %q, %s to %q", lang, v.Name, owner[v.Name], prev, name, v.Default)
				}
				defaults[v.Name], owner[v.Name] = v.Default, name
			}
		}
	}
}
