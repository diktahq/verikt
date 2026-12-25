package guide

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/treewalk"
	"github.com/stretchr/testify/assert"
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

	checked := 0
	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			guidance, ok := whenToUse[name]
			if !ok || !pipelineClaim.MatchString(guidance) {
				continue
			}

			checked++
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
	require.NotZero(t, checked, "no whenToUse entry claims a pipeline; did the wording or the pattern change?")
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
	err := treewalk.Walk(root, func(path string, d os.DirEntry, err error) error {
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
		claim:    regexp.MustCompile(`(?i)ind(?:ex(?:es)?|ices)[\s_-]*(?:management|creation|crud|setup)|ind(?:ex(?:es)?|ices)[\s_-]*(?:mappings?|aliases|templates?)|(?:manage|create)\s+ind(?:ex(?:es)?|ices)|create[\s_,/-]*(?:and[\s_-]*)?(?:update[\s_,/-]*(?:and[\s_-]*)?)?delete[\s_-]*ind(?:ex(?:es)?|ices)`),
		evidence: regexp.MustCompile(`\.Indices\.`),
	},
	{
		feature:  "index lifecycle management",
		claim:    regexp.MustCompile(`(?i)ind(?:ex(?:es)?|ices)[\s_-]*lifecycle|\bilm\b|lifecycle[\s_-]*polic(?:y|ies)`),
		evidence: regexp.MustCompile(`(?i)\bilm\b|\.IndexLifecycle|lifecycle[\s_-]*polic`),
	},
	{
		feature: "query builders",
		claim:   regexp.MustCompile(`(?i)quer(?:y|ies)[\s_-]*(?:builders?|building|construction)|builders?\s+(?:for|of)\s+(?:search\s+)?quer(?:y|ies)|builds?\s+(?:search\s+)?quer(?:y|ies)|typed\s+search\s+quer(?:y|ies)|query\s+dsl\s+builders?`),
		// A call site or type, never the word "builder": squirrel once passed
		// on the strength of its package being named querybuilder.
		// TypeScript's Drizzle client is itself a typed SQL query builder.
		evidence: regexp.MustCompile(`StatementBuilder|expression\.NewBuilder|func\s+(?:\(\w+\s+\*?\w+\)\s*)?(?:new)?(?:match|term|bool|range|multimatch)\w*\(|from 'drizzle-orm/`),
	},
	// dynamodb advertised the two features below beside the query builders.
	// Its client takes a region and nothing else, and its repository holds
	// PutItem, GetItem and Query on one table.
	{
		feature:  "endpoint configuration",
		claim:    regexp.MustCompile(`(?i)region\s*(?:/|and)\s*endpoint|(?:configurable|custom|override)\s+endpoints?|endpoint[\s_-]*(?:override|url)s?|(?:local\s+dynamodb|dynamodb\s+local)`),
		evidence: regexp.MustCompile(`BaseEndpoint|EndpointResolver|WithEndpoint|EndpointURL`),
	},
	{
		feature:  "table management",
		claim:    regexp.MustCompile(`(?i)tables?[\s_-]*(?:operations?|management|creation|setup)|manage\s+tables|tables?\s+helpers`),
		evidence: regexp.MustCompile(`\.(?:Create|Delete|Update)Table\(`),
	},
	{
		feature:  "bulk operations",
		claim:    regexp.MustCompile(`(?i)\bbulk[\s_-]*(?:operations?|indexing|index|ingest|load|api|writes?|requests?|inserts?)|batch[\s_-]*indexing`),
		evidence: regexp.MustCompile(`(?i)\.Bulk\w*\(|BulkIndexer|\besutil\b|BatchWriteItem|InsertMany|CopyFrom`),
	},
	// whenToUse sent agents to elasticsearch for log analytics. Reading logs
	// back means aggregations, which Search does not return.
	{
		feature:  "log analytics",
		claim:    regexp.MustCompile(`(?i)log[\s_-]*analytics`),
		evidence: regexp.MustCompile(`\.Aggregations|"aggs"`),
	},
	// Go observability was described as "OpenTelemetry tracing and Prometheus
	// metrics" on 27 surfaces while it shipped Prometheus only; the OTel SDK
	// setup lives in platform. TypeScript observability is the reverse: OTel
	// tracing and no metrics. The evidence is the SDK setup, not a word.
	{
		feature: "OpenTelemetry tracing",
		claim:   regexp.MustCompile(`(?i)open[\s_-]*telemetry|\botel\b|\botlp\b|distributed[\s_-]*tracing`),
		// SDK setup, or instrumentation wired into the code it ships (http-api
		// mounts otelhttp middleware; it records spans for whatever provider
		// platform installs).
		evidence: regexp.MustCompile(`go\.opentelemetry\.io/otel/sdk/trace|otel\.SetTracerProvider|otlptrace|otelhttp\.New|otelgrpc\.New|@opentelemetry/sdk-node|@opentelemetry/exporter-trace-`),
	},
	{
		feature:  "Prometheus metrics",
		claim:    regexp.MustCompile(`(?i)\bprometheus\b`),
		evidence: regexp.MustCompile(`github\.com/prometheus/client_golang|prom-client`),
	},
	// "metrics" alone is too common a word to read as a claim; beside tracing
	// or telemetry it promises exported application metrics.
	{
		feature:  "exported metrics",
		claim:    regexp.MustCompile(`(?i)(?:tracing|telemetry|\botel\b)[^.\n|]{0,40}\bmetrics?\b|\bmetrics?\b[^.\n|]{0,40}(?:tracing|telemetry|\botel\b)`),
		evidence: regexp.MustCompile(`prometheus\.New|promhttp\.Handler|sdkmetric\.NewMeterProvider|otlpmetric|PeriodicExportingMetricReader|prom-client`),
	},
	// Removed from the capability pages and matrices in the audit's second
	// pass; each was a promise the templates never kept.
	{
		feature:  "repository scaffold",
		claim:    regexp.MustCompile(`(?i)repository[\s_-]*scaffold`),
		evidence: regexp.MustCompile(`type \w*Repository struct|class \w*Repository\b`),
	},
	{
		feature: "base CRUD implementation",
		claim:   regexp.MustCompile(`(?i)base[\s_-]*CRUD|base implementation covering|common CRUD operations`),
		// A concrete write, not an abstract signature.
		evidence: regexp.MustCompile(`ExecContext\(ctx, "(?:INSERT|UPDATE|DELETE)|\.(?:create|update|delete)\(\{`),
	},
	{
		feature: "drain on shutdown",
		claim:   regexp.MustCompile(`(?i)graceful[\s_-]*(?:drain|shutdown with drain)|drains? (?:in-flight|pending) messages`),
		// A drain waits for in-flight work after shutdown starts: a wait that
		// follows the context's end. A WaitGroup used to fan out is not one.
		evidence: regexp.MustCompile(`(?i)\bdrain\w*\(|(?s)<-ctx\.Done\(\)[^}]{0,200}\bwg\.Wait\(\)`),
	},
	{
		feature:  "authorization server",
		claim:    regexp.MustCompile(`(?i)authori[sz]ation[\s_-]*server`),
		evidence: regexp.MustCompile(`HandleFunc\("/(?:oauth2?/)?(?:token|authorize)"|\.post\('/(?:oauth2?/)?token'`),
	},
	{
		feature:  "circuit breaker on by default",
		claim:    regexp.MustCompile(`(?i)circuit[\s_-]*breaker[^.\n|]{0,20}built[\s_-]*in|built[\s_-]*in[^.\n|]{0,20}circuit[\s_-]*breaker`),
		evidence: regexp.MustCompile(`circuitBreaker:\s+newCircuitBreaker`),
	},
	{
		feature:  "token bucket",
		claim:    regexp.MustCompile(`(?i)token[\s_-]*bucket`),
		evidence: regexp.MustCompile(`rate\.NewLimiter|refill`),
	},
	{
		feature:  "interval scheduling",
		claim:    regexp.MustCompile(`(?i)interval[\s_-]*based|fixed[\s_-]*interval`),
		evidence: regexp.MustCompile(`time\.NewTicker|setInterval\(`),
	},
	{
		feature:  "migration runner",
		claim:    regexp.MustCompile(`(?i)client singleton, migrations|migration runner`),
		evidence: regexp.MustCompile(`migrate\.New|prisma migrate deploy|drizzle-kit migrate|migrate\(db`),
	},
}

