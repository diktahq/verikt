package golang

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// SEC-F14: the dev compose file runs databases and mail with fixed passwords or
// no auth at all. Published on every interface, they are reachable from the
// whole network the laptop is on, so every published port binds loopback.
func TestRenderedComposePublishesPortsOnLoopbackOnly(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,grpc,docker,mysql,postgres,redis,kafka-consumer,mailpit,mongodb")
	var compose struct {
		Services map[string]struct {
			Ports []string `yaml:"ports"`
		} `yaml:"services"`
	}
	readYAML(t, filepath.Join(svc, "docker-compose.yml"), &compose)

	published := 0
	for name, s := range compose.Services {
		for _, p := range s.Ports {
			published++
			if !strings.HasPrefix(p, "127.0.0.1:") {
				t.Errorf("service %s publishes %q on every interface; bind it to 127.0.0.1", name, p)
			}
		}
	}
	if published < 9 {
		t.Fatalf("expected 2 app, mysql, postgres, redis, kafka, 2 mailpit and mongodb ports; found %d", published)
	}
}

// docker-compose.yml builds the app from a Dockerfile. docker ships that
// Dockerfile on every architecture, and it builds the package holding main.
func TestComposeBuildsTheAppFromAGeneratedDockerfile(t *testing.T) {
	for _, arch := range []string{"hexagonal", "layered", "clean", "flat"} {
		t.Run(arch, func(t *testing.T) {
			svc := scaffoldArch(t, arch, "http-api,docker")
			dockerfile, err := os.ReadFile(filepath.Join(svc, "Dockerfile"))
			if err != nil {
				t.Fatalf("docker-compose.yml builds from Dockerfile, which was not generated: %v", err)
			}
			m := goBuildTargetRE.FindSubmatch(dockerfile)
			if m == nil {
				t.Fatalf("Dockerfile has no `go build ... -o /bin/svc <pkg>` line:\n%s", dockerfile)
			}
			if _, err := os.Stat(filepath.Join(svc, string(m[1]), "main.go")); err != nil {
				t.Errorf("Dockerfile builds %s, which holds no main.go", m[1])
			}
		})
	}
}

var goBuildTargetRE = regexp.MustCompile(`-o /bin/svc (\S+)`)

// Every COPY source in the Dockerfile exists, or is a glob that may match
// nothing: `docker build` fails on a missing file. config/config.yaml.example
// exists only with platform, and go.sum only once the module has a dependency,
// which a project with docker alone does not.
func TestDockerfileCopiesOnlyFilesTheProjectHas(t *testing.T) {
	for _, caps := range []string{"http-api,docker", "docker"} {
		t.Run(caps, func(t *testing.T) {
			svc := scaffoldArch(t, "layered", caps)
			dockerfile, err := os.ReadFile(filepath.Join(svc, "Dockerfile"))
			if err != nil {
				t.Fatal(err)
			}
			sources := copySources(dockerfile)
			if len(sources) == 0 {
				t.Fatalf("Dockerfile copies nothing from the project:\n%s", dockerfile)
			}
			for _, src := range sources {
				if strings.ContainsAny(src, "*?") {
					continue
				}
				if _, err := os.Stat(filepath.Join(svc, src)); err != nil {
					t.Errorf("Dockerfile copies %s, which the project does not have", src)
				}
			}
		})
	}
}

// copySources returns the project paths a Dockerfile's COPY lines read:
// every argument but the destination, skipping copies from a build stage.
func copySources(dockerfile []byte) []string {
	var sources []string
	for _, m := range copyLineRE.FindAllSubmatch(dockerfile, -1) {
		args := strings.Fields(string(m[1]))
		if len(args) < 2 || strings.HasPrefix(args[0], "--from=") {
			continue
		}
		for _, a := range args[:len(args)-1] {
			if a != "." {
				sources = append(sources, a)
			}
		}
	}
	return sources
}

var copyLineRE = regexp.MustCompile(`(?m)^COPY (.+)$`)

// The image's HEALTHCHECK probes a route the service serves. With health, the
// router drops its basic /health/live and health serves /healthz instead, so
// probing /health/live would mark every container unhealthy.
func TestDockerHealthcheckProbesARouteTheServiceServes(t *testing.T) {
	for _, caps := range []string{"http-api,docker", "http-api,health,docker"} {
		t.Run(caps, func(t *testing.T) {
			svc := scaffoldArch(t, "hexagonal", caps)
			dockerfile, err := os.ReadFile(filepath.Join(svc, "Dockerfile"))
			if err != nil {
				t.Fatal(err)
			}
			m := healthcheckPathRE.FindSubmatch(dockerfile)
			if m == nil {
				t.Fatalf("Dockerfile has no HTTP HEALTHCHECK:\n%s", dockerfile)
			}
			route := regexp.QuoteMeta(`"` + string(m[1]) + `"`)
			if !anyGoFileMatches(t, svc, regexp.MustCompile(`\.(Get|HandleFunc|Handle)\(`+route)) {
				t.Errorf("HEALTHCHECK probes %s, which no handler registers", m[1])
			}
		})
	}
}

