package typescript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/provider"
)

func writeManifest(t *testing.T, content string) (dir string, read func() string) {
	t.Helper()
	dir = t.TempDir()
	path := filepath.Join(dir, "package.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return dir, func() string {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(data)
	}
}

func plan(t *testing.T, manifest string, opts map[string]string, capabilities ...string) provider.PackageChange {
	t.Helper()
	dir, read := writeManifest(t, manifest)
	change, err := (&TypeScriptProvider{}).PlanPackages(dir, capabilities, opts)
	require.NoError(t, err)
	assert.Equal(t, manifest, read(), "a plan writes nothing")
	return change
}

// package.json was read into a struct and written back, which dropped every
// field the struct did not name. Then it was written anew, which changed how fields
// that verikt has nothing to do with were laid out.
func TestAddingPackagesKeepsTheRestOfPackageJson(t *testing.T) {
	change := plan(t, "{\n\t\"name\": \"svc\",\n\t\"type\": \"module\",\n\t\"engines\": {\"node\": \">=22 <25\"},\n"+
		"\t\"dependencies\": {\"zod\": \"^3\", \"ioredis\": \"5.4.1\"},\n\t\"files\": [\"dist\", \"bin\"]\n}\n", nil,
		"redis", "uuid", "linting")

	assert.Equal(t, []string{"uuid", "@eslint/js", "eslint", "prettier", "typescript-eslint"}, change.Added)
	assert.Equal(t, `{
	"name": "svc",
	"type": "module",
	"engines": {"node": ">=22 <25"},
	"dependencies": {
		"ioredis": "5.4.1",
		"uuid": "^11.1.1",
		"zod": "^3"
	},
	"files": ["dist", "bin"],
	"devDependencies": {
		"@eslint/js": "^9",
		"eslint": "^9",
		"prettier": "^3",
		"typescript-eslint": "^8"
	},
	"scripts": {
		"format": "prettier --write \"src/**/*.ts\"",
		"lint": "eslint .",
		"lint:fix": "eslint . --fix"
	}
}
`, string(change.Content))
}

func TestAddingPackagesKeepsLineEndsAndTheByteOrderMark(t *testing.T) {
	change := plan(t, "\ufeff{\r\n  \"name\": \"svc\"\r\n}", nil, "redis")

	assert.Equal(t, "\ufeff{\r\n  \"name\": \"svc\",\r\n  \"dependencies\": {\r\n    \"ioredis\": \"^5\"\r\n  }\r\n}", string(change.Content))
}

func TestAPackageIsNotListedTwice(t *testing.T) {
	change := plan(t, `{"dependencies":{"pino":"^9","pino-pretty":"^11"},"optionalDependencies":{"envalid":"^8"}}`, nil, "platform")

	assert.Empty(t, change.Added)
	assert.Nil(t, change.Content)
}

// npm 12 runs the install script of a package only when package.json allows it, and
// neither of these works without.
func TestInstallScriptsThatTheCodeNeedsAreAllowed(t *testing.T) {
	assert.Contains(t, string(plan(t, `{}`, nil, "sqlite").Content), `"allowScripts": {
    "better-sqlite3": true
  }`)
	prisma := string(plan(t, `{"allowScripts":{"prisma":false}}`, map[string]string{"OrmLibrary": "prisma"}, "postgres").Content)
	assert.Contains(t, prisma, `"@prisma/engines": true`)
	assert.Contains(t, prisma, `"prisma": false`, "a refusal of the project stays")
	assert.NotContains(t, string(plan(t, `{}`, nil, "redis").Content), "allowScripts")
}

func TestThePlanSaysWhatDoesNotFitTheProject(t *testing.T) {
	fastify := map[string]string{"HttpFramework": "fastify"}
	for name, test := range map[string]struct {
		manifest   string
		opts       map[string]string
		capability string
		want       string
	}{
		"another major":         {`{"dependencies":{"fastify":"4.2.0"}}`, fastify, "cors", "package.json has fastify 4.2.0, and the new files are for ^5: check them"},
		"two frameworks":        {`{"dependencies":{"express":"^4","hono":"^4"}}`, nil, "cors", "package.json lists express and hono: the new files are for express"},
		"no framework":          {`{"dependencies":{"koa":"^2"}}`, nil, "cors", "package.json lists no HTTP framework that verikt knows: the new files are for express"},
		"needed in production":  {`{"devDependencies":{"ioredis":"^5"}}`, nil, "redis", "ioredis is among the devDependencies"},
		"another ORM version":   {`{"dependencies":{"@prisma/client":"^5"}}`, nil, "postgres", "package.json has @prisma/client ^5"},
		"nothing to say":        {`{"dependencies":{"fastify":"^5.1"}}`, fastify, "cors", ""},
		"files for any version": {`{"dependencies":{"fastify":"^4","express":"^4"}}`, fastify, "redis", ""},
		"a version from git":    {`{"dependencies":{"fastify":"github:fastify/fastify"}}`, fastify, "cors", ""},
	} {
		t.Run(name, func(t *testing.T) {
			change := plan(t, test.manifest, test.opts, test.capability)
			if test.want == "" {
				assert.Empty(t, change.Notes)
				return
			}
			require.Len(t, change.Notes, 1)
			assert.Contains(t, change.Notes[0], test.want)
		})
	}
}

