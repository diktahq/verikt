package treewalk

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkedProject has a file and a folder of its own, and a link to each of two
// things outside it.
func linkedProject(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	project, outside := filepath.Join(base, "project"), filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(project, "own"), outside} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	for _, file := range []string{filepath.Join(project, "own", "a.go"), filepath.Join(outside, "b.go")} {
		require.NoError(t, os.WriteFile(file, []byte("package p\n"), 0o644))
	}
	require.NoError(t, os.Symlink(outside, filepath.Join(project, "linkeddir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "b.go"), filepath.Join(project, "own", "linked.go")))
	return project
}

func walked(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	require.NoError(t, Walk(root, func(path string, _ fs.DirEntry, err error) error {
		require.NoError(t, err)
		rel, err := filepath.Rel(root, path)
		require.NoError(t, err)
		out = append(out, filepath.ToSlash(rel))
		return nil
	}))
	return out
}

func TestWalkNeverReportsASymlink(t *testing.T) {
	assert.Equal(t, []string{".", "own", "own/a.go"}, walked(t, linkedProject(t)))
}

func TestWalkFollowsTheRootTheUserNamed(t *testing.T) {
	project := linkedProject(t)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(project, link))

	assert.Equal(t, walked(t, project), walked(t, link))
}

func TestWalkReportsAMissingRoot(t *testing.T) {
	for _, root := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		err := Walk(root, func(_ string, _ fs.DirEntry, err error) error { return err })
		assert.ErrorIs(t, err, fs.ErrNotExist, "root %q", root)
	}
}

func TestReadDirNamesSymlinksApart(t *testing.T) {
	entries, links, err := ReadDir(linkedProject(t), "own")

	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "a.go", entries[0].Name())
	assert.Equal(t, []string{"linked.go"}, links)
}

func TestReadDirRefusesASymlinkOnTheWay(t *testing.T) {
	project := linkedProject(t)
	require.NoError(t, os.MkdirAll(filepath.Join(project, "..", "outside", "rules"), 0o755))

	for _, rel := range []string{"linkeddir", "linkeddir/rules"} {
		_, _, err := ReadDir(project, rel)
		assert.ErrorContains(t, err, "is a symlink", rel)
	}
}

func TestIsBuildOutputAsksTheBuildFileBesideIt(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Cargo.toml"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package.json"), nil, 0o644))

	for _, name := range []string{"target", "build", "dist"} {
		assert.True(t, IsBuildOutput(dir, name), name)
		assert.False(t, IsBuildOutput(filepath.Join(dir, "internal"), name), name)
	}
	assert.False(t, IsBuildOutput(dir, "internal"))
}
