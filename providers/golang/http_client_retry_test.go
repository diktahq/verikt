package golang

import (
	"os"
	"path/filepath"
	"testing"
)

// retryBodyTest runs inside a generated project. A POST answered with 503
// is retried; each attempt must carry the request's body, not the empty
// reader the first attempt left behind.
const retryBodyTest = `package httpclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRetryResendsTheRequestBody(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		n := len(bodies)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	c := New("test", WithRetry(3, time.Millisecond))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL, strings.NewReader("order-42"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("server saw %d attempts, want 2", len(bodies))
	}
	for i, b := range bodies {
		if b != "order-42" {
			t.Errorf("attempt %d sent body %q, want %q", i+1, b, "order-42")
		}
	}
}

// A body that cannot be rewound is sent once: the client must not retry it
// with an empty payload.
func TestRetryDoesNotResendABodyItCannotRewind(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	c := New("test", WithRetry(3, time.Millisecond))
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, server.URL, io.NopCloser(strings.NewReader("once")))
	if err != nil {
		t.Fatal(err)
	}
	req.GetBody = nil
	if _, err := c.Do(context.Background(), req); err == nil {
		t.Fatal("want an error for a 503")
	}
	if attempts != 1 {
		t.Errorf("server saw %d attempts, want 1", attempts)
	}
}
`

func TestHTTPClientRetriesResendTheBody(t *testing.T) {
	if os.Getenv(buildScaffoldsEnvForTemplates) != "1" {
		t.Skipf("downloads modules; set %s=1", buildScaffoldsEnvForTemplates)
	}
	svc := scaffoldArch(t, "hexagonal", "http-client")
	scaffoldedPackageTest(t, svc, map[string]string{
		filepath.Join("platform", "httpclient", "retry_body_test.go"): retryBodyTest,
	})
}
