package guide

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// capabilityTemplateMap maps capability names to their template file paths
// (relative to templates/capabilities/<capability>/files/).
var capabilityTemplateMap = map[string][]string{
	"http-api":       {"adapter/httphandler/handler.go.tmpl"},
	"mysql":          {"adapter/mysqlrepo/connection.go.tmpl"},
	"postgres":       {"adapter/pgxrepo/connection.go.tmpl"},
	"grpc":           {"adapter/grpchandler/server.go.tmpl"},
	"kafka-consumer": {"adapter/kafkahandler/consumer.go.tmpl"},
	"redis":          {"adapter/redisrepo/connection.go.tmpl"},
	"bff":            {"adapter/bffgateway/gateway.go.tmpl"},
	"ddd":            {"domain/aggregate.go.tmpl", "domain/event.go.tmpl"},
	"graceful":       {"internal/lifecycle/shutdown.go.tmpl"},
	"nats":           {"adapter/natshandler/subscriber.go.tmpl"},
	"elasticsearch":  {"adapter/esrepo/client.go.tmpl"},
	"timeout":        {"adapter/httphandler/timeout.go.tmpl"},
	"bulkhead":       {"platform/resilience/bulkhead.go.tmpl"},
	"oauth2":         {"adapter/httphandler/oauth2.go.tmpl"},
	"encryption":     {"platform/security/encryption.go.tmpl"},
}

// patternLabel returns a human-readable label for a capability pattern.
var patternLabel = map[string]string{
	"http-api":       "HTTP Handler Pattern",
	"mysql":          "MySQL Repository Pattern",
	"postgres":       "PostgreSQL Repository Pattern",
	"grpc":           "gRPC Server Pattern",
	"kafka-consumer": "Kafka Consumer Pattern",
	"redis":          "Redis Repository Pattern",
	"bff":            "BFF Gateway Pattern",
	"ddd":            "DDD Building Blocks",
	"graceful":       "Graceful Shutdown Pattern",
	"nats":           "NATS Messaging Pattern",
	"elasticsearch":  "Elasticsearch Client Pattern",
	"timeout":        "Timeout Middleware Pattern",
	"bulkhead":       "Bulkhead Pattern",
	"oauth2":         "OAuth2 Flow Pattern",
	"encryption":     "Encryption Pattern",
}

// ExtractPatterns reads the installed capabilities' template files from
// opts.TemplateFS and returns them as pattern guidance. In the scaffold layout
// each pattern names the file it becomes and its package clause names that
// file's package; with layers of the project's own neither is known, so the
// source line is left out and the package name stays a placeholder.
func ExtractPatterns(opts GenerateOptions) string {
	if opts.TemplateFS == nil || len(opts.Capabilities) == 0 {
		return ""
	}
	layout := layoutFor(opts)

	var b strings.Builder
	b.WriteString("## Patterns\n\n")
	b.WriteString("Follow these patterns extracted from the project's templates.\n\n")

	found := false
	for _, capName := range opts.Capabilities {
		files, ok := capabilityTemplateMap[capName]
		if !ok {
			continue
		}
		label := patternLabel[capName]
		if label == "" {
			label = capName + " Pattern"
		}

		for _, relPath := range files {
			if writePatternFile(&b, opts.TemplateFS, layout, capName, relPath, label) {
				found = true
			}
		}
	}

	if !found {
		return ""
	}

	return b.String()
}

// writePatternFile writes one capability template as a pattern section and
// reports whether it wrote anything. The file's path and package are named
// only where the project says that file lives.
func writePatternFile(b *strings.Builder, fsys fs.FS, layout *scaffoldLayout, capName, relPath, label string) bool {
	fullPath := path.Join("templates", "capabilities", capName, "files", relPath)
	content, err := fs.ReadFile(fsys, fullPath)
	if err != nil {
		return false // this provider does not ship the Go template
	}

	source := strings.TrimSuffix(relPath, ".tmpl")
	placed := layout
	if layout != nil {
		source = layout.mapper.Map(source)
		if !layout.isPlaced(source) {
			placed = nil
		}
	}
	stripped := strings.TrimSpace(StripTemplateDirectives(resolveArchPaths(string(content), placed)))
	if stripped == "" {
		return false
	}

	fmt.Fprintf(b, "### %s\n\n", label)
	if placed != nil {
		fmt.Fprintf(b, "Source: `%s`\n\n", source)
	}
	b.WriteString("```go\n")
	b.WriteString(stripped)
	b.WriteString("\n```\n\n")
	return true
}

// reArchPath matches {{index .ArchPaths "Key"}}, which templates use for an
// architecture-dependent package name or import path.
var reArchPath = regexp.MustCompile(`\{\{-?\s*index\s+\.ArchPaths\s+"(\w+)"\s*-?\}\}`)

// resolveArchPaths fills in ArchPaths references from the layout, or with a
// <Key> placeholder when there is none. StripTemplateDirectives would
// otherwise delete them and leave "package " with no name.
func resolveArchPaths(content string, layout *scaffoldLayout) string {
	return reArchPath.ReplaceAllStringFunc(content, func(match string) string {
		key := reArchPath.FindStringSubmatch(match)[1]
		if layout != nil {
			if v, ok := layout.archPaths[key]; ok && v != "" {
				return v
			}
		}
		return "<" + key + ">"
	})
}

// reBlockDirective matches {{ if ... }}...{{ end }} and {{ range ... }}...{{ end }} blocks.
var reBlockDirective = regexp.MustCompile(`(?m)^\s*\{\{-?\s*(?:if|else|range|end|block|define|with).*?\}\}\s*\n?`)

// reInlineDirective matches inline template expressions like {{ .ServiceName }}.
var reInlineDirective = regexp.MustCompile(`\{\{-?\s*\.(\w+)\s*-?\}\}`)

// reTemplateFuncCall matches template function calls like {{ printf ... }}.
var reTemplateFuncCall = regexp.MustCompile(`\{\{-?\s*\w+\s+.*?-?\}\}`)

// StripTemplateDirectives removes Go template directives from content,
// leaving clean Go code with placeholders for template variables.
func StripTemplateDirectives(content string) string {
	// Remove block directives (if/else/range/end/with/block/define).
	result := reBlockDirective.ReplaceAllString(content, "")

	// Replace inline variable references with example placeholders.
	result = reInlineDirective.ReplaceAllStringFunc(result, func(match string) string {
		sub := reInlineDirective.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return "<" + sub[1] + ">"
	})

	// Remove remaining template function calls.
	result = reTemplateFuncCall.ReplaceAllString(result, "")

	// Collapse multiple blank lines into at most two.
	reMultiBlank := regexp.MustCompile(`\n{3,}`)
	result = reMultiBlank.ReplaceAllString(result, "\n\n")

	return result
}
