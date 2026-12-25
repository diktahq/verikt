package golang

import "testing"

// These tests run one generated file in a module of its own. The projects built, and did
// something else than their pages say.

func TestRenderedRetryStopsAtAPermanentError(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,retry")
	renderedPackageTest(t, svc, []string{"platform/retry/retry.go"}, stdlibOnlyGoMod, retryBehaviourTest)
}

const retryBehaviourTest = `import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

var errRefused = errors.New("refused")

func attempts(t *testing.T, do func(context.Context, Config, func(context.Context) error) error, cfg Config, result error) (int, error) {
	t.Helper()
	runs := 0
	err := do(t.Context(), cfg, func(context.Context) error { runs++; return result })
	return runs, err
}

var quick = Config{MaxAttempts: 3, InitialDelay: time.Microsecond, MaxDelay: time.Microsecond, Multiplier: 1}

func TestAPermanentErrorIsNotRetried(t *testing.T) {
	runs, err := attempts(t, Do, quick, fmt.Errorf("call: %w", Permanent(errRefused)))
	if runs != 1 || !errors.Is(err, errRefused) {
		t.Fatalf("%d attempts, %v; want one and the error itself", runs, err)
	}

	defer func(before func(error) bool) { IsRetryable = before }(IsRetryable)
	IsRetryable = func(err error) bool { return !errors.Is(err, errRefused) }
	if runs, err := attempts(t, DoWithCheck, quick, errRefused); runs != 1 || err != errRefused {
		t.Fatalf("DoWithCheck: %d attempts, %v; want one and the error itself", runs, err)
	}
	if runs, _ := attempts(t, DoWithCheck, quick, errors.New("timeout")); runs != 3 {
		t.Fatalf("a passing error was tried %d times, want 3", runs)
	}
}

func TestAnEmptyConfigTriesOnce(t *testing.T) {
	if runs, err := attempts(t, Do, Config{}, errRefused); runs != 1 || !errors.Is(err, errRefused) {
		t.Fatalf("%d attempts, %v", runs, err)
	}
	if runs, _ := attempts(t, Do, Config{MaxAttempts: 2}, errRefused); runs != 2 {
		t.Fatalf("%d attempts without a delay, want 2", runs)
	}
	if Permanent(nil) != nil {
		t.Fatal("no error became one")
	}
}
`

func TestRenderedVersionIsAVWithANumber(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,api-versioning")
	renderedPackageTest(t, svc, []string{"adapter/httphandler/middleware_versioning.go"}, stdlibOnlyGoMod, versionBehaviourTest)
}

const versionBehaviourTest = `import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOnlyAVWithANumberIsAVersion(t *testing.T) {
	for path, want := range map[string]string{
		"/v2/orders": "v2", "/v12": "v12", "/v1/": "v1",
		"/vehicles/7": "v1", "/v": "v1", "/v2beta/x": "v1", "/orders/v2": "v1", "/": "v1",
	} {
		var got string
		h := APIVersion(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetAPIVersion(r.Context()) }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if got != want {
			t.Errorf("%s has version %q, want %q", path, got, want)
		}
	}
}
`

func TestRenderedHTMXMiddlewareKeepsCachesApart(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,templ,htmx")
	renderedPackageTest(t, svc, []string{"adapter/httphandler/htmx.go"}, stdlibOnlyGoMod, htmxBehaviourTest)
}

const htmxBehaviourTest = `import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestBothAnswersVaryByTheHeader(t *testing.T) {
	for _, header := range []string{"", "true"} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("HX-Request", header)
		rec := httptest.NewRecorder()
		rec.Header().Set("Vary", "Origin")
		HTMXMiddleware(http.NotFoundHandler()).ServeHTTP(rec, req)
		if got := rec.Header().Values("Vary"); !slices.Equal(got, []string{"Origin", "HX-Request"}) {
			t.Errorf("HX-Request %q: Vary is %q", header, got)
		}
	}
}
`

func TestRenderedIdempotencyReplaysTheWholeResponse(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,idempotency")
	renderedPackageTest(t, svc, []string{"adapter/httphandler/middleware_idempotency.go"}, stdlibOnlyGoMod, replayBehaviourTest)
}

const replayBehaviourTest = `import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestTheReplayIsTheFirstResponse(t *testing.T) {
	runs, requests := 0, 0
	created := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		runs++
		w.Header().Set("Location", "/orders/7")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "{}")
	})
	keyed := Idempotency(NewMemoryIdempotencyStore(), func(*http.Request) string { return "a" }, slog.New(slog.DiscardHandler))(created)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("X-Request-ID", strconv.Itoa(requests))
		keyed.ServeHTTP(w, r)
	})
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/orders", nil)
		req.Header.Set("Idempotency-Key", "k")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated || rec.Body.String() != "{}" ||
			rec.Header().Get("Location") != "/orders/7" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("answer %d is %d %q %v", i+1, rec.Code, rec.Body, rec.Header())
		}
		if got := rec.Header().Get("X-Request-ID"); got != strconv.Itoa(i+1) {
			t.Errorf("answer %d has the ID of request %s", i+1, got)
		}
	}
	if runs != 1 {
		t.Errorf("the handler ran %d times", runs)
	}
}

// oldStore holds a bare body, which is all that was stored before.
type oldStore struct{ IdempotencyStore }

func (oldStore) Get(context.Context, string) ([]byte, bool, error) { return []byte("{}"), true, nil }

func TestAnUnreadableStoredResponseIsNotReplayed(t *testing.T) {
	h := Idempotency(oldStore{NewMemoryIdempotencyStore()}, func(*http.Request) string { return "a" }, slog.New(slog.DiscardHandler))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	req := httptest.NewRequest(http.MethodPost, "/orders", nil)
	req.Header.Set("Idempotency-Key", "k")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Errorf("status %d, want that of the handler", rec.Code)
	}
}
`

func TestRenderedSagaUndoesEveryStep(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,saga")
	renderedPackageTest(t, svc, []string{"service/saga/step.go", "service/saga/orchestrator.go"}, stdlibOnlyGoMod, sagaBehaviourTest)
}

const sagaBehaviourTest = `import (
	"context"
	"errors"
	"slices"
	"testing"
)

type step struct {
	name        string
	run, undo   error
	undone      *[]string
	stop        context.CancelFunc
}

func (s step) Execute(context.Context) error {
	if s.stop != nil {
		s.stop()
	}
	return s.run
}

func (s step) Compensate(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	*s.undone = append(*s.undone, s.name)
	return s.undo
}

func TestAFailedCompensationDoesNotKeepTheOthersFromIt(t *testing.T) {
	var undone []string
	ctx, cancel := context.WithCancel(context.Background())
	errPay, errStock := errors.New("no money"), errors.New("no stock")
	err := NewOrchestrator(
		step{name: "order", undone: &undone},
		step{name: "stock", undone: &undone, undo: errStock},
		step{name: "mail", undone: &undone},
		step{name: "pay", undone: &undone, run: errPay, stop: cancel},
	).Execute(ctx)
	if !slices.Equal(undone, []string{"mail", "stock", "order"}) {
		t.Errorf("undone: %q", undone)
	}
	if !errors.Is(err, errPay) || !errors.Is(err, errStock) {
		t.Errorf("error is %v", err)
	}
}
`
