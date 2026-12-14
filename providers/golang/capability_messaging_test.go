package golang

import "testing"

// The generated config is compiled and run, so these check what a scaffolded
// service does at startup, not what its source looks like (#33).
func TestRenderedConfigRefusesEmptyOrFileSetMessagingSettings(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "platform,nats,elasticsearch")
	renderedPackageTest(t, svc, []string{"config/config.go"}, yamlGoMod, messagingConfigBehaviourTest)
}

const yamlGoMod = "module example.com/rendered\n\ngo 1.22\n\nrequire go.yaml.in/yaml/v3 v3.0.6\n"

const messagingConfigBehaviourTest = `import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func unsetEnv(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
		t.Setenv(key, "") // registers the restore
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultsPointAtLocalServers(t *testing.T) {
	unsetEnv(t, "NATS_URL", "ELASTICSEARCH_ADDRESSES")
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NATS.URL != "nats://localhost:4222" {
		t.Errorf("NATS.URL = %q", cfg.NATS.URL)
	}
	if len(cfg.Elasticsearch.Addresses) != 1 || cfg.Elasticsearch.Addresses[0] != "http://localhost:9200" {
		t.Errorf("Elasticsearch.Addresses = %q", cfg.Elasticsearch.Addresses)
	}
}

func TestEmptyNATSURLIsRefused(t *testing.T) {
	t.Setenv("NATS_URL", "")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "NATS_URL") {
		t.Fatalf("Load accepted an empty NATS_URL (err = %v)", err)
	}
}

// An empty list made the Elasticsearch client fall back to localhost quietly.
func TestEmptyElasticsearchAddressesAreRefused(t *testing.T) {
	for _, value := range []string{"", " , "} {
		t.Setenv("ELASTICSEARCH_ADDRESSES", value)
		if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "ELASTICSEARCH_ADDRESSES") {
			t.Fatalf("Load accepted ELASTICSEARCH_ADDRESSES=%q (err = %v)", value, err)
		}
	}
}

// nats.Connect takes a comma-separated server list and trims each entry; the
// nats.go README writes one with spaces. The config must accept what it does.
func TestNATSServerListIsAccepted(t *testing.T) {
	list := "nats://a:4222, nats://b:4222"
	t.Setenv("NATS_URL", list)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load refused a NATS server list: %v", err)
	}
	if cfg.NATS.URL != list {
		t.Fatalf("NATS.URL = %q, want %q", cfg.NATS.URL, list)
	}
}

func TestBlankNATSURLIsRefused(t *testing.T) {
	t.Setenv("NATS_URL", "   ")
	if _, err := Load(""); err == nil || !strings.Contains(err.Error(), "NATS_URL") {
		t.Fatalf("Load accepted a blank NATS_URL (err = %v)", err)
	}
}

// A malformed URL is refused by name. Its value may carry a password, so the
// error must not repeat it.
func TestMalformedURLsAreRefusedWithoutEchoingThem(t *testing.T) {
	for key, value := range map[string]string{
		"NATS_URL":                "nats://user:pass@bad host:4222",
		"ELASTICSEARCH_ADDRESSES": "https://user:pass@bad host:9200",
	} {
		unsetEnv(t, "NATS_URL", "ELASTICSEARCH_ADDRESSES")
		t.Setenv(key, value)
		_, err := Load("")
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Fatalf("Load accepted %s=%q (err = %v)", key, value, err)
		}
		if strings.Contains(err.Error(), "pass") {
			t.Fatalf("the error for %s repeats its credentials: %v", key, err)
		}
	}
}

// url.Parse accepts almost anything. A value with no host, or an Elasticsearch
// address with no http or https scheme, would reach the client, which accepts
// it too and fails at the first request instead of at startup.
func TestURLsWithoutAHostAreRefused(t *testing.T) {
	for _, c := range []struct{ key, value string }{
		{"NATS_URL", "nats://"},
		{"NATS_URL", "nats://a:4222, nats://"},
		{"ELASTICSEARCH_ADDRESSES", "not a url"},
		{"ELASTICSEARCH_ADDRESSES", "http://"},
		{"ELASTICSEARCH_ADDRESSES", "https://user:secret@"},
		{"ELASTICSEARCH_ADDRESSES", "localhost:9200"},
	} {
		unsetEnv(t, "NATS_URL", "ELASTICSEARCH_ADDRESSES")
		t.Setenv(c.key, c.value)
		_, err := Load("")
		if err == nil || !strings.Contains(err.Error(), c.key) {
			t.Errorf("Load accepted %s=%q (err = %v)", c.key, c.value, err)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("the error for %s repeats its credentials: %v", c.key, err)
		}
	}
}

// nats.Connect adds nats:// to a server written without a scheme.
func TestNATSServerWithoutASchemeIsAccepted(t *testing.T) {
	unsetEnv(t, "NATS_URL", "ELASTICSEARCH_ADDRESSES")
	t.Setenv("NATS_URL", "localhost:4222")
	if _, err := Load(""); err != nil {
		t.Fatalf("Load refused NATS_URL=localhost:4222: %v", err)
	}
}

// Both URLs can carry credentials, so the committed file must not set them.
func TestConfigFileCannotSetMessagingURLs(t *testing.T) {
	unsetEnv(t, "NATS_URL", "ELASTICSEARCH_ADDRESSES")
	for name, body := range map[string]string{
		"nats":          "nats:\n  url: nats://user:pass@prod:4222\n",
		"elasticsearch": "elasticsearch:\n  addresses:\n    - https://user:pass@es:9200\n",
	} {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: Load accepted a URL from the committed config file", name)
		}
	}
}
`

