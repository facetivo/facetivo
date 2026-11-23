package dialect

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// A local table is written as a `VALUES` relation and cast back to the kinds its columns hold. The
// casts are the part that matters: without them an engine reads a date column as text and compares it
// against a source date as two different types.
func TestALocalTableIsWrittenAsValues(t *testing.T) {
	table := LocalTable{
		Columns: []LocalColumn{
			{Name: "code", Type: datasource.TypeText},
			{Name: "amount", Type: datasource.TypeNumber},
		},
		Rows: [][]any{{"a", 1.5}, {"b", nil}},
	}
	got, err := localRelation(table, "lookup", mustDialect(t, "postgresql"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	for _, want := range []string{
		`CAST("code" AS text)`, `CAST("amount" AS double precision)`,
		`VALUES ('a', 1.5), ('b', NULL)`, `AS "lookup"("code", "amount")`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}

	starrocks, err := localRelation(table, "lookup", mustDialect(t, "starrocks"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(starrocks, "CAST(`code` AS VARCHAR(65533))") {
		t.Errorf("starrocks rendered %q", starrocks)
	}
}

// No rows is a table with no rows: the column names and kinds survive, and nothing is kept by the
// filter, so a join against it is empty rather than a syntax error.
func TestAnEmptyLocalTableKeepsItsShape(t *testing.T) {
	table := LocalTable{Columns: []LocalColumn{{Name: "code", Type: datasource.TypeText}}}
	got, err := localRelation(table, "lookup", mustDialect(t, "postgresql"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if !strings.Contains(got, "WHERE FALSE") || !strings.Contains(got, `CAST(NULL AS text) AS "code"`) {
		t.Fatalf("empty table rendered %q", got)
	}
}

// A value the engine's own literal writer refuses becomes NULL rather than an unescaped string.
func TestALocalValueThatCannotBeWrittenIsNull(t *testing.T) {
	table := LocalTable{
		Columns: []LocalColumn{{Name: "code", Type: datasource.TypeText}},
		Rows:    [][]any{{"a\x00b"}},
	}
	got, err := localRelation(table, "lookup", mustDialect(t, "postgresql"))
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if strings.Contains(got, "a\x00b") {
		t.Fatalf("a value with a NUL byte was written as a literal: %q", got)
	}
	if !strings.Contains(got, "VALUES (NULL)") {
		t.Fatalf("rendered %q", got)
	}
}

func mustDialect(t *testing.T, engine string) Dialect {
	t.Helper()
	written, ok := For(datasource.Engine(engine))
	if !ok {
		t.Fatalf("no dialect for %s", engine)
	}
	return written
}

// Each engine is written the way it accepts: MySQL wants a row constructor and ClickHouse refuses
// VALUES in FROM, taking its own table function instead.
func TestEachEngineGetsTheRelationItAccepts(t *testing.T) {
	table := LocalTable{
		Columns: []LocalColumn{{Name: "code", Type: datasource.TypeText}},
		Rows:    [][]any{{"a"}, {"b"}},
	}
	mysql, err := localRelation(table, "lookup", mustDialect(t, "mysql"))
	if err != nil {
		t.Fatalf("mysql: %v", err)
	}
	if !strings.Contains(mysql, "VALUES ROW('a'), ROW('b')") {
		t.Errorf("mysql rendered %q", mysql)
	}

	ch, err := localRelation(table, "lookup", mustDialect(t, "clickhouse"))
	if err != nil {
		t.Fatalf("clickhouse: %v", err)
	}
	// The structure is a string the engine parses, so the name inside it is quoted too: a name with a
	// space or a Chinese character is read as several tokens otherwise.
	if !strings.Contains(ch, `values('"code" Nullable(String)', ('a'), ('b'))`) {
		t.Errorf("clickhouse rendered %q", ch)
	}
	if strings.Contains(ch, "VALUES (") {
		t.Errorf("clickhouse was given a VALUES relation: %q", ch)
	}

	// Doris takes neither spelling: its rows arrive as a union of single-row selects.
	doris, err := localRelation(table, "lookup", mustDialect(t, "doris"))
	if err != nil {
		t.Fatalf("doris: %v", err)
	}
	if !strings.Contains(doris, "(SELECT 'a' AS `code` UNION ALL SELECT 'b' AS `code`)") {
		t.Errorf("doris rendered %q", doris)
	}
	if strings.Contains(doris, "VALUES") {
		t.Errorf("doris was given a VALUES relation: %q", doris)
	}
}

// The relation is a select of its own; the alias belongs to whoever reads it.
func TestTheAliasBelongsToTheCaller(t *testing.T) {
	table := LocalTable{Columns: []LocalColumn{{Name: "code", Type: datasource.TypeText}}, Rows: [][]any{{"a"}}}
	sql, err := mustDialect(t, "postgresql").RenderLocal(table, "values")
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if strings.HasSuffix(sql, `AS "m"`) {
		t.Fatalf("the relation named itself: %q", sql)
	}
}
