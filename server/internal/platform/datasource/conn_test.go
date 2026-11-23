package datasource

import (
	"strings"
	"testing"
)

// A connection with no database is a connection that has not said which one it defaults to. It still
// has to render: an empty name must not swallow a slash, a port or the parameters, because the only
// thing an operator would see is a driver complaining about a malformed address.
func TestAConnectionWithNoDatabaseStillRenders(t *testing.T) {
	for _, engine := range []Engine{MySQL, StarRocks, Doris} {
		driver, dsn, err := Config{Engine: engine, Host: "db.internal", Port: 3306,
			Username: "svc", Password: "p"}.DSN()
		if err != nil {
			t.Fatalf("%s refused: %v", engine, err)
		}
		if driver != driverMySQL {
			t.Fatalf("%s opened with %q", engine, driver)
		}
		// `user:pass@tcp(host:port)/params` — the slash is still there, with nothing after it.
		if !strings.Contains(dsn, "tcp(db.internal:3306)/") || !strings.Contains(dsn, "parseTime=true") {
			t.Fatalf("%s rendered %q", engine, dsn)
		}
	}

	_, dsn, err := Config{Engine: ClickHouse, Host: "db.internal", Port: 9000,
		Username: "svc", Password: "p"}.DSN()
	if err != nil {
		t.Fatalf("clickhouse refused: %v", err)
	}
	if !strings.HasPrefix(dsn, "clickhouse://svc:p@db.internal:9000/") {
		t.Fatalf("clickhouse rendered %q", dsn)
	}
}

// A name that is there is in the address where the driver expects it, so the two answers stay
// distinguishable rather than both collapsing into "the default".
func TestANamedDatabaseReachesTheDriver(t *testing.T) {
	_, dsn, err := Config{Engine: MySQL, Host: "db.internal", Port: 3306,
		Database: "shop", Username: "svc", Password: "p"}.DSN()
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(dsn, "tcp(db.internal:3306)/shop?") {
		t.Fatalf("mysql rendered %q", dsn)
	}

	_, dsn, err = Config{Engine: ClickHouse, Host: "db.internal", Port: 9000,
		Database: "shop", Username: "svc", Password: "p"}.DSN()
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.HasPrefix(dsn, "clickhouse://svc:p@db.internal:9000/shop?") {
		t.Fatalf("clickhouse rendered %q", dsn)
	}
}

// A connection that reads through an external catalog selects no default database: the driver would
// resolve that name inside default_catalog and refuse the connection with "unknown database", which
// is a fact about the wrong catalog. Every table such a connection touches is named in full anyway.
func TestAnExternalCatalogLeavesNoDefaultDatabase(t *testing.T) {
	_, dsn, err := Config{Engine: StarRocks, Host: "fe.internal", Port: 9030,
		Database: "analytics", Catalog: "lakehouse", Username: "svc", Password: "p"}.DSN()
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(dsn, "tcp(fe.internal:9030)/?") {
		t.Fatalf("starrocks rendered %q", dsn)
	}
	if strings.Contains(dsn, "analytics") {
		t.Fatalf("the database was named anyway: %q", dsn)
	}

	// Without a catalog the name is the default database, exactly as before.
	_, plain, err := Config{Engine: StarRocks, Host: "fe.internal", Port: 9030,
		Database: "analytics", Username: "svc", Password: "p"}.DSN()
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(plain, "tcp(fe.internal:9030)/analytics?") {
		t.Fatalf("without a catalog it rendered %q", plain)
	}
}

