package dialect

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// A local table is rows the platform keeps itself: an enumeration or a mapping, edited in a form and
// inlined into the statement a question sends. It is not a connection — nothing is materialised
// anywhere and no engine is asked to hold it — so the only thing to decide is how its rows are
// written as constants in the dialect of whoever will read them.
type LocalTable struct {
	Columns []LocalColumn
	Rows    [][]any
}

// LocalColumn is one column of that table: what it is called, and which of the four kinds of value it
// holds. The kind is the platform's, not an engine's; the engine's own spelling is looked up where it
// is written.
type LocalColumn struct {
	Name string
	Type string
}

// localTypes is the one place that knows what an engine calls the kinds of value a form can author.
// Every engine here needs explicit casts for these rows to compare and aggregate correctly: a `date`
// column read as text compares as text, and `'2026-09-30' >= '2026-09-01 00:00:00'` is true by luck.
var localTypes = map[string]map[string]string{
	"postgresql": {
		datasource.TypeText:    "text",
		// Double rather than numeric: a sum or an average over these rows comes back as a number the
		// platform can compare, where `numeric` arrives as decimal text through the driver. The other
		// engines here are already double, so this is also the same answer from every dialect.
		datasource.TypeNumber:  "double precision",
		datasource.TypeBoolean: "boolean",
		datasource.TypeDate:    "date",
		datasource.TypeTime:    "time",
		datasource.TypeInstant: "timestamptz",
	},
	"mysql": {
		datasource.TypeText:    "CHAR",
		datasource.TypeNumber:  "DOUBLE",
		datasource.TypeBoolean: "SIGNED",
		datasource.TypeDate:    "DATE",
		datasource.TypeTime:    "TIME",
		datasource.TypeInstant: "DATETIME",
	},
	"starrocks": {
		datasource.TypeText:    "VARCHAR(65533)",
		datasource.TypeNumber:  "DOUBLE",
		datasource.TypeBoolean: "BOOLEAN",
		datasource.TypeDate:    "DATE",
		datasource.TypeTime:    "VARCHAR(32)",
		datasource.TypeInstant: "DATETIME",
	},
	"doris": {
		datasource.TypeText:    "VARCHAR(65533)",
		datasource.TypeNumber:  "DOUBLE",
		datasource.TypeBoolean: "BOOLEAN",
		datasource.TypeDate:    "DATE",
		datasource.TypeTime:    "VARCHAR(32)",
		datasource.TypeInstant: "DATETIME",
	},
	"clickhouse": {
		datasource.TypeText:    "Nullable(String)",
		datasource.TypeNumber:  "Nullable(Float64)",
		datasource.TypeBoolean: "Nullable(Bool)",
		datasource.TypeDate:    "Nullable(Date)",
		datasource.TypeTime:    "Nullable(String)",
		datasource.TypeInstant: "Nullable(DateTime64(3, 'UTC'))",
	},
}

// localRelation writes the table as a relation each engine accepts.
//
// There is no one spelling: Postgres, StarRocks and Doris read `(VALUES (...)) AS t(c)`, MySQL wants a
// row constructor (`VALUES ROW(...)`), and ClickHouse refuses `VALUES` in FROM entirely, taking
// `values('types', (...))` instead. The casts around the outer select are the same everywhere and are
// the reason this is one function rather than three copies: without them an engine infers text from
// constants, and a local date column then compares against a source date as two different types.
// RenderLocal writes a local table as a relation in this dialect. It is exported for the command that
// checks the statement against real engines, and for tests that must not reach into internals.
func (d Dialect) RenderLocal(table LocalTable, alias string) (string, error) {
	return localRelation(table, alias, d)
}

