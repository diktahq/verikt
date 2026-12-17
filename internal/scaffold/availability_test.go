package scaffold_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/scaffold"
	typescriptprovider "github.com/diktahq/verikt/providers/typescript"
)

var hono = map[string]string{"HttpFramework": "hono"}

func TestACapabilityIsUnavailableForAValueItDoesNotList(t *testing.T) {
	fsys := (&typescriptprovider.TypeScriptProvider{}).GetTemplateFS()
	for capName, want := range map[string]bool{"rate-limiting": true, "cors": false, "http-api": false} {
		got, err := scaffold.Unavailable(fsys, capName, hono)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Unavailable(%s, hono) = %v, want %v", capName, got, want)
		}
	}
}

// verikt new would refuse rate-limiting on Hono, so it is not suggested there.
func TestSuggestionsLeaveOutWhatTheVariablesRuleOut(t *testing.T) {
	fsys := (&typescriptprovider.TypeScriptProvider{}).GetTemplateFS()
	all, err := scaffold.ComputeSuggestions(fsys, []string{"http-api"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(all, func(s scaffold.Suggestion) bool { return s.Capability == "rate-limiting" }) {
		t.Fatalf("http-api no longer suggests rate-limiting: %v; the test needs a new fixture", all)
	}
	kept, err := scaffold.AvailableSuggestions(fsys, all, hono)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(kept, func(s scaffold.Suggestion) bool { return s.Capability == "rate-limiting" }) {
		t.Errorf("rate-limiting is suggested on hono: %v", kept)
	}
	if len(kept) != len(all)-1 {
		t.Errorf("kept %d of %d suggestions, want all but rate-limiting", len(kept), len(all))
	}
}

func TestWarningsLeaveOutAdviceTheVariablesRuleOut(t *testing.T) {
	fsys := (&typescriptprovider.TypeScriptProvider{}).GetTemplateFS()
	warnings := scaffold.CapabilityWarnings([]string{"http-api"})
	addRateLimiting := func(ws []scaffold.CapabilityWarning) bool {
		return slices.ContainsFunc(ws, func(w scaffold.CapabilityWarning) bool { return strings.Contains(w.Message, "rate-limiting") })
	}
	if !addRateLimiting(warnings) {
		t.Fatalf("http-api is no longer warned about rate-limiting: %v; the test needs a new fixture", warnings)
	}
	for vars, want := range map[string]bool{"hono": false, "express": true} {
		kept, err := scaffold.AvailableWarnings(fsys, warnings, map[string]string{"HttpFramework": vars})
		if err != nil {
			t.Fatal(err)
		}
		if addRateLimiting(kept) != want {
			t.Errorf("on %s, the rate-limiting warning kept = %v, want %v", vars, !want, want)
		}
	}
}
