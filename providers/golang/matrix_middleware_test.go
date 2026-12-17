package golang

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The guide's middleware table describes the router the http-api template
// generates. It must not list middleware the router no longer uses (RealIP was
// removed because it trusts client-supplied forwarding headers), and it must
// list them in the router's order: Recoverer is outermost.
func TestProjectMatrixMiddlewareTableMatchesRouter(t *testing.T) {
	docPath, err := generateProjectMatrix(t.TempDir(), "hexagonal", []string{"http-api"}, nil)
	if err != nil {
		t.Fatalf("generateProjectMatrix: %v", err)
	}
	raw, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("read project matrix: %v", err)
	}
	out := string(raw)

	if strings.Contains(out, "RealIP") {
		t.Errorf("middleware table lists RealIP, which the generated router no longer uses:\n%s", out)
	}
	if !strings.Contains(out, "| 1 | Recoverer |") {
		t.Errorf("middleware table does not start with Recoverer, the router's outermost middleware:\n%s", out)
	}
}

// The router wires no RateLimiter or JWTAuth. Those middlewares are mounted by
// the application on its own routes, so the table must not list them even when
// rate-limiting and auth-jwt are selected.
func TestProjectMatrixMiddlewareTableOmitsUnwiredMiddleware(t *testing.T) {
	docPath, err := generateProjectMatrix(t.TempDir(), "hexagonal", []string{"http-api", "rate-limiting", "auth-jwt"}, nil)
	if err != nil {
		t.Fatalf("generateProjectMatrix: %v", err)
	}
	raw, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatalf("read project matrix: %v", err)
	}
	out := string(raw)

	for _, name := range []string{"RateLimiter", "JWTAuth"} {
		if strings.Contains(out, name) {
			t.Errorf("middleware table lists %s, which the router does not wire:\n%s", name, out)
		}
	}
}

// routerUseRE matches each r.Use(...) the generated router makes, in order.
var routerUseRE = regexp.MustCompile(`r\.Use\(([A-Za-z.]+)`)

// tableRowRE matches a row of the middleware table: | n | Name | Source |.
var tableRowRE = regexp.MustCompile(`(?m)^\| \d+ \| (\S+) \| (.+?) \|$`)

// middlewareName maps a router call to the name the table uses.
func middlewareName(call string) string {
	switch {
	case strings.HasPrefix(call, "otelhttp."):
		return "otelhttp"
	case strings.Contains(call, "."):
		call = call[strings.LastIndex(call, ".")+1:]
	}
	return strings.TrimPrefix(call, "New")
}

// The table is read by agents as the order requests pass through. It lists
// every middleware the generated router mounts, in the router's order, and
// names the capability whose code it is when that capability replaces chi's.
func TestProjectMatrixMiddlewareTableListsWhatTheRouterMounts(t *testing.T) {
	for _, caps := range [][]string{
		{"http-api"},
		{"http-api", "cors", "request-id", "timeout"},
	} {
		t.Run(strings.Join(caps, ","), func(t *testing.T) {
			svc := scaffoldArch(t, "hexagonal", strings.Join(caps, ","))
			router, err := os.ReadFile(filepath.Join(svc, "adapter", "httphandler", "router.go"))
			if err != nil {
				t.Fatal(err)
			}
			calls := routerUseRE.FindAllStringSubmatch(string(router), -1)
			mounted := make([]string, 0, len(calls))
			for _, m := range calls {
				mounted = append(mounted, middlewareName(m[1]))
			}
			docPath, err := generateProjectMatrix(t.TempDir(), "hexagonal", caps, nil)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := os.ReadFile(docPath)
			if err != nil {
				t.Fatal(err)
			}
			rows := tableRowRE.FindAllStringSubmatch(string(doc), -1)
			listed := make([]string, 0, len(rows))
			sources := make(map[string]string, len(rows))
			for _, m := range rows {
				listed = append(listed, m[1])
				sources[m[1]] = m[2]
			}
			if !slices.Equal(listed, mounted) {
				t.Errorf("table lists %v; the router mounts %v", listed, mounted)
			}
			for _, owned := range []struct{ mw, capName string }{{"RequestID", "request-id"}, {"Timeout", "timeout"}} {
				if slices.Contains(caps, owned.capName) && !strings.HasPrefix(sources[owned.mw], owned.capName) {
					t.Errorf("%s comes from the %s capability; the table says %q", owned.mw, owned.capName, sources[owned.mw])
				}
			}
		})
	}
}
