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

// mysqlNegativeConfigTest runs inside a generated project. A negative pool
// setting means "unlimited" or "never expire" to database/sql, the opposite of
// what anyone setting it meant, so NewConnection refuses it before opening.
const mysqlNegativeConfigTest = `package mysqlrepo

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestNewConnectionRefusesANegativePoolSetting(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for name, cfg := range map[string]ConnectionConfig{
		"MaxOpenConns":    {DSN: "u:p@tcp(127.0.0.1:1)/db", MaxOpenConns: -1},
		"MaxIdleConns":    {DSN: "u:p@tcp(127.0.0.1:1)/db", MaxIdleConns: -1},
		"ConnMaxLifetime": {DSN: "u:p@tcp(127.0.0.1:1)/db", ConnMaxLifetime: -time.Second},
	} {
		db, err := NewConnection(cfg, logger)
		if err == nil {
			db.Close()
			t.Errorf("%s: a negative value was accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), name) {
			t.Errorf("%s: the error does not name the setting: %v", name, err)
		}
	}
}
`

func TestMySQLRefusesANegativePoolSetting(t *testing.T) {
	if os.Getenv(buildScaffoldsEnvForTemplates) != "1" {
		t.Skipf("downloads the mysql driver; set %s=1", buildScaffoldsEnvForTemplates)
	}
	svc := scaffoldArch(t, "hexagonal", "mysql")
	scaffoldedPackageTest(t, svc, map[string]string{
		filepath.Join("adapter", "mysqlrepo", "negative_config_test.go"): mysqlNegativeConfigTest,
	})
}
