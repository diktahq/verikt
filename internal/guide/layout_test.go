package guide

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/diktahq/verikt/internal/scaffold"
	"github.com/diktahq/verikt/internal/treewalk"
)

// The provider template trees, read from disk: providers import this package,
// so the tests cannot import them. They hold the same files the binary embeds.
func goTemplates() fs.FS { return os.DirFS(filepath.Join("..", "..", "providers", "golang")) }
func tsTemplates() fs.FS { return os.DirFS(filepath.Join("..", "..", "providers", "typescript")) }

// stockOpts returns the options verikt guide builds for a freshly scaffolded
// project: verikt.yaml's default components and the provider's templates.
func stockOpts(t *testing.T, language, arch string, caps ...string) GenerateOptions {
	t.Helper()
	cfg := config.DefaultVeriktConfig(language, arch)
	cfg.Capabilities = caps
	opts := OptionsFromConfig(t.TempDir(), cfg, "claude")
	opts.TemplateFS = goTemplates()
	if language == "typescript" {
		opts.TemplateFS = tsTemplates()
	}
	return opts
}

func customOpts(caps ...string) GenerateOptions {
	return GenerateOptions{
		Language:     "go",
		Architecture: "layered",
		Components:   customComponents,
		Capabilities: caps,
		TemplateFS:   goTemplates(),
	}
}

// --- Capability directories ---

func TestCapabilityDirsFollowTheLayeredLayout(t *testing.T) {
	layout := layoutFor(stockOpts(t, "go", "layered"))
	require.NotNil(t, layout)
	assert.Equal(t, []string{"api/", "internal/handler/"}, layout.capabilityDirs("http-api"))
	assert.Equal(t, []string{"internal/repository/postgres/"}, layout.capabilityDirs("postgres"))
}

func TestCapabilityDirsNameTheHexagonalAdapterTheTemplateWrites(t *testing.T) {
	layout := layoutFor(stockOpts(t, "go", "hexagonal"))
	require.NotNil(t, layout)
	// The old hand-kept map said adapter/postgresrepo/, which no template writes.
	assert.Equal(t, []string{"adapter/pgxrepo/"}, layout.capabilityDirs("postgres"))
}

// Go ci-github ships issue and PR templates; TypeScript ci-github ships a
// workflow. One shared map told both they had .github/workflows/.
func TestCapabilityDirsNameWhatEachProvidersCIGithubShips(t *testing.T) {
	goDirs := layoutFor(stockOpts(t, "go", "hexagonal")).capabilityDirs("ci-github")
	assert.Equal(t, []string{".github/ISSUE_TEMPLATE/", ".github/pull_request_template.md"}, goDirs)

	tsDirs := layoutFor(stockOpts(t, "typescript", "hexagonal")).capabilityDirs("ci-github")
	assert.Equal(t, []string{".github/workflows/"}, tsDirs)
}

// A capability's files land in a layer; a project that does not declare that
// layer has not said where they are, so no directory is named for them.
func TestCapabilityDirsAreUnknownForCustomLayers(t *testing.T) {
	layout := layoutFor(customOpts())
	require.NotNil(t, layout)
	assert.Empty(t, layout.capabilityDirs("postgres"))
	// adapter/httphandler is under a layer the project does not declare; the
	// OpenAPI spec in api/ is outside every layer, so it is still named.
	assert.Equal(t, []string{"api/"}, layout.capabilityDirs("http-api"))
}

// A declared component owns a file by its `in:` globs, whatever its name, so
// renaming a scaffolded layer keeps its directories.
func TestCapabilityDirsFollowTheDeclaredGlobsNotTheNames(t *testing.T) {
	opts := stockOpts(t, "go", "layered")
	opts.Components = withComponent(opts.Components, "handler", config.Component{Name: "api", In: []string{"internal/handler/**"}})
	assert.Contains(t, layoutFor(opts).capabilityDirs("http-api"), "internal/handler/")
}

// The reverse: a layer moved to another directory no longer owns the files
// the template would write, so the old directory is not named.
func TestCapabilityDirsOmitALayerMovedElsewhere(t *testing.T) {
	opts := stockOpts(t, "go", "hexagonal")
	opts.Components = withComponent(opts.Components, "adapters", config.Component{Name: "adapters", In: []string{"internal/adapters/**"}})
	assert.Empty(t, layoutFor(opts).capabilityDirs("postgres"))
}

