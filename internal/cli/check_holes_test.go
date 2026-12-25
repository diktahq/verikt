package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/engineclient"
)

const (
	goLayers = `language: go
architecture: hexagonal
components:
  - name: domain
    in: ["domain/**"]
  - name: adapters
    in: ["adapters/**"]
    may_depend_on: [domain]
`
	tsLayers = `language: typescript
architecture: hexagonal
components:
  - name: domain
    in: ["src/domain/**"]
  - name: adapters
    in: ["src/adapters/**"]
    may_depend_on: [domain]
`
	goMod = "module example.com/app\n\ngo 1.25\n"
)

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := engineclient.EnginePath(); err != nil {
		t.Skipf("embedded engine unavailable on this platform: %v", err)
	}
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte(content), 0o644))
	}
	return dir
}

// checkFindings runs `verikt check -o json` and returns "severity file: message" for
// each finding, and whether the check failed.
func checkFindings(t *testing.T, dir string, args ...string) (findings []string, failed bool) {
	t.Helper()
	var err error
	out := captureStdout(t, func() {
		_, err = executeCommand(t, append([]string{"check", "--path", dir, "-o", "json"}, args...)...)
	})
	if err != nil {
		require.ErrorIs(t, err, ErrCheckFailed)
	}
	type finding struct{ Severity, File, Message, Description string }
	var report struct {
		Violations   []finding
		AntiPatterns []finding `json:"anti_patterns"`
		ProxyRules   struct {
			Violations []finding
			Statuses   []struct{ Filename, Status, Error string }
		} `json:"proxy_rules"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &report), out)
	for _, f := range append(append(report.Violations, report.AntiPatterns...), report.ProxyRules.Violations...) {
		findings = append(findings, f.Severity+" "+f.File+": "+f.Message+f.Description)
	}
	for _, s := range report.ProxyRules.Statuses {
		if s.Status != "valid" {
			findings = append(findings, s.Status+" "+s.Filename+": "+s.Error)
		}
	}
	return findings, err != nil
}

// Each of these projects is broken, and the check of it passed.
func TestCheckFailsWhereItPassedABrokenProject(t *testing.T) {
	const domain = "package domain\n"
	cases := map[string]struct {
		files map[string]string
		want  []string // each has to be in one finding
	}{
		"a TypeScript file imports code that no component holds": {
			files: map[string]string{
				"verikt.yaml": tsLayers, "package.json": "{}",
				"src/domain/a.ts": "import { db } from '../lib/db';\nexport const a = db;\n",
				"src/lib/db.ts":   "import '../adapters/pg';\nexport const db = 1;\n", "src/adapters/pg.ts": "export {};\n",
			},
			want: []string{"error src/domain/a.ts: src/domain/a.ts imports src/lib/db.ts, which no rule covers"},
		},
		"a file imports a mock": {
			files: map[string]string{
				"verikt.yaml": tsLayers, "package.json": "{}", "src/adapters/pg.ts": "export {};\n",
				"src/domain/a.ts":            "export { db } from './__mocks__/db';\n",
				"src/domain/__mocks__/db.ts": "export const db = 1;\n",
			},
			want: []string{"imports src/domain/__mocks__/db, which no rule covers"},
		},
		"a component file imports what it must not": {
			files: map[string]string{
				"verikt.yaml": tsLayers, "package.json": "{}", "src/adapters/pg.ts": "export {};\n",
				"src/domain/A.vue": "<template><p/></template>\n<script setup lang=\"ts\">\nimport '../adapters/pg'\n</script>\n",
			},
			want: []string{"error src/domain/A.vue: "},
		},
		"an alias leads to what a file must not import": {
			files: map[string]string{
				"verikt.yaml": tsLayers, "src/adapters/pg.ts": "export {};\n",
				"tsconfig.json":   `{"compilerOptions": {"paths": {"@/*": ["./src/*"]}}}`,
				"src/domain/a.ts": "import '@/adapters/pg';\n",
			},
			want: []string{"error src/domain/a.ts: "},
		},
		"the language is written with capitals": {
			files: map[string]string{
				"verikt.yaml": strings.Replace(tsLayers, "typescript", "TypeScript", 1), "src/adapters/pg.ts": "export {};\n",
				"src/domain/a.ts": "import '../adapters/pg';\n",
			},
			want: []string{"error src/domain/a.ts: "},
		},
		"a pattern names a folder that lies elsewhere": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": goMod,
				"internal/domain/a.go": domain, "adapters/b.go": "package adapters\n",
			},
			want: []string{`component "domain"`, `package "example.com/app/internal/domain" matches no declared component`},
		},
		"the module line has a comment": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": "module example.com/app // the app\n",
				"domain/a.go":   "package domain\n\nimport _ \"example.com/app/adapters\"\n",
				"adapters/b.go": "package adapters\n",
			},
			want: []string{"error domain/a.go: "},
		},
		"a package is named vendor": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": goMod, "adapters/b.go": "package adapters\n",
				"domain/vendor/a.go": "package vendor\n\nimport _ \"example.com/app/adapters\"\n",
			},
			want: []string{"error domain/vendor/a.go: "},
		},
		"a source file is a symlink": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": goMod, "domain/a.go": domain, "adapters/b.go": "package adapters\n",
				"link": "domain/linked.go",
			},
			want: []string{"error domain/linked.go: domain/linked.go was not checked: it is a symlink"},
		},
		"a zero byte is in the file": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": goMod, "adapters/b.go": "package adapters\n",
				"domain/a.go":              "package domain\n\n// \x00\nvar x = \"forbidden\"\n",
				".verikt/rules/words.yaml": "id: words\nengine: grep\nseverity: error\npattern: forbidden\nscope: [\"**/*.go\"]\n",
			},
			want: []string{"error domain/a.go: "},
		},
		"the rules are a symlink": {
			files: map[string]string{
				"verikt.yaml": goLayers, "go.mod": goMod, "domain/a.go": domain, "adapters/b.go": "package adapters\n",
				"link": ".verikt",
			},
			want: []string{"invalid .verikt/rules: no rule in it ran: "},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			link := c.files["link"]
			delete(c.files, "link")
			dir := writeProject(t, c.files)
			if link != "" {
				require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(dir, filepath.FromSlash(link))))
			}

			findings, failed := checkFindings(t, dir)

			assert.True(t, failed)
			assert.Len(t, findings, len(c.want), "%q", findings)
			for _, want := range c.want {
				assert.Contains(t, strings.Join(findings, "\n"), want)
			}
		})
	}
}

// Each of these projects is fine, and the check of it failed.
func TestCheckPassesWhereItFailedAFineProject(t *testing.T) {
	const allowed = `language: go
architecture: hexagonal
components:
  - name: domain
    in: ["domain/**"]
    may_depend_on: [adapters]
  - name: adapters
    in: ["adapters/**"]
`
	cases := map[string]struct {
		files map[string]string
		want  []string
	}{
		"a package is named portfolio": {files: map[string]string{
			"verikt.yaml": "language: go\narchitecture: flat\ncomponents:\n  - name: all\n    in: [\"**\"]\n", "go.mod": goMod,
			"portfolio/a.go":    "package portfolio\n\nimport _ \"example.com/app/repository\"\n",
			"repository/a.go":   "package repository\n",
			"transportation.go": "package app\n",
		}},
		"verikt.yaml lets the domain use the adapters": {files: map[string]string{
			"verikt.yaml": allowed, "go.mod": goMod, "adapters/b.go": "package adapters\n",
			"domain/a.go": "package domain\n\nimport _ \"example.com/app/adapters\"\n",
		}},
		"a PDF holds the forbidden word": {files: map[string]string{
			"verikt.yaml": goLayers, "go.mod": goMod, "domain/a.go": "package domain\n", "adapters/b.go": "package adapters\n",
			"docs/a.pdf":               "%PDF-1.4\nforbidden\n",
			".verikt/rules/words.yaml": "id: words\nengine: grep\nseverity: error\npattern: forbidden\nscope: [\"**\"]\n",
			".verikt/words.txt":        "",
		}},
		"an import is of a package or a picture": {files: map[string]string{
			"verikt.yaml": tsLayers, "package.json": "{}", "src/adapters/pg.ts": "import pg from 'pg';\n",
			"src/domain/a.ts":     "import { z } from 'zod';\nimport fs from 'node:fs';\nimport logo from './logo.svg';\n",
			"src/domain/logo.svg": "",
		}},
		"nothing says where an alias leads": {
			files: map[string]string{
				"verikt.yaml": tsLayers, "package.json": "{}", "src/adapters/pg.ts": "import '~/config';\n",
				"src/domain/a.ts": "import '@/x';\nimport '@/y';\n",
			},
			want: []string{`warning : 2 imports start with "@/"`, `warning : 1 imports start with "~/"`},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			findings, failed := checkFindings(t, writeProject(t, c.files))

			assert.False(t, failed, "%q", findings)
			assert.Len(t, findings, len(c.want), "%q", findings)
			for _, want := range c.want {
				assert.Contains(t, strings.Join(findings, "\n"), want)
			}
		})
	}
}

// A key that verikt does not know did nothing, and the check passed.
func TestCheckRefusesAConfigThatDoesNotSayWhatItMeans(t *testing.T) {
	for want, config := range map[string]string{
		"line 3: component":                     strings.Replace(goLayers, "components:", "component:", 1),
		`references unknown component "domian"`: strings.Replace(goLayers, "[domain]", "[domian]", 1),
		`"domain" is duplicated`:                strings.Replace(goLayers, "name: adapters", "name: domain", 1),
		`language "rust" is not one`:            strings.Replace(goLayers, "language: go", "language: rust", 1),
	} {
		t.Run(want, func(t *testing.T) {
			dir := writeProject(t, map[string]string{"verikt.yaml": config, "go.mod": goMod, "domain/a.go": "package domain\n"})

			_, err := executeCommand(t, "check", "--path", dir)

			require.ErrorContains(t, err, want)
		})
	}
}

// Deleting the last file of a component is a change that no remaining file carries.
func TestCheckDiffKeepsWhatADeletionCaused(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"verikt.yaml": goLayers, "go.mod": goMod, "domain/a.go": "package domain\n", "adapters/b.go": "package adapters\n",
	})
	initGitRepo(t, dir)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "start")
	gitIn(t, dir, "rm", "-q", "domain/a.go")

	for _, args := range [][]string{{}, {"--diff", "HEAD"}, {"--staged"}} {
		findings, failed := checkFindings(t, dir, args...)
		assert.True(t, failed, "%q", args)
		assert.Contains(t, strings.Join(findings, "\n"), `component "domain"`, "%q", args)
	}
}

// A commit takes what is staged, and --staged read what is on disk.
func TestCheckStagedReadsWhatIsStaged(t *testing.T) {
	const clean, broken = "package domain\n", "package domain\n\nimport _ \"example.com/app/adapters\"\n"
	for name, c := range map[string]struct {
		staged, onDisk string
		failed         bool
	}{
		"the fix is not staged":   {staged: broken, onDisk: clean, failed: true},
		"the fault is not staged": {staged: clean + "// changed\n", onDisk: broken, failed: false},
	} {
		t.Run(name, func(t *testing.T) {
			// In a folder of the repository, as in a monorepo.
			repo := writeProject(t, map[string]string{
				"app/verikt.yaml": goLayers, "app/go.mod": goMod, "app/domain/a.go": clean, "app/adapters/b.go": "package adapters\n",
			})
			initGitRepo(t, repo)
			gitIn(t, repo, "add", "-A")
			gitIn(t, repo, "commit", "-m", "start")
			file := filepath.Join(repo, "app", "domain", "a.go")
			require.NoError(t, os.WriteFile(file, []byte(c.staged), 0o644))
			gitIn(t, repo, "add", "-A")
			require.NoError(t, os.WriteFile(file, []byte(c.onDisk), 0o644))

			findings, failed := checkFindings(t, filepath.Join(repo, "app"), "--staged")

			assert.Equal(t, c.failed, failed, "%q", findings)
		})
	}
}
