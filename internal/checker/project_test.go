package checker

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/project"
)

// opened returns the project in dir without what cfg excludes, as CheckWithEngine
// hands it to the checks. cfg is for Go unless it says otherwise.
func opened(t *testing.T, cfg *config.VeriktConfig, dir string) project.Project {
	t.Helper()
	if cfg.Language == "" {
		cfg.Language = project.Go
	}
	p, err := project.Open(dir, cfg.Language)
	require.NoError(t, err)
	return p.Without(func(rel string) bool { return isExcluded(rel, cfg.Check.Exclude) })
}
