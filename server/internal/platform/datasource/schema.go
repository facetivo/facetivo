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

// systemSchemas are the databases the MySQL family keeps for itself. A connection with no default
// database lists everything else, and these would only ever be noise in a picker: they hold grant
// tables and statistics, not the tables anybody describes.
const systemSchemas = `('information_schema', 'mysql', 'performance_schema', 'sys', '_statistics_', ` +
	`'__internal_schema')`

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
// `database` is the connection's own name, which is a default schema for the MySQL family and
// ClickHouse and the whole connection for Postgres. Empty is legitimate there and means the
// credential's whole reach: a cluster holding forty databases is one connection, not forty. With no
// name and an unqualified table there is nothing to scope to, and the engine's own default answers —
// which is why a dataset on such a connection has to name its schema.
//
// With no table it lists what is there, one row per table. With one, it describes that table's
// columns. The name is checked and quoted, never interpolated as written.
func SchemaStatement(engine Engine, database, table string) (string, error) {
	if !engine.Valid() {
		return "", fmt.Errorf("no dialect named %q", engine)
	}
	name := strings.TrimSpace(table)
	if name != "" && !tableName.MatchString(name) {
		return "", fmt.Errorf("%q is not a table name this platform will look up", name)
	}
	scope := strings.TrimSpace(database)

	switch engine {
	case ClickHouse:
		if name == "" {
			// `system` is the engine's own catalogue and INFORMATION_SCHEMA is a view over it;
			// neither is something anybody describes a dataset from.
			where := "database NOT IN ('system', 'INFORMATION_SCHEMA')"
			if scope != "" {
				where = "database = " + quote(scope)
			}
			return `SELECT database, name, 'BASE TABLE' AS table_type
				FROM system.tables WHERE ` + where + ` ORDER BY database, name`, nil
		}
		found, bare := splitTable(name)
		if found == "" {
			found = scope
		}
		where := ""
		if found != "" {
			where = " AND database = " + quote(found)
		}
		return fmt.Sprintf(`SELECT name AS column_name, type AS data_type, '' AS is_nullable
			FROM system.columns WHERE table = %s%s ORDER BY position`, quote(bare), where), nil

	case MySQL, StarRocks, Doris:
		if name == "" {
			where := "table_schema NOT IN " + systemSchemas
			if scope != "" {
				where = "table_schema = " + quote(scope)
			}
			return `SELECT table_schema, table_name, table_type
				FROM information_schema.tables WHERE ` + where + `
				ORDER BY table_schema, table_name`, nil
		}
		found, bare := splitTable(name)
		if found == "" {
			found = scope
		}
		// With neither a qualified name nor a default, the session's own default is the only
		// answer left: `database()` is NULL on a connection that selected none, and asking it
		// returns the columns of nothing rather than the columns of some other database's
		// table that happens to share the name.
		where := "table_schema = database()"
		if found != "" {
			where = "table_schema = " + quote(found)
		}
		return fmt.Sprintf(`SELECT column_name, column_type AS data_type, is_nullable
			FROM information_schema.columns WHERE %s AND table_name = %s
			ORDER BY ordinal_position`, where, quote(bare)), nil

	default: // PostgreSQL and anything else that speaks it
		// A Postgres session is already one database; the name is not a scope here, so it is not
		// mentioned. What varies is the schema inside it.
		if name == "" {
			return `SELECT table_schema, table_name, table_type
				FROM information_schema.tables
				WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
				ORDER BY table_schema, table_name`, nil
		}
		schema, bare := splitTable(name)
		filters := "table_schema NOT IN ('pg_catalog', 'information_schema')"
		if schema != "" {
			filters = "table_schema = " + quote(schema)
		}
		return fmt.Sprintf(`SELECT column_name, data_type, is_nullable
			FROM information_schema.columns WHERE %s AND table_name = %s
			ORDER BY ordinal_position`, filters, quote(bare)), nil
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
