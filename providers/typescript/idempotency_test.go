package typescript

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// idempotencyHarness runs the generated module under Node with a fake Redis.
// An operation that returns null or nothing has still run: a retry with the
// same key must get the stored result, not run it again.
const idempotencyHarness = `import { withIdempotency, RedisIdempotencyStore } from './idempotency.ts'

const data = new Map<string, string>()
const redis = {
  async get(k: string) { return data.has(k) ? data.get(k)! : null },
  async setex(k: string, _ttl: number, v: string) { data.set(k, v); return 'OK' },
}
const store = new RedisIdempotencyStore(redis)
const results: string[] = []
for (const [name, value] of [['null', null], ['undefined', undefined], ['zero', 0], ['object', { id: 7 }]] as const) {
  let runs = 0
  const op = async () => { runs++; return value }
  const first = await withIdempotency(store, name, op)
  const second = await withIdempotency(store, name, op)
  results.push(name + ':' + runs + ':' + JSON.stringify(first ?? null) + ':' + JSON.stringify(second ?? null))
}
console.log(results.join('\n'))
`

func TestIdempotencyRunsAnOperationOnceWhateverItReturns(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not on PATH")
	}
	svc, err := scaffoldTSWith(t, "idempotency,redis", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(svc, "src", "infrastructure", "idempotency")
	// Node runs .ts by stripping types, as the generated dev script does, so
	// the module must use no syntax that needs compiling.
	harness := filepath.Join(dir, "harness.ts")
	if err := os.WriteFile(harness, []byte(idempotencyHarness), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, node, harness).CombinedOutput()
	if err != nil {
		if strings.Contains(string(out), "ERR_UNKNOWN_FILE_EXTENSION") {
			t.Skipf("this node cannot run TypeScript: %s", out)
		}
		t.Fatalf("node %s: %v\n%s", harness, err, out)
	}
	for _, want := range []string{"null:1:null:null", "undefined:1:null:null", "zero:1:0:0", `object:1:{"id":7}:{"id":7}`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
	}
}
