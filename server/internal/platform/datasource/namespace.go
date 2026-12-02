package datasource

import (
	"fmt"
	"slices"
	"strings"
)

// Namespace is where a connection reads: the catalog it goes through, and the database inside it.
//
// Everything that depends on that place is answered here rather than at the call sites — the session
// each new connection has to be put into, the statements that list what is there, and the reading of
// their answers back into the same shape whoever asked. An engine that keeps tables outside itself,
// or that answers `SHOW` rather than a catalogue view, says so here once; a caller only ever says
// "these tables, in this namespace".
type Namespace struct {
	// Catalog is the external catalog, empty on a connection that reads only the engine's own tables.
	Catalog string
	// Database is the database inside that catalog. Empty is legitimate: an external catalog is then
	// described by its databases, and a connection with none reads by qualified name.
	Database string
}

func NewNamespace(catalog, database string) Namespace {
	return Namespace{Catalog: strings.TrimSpace(catalog), Database: strings.TrimSpace(database)}
}

// External is whether the tables live outside the engine's own catalog.
func (n Namespace) External() bool { return n.Catalog != "" }

// Session is what a new connection says about itself before it answers anything.
//
// The catalog cannot go in the address: the driver resolves a database named there inside the
// engine's own catalog, where an external source's databases do not exist, and the connection is
// refused before any statement could name it. So it is selected per connection, the database with
// it — which is also what makes a bare `show tables` in the workbench mean the right tables.
func (n Namespace) Session(engine Engine) []string {
	if !n.External() || !SupportsCatalog(engine) {
		return nil
	}
	statements := []string{"SET CATALOG " + bareOrQuoted(n.Catalog)}
	if n.Database != "" {
		statements = append(statements, "USE "+ident(n.Database))
	}
	return statements
}

func CatalogsStatement(engine Engine) (string, error) {
	if !SupportsCatalog(engine) {
		return "", fmt.Errorf("%s does not support catalogs", engine)
	}
	return "SHOW CATALOGS", nil
}

