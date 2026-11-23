package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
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

func TestSchemaStatementReadsCompleteNativeTypes(t *testing.T) {
	for _, engine := range []Engine{StarRocks, Doris} {
		statement, err := SchemaStatement(engine, "analytics", "Events")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(statement, "column_type AS data_type") ||
			!strings.Contains(statement, "table_name = 'Events'") {
			t.Fatalf("%s does not read full native types: %s", engine, statement)
		}
	}
}

func TestDescribePreservesFullShapeAndNativeCase(t *testing.T) {
	for _, engine := range []Engine{StarRocks, Doris} {
		rows := &describeTypeRows{
			names: []string{"Profile", "Tags", "Lookup", "UserID", "Opaque", "BareStruct", "BareArray", "BareMap"},
			types: []string{
				"STRUCT<UserID INT, Details STRUCT<DisplayName STRING>>",
				"ARRAY<STRUCT<LocalName STRING>>",
				"MAP<VARCHAR(32),ARRAY<STRUCT<Amount DECIMAL(18,2)>>>",
				"BIGINT", "OpaqueType", "STRUCT", "ARRAY", "MAP",
			},
		}
		connector := &describeTypeConnector{rows: rows}
		db := sql.OpenDB(connector)
		t.Cleanup(func() { db.Close() })
		got, err := Describe(context.Background(), engine, db, " SELECT * FROM Events; ", 0)
		if err != nil {
			t.Fatalf("%s: %v", engine, err)
		}
		if connector.statement != "SELECT * FROM (SELECT * FROM Events) AS described_row LIMIT 0" || !rows.closed {
			t.Fatalf("statement = %q, rows closed = %v", connector.statement, rows.closed)
		}
		if len(got) != len(rows.names) {
			t.Fatalf("columns = %+v", got)
		}
		for i, column := range got {
			shape, err := ParseType(engine, rows.types[i])
			if err != nil {
				t.Fatal(err)
			}
			want := Column{Name: rows.names[i], Type: rows.types[i], DataType: TypeOf(engine, rows.types[i]), Shape: &shape}
			if !reflect.DeepEqual(column, want) {
				t.Errorf("%s column %d: got %+v, want %+v", engine, i, column, want)
			}
		}
		if got[2].Shape.Kind != TypeMap || got[2].Shape.Value.Element.Fields[0].Name != "Amount" ||
			got[0].Shape.Fields[1].Type.Fields[0].Name != "DisplayName" {
			t.Fatalf("nested shapes were lost: %+v", got)
		}
	}
}

func TestDescribeOnlyNormalizesKnownPostgresPrimitives(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   string
		kind   string
	}{
		{PostgreSQL, "INT4", "int4", TypeNumber}, {PostgreSQL, "JSONB", "jsonb", TypeJSON},
		{PostgreSQL, "ARRAY", "ARRAY", TypeArray}, {PostgreSQL, "_OpaqueType", "_OpaqueType", TypeArray},
		{PostgreSQL, "OpaqueType", "OpaqueType", TypeOther},
		{MySQL, "VARCHAR", "VARCHAR", TypeText}, {ClickHouse, "Map(String, UInt8)", "Map(String, UInt8)", TypeOther},
		{ClickHouse, "map", "map", TypeOther}, {ClickHouse, "Array(OpaqueType)", "Array(OpaqueType)", TypeArray},
		{StarRocks, "OpaqueType", "OpaqueType", TypeOther}, {Doris, "", "", TypeOther},
	}
	for _, one := range cases {
		rows := &describeTypeRows{names: []string{"OriginalCase"}, types: []string{one.native}}
		db := sql.OpenDB(&describeTypeConnector{rows: rows})
		t.Cleanup(func() { db.Close() })
		got, err := Describe(context.Background(), one.engine, db, "SELECT OriginalCase", 0)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s %s: columns %+v, err %v", one.engine, one.native, got, err)
		}
		wantShape := &TypeShape{Kind: one.kind, NativeType: one.want}
		if got[0].Name != "OriginalCase" || got[0].Type != one.want ||
			got[0].DataType != one.kind || !reflect.DeepEqual(got[0].Shape, wantShape) {
			t.Errorf("%s %s: column %+v, shape %+v", one.engine, one.native, got[0], got[0].Shape)
		}
	}
}

