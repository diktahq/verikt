package guide

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// TestWhenToUseKeysAreRealCapabilities asserts the hardcoded whenToUse map does not
// describe capabilities that do not exist.
//
// The guide's catalog takes each capability's purpose from its capability.yaml but the
// "when to consider" column from this map, so the two can drift. They had: the map told
// agents ci-github was a "GitHub Actions CI/CD pipeline" while the capability ships issue
// and PR templates and its capability.yaml says so. A stale entry here is worse than a
// missing one — it is wrong information in the file agents read.
func TestWhenToUseKeysAreRealCapabilities(t *testing.T) {
	// The per-provider loop used to read
	//   if !available[name] { continue }; require.Contains(t, available, name)
	// which only reached the assertion once it was already true. Both subtests
	// asserted nothing at all.
	all := map[string]bool{}
	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			all[name] = true
		}
	}
	require.NotEmpty(t, all, "no capabilities discovered — the test cannot check anything")

	for name := range whenToUse {
		require.Contains(t, all, name,
			"whenToUse describes %q, which no provider ships — stale entries put wrong information in the generated guide", name)
	}
}

// Every shipped capability needs guidance, or the generated catalog has a blank
// where an agent expects a reason to choose it.
func TestEveryCapabilityHasWhenToUseGuidance(t *testing.T) {
	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			require.Contains(t, whenToUse, name,
				"%s ships capability %q with no whenToUse entry", provider, name)
		}
	}
}

// The guidance must not claim a capability does something its files do not.
//
// This is what the header of the test above always claimed to guard and never
// did: it checked that keys named real capabilities, never that the text was
// true. `ci-github` was described to agents as a "GitHub Actions CI/CD pipeline"
// while it ships three markdown templates and its own capability.yaml says so —
// a guide that is confidently wrong is worse than one that is silent.
//
// Claiming a pipeline is mechanically checkable: a pipeline capability has to
// ship a CI configuration file, not documentation.
func TestPipelineGuidanceRequiresAPipelineFile(t *testing.T) {
	pipelineClaim := regexp.MustCompile(`(?i)\b(ci/cd|pipeline)\b`)

	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			guidance, ok := whenToUse[name]
			if !ok || !pipelineClaim.MatchString(guidance) {
				continue
			}

			files := capabilityFiles(t, provider, name)
			require.NotEmpty(t, files, "%s/%s ships no files at all", provider, name)

			hasConfig := false
			for _, f := range files {
				if strings.HasSuffix(f, ".yml.tmpl") || strings.HasSuffix(f, ".yaml.tmpl") {
					hasConfig = true
					break
				}
			}
			require.True(t, hasConfig,
				"whenToUse tells agents %q is %q, but it ships only %v — no CI configuration",
				name, guidance, files)
		}
	}
}

// The description an agent reads must match the capability's own declaration.
func TestGuidanceDoesNotContradictCapabilityDescription(t *testing.T) {
	// ci-github is the case that drifted; pin it against its capability.yaml so
	// the two cannot diverge again silently.
	description := capabilityDescription(t, "golang", "ci-github")
	require.Contains(t, strings.ToLower(description), "template",
		"capability.yaml changed; update this guard deliberately")
	require.Contains(t, strings.ToLower(whenToUse["ci-github"]), "template",
		"whenToUse contradicts ci-github's own description (%q)", description)
	require.NotRegexp(t, `(?i)\b(ci/cd|actions|pipeline)\b`, whenToUse["ci-github"],
		"ci-github ships issue and PR templates, not a pipeline")
}

// capabilityFiles returns the template file paths a capability ships.
func capabilityFiles(t *testing.T, provider, name string) []string {
	t.Helper()
	root := filepath.Join("..", "..", "providers", provider, "templates", "capabilities", name, "files")
	var out []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// INV-002: skip symlinks, which are external to the capability.
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !d.IsDir() {
			out = append(out, filepath.Base(path))
		}
		return nil
	})
	require.NoError(t, err)
	return out
}

// capabilityDescription reads a capability's declared description.
func capabilityDescription(t *testing.T, provider, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "providers", provider, "templates", "capabilities", name, "capability.yaml")
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	var manifest struct {
		Description string `yaml:"description"`
	}
	require.NoError(t, yaml.Unmarshal(data, &manifest))
	require.NotEmpty(t, manifest.Description, "%s has no description", path)
	return manifest.Description
}

// providerCapabilities returns the capability names a provider ships.
func providerCapabilities(t *testing.T, provider string) map[string]bool {
	t.Helper()
	root := filepath.Join("..", "..", "providers", provider, "templates", "capabilities")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	// Same discovery as `verikt new`: a capability is a directory carrying a
	// capability.yaml. Counting every directory read agent tooling's stray
	// dot-directories (an empty templates/capabilities/.claude) as a capability.
	out := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, e.Name(), "capability.yaml")); err == nil {
			out[e.Name()] = true
		}
	}
	return out
}

