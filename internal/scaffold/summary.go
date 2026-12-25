package scaffold

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// CapabilityCategories are the categories a capability.yaml can name, in the
// order the docs and the project summary list them.
var CapabilityCategories = []string{
	"platform", "transport", "data", "resilience", "patterns", "security",
	"observability", "frontend", "quality", "infrastructure",
}

// WriteCompositionTable writes what a project is made of as a Markdown table:
// its architecture, its language and its capabilities by category. The texts
// come from the manifests beside the templates, so they cannot say something
// else than the wizard, the guide and the docs do.
func WriteCompositionTable(b *strings.Builder, templateFS fs.FS, architecture, languageRow string, capabilities []string) error {
	data, err := fs.ReadFile(templateFS, path.Join("templates", "architectures", architecture, "manifest.yaml"))
	if err != nil {
		return fmt.Errorf("read architecture manifest %q: %w", architecture, err)
	}
	manifest, err := ParseManifest(data)
	if err != nil {
		return fmt.Errorf("parse architecture manifest %q: %w", architecture, err)
	}
	rows := map[string][]string{}
	for _, name := range capabilities {
		data, err := fs.ReadFile(templateFS, path.Join("templates", "capabilities", name, "capability.yaml"))
		if err != nil {
			return fmt.Errorf("read capability manifest %q: %w", name, err)
		}
		capability, err := ParseCapabilityManifest(data)
		if err != nil {
			return fmt.Errorf("capability %q: %w", name, err)
		}
		if !slices.Contains(CapabilityCategories, capability.Category) {
			return fmt.Errorf("capability %q: unknown category %q", name, capability.Category)
		}
		rows[capability.Category] = append(rows[capability.Category], capability.Title+" | "+capability.Description)
	}

	b.WriteString("| Category | Pattern | Description |\n")
	b.WriteString("|----------|---------|-------------|\n")
	fmt.Fprintf(b, "| **Architecture** | %s | %s |\n", manifest.Title, manifest.Description)
	fmt.Fprintf(b, "| **Language** | %s |\n", languageRow)
	for _, category := range CapabilityCategories {
		for _, row := range rows[category] {
			fmt.Fprintf(b, "| **%s** | %s |\n", strings.ToUpper(category[:1])+category[1:], row)
		}
	}
	return nil
}
