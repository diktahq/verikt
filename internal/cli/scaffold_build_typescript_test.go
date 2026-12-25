package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/provider"
)

// typeScriptBuildSets cover both architectures, every framework and both ORMs
// with each database. A set without capabilities named gets all of them, read
// from the templates, so a new capability is built without being listed here.
var typeScriptBuildSets = []struct {
	name, arch, framework, orm string
	// without names the capabilities the choices above exclude.
	without []string
	// only names the capabilities of a small project.
	only []string
	// added is true when all but http-api come from verikt add.
	added bool
}{
	{name: "express-prisma-postgres", arch: "hexagonal", framework: "express", orm: "prisma", without: []string{"mysql"}},
	{name: "fastify-drizzle-postgres", arch: "hexagonal", framework: "fastify", orm: "drizzle", without: []string{"mysql"}},
	{name: "hono-drizzle-mysql", arch: "flat", framework: "hono", orm: "drizzle", without: []string{"postgres", "rate-limiting"}},
	{name: "fastify-prisma-mysql", arch: "flat", framework: "fastify", orm: "prisma", without: []string{"postgres"}},
	{name: "added", arch: "flat", framework: "express", orm: "prisma", without: []string{"mysql", "sqlite", "bootstrap"}, added: true},
	{name: "small", arch: "hexagonal", framework: "express", orm: "prisma", only: []string{"http-api", "makefile", "ci-github"}},
	{name: "small", arch: "flat", framework: "hono", orm: "prisma", only: []string{"bootstrap", "http-api", "health"}},
}

// TestScaffoldBuildsTypeScript uses generated TypeScript projects the way their
// README, Makefile and CI say to: install, typecheck, lint, test, build and
// start. Nothing did, and npm run lint failed in every project, npm run dev on
// Node 24 and later, and verikt add in every project.
func TestScaffoldBuildsTypeScript(t *testing.T) {
	if os.Getenv(buildScaffoldsEnv) != "1" {
		t.Skipf("set %s=1 to scaffold TypeScript projects and build them (needs npm downloads)", buildScaffoldsEnv)
	}
	for _, tool := range []string{"node", "npm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s=1 but no %s is on PATH: %v", buildScaffoldsEnv, tool, err)
		}
	}
	all := allCapabilities(t, "typescript")
	tmp := t.TempDir()
	chdir(t, tmp)

	for _, set := range typeScriptBuildSets {
		name := set.arch + "-" + set.name
		capabilities := set.only
		if capabilities == nil {
			capabilities = slices.DeleteFunc(slices.Clone(all), func(c string) bool { return slices.Contains(set.without, c) })
		}
		first, later := capabilities, []string(nil)
		if set.added {
			first = []string{"http-api"}
			later = slices.DeleteFunc(slices.Clone(capabilities), func(c string) bool { return c == "http-api" })
		}
		out, err := executeCommand(t, "new", name, "--language", "typescript", "--arch", set.arch,
			"--cap", strings.Join(first, ","), "--no-wizard", "--set", "skip_hooks=true",
			"--set", "HttpFramework="+set.framework, "--set", "OrmLibrary="+set.orm)
		require.NoError(t, err, out)
		dir := filepath.Join(tmp, name)
		if set.added {
			chdir(t, dir)
			out, err := executeCommand(t, append([]string{"add"}, later...)...)
			require.NoError(t, err, out)
			chdir(t, tmp)
		}
		if set.framework == "hono" && slices.Contains(capabilities, "request-id") {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "src", "request-id.test.ts"), []byte(honoRequestIdTest), 0o600))
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			useTypeScriptProject(t, dir, slices.Contains(capabilities, "bootstrap"))
		})
	}
}

// honoRequestIdTest fails when a handler runs outside the context the
// middleware sets up, where getRequestId returns undefined.
const honoRequestIdTest = `import { Hono } from 'hono'
import { expect, it } from 'vitest'
import { getRequestId } from './infrastructure/request-id/context.js'
import { requestIdMiddleware } from './infrastructure/request-id/middleware.js'

it('gives a handler the id of its request', async () => {
  const app = new Hono()
  app.use('*', requestIdMiddleware)
  app.get('/', (c) => c.text(String(getRequestId())))
  const res = await app.request('/', { headers: { 'x-request-id': 'abc' } })
  expect(await res.text()).toBe('abc')
})
`

func allCapabilities(t *testing.T, language string) []string {
	t.Helper()
	return templateNames(t, language, "templates/capabilities/*/capability.yaml")
}

func templateNames(t *testing.T, language, pattern string) []string {
	t.Helper()
	p, err := provider.Get(language)
	require.NoError(t, err)
	manifests, err := fs.Glob(p.GetTemplateFS(), pattern)
	require.NoError(t, err)
	require.NotEmpty(t, manifests)
	names := make([]string, 0, len(manifests))
	for _, manifest := range manifests {
		names = append(names, filepath.Base(filepath.Dir(manifest)))
	}
	return names
}

func useTypeScriptProject(t *testing.T, dir string, serves bool) {
	t.Helper()
	runNpm(t, dir, "install", "--no-audit", "--no-fund")
	for _, script := range []string{"typecheck", "build", "test"} {
		runNpm(t, dir, "run", script)
	}
	if _, err := os.Stat(filepath.Join(dir, "Makefile")); err == nil {
		out, err := commandIn(t, dir, "make", "lint").CombinedOutput()
		require.NoError(t, err, "make lint in %s\n%s", dir, out)
	}
	if hasScript(t, dir, "lint") {
		runNpm(t, dir, "run", "lint", "--", "--max-warnings", "0")
	}
	if serves {
		assertServes(t, dir, "dev")
		assertServes(t, dir, "start")
	}
}

func hasScript(t *testing.T, dir, name string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	require.NoError(t, err)
	var manifest struct{ Scripts map[string]string }
	require.NoError(t, json.Unmarshal(data, &manifest))
	return manifest.Scripts[name] != ""
}

func commandIn(t *testing.T, dir, name string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...) //nolint:gosec // G204: fixed commands in a project this test generated
	cmd.Dir = dir
	return cmd
}

func runNpm(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := commandIn(t, dir, "npm", args...).CombinedOutput()
	require.NoError(t, err, "npm %s in %s\n%s", strings.Join(args, " "), filepath.Base(dir), out)
}

// assertServes runs an npm script that starts the service and waits until its
// health endpoint answers.
func assertServes(t *testing.T, dir, script string) {
	t.Helper()
	port := freePort(t)
	ctx, stop := context.WithCancel(t.Context())
	cmd := exec.CommandContext(ctx, "npm", "run", script) //nolint:gosec // G204: a script of a project this test generated
	cmd.Dir = dir
	// npm passes a termination on to the script it runs; it cannot pass on a kill.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port), "DATABASE_URL=postgresql://u:p@127.0.0.1:1/x")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	require.NoError(t, cmd.Start())
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	healthy := waitUntilHealthy(ctx, fmt.Sprintf("http://127.0.0.1:%d/healthz", port), exited)

	stop()
	<-exited
	assert.True(t, healthy, "npm run %s in %s does not serve /healthz\n%s", script, filepath.Base(dir), out.String())
}

func waitUntilHealthy(ctx context.Context, url string, exited <-chan struct{}) bool {
	client := http.Client{Timeout: time.Second}
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		select {
		case <-exited:
			return false
		case <-time.After(200 * time.Millisecond):
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			return false
		}
		res, err := client.Do(req)
		if err != nil {
			continue
		}
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK {
			return true
		}
	}
	return false
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
}
