package checker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/config"
)

// The project root is the folder the user named, whatever it is called and
// however it is reached. Both of these found no source at all, so every
// component was reported as missing and no package as an orphan.
func TestTheNamedRootIsWalkedWhateverItIs(t *testing.T) {
	base := t.TempDir()
	hidden := filepath.Join(base, ".hidden")
	require.NoError(t, os.MkdirAll(filepath.Join(hidden, "internal", "domain"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(hidden, "internal", "domain", "x.go"),
		[]byte("package domain\n"), 0o644))
	link := filepath.Join(base, "link")
	require.NoError(t, os.Symlink(hidden, link))

	for _, root := range []string{hidden, link} {
		assert.Equal(t, []string{"internal/domain"}, opened(t, &config.VeriktConfig{Language: "go"}, root).SourceDirs(), root)
	}
}
