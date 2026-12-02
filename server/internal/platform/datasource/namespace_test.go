package datasource

import (
	"slices"
	"testing"
)

func TestCatalogDiscovery(t *testing.T) {
	for _, test := range []struct {
		engine  Engine
		columns []string
		rows    [][]any
		want    []string
	}{
		{StarRocks, []string{"Catalog", "Type"}, [][]any{{"lake", "Iceberg"}, {"default_catalog", "Internal"}}, []string{"default_catalog", "lake"}},
		{Doris, []string{"CatalogId", "CatalogName", "Type"}, [][]any{{1, "lake", "iceberg"}, {0, "internal", "internal"}}, []string{"internal", "lake"}},
	} {
		t.Run(string(test.engine), func(t *testing.T) {
			statement, err := CatalogsStatement(test.engine)
			if err != nil || statement != "SHOW CATALOGS" {
				t.Fatalf("catalog statement = %q, %v", statement, err)
			}
			got, err := ReadCatalogNames(test.columns, test.rows)
			if err != nil || !slices.Equal(got, test.want) {
				t.Fatalf("catalog names = %v, %v; want %v", got, err, test.want)
			}
		})
	}
	if _, err := CatalogsStatement(PostgreSQL); err == nil {
		t.Fatal("PostgreSQL accepted catalog discovery")
	}
}

// A namespace is the one place that knows a catalog makes a name three parts long: every question
// about the catalogue is asked through it, and answered in the engine's own words.
func TestANamespaceAsksInTheEnginesOwnWords(t *testing.T) {
	lake := NewNamespace("lakehouse", "analytics")

	databases, err := lake.Databases(StarRocks)
	if err != nil {
		t.Fatalf("databases: %v", err)
	}
	if databases != "SHOW DATABASES FROM `lakehouse`" {
		t.Errorf("databases asked %q", databases)
	}

	tables, err := lake.Tables(StarRocks)
	if err != nil {
		t.Fatalf("tables: %v", err)
	}
	if tables != "SHOW TABLES FROM `lakehouse`.`analytics`" {
		t.Errorf("tables asked %q", tables)
	}

	columns, err := lake.Columns(StarRocks, "orders")
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	if columns != "DESC `lakehouse`.`analytics`.`orders`" {
		t.Errorf("columns asked %q", columns)
	}

	// A table that names its own database wins over the connection's.
	other, err := lake.Columns(StarRocks, "other.orders")
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	if other != "DESC `lakehouse`.`other`.`orders`" {
		t.Errorf("a qualified table asked %q", other)
	}
}

// A connection that names no catalog keeps the catalogue view it always had, and never reaches for
// one: the place it reads is the engine's own.
func TestANamespaceWithoutACatalogKeepsTheEnginesView(t *testing.T) {
	own := NewNamespace("", "analytics")
	tables, err := own.Tables(StarRocks)
	if err != nil {
		t.Fatalf("tables: %v", err)
	}
	if !contains(tables, "FROM information_schema.tables") {
		t.Errorf("tables asked %q", tables)
	}
	if next := own.Session(StarRocks); len(next) != 0 {
		t.Errorf("a connection with no catalog ran %v", next)
	}
}

// The catalog and the database are session state: the catalog cannot go in the address, because the
// driver resolves a database named there inside the engine's own catalog.
func TestASessionSelectsTheCatalogThenTheDatabase(t *testing.T) {
	session := NewNamespace("lakehouse", "analytics").Session(StarRocks)
	if len(session) != 2 || session[0] != "SET CATALOG lakehouse" || session[1] != "USE `analytics`" {
		t.Fatalf("session %v", session)
	}
	// An engine without catalogs has nothing to select.
	if next := NewNamespace("lakehouse", "analytics").Session(MySQL); len(next) != 0 {
		t.Fatalf("mysql ran %v", next)
	}
}

// Both answers are read in the one place that knows which shape it asked for: a single column is the
// name of the thing, three is a row of a catalogue view.
func TestANamespaceReadsBothShapes(t *testing.T) {
	lake := NewNamespace("lakehouse", "analytics")
	shown := lake.ReadTables([][]any{{"orders"}, {"visits"}})
	if len(shown) != 2 || shown[0].Schema != "analytics" || shown[0].Name != "orders" {
		t.Fatalf("SHOW TABLES read as %+v", shown)
	}

	// With no database chosen the one column was a database name.
	bare := NewNamespace("lakehouse", "").ReadTables([][]any{{"analytics"}})
	if len(bare) != 1 || bare[0].Schema != "analytics" || bare[0].Name != "" {
		t.Fatalf("SHOW DATABASES read as %+v", bare)
	}

	viewed := lake.ReadTables([][]any{{"analytics", "orders", "BASE TABLE"}})
	if len(viewed) != 1 || viewed[0].Type != "BASE TABLE" {
		t.Fatalf("information_schema read as %+v", viewed)
	}
}

func contains(haystack, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
