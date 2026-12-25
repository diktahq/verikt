package guide

import (
	"cmp"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/scaffold"
)

// CatalogEntry describes a single capability in the catalog.
type CatalogEntry struct {
	Name        string
	Category    string
	Description string
	WhenToUse   string
	Installed   bool
}

// BuildCatalog reads all capability manifests and returns an organized catalog.
func BuildCatalog(templateFS fs.FS, installedCaps []string) ([]CatalogEntry, error) {
	if templateFS == nil {
		return nil, nil
	}

	installedSet := make(map[string]bool, len(installedCaps))
	for _, c := range installedCaps {
		installedSet[c] = true
	}

	capDir := path.Join("templates", "capabilities")
	entries, err := fs.ReadDir(templateFS, capDir)
	if err != nil {
		return nil, fmt.Errorf("read capabilities dir: %w", err)
	}

	catalog := make([]CatalogEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()

		data, err := fs.ReadFile(templateFS, path.Join(capDir, name, "capability.yaml"))
		if err != nil {
			continue
		}
		cm, err := scaffold.ParseCapabilityManifest(data)
		if err != nil {
			continue
		}

		catalog = append(catalog, CatalogEntry{
			Name:        name,
			Category:    cm.Category,
			Description: cm.Description,
			WhenToUse:   cm.WhenToUse,
			Installed:   installedSet[name],
		})
	}

	slices.SortFunc(catalog, func(a, b CatalogEntry) int {
		if c := cmp.Compare(a.Category, b.Category); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})

	return catalog, nil
}

// writeCatalog writes the capability catalog section to the guide.
func writeCatalog(b *strings.Builder, catalog []CatalogEntry, installedCaps []string) {
	if len(catalog) == 0 {
		return
	}

	b.WriteString("## Capability Catalog\n\n")

	// Installed capabilities.
	var installed, available []CatalogEntry
	for _, e := range catalog {
		if e.Installed {
			installed = append(installed, e)
		} else {
			available = append(available, e)
		}
	}

	if len(installed) > 0 {
		b.WriteString("### Installed\n")
		b.WriteString("| Capability | Category | Purpose |\n")
		b.WriteString("|-----------|----------|--------|\n")
		for _, e := range installed {
			purpose := e.WhenToUse
			if purpose == "" {
				purpose = e.Description
			}
			fmt.Fprintf(b, "| %s | %s | %s |\n", e.Name, e.Category, purpose)
		}
		b.WriteString("\n")
	}

	if len(available) > 0 {
		b.WriteString("### Available (not installed)\n")
		b.WriteString("| Capability | Category | When to Consider |\n")
		b.WriteString("|-----------|----------|------------------|\n")
		for _, e := range available {
			when := e.WhenToUse
			if when == "" {
				when = e.Description
			}
			fmt.Fprintf(b, "| %s | %s | %s |\n", e.Name, e.Category, when)
		}
		b.WriteString("\n")
	}

}

// smartSuggestions says which capability a project that has others probably needs.
var smartSuggestions = []struct{ have, need, why string }{
	{"Any transport (http-api, grpc, kafka-consumer)", "platform", "Production services need config, logging, and lifecycle management"},
	{"http-api", "health", "Health endpoints enable orchestrator readiness probes"},
	{"http-api", "request-id", "Request ID propagation enables end-to-end request tracing"},
	{"http-api", "validation", "APIs need input validation for reliability"},
	{"http-api serving browsers", "cors", "Browser-facing APIs require CORS headers"},
	{"http-api, grpc", "graceful", "Clean shutdown prevents request drops during deploys"},
	{"http-api, grpc, kafka-consumer", "observability", "Production visibility beyond logs"},
	{"postgres, mysql", "uuid", "UUIDv7 provides database-friendly primary keys without index fragmentation"},
	{"postgres, mysql", "migrations", "Database schema changes should be versioned and reproducible"},
	{"http-client", "circuit-breaker", "Circuit breakers prevent cascade failures from flaky external services"},
	{"http-client", "retry", "Retry with backoff handles transient failures gracefully"},
	{"event-bus", "outbox", "Transactional outbox prevents event loss on process crash"},
	{"Any write operation that can be retried", "idempotency", "Idempotency keys prevent duplicate side effects"},
}

