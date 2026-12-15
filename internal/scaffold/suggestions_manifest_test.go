package scaffold

import (
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// suggestionFS is a provider template tree with three capabilities. http-api
// suggests health with a pairing reason and postgres with none; postgres
// suggests docker; health suggests nothing.
func suggestionFS() fstest.MapFS {
	return fstest.MapFS{
		"templates/capabilities/http-api/capability.yaml": {Data: []byte(`name: http-api
description: "HTTP server"
suggests:
  - capability: health
    reason: "Load balancers probe /healthz before routing traffic"
  - postgres
`)},
		"templates/capabilities/postgres/capability.yaml": {Data: []byte(`name: postgres
description: "PostgreSQL connection pool"
suggests:
  - docker
`)},
		"templates/capabilities/health/capability.yaml": {Data: []byte("name: health\ndescription: \"Liveness and readiness endpoints\"\n")},
		"templates/capabilities/docker/capability.yaml": {Data: []byte("name: docker\ndescription: \"Dockerfile and docker-compose for local development\"\n")},
	}
}

func TestComputeSuggestionsUsesThePairingReasonFromTheManifest(t *testing.T) {
	got, err := ComputeSuggestions(suggestionFS(), []string{"http-api"})
	if err != nil {
		t.Fatal(err)
	}
	want := Suggestion{Capability: "health", Reason: "Load balancers probe /healthz before routing traffic"}
	if len(got) == 0 || got[0] != want {
		t.Fatalf("first suggestion = %+v, want %+v", got, want)
	}
}

func TestComputeSuggestionsFallsBackToTheTargetDescription(t *testing.T) {
	got, err := ComputeSuggestions(suggestionFS(), []string{"http-api"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Suggestion{
		{Capability: "health", Reason: "Load balancers probe /healthz before routing traffic"},
		{Capability: "postgres", Reason: "PostgreSQL connection pool"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("suggestions = %+v, want %+v", got, want)
	}
}

func TestComputeSuggestionsSkipsCapabilitiesAlreadySelected(t *testing.T) {
	got, err := ComputeSuggestions(suggestionFS(), []string{"http-api", "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range got {
		if s.Capability == "postgres" {
			t.Fatalf("postgres is selected but was suggested: %+v", got)
		}
	}
	// postgres is selected, so its own suggestion of docker now applies.
	if len(got) != 2 || got[1].Capability != "docker" {
		t.Fatalf("suggestions = %+v, want health then docker", got)
	}
}

func TestComputeSuggestionsListsEachCapabilityOnce(t *testing.T) {
	fsys := suggestionFS()
	fsys["templates/capabilities/grpc/capability.yaml"] = &fstest.MapFile{Data: []byte("name: grpc\nsuggests: [health]\n")}
	got, err := ComputeSuggestions(fsys, []string{"http-api", "grpc"})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, s := range got {
		if s.Capability == "health" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("health suggested %d times: %+v", count, got)
	}
}

func TestComputeSuggestionsReturnsNoneForNoSelection(t *testing.T) {
	got, err := ComputeSuggestions(suggestionFS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("suggestions = %+v, want none", got)
	}
}

// verikt.yaml can name a capability the provider does not ship (a typo, or one
// from a newer verikt). It has no manifest to suggest from; that is not an error.
func TestComputeSuggestionsIgnoresACapabilityWithNoManifest(t *testing.T) {
	got, err := ComputeSuggestions(suggestionFS(), []string{"no-such-cap", "postgres"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Capability != "docker" {
		t.Fatalf("suggestions = %+v, want docker only", got)
	}
}

func TestComputeSuggestionsReportsAMalformedManifest(t *testing.T) {
	fsys := suggestionFS()
	fsys["templates/capabilities/postgres/capability.yaml"] = &fstest.MapFile{Data: []byte("name: postgres\nsuggests: {not: [a list\n")}
	_, err := ComputeSuggestions(fsys, []string{"postgres"})
	if err == nil || !strings.Contains(err.Error(), "postgres") {
		t.Fatalf("err = %v, want an error naming postgres", err)
	}
}

func TestComputeSuggestionsReturnsNoneWithoutTemplates(t *testing.T) {
	got, err := ComputeSuggestions(nil, []string{"http-api"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("suggestions = %+v, want none", got)
	}
}

func TestParseCapabilityManifestRejectsAnUnknownSuggestionKey(t *testing.T) {
	_, err := ParseCapabilityManifest([]byte("name: x\nsuggests:\n  - capability: health\n    because: typo\n"))
	if err == nil || !strings.Contains(err.Error(), "because") {
		t.Fatalf("err = %v, want an error naming the unknown key", err)
	}
}

func TestParseCapabilityManifestRejectsASuggestionWithoutACapability(t *testing.T) {
	_, err := ParseCapabilityManifest([]byte("name: x\nsuggests:\n  - reason: orphan\n"))
	if err == nil {
		t.Fatal("expected an error for a suggestion with no capability")
	}
}

// A reason written as a list or mapping is a mistake in the manifest, not an
// absent reason: falling back to the description would hide it.
func TestParseCapabilityManifestRejectsAReasonThatIsNotText(t *testing.T) {
	_, err := ParseCapabilityManifest([]byte("name: x\nsuggests:\n  - capability: health\n    reason: [a, b]\n"))
	if err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("err = %v, want an error naming the reason", err)
	}
}
