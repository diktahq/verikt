package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// config.go reads each setting by its own name (HTTP_PORT, POSTGRES_URL), not
// under one prefix, and only bootstrap's main loads the config at all.
func TestReadmeDescribesTheConfigurationTheServiceReads(t *testing.T) {
	for caps, want := range map[string]struct{ has, hasNot string }{
		"platform,bootstrap,http-api": {has: "config/config.yaml.example", hasNot: "`APP_` prefix"},
		"http-api":                    {has: "reads no configuration", hasNot: "config.yaml.example"},
	} {
		data, err := os.ReadFile(filepath.Join(scaffoldArch(t, "hexagonal", caps), "README.md"))
		if err != nil {
			t.Fatal(err)
		}
		readme := string(data)
		if !strings.Contains(readme, want.has) {
			t.Errorf("%s: README does not say %q", caps, want.has)
		}
		if strings.Contains(readme, want.hasNot) {
			t.Errorf("%s: README says %q", caps, want.hasNot)
		}
	}
}
