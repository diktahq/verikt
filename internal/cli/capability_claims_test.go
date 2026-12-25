package cli

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/scaffold"
	"github.com/diktahq/verikt/internal/treewalk"
)

type projectVariant struct {
	architecture string
	options      map[string]string
}

// projectVariants are the choices a capability's files depend on. What any of
// them writes is something the capability ships.
var projectVariants = map[string][]projectVariant{
	"go": {{architecture: "hexagonal"}, {architecture: "flat"}},
	"typescript": {
		{"hexagonal", map[string]string{"HttpFramework": "express", "OrmLibrary": "prisma"}},
		{"hexagonal", map[string]string{"HttpFramework": "fastify", "OrmLibrary": "drizzle"}},
		{"hexagonal", map[string]string{"HttpFramework": "hono", "OrmLibrary": "drizzle"}},
	},
}

func capabilityManifests(t *testing.T, language string) map[string]*scaffold.CapabilityManifest {
	t.Helper()
	p, err := provider.Get(language)
	require.NoError(t, err)
	manifests := map[string]*scaffold.CapabilityManifest{}
	for _, name := range allCapabilities(t, language) {
		data, err := fs.ReadFile(p.GetTemplateFS(), path.Join("templates", "capabilities", name, "capability.yaml"))
		require.NoError(t, err)
		manifests[name], err = scaffold.ParseCapabilityManifest(data)
		require.NoError(t, err, name)
	}
	return manifests
}

// addedByCapability returns the names of the files and the lines of code that a
// project has with the capability and does not have without it. Comments and
// tests are left out: they are not something the capability does. Both projects
// have the capabilities in alongside.
func addedByCapability(t *testing.T, language, name string, manifests map[string]*scaffold.CapabilityManifest, alongside ...string) string {
	t.Helper()
	var without []string
	for _, base := range slices.Concat([]string{"http-api", "platform", "bootstrap"}, manifests[name].Requires, alongside) {
		manifest, exists := manifests[base]
		if exists && base != name && !slices.Contains(manifest.Requires, name) && !slices.Contains(without, base) {
			without = append(without, base)
		}
	}
	var added strings.Builder
	for _, variant := range projectVariants[language] {
		with, err := scaffoldedLines(t, language, append(slices.Clone(without), name), variant)
		if name == "rate-limiting" && variant.options["HttpFramework"] == "hono" {
			require.ErrorContains(t, err, "hono", "the one choice that a capability refuses")
			continue
		}
		require.NoError(t, err)
		before, err := scaffoldedLines(t, language, without, variant)
		require.NoError(t, err)
		for _, line := range slices.Sorted(maps.Keys(with)) {
			if !before[line] {
				added.WriteString(line + "\n")
			}
		}
	}
	require.NotEmpty(t, added.String(), "%s/%s adds nothing to a project", language, name)
	return added.String()
}

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`(?m)(^|[^:])//.*$`)
	// In YAML, SQL, a Makefile or a Dockerfile.
	scriptComment = regexp.MustCompile(`(?m)^\s*(#|--).*$`)
	testFile      = regexp.MustCompile(`_test\.go$|\.(test|spec)\.ts$`)
	// The guide and the project summary repeat the claims under test.
	guideFile = regexp.MustCompile(`^(\.claude|\.cursor|\.verikt|\.windsurf|docs)|^(AGENTS|README|CLAUDE)\.md$|copilot-instructions\.md$|^verikt\.yaml$`)
)

func withoutComments(extension, code string) string {
	switch extension {
	case ".go", ".ts", ".js":
		return lineComment.ReplaceAllString(blockComment.ReplaceAllString(code, ""), "$1")
	case ".md":
		return code
	}
	return scriptComment.ReplaceAllString(code, "")
}

func scaffoldedLines(t *testing.T, language string, capabilities []string, variant projectVariant) (map[string]bool, error) {
	t.Helper()
	p, err := provider.Get(language)
	require.NoError(t, err)
	options := map[string]string{"capabilities": strings.Join(capabilities, ","), "skip_hooks": "true"}
	maps.Copy(options, variant.options)
	root := filepath.Join(t.TempDir(), "svc")
	_, err = p.Scaffold(context.Background(), provider.ScaffoldRequest{
		ProjectName: "svc", ModulePath: "example.com/svc", TemplateName: variant.architecture, OutputDir: root, Options: options,
	})
	if err != nil {
		return nil, err
	}
	lines := map[string]bool{}
	err = treewalk.Walk(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		relative, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		if testFile.MatchString(file) || guideFile.MatchString(relative) {
			return nil
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		lines[filepath.ToSlash(relative)] = true
		for _, line := range strings.Split(withoutComments(filepath.Ext(file), string(data)), "\n") {
			lines[strings.TrimSpace(line)] = true
		}
		return nil
	})
	return lines, err
}

var (
	codeSpan = regexp.MustCompile("`([^`]+)`")
	// The name in a call, a generic type, a header with its value, a setting.
	nameInSpan = regexp.MustCompile(`^[^(\[:=\s]+`)
)

// claimsOf splits the names an item puts in backticks: a claim is code that the
// capability must add, and a name of another capability says beside what. The
// variables a user sets when choosing the capability are neither.
func claimsOf(item string, manifest *scaffold.CapabilityManifest, manifests map[string]*scaffold.CapabilityManifest) (claims, others []string) {
	for _, span := range codeSpan.FindAllStringSubmatch(item, -1) {
		name := strings.TrimSuffix(nameInSpan.FindString(span[1]), "/")
		isVariable := slices.ContainsFunc(manifest.Variables, func(v scaffold.VariableDefinition) bool { return v.Name == name })
		switch {
		case name == "" || isVariable:
		case manifests[name] != nil && name != manifest.Name:
			others = append(others, name)
		default:
			claims = append(claims, name)
		}
	}
	return claims, others
}

// missingFrom returns the claims that the code does not hold as whole words. A
// qualified name such as lifecycle.App is declared without its package.
func missingFrom(code string, claims []string) []string {
	holds := func(name string) bool {
		return regexp.MustCompile(`(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_])`).MatchString(code)
	}
	return slices.DeleteFunc(slices.Clone(claims), func(name string) bool {
		pkg, member, qualified := strings.Cut(name, ".")
		return holds(name) || qualified && holds(pkg) && holds(member)
	})
}

// Every item a capability lists as provided must name, in backticks, code that
// it adds to a project. Two projects are compared, with and without the
// capability: what another capability or the architecture ships does not count.
func TestCapabilitiesProvideWhatTheySay(t *testing.T) {
	for _, language := range []string{"go", "typescript"} {
		manifests := capabilityManifests(t, language)
		for name, manifest := range manifests {
			t.Run(language+"/"+name, func(t *testing.T) {
				t.Parallel()
				require.NotEmpty(t, manifest.Provides, "capability.yaml lists nothing under provides")
				added := addedByCapability(t, language, name, manifests)
				for _, item := range manifest.Provides {
					claims, others := claimsOf(item, manifest, manifests)
					if len(claims) == 0 {
						t.Errorf("%s\n  names no code in backticks: name what the capability adds", item)
						continue
					}
					missing := missingFrom(added, claims)
					if len(missing) > 0 && len(others) > 0 {
						missing = missingFrom(addedByCapability(t, language, name, manifests, others...), missing)
					}
					if len(missing) > 0 {
						t.Errorf("%s\n  the capability does not add %s to a project: correct the item or ship the code", item, strings.Join(missing, ", "))
					}
				}
			})
		}
	}
}
