package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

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
	{name: "small", arch: "flat", framework: "hono", orm: "prisma", only: []string{"bootstrap", "http-api", "health", "docker", "observability"}},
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
		if test := typeScriptTests[set.framework]; test != "" && set.only == nil {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "src", "generated.test.ts"), []byte(test), 0o600))
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			useTypeScriptProject(t, dir, slices.Contains(capabilities, "bootstrap"))
		})
	}
}

// typeScriptTests use the code of a framework in a way that a build does not.
//
// Hono: a handler ran outside the context the middleware sets up, where getRequestId
// returns undefined. Express: a body that is no JSON was answered with a 500, a failure
// inside the service with its message, and in development every site was allowed to use
// the API with the cookies of whoever visits it.
var typeScriptTests = map[string]string{
	"express": `import express from 'express'
import type { AddressInfo } from 'node:net'
import { afterAll, beforeAll, expect, it } from 'vitest'
import { corsMiddleware } from './infrastructure/http/cors.js'
import { errorMiddleware, HttpError } from './transport/http/middleware/error.js'

const app = express()
app.use(corsMiddleware)
app.use(express.json({ limit: 10 }))
app.post('/', (req, res) => void res.json(req.body))
app.get('/missing', () => { throw new HttpError(404, 'no such order') })
app.get('/broken', () => { throw new Error('connect ECONNREFUSED db.internal:5432') })
app.use(errorMiddleware)

let server: ReturnType<typeof app.listen>
let url = ''
beforeAll(async () => {
  await new Promise<void>((resolve) => { server = app.listen(0, '127.0.0.1', resolve) })
  url = 'http://127.0.0.1:' + (server.address() as AddressInfo).port
})
afterAll(() => { server.close() })

async function answer(path: string, init?: RequestInit): Promise<[number, unknown]> {
  const res = await fetch(url + path, init)
  return [res.status, await res.json()]
}
const post = (body: string) => ({ method: 'POST', body, headers: { 'content-type': 'application/json' } })

it('answers a fault of the caller with its own status', async () => {
  expect((await answer('/', post('{')))[0]).toBe(400)
  expect((await answer('/', post('{"a": "too long for it"}')))[0]).toBe(413)
  expect(await answer('/missing')).toEqual([404, { error: 'no such order' }])
})

it('keeps the message of its own failures to itself', async () => {
  expect(await answer('/broken')).toEqual([500, { error: 'Internal server error' }])
})

it('allows no other site that is not listed, in development too', async () => {
  process.env.NODE_ENV = 'development'
  const res = await fetch(url + '/missing', { headers: { origin: 'https://other.example' } })
  expect(res.headers.get('access-control-allow-origin')).toBeNull()
})
`,
	"hono": `import { Hono } from 'hono'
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
`,
}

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
	if !serves {
		return
	}
	for _, script := range []string{"dev", "start"} {
		assertServes(t, commandIn(t, dir, "npm", "run", script), os.Interrupt)
	}
	if _, err := os.Stat(filepath.Join(dir, "Dockerfile")); err == nil {
		assertRunsAsImage(t, dir)
	}
}

// importAll loads every module but the two that start something.
const importAll = `import { readdirSync } from 'node:fs'
for (const file of readdirSync('dist', { recursive: true }).filter((f) => f.endsWith('.js'))) {
  if (file !== 'index.js' && !file.endsWith('tracing.js')) await import('./dist/' + file)
}
process.exit(0)
`

