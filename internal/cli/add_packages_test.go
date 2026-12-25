package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tsProjectConfig = "language: typescript\narchitecture: hexagonal\ncapabilities:\n  - platform\n"

func typeScriptProject(t *testing.T, manifest string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte(tsProjectConfig), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), []byte(manifest), 0o644))
	chdir(t, dir)
	return dir
}

func readIn(t *testing.T, dir, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, file))
	require.NoError(t, err)
	return string(data)
}

// A package.json that verikt cannot change stopped it after the files and verikt.yaml
// were written, and the next run called the capability installed.
func TestAddWritesNothingWhenPackageJsonCannotBeChanged(t *testing.T) {
	dir := typeScriptProject(t, `{"dependencies": []}`)

	require.ErrorContains(t, addCapability(t, "redis"), "package.json: dependencies")

	assert.Equal(t, tsProjectConfig, readIn(t, dir, "verikt.yaml"))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
}

// A guide that cannot be written came after verikt.yaml and before package.json.
func TestAddCanBeRepeatedAfterAGuideCouldNotBeWritten(t *testing.T) {
	dir := typeScriptProject(t, `{"name": "svc"}`)
	guideFile := filepath.Join(dir, "AGENTS.md")
	require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "AGENTS.md"), guideFile))

	require.ErrorContains(t, addCapability(t, "redis"), "run the same command again")
	assert.Equal(t, tsProjectConfig, readIn(t, dir, "verikt.yaml"))

	require.NoError(t, os.Remove(guideFile))
	require.NoError(t, addCapability(t, "redis"))
	assert.Contains(t, readIn(t, dir, "verikt.yaml"), "redis")
	assert.Contains(t, readIn(t, dir, "package.json"), "ioredis")
}

// tracing.ts is loaded by the scripts and the image, which verikt add leaves alone.
func TestAddSaysHowToLoadTracing(t *testing.T) {
	dir := t.TempDir()
	for file, content := range map[string]string{
		"package.json": `{"scripts": {"start": "node dist/index.js"}}`,
		"Dockerfile":   `CMD ["node", "--import", "./dist/infrastructure/telemetry/tracing.js", "dist/index.js"]`,
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644))
	}
	notes := filesWrittenWithout(dir, "typescript", []string{"observability"})
	require.Len(t, notes, 1, "the Dockerfile loads it already")
	assert.Contains(t, notes[0], "--import ./dist/infrastructure/telemetry/tracing.js in the start script of package.json")
}