// ReadCatalogNames handles StarRocks' Catalog and Doris' CatalogName by column name.
func ReadCatalogNames(columns []string, rows [][]any) ([]string, error) {
	index := slices.IndexFunc(columns, func(column string) bool {
		switch strings.ToLower(column) {
		case "catalog", "catalogname":
			return true
		}
		return false
	})
	if index == -1 {
		return nil, fmt.Errorf("SHOW CATALOGS did not return a catalog name column")
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		if index < len(row) {
			if name := textOf(row[index]); name != "" {
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

// Databases lists the databases of the catalog. It is the question a form asks when the connection
// names a catalog but no database yet.
func (n Namespace) Databases(engine Engine) (string, error) {
	if !n.External() {
		return "", fmt.Errorf("this connection reads the engine's own tables, which have no catalog to list")
	}
	if !n.check() {
		return "", fmt.Errorf("%q is not a catalog name this platform will look up", n.Catalog)
	}
	return "SHOW DATABASES FROM " + ident(n.Catalog), nil
}

// Schemas lists the databases a connection can read, which is the first thing a form asks: the
// tables come second, inside one of them.
func (n Namespace) Schemas(engine Engine) (string, error) {
	if n.External() {
		return n.Databases(engine)
	}
	switch engine {
	case MySQL, StarRocks, Doris:
		return `SELECT schema_name FROM information_schema.schemata
			WHERE schema_name NOT IN ` + systemSchemas + ` ORDER BY schema_name`, nil
	case ClickHouse:
		return `SELECT name AS schema_name FROM system.databases
			WHERE name NOT IN ('system', 'INFORMATION_SCHEMA') ORDER BY name`, nil
	default:
		return `SELECT schema_name FROM information_schema.schemata
			WHERE schema_name NOT IN ('pg_catalog', 'information_schema') ORDER BY schema_name`, nil
	}
}

// ReadSchemas reads the one column of either answer: SHOW DATABASES and the catalogue view both name
// a schema per row.
func (n Namespace) ReadSchemas(rows [][]any) []Table {
	schemas := make([]Table, 0, len(rows))
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		name := textOf(row[0])
		// Every catalogue carries its own view of itself, and an external one carries one too: it is
		// not a schema anybody describes a dataset from, so a picker is not offered it.
		if systemSchema(name) {
			continue
		}
		schemas = append(schemas, Table{Name: name})
	}
	return schemas
}

// systemSchema is whether a name is one of the catalogues' own, on any engine here.
func systemSchema(name string) bool {
	switch name {
	case "information_schema", "INFORMATION_SCHEMA", "mysql", "performance_schema", "sys",
		"pg_catalog", "system", "_statistics_", "__internal_schema":
		return true
	}
	return false
}

// Tables lists the tables this namespace holds: the ones of its database, or of every database in its
// catalog when none was chosen.
func (n Namespace) Tables(engine Engine) (string, error) {
	if n.External() {
		if n.Database == "" {
			return n.Databases(engine)
		}
		if !n.check() || !inList.MatchString(n.Database) {
			return "", fmt.Errorf("%q.%q is not a database this platform will look up", n.Catalog, n.Database)
		}
		// The catalog's own information_schema only exists from StarRocks 3.2; SHOW TABLES answers on
		// every version that has external catalogs at all.
		return "SHOW TABLES FROM " + ident(n.Catalog) + "." + ident(n.Database), nil
	}
	if engine == PostgreSQL {
		return postgresTables(n.Database), nil
	}
	return SchemaStatement(engine, n.Database, "")
}

// Columns describes one table of this namespace. A table may name its database, which wins over the
// connection's own.
func (n Namespace) Columns(engine Engine, table string) (string, error) {
	if !n.External() {
		return SchemaStatement(engine, n.Database, strings.TrimSpace(table))
	}
	qualified, err := n.QualifiedTable(table)
	if err != nil {
		return "", err
	}
	return "DESC " + qualified, nil
}

// QualifiedTable writes a catalog, database and table on the current connection.
func (n Namespace) QualifiedTable(table string) (string, error) {
	name := strings.TrimSpace(table)
	if name == "" || !tableName.MatchString(name) {
		return "", fmt.Errorf("%q is not a table name this platform will look up", name)
	}
	schema, bare := splitTable(name)
	if schema == "" {
		schema = n.Database
	}
	if !n.check() || (schema != "" && !inList.MatchString(schema)) {
		return "", fmt.Errorf("%q.%q is not a database this platform will look up", n.Catalog, schema)
	}
	if schema == "" {
		return "", fmt.Errorf("a table in catalog %q is named db.table: %q has no database", n.Catalog, name)
	}
	return ident(n.Catalog) + "." + ident(schema) + "." + ident(bare), nil
}

// ReadTables reads either answer: the rows of a catalogue view, which name schema and table, or the
// single column of `SHOW`, which names the one thing that was asked for.
func (n Namespace) ReadTables(rows [][]any) []Table {
	tables := make([]Table, 0, len(rows))
	for _, row := range rows {
		switch {
		case len(row) == 1 && n.Database == "" && n.External():
			// SHOW DATABASES: the catalog was asked what it holds, and it holds databases.
			tables = append(tables, Table{Schema: textOf(row[0])})
		case len(row) == 1:
			// SHOW TABLES: the schema is the one that was asked for.
			tables = append(tables, Table{Schema: n.Database, Name: textOf(row[0])})
		case len(row) >= 2:
			table := Table{Schema: textOf(row[0]), Name: textOf(row[1])}
			if len(row) > 2 {
				table.Type = textOf(row[2])
			}
			tables = append(tables, table)
		}
	}
	return tables
}

func (n Namespace) check() bool { return inList.MatchString(n.Catalog) }

// bareOrQuoted writes a name the way an engine's own syntax expects a catalog: plain where it is a
// plain word, quoted where it is not. SET CATALOG is not an identifier position every engine accepts
// backticks in, so the common case is written without them.
func bareOrQuoted(name string) string {
	for _, r := range name {
		if r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ident(name)
		}
	}
	return name
}

func textOf(value any) string {
	if value == nil {
		return ""
	}
	if typed, ok := value.(string); ok {
		return typed
	}
	return fmt.Sprint(value)
}