func localRelation(table LocalTable, alias string, written Dialect) (string, error) {
	cast := localTypes[written.Name]
	if cast == nil {
		cast = localTypes["postgresql"]
	}
	names := make([]string, len(table.Columns))
	kinds := make([]string, len(table.Columns))
	selects := make([]string, len(table.Columns))
	for i, column := range table.Columns {
		if !PlainName(column.Name) {
			return "", fmt.Errorf("%q is not a column name this build will write into a statement", column.Name)
		}
		names[i] = written.Quote(column.Name)
		kinds[i] = cast[column.Type]
		if kinds[i] == "" {
			// A column the platform cannot author a bare value for is read as text: the form could not
			// have produced anything else.
			kinds[i] = cast[datasource.TypeText]
		}
		if written.Name == "mysql" && column.Type == datasource.TypeText {
			// MySQL decides a comparison's collation from the sides it is given, and a CAST is
			// "implicit" — the same weight as a column — so a cast literal against a column of another
			// collation is an "illegal mix". A plain string literal is "coercible", which is the weight
			// that lets the column's own collation win. Text is the only kind where this matters: a
			// number has no collation to mix.
			selects[i] = names[i] + " AS " + names[i]
			continue
		}
		selects[i] = "CAST(" + names[i] + " AS " + kinds[i] + ") AS " + names[i]
	}

	quoted := written.Quote(alias)
	var source string
	switch {
	case len(table.Rows) == 0:
		// No rows is a table with no rows, not a statement with no syntax: each column is declared and
		// nothing is kept, which reads as an empty relation under a join.
		declared := make([]string, len(names))
		for i, name := range names {
			declared[i] = "CAST(NULL AS " + kinds[i] + ") AS " + name
		}
		source = "(SELECT " + strings.Join(declared, ", ") + " WHERE " + falsehood(written.Name) + ") AS " + quoted
	case written.Name == "clickhouse":
		cells := make([][]string, len(table.Rows))
		for r, row := range table.Rows {
			for i := range table.Columns {
				var value any
				if i < len(row) {
					value = row[i]
				}
				cells[r] = append(cells[r], localLiteral(table.Columns[i].Type, value, written))
			}
		}
		types := make([]string, len(names))
		for i := range names {
			// The structure is one string ClickHouse parses itself, so the name is quoted there too:
			// `label 说明 String` is read as three tokens and the tuple stops matching the structure.
			types[i] = written.Quote(table.Columns[i].Name) + " " + kinds[i]
		}
		rows := make([]string, len(cells))
		for r := range cells {
			rows[r] = "(" + strings.Join(cells[r], ", ") + ")"
		}
		source = "values('" + strings.Join(types, ", ") + "', " + strings.Join(rows, ", ") + ") AS " + quoted
	case written.Name == "mysql":
		rows := make([]string, len(table.Rows))
		for r, row := range table.Rows {
			cells := make([]string, len(table.Columns))
			for i := range table.Columns {
				var value any
				if i < len(row) {
					value = row[i]
				}
				cells[i] = localLiteral(table.Columns[i].Type, value, written)
			}
			rows[r] = "ROW(" + strings.Join(cells, ", ") + ")"
		}
		source = "(VALUES " + strings.Join(rows, ", ") + ") AS " + quoted + "(" + strings.Join(names, ", ") + ")"
	case written.Name == "doris":
		// Doris takes neither `VALUES (...)` nor `VALUES ROW(...)` in FROM — it answers "do not
		// implemented" to both — so its rows arrive as a union of single-row selects.
		rows := make([]string, len(table.Rows))
		for r, row := range table.Rows {
			cells := make([]string, len(table.Columns))
			for i := range table.Columns {
				var value any
				if i < len(row) {
					value = row[i]
				}
				cells[i] = localLiteral(table.Columns[i].Type, value, written)
			}
			named := make([]string, len(cells))
			for i := range cells {
				named[i] = cells[i] + " AS " + names[i]
			}
			rows[r] = "SELECT " + strings.Join(named, ", ")
		}
		source = "(" + strings.Join(rows, " UNION ALL ") + ") AS " + quoted
	default: // Postgres, StarRocks
		rows := make([]string, len(table.Rows))
		for r, row := range table.Rows {
			cells := make([]string, len(table.Columns))
			for i := range table.Columns {
				var value any
				if i < len(row) {
					value = row[i]
				}
				cells[i] = localLiteral(table.Columns[i].Type, value, written)
			}
			rows[r] = "(" + strings.Join(cells, ", ") + ")"
		}
		source = "(VALUES " + strings.Join(rows, ", ") + ") AS " + quoted + "(" + strings.Join(names, ", ") + ")"
	}
	return "SELECT " + strings.Join(selects, ", ") + " FROM " + source, nil
}

// falsehood is the word each engine accepts for "nothing", which is the one place an empty relation
// can still declare its columns.
func falsehood(engine string) string {
	if engine == "clickhouse" {
		return "0"
	}
	return "FALSE"
}

// localLiteral is one cell as a constant of this engine. NULL stays NULL rather than becoming an
// empty string: an absent value and an empty one are different answers to most questions.
func localLiteral(kind string, value any, written Dialect) string {
	if value == nil {
		return "NULL"
	}
	text := ""
	switch typed := value.(type) {
	case string:
		text = typed
	case bool:
		if typed {
			text = "true"
		} else {
			text = "false"
		}
	case float64:
		text = strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		text = strconv.Itoa(typed)
	case int64:
		text = strconv.FormatInt(typed, 10)
	default:
		text = ""
	}
	if text == "" && value != "" {
		return "NULL"
	}
	written_, ok := written.Literal(kind, text)
	if !ok {
		return "NULL"
	}
	return written_
}