// A shutdown hook that only calls conn.Drain returns while subscriptions are
// still handling messages, and the process exits under them (#33).
func TestRenderedNATSDrainWaitsForTheConnectionToClose(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "nats")
	renderedPackageTest(t, svc, []string{"adapter/natshandler/drain.go"}, natsGoMod, natsDrainBehaviourTest)
}

const natsGoMod = "module example.com/rendered\n\ngo 1.22\n\nrequire github.com/nats-io/nats.go v1.56.0\n"

const natsDrainBehaviourTest = `import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// fakeServer speaks enough of the NATS protocol for a client to connect and
// drain: it sends INFO and answers PING with PONG while answer is true.
func fakeServer(t *testing.T, answer *atomic.Bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if _, err := c.Write([]byte("INFO {\"server_id\":\"fake\",\"version\":\"2.10.0\",\"max_payload\":1048576}\r\n")); err != nil {
					return
				}
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if strings.HasPrefix(line, "PING") && answer.Load() {
						if _, err := c.Write([]byte("PONG\r\n")); err != nil {
							return
						}
					}
				}
			}(c)
		}
	}()
	return "nats://" + ln.Addr().String()
}

func TestDrainReturnsOnceTheConnectionHasClosed(t *testing.T) {
	var answer atomic.Bool
	answer.Store(true)
	conn, err := nats.Connect(fakeServer(t, &answer))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := Drain(ctx, conn); err != nil {
		t.Fatalf("Drain: %v", err)
	}
	if !conn.IsClosed() {
		t.Fatal("Drain returned before the connection closed")
	}
}

// nats.go reports its own drain failures only to an async error callback and
// closes the connection anyway. Drain must not call that a clean shutdown.
func TestDrainReportsAFlushThatTimedOut(t *testing.T) {
	var answer atomic.Bool
	answer.Store(true)
	conn, err := nats.Connect(fakeServer(t, &answer))
	if err != nil {
		t.Fatal(err)
	}
	answer.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := Drain(ctx, conn); err == nil {
		t.Fatal("Drain returned nil although the final flush timed out")
	}
}

// A server that stops answering makes the client's final flush wait 5s. The
// shutdown deadline must win: close the connection and report it.
func TestDrainClosesTheConnectionWhenTheDeadlinePasses(t *testing.T) {
	var answer atomic.Bool
	answer.Store(true)
	conn, err := nats.Connect(fakeServer(t, &answer))
	if err != nil {
		t.Fatal(err)
	}
	answer.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = Drain(ctx, conn)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Drain = %v, want the deadline error", err)
	}
	if !conn.IsClosed() {
		t.Fatal("the connection was left open after the deadline")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Drain took %s, ignoring the deadline", elapsed)
	}
}
`
