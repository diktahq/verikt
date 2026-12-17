package cli

import (
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/provider"
)

// TypeScript's postgres and mysql write the same schema.prisma,
// drizzle.config.ts and database client, and compose gives the app one
// DATABASE_URL, so adding one beside the other would overwrite it.
func TestAddRefusesASecondSQLDatabaseInTypeScript(t *testing.T) {
	p, err := provider.Get("typescript")
	if err != nil {
		t.Fatal(err)
	}
	for installed, adding := range map[string]string{"postgres": "mysql", "mysql": "postgres"} {
		cfg := &config.VeriktConfig{Language: "typescript", Capabilities: []string{"http-api", installed}}
		_, _, err := resolveCapabilitiesToAdd(p.GetTemplateFS(), cfg, []string{adding})
		if err == nil || !strings.Contains(err.Error(), "conflicts") {
			t.Errorf("adding %s to a project with %s: err = %v, want a conflict", adding, installed, err)
		}
	}
}