// writeSmartSuggestions writes the "if you have X, you probably need Y" table.
// This is always included — it's the highest-value content for AI agents.
//
// A capability that templates do not hold is left out: verikt cannot add it, and a
// TypeScript project was told to add one that only Go has. templates may be nil.
func writeSmartSuggestions(b *strings.Builder, templates fs.FS) {
	b.WriteString("## Smart Suggestions\n\n")
	b.WriteString("When you have certain capabilities, you almost certainly need others:\n\n")
	b.WriteString("| If You Have | You Probably Need | Why |\n")
	b.WriteString("|-------------|------------------|-----|\n")
	for _, s := range smartSuggestions {
		if templates != nil {
			if _, err := fs.Stat(templates, path.Join("templates", "capabilities", s.need)); err != nil {
				continue
			}
		}
		fmt.Fprintf(b, "| %s | **%s** | %s |\n", s.have, s.need, s.why)
	}
	b.WriteString("\n")
}

// writeCriticalInteractionWarnings writes dangerous capability combinations with severity tiers.
// 🔴 MUST = implement this or you will have a production incident.
// 🟡 SHOULD = implement this for production readiness.
// These are always included regardless of installed capabilities.
func writeCriticalInteractionWarnings(b *strings.Builder) {
	b.WriteString("## Interaction Warnings\n\n")
	b.WriteString("Severity: 🔴 MUST implement (production incident risk) · 🟡 SHOULD implement (production readiness)\n\n")

	// 🔴 MUST — skipping these causes data loss, duplicates, or security breaches.
	b.WriteString("### 🔴 MUST\n\n")
	b.WriteString("- **retry without idempotency** → Retrying non-idempotent operations (payments, order creation) causes DUPLICATE operations. Always pair retry with idempotency.\n")
	b.WriteString("- **event-bus without outbox** → If your process crashes between committing to DB and publishing the event, the event is LOST. Transactional outbox guarantees delivery.\n")
	b.WriteString("- **http-client without circuit-breaker** → A slow/failing external service will exhaust your connection pool and cascade failure to YOUR callers.\n")
	b.WriteString("- **multi-tenant without auth** → Tenant ID from headers without JWT/auth verification means any caller can impersonate any tenant.\n")
	b.WriteString("- **financial operation without audit-log** → Payments, refunds, and order mutations must have an append-only audit trail for compliance and dispute resolution.\n")
	b.WriteString("\n")

	// 🟡 SHOULD — skipping these creates operational blind spots or reliability gaps.
	b.WriteString("### 🟡 SHOULD\n\n")
	b.WriteString("- **http-api without health** → Production APIs behind load balancers or Kubernetes MUST have /healthz and /readyz endpoints.\n")
	b.WriteString("- **postgres without uuid** → Auto-increment IDs leak business data. Random UUIDs fragment B-tree indexes. Use UUIDv7 (time-sortable).\n")
	b.WriteString("- **kafka-consumer without graceful shutdown** → Ungraceful shutdown causes rebalancing storms and duplicate processing.\n")
	b.WriteString("- **any service without observability** → Logs alone do not show request rates, latency or where a request spent its time. Add at minimum: request-id + structured logging.\n")
	b.WriteString("- **external call without timeout** → Without context deadlines, a hung external call blocks your goroutine forever and exhausts your connection pool under load.\n")
	b.WriteString("\n")
}

// writeDesignQuestions writes prompts that trigger architectural reasoning.
func writeDesignQuestions(b *strings.Builder) {
	b.WriteString("## Design Questions\n\n")
	b.WriteString("When designing a new feature or service, ask yourself:\n\n")
	b.WriteString("1. **Does this feature call an external service?** → You need http-client + circuit-breaker + retry. If the call mutates state, add idempotency.\n")
	b.WriteString("2. **Does this feature write data that must not be duplicated?** → Add idempotency keys to the endpoint.\n")
	b.WriteString("3. **Does this feature serve public/browser traffic?** → Add rate-limiting + cors + auth.\n")
	b.WriteString("4. **Does this feature handle sensitive data or financial operations?** → Add audit-log.\n")
	b.WriteString("5. **Does this feature run as a background job or consumer?** → Ensure graceful shutdown handles in-flight work. Add health checks.\n")
	b.WriteString("6. **Is this a multi-tenant application?** → Every query must be scoped by tenant. Every endpoint must validate tenant ownership via authenticated identity (not just a header).\n")
	b.WriteString("7. **Will this be deployed to Kubernetes or behind a load balancer?** → Add health + readiness endpoints.\n")
	b.WriteString("8. **Does this feature publish domain events?** → Use outbox pattern if events must be reliable.\n")
	b.WriteString("9. **Does this feature persist data?** → Use UUIDv7 for primary keys. Add database migrations. Use transactions for multi-table writes.\n")
	b.WriteString("10. **Does the implementation order matter?** → Persist before calling external services (safer crash recovery). Or use saga/outbox for distributed operations.\n")
	b.WriteString("\n")
}

