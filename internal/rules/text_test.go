package rules

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The engine reads the same cases in sources::tests, so the two agree on what is text.
func TestTextIsToldFromBinaryAsTheEngineDoes(t *testing.T) {
	cases, err := os.ReadFile(filepath.Join("testdata", "encodings.txt"))
	require.NoError(t, err)
	checked := 0
	for line := range strings.Lines(string(cases)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		name, rest, _ := strings.Cut(strings.TrimSpace(line), ": ")
		want, bytes, _ := strings.Cut(rest, " ")
		content, err := hex.DecodeString(strings.ReplaceAll(bytes, " ", ""))
		require.NoError(t, err, name)
		file := filepath.Join(t.TempDir(), "case")
		require.NoError(t, os.WriteFile(file, content, 0o644))

		text, isText, err := readText(file)

		require.NoError(t, err, name)
		assert.Equal(t, want == "text", isText, name)
		if isText {
			assert.Contains(t, string(text), "curl", name)
		}
		checked++
	}
	assert.GreaterOrEqual(t, checked, 9)
}

// A file that verikt cannot parse may hold what the rule forbids.
func TestAnASTRuleReportsAFileItCannotParse(t *testing.T) {
	dir := setupTestProject(t, map[string]string{"ok.go": "package a\n", "broken.go": "package a\nfunc {\n"})

	got, err := runASTIn(Rule{ID: "x", Engine: "ast", Detector: "naked-goroutine", Severity: "warning", Scope: []string{"**/*.go"}}, dir, nil)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "broken.go", got[0].File)
	assert.Equal(t, "error", got[0].Severity)
	assert.Contains(t, got[0].Description, "was not checked: it could not be parsed")
}