// The capability pages are written for the Go provider, like the reference
// pages. Holding them against a TypeScript capability that shares the name
// fails the day Go documents a feature TypeScript lacks.
func TestWebsiteClaimsBelongToTheGoProviderOnly(t *testing.T) {
	_, ok := websiteCapabilityClaims(t, "golang", "postgres")
	require.True(t, ok, "postgres is a Go capability with a website page")
	for name := range providerCapabilities(t, "typescript") {
		_, ok := websiteCapabilityClaims(t, "typescript", name)
		require.False(t, ok, "%s: the website pages must not be read against typescript templates", name)
	}
}

// The matrix pages and the Go matrix.go describe the Go provider; the concepts
// page puts each language's variant in its own tab. Each provider is held to
// its own tab and its own matrix.go, never to the other language's text: Go's
// mysql tab promises a repository scaffold TypeScript's does not.
func TestReferenceClaimsAreReadPerProvider(t *testing.T) {
	goClaims, ok := referenceCapabilityClaims(t, "golang", "mysql")
	require.True(t, ok, "mysql is a Go capability with reference entries")
	require.Contains(t, goClaims, "Uses `database/sql`")
	require.NotContains(t, goClaims, "PrismaClient singleton", "the TypeScript tab")

	tsClaims, ok := referenceCapabilityClaims(t, "typescript", "mysql")
	require.True(t, ok, "mysql has a TypeScript tab on the concepts page")
	require.Contains(t, tsClaims, "PrismaClient singleton")
	require.NotContains(t, tsClaims, "Uses `database/sql`", "the Go tab")
	require.NotContains(t, tsClaims, "| `mysql` |", "the matrix rows describe Go")
}

