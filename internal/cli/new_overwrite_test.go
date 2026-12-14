package cli

import (
	"fmt"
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
	// go.mod is a file the scaffold writes, so --force must replace it.
	if err := os.WriteFile(filepath.Join(existing, "go.mod"), []byte("module sentinel\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "new", "existing", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true", "--force")
	if err != nil {
		t.Fatalf("new --force: %v", err)
	}
	gomod, err := os.ReadFile(filepath.Join(existing, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gomod), "module example.com/existing") {
		t.Errorf("--force did not replace the scaffold's go.mod; got %q", gomod)
	}
	notes, err := os.ReadFile(filepath.Join(existing, "notes.txt"))
	if err != nil || string(notes) != "mine\n" {
		t.Errorf("--force touched a file the scaffold does not write: %q, %v", notes, err)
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
	// The empty directories git init leaves; git needs them to see a repository.
	gitDirs := []string{"repo/.git/objects/pack", "repo/.git/refs/heads"}
	for _, d := range gitDirs {
		if err := os.MkdirAll(filepath.Join(tmp, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := executeCommand(t, "new", "repo", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new into a directory holding only .git: %v", err)
	}
	for _, d := range gitDirs {
		if _, err := os.Stat(filepath.Join(tmp, d)); err != nil {
			t.Errorf("verikt new removed %s, which breaks the repository: %v", d, err)
		}
	}
}

// Shell completion appends a slash; "existing/" names the directory existing,
// not a project called existing inside it.
func TestNew_TrailingSlashNamesTheDirectoryItself(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	if err := os.MkdirAll(filepath.Join(tmp, "existing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "existing", "go.mod"), []byte("module mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "new", "existing/", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true")
	if err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("expected the non-empty refusal for existing/, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(tmp, "existing", "existing")); !os.IsNotExist(statErr) {
		t.Errorf("scaffolded into existing/existing (stat err: %v)", statErr)
	}
}

// The printed equivalent command must reproduce the run; without --force it
// would now fail on the directory the run just wrote into.
func TestEquivalentCommand_KeepsForce(t *testing.T) {
	opts := &newCommandOptions{Name: "svc", Architecture: "flat", Force: true}
	if got := equivalentCommand(opts); !strings.HasSuffix(got, " --force") {
		t.Errorf("equivalent command %q does not keep --force", got)
	}
	opts.Force = false
	if got := equivalentCommand(opts); strings.Contains(got, "--force") {
		t.Errorf("equivalent command %q has --force though the run did not use it", got)
	}
}

// The wizard asks for the name first; a name verikt new will refuse must be
// refused there, not after every other step has been answered.
func TestWizardNameCheck_RefusesWhatVeriktNewWouldRefuse(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "existing"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "existing", "go.mod"), []byte("module mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := wizardNameCheck(&newCommandOptions{OutputDir: tmp})

	for _, bad := range []string{"", "..", "a/b", "existing"} {
		if err := check(bad); err == nil {
			t.Errorf("wizard accepted %q", bad)
		}
	}
	if err := check("fresh"); err != nil {
		t.Errorf("wizard refused a new name: %v", err)
	}
	if err := wizardNameCheck(&newCommandOptions{OutputDir: tmp, Force: true})("existing"); err != nil {
		t.Errorf("wizard refused an existing directory under --force: %v", err)
	}
}

// With --output-dir, a positional services/api still names the directory
// services/api, now under the output directory. The services/ part was dropped,
// so the project landed in <output-dir>/api.
func TestNew_OutputDirKeepsTheDirectoryPartOfAPathArgument(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	ws := filepath.Join(tmp, "ws")

	if _, err := executeCommand(t, "new", "services/api", "--output-dir", ws, "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new services/api --output-dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "services", "api", "verikt.yaml")); err != nil {
		t.Errorf("project not at <output-dir>/services/api: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, "api")); !os.IsNotExist(err) {
		t.Errorf("project landed at <output-dir>/api (stat err: %v)", err)
	}
}

// An absolute path argument names its directory outright.
func TestNew_AbsolutePathArgumentIsUsedAsIs(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, t.TempDir())
	target := filepath.Join(tmp, "services", "api")

	if _, err := executeCommand(t, "new", target, "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new %s: %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(target, "verikt.yaml")); err != nil {
		t.Errorf("project not at the absolute path given: %v", err)
	}
}

// --output-dir names where the project goes. A path argument that leaves it,
// absolute or through "..", contradicts it; refuse instead of picking one.
func TestNew_OutputDirRefusesAPathArgumentThatLeavesIt(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	ws := filepath.Join(tmp, "ws")

	for _, arg := range []string{filepath.Join(tmp, "elsewhere", "api"), "../api", "a/../../api", "..", "../"} {
		// --name set, so ".." is not caught as an invalid name first.
		_, err := executeCommand(t, "new", arg, "--name", "api", "--output-dir", ws, "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true")
		if err == nil || !strings.Contains(err.Error(), "--output-dir") {
			t.Errorf("new %s --output-dir ws: want a refusal naming --output-dir, got %v", arg, err)
		}
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("a refused run wrote files: %v", entries)
	}
}

// Without --output-dir a relative path that climbs is the user's to give.
func TestNew_ParentPathArgumentWithoutOutputDirStillWorks(t *testing.T) {
	tmp := t.TempDir()
	work := filepath.Join(tmp, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	chdir(t, work)

	if _, err := executeCommand(t, "new", "../api", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new ../api: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "api", "verikt.yaml")); err != nil {
		t.Errorf("project not at ../api: %v", err)
	}
}

// A blank --output-dir means the current directory, as it does without a path
// argument; joining under it made a directory named "  ".
func TestNew_BlankOutputDirMeansCurrentDirectory(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	if _, err := executeCommand(t, "new", "services/api", "--output-dir", "  ", "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true"); err != nil {
		t.Fatalf("new services/api --output-dir '  ': %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "services", "api", "verikt.yaml")); err != nil {
		t.Errorf("project not at services/api: %v", err)
	}
}

// The refusal names both values quoted, and does not claim the path is outside
// when it is an absolute path inside --output-dir.
func TestNew_OutputDirRefusalWording(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	ws := filepath.Join(tmp, "ws")

	_, err := executeCommand(t, "new", filepath.Join(ws, "api"), "--output-dir", ws, "--arch", "flat", "--no-wizard", "--set", "skip_hooks=true")
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if strings.Contains(err.Error(), "outside") || !strings.Contains(err.Error(), fmt.Sprintf("%q", ws)) {
		t.Errorf("unclear refusal: %v", err)
	}
}
