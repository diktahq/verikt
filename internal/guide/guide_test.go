package guide

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildContent_Hexagonal(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api", "mysql"},
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{}},
			{Name: "ports", In: []string{"port/**"}, MayDependOn: []string{"domain"}},
			{Name: "service", In: []string{"service/**"}, MayDependOn: []string{"domain", "ports"}},
			{Name: "adapters", In: []string{"adapter/**"}, MayDependOn: []string{"ports", "domain"}},
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "Architecture: hexagonal")
	assert.Contains(t, content, "hexagonal (ports & adapters)")
	assert.Contains(t, content, "## Layer Rules")
	assert.Contains(t, content, "domain")
	assert.Contains(t, content, "Dependencies: none (innermost layer)")
	assert.Contains(t, content, "## Anti-patterns to Avoid")
	assert.Contains(t, content, "NEVER import infrastructure from `domain/`")
	assert.Contains(t, content, "http-api")
	assert.Contains(t, content, "mysql")
}

func TestBuildContent_MarksOptionalComponents(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{}},
			{Name: "platform", In: []string{"platform/**"}, MayDependOn: []string{"domain"}, Optional: true},
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "### platform (optional: may be absent)\n")
	assert.Contains(t, content, "### domain\n")
}

// The always-loaded writer rules and the architecture reference both name an
// optional component as such, so an agent does not treat its absence as drift.
func TestGenerate_MarksOptionalComponentsInWriterRulesAndReference(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, Generate(GenerateOptions{
		ProjectDir:   dir,
		Target:       "agents",
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{}},
			{Name: "platform", In: []string{"platform/**"}, MayDependOn: []string{"domain"}, Optional: true},
		},
	}))

	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(agents), "- **platform** (optional: may be absent): depends on domain\n")
	assert.Contains(t, string(agents), "- **domain**: depends on nothing (innermost)\n")

	ref, err := os.ReadFile(filepath.Join(dir, ".verikt", "references", "architecture.md"))
	require.NoError(t, err)
	assert.Contains(t, string(ref), "### platform (optional: may be absent)\n")
}

func TestBuildContent_Layered(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "layered",
		Components: []config.Component{
			{Name: "handler", In: []string{"internal/handler/**"}, MayDependOn: []string{"service", "model"}},
			{Name: "service", In: []string{"internal/service/**"}, MayDependOn: []string{"repository", "model"}},
			{Name: "repository", In: []string{"internal/repository/**"}, MayDependOn: []string{"model"}},
			{Name: "model", In: []string{"internal/model/**"}, MayDependOn: []string{}},
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "Architecture: layered")
	assert.Contains(t, content, "handler → service → repository → model")
	assert.Contains(t, content, "## Layer Rules")
	assert.Contains(t, content, "Dependencies: none (innermost layer)")
	assert.Contains(t, content, "## Anti-patterns to Avoid")
	assert.Contains(t, content, "NEVER let handler call repository directly")
	assert.Contains(t, content, "NEVER put business logic in `handler/`")
	assert.NotContains(t, content, "NEVER import infrastructure from `domain/`")
}

func TestBuildContent_LayeredAddingCode(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "layered",
		Components:   nil,
	}

	content := buildContent(opts)

	assert.Contains(t, content, "## Adding Code")
	assert.Contains(t, content, "internal/model/")
	assert.Contains(t, content, "internal/repository/")
	assert.Contains(t, content, "internal/service/")
	assert.Contains(t, content, "internal/handler/router.go")
}

func TestBuildContent_Clean(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "clean",
		Components: []config.Component{
			{Name: "entity", In: []string{"internal/entity/**"}, MayDependOn: []string{}},
			{Name: "usecase", In: []string{"internal/usecase/**"}, MayDependOn: []string{"entity"}},
			{Name: "interface", In: []string{"internal/interface/**"}, MayDependOn: []string{"usecase", "entity"}},
			{Name: "infrastructure", In: []string{"internal/infrastructure/**"}, MayDependOn: []string{"interface", "usecase", "entity"}},
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "Architecture: clean")
	assert.Contains(t, content, "Clean Architecture")
	assert.Contains(t, content, "## Layer Rules")
	assert.Contains(t, content, "entity")
	assert.Contains(t, content, "usecase")
	assert.Contains(t, content, "interface")
	assert.Contains(t, content, "infrastructure")
	assert.Contains(t, content, "Dependencies: none (innermost layer)")
	assert.Contains(t, content, "## Anti-patterns to Avoid")
	assert.Contains(t, content, "NEVER let `entity/` import from usecase")
	assert.Contains(t, content, "NEVER let `usecase/` import from infrastructure")
	assert.NotContains(t, content, "NEVER import infrastructure from `domain/`")
}

