package datasource

import "testing"

// A database name is the connection in one engine and a default in the rest. Only the first may be
// refused for being empty, and which one it is belongs in the registry rather than in a form.
func TestANameIsRequiredOnlyWhereItIsTheConnection(t *testing.T) {
	for _, engine := range []Engine{MySQL, StarRocks, Doris, ClickHouse} {
		if RequiresDatabase(engine) {
			t.Fatalf("%s was said to need a database name", engine)
		}
	}
	if !RequiresDatabase(PostgreSQL) {
		t.Fatal("postgres was said to accept no database name")
	}
	if RequiresDatabase(Engine("oracle")) {
		t.Fatal("an engine nobody has heard of was said to need a database name")
	}
}

// The console draws its form from Engines(), so the answer it gets has to be the same one the
// service refuses on: a list that disagreed with RequiresDatabase would be a form nobody can save.
func TestTheConsoleIsToldTheSameRule(t *testing.T) {
	for _, item := range Engines() {
		if want := RequiresDatabase(Engine(item.Key)); item.RequiresDatabase != want {
			t.Fatalf("%s: console says %v, service says %v", item.Key, item.RequiresDatabase, want)
		}
	}
}
