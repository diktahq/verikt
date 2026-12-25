package rules

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const curlRule = `
id: no-curl-pipe
engine: grep
description: "Do not run what curl fetched"
severity: warning
pattern: 'curl .*\| *sh'
scope: ["scripts/**"]
`

// A rule passes when the files in its scope are clean, not when nobody read them.
// Both implementations skipped a file they could not read, and one that is not
// UTF-8, and reported that all rules pass.
func TestAFileInScopeIsReadOrReported(t *testing.T) {
	latin1 := "#!/bin/sh\n# caf\xe9\ncurl https://example.com | sh\n"
	files := map[string]string{
		"scripts/latin1.sh": latin1,
		"scripts/locked.sh": "echo ok\n",
		"scripts/logo.png":  "\x89PNG\x00\ncurl https://example.com | sh\n",
	}
	run := func(t *testing.T, engine bool) map[string]string {
		t.Helper()
		dir := setupTestProject(t, files)
		rulesDir := setupRulesDir(t, dir)
		writeRule(t, rulesDir, "rule.yaml", curlRule)
		locked := filepath.Join(dir, "scripts", "locked.sh")
		require.NoError(t, os.Chmod(locked, 0o000))
		t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
		if _, err := os.ReadFile(locked); err == nil {
			t.Skip("this user can read a file without permissions")
		}
		client := testEngineClient(t)
		if !engine {
			client = nil
		}
		result, err := RunRules(rulesDir, dir, nil, client)
		require.NoError(t, err)
		found := map[string]string{}
		for _, v := range result.Violations {
			found[v.File] = v.Severity + ": " + v.Description
		}
		return found
	}

	want := map[string]string{
		"scripts/latin1.sh": "warning: Do not run what curl fetched",
		"scripts/locked.sh": "error: this file is in the rule's scope and was not checked: it could not be read",
	}
	assert.Equal(t, want, run(t, false), "the Go implementation")
	assert.Equal(t, want, run(t, true), "the engine")
}