func TestBuildContent_CleanAddingCode(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "clean",
		Components:   nil,
	}

	content := buildContent(opts)

	assert.Contains(t, content, "## Adding Code")
	assert.Contains(t, content, "internal/entity/")
	assert.Contains(t, content, "internal/usecase/")
	assert.Contains(t, content, "internal/interface/handler/")
	assert.Contains(t, content, "internal/infrastructure/")
}

func TestBuildContent_Flat(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "flat",
		Capabilities: nil,
		Components:   nil,
	}

	content := buildContent(opts)

	assert.Contains(t, content, "Architecture: flat")
	assert.Contains(t, content, "No layer restrictions")
	assert.Contains(t, content, "No dependency restrictions")
	assert.NotContains(t, content, "NEVER import infrastructure from `domain/`")
}

func TestMergeSentinels_NoExistingFile(t *testing.T) {
	dir := t.TempDir()
	target := &sentinelTarget{name: "test", relPath: "test.md"}

	err := target.Write(dir, "guide content\n")
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(dir, "test.md"))
	require.NoError(t, err)

	content := string(data)
	assert.Contains(t, content, sentinelStart)
	assert.Contains(t, content, sentinelEnd)
	assert.Contains(t, content, "guide content")
}

func TestMergeSentinels_ExistingWithoutSentinels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.md")
	require.NoError(t, os.WriteFile(path, []byte("user content\n"), 0o644))

	target := &sentinelTarget{name: "test", relPath: "test.md"}
	err := target.Write(dir, "guide content\n")
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	content := string(data)
	assert.True(t, strings.HasPrefix(content, "user content\n"))
	assert.Contains(t, content, sentinelStart)
	assert.Contains(t, content, "guide content")
	assert.Contains(t, content, sentinelEnd)
}

func TestMergeSentinels_ExistingWithSentinels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.md")

	existing := "before\n" + sentinelStart + "\nold content\n" + sentinelEnd + "\nafter\n"
	require.NoError(t, os.WriteFile(path, []byte(existing), 0o644))

	target := &sentinelTarget{name: "test", relPath: "test.md"}
	err := target.Write(dir, "new content\n")
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	content := string(data)
	assert.Contains(t, content, "before\n")
	assert.Contains(t, content, "new content")
	assert.NotContains(t, content, "old content")
	assert.Contains(t, content, "after\n")
}

func TestMergeSentinels_Idempotent(t *testing.T) {
	dir := t.TempDir()
	target := &sentinelTarget{name: "test", relPath: "test.md"}

	require.NoError(t, target.Write(dir, "guide content\n"))
	first, err := os.ReadFile(filepath.Join(dir, "test.md"))
	require.NoError(t, err)

	require.NoError(t, target.Write(dir, "guide content\n"))
	second, err := os.ReadFile(filepath.Join(dir, "test.md"))
	require.NoError(t, err)

	assert.Equal(t, string(first), string(second))
}

func TestClaudeTarget_WritesCorrectPath(t *testing.T) {
	dir := t.TempDir()
	target := &claudeTarget{}

	// Write (monolithic) still works for CatalogOnly mode.
	err := target.Write(dir, "test content\n")
	require.NoError(t, err)

	path := filepath.Join(dir, ".claude", "rules", "verikt.md")
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	content := string(data)
	assert.True(t, strings.HasPrefix(content, claudeHeader))
	assert.Contains(t, content, "test content")
}

func TestResolveTargets(t *testing.T) {
	tests := []struct {
		selector string
		count    int
		wantErr  bool
	}{
		{"all", 5, false},
		{"", 5, false},
		{"claude", 1, false},
		{"cursor", 1, false},
		{"copilot", 1, false},
		{"windsurf", 1, false},
		{"agents", 1, false},
		{"invalid", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.selector, func(t *testing.T) {
			// A directory with no agent markers has no signal to go on, so every
			// target is written — this is the `verikt new` case.
			targets, err := resolveTargets(tt.selector, t.TempDir())
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Len(t, targets, tt.count)
		})
	}
}

// "all" means every agent the project actually uses. Writing .cursorrules,
// .windsurfrules and a copilot instructions file into a repository that only uses
// Claude Code leaves three unwanted files behind on every guide run.
func TestResolveTargets_AllPrefersAgentsTheProjectUses(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o755))

	targets, err := resolveTargets("all", dir)
	require.NoError(t, err)

	require.Len(t, targets, 1)
	assert.Equal(t, "claude", targets[0].Name())
}