func TestLayoutIsUnknownWithoutTemplates(t *testing.T) {
	opts := stockOpts(t, "go", "layered")
	opts.TemplateFS = nil
	assert.Nil(t, layoutFor(opts))
}

func TestCapabilitiesReferenceNamesNoScaffoldDirectoryForCustomLayers(t *testing.T) {
	var b strings.Builder
	writeCapabilities(&b, customOpts("http-api", "postgres", "saga"))
	out := b.String()
	assert.Contains(t, out, "- **http-api**")
	for _, dir := range []string{"adapter/", "internal/handler", "service/saga"} {
		assert.NotContains(t, out, dir)
	}
}

func TestCapabilitiesReferenceNamesTheLayeredDirectories(t *testing.T) {
	var b strings.Builder
	writeCapabilities(&b, stockOpts(t, "go", "layered", "http-api"))
	assert.Contains(t, b.String(), "- **http-api** -- api/, internal/handler/")
}

// --- Category files ---

var hexagonalOnlyDirs = []string{"adapter/", "service/saga", "port interfaces", "middleware/auth", "platform/resilience package"}

// A project with its own layers gets no path-scoped category file whose
// globs name scaffold directories it does not have: Claude Code would never
// load it, and if it did, it would point at directories that do not exist.
func TestCategoryFiles_CustomLayersKeepOnlyLayoutIndependentFiles(t *testing.T) {
	sc := splitContentFor(customOpts("http-api", "postgres", "auth-jwt", "circuit-breaker", "saga", "templ", "testing"))
	assert.Equal(t, []string{"quality"}, mapKeys(sc.Categories))
	quality := sc.Categories["quality"]
	for _, dir := range hexagonalOnlyDirs {
		assert.NotContains(t, quality, dir)
	}
}

// INV-001: dropping the frontmatter, or widening it to **/*, would load every
// category file in every session. Each file that remains stays path-scoped.
func TestCategoryFiles_StayPathScoped(t *testing.T) {
	for _, opts := range []GenerateOptions{
		customOpts("http-api", "testing"),
		stockOpts(t, "go", "layered", "http-api", "postgres", "testing"),
		stockOpts(t, "typescript", "hexagonal", "http-api", "postgres", "testing"),
	} {
		for category, content := range splitContentFor(opts).Categories {
			globs := frontmatterPaths(content)
			assert.NotEmpty(t, globs, "%s/%s: verikt-%s.md has no paths: and would load in every session", opts.Language, opts.Architecture, category)
			assert.NotContains(t, globs, "**/*", "%s/%s: verikt-%s.md", opts.Language, opts.Architecture, category)
		}
	}
}

// A category file loads for the whole layer its capabilities' code lives in,
// so a second repository adapter, or a breaker wrapped around a call in an
// adapter, still loads the guidance.
func TestCategoryFiles_PathsAreTheOwningLayers(t *testing.T) {
	hex := splitContentFor(stockOpts(t, "go", "hexagonal", "http-api", "postgres"))
	assert.Equal(t, []string{"adapter/**", "api/**"}, frontmatterPaths(hex.Categories["http"]))
	assert.Equal(t, []string{"adapter/**"}, frontmatterPaths(hex.Categories["data"]))

	layered := splitContentFor(stockOpts(t, "go", "layered", "http-api", "postgres"))
	assert.Equal(t, []string{"api/**", "internal/handler/**"}, frontmatterPaths(layered.Categories["http"]))
	assert.Equal(t, []string{"internal/repository/**"}, frontmatterPaths(layered.Categories["data"]))
	assert.NotContains(t, layered.Categories["http"], "adapter/httphandler")
}

func TestCategoryFiles_TypeScriptPathsAreUnderSrc(t *testing.T) {
	sc := splitContentFor(stockOpts(t, "typescript", "hexagonal", "http-api", "testing"))
	assert.Equal(t, []string{"src/transport/**"}, frontmatterPaths(sc.Categories["http"]))
	assert.Equal(t, []string{"**/*.test.ts", "**/*.spec.ts"}, frontmatterPaths(sc.Categories["quality"]))
}

