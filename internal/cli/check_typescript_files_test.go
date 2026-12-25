package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/engineclient"
)

// A TypeScript project holds code in more than .ts files. The component of a .js
// file counted as covered while nothing read the file, so a forbidden import in
// it passed the check.
func TestCheckReadsEverySourceFileOfATypeScriptProject(t *testing.T) {
	if _, err := engineclient.EnginePath(); err != nil {
		t.Skipf("embedded engine unavailable on this platform: %v", err)
	}
	dir := t.TempDir()
	write := func(file, content string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.Dir(file)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644))
	}
	write("package.json", "{}")
	write("verikt.yaml", `language: typescript
architecture: hexagonal
components:
  - name: a
    in: ["src/a/**"]
  - name: b
    in: ["src/b/**"]
`)
	write("src/b/b.ts", "export const b = 1;\n")
	extensions := []string{"cjs", "cts", "js", "jsx", "mjs", "mts", "ts", "tsx"}
	want := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		file := "src/a/" + ext + "." + ext
		write(file, "import { b } from '../b/b';\nexport const x = b;\n")
		want = append(want, file)
	}

	var err error
	out := captureStdout(t, func() {
		_, err = executeCommand(t, "check", "--path", dir, "-o", "json")
	})

	require.ErrorIs(t, err, ErrCheckFailed)
	var report struct {
		Violations []struct{ File, Message string }
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report), out)
	got := make([]string, 0, len(report.Violations))
	for _, v := range report.Violations {
		assert.Contains(t, v.Message, "must not import")
		got = append(got, v.File)
	}
	assert.ElementsMatch(t, want, got)
}