// A TypeScript reason is shown only to TypeScript projects, so it is held to
// the TypeScript templates, not the Go ones.
func TestSuggestionReasonsAreReadPerProvider(t *testing.T) {
	require.Contains(t, suggestionReasonClaims(t, "typescript", "platform"), "pino")
	require.NotContains(t, suggestionReasonClaims(t, "golang", "platform"), "pino")
}

func TestCapabilityDescriptionsOnlyClaimShippedFeatures(t *testing.T) {
	read := map[string]int{}
	for _, provider := range []string{"golang", "typescript"} {
		for name := range providerCapabilities(t, provider) {
			sources := capabilitySources(t, provider, name)
			surfaces := map[string]string{
				"capability.yaml": capabilityDescription(t, provider, name),
				// Shared text: every provider that ships the capability gets it.
				"whenToUse":             whenToUse[name],
				"guide's static tables": guideStaticClaims(name),
				// A provider's wizard and guide read only its own manifests.
				"suggestion reasons": suggestionReasonClaims(t, provider, name),
			}
			if page, ok := websiteCapabilityClaims(t, provider, name); ok {
				surfaces["website page"] = page
			}
			if rows, ok := referenceCapabilityClaims(t, provider, name); ok {
				surfaces["reference pages"] = rows
			}
			for surface, text := range surfaces {
				if strings.TrimSpace(text) != "" {
					read[surface]++
				}
				for _, fc := range featureClaims {
					if claim := fc.claim.FindString(text); claim != "" && !fc.evidence.MatchString(sources) {
						t.Errorf("%s/%s: the %s says %q, but its templates ship no %s",
							provider, name, surface, claim, fc.feature)
					}
				}
			}
		}
	}
	// A surface whose format changed reads as empty for every capability and
	// would pass unchecked; each must hold text for at least one capability.
	for _, surface := range []string{"capability.yaml", "whenToUse", "guide's static tables", "suggestion reasons", "website page", "reference pages"} {
		assert.NotZero(t, read[surface], "no capability has text on its %s; did the format change?", surface)
	}
}

