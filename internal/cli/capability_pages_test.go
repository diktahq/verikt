package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/scaffold"
)

const (
	docsRoot       = "../.."
	websiteDocs    = "website/src/content/docs/"
	updateDocsWith = "VERIKT_UPDATE_DOCS"
)

type languageManifests struct {
	label, short string
	manifests    map[string]*scaffold.CapabilityManifest
}

func documentedLanguages(t *testing.T) []languageManifests {
	t.Helper()
	return []languageManifests{
		{"Go", "Go", capabilityManifests(t, "go")},
		{"TypeScript", "TS", capabilityManifests(t, "typescript")},
	}
}

// What the docs say a capability is, adds, requires and suggests is written from
// capability.yaml. Once it was typed on up to seven pages, and one wrong claim
// took a fix on each of them.
func TestCapabilityPagesComeFromTheManifests(t *testing.T) {
	languages := documentedLanguages(t)
	golang, typescript := languages[:1], languages[1:]
	pages := map[string]string{
		"docs/reference/capabilities-matrix.md":           capabilityTables(golang),
		websiteDocs + "reference/capabilities-matrix.mdx": capabilityTables(languages),
		websiteDocs + "concepts/capabilities.mdx":         capabilityEntries(languages),
		websiteDocs + "getting-started/typescript.mdx":    capabilityNames(typescript),
	}
	for _, name := range capabilityNamesIn(languages, "") {
		pages[websiteDocs+"capabilities/"+name+".mdx"] = whatYouGet(languages, name)
	}
	for page, generated := range pages {
		file := filepath.Join(docsRoot, filepath.FromSlash(page))
		current, err := os.ReadFile(file)
		require.NoError(t, err, "every capability needs a page on the website")
		want, err := withGeneratedPart(string(current), generated)
		require.NoError(t, err, page)
		want = withCardTexts(want, languages)
		if want == string(current) {
			continue
		}
		if os.Getenv(updateDocsWith) == "" {
			t.Errorf("%s does not say what the capability.yaml files say: run `mise run capability-docs`", page)
			continue
		}
		require.NoError(t, os.WriteFile(file, []byte(want), 0o600))
	}
}

var generatedPart = regexp.MustCompile(`(?s)((?:<!--|\{/\*) generated from capability\.yaml[^\n]*\n).*?((?:<!--|\{/\*) end of the generated part)`)

func withGeneratedPart(page, generated string) (string, error) {
	if found := len(generatedPart.FindAllString(page, -1)); found != 1 {
		return "", fmt.Errorf("found %d generated parts, want 1", found)
	}
	at := generatedPart.FindStringSubmatchIndex(page)
	return page[:at[3]] + "\n" + strings.TrimSpace(generated) + "\n\n" + page[at[4]:], nil
}

var capabilityCard = regexp.MustCompile(`(<Card title="[^"]*" href="/capabilities/([a-z0-9-]+)/">)[^<]*(</Card>)`)

// withCardTexts makes a card that links to a capability say what that capability
// says of itself.
func withCardTexts(page string, languages []languageManifests) string {
	return capabilityCard.ReplaceAllStringFunc(page, func(card string) string {
		parts := capabilityCard.FindStringSubmatch(card)
		return parts[1] + perLanguage(languages, parts[2], descriptionOf) + "." + parts[3]
	})
}

