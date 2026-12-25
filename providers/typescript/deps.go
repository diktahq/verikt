package typescript

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
)

// packageNeeds is what a capability adds to package.json. A script stands with
// the packages it runs: in the architecture's template, npm run lint existed
// in projects without ESLint.
type packageNeeds struct {
	deps    map[string]string
	devDeps map[string]string
	scripts map[string]string
}

// capabilityDeps maps capabilities to the npm packages they require.
// Key format: "capability" or "capability:variant" for framework-specific deps.
var capabilityDeps = map[string]packageNeeds{
	"platform": {
		deps:    map[string]string{"pino": "^9", "envalid": "^8"},
		devDeps: map[string]string{"pino-pretty": "^11"},
	},
	"http-api:express": {
		deps:    map[string]string{"express": "^4"},
		devDeps: map[string]string{"@types/express": "^4"},
	},
	"http-api:fastify": {
		deps:    map[string]string{"fastify": "^5", "@fastify/sensible": "^6"},
		devDeps: map[string]string{},
	},
	"http-api:hono": {
		deps:    map[string]string{"hono": "^4", "@hono/node-server": "^1"},
		devDeps: map[string]string{},
	},
	"request-id": {
		deps:    map[string]string{},
		devDeps: map[string]string{},
	},
	"linting": {
		deps: map[string]string{},
		devDeps: map[string]string{
			"@eslint/js":        "^9",
			"eslint":            "^9",
			"prettier":          "^3",
			"typescript-eslint": "^8",
		},
		scripts: map[string]string{
			"lint":     "eslint .",
			"lint:fix": "eslint . --fix",
			"format":   `prettier --write "src/**/*.ts"`,
		},
	},
	"testing": {
		deps:    map[string]string{},
		devDeps: map[string]string{"@vitest/coverage-v8": "^2"},
	},
	"postgres:prisma": {
		deps:    map[string]string{"@prisma/client": "^6"},
		devDeps: map[string]string{"prisma": "^6"},
	},
	"postgres:drizzle": {
		deps:    map[string]string{"drizzle-orm": "^0.38", "postgres": "^3"},
		devDeps: map[string]string{"drizzle-kit": "^0.30"},
	},
	"mysql:prisma": {
		deps:    map[string]string{"@prisma/client": "^6"},
		devDeps: map[string]string{"prisma": "^6"},
	},
	"mysql:drizzle": {
		deps:    map[string]string{"drizzle-orm": "^0.38", "mysql2": "^3"},
		devDeps: map[string]string{"drizzle-kit": "^0.30"},
	},
	"mongodb": {
		deps:    map[string]string{"mongoose": "^8"},
		devDeps: map[string]string{},
	},
	"redis": {
		deps:    map[string]string{"ioredis": "^5"},
		devDeps: map[string]string{},
	},
	"sqlite": {
		deps:    map[string]string{"better-sqlite3": "^12"},
		devDeps: map[string]string{"@types/better-sqlite3": "^7"},
	},
	"auth-jwt": {
		deps:    map[string]string{"jose": "^5"},
		devDeps: map[string]string{},
	},
	"circuit-breaker": {
		deps:    map[string]string{"opossum": "^8"},
		devDeps: map[string]string{"@types/opossum": "^8"},
	},
	"retry": {
		deps:    map[string]string{"p-retry": "^6"},
		devDeps: map[string]string{},
	},
	"event-bus": {
		deps:    map[string]string{"eventemitter3": "^5"},
		devDeps: map[string]string{},
	},
	"worker": {
		deps:    map[string]string{"bullmq": "^5"},
		devDeps: map[string]string{},
	},
	"scheduler": {
		deps:    map[string]string{"node-cron": "^3"},
		devDeps: map[string]string{"@types/node-cron": "^3"},
	},
	"observability": {
		deps: map[string]string{
			"@opentelemetry/sdk-node":                   "^0.57",
			"@opentelemetry/auto-instrumentations-node": "^0.57",
			"@opentelemetry/exporter-trace-otlp-http":   "^0.57",
			"@opentelemetry/resources":                  "^1",
			"@opentelemetry/semantic-conventions":       "^1",
		},
		devDeps: map[string]string{},
	},
	"cors:express": {
		deps:    map[string]string{"cors": "^2"},
		devDeps: map[string]string{"@types/cors": "^2"},
	},
	"cors:fastify": {
		deps:    map[string]string{"@fastify/cors": "^10"},
		devDeps: map[string]string{},
	},
	"rate-limiting:express": {
		deps:    map[string]string{"express-rate-limit": "^7"},
		devDeps: map[string]string{},
	},
	"rate-limiting:fastify": {
		deps:    map[string]string{"@fastify/rate-limit": "^10"},
		devDeps: map[string]string{},
	},
	"kafka-consumer": {
		deps:    map[string]string{"kafkajs": "^2"},
		devDeps: map[string]string{},
	},
	"uuid": {
		deps:    map[string]string{"uuid": "^10"},
		devDeps: map[string]string{"@types/uuid": "^10"},
	},
	"email-gateway": {
		deps:    map[string]string{"nodemailer": "^6"},
		devDeps: map[string]string{"@types/nodemailer": "^6"},
	},
	"pre-commit": {
		deps:    map[string]string{},
		devDeps: map[string]string{"husky": "^9", "lint-staged": "^15"},
	},
}