// Several markers present: each of those agents is written, and only those.
func TestResolveTargets_AllHonoursEveryMarkerPresent(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".cursorrules"), []byte("x\n"), 0o644))

	targets, err := resolveTargets("all", dir)
	require.NoError(t, err)

	names := make([]string, 0, len(targets))
	for _, target := range targets {
		names = append(names, target.Name())
	}
	assert.ElementsMatch(t, []string{"claude", "cursor"}, names)
}

// AGENTS.md marks the agents target in use; Cursor is in use when the project has
// a .cursor directory or the legacy .cursorrules file it still migrates from.
func TestResolveTargets_AllDetectsAgentsAndCursorMarkers(t *testing.T) {
	cases := map[string]struct {
		setup func(dir string) error
		want  []string
	}{
		"AGENTS.md": {
			setup: func(dir string) error { return os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("x\n"), 0o644) },
			want:  []string{"agents"},
		},
		".cursor dir": {
			setup: func(dir string) error { return os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755) },
			want:  []string{"cursor"},
		},
		"legacy .cursorrules": {
			setup: func(dir string) error { return os.WriteFile(filepath.Join(dir, ".cursorrules"), []byte("x\n"), 0o644) },
			want:  []string{"cursor"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, tc.setup(dir))

			targets, err := resolveTargets("all", dir)
			require.NoError(t, err)

			names := make([]string, 0, len(targets))
			for _, target := range targets {
				names = append(names, target.Name())
			}
			assert.ElementsMatch(t, tc.want, names)
		})
	}
}

// An explicit --target still writes that agent even with no marker: the user asked
// for it.
func TestResolveTargets_ExplicitTargetIgnoresDetection(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o755))

	targets, err := resolveTargets("cursor", dir)
	require.NoError(t, err)

	require.Len(t, targets, 1)
	assert.Equal(t, "cursor", targets[0].Name())
}

func TestGenerate_EmptyProjectDir(t *testing.T) {
	dir := t.TempDir()
	emptyDir := filepath.Join(dir, "empty")
	require.NoError(t, os.MkdirAll(emptyDir, 0o755))

	opts := GenerateOptions{
		ProjectDir:   emptyDir,
		Target:       "claude",
		Architecture: "flat",
	}

	err := Generate(opts)
	require.NoError(t, err)

	// Should create the index file even in an empty dir.
	path := filepath.Join(emptyDir, ".claude", "rules", "verikt-index.md")
	assert.FileExists(t, path)
}

func TestGenerateFromConfig_NilComponents(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "flat",
		Capabilities: nil,
		Components:   nil,
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	// Split output: index file should exist.
	path := filepath.Join(dir, ".claude", "rules", "verikt-index.md")
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	content := string(data)
	assert.Contains(t, content, "Architecture: flat")
}

func TestBuildContent_UnknownArchitecture(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "onion",
		Components:   nil,
	}

	content := buildContent(opts)
	assert.Contains(t, content, "Architecture type: onion")
}

func TestBuildContent_WithFeatures(t *testing.T) {
	opts := GenerateOptions{
		Architecture:    "hexagonal",
		LanguageVersion: "Go 1.26",
		Features: map[string]bool{
			"slices_package":  true,
			"log_slog":        true,
			"range_over_int":  true,
			"range_over_func": true,
			"os_root":         true,
			"weak_pointers":   false, // should be excluded
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "## Language Version")
	assert.Contains(t, content, "Go 1.26 detected")
	assert.Contains(t, content, "slices_package (1.21+)")
	assert.Contains(t, content, "log_slog (1.21+)")
	assert.Contains(t, content, "range_over_int (1.22+)")
	assert.Contains(t, content, "range_over_func (1.23+)")
	assert.Contains(t, content, "os_root (1.24+)")
	assert.NotContains(t, content, "weak_pointers")
	assert.Contains(t, content, "prefer these modern APIs over legacy alternatives")
}

func TestBuildContent_WithoutFeatures_BackwardCompat(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "flat",
		Features:     nil,
	}

	content := buildContent(opts)

	assert.NotContains(t, content, "## Language Version")
	assert.Contains(t, content, "Architecture: flat")
}

func TestBuildContent_FeaturesAllFalse_SkipsSection(t *testing.T) {
	opts := GenerateOptions{
		Architecture:    "flat",
		LanguageVersion: "Go 1.26",
		Features: map[string]bool{
			"slices_package": false,
			"log_slog":       false,
		},
	}

	content := buildContent(opts)

	assert.NotContains(t, content, "## Language Version")
}

func TestBuildContent_FeaturesEmptyMap_SkipsSection(t *testing.T) {
	opts := GenerateOptions{
		Architecture:    "flat",
		LanguageVersion: "Go 1.26",
		Features:        map[string]bool{},
	}

	content := buildContent(opts)

	assert.NotContains(t, content, "## Language Version")
}