func TestAPackageJsonThatCannotBeChangedIsRefused(t *testing.T) {
	for want, manifest := range map[string]string{
		"holds null": "null", "parse package.json": `{"name": }`, "dependencies: ": `{"dependencies": ["zod"]}`,
	} {
		dir, _ := writeManifest(t, manifest)
		_, err := (&TypeScriptProvider{}).PlanPackages(dir, []string{"redis"}, nil)
		assert.ErrorContains(t, err, want)
	}

	outside, _ := writeManifest(t, "{}")
	dir := t.TempDir()
	require.NoError(t, os.Symlink(filepath.Join(outside, "package.json"), filepath.Join(dir, "package.json")))
	_, err := (&TypeScriptProvider{}).PlanPackages(dir, []string{"redis"}, nil)
	assert.ErrorContains(t, err, "is no regular file")
}

func TestScaffoldedPackageJsonIsWhatTheTemplateSays(t *testing.T) {
	dir, err := scaffoldTSWith(t, "platform,linting", nil)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	require.NoError(t, err)
	var manifest map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &manifest))
	assert.Equal(t, `"module"`, string(manifest["type"]))
	assert.NotContains(t, string(data), `\u003e`)

}

// dependencies was null when no capability needed a package (#84).
func TestAProjectWithoutPackagesHasAnEmptyDependenciesObject(t *testing.T) {
	for _, architecture := range []string{"flat", "hexagonal"} {
		for _, capabilities := range []string{"", "makefile"} {
			dir := filepath.Join(t.TempDir(), "svc")
			_, err := (&TypeScriptProvider{}).Scaffold(t.Context(), provider.ScaffoldRequest{
				ProjectName: "svc", TemplateName: architecture, OutputDir: dir,
				Options: map[string]string{"capabilities": capabilities, "skip_hooks": "true", "NodeVersion": "24"},
			})
			require.NoError(t, err)
			data, err := os.ReadFile(filepath.Join(dir, "package.json"))
			require.NoError(t, err)
			var manifest map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(data, &manifest))
			assert.Equal(t, "{}", string(manifest["dependencies"]), "%s with %q", architecture, capabilities)
			assert.NotContains(t, string(data), "eslint", "a lint script without ESLint fails")
		}
	}
}

func TestProjectVariablesAreReadFromPackageJson(t *testing.T) {
	for name, test := range map[string]struct {
		manifest string
		want     map[string]string
	}{
		"fastify and drizzle": {
			`{"name":"@acme/svc","engines":{"node":">=24.0.0"},"dependencies":{"fastify":"^5","drizzle-orm":"^0.38"}}`,
			map[string]string{"PackageName": "@acme/svc", "NodeVersion": "24", "HttpFramework": "fastify", "OrmLibrary": "drizzle"},
		},
		"hono and prisma": {
			`{"name":"svc","dependencies":{"hono":"^4","@prisma/client":"^6"}}`,
			map[string]string{"PackageName": "svc", "HttpFramework": "hono", "OrmLibrary": "prisma"},
		},
		"a framework that only the tests list, a range, and two ORMs": {
			`{"name":"svc","engines":{"node":"^18.2 || >=20 <25"},"devDependencies":{"fastify":"^5","drizzle-orm":"1"},"dependencies":{"@prisma/client":"^6"}}`,
			map[string]string{"PackageName": "svc", "NodeVersion": "20", "HttpFramework": "fastify", "OrmLibrary": "prisma"},
		},
		"nothing chosen yet": {`{"name":"svc"}`, map[string]string{"PackageName": "svc"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := writeManifest(t, test.manifest)
			variables, err := (&TypeScriptProvider{}).ProjectVariables(dir)
			require.NoError(t, err)
			assert.Equal(t, test.want, variables)
		})
	}
}

// The production stage installs packages without a schema, so the client it
// gets is a stub that throws on first use unless the generated one is copied.
func TestDockerImageHoldsTheGeneratedPrismaClient(t *testing.T) {
	render := func(orm string) string {
		dir, err := scaffoldTSWith(t, "postgres,docker", map[string]string{"OrmLibrary": orm})
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(dir, "Dockerfile"))
		require.NoError(t, err)
		return string(data)
	}
	builder, production, found := strings.Cut(render("prisma"), "# Production stage")
	require.True(t, found)
	_, afterCopy, found := strings.Cut(builder, "COPY . .")
	require.True(t, found)
	assert.Contains(t, afterCopy, "RUN npx prisma generate")
	assert.Contains(t, production, "COPY --from=builder /app/node_modules/.prisma ./node_modules/.prisma")

	assert.NotContains(t, render("drizzle"), "prisma")
}
