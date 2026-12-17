package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func projectWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// verikt add never rewrites a file that exists, so files written before
// docker was installed keep the version without docker. The user is told
// which ones, rather than finding out when make docker-build is missing. The
// Makefile may come from the makefile capability or, in hexagonal, from the
// architecture, so the project's own files decide.
func TestAddingDockerNamesTheFilesWrittenWithoutIt(t *testing.T) {
	dir := projectWith(t, map[string]string{
		"Makefile":       "build:\n\tgo build ./...\n",
		".gitlab-ci.yml": "stages: [test]\n",
	})
	notes := strings.Join(filesWrittenWithout(dir, "go", []string{"docker"}), "\n")
	for _, want := range []string{"Makefile", ".gitlab-ci.yml"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes do not name %s:\n%s", want, notes)
		}
	}
}

func TestAddingDockerSaysNothingOfFilesThatAlreadyBuildTheImage(t *testing.T) {
	dir := projectWith(t, map[string]string{
		"Makefile":       "docker-build:\n\tdocker build -t svc .\n",
		".gitlab-ci.yml": "docker:\n  script:\n    - docker build -t $CI_REGISTRY_IMAGE .\n",
	})
	if notes := filesWrittenWithout(dir, "go", []string{"docker"}); len(notes) != 0 {
		t.Errorf("notes = %v, want none", notes)
	}
}

func TestAddingDockerToAProjectWithoutThoseFilesSaysNothing(t *testing.T) {
	if notes := filesWrittenWithout(t.TempDir(), "go", []string{"docker"}); len(notes) != 0 {
		t.Errorf("notes = %v, want none", notes)
	}
}

// The TypeScript Makefile has no docker target whether or not docker is
// installed, so there is nothing it was written without.
func TestAddingDockerSaysNothingOfATypeScriptMakefile(t *testing.T) {
	dir := projectWith(t, map[string]string{"Makefile": "build:\n\tnpm run build\n"})
	if notes := filesWrittenWithout(dir, "typescript", []string{"docker"}); len(notes) != 0 {
		t.Errorf("notes = %v, want none", notes)
	}
}