// assertRunsAsImage installs, loads and starts the service the way the Dockerfile and
// docker-compose.yml say to, without Docker. The logger asked for a package that only
// a development install has, and what was traced were Node's own modules.
func assertRunsAsImage(t *testing.T, dir string) {
	t.Helper()
	image := t.TempDir()
	for _, file := range []string{"package.json", "package-lock.json"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(image, file), data, 0o600))
	}
	runNpm(t, image, "ci", "--omit=dev", "--no-audit", "--no-fund")
	for _, folder := range []string{"dist", "node_modules/.prisma"} {
		if _, err := os.Stat(filepath.Join(dir, folder)); err == nil {
			require.NoError(t, os.RemoveAll(filepath.Join(image, folder)))
			require.NoError(t, os.CopyFS(filepath.Join(image, folder), os.DirFS(filepath.Join(dir, folder))))
		}
	}
	assertNoKnownAttacks(t, image)

	// auth-jwt refuses to start without a secret.
	settings := append(os.Environ(), "NODE_ENV=production", "JWT_SECRET=of-this-test")
	settings = append(settings, composeEnvironment(t, dir)...)
	require.NoError(t, os.WriteFile(filepath.Join(image, "import-all.mjs"), []byte(importAll), 0o600))
	load := commandIn(t, image, "node", "import-all.mjs")
	load.Env = settings
	out, err := load.CombinedOutput()
	require.NoError(t, err, "a module of %s does not load in production\n%s", filepath.Base(dir), out)

	var traces strings.Builder
	var mu sync.Mutex
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		traces.WriteString(r.URL.Path + " " + string(body) + "\n")
	}))
	defer collector.Close()
	command := imageCommand(t, dir)
	start := commandIn(t, image, command[0], command[1:]...)
	start.Env = append(settings, "OTEL_EXPORTER_OTLP_ENDPOINT="+collector.URL)
	assertServes(t, start, syscall.SIGTERM)

	want := "@opentelemetry/instrumentation-http"
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil && strings.Contains(string(data), `"express":`) {
		want = "@opentelemetry/instrumentation-express"
	}
	mu.Lock()
	defer mu.Unlock()
	assert.Contains(t, traces.String(), "/v1/traces ")
	assert.Contains(t, traces.String(), want, "%s does not trace its framework", filepath.Base(dir))
}

// acceptedAdvisories are the packages with a known problem that a project installs all the
// same. The Prisma command uses them to read the project's own prisma.config.ts, which
// no caller of the service can change. Prisma 8 is without them, needs Node 22 and
// generates a client that the templates are not written for.
var acceptedAdvisories = []string{"@prisma/config", "deepmerge-ts", "effect", "prisma"}

// assertNoKnownAttacks fails on a package for which npm knows a high or critical problem.
func assertNoKnownAttacks(t *testing.T, dir string) {
	t.Helper()
	// The exit code is 1 when there is any problem, a moderate one too.
	out, _ := commandIn(t, dir, "npm", "audit", "--omit=dev", "--json").Output()
	var report struct {
		Metadata        struct{ Dependencies struct{ Total int } }
		Vulnerabilities map[string]struct{ Severity, Range string }
	}
	require.NoError(t, json.Unmarshal(out, &report), "%s", out)
	require.Positive(t, report.Metadata.Dependencies.Total, "npm audit looked at nothing: %s", out)
	for name, problem := range report.Vulnerabilities {
		if problem.Severity == "high" || problem.Severity == "critical" {
			assert.Contains(t, acceptedAdvisories, name, "%s problem in %s %s", problem.Severity, name, problem.Range)
		}
	}
}

func composeEnvironment(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "docker-compose.yml"))
	require.NoError(t, err)
	var compose struct {
		Services map[string]struct {
			Environment map[string]string
		}
	}
	require.NoError(t, yaml.Unmarshal(data, &compose))
	environment := compose.Services[filepath.Base(dir)].Environment
	settings := make([]string, 0, len(environment))
	for name, value := range environment {
		settings = append(settings, name+"="+value)
	}
	require.NotEmpty(t, settings)
	return settings
}

func imageCommand(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	require.NoError(t, err)
	_, last, found := strings.Cut(string(data), "\nCMD ")
	require.True(t, found)
	var command []string
	require.NoError(t, json.Unmarshal([]byte(last), &command))
	return command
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

// assertServes starts the service, waits until its health endpoint answers, and stops it
// with a signal that it has to obey.
func assertServes(t *testing.T, cmd *exec.Cmd, stopWith os.Signal) {
	t.Helper()
	name := strings.Join(cmd.Args, " ") + " in " + filepath.Base(cmd.Dir)
	port := freePort(t)
	if cmd.Env == nil {
		cmd.Env = append(os.Environ(), "DATABASE_URL=postgresql://u:p@127.0.0.1:1/x")
	}
	cmd.Env = append(cmd.Env, fmt.Sprintf("PORT=%d", port))
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 10 * time.Second
	require.NoError(t, cmd.Start())
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	healthy := waitUntilHealthy(t.Context(), fmt.Sprintf("http://127.0.0.1:%d/healthz", port), exited)

	// npm passes a termination on to the script it runs; it cannot pass on a kill.
	_ = cmd.Process.Signal(stopWith)
	stopped := true
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		stopped = false
		_ = cmd.Process.Kill()
		<-exited
	}
	assert.True(t, healthy, "%s does not serve /healthz\n%s", name, out.String())
	assert.True(t, stopped, "%s does not stop when it is told to\n%s", name, out.String())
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
