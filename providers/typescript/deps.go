package typescript

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/diktahq/verikt/internal/provider"
)

// packageNeeds is what a capability adds to package.json. A script stands with
// the packages it runs: in the architecture's template, npm run lint existed
// in projects without ESLint.
type packageNeeds struct {
	deps    map[string]string
	devDeps map[string]string
	scripts map[string]string
	// installScripts names the packages that do not work before their install script
	// has run. npm 12 runs it only for a package that allowScripts lists.
	installScripts []string
}

// generatePrismaClient makes the client before the code that uses it is read. Installing
// Prisma makes it too, but a failure there is silent and leaves every query without a type.
var generatePrismaClient = map[string]string{
	"prebuild":     "prisma generate",
	"pretypecheck": "prisma generate",
}

// capabilityDeps maps capabilities to the npm packages they require.
// Key format: "capability" or "capability:variant" for framework-specific deps.
var capabilityDeps = map[string]packageNeeds{
	"platform": {
		// The logger loads pino-pretty wherever NODE_ENV is not production, which can be
		// where the devDependencies are not installed.
		deps:    map[string]string{"pino": "^9", "pino-pretty": "^11", "envalid": "^8"},
		devDeps: map[string]string{},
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
		deps:    map[string]string{"hono": "^4", "@hono/node-server": "^2.1.3"},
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
		devDeps: map[string]string{"@vitest/coverage-v8": "^4"},
	},
	"postgres:prisma": {
		deps:           map[string]string{"@prisma/client": "^6"},
		devDeps:        map[string]string{"prisma": "^6"},
		installScripts: []string{"@prisma/client", "@prisma/engines", "prisma"},
		scripts:        generatePrismaClient,
	},
	"postgres:drizzle": {
		deps:    map[string]string{"drizzle-orm": "^0.45.2", "postgres": "^3"},
		devDeps: map[string]string{"drizzle-kit": "^0.31"},
	},
	"mysql:prisma": {
		deps:           map[string]string{"@prisma/client": "^6"},
		devDeps:        map[string]string{"prisma": "^6"},
		installScripts: []string{"@prisma/client", "@prisma/engines", "prisma"},
		scripts:        generatePrismaClient,
	},
	"mysql:drizzle": {
		deps:    map[string]string{"drizzle-orm": "^0.45.2", "mysql2": "^3"},
		devDeps: map[string]string{"drizzle-kit": "^0.31"},
	},
	"mongodb": {
		deps:    map[string]string{"mongoose": "^9.11.5"},
		devDeps: map[string]string{},
	},
	"redis": {
		deps:    map[string]string{"ioredis": "^5"},
		devDeps: map[string]string{},
	},
	"sqlite": {
		deps:           map[string]string{"better-sqlite3": "^12"},
		devDeps:        map[string]string{"@types/better-sqlite3": "^7"},
		installScripts: []string{"better-sqlite3"},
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
		deps:    map[string]string{"bullmq": "^6.7.1"},
		devDeps: map[string]string{},
	},
	"scheduler": {
		deps:    map[string]string{"node-cron": "^4"},
		devDeps: map[string]string{},
	},
	"observability": {
		deps: map[string]string{
			// The newest that run on Node 20. The four have to fit one another.
			"@opentelemetry/auto-instrumentations-node": "^0.81",
			"@opentelemetry/exporter-trace-otlp-http":   "^0.223",
			"@opentelemetry/instrumentation":            "^0.223",
			"@opentelemetry/sdk-node":                   "^0.223",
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
		deps:    map[string]string{"uuid": "^11.1.1"},
		devDeps: map[string]string{},
	},
	"email-gateway": {
		deps:    map[string]string{"nodemailer": "^11"},
		devDeps: map[string]string{"@types/nodemailer": "^8"},
	},
	"pre-commit": {
		deps:    map[string]string{},
		devDeps: map[string]string{"husky": "^9", "lint-staged": "^15"},
	},
}

// frameworks and orms are what a project can choose, by the package that shows it.
var (
	frameworks = []projectChoice{{"express", "express"}, {"fastify", "fastify"}, {"hono", "hono"}}
	orms       = []projectChoice{{"@prisma/client", "prisma"}, {"drizzle-orm", "drizzle"}}
)

type projectChoice struct{ pkg, value string }

// ProjectVariables reads the name, the Node version, the HTTP framework and the
// ORM of an existing project from its package.json. What it does not state is
// left to the defaults of the capabilities.
func (p *TypeScriptProvider) ProjectVariables(projectDir string) (map[string]string, error) {
	manifest, err := readPackageJson(projectDir)
	if err != nil {
		return nil, err
	}
	var stated struct {
		Name    string            `json:"name"`
		Engines map[string]string `json:"engines"`
	}
	if err := json.Unmarshal(manifest.raw, &stated); err != nil {
		return nil, fmt.Errorf("parse package.json: %w", err)
	}
	variables := map[string]string{"PackageName": cmp.Or(stated.Name, filepath.Base(projectDir))}
	if version := nodeMajor(stated.Engines["node"]); version != "" {
		variables["NodeVersion"] = version
	}
	if used := manifest.chosen(frameworks); len(used) > 0 {
		variables["HttpFramework"] = used[0].value
	}
	if used := manifest.chosen(orms); len(used) > 0 {
		variables["OrmLibrary"] = used[0].value
	}
	return variables, nil
}

var lowerBound = regexp.MustCompile(`(?:^|[\s|])[\^~>=v]*(\d+)`)

// nodeMajor returns the newest major version that a range such as "^18 || >=20 <25"
// starts from, or "" when it names none.
func nodeMajor(versions string) string {
	newest := 0
	for _, bound := range lowerBound.FindAllStringSubmatch(versions, -1) {
		if major, err := strconv.Atoi(bound[1]); err == nil {
			newest = max(newest, major)
		}
	}
	if newest == 0 {
		return ""
	}
	return strconv.Itoa(newest)
}

// PlanPackages returns the project's package.json with the packages and scripts its
// capabilities need. This avoids JSON templating complexity.
func (p *TypeScriptProvider) PlanPackages(projectDir string, capabilities []string, opts map[string]string) (provider.PackageChange, error) {
	change := provider.PackageChange{File: "package.json"}
	manifest, err := readPackageJson(projectDir)
	if err != nil {
		return change, err
	}
	needs := packagesFor(capabilities, opts)
	change.Notes = manifest.notes(capabilities, needs, opts)
	for _, name := range slices.Concat(slices.Collect(maps.Keys(needs.deps)), slices.Collect(maps.Keys(needs.devDeps))) {
		if _, _, present := manifest.installed(name); present {
			delete(needs.deps, name)
			delete(needs.devDeps, name)
		}
	}
	allowed, changed := map[string]any{}, false
	for _, name := range needs.installScripts {
		allowed[name] = true
	}
	for _, group := range []struct {
		field   string
		entries map[string]any
		sorted  bool
	}{
		{"dependencies", toAny(needs.deps), true},
		{"devDependencies", toAny(needs.devDeps), true},
		{"scripts", toAny(needs.scripts), false},
		{"allowScripts", allowed, true},
	} {
		names, err := manifest.addEntries(group.field, group.entries, group.sorted)
		if err != nil {
			return change, fmt.Errorf("package.json: %w", err)
		}
		changed = changed || len(names) > 0
		if group.field == "dependencies" || group.field == "devDependencies" {
			change.Added = append(change.Added, names...)
		}
	}
	if changed {
		change.Content, err = manifest.encode()
	}
	return change, err
}

func toAny(entries map[string]string) map[string]any {
	all := make(map[string]any, len(entries))
	for name, value := range entries {
		all[name] = value
	}
	return all
}

// notes says where the project does not fit what the new files are written for. verikt
// cannot decide these: it added cors for Express to a project that lists Fastify among
// its devDependencies, and code for Fastify 5 to one with Fastify 4.
func (m *packageJson) notes(capabilities []string, needs packageNeeds, opts map[string]string) []string {
	var notes []string
	written := maps.Clone(needs.deps)
	maps.Copy(written, needs.devDeps)
	for _, choice := range []struct {
		variable, kind, capability string
		options                    []projectChoice
	}{
		{"HttpFramework", "HTTP framework", "http-api", frameworks},
		{"OrmLibrary", "ORM", "postgres", orms},
	} {
		if !slices.ContainsFunc(capabilities, func(c string) bool { return templateReads(c, choice.variable) }) {
			continue
		}
		value := cmp.Or(opts[choice.variable], choice.options[0].value)
		used := m.chosen(choice.options)
		if len(used) > 1 {
			notes = append(notes, fmt.Sprintf("package.json lists %s and %s: the new files are for %s, so change them if the project runs on the other",
				used[0].pkg, used[1].pkg, value))
		}
		if len(used) == 0 && choice.variable == "HttpFramework" && !slices.Contains(capabilities, choice.capability) {
			notes = append(notes, fmt.Sprintf("package.json lists no %s that verikt knows: the new files are for %s", choice.kind, value))
		}
		for _, option := range choice.options {
			if option.value == value {
				written[option.pkg] = capabilityDeps[choice.capability+":"+value].deps[option.pkg]
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(written)) {
		group, version, present := m.installed(name)
		if !present {
			continue
		}
		if have, want := releaseLine(version), releaseLine(written[name]); have != "" && have != want {
			notes = append(notes, fmt.Sprintf("package.json has %s %s, and the new files are for %s: check them", name, version, written[name]))
		}
		if _, runtime := needs.deps[name]; runtime && group == "devDependencies" {
			notes = append(notes, fmt.Sprintf("%s is among the devDependencies, and the new files need it in production: move it to dependencies", name))
		}
	}
	return notes
}

var release = regexp.MustCompile(`^[\^~>=v\s]*(\d+)(?:\.(\d+))?`)

// releaseLine returns the part of a version within which npm expects nothing to break:
// the major, or the minor of a 0.x version. It is "" for "latest" or a git address.
func releaseLine(version string) string {
	found := release.FindStringSubmatch(version)
	switch {
	case found == nil:
		return ""
	case found[1] == "0":
		return "0." + found[2]
	default:
		return found[1]
	}
}

// templateReads reports whether the files of a capability depend on a variable.
func templateReads(capability, variable string) bool {
	found := false
	// The templates are embedded, so the only error is a capability without files.
	_ = fs.WalkDir(templatesFS, path.Join("templates", "capabilities", capability, "files"), func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(templatesFS, file)
		found = found || bytes.Contains(data, []byte(variable))
		return err
	})
	return found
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
				all.installScripts = append(all.installScripts, needs.installScripts...)
				break
			}
		}
	}
	return all
}