// writeWarnings writes context-specific capability interaction warnings based on installed caps.
// Uses the same 🔴/🟡 severity format as writeCriticalInteractionWarnings.
func writeWarnings(b *strings.Builder, installedCaps []string, overrides config.SeverityOverrides) {
	warnings := scaffold.CapabilityWarnings(installedCaps)
	if len(warnings) == 0 {
		return
	}

	var must, should []scaffold.CapabilityWarning
	for _, w := range warnings {
		if w.Critical {
			must = append(must, w)
		} else {
			should = append(should, w)
		}
	}

	b.WriteString("## Your Stack: Specific Warnings\n\n")
	b.WriteString("Based on your installed capabilities:\n\n")
	if len(must) > 0 {
		b.WriteString("### 🔴 MUST\n\n")
		for _, w := range must {
			fmt.Fprintf(b, "- %s\n", w.Message)
			writeOverrideLines(b, overrides, w.Key)
		}
		b.WriteString("\n")
	}
	if len(should) > 0 {
		b.WriteString("### 🟡 SHOULD\n\n")
		for _, w := range should {
			fmt.Fprintf(b, "- %s\n", w.Message)
			writeOverrideLines(b, overrides, w.Key)
		}
		b.WriteString("\n")
	}
}

// writeOverrideLines appends compact path-qualified severity lines under a warning.
// Each line shows: severity icon + "in `<glob>`" + " — " + reason.
// Only emits lines when the override key has entries in overrides.
func writeOverrideLines(b *strings.Builder, overrides config.SeverityOverrides, key string) {
	entries, ok := overrides[key]
	if !ok || len(entries) == 0 {
		return
	}
	for _, e := range entries {
		icon := severityIcon(e.Severity)
		if len(e.Paths) == 0 {
			fmt.Fprintf(b, "  - %s (all paths) — %s\n", icon, e.Reason)
		} else {
			for _, p := range e.Paths {
				fmt.Fprintf(b, "  - %s in `%s` — %s\n", icon, p, e.Reason)
			}
		}
	}
}

// severityIcon returns the emoji icon for a severity level.
func severityIcon(severity string) string {
	switch severity {
	case "must":
		return "🔴 MUST"
	case "should":
		return "🟡 SHOULD"
	case "ignore":
		return "⚪ IGNORE"
	default:
		return severity
	}
}

// guideSuggestions returns what the installed capabilities' manifests
// suggest. A manifest that cannot be read is reported to opts.Notices and the
// suggestions are left out: the guide is still worth writing without them.
func guideSuggestions(opts GenerateOptions) []scaffold.Suggestion {
	suggestions, err := scaffold.ComputeSuggestions(opts.TemplateFS, opts.Capabilities)
	if err != nil {
		if opts.Notices != nil {
			// A notice that cannot be written has nowhere else to go; the guide
			// is still written without the suggestions.
			_, _ = fmt.Fprintf(opts.Notices, "verikt guide: capability suggestions left out: %v\n", err)
		}
		return nil
	}
	return suggestions
}

// writeSuggestions writes architecture suggestions to the guide.
func writeSuggestions(b *strings.Builder, suggestions []scaffold.Suggestion) {
	if len(suggestions) > 5 {
		suggestions = suggestions[:5]
	}
	if len(suggestions) == 0 {
		return
	}

	b.WriteString("## Architecture Suggestions\n\n")
	for i, s := range suggestions {
		fmt.Fprintf(b, "%d. **Add %s** — %s\n", i+1, s.Capability, s.Reason)
	}
	b.WriteString("\n")
}
