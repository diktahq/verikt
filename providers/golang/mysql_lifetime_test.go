package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MYSQL_CONN_MAX_LIFETIME is read into the config in seconds. bootstrap must
// pass it to the pool as a duration, or the documented override does nothing.
func TestBootstrapPassesTheMySQLConnectionLifetime(t *testing.T) {
	svc := scaffoldArch(t, "hexagonal", "platform,bootstrap,mysql")
	data, err := os.ReadFile(filepath.Join(svc, "internal", "bootstrap", "bootstrap.go"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "ConnMaxLifetime: time.Duration(cfg.MySQL.ConnMaxLifetime) * time.Second"; !strings.Contains(string(data), want) {
		t.Errorf("bootstrap.go does not pass the lifetime as %q", want)
	}
}
