package golang

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// readinessProbeTest runs inside a generated project. It registers a failing
// dependency check on the handler main passes to NewRouter, and asserts that
// /readyz reports the failure without handing the dependency's error, with
// its hosts and addresses, to whoever can reach the port.
const readinessProbeTest = `package httphandler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestReadinessReportsAFailingDependencyWithoutItsError(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	health := NewHealthHandler(logger)
	health.Register("postgres", HealthCheckFunc(func(context.Context) error {
		return errors.New("dial tcp 10.0.0.5:5432: connect: connection refused")
	}))
	router := NewRouter(logger, DefaultTimeouts(), func(chi.Router) {}, health)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "10.0.0.5") || strings.Contains(body, "refused") {
		t.Errorf("readiness body leaks the dependency error: %s", body)
	}
	if !strings.Contains(body, "postgres") {
		t.Errorf("readiness body does not name the failing check: %s", body)
	}
}

func TestReadinessGivesEachCheckItsOwnDeadline(t *testing.T) {
	health := NewHealthHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))
	health.Register("hung", HealthCheckFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}))
	// A client fails at once on a context that has already expired, as pgx
	// and go-redis do: run after the hung check under a shared deadline, each
	// of these would be reported down.
	for i := range 8 {
		health.Register(fmt.Sprintf("up%d", i), HealthCheckFunc(func(ctx context.Context) error {
			return ctx.Err()
		}))
	}

	rec := httptest.NewRecorder()
	health.Readiness(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	body := rec.Body.String()
	if !strings.Contains(body, "\"hung\":\"fail\"") {
		t.Errorf("the hung check is not reported down: %s", body)
	}
	if strings.Count(body, "\":\"ok\"") != 8 {
		t.Errorf("a hung check took the others down with it: %s", body)
	}
}

func TestReadinessLogsAFailureWhenItStartsAndWhenItEnds(t *testing.T) {
	var logs bytes.Buffer
	health := NewHealthHandler(slog.New(slog.NewTextHandler(&logs, nil)))
	var down atomic.Bool
	down.Store(true)
	health.Register("postgres", HealthCheckFunc(func(context.Context) error {
		if down.Load() {
			return errors.New("connection refused")
		}
		return nil
	}))
	probe := func() {
		health.Readiness(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/readyz", nil))
	}

	for range 3 {
		probe()
	}
	if n := strings.Count(logs.String(), "readiness check failed"); n != 1 {
		t.Errorf("three failing probes logged %d failures, want 1:\n%s", n, logs.String())
	}
	down.Store(false)
	probe()
	probe()
	if n := strings.Count(logs.String(), "readiness check recovered"); n != 1 {
		t.Errorf("logged %d recoveries, want 1:\n%s", n, logs.String())
	}
}

// A probe whose client gave up (a kubelet waits 1s by default) cancels its
// checks. The dependency did not fail, so nothing is logged as failed, and the
// next probe that succeeds logs no recovery.
func TestReadinessIgnoresAProbeTheClientAbandoned(t *testing.T) {
	var logs bytes.Buffer
	health := NewHealthHandler(slog.New(slog.NewTextHandler(&logs, nil)))
	health.Register("postgres", HealthCheckFunc(func(ctx context.Context) error {
		return ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	health.Readiness(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx))
	health.Readiness(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if strings.Contains(logs.String(), "readiness check failed") || strings.Contains(logs.String(), "readiness check recovered") {
		t.Errorf("an abandoned probe was logged as a failure:\n%s", logs.String())
	}
}

func TestReadinessWithoutALoggerStillReportsTheFailure(t *testing.T) {
	health := NewHealthHandler(nil)
	health.Register("redis", HealthCheckFunc(func(context.Context) error {
		return errors.New("dial tcp: connection refused")
	}))

	rec := httptest.NewRecorder()
	health.Readiness(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}
`

// TestReadinessCanReportADependencyAsDown runs with and without bootstrap:
// the health handler is wired by the architecture's main in one and by
// bootstrap's in the other, and both must build. With a database or redis,
// bootstrap registers a readiness check on the connection it opens, so each
// of those must build too.
func TestReadinessCanReportADependencyAsDown(t *testing.T) {
	if os.Getenv(buildScaffoldsEnvForTemplates) != "1" {
		t.Skipf("downloads chi and otel; set %s=1", buildScaffoldsEnvForTemplates)
	}
	for _, caps := range []string{
		"http-api,health",
		"platform,bootstrap,http-api,health",
		"platform,bootstrap,http-api,health,postgres",
		"platform,bootstrap,http-api,health,mysql",
		"platform,bootstrap,http-api,health,redis",
		"platform,bootstrap,http-api,health,mongodb",
	} {
		t.Run(caps, func(t *testing.T) {
			svc := scaffoldArch(t, "hexagonal", caps)
			scaffoldedPackageTest(t, svc, map[string]string{
				filepath.Join("adapter", "httphandler", "readiness_probe_test.go"): readinessProbeTest,
			})
			goBin, err := exec.LookPath("go")
			if err != nil {
				t.Skip("go toolchain not on PATH")
			}
			runGo(t, svc, goBin, "build", "./...")
		})
	}
}
