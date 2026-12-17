package typescript

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/provider"
)

func scaffoldTSWith(t *testing.T, caps, framework string) error {
	t.Helper()
	_, err := (&TypeScriptProvider{}).Scaffold(context.Background(), provider.ScaffoldRequest{
		ProjectName:  "svc",
		TemplateName: "hexagonal",
		OutputDir:    filepath.Join(t.TempDir(), "svc"),
		Options: map[string]string{
			"capabilities": caps, "skip_hooks": "true", "NodeVersion": "20", "HttpFramework": framework,
		},
	})
	return err
}

// rate-limiting ships Express and Fastify middleware only, so on hono it would
// write Express code the server cannot mount. It is refused instead.
func TestRateLimitingIsRefusedOnHono(t *testing.T) {
	err := scaffoldTSWith(t, "http-api,rate-limiting", "hono")
	if err == nil || !strings.Contains(err.Error(), "rate-limiting") {
		t.Fatalf("rate-limiting on hono: err = %v, want a refusal naming rate-limiting", err)
	}
}

// cors has a hono branch, so hono stays supported there.
func TestCorsIsAcceptedOnHono(t *testing.T) {
	if err := scaffoldTSWith(t, "http-api,cors", "hono"); err != nil {
		t.Fatal(err)
	}
}
