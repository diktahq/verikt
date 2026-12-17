package typescript

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
)

// discoveredTemplates returns the directory names under templates/<kind> that
// carry the given manifest, the same discovery `verikt new` and `verikt add`
// use. Dot-directories are skipped, as the Go provider's parity test does.
func discoveredTemplates(t *testing.T, kind, manifest string) []string {
	t.Helper()
	dir := path.Join("templates", kind)
	entries, err := fs.ReadDir(templatesFS, dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := fs.Stat(templatesFS, path.Join(dir, e.Name(), manifest)); err != nil {
			continue
		}
		names = append(names, e.Name())
	}
	if len(names) == 0 {
		t.Fatalf("no %s found under %s", kind, dir)
	}
	slices.Sort(names)
	return names
}

// missingFrom returns the elements of a that are not in b.
func missingFrom(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// TestCapabilityMetaCoversTemplates ensures every TypeScript capability and
// architecture template has display metadata in capabilityMeta (a missing
// entry silently drops it from docs/PROJECT_ANATOMY.md), and that capabilityMeta
// names nothing that cannot be scaffolded. The "grpc" entry was such a ghost:
// it had metadata and no template.
func TestCapabilityMetaCoversTemplates(t *testing.T) {
	want := append(
		discoveredTemplates(t, "capabilities", "capability.yaml"),
		discoveredTemplates(t, "architectures", "manifest.yaml")...,
	)
	slices.Sort(want)

	got := make([]string, 0, len(capabilityMeta))
	for k := range capabilityMeta {
		got = append(got, k)
	}
	slices.Sort(got)

	if m := missingFrom(want, got); len(m) > 0 {
		t.Errorf("templates with no capabilityMeta entry: %s", strings.Join(m, ", "))
	}
	if m := missingFrom(got, want); len(m) > 0 {
		t.Errorf("capabilityMeta entries with no template (remove them): %s", strings.Join(m, ", "))
	}
}