func TestDescribeReliableArrayElements(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   TypeShape
	}{
		{PostgreSQL, "_INT4", TypeShape{
			Kind: TypeArray, NativeType: "_INT4",
			Element: &TypeShape{Kind: TypeNumber, NativeType: "INT4"},
		}},
		{PostgreSQL, "VARCHAR(32)[]", TypeShape{
			Kind: TypeArray, NativeType: "VARCHAR(32)[]",
			Element: &TypeShape{Kind: TypeText, NativeType: "VARCHAR(32)"},
		}},
		{ClickHouse, "Array(Array(String))", TypeShape{
			Kind: TypeArray, NativeType: "Array(Array(String))",
			Element: &TypeShape{
				Kind: TypeArray, NativeType: "Array(String)",
				Element: &TypeShape{Kind: TypeText, NativeType: "String"},
			},
		}},
	}
	for _, one := range cases {
		rows := &describeTypeRows{names: []string{"OriginalCase"}, types: []string{one.native}}
		db := sql.OpenDB(&describeTypeConnector{rows: rows})
		t.Cleanup(func() { db.Close() })
		columns, err := Describe(context.Background(), one.engine, db, "SELECT OriginalCase", 0)
		if err != nil || len(columns) != 1 {
			t.Fatalf("%s: columns %+v, err %v", one.engine, columns, err)
		}
		want := Column{Name: "OriginalCase", Type: one.native, DataType: TypeArray, Shape: &one.want}
		if !reflect.DeepEqual(columns[0], want) {
			t.Errorf("%s: reliable array metadata = %+v", one.engine, columns[0])
		}
	}
	statement, err := SchemaStatement(PostgreSQL, "", "public.Events")
	if err != nil || !strings.Contains(statement, "WHEN data_type = 'ARRAY' THEN udt_name") {
		t.Errorf("PostgreSQL catalogue lost reliable array element type: %q, err %v", statement, err)
	}
}

func TestDescribeRejectsInvalidComplexNativeTypes(t *testing.T) {
	for _, engine := range []Engine{StarRocks, Doris} {
		for _, native := range []string{"STRUCT<UserID INT> junk", "ARRAY<>", "MAP<INT,STRUCT<Name STRING>"} {
			rows := &describeTypeRows{names: []string{"Valid", "BadCase"}, types: []string{"INT", native}}
			db := sql.OpenDB(&describeTypeConnector{rows: rows})
			t.Cleanup(func() { db.Close() })
			got, err := Describe(context.Background(), engine, db, "SELECT * FROM Events", 0)
			if err == nil || got != nil || !strings.Contains(err.Error(), `column "BadCase"`) ||
				!strings.Contains(err.Error(), "invalid native type") || !rows.closed {
				t.Fatalf("%s %q: columns %+v, err %v, closed %v", engine, native, got, err, rows.closed)
			}
		}
	}
}

// The SQL driver reports only metadata so the test exercises Describe instead of duplicating its assembly logic.
type describeTypeConnector struct {
	rows      *describeTypeRows
	statement string
}

func (c *describeTypeConnector) Connect(context.Context) (driver.Conn, error) {
	return &describeTypeConn{connector: c}, nil
}

func (c *describeTypeConnector) Driver() driver.Driver { return describeTypeDriver{} }

type describeTypeDriver struct{}

func (describeTypeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("use connector")
}

type describeTypeConn struct{ connector *describeTypeConnector }

func (*describeTypeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported")
}

func (*describeTypeConn) Close() error { return nil }
func (*describeTypeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("transactions are not supported")
}

func (c *describeTypeConn) QueryContext(_ context.Context, statement string, _ []driver.NamedValue) (driver.Rows, error) {
	c.connector.statement = statement
	return c.connector.rows, nil
}

type describeTypeRows struct {
	names  []string
	types  []string
	closed bool
}

func (r *describeTypeRows) Columns() []string { return r.names }
func (r *describeTypeRows) Close() error {
	r.closed = true
	return nil
}
func (*describeTypeRows) Next([]driver.Value) error { return io.EOF }
func (r *describeTypeRows) ColumnTypeDatabaseTypeName(index int) string {
	return r.types[index]
}



