package typescript

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/treewalk"
)

func scaffoldTSWith(t *testing.T, caps string, set map[string]string) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "svc")
	options := map[string]string{"capabilities": caps, "skip_hooks": "true", "NodeVersion": "20"}
	for k, v := range set {
		options[k] = v
	}
	_, err := (&TypeScriptProvider{}).Scaffold(context.Background(), provider.ScaffoldRequest{
		ProjectName: "svc", TemplateName: "hexagonal", OutputDir: out, Options: options,
	})
	return out, err
}

// writtenFiles counts the files under dir; a missing dir has none.
func writtenFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := treewalk.Walk(dir, func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// rate-limiting ships Express and Fastify middleware only, so on hono it would
// write Express code the server cannot mount. It is refused instead.
func TestRateLimitingIsRefusedOnHono(t *testing.T) {
	out, err := scaffoldTSWith(t, "http-api,rate-limiting", map[string]string{"HttpFramework": "hono"})
	if err == nil {
		t.Fatal("rate-limiting on hono was scaffolded")
	}
	for _, want := range []string{"rate-limiting", "HttpFramework", "hono"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if n := writtenFiles(t, out); n != 0 {
		t.Errorf("the refused scaffold wrote %d files", n)
	}
}

func TestRateLimitingIsAcceptedOnFastify(t *testing.T) {
	if _, err := scaffoldTSWith(t, "http-api,rate-limiting", map[string]string{"HttpFramework": "fastify"}); err != nil {
		t.Fatal(err)
	}
}

// postgres renders Prisma or Drizzle only; any other ORM would get Prisma.
func TestPostgresRefusesAnORMItDoesNotRender(t *testing.T) {
	_, err := scaffoldTSWith(t, "postgres", map[string]string{"OrmLibrary": "typeorm"})
	if err == nil || !strings.Contains(err.Error(), "OrmLibrary") {
		t.Fatalf("postgres with typeorm: err = %v, want a refusal naming OrmLibrary", err)
	}
}

// cors has a hono branch, so hono stays supported there.
func TestCorsIsAcceptedOnHono(t *testing.T) {
	if _, err := scaffoldTSWith(t, "http-api,cors", map[string]string{"HttpFramework": "hono"}); err != nil {
		t.Fatal(err)
	}
}
