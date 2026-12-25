package typescript

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/treewalk"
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
	// postgres and mysql conflict, so each is rendered in its own project.
	published := 0
	for _, caps := range []string{"http-api,docker,postgres,redis,mongodb", "docker,mysql"} {
		data, err := os.ReadFile(filepath.Join(scaffoldTS(t, "hexagonal", caps), "docker-compose.yml"))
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
		for name, s := range compose.Services {
			for _, p := range s.Ports {
				published++
				if !strings.HasPrefix(p, "127.0.0.1:") {
					t.Errorf("service %s publishes %q on every interface; bind it to 127.0.0.1", name, p)
				}
			}
		}
	}
	if published < 5 {
		t.Fatalf("expected the app, postgres, mysql, redis and mongodb ports; found %d", published)
	}
}

// INV-003: every compose image is pinned to at least major.minor.
func TestComposeImagesArePinnedToMajorMinor(t *testing.T) {
	projects := []string{"http-api,docker,postgres,redis,mongodb", "docker,mysql"}
	images := make([][]string, 0, 4*len(projects))
	for _, caps := range projects {
		data, err := os.ReadFile(filepath.Join(scaffoldTS(t, "hexagonal", caps), "docker-compose.yml"))
		if err != nil {
			t.Fatal(err)
		}
		images = append(images, regexp.MustCompile(`(?m)^\s+image:\s*(\S+)$`).FindAllStringSubmatch(string(data), -1)...)
	}
	if len(images) < 4 {
		t.Fatalf("expected four backing-service images; found %v", images)
	}
	for _, m := range images {
		if _, tag, _ := strings.Cut(m[1], ":"); !regexp.MustCompile(`^v?\d+\.\d+`).MatchString(tag) {
			t.Errorf("image %s is not pinned to major.minor", m[1])
		}
	}
}

// tsBackingCaps installs every capability with a compose backing service.
// postgres and mysql both read DATABASE_URL, so they are covered separately.
const tsBackingCaps = "http-api,docker,postgres,redis,mongodb,kafka-consumer"

// The app starts only once each backing service answers its healthcheck, so
// a first request does not race a database that is still initialising.
func TestComposeAppWaitsForHealthyBackingServices(t *testing.T) {
	for _, caps := range []string{tsBackingCaps, "http-api,docker,mysql"} {
		t.Run(caps, func(t *testing.T) {
			services := composeServices(t, scaffoldTS(t, "hexagonal", caps))
			app := services["svc"]
			backing := 0
			for name, s := range services {
				if name == "svc" {
					continue
				}
				backing++
				if len(s.Healthcheck.Test) == 0 {
					t.Errorf("service %s has no healthcheck", name)
				}
				if app.DependsOn[name].Condition != "service_healthy" {
					t.Errorf("app does not wait for %s to be healthy", name)
				}
			}
			if backing == 0 {
				t.Fatal("no backing services rendered")
			}
		})
	}
}

// kafka-consumer connects to a broker, so docker must run one.
func TestComposeRunsABrokerForTheKafkaConsumer(t *testing.T) {
	services := composeServices(t, scaffoldTS(t, "hexagonal", "http-api,docker,kafka-consumer"))
	kafka, ok := services["kafka"]
	if !ok {
		t.Fatal("kafka-consumer is installed but compose runs no kafka service")
	}
	if !strings.HasPrefix(kafka.Image, "apache/kafka:") {
		t.Errorf("kafka image = %s, want the official apache/kafka", kafka.Image)
	}
	brokers := services["svc"].Environment["KAFKA_BROKERS"]
	advertised := fmt.Sprint(kafka.Environment["KAFKA_ADVERTISED_LISTENERS"])
	if brokers == "" || !strings.Contains(advertised, "//"+fmt.Sprint(brokers)) {
		t.Errorf("app uses KAFKA_BROKERS=%v but kafka advertises %s", brokers, advertised)
	}
}