// health's endpoints are served whether or not bootstrap wires main, and
// registered once: chi panics on a second registration of the same route.
func TestHealthRoutesAreRegisteredOnceWithOrWithoutBootstrap(t *testing.T) {
	for _, caps := range []string{"http-api,health", "http-api,health,bootstrap"} {
		t.Run(caps, func(t *testing.T) {
			svc := scaffoldArch(t, "hexagonal", caps)
			for _, route := range []string{"/healthz", "/readyz"} {
				re := regexp.MustCompile(`\.Get\("` + regexp.QuoteMeta(route) + `"`)
				if n := goFileMatchCount(t, svc, re); n != 1 {
					t.Errorf("%s is registered %d times, want 1", route, n)
				}
			}
		})
	}
}

// goFileMatchCount counts matches of re across the .go files under dir.
func goFileMatchCount(t *testing.T, dir string, re *regexp.Regexp) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, readErr := os.ReadFile(p)
		n += len(re.FindAll(data, -1))
		return readErr
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

var healthcheckPathRE = regexp.MustCompile(`http://localhost:8080(/\S*)`)

// anyGoFileMatches reports whether a .go file under dir matches re.
func anyGoFileMatches(t *testing.T, dir string, re *regexp.Regexp) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		found = re.Match(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// COPY . . sends the build context to the daemon. A filled-in .env and the
// git history must stay out of it, and out of the builder stage's layers.
func TestDockerBuildContextExcludesSecretsAndHistory(t *testing.T) {
	svc := scaffoldArch(t, "layered", "http-api,docker")
	ignore, err := os.ReadFile(filepath.Join(svc, ".dockerignore"))
	if err != nil {
		t.Fatalf("Dockerfile copies the whole project and there is no .dockerignore: %v", err)
	}
	lines := strings.Split(string(ignore), "\n")
	for _, want := range []string{".env", ".git"} {
		if !slices.Contains(lines, want) {
			t.Errorf(".dockerignore does not exclude %s:\n%s", want, ignore)
		}
	}
}

// The GitLab pipeline's docker job builds the Dockerfile that only the docker
// capability writes; without docker, the job would fail on every push to main.
func TestGitLabPipelineBuildsAnImageOnlyWithDocker(t *testing.T) {
	without := readFile(t, filepath.Join(scaffoldArch(t, "hexagonal", "http-api,ci-gitlab"), ".gitlab-ci.yml"))
	if strings.Contains(without, "docker build") {
		t.Errorf(".gitlab-ci.yml builds an image without a Dockerfile:\n%s", without)
	}
	with := readFile(t, filepath.Join(scaffoldArch(t, "hexagonal", "http-api,docker,ci-gitlab"), ".gitlab-ci.yml"))
	if !strings.Contains(with, "docker build") {
		t.Errorf(".gitlab-ci.yml has no docker job with docker selected:\n%s", with)
	}
}

// The makefile capability's docker-build target needs the docker capability's
// Dockerfile.
func TestMakefileCapabilityOffersDockerBuildOnlyWithDocker(t *testing.T) {
	without := readFile(t, filepath.Join(scaffoldArch(t, "layered", "http-api,makefile"), "Makefile"))
	if strings.Contains(without, "docker build") {
		t.Errorf("Makefile runs docker build without a Dockerfile:\n%s", without)
	}
	with := readFile(t, filepath.Join(scaffoldArch(t, "layered", "http-api,makefile,docker"), "Makefile"))
	if !strings.Contains(with, "docker build") {
		t.Errorf("Makefile has no docker-build target with docker selected:\n%s", with)
	}
}

// The app container waits for each backing service it was scaffolded with.
func TestComposeAppWaitsForEachBackingService(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,docker,mysql,postgres,redis,kafka-consumer,mailpit,mongodb")
	var compose struct {
		Services map[string]struct {
			DependsOn map[string]any `yaml:"depends_on"`
		} `yaml:"services"`
	}
	readYAML(t, filepath.Join(svc, "docker-compose.yml"), &compose)
	app, ok := compose.Services["svc"]
	if !ok {
		t.Fatalf("no app service: %v", compose.Services)
	}
	for name := range compose.Services {
		if name == "svc" {
			continue
		}
		if _, ok := app.DependsOn[name]; !ok {
			t.Errorf("app service does not depend on %s", name)
		}
	}
	if len(compose.Services) < 7 {
		t.Fatalf("expected the app and six backing services; found %d", len(compose.Services))
	}
}

// The Dockerfile and docker-compose.yml come from the docker capability, so a
// hexagonal project without it must not offer make targets that need them.
func TestHexagonalWithoutDockerOffersNoDockerTargets(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api")
	makefile, err := os.ReadFile(filepath.Join(svc, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(makefile), "docker build") || strings.Contains(string(makefile), "docker-compose") {
		t.Errorf("Makefile runs docker without a Dockerfile or docker-compose.yml:\n%s", makefile)
	}
}

// With docker selected, the same targets are there and use what docker wrote.
func TestHexagonalWithDockerOffersDockerTargets(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,docker")
	makefile, err := os.ReadFile(filepath.Join(svc, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(makefile), "docker build") {
		t.Errorf("Makefile has no docker-build target with docker selected:\n%s", makefile)
	}
}

// With no backing service selected, docker-compose.yml must not carry keys
// with no value: `ports:` with nothing under it parses as null.
func TestComposeWithoutBackingServicesHasNoEmptyKeys(t *testing.T) {
	svc := scaffoldArch(t, "flat", "docker")
	var compose map[string]any
	readYAML(t, filepath.Join(svc, "docker-compose.yml"), &compose)
	if v, ok := compose["volumes"]; ok && v == nil {
		t.Error("top-level volumes: has no entries")
	}
	services, _ := compose["services"].(map[string]any)
	app, _ := services["svc"].(map[string]any)
	if app == nil {
		t.Fatalf("no app service in docker-compose.yml: %v", compose)
	}
	for _, key := range []string{"ports", "depends_on"} {
		if v, ok := app[key]; ok && v == nil {
			t.Errorf("app service %s: has no entries", key)
		}
	}
}

// SEC-F14 / INV-003: every image the GitLab pipeline pulls, services included,
// carries a version tag. `docker:dind` without one floats to whatever is newest.
func TestRenderedGitLabCIPinsEveryImage(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,docker,ci-gitlab")
	var pipeline map[string]any
	readYAML(t, filepath.Join(svc, ".gitlab-ci.yml"), &pipeline)

	images := gitlabImages(pipeline)
	if len(images) < 3 {
		t.Fatalf("expected the default, docker job and dind service images; found %v", images)
	}
	for _, img := range images {
		// A tag must name a version: "dind" and "latest" are tags that float.
		_, tag, _ := strings.Cut(img, ":")
		if !versionTagRE.MatchString(tag) {
			t.Errorf("image %q is not pinned to a version tag", img)
		}
	}
}

var versionTagRE = regexp.MustCompile(`^v?[0-9]`)

// gitlabImages collects the top-level image and each job's image and services.
func gitlabImages(pipeline map[string]any) []string {
	var images []string
	if img, ok := pipeline["image"].(string); ok {
		images = append(images, img)
	}
	for _, v := range pipeline {
		job, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if img, ok := job["image"].(string); ok {
			images = append(images, img)
		}
		services, _ := job["services"].([]any)
		for _, s := range services {
			if img, ok := s.(string); ok {
				images = append(images, img)
			}
		}
	}
	return images
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

// SEC-F16: a line break in a header value ends the header and lets the caller
// add others (Bcc, a second body). net/smtp already refuses one in the envelope
// from and to; the subject reaches the message unchecked. All three are refused
// before any connection is made.
func TestRenderedMailpitProviderRefusesHeaderInjection(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "mailpit")
	renderedPackageTest(t, svc, []string{"adapter/mailpit/provider.go"}, stdlibOnlyGoMod, mailpitBehaviourTest)
}

const mailpitBehaviourTest = `import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
)

func TestSendRefusesLineBreaksInHeaders(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var dialled atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			dialled.Add(1)
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	cases := []struct{ name, from, to, subject string }{
		{"subject", "a@localhost", "b@localhost", "hi\r\nBcc: evil@example.com"},
		{"subject LF", "a@localhost", "b@localhost", "hi\nBcc: evil@example.com"},
		{"to", "a@localhost", "b@localhost\r\nBcc: evil@example.com", "hi"},
		{"from", "a@localhost\r\nBcc: evil@example.com", "b@localhost", "hi"},
	}
	for _, tc := range cases {
		p := NewProvider(ProviderConfig{Host: "127.0.0.1", Port: port, From: tc.from}, logger)
		if err := p.Send(context.Background(), tc.to, tc.subject, "<p>x</p>"); err == nil {
			t.Errorf("%s: Send accepted a header value with a line break", tc.name)
		}
	}
	if n := dialled.Load(); n != 0 {
		t.Fatalf("Send connected to the SMTP server %d times with an invalid header", n)
	}
}
`

// .env files hold the real credentials a developer copies from .env.example;
// every architecture keeps them out of git, not only hexagonal, and keeps the
// template itself tracked.
func TestEveryArchitectureGitIgnoresDotEnvFiles(t *testing.T) {
	for _, arch := range []string{"hexagonal", "layered", "clean", "flat"} {
		t.Run(arch, func(t *testing.T) {
			svc := scaffoldArch(t, arch, "http-api,docker")
			for _, name := range []string{".env", ".env.local", ".env.production"} {
				if !gitIgnores(t, svc, name) {
					t.Errorf("%s is not git-ignored", name)
				}
			}
			if gitIgnores(t, svc, ".env.example") {
				t.Error(".env.example is git-ignored; it must stay tracked")
			}
		})
	}
}

// gitIgnores reports whether git, reading dir's .gitignore, ignores name.
func gitIgnores(t *testing.T, dir, name string) bool {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "-C", dir, "-c", "core.excludesFile=", "check-ignore", "--no-index", "-q", name)
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return false
	default:
		t.Fatalf("git check-ignore %s: %v", name, err)
		return false
	}
}

// INV-003: every compose image is pinned to at least major.minor, so a
// `docker compose pull` cannot silently move a developer to a new release,
// and none comes from bitnami/, whose free images left Docker Hub in 2025.
func TestComposeImagesArePinnedAndPullable(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,docker,mysql,postgres,redis,kafka-consumer,mailpit,mongodb")
	var compose struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	readYAML(t, filepath.Join(svc, "docker-compose.yml"), &compose)
	images := 0
	for name, s := range compose.Services {
		if s.Image == "" {
			continue
		}
		images++
		if strings.HasPrefix(s.Image, "bitnami/") {
			t.Errorf("service %s uses %s; bitnami images are no longer published", name, s.Image)
		}
		if _, tag, _ := strings.Cut(s.Image, ":"); !minorTagRE.MatchString(tag) {
			t.Errorf("service %s image %s is not pinned to major.minor", name, s.Image)
		}
	}
	if images < 6 {
		t.Fatalf("expected six backing-service images; found %d", images)
	}
}

var minorTagRE = regexp.MustCompile(`^v?\d+\.\d+`)

// The runtime image's Alpine release still gets security fixes: 3.19 reached
// end of life in November 2025. 3.22 is the oldest branch supported in
// December 2026 (until May 2027).
func TestDockerfileRuntimeAlpineIsSupported(t *testing.T) {
	dockerfile := readFile(t, filepath.Join(scaffoldArch(t, "layered", "http-api,docker"), "Dockerfile"))
	m := regexp.MustCompile(`(?m)^FROM alpine:3\.(\d+)$`).FindStringSubmatch(dockerfile)
	if m == nil {
		t.Fatalf("no pinned alpine:3.N runtime stage:\n%s", dockerfile)
	}
	if minor, _ := strconv.Atoi(m[1]); minor < 22 {
		t.Errorf("runtime image alpine:3.%s is past end of life", m[1])
	}
}

// Kafka runs as one broker, so every internal topic must ask for one replica:
// once any KAFKA_* variable is set the image drops its single-node defaults,
// and a topic left at three replicas cannot be created. Each healthcheck
// starts a JVM, so the probe needs a start period before failures count.
func TestComposeKafkaFitsASingleBroker(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,docker,kafka-consumer")
	var compose struct {
		Services map[string]yaml.Node `yaml:"services"`
	}
	readYAML(t, filepath.Join(svc, "docker-compose.yml"), &compose)
	node, ok := compose.Services["kafka"]
	if !ok {
		t.Fatal("no kafka service")
	}
	var kafka struct {
		Environment map[string]any `yaml:"environment"`
		Healthcheck struct {
			StartPeriod string `yaml:"start_period"`
		} `yaml:"healthcheck"`
	}
	if err := node.Decode(&kafka); err != nil {
		t.Fatalf("decode kafka service: %v", err)
	}
	for _, key := range []string{
		"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR",
		"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR",
		"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR",
		"KAFKA_SHARE_COORDINATOR_STATE_TOPIC_REPLICATION_FACTOR",
		"KAFKA_SHARE_COORDINATOR_STATE_TOPIC_MIN_ISR",
	} {
		if got := fmt.Sprint(kafka.Environment[key]); got != "1" {
			t.Errorf("%s = %s, want 1 on a single broker", key, got)
		}
	}
	if kafka.Healthcheck.StartPeriod == "" {
		t.Error("kafka healthcheck has no start_period; a slow JVM start marks the broker unhealthy")
	}
}
