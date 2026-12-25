package guide

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/treewalk"
)

// The website pages under capabilities/ are the copy users read before they
// add a capability. These tests hold the Tier 1 pages to the templates that
// ship: a page must name the libraries its templates import, must not name
// libraries or identifiers the templates do not use, and every capability
// that ships a template needs a page.

const (
	capDocsDir   = "../../website/src/content/docs/capabilities"
	goCapTmplDir = "../../providers/golang/templates/capabilities"
	tsCapTmplDir = "../../providers/typescript/templates/capabilities"
)

// capDocExpectation lists what a capability page must and must not say.
// Every required term must also appear in the capability's templates, so the
// table cannot drift away from what ships.
type capDocExpectation struct {
	capability string
	require    []string
	forbid     []string
}

var tier1CapDocs = []capDocExpectation{
	{
		capability: "auth-jwt",
		require:    []string{"lestrrat-go/jwx", "jose"},
		forbid:     []string{"golang-jwt/jwt", "SignToken", "middleware.Auth(", "ClaimsFromContext", "authMiddleware", "dgrijalva"},
	},
	{
		capability: "circuit-breaker",
		require:    []string{"opossum"},
		forbid:     []string{"gobreaker", "OnStateChange"},
	},
	{
		capability: "kafka-consumer",
		require:    []string{"franz-go", "kafkajs"},
		forbid:     []string{"kafka-go", "segmentio", "MaxRetries", "kafka.Reader"},
	},
	{
		capability: "redis",
		require:    []string{"go-redis", "ioredis"},
		forbid:     []string{"CacheRepository", "PoolSize", "ReadTimeout", "WriteTimeout"},
	},
	{
		capability: "postgres",
		require:    []string{"jackc/pgx", "drizzle", "prisma"},
		forbid:     []string{"TypeORM", "HealthChecker"},
	},
	{
		capability: "mysql",
		require:    []string{"go-sql-driver/mysql", "mysql2", "prisma"},
		forbid:     []string{"TypeORM", "HealthChecker"},
	},
	{
		capability: "sqlc",
		require:    []string{"sqlc"},
	},
	{
		capability: "squirrel",
		require:    []string{"Masterminds/squirrel"},
	},
}

// readTree concatenates every regular file under dir. A missing dir is an
// empty string, so a capability that ships on one provider only still works.
func readTree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := treewalk.Walk(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		// INV-002: before the IsDir check, which is false for a link to a
		// directory because WalkDir reports links from Lstat.
		if d.Type()&fs.ModeSymlink != 0 || d.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		b.Write(data)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return b.String()
}

func readPage(t *testing.T, capability string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(capDocsDir, capability+".mdx"))
	if err != nil {
		t.Fatalf("capability %s has no website page: %v", capability, err)
	}
	return string(data)
}

func TestCapabilityPagesMatchShippedLibraries(t *testing.T) {
	for _, exp := range tier1CapDocs {
		t.Run(exp.capability, func(t *testing.T) {
			page := readPage(t, exp.capability)
			templates := readTree(t, filepath.Join(goCapTmplDir, exp.capability)) +
				readTree(t, filepath.Join(tsCapTmplDir, exp.capability))

			for _, lib := range exp.require {
				if !strings.Contains(templates, lib) {
					t.Errorf("%s: %q is not in any template; fix the table or the templates", exp.capability, lib)
				}
				if !strings.Contains(page, lib) {
					t.Errorf("%s page does not name %q, which its templates ship", exp.capability, lib)
				}
			}
			for _, bad := range exp.forbid {
				if strings.Contains(page, bad) {
					t.Errorf("%s page names %q, which the templates do not ship", exp.capability, bad)
				}
			}
		})
	}
}

// TestEveryShippedCapabilityHasAPage fails when a capability template exists
// on either provider but its website page does not.
func TestEveryShippedCapabilityHasAPage(t *testing.T) {
	names := map[string]bool{}
	for _, dir := range []string{goCapTmplDir, tsCapTmplDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				names[e.Name()] = true
			}
		}
	}
	var missing []string
	for name := range names {
		if _, err := os.Stat(filepath.Join(capDocsDir, name+".mdx")); err != nil {
			missing = append(missing, name)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("capabilities with a template but no website page: %s", strings.Join(missing, ", "))
	}
}

// INV-002: a symlink in a template tree is not project code. Following it
// would let text from outside the templates count as evidence a page is true.
func TestReadTreeSkipsSymlinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "external.go.tmpl")
	if err := os.WriteFile(target, []byte("opossum"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(root, "linked.go.tmpl")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-dir")); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, root); strings.Contains(got, "opossum") {
		t.Errorf("readTree followed a symlink out of the template tree: %q", got)
	}
}
