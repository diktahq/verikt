package guide

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/diktahq/verikt/internal/config"
)

// overlayFS serves overlay's files over base's, and fails to list failDir.
type overlayFS struct {
	base    fs.FS
	overlay fstest.MapFS
	failDir string
}

func (o overlayFS) Open(name string) (fs.File, error) {
	if _, ok := o.overlay[name]; ok {
		return o.overlay.Open(name)
	}
	return o.base.Open(name)
}

func (o overlayFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == o.failDir {
		return nil, errors.New("input/output error")
	}
	return fs.ReadDir(o.base, name)
}

func generateWithTemplates(t *testing.T, fsys fs.FS, caps ...string) string {
	t.Helper()
	cfg := config.DefaultVeriktConfig("go", "hexagonal")
	cfg.Capabilities = caps
	opts := OptionsFromConfig(t.TempDir(), cfg, "claude")
	opts.TemplateFS = fsys
	var notices strings.Builder
	opts.Notices = &notices
	if err := Generate(opts); err != nil {
		t.Fatal(err)
	}
	return notices.String()
}

// A manifest that does not parse leaves the guide without its directories;
// the user is told why, once, rather than finding the guide thinner.
func TestGuideReportsAnArchitectureManifestThatDoesNotParse(t *testing.T) {
	fsys := overlayFS{base: goTemplates(), overlay: fstest.MapFS{
		"templates/architectures/hexagonal/manifest.yaml": {Data: []byte("components: {broken\n")},
	}}
	notices := generateWithTemplates(t, fsys, "http-api")
	if strings.Count(notices, "hexagonal") != 1 {
		t.Fatalf("notices = %q, want one naming the hexagonal manifest", notices)
	}
}

// A capability's files that cannot be listed are reported, not taken to mean
// it writes nothing.
func TestGuideReportsCapabilityFilesThatCannotBeListed(t *testing.T) {
	fsys := overlayFS{base: goTemplates(), failDir: "templates/capabilities/http-api/files"}
	notices := generateWithTemplates(t, fsys, "http-api")
	if !strings.Contains(notices, "http-api") || !strings.Contains(notices, "input/output error") {
		t.Fatalf("notices = %q, want the http-api listing error", notices)
	}
}

// A capability with no files/ directory writes nothing, and that is not a
// problem worth a notice.
func TestGuideSaysNothingOfACapabilityWithNoFiles(t *testing.T) {
	fsys := overlayFS{base: goTemplates(), overlay: fstest.MapFS{
		"templates/capabilities/nofiles/capability.yaml": {Data: []byte("name: nofiles\n")},
	}}
	if notices := generateWithTemplates(t, fsys, "nofiles"); notices != "" {
		t.Fatalf("notices = %q, want none", notices)
	}
}