func TestBuildContent_FeaturesNoVersion_SkipsSection(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "flat",
		Features:     map[string]bool{"slices_package": true},
	}

	content := buildContent(opts)

	assert.NotContains(t, content, "## Language Version")
}

func TestBuildContent_OnlyActiveFeatures(t *testing.T) {
	opts := GenerateOptions{
		Architecture:    "flat",
		LanguageVersion: "Go 1.22",
		Features: map[string]bool{
			"slices_package":  true,
			"log_slog":        true,
			"maps_package":    false,
			"range_over_int":  true,
			"range_over_func": false,
			"os_root":         false,
		},
	}

	content := buildContent(opts)

	assert.Contains(t, content, "slices_package")
	assert.Contains(t, content, "log_slog")
	assert.Contains(t, content, "range_over_int")
	assert.NotContains(t, content, "maps_package")
	assert.NotContains(t, content, "range_over_func")
	assert.NotContains(t, content, "os_root")
}

func TestBuildContent_EmptyCapabilities(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "flat",
		Capabilities: []string{},
	}

	content := buildContent(opts)
	assert.Contains(t, content, "No capabilities configured")
}

func TestBuildContent_CatalogOnly(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api", "mysql"},
		CatalogOnly:  true,
	}

	content := buildContent(opts)

	// Should contain header and catalog-related sections.
	assert.Contains(t, content, "# verikt -- Architecture Guide")

	// Should NOT contain architecture-specific sections.
	assert.NotContains(t, content, "Architecture: hexagonal")
	assert.NotContains(t, content, "## Layer Rules")
	assert.NotContains(t, content, "## Dependency Direction")
	assert.NotContains(t, content, "## Adding Code")
	assert.NotContains(t, content, "## Capabilities")
	assert.NotContains(t, content, "## Anti-patterns to Avoid")
}

func TestBuildContent_CatalogOnlyFalse_FullOutput(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		CatalogOnly:  false,
	}

	content := buildContent(opts)

	assert.Contains(t, content, "Architecture: hexagonal")
	assert.Contains(t, content, "## Layer Rules")
	assert.Contains(t, content, "## Anti-patterns to Avoid")
	assert.Contains(t, content, "## Capabilities")
}

func TestWriteRuleSummaries_WithRules(t *testing.T) {
	dir := t.TempDir()
	rulesDir := filepath.Join(dir, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))

	// Create a valid rule file.
	ruleYAML := `id: no-fmt-println
engine: grep
severity: warning
description: Do not use fmt.Println
pattern: "fmt\\.Println"
scope:
  - "**/*.go"
`
	require.NoError(t, os.WriteFile(filepath.Join(rulesDir, "no-fmt-println.yaml"), []byte(ruleYAML), 0o644))

	// Create a .go file so scope is not stale.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644))

	var b strings.Builder
	writeRuleSummaries(&b, dir)

	content := b.String()
	assert.Contains(t, content, "## Active Rules")
	assert.Contains(t, content, "no-fmt-println")
	assert.Contains(t, content, "grep")
	assert.Contains(t, content, "warning")
	assert.Contains(t, content, "verikt check")
}

func TestWriteRuleSummaries_NoRulesDir(t *testing.T) {
	dir := t.TempDir()

	var b strings.Builder
	writeRuleSummaries(&b, dir)

	assert.Empty(t, b.String())
}

func TestGuideIntegration_FullOutputWithCatalogAndRules(t *testing.T) {
	dir := t.TempDir()

	// Create .verikt/rules/ with a proxy rule.
	rulesDir := filepath.Join(dir, ".verikt", "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))
	ruleYAML := `id: domain-isolation
engine: grep
severity: error
description: Domain must not import infrastructure
pattern: "infrastructure"
scope:
  - "domain/**/*.go"
`
	require.NoError(t, os.WriteFile(filepath.Join(rulesDir, "domain-isolation.yaml"), []byte(ruleYAML), 0o644))
	// Create a file matching scope so rule isn't stale.
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "domain"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "domain", "entity.go"), []byte("package domain\n"), 0o644))

	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Capabilities: []string{"http-api", "mysql", "auth-jwt"},
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{}},
			{Name: "ports", In: []string{"port/**"}, MayDependOn: []string{"domain"}},
			{Name: "service", In: []string{"service/**"}, MayDependOn: []string{"domain", "ports"}},
			{Name: "adapters", In: []string{"adapter/**"}, MayDependOn: []string{"ports", "domain"}},
		},
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	// Claude target now produces split files.
	indexData, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	indexContent := string(indexData)

	// Index has architecture summary.
	assert.Contains(t, indexContent, "Architecture: hexagonal")
	assert.Contains(t, indexContent, "## Layer Rules")
	assert.Contains(t, indexContent, "## Active Capabilities")
	assert.Contains(t, indexContent, "http-api")
	assert.Contains(t, indexContent, "mysql")
	assert.Contains(t, indexContent, "auth-jwt")

	// Rule summaries in index (compact), full table in the review reference.
	assert.Contains(t, indexContent, "## Active Rules")
	assert.Contains(t, indexContent, "domain-isolation")
	reviewData, err := os.ReadFile(filepath.Join(dir, ".verikt", "references", "review.md"))
	require.NoError(t, err)
	assert.Contains(t, string(reviewData), "| domain-isolation | grep | error |")

	// Category files exist.
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-http.md"))
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-data.md"))
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-security.md"))

	// Old monolithic file should not exist.
	assert.NoFileExists(t, filepath.Join(dir, ".claude", "rules", "verikt.md"))

	// HTTP category has adding code and warnings.
	httpData, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-http.md"))
	require.NoError(t, err)
	httpContent := string(httpData)
	assert.Contains(t, httpContent, "## Adding Code")
	assert.Contains(t, httpContent, "adapter/httphandler/")
}

