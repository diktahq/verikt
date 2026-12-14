package golang

import "testing"

// bootstrap registers the scheduler and the worker pool with the lifecycle
// app, which runs them through Run(ctx) error and expects Run to return once
// ctx ends and the work has stopped. Before, neither had Run, so bootstrap
// created them, never started them, and failed to compile on the unused value.
func TestRenderedSchedulerRunsTasksUntilCancelled(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "scheduler")
	renderedPackageTest(t, svc, []string{"platform/scheduler/scheduler.go"}, stdlibOnlyGoMod, schedulerRunBehaviourTest)
}

const schedulerRunBehaviourTest = `import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunExecutesTasksAndReturnsWhenCancelled(t *testing.T) {
	s := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var runs, running atomic.Int32
	s.Add(Task{Name: "tick", Interval: 5 * time.Millisecond, Execute: func(context.Context) error {
		running.Add(1)
		defer running.Add(-1)
		runs.Add(1)
		return nil
	}})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
	if runs.Load() == 0 {
		t.Fatal("Run never executed the task")
	}
	if running.Load() != 0 {
		t.Fatal("Run returned while a task was still executing")
	}
}
`

func TestRenderedWorkerPoolRunsJobsUntilCancelled(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "worker")
	renderedPackageTest(t, svc, []string{"platform/worker/worker.go"}, stdlibOnlyGoMod, workerRunBehaviourTest)
}

const workerRunBehaviourTest = `import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunStartsJobsAndReturnsWhenCancelled(t *testing.T) {
	p := NewPool(slog.New(slog.NewTextHandler(io.Discard, nil)))
	var started, stopped atomic.Bool
	p.Add(Job{Name: "loop", Execute: func(ctx context.Context) error {
		started.Store(true)
		<-ctx.Done()
		stopped.Store(true)
		return nil
	}})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}
	if !started.Load() || !stopped.Load() {
		t.Fatalf("job started=%v stopped=%v; Run must start it and wait for it", started.Load(), stopped.Load())
	}
}

// A job that stops because of shutdown and says so is not a failure. Treating
// it as one made every clean SIGTERM exit with status 1.
func TestRunTreatsAJobStoppedByShutdownAsClean(t *testing.T) {
	p := NewPool(slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.Add(Job{Name: "poller", Execute: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v", err)
	}
}

// Run without bootstrap may be bounded by a deadline instead of a cancel; a
// job that returns ctx.Err() then is stopping as asked, too.
func TestRunTreatsAJobStoppedByADeadlineAsClean(t *testing.T) {
	p := NewPool(slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.Add(Job{Name: "poller", Execute: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := p.Run(ctx); err != nil {
		t.Fatalf("Run = %v", err)
	}
}
`