// The claim patterns must catch the wording that caused #17 and the easy ways
// around a naive pattern, or the test above passes without protecting anything.
func TestFeatureClaimPatternsCatchKnownWording(t *testing.T) {
	for feature, texts := range map[string][]string{
		"repository scaffold":           {"Connection pool, health checks, repository scaffold"},
		"base CRUD implementation":      {"Repository interface, base CRUD", "a base implementation covering common CRUD operations"},
		"drain on shutdown":             {"Consumer group, handler pattern, graceful drain", "graceful shutdown with drain"},
		"authorization server":          {"serve as an authorization server for machine-to-machine flows"},
		"circuit breaker on by default": {"HTTP client with retry, timeout, and a circuit breaker built in", "a built-in circuit breaker"},
		"token bucket":                  {"Token bucket limiter, per-client-IP limits"},
		"interval scheduling":           {"Interval-based scheduler", "Fixed-interval scheduler"},
		"migration runner":              {"PostgreSQL via Prisma ORM or Drizzle — schema, client singleton, migrations", "Migration runner, version tracking"},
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
			"manage indices",
			"create indexes",
			"index creation and deletion",
			"index CRUD",
		},
		"index lifecycle management": {
			"Index lifecycle management",
			"index-lifecycle policies",
			"ILM policy setup",
			"lifecycle policies for indices",
		},
		"query builders": {
			"Search query builders",
			"Query builders",
			"DynamoDB client, table operations, query builders",
			"Search-query-builder helpers for Elasticsearch",
			"query builders for search",
			"builders for search queries",
			"typed search queries",
			"query building helpers",
			"builds search queries",
			"query DSL builder",
			"Fluent query construction",
		},
		"endpoint configuration": {
			"Config for region/endpoint",
			"The endpoint config supports local DynamoDB for development",
			"custom endpoint for local testing",
			"DynamoDB Local",
			"region and endpoint settings",
			"configurable endpoint",
		},
		"table management": {
			"Table operations",
			"DynamoDB client, table operations, query builders",
			"table management",
			"table creation",
			"table setup",
			"manage tables",
			"table helpers",
		},
		"bulk operations": {
			"Bulk operations",
			"bulk indexing of documents",
			"Bulk API requests",
			"batch indexing",
			"bulk ingest",
			"bulk-load documents",
			"bulk-index",
		},
		"log analytics": {
			"Full-text search, log analytics, document indexing",
			"Log-analytics workloads",
		},
		"OpenTelemetry tracing": {
			"OpenTelemetry tracing and Prometheus metrics",
			"Trace S3 operations with OpenTelemetry.",
			"Distributed tracing and metrics for production debugging",
			"OTel spans for every handler",
			"exports OTLP traces",
			"Open Telemetry setup",
		},
		"Prometheus metrics": {
			"OpenTelemetry tracing and Prometheus metrics",
			"a Prometheus /metrics endpoint",
		},
		"exported metrics": {
			"OpenTelemetry tracing and metrics — auto-instrumented",
			"Distributed tracing and metrics for production debugging",
			"distributed tracing and structured metrics",
			"metrics and tracing",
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

// Wording that describes other capabilities truthfully must not read as a claim.
// These are real or plausible descriptions of migrations, sqlc, outbox, kafka,
// rate-limiting and redis, whose templates hold none of the evidence.
func TestFeatureClaimPatternsIgnoreOtherCapabilitiesWording(t *testing.T) {
	for _, text := range []string{
		"create tables via migrations",
		"SQL stubs to create table",
		"Batch processing, retry tracking, outbox SQL migration",
		"batch writes to Kafka",
		"Kafka batch insert",
		"typed query results",
		"index settings in config",
		"per-endpoint configuration",
		"Per-endpoint rate limits",
	} {
		for _, fc := range featureClaims {
			require.NotRegexp(t, fc.claim, text, "the %s pattern flags %q, which is not a claim about that feature", fc.feature, text)
		}
	}
}

// capabilitySources returns the code of every template a capability ships,
// its partials included, as evidence for what it generates. Comments and test
// templates are left out: "// OpenTelemetry tracing" above Prometheus code, or
// a mock in a _test.go.tmpl, is not a shipped feature.
func capabilitySources(t *testing.T, provider, name string) string {
	t.Helper()
	return templateEvidence(t, filepath.Join("..", "..", "providers", provider, "templates", "capabilities", name))
}

var (
	blockCommentRE = regexp.MustCompile(`(?s)/\*.*?\*/`)
	// A // comment, but not the // of a URL scheme such as https://.
	lineCommentRE = regexp.MustCompile(`(?m)(^|[^:])//.*$`)
)

func isTestTemplate(name string) bool {
	for _, suffix := range []string{"_test.go.tmpl", ".test.ts.tmpl", ".spec.ts.tmpl"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func templateEvidence(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := treewalk.Walk(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// INV-002: a symlink is external to the capability, so it is never evidence.
		if d.Type()&os.ModeSymlink != 0 || d.IsDir() || d.Name() == "capability.yaml" || isTestTemplate(d.Name()) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		code := string(data)
		if strings.HasSuffix(d.Name(), ".go.tmpl") || strings.HasSuffix(d.Name(), ".ts.tmpl") {
			code = lineCommentRE.ReplaceAllString(blockCommentRE.ReplaceAllString(code, ""), "$1")
		}
		b.WriteString(code)
		b.WriteByte('\n')
		return nil
	})
	require.NoError(t, err)
	return b.String()
}

func TestTemplateEvidenceIgnoresCommentsAndTestTemplates(t *testing.T) {
	root := t.TempDir()
	write := func(name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(body), 0o600))
	}
	write("metrics.go.tmpl", "package observability\n// go.opentelemetry.io/otel/sdk/trace\n/* otel.SetTracerProvider */\nconst url = \"https://prom\" // trailing\n")
	write("tracing_test.go.tmpl", "import \"go.opentelemetry.io/otel/sdk/trace\"\n")
	write("tracing.test.ts.tmpl", "import { NodeSDK } from '@opentelemetry/sdk-node'\n")

	got := templateEvidence(t, root)
	require.NotContains(t, got, "opentelemetry")
	require.NotContains(t, got, "SetTracerProvider")
	require.NotContains(t, got, "trailing")
	require.Contains(t, got, `"https://prom"`, "a URL in a string is code, not a comment")
}

// referenceCapabilityClaims returns what the reference pages say a capability
// ships: its row in the two capabilities matrices and its entry on the
// concepts page. They repeat the capability's description, so a fix to the
// capability's own page leaves them stale unless something checks them.
func referenceCapabilityClaims(t *testing.T, provider, name string) (string, bool) {
	t.Helper()
	tabLabel := map[string]string{"golang": "Go", "typescript": "TypeScript"}[provider]
	docs := filepath.Join("..", "..", "website", "src", "content", "docs")
	var parts []string
	if provider == "golang" {
		for _, path := range []string{
			filepath.Join("..", "..", "docs", "reference", "capabilities-matrix.md"),
			filepath.Join(docs, "reference", "capabilities-matrix.mdx"),
		} {
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "| `"+name+"` |") {
					parts = append(parts, line)
				}
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(docs, "concepts", "capabilities.mdx"))
	require.NoError(t, err)
	parts = append(parts, conceptsEntry(string(data), name, tabLabel)...)

	// The wizard and the guide read this description from matrix.go.
	matrix, err := os.ReadFile(filepath.Join("..", "..", "providers", provider, "matrix.go"))
	require.NoError(t, err)
	for _, line := range strings.Split(string(matrix), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), `"`+name+`":`) && strings.Contains(line, "Description:") {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "\n"), len(parts) > 0
}

