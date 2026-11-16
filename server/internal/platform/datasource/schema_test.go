package datasource

import (
	"strings"
	"testing"
)

// Every dialect spells "what tables do you have" differently, and none of them is a thing a
// model should be guessing at.
func TestSchemaStatementSpeaksEachDialect(t *testing.T) {
	cases := []struct {
		engine Engine
		want   []string
	}{
		{PostgreSQL, []string{"information_schema.tables", "pg_catalog"}},
		{MySQL, []string{"information_schema.tables", "table_schema NOT IN"}},
		{StarRocks, []string{"information_schema.tables", "table_schema NOT IN"}},
		{Doris, []string{"information_schema.tables", "table_schema NOT IN"}},
		{ClickHouse, []string{"system.tables", "database NOT IN"}},
	}
	for _, one := range cases {
		got, err := SchemaStatement(one.engine, "", "")
		if err != nil {
			t.Fatalf("%s refused: %v", one.engine, err)
		}
		for _, fragment := range one.want {
			if !strings.Contains(got, fragment) {
				t.Fatalf("%s: %q does not mention %q", one.engine, got, fragment)
			}
		}
	}
}

// A connection that names a database describes that database; one that names none describes
// everything the credential reaches. Two different questions, and the answer has to differ.
func TestAListingIsScopedToTheNamedDatabase(t *testing.T) {
	for _, engine := range []Engine{MySQL, StarRocks, Doris} {
		scoped, err := SchemaStatement(engine, "shop", "")
		if err != nil {
			t.Fatalf("%s refused: %v", engine, err)
		}
		if !strings.Contains(scoped, "table_schema = 'shop'") || strings.Contains(scoped, "NOT IN") {
			t.Fatalf("%s scoped = %q", engine, scoped)
		}
	}

	scoped, err := SchemaStatement(ClickHouse, "shop", "")
	if err != nil {
		t.Fatalf("clickhouse refused: %v", err)
	}
	if !strings.Contains(scoped, "database = 'shop'") || strings.Contains(scoped, "NOT IN") {
		t.Fatalf("clickhouse scoped = %q", scoped)
	}
}

// A Postgres session is already one database: the name selected it when the connection opened, and
// no qualifier crosses it, so mentioning the name in the statement would only suggest otherwise.
func TestPostgresIgnoresTheNameItIsAlreadyIn(t *testing.T) {
	got, err := SchemaStatement(PostgreSQL, "shop", "")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if strings.Contains(got, "shop") {
		t.Fatalf("postgres named a database in %q", got)
	}
}

// An unqualified table on a connection with a default is that default's table; the scope is written
// out rather than asked of the session, so the catalogue describes the row and not the socket.
func TestAnUnqualifiedTableTakesTheConnectionsDefault(t *testing.T) {
	got, err := SchemaStatement(MySQL, "shop", "orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "table_schema = 'shop'") || !strings.Contains(got, "'orders'") {
		t.Fatalf("mysql columns = %q", got)
	}

	got, err = SchemaStatement(ClickHouse, "shop", "orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "database = 'shop'") || !strings.Contains(got, "'orders'") {
		t.Fatalf("clickhouse columns = %q", got)
	}

	// Neither a qualified name nor a default: the session's own answer is the only one left, and on
	// a connection that selected nothing it matches nothing rather than another database's table.
	got, err = SchemaStatement(MySQL, "", "orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "table_schema = database()") {
		t.Fatalf("mysql unscoped columns = %q", got)
	}
}

// One table is a different question from all of them: the columns, in order.
func TestOneTableIsItsColumns(t *testing.T) {
	got, err := SchemaStatement(PostgreSQL, "", "orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "information_schema.columns") || !strings.Contains(got, "'orders'") {
		t.Fatalf("a table description = %q", got)
	}

	got, err = SchemaStatement(ClickHouse, "", "shop.orders")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "system.columns") || !strings.Contains(got, "'shop'") ||
		!strings.Contains(got, "'orders'") {
		t.Fatalf("a qualified ClickHouse table = %q", got)
	}
}

// The name goes inside a literal, so what may appear in it is decided here rather than trusted.
func TestATableNameIsCheckedBeforeItIsQuoted(t *testing.T) {
	refused := []string{
		"orders; drop table users",
		"orders'",
		"orders --",
		"a.b.c",
		"orders(",
	}
	for _, name := range refused {
		if _, err := SchemaStatement(PostgreSQL, "", name); err == nil {
			t.Fatalf("%q was accepted as a table name", name)
		}
	}

	// What is allowed keeps its dot as a schema separator, and every part of it appears quoted.
	allowed := map[string][]string{
		"orders":              {"'orders'"},
		"public.orders":       {"'public'", "'orders'"},
		"shop_v2.orders_2026": {"'shop_v2'", "'orders_2026'"},
		"orders$1":            {"'orders$1'"},
	}
	for name, literals := range allowed {
		statement, err := SchemaStatement(PostgreSQL, "", name)
		if err != nil {
			t.Fatalf("%q was refused: %v", name, err)
		}
		for _, literal := range literals {
			if !strings.Contains(statement, literal) {
				t.Fatalf("%q does not appear as %s: %q", name, literal, statement)
			}
		}
	}
}

// A dialect the registry does not have is a bug on the caller's side, not a statement to send.
func TestAnUnknownDialectIsRefused(t *testing.T) {
	if _, err := SchemaStatement(Engine("oracle"), "", ""); err == nil {
		t.Fatal("an unknown dialect was accepted")
	}
}

// A question author cannot see a table, and the engine already knows how to describe one. What the
// platform needs to know is only which sentence to ask.
func TestDefinitionStatementNamesTheTableTheWayEachEngineReadsIt(t *testing.T) {
	cases := []struct {
		engine   Engine
		database string
		table    string
		want     string
	}{
		{StarRocks, "facetivo_demo", "dws_tag_bitmap", "SHOW CREATE TABLE `facetivo_demo`.`dws_tag_bitmap`"},
		{StarRocks, "", "dws_tag_bitmap", "SHOW CREATE TABLE `dws_tag_bitmap`"},
		{MySQL, "", "dws_tag_bitmap", "SHOW CREATE TABLE `dws_tag_bitmap`"},
		{Doris, "demo", "bits", "SHOW CREATE TABLE `demo`.`bits`"},
		{ClickHouse, "demo", "bits", "SHOW CREATE TABLE `demo`.`bits`"},
	}
	for _, one := range cases {
		got, err := DefinitionStatement(one.engine, one.database, one.table)
		if err != nil {
			t.Fatalf("%s: %v", one.engine, err)
		}
		if got != one.want {
			t.Errorf("%s = %q, want %q", one.engine, got, one.want)
		}
	}

	// Postgres has no such statement; the catalogue answers the same two questions — the columns and
	// what is indexed on them.
	got, err := DefinitionStatement(PostgreSQL, "analytics", "orders")
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"format_type(", "pg_get_indexdef(", "'analytics'", "'orders'"} {
		if !strings.Contains(got, wanted) {
			t.Errorf("postgres ddl is missing %s: %s", wanted, got)
		}
	}

	if _, err := DefinitionStatement(StarRocks, "", "orders; drop table users"); err == nil {
		t.Error("a name that is not a table name was accepted")
	}
	if _, err := DefinitionStatement(StarRocks, "", ""); err == nil {
		t.Error("an empty table was accepted")
	}
}
