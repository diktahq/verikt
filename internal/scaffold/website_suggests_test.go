package scaffold_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	golangprovider "github.com/diktahq/verikt/providers/golang"
)

const requirementsHeading = "## Requirements & Suggestions"

var (
	suggestsLineRE = regexp.MustCompile(`(?m)^\*\*Suggests:\*\*(.*)$`)
	backtickNameRE = regexp.MustCompile("`([a-z0-9-]+)`")
)

// capability.yaml is the source of suggestions: the wizards and the guides
// read it. Every capability page with a Requirements & Suggestions section
// says what the capability suggests ("none" when nothing), and lists the same
// capabilities as its manifest, or the website promises pairings verikt never
// offers. Pages are written for the Go provider.
func TestWebsiteSuggestsMatchGoManifests(t *testing.T) {
	manifests := loadCapabilityManifests(t, (&golangprovider.GoProvider{}).GetTemplateFS())
	pages, err := filepath.Glob(filepath.Join("..", "..", "website", "src", "content", "docs", "capabilities", "*.mdx"))
	if err != nil || len(pages) == 0 {
		t.Fatalf("no capability pages found: %v", err)
	}
	checked := 0
	for _, page := range pages {
		name := strings.TrimSuffix(filepath.Base(page), ".mdx")
		cm, ok := manifests[name]
		if !ok {
			continue
		}
		data, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte(requirementsHeading)) {
			continue
		}
		checked++
		m := suggestsLineRE.FindSubmatch(data)
		if m == nil {
			t.Errorf("%s.mdx has a %q section with no **Suggests:** line; capability.yaml suggests %v", name, requirementsHeading, suggestedNames(cm))
			continue
		}
		names := backtickNameRE.FindAllSubmatch(m[1], -1)
		onPage := make([]string, 0, len(names))
		for _, n := range names {
			onPage = append(onPage, string(n[1]))
		}
		inManifest := suggestedNames(cm)
		slices.Sort(onPage)
		slices.Sort(inManifest)
		if !slices.Equal(onPage, inManifest) {
			t.Errorf("%s.mdx suggests %v; capability.yaml suggests %v", name, onPage, inManifest)
		}
	}
	if checked < len(pages)/2 {
		t.Fatalf("only %d of %d capability pages have a %q section; page format changed?", checked, len(pages), requirementsHeading)
	}
}

// A page with no Requirements & Suggestions section is skipped above, so a
// capability whose manifest suggests something must have one, or the website
// never mentions the pairings verikt offers with it.
func TestWebsitePagesShowWhatTheirCapabilitySuggests(t *testing.T) {
	manifests := loadCapabilityManifests(t, (&golangprovider.GoProvider{}).GetTemplateFS())
	for name, cm := range manifests {
		if len(cm.Suggests) == 0 {
			continue
		}
		data, err := os.ReadFile(filepath.Join("..", "..", "website", "src", "content", "docs", "capabilities", name+".mdx"))
		if err != nil {
			continue // a capability with no page is a docs gap of its own
		}
		if !bytes.Contains(data, []byte(requirementsHeading)) {
			t.Errorf("%s.mdx has no %q section; capability.yaml suggests %v", name, requirementsHeading, suggestedNames(cm))
		}
	}
}