// capabilityNamesIn returns the capabilities of a category that any of the
// languages has, or all of them when the category is empty.
func capabilityNamesIn(languages []languageManifests, category string) []string {
	names := map[string]bool{}
	for _, language := range languages {
		for name, manifest := range language.manifests {
			if category == "" || manifest.Category == category {
				names[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// perLanguage returns one text when the languages agree, and one sentence for
// each of them when they do not.
func perLanguage(languages []languageManifests, name string, text func(*scaffold.CapabilityManifest) string) string {
	var labels, texts []string
	for _, language := range languages {
		if manifest, ok := language.manifests[name]; ok {
			labels, texts = append(labels, language.label), append(texts, text(manifest))
		}
	}
	switch len(slices.Compact(slices.Clone(texts))) {
	case 0:
		return ""
	case 1:
		return texts[0]
	}
	for i := range texts {
		if texts[i] == "" {
			texts[i] = "none"
		}
		texts[i] = labels[i] + ": " + texts[i]
	}
	return strings.Join(texts, ". ")
}

func titleOf(category string) string {
	return strings.ToUpper(category[:1]) + category[1:]
}

func descriptionOf(manifest *scaffold.CapabilityManifest) string { return manifest.Description }
func whenToUseOf(manifest *scaffold.CapabilityManifest) string   { return manifest.WhenToUse }

func capabilityTables(languages []languageManifests) string {
	var b strings.Builder
	header, rule := "| Capability | What it is | When to use it |", "|-----------|------------|----------------|"
	if len(languages) > 1 {
		header, rule = header+" Languages |", rule+"-----------|"
	}
	for _, category := range scaffold.CapabilityCategories {
		fmt.Fprintf(&b, "### %s\n\n%s\n%s\n", titleOf(category), header, rule)
		for _, name := range capabilityNamesIn(languages, category) {
			fmt.Fprintf(&b, "| `%s` | %s | %s |", name, perLanguage(languages, name, descriptionOf), perLanguage(languages, name, whenToUseOf))
			var shorts []string
			for _, language := range languages {
				if language.manifests[name] != nil {
					shorts = append(shorts, language.short)
				}
			}
			if len(languages) > 1 {
				fmt.Fprintf(&b, " %s |", strings.Join(shorts, ", "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func capabilityEntries(languages []languageManifests) string {
	list := func(names []string) string {
		quoted := make([]string, len(names))
		for i, name := range names {
			quoted[i] = "`" + name + "`"
		}
		return strings.Join(quoted, ", ")
	}
	relations := []struct {
		label string
		text  func(*scaffold.CapabilityManifest) string
	}{
		{"When to use it", whenToUseOf},
		{"Requires", func(m *scaffold.CapabilityManifest) string { return list(m.Requires) }},
		{"Suggests", func(m *scaffold.CapabilityManifest) string {
			names := make([]string, len(m.Suggests))
			for i, suggestion := range m.Suggests {
				names[i] = suggestion.Capability
			}
			return list(names)
		}},
		{"Conflicts with", func(m *scaffold.CapabilityManifest) string { return list(m.Conflicts) }},
	}
	var b strings.Builder
	for _, category := range scaffold.CapabilityCategories {
		fmt.Fprintf(&b, "## %s\n\n", titleOf(category))
		for _, name := range capabilityNamesIn(languages, category) {
			fmt.Fprintf(&b, "### `%s`\n\n%s.\n\n", name, perLanguage(languages, name, descriptionOf))
			for _, relation := range relations {
				if text := perLanguage(languages, name, relation.text); text != "" {
					fmt.Fprintf(&b, "**%s:** %s\n\n", relation.label, text)
				}
			}
			fmt.Fprintf(&b, "[What `%s` adds](/capabilities/%s/)\n\n", name, name)
		}
	}
	return b.String()
}

func capabilityNames(languages []languageManifests) string {
	var b strings.Builder
	for _, category := range scaffold.CapabilityCategories {
		if names := capabilityNamesIn(languages, category); len(names) > 0 {
			fmt.Fprintf(&b, "- **%s:** %s\n", titleOf(category), strings.Join(names, ", "))
		}
	}
	return b.String()
}

func whatYouGet(languages []languageManifests, name string) string {
	var lists []string
	for _, language := range languages {
		if manifest, ok := language.manifests[name]; ok {
			lists = append(lists, "**"+language.label+"**\n\n- "+strings.Join(manifest.Provides, "\n- "))
		}
	}
	return strings.Join(lists, "\n\n")
}

var statedTotal = regexp.MustCompile(`(\d+)(?:\*\*)? (?:modular |verikt )?(capabilities|categories|architectures|architecture patterns)`)

// Pages that say how much there is to choose from.
func TestDocsStateTheRealTotals(t *testing.T) {
	languages := documentedLanguages(t)
	architectures := []int{len(architecturesOf(t, "go")), len(architecturesOf(t, "typescript"))}
	totals := map[string][]int{
		"architectures": architectures, "architecture patterns": architectures,
		"capabilities": {len(languages[0].manifests), len(languages[1].manifests)},
		"categories":   {len(scaffold.CapabilityCategories)},
	}
	for _, page := range []string{
		"README.md", "docs/reference/capabilities-matrix.md", "docs/reference/language-support.md",
		websiteDocs + "index.mdx", websiteDocs + "concepts/capabilities.mdx", websiteDocs + "concepts/how-it-works.mdx",
		websiteDocs + "getting-started/typescript.mdx", websiteDocs + "getting-started/ai-agents.mdx", websiteDocs + "reference/capabilities-matrix.mdx",
	} {
		data, err := os.ReadFile(filepath.Join(docsRoot, filepath.FromSlash(page)))
		require.NoError(t, err)
		stated := statedTotal.FindAllStringSubmatch(string(data), -1)
		require.NotEmpty(t, stated, "%s states no total: take it off this list", page)
		for _, total := range stated {
			number, err := strconv.Atoi(total[1])
			require.NoError(t, err)
			assert.Contains(t, totals[total[2]], number, "%s says %q", page, total[0])
		}
	}
}

func architecturesOf(t *testing.T, language string) []string {
	t.Helper()
	return templateNames(t, language, "templates/architectures/*/manifest.yaml")
}

// The architecture tables are written by hand, for the folders they show. They
// must list the architectures that exist, for the languages that have them.
func TestArchitectureTablesListWhatExists(t *testing.T) {
	rows := func(page string, row *regexp.Regexp) []string {
		data, err := os.ReadFile(filepath.Join(docsRoot, filepath.FromSlash(page)))
		require.NoError(t, err)
		_, section, found := strings.Cut(string(data), "\n## Architectures\n")
		require.True(t, found, page)
		section, _, _ = strings.Cut(section, "\n## ")
		matches := row.FindAllStringSubmatch(section, -1)
		names := make([]string, 0, len(matches))
		for _, match := range matches {
			names = append(names, strings.ToLower(match[1]))
		}
		return names
	}
	golang, typescript := architecturesOf(t, "go"), architecturesOf(t, "typescript")
	website := websiteDocs + "reference/capabilities-matrix.mdx"
	assert.ElementsMatch(t, golang, rows("docs/reference/capabilities-matrix.md", regexp.MustCompile("(?m)^\\| `([a-z]+)` \\|")))
	assert.ElementsMatch(t, golang, rows(website, regexp.MustCompile(`(?m)^\| \*\*(\w+)\*\* \|.*\| Go(?:, TS)? \|$`)))
	assert.ElementsMatch(t, typescript, rows(website, regexp.MustCompile(`(?m)^\| \*\*(\w+)\*\* \|.*\| (?:Go, )?TS \|$`)))
}
