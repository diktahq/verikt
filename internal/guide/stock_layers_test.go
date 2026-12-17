package guide

import (
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/config"
	"github.com/stretchr/testify/assert"
)

// The generator describes each architecture in the layers verikt scaffolds for
// it: layered is handler, service, repository and model. A project whose
// verikt.yaml declares other components was told about layers it does not have,
// in the always-loaded file. verikt's own guide said "handler → service →
// repository → model" above a layer list of contracts, analysis and cli.

var customComponents = []config.Component{
	{Name: "contracts", In: []string{"internal/contracts/**"}},
	{Name: "analysis", In: []string{"internal/analysis/**"}, MayDependOn: []string{"contracts"}},
	{Name: "cli", In: []string{"internal/cli/**"}, MayDependOn: []string{"contracts", "analysis"}},
}

var stockComponents = map[string][]config.Component{
	"layered": {
		{Name: "handler", In: []string{"internal/handler/**"}, MayDependOn: []string{"service", "model"}},
		{Name: "service", In: []string{"internal/service/**"}, MayDependOn: []string{"repository", "model"}},
		{Name: "repository", In: []string{"internal/repository/**"}, MayDependOn: []string{"model"}},
		{Name: "model", In: []string{"internal/model/**"}},
	},
	"clean": {
		{Name: "entity", In: []string{"internal/entity/**"}},
		{Name: "usecase", In: []string{"internal/usecase/**"}, MayDependOn: []string{"entity"}},
		{Name: "interface", In: []string{"internal/interface/**"}, MayDependOn: []string{"usecase", "entity"}},
		{Name: "infrastructure", In: []string{"internal/infrastructure/**"}, MayDependOn: []string{"interface", "usecase", "entity"}},
	},
	"hexagonal": {
		{Name: "domain", In: []string{"internal/domain/**"}},
		{Name: "ports", In: []string{"internal/ports/**"}, MayDependOn: []string{"domain"}},
		{Name: "service", In: []string{"internal/service/**"}, MayDependOn: []string{"ports", "domain"}},
		{Name: "adapters", In: []string{"internal/adapters/**"}, MayDependOn: []string{"ports", "domain"}},
	},
}

// stockOnly is wording that only makes sense for the scaffolded layers.
var stockOnly = map[string][]string{
	"layered": {
		"handler → service → repository → model",
		"four layers: handler, service, repository, and model",
		"NEVER put business logic in `handler/`",
		"NEVER let handler call repository directly",
		"Add to `internal/model/`",
	},
	"clean": {
		"infrastructure → interface → usecase → entity",
		"four layers: entity, usecase, interface, and infrastructure",
		"NEVER let `entity/` import from usecase",
		"NEVER bypass use cases",
		"Add to `internal/entity/`",
	},
	"hexagonal": {
		"NEVER import infrastructure from `domain/`",
		"NEVER bypass the service layer",
		"NEVER put SQL/JSON tags in domain types",
		"Create the entity in `domain/`",
	},
}

// everySurface renders the always-loaded index, the full guide and the
// architecture reference, the three places the stock prose appeared.
func everySurface(opts GenerateOptions) map[string]string {
	return map[string]string{
		"index":                  buildWriterRules(opts),
		"full guide":             buildContent(opts),
		"architecture reference": buildReferences(opts, guideSuggestions(opts))[refArchitecture.file],
	}
}

func TestStockLayerProse_OmittedWhenTheProjectDeclaresOtherLayers(t *testing.T) {
	for arch, phrases := range stockOnly {
		opts := GenerateOptions{Architecture: arch, Components: customComponents}
		for surface, content := range everySurface(opts) {
			for _, phrase := range phrases {
				assert.NotContains(t, content, phrase,
					"%s (%s): describes layers the project does not declare", surface, arch)
			}
		}
	}
}

func TestStockLayerProse_StillGivenForTheScaffoldedLayers(t *testing.T) {
	for arch, phrases := range stockOnly {
		opts := GenerateOptions{Architecture: arch, Components: stockComponents[arch]}
		content := buildContent(opts)
		for _, phrase := range phrases {
			assert.Contains(t, content, phrase, "full guide (%s) lost scaffolded-layer guidance", arch)
		}
	}
}

func TestStockLayerProse_StillGivenWhenNoComponentsAreDeclared(t *testing.T) {
	for arch, phrases := range stockOnly {
		opts := GenerateOptions{Architecture: arch}
		content := buildContent(opts)
		for _, phrase := range phrases {
			assert.Contains(t, content, phrase, "full guide (%s) lost default guidance", arch)
		}
	}
}