// A description must not promise a feature the capability's templates don't ship.
//
// The same capability is described in several places: its capability.yaml (the
// wizard and the guide's purpose column), the whenToUse map (the guide's "when
// to consider" column), the website page's summary and "What You Get" list, and
// the reference pages that repeat it (both capabilities matrices and the concepts
// page). ddd advertised a ValueObject and nats advertised JetStream on all of them while
// neither template contained either (#17).
//
// Like TestPipelineGuidanceRequiresAPipelineFile, this checks evidence instead
// of pinning wording: a claim is allowed once the templates contain the feature,
// so shipping JetStream later only needs the code, not an edit here.
var featureClaims = []struct {
	feature  string
	claim    *regexp.Regexp // a description that matches this promises the feature
	evidence *regexp.Regexp // the capability's templates must then match this
}{
	{
		feature:  "value objects",
		claim:    regexp.MustCompile(`(?i)value[\s_-]*objects?|entity identity`),
		evidence: regexp.MustCompile(`\bValueObject\b`),
	},
	{
		feature:  "JetStream",
		claim:    regexp.MustCompile(`(?i)jet[\s_-]*stream|durable[\s_-]*(consumer|subscription)s?|persistent[\s_-]*(messaging|streams?)`),
		evidence: regexp.MustCompile(`(?i)jetstream`),
	},
	// elasticsearch shipped Index, Search and Delete for one document at a
	// time and advertised the four features below as well. Each evidence
	// pattern asks for the API call or function that would implement the
	// feature, not for a word a comment could contain.
	{
		feature:  "index management",
		claim:    regexp.MustCompile(`(?i)ind(?:ex(?:es)?|ices)[\s_-]*management|ind(?:ex(?:es)?|ices)[\s_-]*(?:mappings?|aliases|templates?|settings)|create[\s_,/-]*(?:and[\s_-]*)?(?:update[\s_,/-]*(?:and[\s_-]*)?)?delete[\s_-]*ind(?:ex(?:es)?|ices)`),
		evidence: regexp.MustCompile(`\.Indices\.`),
	},
	{
		feature:  "index lifecycle management",
		claim:    regexp.MustCompile(`(?i)ind(?:ex(?:es)?|ices)[\s_-]*lifecycle|\bilm\b`),
		evidence: regexp.MustCompile(`(?i)\bilm\b|\.IndexLifecycle|lifecycle[\s_-]*polic`),
	},
	{
		feature:  "query builders",
		claim:    regexp.MustCompile(`(?i)quer(?:y|ies)[\s_-]*builders?|builders?\s+(?:for|of)\s+(?:search\s+)?quer(?:y|ies)|(?:fluent|typed)\s+(?:search\s+)?quer(?:y|ies)`),
		evidence: regexp.MustCompile(`(?i)querybuilder|expression\.NewBuilder|func\s+(?:\(\w+\s+\*?\w+\)\s*)?(?:new)?(?:match|term|bool|range|multimatch)\w*\(`),
	},
	// dynamodb advertised the two features below beside the query builders.
	// Its client takes a region and nothing else, and its repository holds
	// PutItem, GetItem and Query on one table.
	{
		feature:  "endpoint configuration",
		claim:    regexp.MustCompile(`(?i)region\s*/\s*endpoint|(?:custom|override)\s+endpoints?|endpoint[\s_-]*(?:override|url)s?|local\s+dynamodb`),
		evidence: regexp.MustCompile(`(?i)endpoint`),
	},
	{
		feature:  "table management",
		claim:    regexp.MustCompile(`(?i)tables?[\s_-]*(?:operations?|management)|(?:create|delete|update)[\s_-]*tables?`),
		evidence: regexp.MustCompile(`\.(?:Create|Delete|Update|Describe)Table\(`),
	},
	{
		feature:  "bulk operations",
		claim:    regexp.MustCompile(`(?i)\bbulk[\s_-]*(?:operations?|indexing|api|writes?|requests?|inserts?)|batch(?:ed)?[\s_-]*(?:indexing|writes?|inserts?)`),
		evidence: regexp.MustCompile(`(?i)bulk`),
	},
}

func TestCapabilityDescriptionsOnlyClaimShippedFeatures(t *testing.T) {
	checked := 0
	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			sources := capabilitySources(t, provider, name)
			surfaces := map[string]string{
				"capability.yaml": capabilityDescription(t, provider, name),
				"whenToUse":       whenToUse[name],
			}
			if page, ok := websiteCapabilityClaims(t, name); ok {
				surfaces["website page"] = page
			}
			if rows, ok := referenceCapabilityClaims(t, name); ok {
				surfaces["reference pages"] = rows
			}
			for surface, text := range surfaces {
				for _, fc := range featureClaims {
					checked++
					if claim := fc.claim.FindString(text); claim != "" {
						require.Regexp(t, fc.evidence, sources,
							"%s/%s: the %s says %q, but its templates ship no %s",
							provider, name, surface, claim, fc.feature)
					}
				}
			}
		}
	}
	require.NotZero(t, checked, "no descriptions discovered — the test cannot check anything")
}

