package sources

import "testing"

// A database name is a default for the MySQL family and ClickHouse, so a form may leave it empty and
// one connection may cover a whole cluster. PostgreSQL is the name of the connection rather than a
// default inside it, and a connection without one is not a connection — that has to be refused here,
// before a password is sealed and a row is written.
func TestAConnectionMayNameNoDatabaseExceptInPostgres(t *testing.T) {
	for _, engine := range []string{"mysql", "starrocks", "doris", "clickhouse"} {
		fields := map[string]string{}
		(&SourceService{}).validateConnection(fields,
			&DataSourceWrite{Engine: engine, Host: "db.internal", Username: "svc"})
		if problem, refused := fields["database"]; refused {
			t.Fatalf("%s was refused without a database: %s", engine, problem)
		}
	}

	fields := map[string]string{}
	(&SourceService{}).validateConnection(fields,
		&DataSourceWrite{Engine: "postgresql", Host: "db.internal", Username: "svc"})
	if fields["database"] == "" {
		t.Fatal("a postgres connection was accepted with no database")
	}
}

// Naming one is still an answer, and it is the answer that keeps the old behaviour: the catalogue
// describes that database and nothing else.
func TestNamingADatabaseIsStillAcceptedEverywhere(t *testing.T) {
	for _, engine := range []string{"mysql", "starrocks", "doris", "clickhouse", "postgresql"} {
		fields := map[string]string{}
		(&SourceService{}).validateConnection(fields,
			&DataSourceWrite{Engine: engine, Host: "db.internal", Database: "shop", Username: "svc"})
		if problem, refused := fields["database"]; refused {
			t.Fatalf("%s refused a database name: %s", engine, problem)
		}
	}
}
