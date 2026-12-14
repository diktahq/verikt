package guide

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/diktahq/verikt/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A project that already keeps its own hooks in settings.json, written the way
// a person writes them (keys in an order Go's marshaller would change). Any
// rewrite by verikt shows up as a byte difference.
const handWrittenSettings = "{\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"command\": \"$HOME/.edikt/hooks/stop-hook.sh\",\n            \"type\": \"command\"\n          }\n        ]\n      }\n    ]\n  }\n}\n"

func noHooksFixture(t *testing.T) (dir string, settingsPath string) {
	t.Helper()
	dir = t.TempDir()
	settingsPath = filepath.Join(dir, ".claude", "settings.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(settingsPath), 0o755))
	require.NoError(t, os.WriteFile(settingsPath, []byte(handWrittenSettings), 0o644))
	return dir, settingsPath
}

func generateClaude(t *testing.T, dir string, noHooks bool) {
	t.Helper()
	opts := OptionsFromConfig(dir, &config.VeriktConfig{Architecture: "flat"}, "claude")
	opts.NoHooks = noHooks
	require.NoError(t, Generate(opts))
}

func TestGenerate_NoHooksLeavesSettingsJSONByteIdentical(t *testing.T) {
	dir, settingsPath := noHooksFixture(t)

	generateClaude(t, dir, true)

	after, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	assert.Equal(t, handWrittenSettings, string(after))
}

func TestGenerate_NoHooksWritesNoHookScripts(t *testing.T) {
	dir, _ := noHooksFixture(t)

	generateClaude(t, dir, true)

	assert.NoFileExists(t, filepath.Join(dir, ".claude", "hooks", "verikt-check.sh"))
	assert.NoFileExists(t, filepath.Join(dir, ".claude", "hooks", "verikt-guide-refresh.sh"))
}

func TestGenerate_NoHooksDoesNotCreateSettingsJSON(t *testing.T) {
	dir := t.TempDir()

	generateClaude(t, dir, true)

	assert.NoFileExists(t, filepath.Join(dir, ".claude", "settings.json"))
}

func TestGenerate_NoHooksStillWritesRulesAndReferences(t *testing.T) {
	dir, _ := noHooksFixture(t)

	generateClaude(t, dir, true)

	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	for _, ref := range []string{"architecture.md", "capabilities.md", "review.md"} {
		assert.FileExists(t, filepath.Join(dir, ".verikt", "references", ref))
	}
}

// .guide-hash exists only so the SessionStart refresh hook can tell that
// verikt.yaml changed. Without the hook nothing reads it, and a tracked copy
// would churn on every verikt.yaml edit.
func TestGenerate_NoHooksWritesNoGuideHash(t *testing.T) {
	dir, _ := noHooksFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte("architecture: flat\n"), 0o644))

	generateClaude(t, dir, true)

	assert.NoFileExists(t, filepath.Join(dir, ".verikt", ".guide-hash"))
}

func TestGenerate_WithoutNoHooksInstallsHooksAndRewritesSettings(t *testing.T) {
	dir, settingsPath := noHooksFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte("architecture: flat\n"), 0o644))

	generateClaude(t, dir, false)

	assert.FileExists(t, filepath.Join(dir, ".claude", "hooks", "verikt-check.sh"))
	assert.FileExists(t, filepath.Join(dir, ".claude", "hooks", "verikt-guide-refresh.sh"))
	assert.FileExists(t, filepath.Join(dir, ".verikt", ".guide-hash"))
	after, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	assert.NotEqual(t, handWrittenSettings, string(after))
	assert.Contains(t, string(after), "verikt-check.sh")
	assert.Contains(t, string(after), "stop-hook.sh", "the project's own hook must survive")
}

// Hooks an earlier run installed are the project's now: the docs promise
// --no-hooks leaves them where they are, not that it removes or refreshes them.
func TestGenerate_NoHooksLeavesEarlierHooksUntouched(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte("architecture: flat\n"), 0o644))
	generateClaude(t, dir, false)
	tracked := []string{
		filepath.Join(".claude", "hooks", "verikt-check.sh"),
		filepath.Join(".claude", "hooks", "verikt-guide-refresh.sh"),
		filepath.Join(".claude", "settings.json"),
		filepath.Join(".verikt", ".guide-hash"),
	}
	before := map[string][]byte{}
	for _, rel := range tracked {
		data, err := os.ReadFile(filepath.Join(dir, rel))
		require.NoError(t, err)
		before[rel] = data
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte("architecture: flat\n# edited\n"), 0o644))

	generateClaude(t, dir, true)

	for _, rel := range tracked {
		after, err := os.ReadFile(filepath.Join(dir, rel))
		require.NoError(t, err)
		assert.Equal(t, string(before[rel]), string(after), "%s changed", rel)
	}
}

// --no-hooks concerns the Claude target only; every other agent's file is
// still written.
func TestGenerate_NoHooksWithTargetAllStillWritesTheOtherTargets(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# My notes\n"), 0o644))
	opts := OptionsFromConfig(dir, &config.VeriktConfig{Architecture: "flat"}, "all")
	opts.NoHooks = true

	require.NoError(t, Generate(opts))

	agents, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(agents), "<!-- verikt:start -->")
	assert.Contains(t, string(agents), "# My notes")
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
	assert.NoDirExists(t, filepath.Join(dir, ".claude", "hooks"))
}

// verikt add, init and new regenerate the guide from verikt.yaml with no flag
// in sight, so the opt-out has to be readable from the config.
func TestGenerateFromConfig_HooksFalseInTheConfigInstallsNoHooks(t *testing.T) {
	dir, settingsPath := noHooksFixture(t)
	hooks := false
	cfg := &config.VeriktConfig{Architecture: "flat", Guide: config.GuideConfig{Hooks: &hooks}}

	require.NoError(t, GenerateFromConfig(dir, cfg, "claude"))

	assert.NoDirExists(t, filepath.Join(dir, ".claude", "hooks"))
	after, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	assert.Equal(t, handWrittenSettings, string(after))
	assert.FileExists(t, filepath.Join(dir, ".claude", "rules", "verikt-index.md"))
}

func TestGenerateFromConfig_HooksUnsetInTheConfigStillInstallsHooks(t *testing.T) {
	dir, _ := noHooksFixture(t)

	require.NoError(t, GenerateFromConfig(dir, &config.VeriktConfig{Architecture: "flat"}, "claude"))

	assert.FileExists(t, filepath.Join(dir, ".claude", "hooks", "verikt-check.sh"))
}
