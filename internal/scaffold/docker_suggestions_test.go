package scaffold_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/scaffold"
	golangprovider "github.com/diktahq/verikt/providers/golang"
	tsprovider "github.com/diktahq/verikt/providers/typescript"
)

// appContainerCapabilities suggest docker to containerize the service itself,
// not to run a backing service: http-api and grpc publish the app's port, and
// ci-gitlab's pipeline runs `docker build`. They add no compose service, so
// they must instead get the Dockerfile that docker-compose.yml builds from.
var appContainerCapabilities = map[string]bool{"http-api": true, "grpc": true, "ci-gitlab": true}

type composeProvider struct {
	name string
	p    provider.LanguageProvider
}

func composeProviders() []composeProvider {
	return []composeProvider{
		{"golang", &golangprovider.GoProvider{}},
		{"typescript", &tsprovider.TypeScriptProvider{}},
	}
}

// renderProject scaffolds a hexagonal project with caps into a temp dir.
func renderProject(t *testing.T, p provider.LanguageProvider, caps string) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "svc")
	_, err := p.Scaffold(context.Background(), provider.ScaffoldRequest{
		ProjectName:  "svc",
		ModulePath:   "example.com/svc",
		TemplateName: "hexagonal",
		OutputDir:    out,
		Options:      map[string]string{"capabilities": caps, "skip_hooks": "true", "NodeVersion": "20"},
	})
	return out, err
}

type composeFile struct {
	Services map[string]struct {
		Build any `yaml:"build"`
	} `yaml:"services"`
}

func readCompose(t *testing.T, dir string) composeFile {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	if err != nil {
		t.Fatalf("read docker-compose.yml: %v", err)
	}
	var c composeFile
	if err := yaml.Unmarshal(data, &c); err != nil {
		t.Fatalf("parse docker-compose.yml: %v\n%s", err, data)
	}
	return c
}

// addedServices names the compose services present in with but not in base.
// Comparing against docker alone avoids matching service names to capability
// names (postgres runs as "postgresql", kafka-consumer as "kafka") and ignores
// the app service, which is always there.
func addedServices(base, with composeFile) []string {
	var added []string
	for name := range with.Services {
		if _, ok := base.Services[name]; !ok {
			added = append(added, name)
		}
	}
	slices.Sort(added)
	return added
}

func suggestsDocker(cm *scaffold.CapabilityManifest) bool {
	for _, s := range cm.Suggests {
		if s.Capability == "docker" {
			return true
		}
	}
	return false
}

func sortedNames(m map[string]*scaffold.CapabilityManifest) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// A capability that suggests docker promises a container for what it needs.
// Taking the suggestion must add a compose service, or the user gets none.
func TestDockerSuggestionAddsComposeService(t *testing.T) {
	for _, cp := range composeProviders() {
		t.Run(cp.name, func(t *testing.T) {
			manifests := loadCapabilityManifests(t, cp.p.GetTemplateFS())
			baseDir, err := renderProject(t, cp.p, "docker")
			if err != nil {
				t.Fatal(err)
			}
			base := readCompose(t, baseDir)
			for _, name := range sortedNames(manifests) {
				if !suggestsDocker(manifests[name]) || appContainerCapabilities[name] {
					continue
				}
				dir, err := renderProject(t, cp.p, "docker,"+name)
				if err != nil {
					t.Errorf("%s: scaffold docker,%s: %v", cp.name, name, err)
					continue
				}
				if len(addedServices(base, readCompose(t, dir))) == 0 {
					t.Errorf("%s/%s suggests docker, but docker-compose.yml gains no service for it", cp.name, name)
				}
			}
		})
	}
}

// The reverse: a capability whose service docker-compose.yml runs should
// suggest docker, or nothing points the user at the container it already has.
func TestComposeServiceCapabilitiesSuggestDocker(t *testing.T) {
	for _, cp := range composeProviders() {
		t.Run(cp.name, func(t *testing.T) {
			manifests := loadCapabilityManifests(t, cp.p.GetTemplateFS())
			baseDir, err := renderProject(t, cp.p, "docker")
			if err != nil {
				t.Fatal(err)
			}
			base := readCompose(t, baseDir)
			for _, name := range sortedNames(manifests) {
				if name == "docker" || suggestsDocker(manifests[name]) {
					continue
				}
				dir, err := renderProject(t, cp.p, "docker,"+name)
				if err != nil {
					// Some capabilities cannot render alone (a missing language
					// feature, say); they add no service we can observe.
					t.Logf("%s: skip %s: %v", cp.name, name, err)
					continue
				}
				if added := addedServices(base, readCompose(t, dir)); len(added) > 0 {
					t.Errorf("%s/%s adds compose services %v but does not suggest docker", cp.name, name, added)
				}
			}
		})
	}
}

// http-api, grpc and ci-gitlab suggest docker for the app's own image, so the
// Dockerfile that docker-compose.yml builds from must exist.
func TestAppContainerSuggestionsGetTheDockerfileComposeBuilds(t *testing.T) {
	for _, cp := range composeProviders() {
		t.Run(cp.name, func(t *testing.T) {
			manifests := loadCapabilityManifests(t, cp.p.GetTemplateFS())
			for _, name := range sortedNames(manifests) {
				if !appContainerCapabilities[name] || !suggestsDocker(manifests[name]) {
					continue
				}
				dir, err := renderProject(t, cp.p, "docker,"+name)
				if err != nil {
					t.Errorf("scaffold docker,%s: %v", name, err)
					continue
				}
				app, ok := readCompose(t, dir).Services["svc"]
				if !ok {
					t.Fatalf("%s: no app service in docker-compose.yml", name)
				}
				dockerfile := buildDockerfile(app.Build)
				if _, err := os.Stat(filepath.Join(dir, dockerfile)); err != nil {
					t.Errorf("%s/%s: docker-compose.yml builds from %s, which was not generated", cp.name, name, dockerfile)
				}
			}
		})
	}
}

// Every app-container capability a provider ships suggests docker. The test
// above only checks those that do, so it cannot notice one that stops.
func TestAppContainerCapabilitiesSuggestDocker(t *testing.T) {
	for _, cp := range composeProviders() {
		manifests := loadCapabilityManifests(t, cp.p.GetTemplateFS())
		shipped := 0
		for name := range appContainerCapabilities {
			cm, ok := manifests[name]
			if !ok {
				continue
			}
			shipped++
			if !suggestsDocker(cm) {
				t.Errorf("%s/%s runs as the app's own container but does not suggest docker", cp.name, name)
			}
		}
		if shipped == 0 {
			t.Errorf("%s ships none of the app-container capabilities", cp.name)
		}
	}
}

// buildDockerfile resolves a compose `build:` value to the Dockerfile path:
// either a context string, or a mapping with context and dockerfile.
func buildDockerfile(build any) string {
	switch b := build.(type) {
	case string:
		return filepath.Join(b, "Dockerfile")
	case map[string]any:
		ctx, _ := b["context"].(string)
		name, _ := b["dockerfile"].(string)
		if name == "" {
			name = "Dockerfile"
		}
		return filepath.Join(ctx, name)
	default:
		return "Dockerfile"
	}
}
