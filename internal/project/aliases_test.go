package project

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// aliasesOf returns the targets of each alias by its pattern.
func aliasesOf(t *testing.T, files map[string]string) (map[string][]string, []Broken) {
	t.Helper()
	p, err := Open(write(t, files), TypeScript)
	require.NoError(t, err)
	byPattern := map[string][]string{}
	for _, a := range p.Aliases {
		byPattern[a.Pattern] = a.Targets
	}
	return byPattern, p.Broken
}

func TestAliasesComeFromTsconfig(t *testing.T) {
	got, broken := aliasesOf(t, map[string]string{
		"tsconfig.json": `{
			// where the build looks
			"extends": "./base", /* "paths": {} */
			"compilerOptions": { "strict": true, },
		}`,
		"base.json": `{"compilerOptions": {"paths": {"@/*": ["./src/*"], "~db": ["src/db.ts", "lib/db.ts"]}}}`,
	})

	assert.Empty(t, broken)
	assert.Equal(t, map[string][]string{"@/*": {"src/*"}, "~db": {"src/db.ts", "lib/db.ts"}}, got)
}

// Vite writes a tsconfig.json that only refers to the ones with the settings.
func TestAliasesComeFromReferencedConfigs(t *testing.T) {
	got, _ := aliasesOf(t, map[string]string{
		"tsconfig.json":     `{"files": [], "references": [{"path": "./tsconfig.app.json"}, {"path": "./pkg"}]}`,
		"tsconfig.app.json": `{"compilerOptions": {"baseUrl": ".", "paths": {"@/*": ["src/*"]}}, "references": [{"path": "."}]}`,
	})

	assert.Equal(t, []string{"src/*"}, got["@/*"])
}

func TestABaseUrlMakesAliasesOfWhatExistsThere(t *testing.T) {
	got, _ := aliasesOf(t, map[string]string{
		"jsconfig.json":      `{"compilerOptions": {"baseUrl": "src"}}`,
		"src/adapters/db.js": "",
		"src/index.js":       "",
	})

	assert.Equal(t, []string{"src/adapters/*"}, got["adapters/*"])
	assert.Equal(t, []string{"src/index"}, got["index"])
	assert.NotContains(t, got, "express")
}

func TestAliasesComeFromPackageJSON(t *testing.T) {
	got, _ := aliasesOf(t, map[string]string{
		"package.json": `{"name": "root", "imports": {"#db": {"node": "./src/db.js", "default": "./src/db-web.js"}, "#fs": "fs-extra"}}`,
		"packages/core/package.json": `{"name": "@app/core", "main": "dist/index.js",
			"exports": {".": "./dist/index.js", "./db": {"import": "./dist/db.js"}}}`,
	})

	assert.Equal(t, []string{"src/db-web.js", "src/db.js"}, got["#db"])
	assert.Contains(t, got["@app/core"], "packages/core/src/index")
	assert.Contains(t, got["@app/core/db"], "packages/core/src/db")
	assert.Equal(t, []string{"packages/core/src/*", "packages/core/*"}, got["@app/core/*"])
}

// A generator keeps templates of package.json that are no JSON.
func TestAConfigThatDoesNotParseIsNotedAndDoesNotStopTheCheck(t *testing.T) {
	got, broken := aliasesOf(t, map[string]string{
		"tsconfig.json":              `{"compilerOptions": {"paths": {"@/*": ["src/*"]}}}`,
		"templates/app/package.json": `{"name": {{ name }}}`,
	})

	assert.Contains(t, got, "@/*")
	require.Len(t, broken, 1)
	assert.Equal(t, "templates/app/package.json", broken[0].File)
}