func TestGuideIntegration_CatalogOnlyMode(t *testing.T) {
	dir := t.TempDir()

	opts := GenerateOptions{
		ProjectDir:   dir,
		Target:       "claude",
		Capabilities: []string{"http-api"},
		CatalogOnly:  true,
		TemplateFS:   testCapFS(),
	}

	err := Generate(opts)
	require.NoError(t, err)

	// CatalogOnly writes a single always-loaded file even for Claude.
	data, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt.md"))
	require.NoError(t, err)
	content := string(data)

	// The catalog dump is on-demand: the always-loaded file points to it.
	assert.NotContains(t, content, "## Capability Catalog")
	assert.Contains(t, content, ".verikt/references/capabilities.md")
	catalogData, err := os.ReadFile(filepath.Join(dir, ".verikt", "references", "capabilities.md"))
	require.NoError(t, err)
	assert.Contains(t, string(catalogData), "## Capability Catalog")
	// No architecture reference in catalog-only mode.
	assert.NoFileExists(t, filepath.Join(dir, ".verikt", "references", "architecture.md"))

	// Should NOT have architecture sections.
	assert.NotContains(t, content, "## Layer Rules")
	assert.NotContains(t, content, "## Dependency Direction")
	assert.NotContains(t, content, "## Anti-patterns to Avoid")
}

func TestForbiddenDeps_ComponentWithNoForbidden(t *testing.T) {
	// Component that may depend on everything else.
	comp := config.Component{
		Name:        "adapters",
		MayDependOn: []string{"domain", "ports", "service"},
	}
	all := []config.Component{
		{Name: "domain"},
		{Name: "ports"},
		{Name: "service"},
		{Name: "adapters"},
	}

	result := forbiddenDeps(comp, all)
	assert.Empty(t, result)
}

func TestFullGuideWithDecisions(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Capabilities: []string{"http-api", "mysql", "auth-jwt"},
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{}},
			{Name: "ports", In: []string{"port/**"}, MayDependOn: []string{"domain"}},
			{Name: "service", In: []string{"service/**"}, MayDependOn: []string{"domain", "ports"}},
			{Name: "adapters", In: []string{"adapter/**"}, MayDependOn: []string{"ports", "domain"}},
		},
		Decisions: []config.Decision{
			{Topic: "architecture-pattern", Tier: 1, Status: "decided", Choice: "hexagonal"},
			{Topic: "authentication-strategy", Tier: 1, Status: "decided", Choice: "jwt"},
			{Topic: "tenant-isolation", Tier: 1, Status: "undecided"},
			{Topic: "failure-strategy", Tier: 2, Status: "undecided"},
		},
	}

	// Claude target: split files.
	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	// Index file exists.
	indexData, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	indexContent := string(indexData)

	assert.Contains(t, indexContent, "Architecture: hexagonal")

	// Category files exist.
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-http.md"))
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-data.md"))
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-security.md"))

	// Non-Claude targets name the open decisions in the always-loaded file.
	err = GenerateFromConfig(dir, cfg, "cursor")
	require.NoError(t, err)
	cursorData, err := os.ReadFile(filepath.Join(dir, ".cursor", "rules", "verikt.mdc"))
	require.NoError(t, err)
	cursorContent := string(cursorData)
	assert.Contains(t, cursorContent, "hexagonal")
	assert.Contains(t, cursorContent, "## Open Decisions")
	assert.Contains(t, cursorContent, "tenant-isolation")
	assert.NotContains(t, cursorContent, "`architecture-pattern`", "decided topics stay out of the always-loaded file")

	// The full decision status lives in the review reference.
	reviewData, err := os.ReadFile(filepath.Join(dir, ".verikt", "references", "review.md"))
	require.NoError(t, err)
	reviewContent := string(reviewData)
	assert.Contains(t, reviewContent, "Decision Status")
	assert.Contains(t, reviewContent, "architecture-pattern")
	assert.Contains(t, reviewContent, "UNDECIDED")
}

