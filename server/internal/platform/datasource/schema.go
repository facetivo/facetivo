package datasource

import (
	"fmt"
	"regexp"
	"strings"
)

// What a table is called, and what may appear in one. Dot-separated because that is how a
// person writes "schema.table", and everything here ends up inside a string literal, so the
// shape is checked before anything is quoted.
var (
	tableName = regexp.MustCompile(`^[A-Za-z0-9_$-]+(\.[A-Za-z0-9_$-]+)?$`)
	inList    = regexp.MustCompile(`^[A-Za-z0-9_$-]+$`)
)

// Table is one entry in a catalogue: the schema it lives in, what it is called, and what kind of
// object it is.
type Table struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	Type   string `json:"type"`
}

// SchemaStatement is what to ask an engine to describe itself.
//
// It lives here rather than in the prompt because the answer is not one query: Postgres keeps
// tables in `information_schema`, ClickHouse keeps them in `system.tables` and its columns in
// `system.columns` with types as strings, MySQL has no per-database schema in the same sense.
// A model left to write this from memory guesses, and a guess costs a turn to discover.
//
// With no table it lists what is there, one row per table. With one, it describes that table's
// columns. The name is checked and quoted, never interpolated as written.
func SchemaStatement(engine Engine, table string) (string, error) {
	if !engine.Valid() {
		return "", fmt.Errorf("no dialect named %q", engine)
	}
	name := strings.TrimSpace(table)
	if name != "" && !tableName.MatchString(name) {
		return "", fmt.Errorf("%q is not a table name this platform will look up", name)
	}

	switch engine {
	case ClickHouse:
		if name == "" {
			return `SELECT database, name, 'BASE TABLE' AS table_type
				FROM system.tables WHERE database = currentDatabase() ORDER BY name`, nil
		}
		database, bare := splitTable(name)
		where := ""
		if database != "" {
			where = " AND database = " + quote(database)
		}
		return fmt.Sprintf(`SELECT name AS column_name, type AS data_type, '' AS is_nullable
			FROM system.columns WHERE table = %s%s ORDER BY position`, quote(bare), where), nil

	case MySQL, StarRocks, Doris:
		if name == "" {
			return `SELECT table_schema, table_name, table_type
				FROM information_schema.tables WHERE table_schema = database()
				ORDER BY table_name`, nil
		}
		database, bare := splitTable(name)
		scope := "table_schema = database()"
		if database != "" {
			scope = "table_schema = " + quote(database)
		}
		return fmt.Sprintf(`SELECT column_name, column_type AS data_type, is_nullable
			FROM information_schema.columns WHERE %s AND table_name = %s
			ORDER BY ordinal_position`, scope, quote(bare)), nil

	default: // PostgreSQL and anything else that speaks it
		if name == "" {
			return `SELECT table_schema, table_name, table_type
				FROM information_schema.tables
				WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
				ORDER BY table_schema, table_name`, nil
		}
		schema, bare := splitTable(name)
		scope := "table_schema NOT IN ('pg_catalog', 'information_schema')"
		if schema != "" {
			scope = "table_schema = " + quote(schema)
		}
		return fmt.Sprintf(`SELECT column_name, data_type, is_nullable
			FROM information_schema.columns WHERE %s AND table_name = %s
			ORDER BY ordinal_position`, scope, quote(bare)), nil
	}
}

// quote puts a name inside a literal. Doubling the quote is the one escaping every dialect here
// shares; the name itself was already checked against tableName, so there is nothing else in it.
func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// splitTable separates "schema.table" into its two halves. No dot means no schema: the engine's
// own default applies, which is what a person means by "the orders table".
func splitTable(name string) (schema, table string) {
	if schema, table, found := strings.Cut(name, "."); found {
		if inList.MatchString(schema) && inList.MatchString(table) {
			return schema, table
		}
		return "", name
	}
	return "", name
}
