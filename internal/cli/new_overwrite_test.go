package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// verikt new used to write into an existing directory with O_TRUNC, replacing
// the user's files without a word.
func TestNew_RefusesNonEmptyDirectory(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	existing := filepath.Join(tmp, "existing")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	gomod := filepath.Join(existing, "go.mod")
	if err := os.WriteFile(gomod, []byte("module keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "new", "existing", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true")
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("want an error naming --force, got %v", err)
	}
	data, readErr := os.ReadFile(gomod)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != "module keep\n" {
		t.Errorf("existing go.mod was overwritten: %q", data)
	}
}

func TestNew_ForceWritesIntoNonEmptyDirectory(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	existing := filepath.Join(tmp, "existing")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existing, "notes.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "new", "existing", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true", "--force")
	if err != nil {
		t.Fatalf("new --force: %v", err)
	}
	if _, err := os.Stat(filepath.Join(existing, "verikt.yaml")); err != nil {
		t.Errorf("scaffold not written with --force: %v", err)
	}
}

func TestNew_AllowsEmptyExistingDirectory(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := executeCommand(t, "new", "empty", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new into an empty directory: %v", err)
	}
}

func TestNew_RejectsNameThatIsNotASingleDirectory(t *testing.T) {
	for _, name := range []string{".", "..", "../escape", `a\b`} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			chdir(t, tmp)

			_, err := executeCommand(t, "new", "--name", name, "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true")
			if err == nil || !strings.Contains(err.Error(), "invalid project name") {
				t.Fatalf("want an invalid project name error for %q, got %v", name, err)
			}
		})
	}
}

// A positional argument with a separator is still output dir + name.
func TestNew_PathArgumentSplitsIntoDirectoryAndName(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "services"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := executeCommand(t, "new", "services/api", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new services/api: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "services", "api", "verikt.yaml")); err != nil {
		t.Errorf("scaffold not at services/api: %v", err)
	}
}

// `git init foo && verikt new foo` is a normal way to start: a directory that
// holds only .git has no files verikt new could overwrite.
func TestNew_AllowsDirectoryHoldingOnlyGit(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := executeCommand(t, "new", "repo", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new into a directory holding only .git: %v", err)
	}
}