func TestOutputTargetPaths(t *testing.T) {
	dir := t.TempDir()
	opts := GenerateOptions{
		ProjectDir:   dir,
		Target:       "all",
		Architecture: "flat",
	}

	require.NoError(t, Generate(opts))

	expected := []string{
		filepath.Join(dir, ".claude", "rules", "verikt-index.md"),
		filepath.Join(dir, ".cursor", "rules", "verikt.mdc"),
		filepath.Join(dir, ".github", "copilot-instructions.md"),
		filepath.Join(dir, ".windsurfrules"),
		filepath.Join(dir, "AGENTS.md"),
		filepath.Join(dir, ".verikt", "references", "architecture.md"),
		filepath.Join(dir, ".verikt", "references", "capabilities.md"),
		filepath.Join(dir, ".verikt", "references", "review.md"),
	}
	for _, path := range expected {
		assert.FileExists(t, path)
	}
	// The scaffold interview is catalog-only onboarding (INV-001).
	assert.NoFileExists(t, filepath.Join(dir, ".verikt", "references", "interview.md"))
	// Cursor no longer writes the deprecated single-file format.
	assert.NoFileExists(t, filepath.Join(dir, ".cursorrules"))
}

// --- Tests for Smart Suggestions, Interaction Warnings, Design Questions ---

func TestWriteSmartSuggestions_ContainsAllRows(t *testing.T) {
	var b strings.Builder
	writeSmartSuggestions(&b, nil)
	content := b.String()

	assert.Contains(t, content, "## Smart Suggestions")
	assert.Contains(t, content, "If You Have")
	assert.Contains(t, content, "You Probably Need")

	// Verify key suggestion rows are present.
	expectedSuggestions := []string{
		"**platform**",
		"**health**",
		"**request-id**",
		"**circuit-breaker**",
		"**retry**",
		"**outbox**",
		"**idempotency**",
		"**uuid**",
		"**migrations**",
		"**validation**",
		"**cors**",
		"**graceful**",
		"**observability**",
	}
	for _, s := range expectedSuggestions {
		assert.Contains(t, content, s, "missing suggestion for %s", s)
	}
}

func TestWriteCriticalInteractionWarnings_ContainsAllWarnings(t *testing.T) {
	var b strings.Builder
	writeCriticalInteractionWarnings(&b)
	content := b.String()

	assert.Contains(t, content, "## Interaction Warnings")

	expectedWarnings := []string{
		"retry without idempotency",
		"event-bus without outbox",
		"http-client without circuit-breaker",
		"multi-tenant without auth",
		"financial operation without audit-log",
		"http-api without health",
		"postgres without uuid",
		"kafka-consumer without graceful shutdown",
		"any service without observability",
		"external call without timeout",
	}
	for _, w := range expectedWarnings {
		assert.Contains(t, content, w, "missing warning: %s", w)
	}
}

func TestWriteCriticalInteractionWarnings_ExplainsConsequences(t *testing.T) {
	var b strings.Builder
	writeCriticalInteractionWarnings(&b)
	content := b.String()

	// Each warning should explain the consequence, not just name the combination.
	assert.Contains(t, content, "DUPLICATE operations")
	assert.Contains(t, content, "event is LOST")
	assert.Contains(t, content, "cascade failure")
	assert.Contains(t, content, "impersonate any tenant")
}

func TestWriteDesignQuestions_ContainsAllQuestions(t *testing.T) {
	var b strings.Builder
	writeDesignQuestions(&b)
	content := b.String()

	assert.Contains(t, content, "## Design Questions")

	// Should have 10 numbered questions.
	for i := 1; i <= 10; i++ {
		prefix := fmt.Sprintf("%d. **", i)
		assert.Contains(t, content, prefix, "missing question %d", i)
	}
}

func TestWriteDesignQuestions_QuestionsAreActionable(t *testing.T) {
	var b strings.Builder
	writeDesignQuestions(&b)
	content := b.String()

	// Each question should have an action (→).
	lines := strings.Split(content, "\n")
	questionCount := 0
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "1.") ||
			strings.HasPrefix(strings.TrimSpace(line), "2.") ||
			strings.HasPrefix(strings.TrimSpace(line), "3.") {
			assert.Contains(t, line, "→", "question should have actionable guidance")
			questionCount++
		}
	}
	assert.GreaterOrEqual(t, questionCount, 3)
}

