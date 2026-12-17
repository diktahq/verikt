package cli

import (
	"strings"
	"testing"
)

// verikt add never rewrites a file that exists, so files written before
// docker was installed keep the version without docker. The user is told
// which ones, rather than finding out when make docker-build is missing.
func TestAddingDockerNamesTheFilesWrittenWithoutIt(t *testing.T) {
	notes := strings.Join(filesWrittenWithout([]string{"http-api", "makefile", "ci-gitlab"}, []string{"docker"}), "\n")
	for _, want := range []string{"Makefile", ".gitlab-ci.yml"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes do not name %s:\n%s", want, notes)
		}
	}
}

func TestAddingDockerToAProjectWithoutThoseFilesSaysNothing(t *testing.T) {
	if notes := filesWrittenWithout([]string{"http-api"}, []string{"docker"}); len(notes) != 0 {
		t.Errorf("notes = %v, want none", notes)
	}
}