// A layer's globs can cover several unrelated directories (platform also
// holds config/ and internal/migrate/); only the glob that holds the
// capability's code scopes the file.
func TestCategoryFiles_PathsAreTheGlobThatHoldsTheCode(t *testing.T) {
	paths := frontmatterPaths(splitContentFor(stockOpts(t, "go", "layered", "http-client")).Categories["http"])
	assert.Contains(t, paths, "platform/**")
	assert.NotContains(t, paths, "internal/migrate/**")
}

// Dropping one scaffolded layer leaves the others' files where they were.
func TestCategoryFiles_DroppingALayerKeepsTheOthers(t *testing.T) {
	opts := stockOpts(t, "go", "layered", "http-api", "postgres")
	opts.Components = withoutComponent(opts.Components, "repository")
	sc := splitContentFor(opts)
	assert.Contains(t, sc.Categories, "http")
	assert.NotContains(t, sc.Categories, "data", "the repository layer that would hold postgres is not declared")
}

// Every file a capability's template writes, mapped into each architecture,
// is matched by its category file's paths, so the guidance loads whenever the
// agent edits that capability's code. The files are listed here by walking
// the templates, not by the code under test. This replaces the per-path
// checks for the bff gateway (#32) and static assets (#28).
func TestCategoryPathsMatchEveryFileTheirCapabilitiesWrite(t *testing.T) {
	for _, arch := range []string{"hexagonal", "layered", "clean", "flat"} {
		opts := stockOpts(t, "go", arch)
		mapper := templatePathMapper(t, arch)
		checked := 0
		for category, caps := range categoryCapabilities {
			if category == "quality" {
				continue
			}
			globs := categoryPaths(category, caps, opts)
			for _, capName := range caps {
				for _, file := range templateFiles(t, capName) {
					checked++
					if mapped := mapper.Map(file); !pathglob.MatchAny(mapped, globs) {
						t.Errorf("%s: %s writes %s, but verikt-%s.md paths %v do not match it", arch, capName, mapped, category, globs)
					}
				}
			}
		}
		require.NotZero(t, checked, arch)
	}
}

// --- Adding Code prose ---

// The security and resilience text named middleware/auth and
// platform/resilience for every project, though no template writes either.
func TestCategoryAddingCode_SecurityAndResilienceNameNoScaffoldPackage(t *testing.T) {
	for _, opts := range []GenerateOptions{customOpts(), stockOpts(t, "go", "hexagonal"), stockOpts(t, "go", "layered")} {
		for _, category := range []string{"security", "resilience"} {
			content := addingCodeSection(buildCategoryContent(category, nil, opts, nil))
			assert.NotContains(t, content, "middleware/auth package", category)
			assert.NotContains(t, content, "platform/resilience package", category)
			assert.NotContains(t, content, "adapter constructors", category)
		}
	}
}

// Stock layered and clean projects have no ports and no adapter/ directory.
func TestCategoryAddingCode_StockNonHexagonalNamesNoHexagonalConcept(t *testing.T) {
	for _, arch := range []string{"layered", "clean", "flat"} {
		opts := stockOpts(t, "go", arch)
		for _, category := range []string{"patterns", "frontend"} {
			content := addingCodeSection(buildCategoryContent(category, nil, opts, nil))
			assert.NotContains(t, content, "adapter/httphandler/views/", "%s %s", arch, category)
			assert.NotContains(t, content, "port interfaces", "%s %s", arch, category)
		}
	}
}

// A TypeScript project's category files are scoped to src/; their prose must
// not send the agent to Go's adapter/ directories or testdata/.
func TestCategoryAddingCode_TypeScriptNamesNoGoDirectory(t *testing.T) {
	opts := stockOpts(t, "typescript", "hexagonal")
	opts.Components = nil // the defaults apply, as in a verikt.yaml with no components
	for _, category := range []string{"http", "data", "quality"} {
		content := addingCodeSection(buildCategoryContent(category, nil, opts, nil))
		for _, goDir := range []string{"adapter/", "port/", "testdata/", "table-driven"} {
			assert.NotContains(t, content, goDir, category)
		}
	}
}