// The claim patterns must catch the wording that caused #17 and the easy ways
// around a naive pattern, or the test above passes without protecting anything.
func TestFeatureClaimPatternsCatchKnownWording(t *testing.T) {
	for feature, texts := range map[string][]string{
		"value objects": {
			"Domain-Driven Design building blocks (AggregateRoot, ValueObject, DomainEvent)",
			"base types for aggregates, value objects, and domain events",
			"Value-Object base type",
			"entity identity patterns",
		},
		"JetStream": {
			"Lightweight pub/sub, request-reply, JetStream persistent messaging",
			"NATS messaging with Jet-Stream",
			"durable consumers",
			"persistent messaging and at-least-once delivery",
		},
		"index management": {
			"Elasticsearch client with index management and search helpers",
			"Client setup, index management, search query builders",
			"Index-management helpers",
			"create, update and delete indices",
			"index mappings and aliases",
		},
		"index lifecycle management": {
			"Index lifecycle management",
			"index-lifecycle policies",
			"ILM policy setup",
		},
		"query builders": {
			"Search query builders",
			"Query builders",
			"DynamoDB client, table operations, query builders",
			"Search-query-builder helpers for Elasticsearch",
			"query builders for search",
			"builders for search queries",
			"typed search queries",
		},
		"endpoint configuration": {
			"Config for region/endpoint",
			"The endpoint config supports local DynamoDB for development",
			"custom endpoint for local testing",
		},
		"table management": {
			"Table operations",
			"DynamoDB client, table operations, query builders",
			"create tables and delete tables",
			"table management",
		},
		"bulk operations": {
			"Bulk operations",
			"bulk indexing of documents",
			"Bulk API requests",
			"batch indexing",
		},
	} {
		var claim *regexp.Regexp
		for _, fc := range featureClaims {
			if fc.feature == feature {
				claim = fc.claim
			}
		}
		require.NotNil(t, claim, "no claim pattern for %s", feature)
		for _, text := range texts {
			require.Regexp(t, claim, text, "the %s pattern misses a known claim", feature)
		}
	}
}

// capabilitySources returns the concatenated contents of every template a
// capability ships, its partials included, as evidence for what it generates.
func capabilitySources(t *testing.T, provider, name string) string {
	t.Helper()
	root := filepath.Join("..", "..", "providers", provider, "templates", "capabilities", name)
	var b strings.Builder
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// INV-002: a symlink is external to the capability, so it is never evidence.
		if d.Type()&os.ModeSymlink != 0 || d.IsDir() || d.Name() == "capability.yaml" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b.Write(data)
		b.WriteByte('\n')
		return nil
	})
	require.NoError(t, err)
	return b.String()
}

// referenceCapabilityClaims returns what the reference pages say a capability
// ships: its row in the two capabilities matrices and its entry on the
// concepts page. They repeat the capability's description, so a fix to the
// capability's own page leaves them stale unless something checks them.
func referenceCapabilityClaims(t *testing.T, name string) (string, bool) {
	t.Helper()
	var parts []string
	for _, path := range []string{
		filepath.Join("..", "..", "docs", "reference", "capabilities-matrix.md"),
		filepath.Join("..", "..", "website", "src", "content", "docs", "reference", "capabilities-matrix.mdx"),
		filepath.Join("..", "..", "website", "src", "content", "docs", "concepts", "capabilities.mdx"),
	} {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "| `"+name+"` |") {
				parts = append(parts, line)
			}
			if strings.TrimSpace(line) == "### `"+name+"`" {
				for _, next := range lines[i+1:] {
					if strings.TrimSpace(next) != "" {
						parts = append(parts, next)
						break
					}
				}
			}
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// websiteCapabilityClaims returns the parts of a capability's website page that
// state what it ships: the frontmatter description and the "What You Get" list.
// The rest of the page may name a feature to say the capability lacks it.
func websiteCapabilityClaims(t *testing.T, name string) (string, bool) {
	t.Helper()
	path := filepath.Join("..", "..", "website", "src", "content", "docs", "capabilities", name+".mdx")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", false
	}
	require.NoError(t, err)

	var parts []string
	inWhatYouGet := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "description:"):
			parts = append(parts, line)
		case strings.HasPrefix(line, "## "):
			inWhatYouGet = strings.TrimSpace(line) == "## What You Get"
		case inWhatYouGet:
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "\n"), true
}
