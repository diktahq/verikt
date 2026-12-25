package typescript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// package.json was read into a struct and written back, which dropped every
// field the struct did not name.
func TestAddingPackagesKeepsTheRestOfPackageJson(t *testing.T) {
	dir, read := writeManifest(t, "{\n\t\"name\": \"svc\",\n\t\"type\": \"module\",\n\t\"engines\": {\"node\": \">=22 <25\"},\n"+
		"\t\"dependencies\": {\"zod\": \"^3\", \"ioredis\": \"5.4.1\"},\n\t\"overrides\": {\"a\": {\"b\": \"1\"}}\n}\n")

	added, err := (&TypeScriptProvider{}).AddPackages(dir, []string{"redis", "uuid", "linting"}, nil, false)

	require.NoError(t, err)
	assert.Equal(t, []string{"uuid", "@eslint/js", "@types/uuid", "eslint", "prettier", "typescript-eslint"}, added)
	assert.Equal(t, `{
	"name": "svc",
	"type": "module",
	"engines": {
		"node": ">=22 <25"
	},
	"dependencies": {
		"ioredis": "5.4.1",
		"uuid": "^10",
		"zod": "^3"
	},
	"overrides": {
		"a": {
			"b": "1"
		}
	},
	"devDependencies": {
		"@eslint/js": "^9",
		"@types/uuid": "^10",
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
`, read())
}

func TestDryRunNamesThePackagesAndWritesNothing(t *testing.T) {
	const before = `{"name":"svc"}`
	dir, read := writeManifest(t, before)

	added, err := (&TypeScriptProvider{}).AddPackages(dir, []string{"redis"}, nil, true)

	require.NoError(t, err)
	assert.Equal(t, []string{"ioredis"}, added)
	assert.Equal(t, before, read())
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

	bare, err := scaffoldTSWith(t, "makefile", nil)
	require.NoError(t, err)
	data, err = os.ReadFile(filepath.Join(bare, "package.json"))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"dependencies": {}`)
	assert.NotContains(t, string(data), "eslint", "a lint script without ESLint fails")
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
