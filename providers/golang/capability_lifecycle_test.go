package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lifecycle.App stopped its runnables and ran the shutdown hooks at the same
// moment. The hooks close what the runnables use, so once bootstrap registered
// the scheduler and the worker pool, a job could have its database closed
// under it. And a job that returned ctx.Err() on shutdown, the usual shape,
// made every clean SIGTERM exit with status 1.
func TestRenderedLifecycleShutsDownInOrder(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "platform")
	renderedPackageTest(t, svc, []string{"platform/lifecycle/app.go"}, lifecycleGoMod, lifecycleBehaviourTest)
}

const lifecycleGoMod = "module example.com/rendered\n\ngo 1.22\n\nrequire golang.org/x/sync v0.25.0\n"

const lifecycleBehaviourTest = `import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

type runFunc func(ctx context.Context) error

func (f runFunc) Run(ctx context.Context) error { return f(ctx) }

func quietApp() *App { return New(slog.New(slog.NewTextHandler(io.Discard, nil))) }

func runUntilCancelled(t *testing.T, app *App) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
		return nil
	}
}

func TestShutdownHooksWaitForRunnablesToStop(t *testing.T) {
	app := quietApp()
	var stopped, sawStopped atomic.Bool
	app.Register("job", runFunc(func(ctx context.Context) error {
		<-ctx.Done()
		time.Sleep(100 * time.Millisecond) // finishing in-flight work
		stopped.Store(true)
		return nil
	}))
	app.OnShutdown("db", func(context.Context) error {
		sawStopped.Store(stopped.Load())
		return nil
	})
	if err := runUntilCancelled(t, app); err != nil {
		t.Fatalf("Run = %v", err)
	}
	if !sawStopped.Load() {
		t.Fatal("a shutdown hook ran while a runnable was still finishing its work")
	}
}

// A runnable that never stops must not hold the hooks back past the budget.
func TestShutdownHooksRunAtTheDeadlineIfARunnableHangs(t *testing.T) {
	app := quietApp().WithShutdownTimeout(200 * time.Millisecond)
	var hooked atomic.Bool
	app.Register("stuck", runFunc(func(context.Context) error { select {} }))
	app.OnShutdown("db", func(context.Context) error { hooked.Store(true); return nil })

	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = app.Run(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	time.Sleep(time.Second)
	if !hooked.Load() {
		t.Fatal("the shutdown hooks never ran because a runnable did not stop")
	}
}

// errgroup cancels its context when Wait returns. A Runnable that finishes on
// its own, such as an empty worker pool, must not shut the service down.
func TestRunKeepsRunningAfterARunnableReturnsEarly(t *testing.T) {
	app := quietApp()
	app.Register("oneshot", runFunc(func(context.Context) error { return nil }))
	var hooked atomic.Bool
	app.OnShutdown("db", func(context.Context) error { hooked.Store(true); return nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = app.Run(ctx) }()
	time.Sleep(200 * time.Millisecond)
	if hooked.Load() {
		t.Fatal("the service shut down because one runnable returned")
	}
}

func TestRunnableStoppingWithContextCanceledIsACleanExit(t *testing.T) {
	app := quietApp()
	app.Register("job", runFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}))
	if err := runUntilCancelled(t, app); err != nil {
		t.Fatalf("Run = %v; a runnable that stopped because of shutdown is not a failure", err)
	}
}
`

// Hooks run in reverse registration order. The NATS drain waits for in-flight
// handlers, which use the datastores and emit spans, so it must run before the
// datastores close, and otel must shut down last.
func TestRenderedBootstrapDrainsNATSBeforeClosingDatastoresAndOtelLast(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "http-api,bootstrap,nats,redis,postgres,mysql")
	data, err := os.ReadFile(filepath.Join(svc, "internal", "bootstrap", "bootstrap.go"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	position := func(name string) int {
		t.Helper()
		i := strings.Index(src, `app.OnShutdown("`+name+`"`)
		if i < 0 {
			t.Fatalf("bootstrap.go registers no %s shutdown hook", name)
		}
		return i
	}
	otel, nats := position("otel"), position("nats")
	for _, store := range []string{"redis", "postgres", "mysql"} {
		// Registered later runs earlier.
		if nats < position(store) {
			t.Errorf("nats is drained after %s is closed", store)
		}
		if otel > position(store) {
			t.Errorf("otel shuts down before %s, dropping its spans", store)
		}
	}
	if otel > nats {
		t.Error("otel shuts down before the NATS drain, dropping its spans")
	}
}
