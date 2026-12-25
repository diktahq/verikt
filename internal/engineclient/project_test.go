package engineclient

import (
	"testing"

	"github.com/diktahq/verikt/internal/project"
)

// opened returns the project in dir with the files that its language has.
func opened(t *testing.T, dir, language string) project.Project {
	t.Helper()
	p, err := project.Open(dir, language)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