func TestBuildContent_CatalogOnly_IncludesDesignGuidance(t *testing.T) {
	opts := GenerateOptions{
		CatalogOnly: true,
	}

	content := buildContent(opts)

	// The critical sections that make the guide effective MUST be present.
	assert.Contains(t, content, "## Smart Suggestions")
	assert.Contains(t, content, "## Interaction Warnings")
	assert.Contains(t, content, "## Design Questions")

	// These sections should NOT be present in catalog-only mode.
	assert.NotContains(t, content, "## Architecture:")
	assert.NotContains(t, content, "## Layer Rules")
	assert.NotContains(t, content, "## Anti-patterns to Avoid")
}

func TestBuildContent_FullMode_IncludesDesignGuidance(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		CatalogOnly:  false,
	}

	content := buildContent(opts)

	// Design guidance should be present in full mode too.
	assert.Contains(t, content, "## Smart Suggestions")
	assert.Contains(t, content, "## Interaction Warnings")
	assert.Contains(t, content, "## Design Questions")

	// Architecture sections should also be present.
	assert.Contains(t, content, "Architecture: hexagonal")
}

func TestSmartSuggestions_TableFormatIsValid(t *testing.T) {
	var b strings.Builder
	writeSmartSuggestions(&b, nil)
	content := b.String()

	lines := strings.Split(content, "\n")

	// Find the table header and separator.
	hasHeader := false
	hasSeparator := false
	dataRows := 0
	for _, line := range lines {
		if strings.Contains(line, "If You Have") && strings.Contains(line, "You Probably Need") {
			hasHeader = true
		}
		if strings.HasPrefix(line, "|---") {
			hasSeparator = true
		}
		if hasHeader && hasSeparator && strings.HasPrefix(line, "|") && !strings.HasPrefix(line, "|---") && !strings.Contains(line, "If You Have") {
			dataRows++
		}
	}

	assert.True(t, hasHeader, "table should have a header")
	assert.True(t, hasSeparator, "table should have a separator")
	assert.GreaterOrEqual(t, dataRows, 10, "should have at least 10 suggestion rows")
}

func TestCriticalWarnings_AllHaveBoldPrefix(t *testing.T) {
	var b strings.Builder
	writeCriticalInteractionWarnings(&b)

	lines := strings.Split(b.String(), "\n")
	warningLines := 0
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- **") {
			warningLines++
			// Each should have the → separator.
			assert.Contains(t, line, "→", "warning should have consequence after →")
		}
	}
	assert.Equal(t, 10, warningLines, "should have exactly 10 warnings (5 MUST + 5 SHOULD)")
}

// --- Tests for guide mode config ---

func TestWriteAgentInstructions_PassiveMode(t *testing.T) {
	var b strings.Builder
	writeAgentInstructions(&b, "passive")
	content := b.String()

	assert.Contains(t, content, "Research first")
	assert.Contains(t, content, "Architecture Notes last")
	assert.Contains(t, content, "Omit this section if nothing applies")
	assert.NotContains(t, content, "session start")
	assert.NotContains(t, content, "Suggested Prompts")
}

func TestWriteAgentInstructions_AuditMode(t *testing.T) {
	var b strings.Builder
	writeAgentInstructions(&b, "audit")
	content := b.String()

	assert.Contains(t, content, "session start")
	assert.Contains(t, content, "Read the codebase")
	assert.Contains(t, content, "Architecture Audit")
	assert.Contains(t, content, "Lead with a gap report")
	assert.NotContains(t, content, "Research first")
}

func TestWriteAgentInstructions_PromptedMode(t *testing.T) {
	var b strings.Builder
	writeAgentInstructions(&b, "prompted")
	content := b.String()

	assert.Contains(t, content, "Research first")
	assert.Contains(t, content, "Architecture Notes last")
	assert.Contains(t, content, "Suggested Prompts")
	assert.NotContains(t, content, "session start")
}

func TestWriteAgentInstructions_DefaultIsPassive(t *testing.T) {
	var b strings.Builder
	writeAgentInstructions(&b) // no mode arg
	content := b.String()

	assert.Contains(t, content, "Research first")
	assert.NotContains(t, content, "session start")
}

func TestWriteSuggestedPrompts(t *testing.T) {
	var b strings.Builder
	writeSuggestedPrompts(&b)
	content := b.String()

	assert.Contains(t, content, "## Suggested Prompts")
	assert.Contains(t, content, "Audit this codebase against verikt.yaml")
	assert.Contains(t, content, "capabilities am I missing")
	assert.Contains(t, content, "dangerous capability combinations")
}

