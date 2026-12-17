package golang

import (
	"os"
	"path/filepath"
	"testing"
)

// halfOpenProbeTest runs inside a generated project. Once the reset timeout
// passes, the breaker admits HalfOpenMax probes while they are in flight; the
// request that moves it to half-open is one of them.
const halfOpenProbeTest = `package circuitbreaker

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHalfOpenAdmitsHalfOpenMaxProbes(t *testing.T) {
	for _, max := range []int{1, 2} {
		b := New(Config{MaxFailures: 1, Timeout: 10 * time.Millisecond, HalfOpenMax: max})
		ctx := context.Background()
		_ = b.Do(ctx, func(context.Context) error { return errors.New("down") })
		time.Sleep(20 * time.Millisecond)

		release := make(chan struct{})
		var running atomic.Int32
		var wg sync.WaitGroup
		for range 20 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = b.Do(ctx, func(context.Context) error {
					running.Add(1)
					<-release
					return nil
				})
			}()
		}
		time.Sleep(50 * time.Millisecond)
		got := running.Load()
		close(release)
		wg.Wait()
		if int(got) != max {
			t.Errorf("HalfOpenMax=%d: %d probes ran at once", max, got)
		}
	}
}
`

func TestCircuitBreakerHalfOpenProbeLimit(t *testing.T) {
	if os.Getenv(buildScaffoldsEnvForTemplates) != "1" {
		t.Skipf("builds a generated project; set %s=1", buildScaffoldsEnvForTemplates)
	}
	svc := scaffoldArch(t, "hexagonal", "circuit-breaker")
	scaffoldedPackageTest(t, svc, map[string]string{
		filepath.Join("platform", "circuitbreaker", "half_open_probe_test.go"): halfOpenProbeTest,
	})
}