// conceptsEntry returns a capability's entry on the concepts page, up to the
// next heading: the lines outside tabs, which every provider that ships the
// capability must live up to, and the lines of the tab labelled tabLabel. An
// entry whose providers differ belongs in tabs; untabbed text that holds for
// Go but not TypeScript is what let a token bucket reach the TypeScript docs.
func conceptsEntry(page, name, tabLabel string) []string {
	lines := strings.Split(page, "\n")
	var parts []string
	for i, line := range lines {
		if strings.TrimSpace(line) != "### `"+name+"`" {
			continue
		}
		inTabs, inOwnTab := false, false
		for _, next := range lines[i+1:] {
			trimmed := strings.TrimSpace(next)
			if strings.HasPrefix(next, "#") {
				break
			}
			switch {
			case strings.HasPrefix(trimmed, "<Tabs"):
				inTabs = true
			case strings.HasPrefix(trimmed, "</Tabs"):
				inTabs = false
			case strings.HasPrefix(trimmed, "<TabItem"):
				inOwnTab = strings.Contains(trimmed, `label="`+tabLabel+`"`)
			case strings.HasPrefix(trimmed, "</TabItem"):
				inOwnTab = false
			case trimmed == "":
			case inTabs && inOwnTab, !inTabs:
				parts = append(parts, next)
			}
		}
	}
	return parts
}

