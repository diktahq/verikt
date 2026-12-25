package cli

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/diktahq/verikt/internal/treewalk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// LLM-F6: --catalog-only in a project with verikt.yaml deleted
// .verikt/references/architecture.md and stripped the layer rules from
// AGENTS.md. The global rule tells agents to run it when a user asks about
// capabilities, so the configured guide was regressed by an innocent question.
func TestRunGuide_CatalogOnlyRefusesConfiguredProject(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("verikt.yaml",
		[]byte("language: go\narchitecture: hexagonal\ncapabilities:\n  - http-api\n"), 0o644))
	require.NoError(t, runGuide(io.Discard, guideFlags{target: "agents"}))
	before := readTree(t, dir)
	require.Contains(t, before, filepath.Join(".verikt", "references", "architecture.md"))

	err := runGuide(io.Discard, guideFlags{target: "agents", catalogOnly: true})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "verikt.yaml")
	assert.Contains(t, err.Error(), ".verikt/references/capabilities.md")
	assert.Equal(t, before, readTree(t, dir), "catalog-only must leave a configured project's guide alone")
}

func TestRunGuide_CatalogOnlyWithoutConfigWritesCatalog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	require.NoError(t, runGuide(io.Discard, guideFlags{target: "agents", catalogOnly: true}))

	assert.FileExists(t, filepath.Join(dir, ".verikt", "references", "capabilities.md"))
	assert.FileExists(t, filepath.Join(dir, "AGENTS.md"))
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, treewalk.Walk(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(data)
		return nil
	}))
	return out
}

// Runs the command itself, so a flag that is declared but not bound to
// guideFlags fails here and not only in production.
func TestNewGuideCommand_NoHooksFlagSkipsTheHooks(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("verikt.yaml",
		[]byte("language: go\narchitecture: hexagonal\ncapabilities:\n  - http-api\n"), 0o644))
	require.NoError(t, os.MkdirAll(".claude", 0o755))
	cmd := newGuideCommand(nil)
	cmd.SetArgs([]string{"--target", "claude", "--no-hooks"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	require.NoError(t, cmd.Execute())

	assert.NoDirExists(t, filepath.Join(".claude", "hooks"))
	assert.NoFileExists(t, filepath.Join(".claude", "settings.json"))
	assert.FileExists(t, filepath.Join(".claude", "rules", "verikt-index.md"))
}

func TestNewGuideCommand_InstallsTheHooksWithoutTheFlag(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("verikt.yaml",
		[]byte("language: go\narchitecture: hexagonal\ncapabilities:\n  - http-api\n"), 0o644))
	require.NoError(t, os.MkdirAll(".claude", 0o755))
	cmd := newGuideCommand(nil)
	cmd.SetArgs([]string{"--target", "claude"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)

	require.NoError(t, cmd.Execute())

	assert.FileExists(t, filepath.Join(".claude", "hooks", "verikt-check.sh"))
}

func TestRunGuide_NoHooksLeavesClaudeSettingsAndHooksAlone(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("verikt.yaml",
		[]byte("language: go\narchitecture: hexagonal\ncapabilities:\n  - http-api\n"), 0o644))
	require.NoError(t, os.MkdirAll(".claude", 0o755))
	settings := "{\n  \"permissions\": {\"allow\": []}\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(".claude", "settings.json"), []byte(settings), 0o644))

	require.NoError(t, runGuide(io.Discard, guideFlags{target: "claude", noHooks: true}))

	got, err := os.ReadFile(filepath.Join(".claude", "settings.json"))
	require.NoError(t, err)
	assert.Equal(t, settings, string(got))
	assert.NoDirExists(t, filepath.Join(".claude", "hooks"))
	assert.FileExists(t, filepath.Join(".claude", "rules", "verikt-index.md"))
}

func TestRunGuide_HooksFalseInVeriktYAMLInstallsNoHooksWithoutTheFlag(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("verikt.yaml",
		[]byte("language: go\narchitecture: hexagonal\ncapabilities:\n  - http-api\nguide:\n  hooks: false\n"), 0o644))
	require.NoError(t, os.MkdirAll(".claude", 0o755))

	require.NoError(t, runGuide(io.Discard, guideFlags{target: "claude"}))

	assert.NoDirExists(t, filepath.Join(".claude", "hooks"))
	assert.NoFileExists(t, filepath.Join(".claude", "settings.json"))
	assert.FileExists(t, filepath.Join(".claude", "rules", "verikt-index.md"))
}