// A manifest that cannot be read is reported once per run, not once per
// file the guide writes.
func TestGenerate_ReportsAnUnreadableManifestOnce(t *testing.T) {
	fsys := withGoArchitecture(t, testCapFS(), "hexagonal")
	fsys["templates/capabilities/http-api/capability.yaml"] = &fstest.MapFile{Data: []byte("name: http-api\nsuggests:\n  - because: typo\n")}
	var notices strings.Builder
	opts := GenerateOptions{ProjectDir: t.TempDir(), Target: "claude", Architecture: "hexagonal",
		TemplateFS: fsys, Capabilities: []string{"http-api"}, Notices: &notices}
	require.NoError(t, Generate(opts))
	assert.Equal(t, 1, strings.Count(notices.String(), "capability suggestions left out"), notices.String())
}

// --- Patterns ---

func TestExtractPatterns_WritesThePackageClauseOfTheArchitecture(t *testing.T) {
	out := ExtractPatterns(stockOpts(t, "go", "layered", "http-api"))
	assert.Contains(t, out, "Source: `internal/handler/handler.go`")
	assert.Contains(t, out, "package handler\n")
	for _, line := range strings.Split(out, "\n") {
		assert.NotEqual(t, "package ", line, "a package clause with no name is not Go")
	}
}

func TestExtractPatterns_NamesNoSourcePathForCustomLayers(t *testing.T) {
	out := ExtractPatterns(customOpts("http-api"))
	assert.NotContains(t, out, "Source: `adapter/")
	assert.NotContains(t, out, "package \n")
}

// --- helpers ---

// templateFiles lists the Go template files of a capability, relative to its
// files/ directory, without the .tmpl suffix.
func templateFiles(t *testing.T, capName string) []string {
	t.Helper()
	root := filepath.Join("..", "..", "providers", "golang", "templates", "capabilities", capName, "files")
	var files []string
	err := treewalk.Walk(root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == root {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		files = append(files, strings.TrimSuffix(filepath.ToSlash(rel), ".tmpl"))
		return relErr
	})
	require.NoError(t, err)
	return files
}

// templatePathMapper reads an architecture's path_mappings from its manifest.
func templatePathMapper(t *testing.T, arch string) *scaffold.PathMapper {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "providers", "golang", "templates", "architectures", arch, "manifest.yaml"))
	require.NoError(t, err)
	m, err := scaffold.ParseManifest(data)
	require.NoError(t, err)
	return scaffold.NewPathMapper(m.PathMappings)
}

// withComponent returns components with the one named old replaced by c.
func withComponent(components []config.Component, old string, c config.Component) []config.Component {
	out := withoutComponent(components, old)
	return append(out, c)
}

func withoutComponent(components []config.Component, name string) []config.Component {
	var out []config.Component
	for _, c := range components {
		if c.Name != name {
			out = append(out, c)
		}
	}
	return out
}

// withGoArchitecture adds the Go provider's manifest for arch to a fake
// template tree, so the tree has a scaffold layout.
func withGoArchitecture(t *testing.T, fsys fstest.MapFS, arch string) fstest.MapFS {
	t.Helper()
	name := "templates/architectures/" + arch + "/manifest.yaml"
	data, err := fs.ReadFile(goTemplates(), name)
	require.NoError(t, err)
	fsys[name] = &fstest.MapFile{Data: data}
	return fsys
}

func mapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// frontmatterPaths returns the globs under a rule file's `paths:` key.
func frontmatterPaths(content string) []string {
	front, ok := strings.CutPrefix(content, "---\npaths:\n")
	if !ok {
		return nil
	}
	front, _, _ = strings.Cut(front, "---\n")
	var globs []string
	for _, line := range strings.Split(front, "\n") {
		if g, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			globs = append(globs, strings.Trim(g, `"`))
		}
	}
	return globs
}

// drizzle.config.ts is written only with OrmLibrary=drizzle. verikt.yaml does
// not record the ORM, so the guide describes the project verikt new writes
// without --set: Prisma, the default, with no drizzle.config.ts.
func TestGuideNamesTheFilesTheDefaultVariablesWrite(t *testing.T) {
	layout := layoutFor(stockOpts(t, "typescript", "hexagonal", "postgres"))
	dirs := layout.capabilityDirs("postgres")
	assert.NotContains(t, dirs, "drizzle.config.ts")
	assert.Contains(t, dirs, "prisma/")
	assert.Contains(t, dirs, "src/infrastructure/database/")
	assert.NotContains(t, layout.categoryGlobs([]string{"postgres"}), "drizzle.config.ts")
}
