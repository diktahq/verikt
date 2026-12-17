package golang

import (
	"os"
	"path/filepath"
	"testing"
)

// mongoConnectionProbeTest runs inside a generated project. Connecting needs
// no server for either case: a URI that does not parse fails before dialing.
const mongoConnectionProbeTest = `package mongorepo

import (
	"context"
	"strings"
	"testing"
)

// A malformed URI is often one whose password was not percent-encoded. The
// error is logged at startup, so it must not repeat the password. The driver
// names the fault without the value; this guards that against a change in it
// or in NewMongoClient's wrapping.
func TestAMalformedURIIsReportedWithoutTheCredentials(t *testing.T) {
	for _, uri := range []string{
		"mongodb://app:s3cret%zz@mongodb:27017",
		"mongodb://app:s3cret@x@mongodb:27017",
		"mongodb://app:s3cret/x@mongodb:27017",
		"mongodb://app:s3cret:x@mongodb:27017",
		"mongodb://app:s3cret@mongodb:27017/?authMechanism=bogus",
	} {
		_, _, err := NewMongoClient(context.Background(), ConnectionConfig{URI: uri, Database: "svc"})
		if err == nil {
			t.Error("NewMongoClient accepted a malformed URI")
			continue
		}
		if strings.Contains(err.Error(), "s3cret") {
			t.Errorf("error repeats the password: %v", err)
		}
	}
}

// Shutdown reports a disconnect that fails, so the disconnect returns it.
// This compiles only with that signature.
var _ = func(ctx context.Context) (func(context.Context) error, error) {
	_, disconnect, err := NewMongoClient(ctx, ConnectionConfig{})
	return disconnect, err
}
`

func TestMongoConnectionHidesCredentialsAndReportsDisconnect(t *testing.T) {
	if os.Getenv(buildScaffoldsEnvForTemplates) != "1" {
		t.Skipf("downloads the mongo driver; set %s=1", buildScaffoldsEnvForTemplates)
	}
	svc := scaffoldArch(t, "hexagonal", "platform,bootstrap,http-api,health,mongodb")
	scaffoldedPackageTest(t, svc, map[string]string{
		filepath.Join("adapter", "mongorepo", "connection_probe_test.go"): mongoConnectionProbeTest,
	})
}
