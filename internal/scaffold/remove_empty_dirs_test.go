package scaffold

import (
	"os"
	"path/filepath"
	"testing"
)

// removeEmptyDirs must never reach through a symlink (INV-002): an empty
// directory outside the scaffold, linked into it, stays where it is.
func TestRemoveEmptyDirs_LeavesSymlinkedDirectoryTargetAlone(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(filepath.Join(outside, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	// Sorts after "link": skipping the link must not skip its siblings.
	if err := os.MkdirAll(filepath.Join(root, "z_empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	removeEmptyDirs(root, nil)

	if _, err := os.Stat(filepath.Join(outside, "empty")); err != nil {
		t.Errorf("empty directory behind a symlink was removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "link")); err != nil {
		t.Errorf("the symlink itself was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "z_empty")); !os.IsNotExist(err) {
		t.Errorf("empty sibling after the symlink was not removed (stat err: %v)", err)
	}
}

func TestRemoveEmptyDirs_RemovesNestedEmptyDirectories(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(root, "keep")
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "f.go"), []byte("package keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	removeEmptyDirs(root, nil)

	if _, err := os.Stat(filepath.Join(root, "a")); !os.IsNotExist(err) {
		t.Errorf("empty directory tree a/b was not removed (stat err: %v)", err)
	}
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("directory holding a file was removed: %v", err)
	}
}

// git init leaves .git/objects/pack, .git/refs/heads and others empty, and git
// stops recognising the repository without them.
func TestRemoveEmptyDirs_LeavesGitDirectoryAlone(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{".git/objects/pack", ".git/refs/heads"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	removeEmptyDirs(root, nil)

	for _, d := range []string{".git/objects/pack", ".git/refs/heads"} {
		if _, err := os.Stat(filepath.Join(root, d)); err != nil {
			t.Errorf("%s was removed: %v", d, err)
		}
	}
}

// Cleanup is for directories the render left empty. An empty directory the
// user already had (scaffolding with --force) is theirs.
func TestRemoveEmptyDirs_KeepsDirectoriesThatExistedBeforeTheRender(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := existingDirs(root)
	if err := os.MkdirAll(filepath.Join(root, "rendered", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	removeEmptyDirs(root, before)

	if _, err := os.Stat(filepath.Join(root, "mine")); err != nil {
		t.Errorf("pre-existing empty directory was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "rendered")); !os.IsNotExist(err) {
		t.Errorf("directory the render left empty was not removed (stat err: %v)", err)
	}
}