func TestBuildContent_PromptedMode_IncludesSuggestedPrompts(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		GuideMode:    "prompted",
	}
	content := buildContent(opts)
	assert.Contains(t, content, "## Suggested Prompts")
	assert.Contains(t, content, "Audit this codebase")
}

func TestBuildContent_PassiveMode_NoSuggestedPrompts(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		GuideMode:    "passive",
	}
	content := buildContent(opts)
	assert.NotContains(t, content, "## Suggested Prompts")
}

func TestBuildContent_AuditMode_NoSuggestedPrompts(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		GuideMode:    "audit",
	}
	content := buildContent(opts)
	assert.NotContains(t, content, "## Suggested Prompts")
	assert.Contains(t, content, "Architecture Audit")
}

func TestGuideModeConfig_DefaultIsPassive(t *testing.T) {
	cfg := config.GuideConfig{}
	assert.Equal(t, "passive", cfg.GuideMode())
}

func TestGuideModeConfig_AuditMode(t *testing.T) {
	cfg := config.GuideConfig{Mode: "audit"}
	assert.Equal(t, "audit", cfg.GuideMode())
}

func TestGuideModeConfig_PromptedMode(t *testing.T) {
	cfg := config.GuideConfig{Mode: "prompted"}
	assert.Equal(t, "prompted", cfg.GuideMode())
}

func TestGuideModeConfig_InvalidDefaultsToPassive(t *testing.T) {
	cfg := config.GuideConfig{Mode: "invalid"}
	assert.Equal(t, "passive", cfg.GuideMode())
}

func TestGenerateFromConfig_PropagatesGuideMode(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Capabilities: []string{"http-api"},
		Guide:        config.GuideConfig{Mode: "prompted"},
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "Suggested Prompts")
}

func TestGenerateFromConfig_AuditMode_IndexHasAuditInstructions(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "flat",
		Guide:        config.GuideConfig{Mode: "audit"},
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	content := string(data)
	assert.Contains(t, content, "session start")
	assert.Contains(t, content, "Architecture Audit")
}

// --- Tests for Governance Checkpoint ---

func TestBuildContent_ContainsGovernanceCheckpoint(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
	}

	content := BuildContent(opts)

	assert.Contains(t, content, "## Governance Checkpoint")
}

func TestBuildContent_GovernanceCheckpointBeforeArchitecture(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
	}

	content := BuildContent(opts)

	checkpointPos := strings.Index(content, "## Governance Checkpoint")
	architecturePos := strings.Index(content, "## Architecture:")
	require.NotEqual(t, -1, checkpointPos, "Governance Checkpoint section not found")
	require.NotEqual(t, -1, architecturePos, "Architecture section not found")
	assert.Less(t, checkpointPos, architecturePos, "Governance Checkpoint must appear before Architecture")
}

func TestBuildContent_GovernanceCheckpoint_PassiveMode(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		GuideMode:    "passive",
	}

	content := BuildContent(opts)

	assert.Contains(t, content, "## Governance Checkpoint")
	assert.Contains(t, content, "Before modifying any file, pause and verify:")
	assert.Contains(t, content, "re-check compliance before taking the next action")
}

func TestBuildContent_GovernanceCheckpoint_AuditMode(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "flat",
		GuideMode:    "audit",
	}

	content := BuildContent(opts)

	assert.Contains(t, content, "## Governance Checkpoint")
}

func TestBuildContent_GovernanceCheckpoint_PromptedMode(t *testing.T) {
	opts := GenerateOptions{
		Architecture: "hexagonal",
		TemplateFS:   goTemplates(),
		Capabilities: []string{"http-api"},
		GuideMode:    "prompted",
	}

	content := BuildContent(opts)

	assert.Contains(t, content, "## Governance Checkpoint")
}

func TestBuildSplitContent_IndexContainsGovernanceCheckpoint(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Capabilities: []string{"http-api"},
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	content := string(data)

	assert.Contains(t, content, "## Governance Checkpoint")
}

func TestBuildSplitContent_GovernanceCheckpointBeforeArchitecture(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Capabilities: []string{"http-api"},
	}

	err := GenerateFromConfig(dir, cfg, "claude", goTemplates())
	require.NoError(t, err)

	data, err := os.ReadFile(filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	require.NoError(t, err)
	content := string(data)

	checkpointPos := strings.Index(content, "## Governance Checkpoint")
	architecturePos := strings.Index(content, "## Architecture:")
	require.NotEqual(t, -1, checkpointPos, "Governance Checkpoint section not found in index")
	require.NotEqual(t, -1, architecturePos, "Architecture section not found in index")
	assert.Less(t, checkpointPos, architecturePos, "Governance Checkpoint must appear before Architecture in split index")
}