var majorVersion = regexp.MustCompile(`\d+`)

// ProjectVariables reads the name, the Node version, the HTTP framework and the
// ORM of an existing project from its package.json. What it does not state is
// left to the defaults of the capabilities.
func (p *TypeScriptProvider) ProjectVariables(projectDir string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(projectDir, "package.json"))
	if err != nil {
		return nil, fmt.Errorf("read package.json: %w", err)
	}
	var stated struct {
		Name         string            `json:"name"`
		Engines      map[string]string `json:"engines"`
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &stated); err != nil {
		return nil, fmt.Errorf("parse package.json: %w", err)
	}
	variables := map[string]string{"PackageName": cmp.Or(stated.Name, filepath.Base(projectDir))}
	if version := majorVersion.FindString(stated.Engines["node"]); version != "" {
		variables["NodeVersion"] = version
	}
	for _, choice := range []struct{ name, variable, value string }{
		{"express", "HttpFramework", "express"},
		{"fastify", "HttpFramework", "fastify"},
		{"hono", "HttpFramework", "hono"},
		{"@prisma/client", "OrmLibrary", "prisma"},
		{"drizzle-orm", "OrmLibrary", "drizzle"},
	} {
		if _, used := stated.Dependencies[choice.name]; used {
			variables[choice.variable] = choice.value
		}
	}
	return variables, nil
}

// AddPackages adds to the project's package.json the packages and scripts its
// capabilities need, and returns the names of the packages it did not have yet.
// This avoids JSON templating complexity.
func (p *TypeScriptProvider) AddPackages(projectDir string, capabilities []string, opts map[string]string, dryRun bool) ([]string, error) {
	path := filepath.Join(projectDir, "package.json")
	manifest, indent, err := readPackageJson(path)
	if err != nil {
		return nil, err
	}
	needs := packagesFor(capabilities, opts)
	var added []string
	for _, group := range []struct {
		field   string
		entries map[string]string
	}{{"dependencies", needs.deps}, {"devDependencies", needs.devDeps}} {
		names, err := manifest.addEntries(group.field, group.entries)
		if err != nil {
			return nil, fmt.Errorf("package.json: %w", err)
		}
		added = append(added, names...)
	}
	if _, err := manifest.addEntries("scripts", needs.scripts); err != nil {
		return nil, fmt.Errorf("package.json: %w", err)
	}
	if dryRun {
		return added, nil
	}
	return added, writePackageJson(path, manifest, indent)
}

// packagesFor merges what the capabilities need for the chosen framework and ORM.
func packagesFor(capabilities []string, opts map[string]string) packageNeeds {
	framework := cmp.Or(opts["HttpFramework"], "express")
	orm := cmp.Or(opts["OrmLibrary"], "prisma")
	all := packageNeeds{deps: map[string]string{}, devDeps: map[string]string{}, scripts: map[string]string{}}
	for _, capability := range capabilities {
		// Try variant-specific keys first (framework or ORM), then generic.
		for _, key := range []string{capability + ":" + framework, capability + ":" + orm, capability} {
			if needs, ok := capabilityDeps[key]; ok {
				maps.Copy(all.deps, needs.deps)
				maps.Copy(all.devDeps, needs.devDeps)
				maps.Copy(all.scripts, needs.scripts)
				break
			}
		}
	}
	return all
}
