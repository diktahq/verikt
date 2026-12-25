package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte(content), 0o644))
	}
	return root
}

func named(names ...string) map[string]string {
	files := map[string]string{}
	for _, name := range names {
		files[name] = ""
	}
	return files
}

func TestOpenListsTheSourceOfAGoProject(t *testing.T) {
	files := named("main.go", "a/a.go", "a/a_test.go", "a/README.md", "testdata/x.go", ".hidden/x.go",
		"vendor/x/x.go", "internal/vendor/vendor.go", "node_modules/x/x.go", "other/x.go", "dist/dist.go")
	files["go.mod"] = "module example.com/app // the app\n"
	files["other/go.mod"] = "module example.com/other\n"
	root := write(t, files)
	require.NoError(t, os.Symlink(filepath.Join(root, "main.go"), filepath.Join(root, "a", "link.go")))
	require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(root, "linked")))

	p, err := Open(root, "Go")

	require.NoError(t, err)
	assert.Equal(t, []string{"main.go", "a/a.go", "dist/dist.go", "internal/vendor/vendor.go"}, p.Files)
	assert.Equal(t, []string{".", "a", "dist", "internal/vendor"}, p.SourceDirs())
	assert.Equal(t, []string{"a/link.go"}, p.Links)
	assert.Equal(t, "example.com/app", p.Module)
}

func TestOpenListsTheSourceOfATypeScriptProject(t *testing.T) {
	files := named("src/a.ts", "src/a.test.ts", "src/b.spec.tsx", "src/c.js", "src/d.vue", "src/.ts", "src/e.d.ts",
		"src/__tests__/x.ts", "src/__mocks__/x.ts", "dist/x.js", "src/dist/x.ts", "node_modules/x/x.js", "src/e.css")
	files["package.json"] = "{}"

	p, err := Open(write(t, files), "javascript")

	require.NoError(t, err)
	assert.Equal(t, []string{"src/a.ts", "src/c.js", "src/d.vue", "src/e.d.ts", "src/dist/x.ts"}, p.Files)
}

// Without a module path no import would be the project's own, and every rule would pass.
func TestOpenRefusesAGoModThatNamesNoModule(t *testing.T) {
	_, err := Open(write(t, map[string]string{"go.mod": "go 1.25\n"}), Go)
	require.ErrorContains(t, err, "names no module")

	p, err := Open(write(t, named("main.go")), Go)
	require.NoError(t, err)
	assert.Empty(t, p.Module)
}

func TestLeavesOutSaysWhatIsLeftOutOnPurpose(t *testing.T) {
	root := write(t, map[string]string{"package.json": "", "src/a.ts": "", "go.mod": "", "other/go.mod": ""})
	ts := Project{Root: root, Language: TypeScript}
	for _, rel := range []string{"src/__mocks__/db.ts", "src/a.test.ts", "src/a.test", "dist/a.js", "src/.gen/a.ts"} {
		assert.True(t, ts.LeavesOut(rel), rel)
	}
	for _, rel := range []string{"src/a.ts", "src/missing", "src/logo.svg", "node_modules/x/.y/z.js", "../lib/.a/x.ts"} {
		assert.False(t, ts.LeavesOut(rel), rel)
	}

	goProject := Project{Root: root, Language: Go}
	assert.True(t, goProject.LeavesOut("internal/testdata/db"))
	assert.False(t, goProject.LeavesOut("internal/db"))
	assert.False(t, goProject.LeavesOut("other/testdata"), "another module is not this project's code")
}

func TestWithoutTakesWhatIsBelowAFolderAlong(t *testing.T) {
	p, err := Open(write(t, named("a/a.go", "gen/b.go", "gen/deep/c.go")), Go)
	require.NoError(t, err)

	p = p.Without(func(rel string) bool { return rel == "gen" })

	assert.Equal(t, []string{"a/a.go"}, p.Files)
	assert.Equal(t, []string{".", "a"}, p.Dirs)
}

func TestTextFilesListsWhatARuleMayRead(t *testing.T) {
	files := named("a.sh", "app/_components/b.tsx", "_old/c.go", "_old/deep/d.go", "target/e.go", "svc/target/f.go",
		"testdata/g.txt", ".github/h.yml", "vendor/i.go", "node_modules/j.js", "src/vendor/k.go")
	files["Cargo.toml"] = ""
	root := write(t, files)
	require.NoError(t, os.Symlink(filepath.Join(root, "a.sh"), filepath.Join(root, "link.sh")))

	p, err := TextFiles(root)

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Cargo.toml", "a.sh", "app/_components/b.tsx", "svc/target/f.go", "src/vendor/k.go"}, p.Files)
	assert.Equal(t, []string{"a.sh"}, p.Only([]string{"a.sh", "gone.sh"}).Files)

	_, err = TextFiles(filepath.Join(root, "missing"))
	require.Error(t, err)
}

func TestLanguageKnowsTheUsualNames(t *testing.T) {
	for name, want := range map[string]string{
		"go": Go, "Golang": Go, " Go ": Go, "typescript": TypeScript, "TypeScript": TypeScript, "ts": TypeScript,
		"javascript": TypeScript, "JS": TypeScript,
	} {
		got, known := Language(name)
		assert.True(t, known, name)
		assert.Equal(t, want, got, name)
	}
	_, known := Language("rust")
	assert.False(t, known)
}