func TestStockLayerProse_ReplacementPointsAtTheDeclaredLayers(t *testing.T) {
	opts := GenerateOptions{Architecture: "layered", Components: customComponents}

	index := buildWriterRules(opts)

	assert.Contains(t, index, "Layered architecture with the layers declared in `verikt.yaml`")
	assert.Contains(t, index, "**contracts**: depends on nothing (innermost)")
}

// The layers verikt scaffolds are what the prose was written for, so a project
// scaffolded by verikt must keep it. This reads the real defaults, so renaming a
// scaffolded layer without updating stockLayers fails here.
func TestStockLayerProse_StillGivenForTheLayersVeriktScaffolds(t *testing.T) {
	for arch, phrases := range stockOnly {
		cfg := config.DefaultVeriktConfig("go", arch)
		opts := OptionsFromConfig(t.TempDir(), cfg, "claude")

		content := buildContent(opts)

		for _, phrase := range phrases {
			assert.Contains(t, content, phrase, "a scaffolded %s project lost %q", arch, phrase)
		}
	}
}

func TestStockLayerProse_StillGivenWhenTheStockLayersComeWithExtras(t *testing.T) {
	extras := append([]config.Component{
		{Name: "platform", In: []string{"internal/platform/**"}, Optional: true},
		{Name: "app", In: []string{"cmd/**"}, MayDependOn: []string{"handler", "service"}},
	}, stockComponents["layered"]...)

	content := buildContent(GenerateOptions{Architecture: "layered", Components: extras})

	assert.Contains(t, content, "handler → service → repository → model")
}

func TestStockLayerProse_OmittedWhenOneStockLayerIsMissing(t *testing.T) {
	withoutModel := stockComponents["layered"][:3]

	for surface, content := range everySurface(GenerateOptions{Architecture: "layered", Components: withoutModel}) {
		assert.NotContains(t, content, "handler → service → repository → model", surface)
		assert.NotContains(t, content, "Add to `internal/model/`", surface)
	}
}

// An architecture name verikt does not scaffold used to fall through to the
// hexagonal placement text.
func TestStockLayerProse_UnknownArchitectureGetsNoHexagonalPlacementText(t *testing.T) {
	for _, arch := range []string{"modular", "Hexagonal"} {
		for _, components := range [][]config.Component{nil, customComponents} {
			var b strings.Builder

			writeAddingCode(&b, arch, components)

			assert.NotContains(t, b.String(), "Create the entity in `domain/`", "%s with %d components", arch, len(components))
			assert.NotContains(t, b.String(), "adapter/<type>/", "%s with %d components", arch, len(components))
		}
	}
}

// The rule files Claude Code loads when an agent edits a matching file carried
// the same stock directories, beside an index that said the layers were the
// project's own.
func TestStockLayerProse_CategoryFilesOmitScaffoldedDirectoriesForOtherLayers(t *testing.T) {
	stockDirs := map[string][]string{
		"http":     {"internal/handler/", "adapter/httphandler/", "internal/interface/handler/"},
		"data":     {"internal/repository/", "internal/model/", "adapter/<type>repo/", "internal/infrastructure/"},
		"patterns": {"domain layer", "port interfaces"},
		"frontend": {"adapter/httphandler/views/"},
	}
	for arch := range stockOnly {
		opts := GenerateOptions{Architecture: arch, Components: customComponents}
		for category, dirs := range stockDirs {
			content := addingCodeSection(buildCategoryContent(category, []string{"http-api"}, opts, nil))
			for _, dir := range dirs {
				assert.NotContains(t, content, dir, "%s category file (%s)", category, arch)
			}
		}
	}
}

func TestStockLayerProse_CategoryFilesStillNameTheScaffoldedDirectories(t *testing.T) {
	opts := OptionsFromConfig(t.TempDir(), config.DefaultVeriktConfig("go", "layered"), "claude")

	assert.Contains(t, addingCodeSection(buildCategoryContent("http", []string{"http-api"}, opts, nil)), "internal/handler/")
	assert.Contains(t, addingCodeSection(buildCategoryContent("data", []string{"postgres"}, opts, nil)), "internal/repository/")
}

// addingCodeSection returns a category file's "Adding Code" section. The
// file's `paths:` frontmatter and its Installed table list scaffold locations
// for every architecture; they are not placement advice and are not under test.
func addingCodeSection(content string) string {
	_, after, found := strings.Cut(content, "## Adding Code\n")
	if !found {
		return ""
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}
