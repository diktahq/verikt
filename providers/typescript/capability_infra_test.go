package typescript

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/diktahq/verikt/internal/provider"
)

// scaffoldTS renders a TypeScript project into a temp dir. NodeVersion is set
// so the result does not depend on which node the test machine has installed.
func scaffoldTS(t *testing.T, arch, caps string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "svc")
	_, err := (&TypeScriptProvider{}).Scaffold(context.Background(), provider.ScaffoldRequest{
		ProjectName:  "svc",
		TemplateName: arch,
		OutputDir:    out,
		Options:      map[string]string{"capabilities": caps, "skip_hooks": "true", "NodeVersion": "20"},
	})
	if err != nil {
		t.Fatalf("scaffold %s (caps %q): %v", arch, caps, err)
	}
	return out
}

// INV-003 / SEC-F14: the dev compose file runs databases with fixed passwords or
// no auth at all. Published on every interface they are reachable from the
// whole network the laptop is on, so every published port binds loopback.
func TestRenderedComposePublishesPortsOnLoopbackOnly(t *testing.T) {
	svc := scaffoldTS(t, "hexagonal", "http-api,docker,postgres,mysql,redis,mongodb")
	data, err := os.ReadFile(filepath.Join(svc, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]struct {
			Ports []string `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatalf("parse docker-compose.yml: %v", err)
	}

	published := 0
	for name, s := range compose.Services {
		for _, p := range s.Ports {
			published++
			if !strings.HasPrefix(p, "127.0.0.1:") {
				t.Errorf("service %s publishes %q on every interface; bind it to 127.0.0.1", name, p)
			}
		}
	}
	if published < 5 {
		t.Fatalf("expected the app, postgres, mysql, redis and mongodb ports; found %d", published)
	}
}