// websiteCapabilityClaims returns the parts of a capability's website page that
// state what it ships: the frontmatter description, the opening paragraph and
// the "What You Get" list, plus what any other page's card for it says. The
// rest of a page may name a feature to say the capability lacks it. The pages
// describe the Go provider.
func websiteCapabilityClaims(t *testing.T, provider, name string) (string, bool) {
	t.Helper()
	if provider != "golang" {
		return "", false
	}
	dir := filepath.Join("..", "..", "website", "src", "content", "docs", "capabilities")
	data, err := os.ReadFile(filepath.Join(dir, name+".mdx"))
	if os.IsNotExist(err) {
		return "", false
	}
	require.NoError(t, err)

	var parts []string
	section, seenIntro := "", false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "description:"):
			parts = append(parts, line)
		case strings.HasPrefix(line, "## "):
			section = strings.TrimSpace(line)
		case section == "## What You Get":
			parts = append(parts, line)
		case section == "" && !seenIntro && strings.HasPrefix(line, "`"+name+"`"):
			parts = append(parts, line)
			seenIntro = true
		}
	}
	parts = append(parts, websiteCards(t, dir, name)...)
	return strings.Join(parts, "\n"), true
}

// websiteCards returns the text of every <Card title="name"> on the capability
// pages: s3's page told readers observability traces S3 calls with OpenTelemetry.
func websiteCards(t *testing.T, dir, name string) []string {
	t.Helper()
	pages, err := filepath.Glob(filepath.Join(dir, "*.mdx"))
	require.NoError(t, err)
	cardRE := regexp.MustCompile(`<Card title="` + regexp.QuoteMeta(name) + `"[^>]*>([^<]*)</Card>`)
	var cards []string
	for _, page := range pages {
		data, err := os.ReadFile(page)
		require.NoError(t, err)
		for _, m := range cardRE.FindAllStringSubmatch(string(data), -1) {
			cards = append(cards, filepath.Base(page)+": "+m[1])
		}
	}
	return cards
}

// guideStaticClaims returns what the guide's fixed tables say about name: the
// Smart Suggestions rows that recommend it and the interaction warnings about
// leaving it out. They reach every project whatever its language.
func guideStaticClaims(name string) string {
	var b strings.Builder
	writeSmartSuggestions(&b)
	writeCriticalInteractionWarnings(&b)
	var parts []string
	for _, line := range strings.Split(b.String(), "\n") {
		if strings.Contains(line, "| **"+name+"** |") || strings.Contains(line, "without "+name+"**") {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "\n")
}

// suggestionReasonClaims returns every reason provider's capability.yaml
// files give for suggesting name. The wizard shows it beside name.
func suggestionReasonClaims(t *testing.T, provider, name string) string {
	t.Helper()
	var parts []string
	for capName := range providerCapabilities(t, provider) {
		path := filepath.Join("..", "..", "providers", provider, "templates", "capabilities", capName, "capability.yaml")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var manifest struct {
			Suggests []yaml.Node `yaml:"suggests"`
		}
		require.NoError(t, yaml.Unmarshal(data, &manifest))
		for _, n := range manifest.Suggests {
			var entry struct {
				Capability string `yaml:"capability"`
				Reason     string `yaml:"reason"`
			}
			if n.Kind == yaml.MappingNode && n.Decode(&entry) == nil && entry.Capability == name {
				parts = append(parts, capName+": "+entry.Reason)
			}
		}
	}
	return strings.Join(parts, "\n")
}