// Inside the app container localhost is the container, so each connection
// setting the generated code reads names a compose service.
func TestComposeAppReachesEachBackingService(t *testing.T) {
	for caps, want := range map[string]map[string]string{
		tsBackingCaps: {
			"DATABASE_URL": "@postgres:5432/", "REDIS_URL": "redis://redis:6379",
			"MONGODB_URI": "mongodb://mongodb:27017", "KAFKA_BROKERS": "kafka:",
		},
		"http-api,docker,mysql": {"DATABASE_URL": "@mysql:3306/"},
	} {
		t.Run(caps, func(t *testing.T) {
			svc := scaffoldTS(t, "hexagonal", caps)
			read := tsEnvKeys(t, svc)
			env := composeServices(t, svc)["svc"].Environment
			for key, host := range want {
				if !read[key] {
					t.Fatalf("test expects the generated code to read %s; it does not", key)
				}
				if !strings.Contains(fmt.Sprint(env[key]), host) {
					t.Errorf("app %s = %v, want it to reach %s", key, env[key], host)
				}
			}
		})
	}
}

type composeService struct {
	Image       string         `yaml:"image"`
	Environment map[string]any `yaml:"environment"`
	Healthcheck struct {
		Test []string `yaml:"test"`
	} `yaml:"healthcheck"`
	DependsOn map[string]struct {
		Condition string `yaml:"condition"`
	} `yaml:"depends_on"`
}

func composeServices(t *testing.T, svc string) map[string]composeService {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(svc, "docker-compose.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var compose struct {
		Services map[string]composeService `yaml:"services"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatalf("parse docker-compose.yml: %v", err)
	}
	return compose.Services
}

// See the Go provider's TestComposeDatabaseHealthchecksProbeOverTCP: a
// healthcheck over the Unix socket passes while the init server runs.
func TestComposeDatabaseHealthchecksProbeOverTCP(t *testing.T) {
	for caps, service := range map[string]string{"http-api,docker,mysql": "mysql", "http-api,docker,postgres": "postgres"} {
		services := composeServices(t, scaffoldTS(t, "hexagonal", caps))
		test := strings.Join(services[service].Healthcheck.Test, " ")
		if !strings.Contains(test, "127.0.0.1") {
			t.Errorf("%s healthcheck %q probes the socket, not TCP", service, test)
		}
	}
}

// envReadRE matches process.env.X in TypeScript and env("X") in a Prisma schema.
var envReadRE = regexp.MustCompile(`process\.env\.([A-Z0-9_]+)|env\("([A-Z0-9_]+)"\)`)

// tsEnvKeys returns the environment variables the generated project reads:
// its TypeScript, drizzle.config.ts at the root included, and its Prisma schema.
func tsEnvKeys(t *testing.T, svc string) map[string]bool {
	t.Helper()
	keys := map[string]bool{}
	err := treewalk.Walk(svc, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if d.IsDir() || (!strings.HasSuffix(p, ".ts") && !strings.HasSuffix(p, ".prisma")) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range envReadRE.FindAllStringSubmatch(string(data), -1) {
			keys[m[1]+m[2]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

// A tag can be moved to other code after the fact; a commit SHA cannot
// (INV-003), so every action the generated workflow runs is pinned to one.
func TestGitHubWorkflowPinsEveryActionToACommit(t *testing.T) {
	svc := scaffoldTS(t, "hexagonal", "http-api,ci-github")
	data, err := os.ReadFile(filepath.Join(svc, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	uses := regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(\S+)`).FindAllStringSubmatch(string(data), -1)
	if len(uses) == 0 {
		t.Fatal("workflow uses no actions")
	}
	pinned := regexp.MustCompile(`^[\w.-]+/[\w.-]+@[0-9a-f]{40}$`)
	for _, m := range uses {
		if !pinned.MatchString(m[1]) {
			t.Errorf("action %s is not pinned to a commit SHA", m[1])
		}
	}
}
