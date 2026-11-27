// Package datasource opens connections to databases the platform does not own.
//
// It exists for one distinction: an engine is a dialect, a driver is a wire
// protocol. StarRocks and Doris speak MySQL, so they are opened with the MySQL
// driver — but they are not MySQL, and the difference shows up in what you may
// ask them: which catalog tables exist, which functions are legal, what they
// answer when asked their version. Everything that differs lives in the registry
// below, once, instead of being duplicated per engine — and instead of leaking
// into callers, which would otherwise have to know that "starrocks" means
// "open this with the mysql driver".
package datasource

import "github.com/facetivo/facetivo/server/internal/domain"

// Engine is what an operator picks and what the platform reasons about. It is
// stored on the row, never derived from the host or the port.
type Engine string

const (
	MySQL      Engine = "mysql"
	StarRocks  Engine = "starrocks"
	Doris      Engine = "doris"
	PostgreSQL Engine = "postgresql"
	ClickHouse Engine = "clickhouse"
)

// Driver names as registered with database/sql. PostgreSQL reuses pgx, which
// the platform already depends on for its own storage.
const (
	driverMySQL      = "mysql"
	driverPostgreSQL = "pgx"
	driverClickHouse = "clickhouse"
)

type spec struct {
	driver      string
	defaultPort int

	// databaseIsConnection says whether the name on the row is the connection itself or only a
	// default. PostgreSQL opens a session onto one database and no qualifier reaches another, so a
	// connection there may not be saved without one; the MySQL family and ClickHouse take
	// `db.table` from any session, so an empty name is a legitimate answer that means "the whole
	// server".
	databaseIsConnection bool

	// supportsCatalog says the engine reads tables outside itself under a named catalog: a StarRocks
	// or Doris cluster names a Hive or Iceberg source as the first part of `catalog.schema.table`.
	supportsCatalog bool

	// versionQuery is how the engine identifies itself. It is dialect knowledge
	// in its smallest form: the same question put to a MySQL and to a StarRocks
	// endpoint, and two different answers come back.
	versionQuery string
}

// StarRocks and Doris both listen for the MySQL protocol on their FE query port,
// not on 3306 — and both lie about their version when asked the MySQL way:
// StarRocks answers "8.0.33" and Doris "5.7.99", the client versions they
// emulate. A probe that reports 8.0.33 for a StarRocks frontend is worse than
// no probe, because the one thing it exists to prove is that this is not MySQL.
// Each asks its own way instead: StarRocks keeps the real version in
// current_version(), Doris in the version_comment session variable.
var registry = map[Engine]spec{
	MySQL:      {driver: driverMySQL, defaultPort: 3306, versionQuery: `SELECT VERSION()`},
	StarRocks:  {driver: driverMySQL, defaultPort: 9030, versionQuery: `SELECT current_version()`, supportsCatalog: true},
	Doris:      {driver: driverMySQL, defaultPort: 9030, versionQuery: `SELECT @@version_comment`, supportsCatalog: true},
	PostgreSQL: {driver: driverPostgreSQL, defaultPort: 5432, versionQuery: `SELECT version()`, databaseIsConnection: true},
	ClickHouse: {driver: driverClickHouse, defaultPort: 9000, versionQuery: `SELECT version()`},
}

// order is display order in the console: the MySQL family together, then the
// engines that are their own protocol.
var order = []Engine{MySQL, StarRocks, Doris, PostgreSQL, ClickHouse}

func (e Engine) spec() (spec, bool) {
	s, ok := registry[e]
	return s, ok
}

func (e Engine) Valid() bool {
	_, ok := registry[e]
	return ok
}

// DefaultPort is 0 for an unknown engine, which the caller treats as "ask".
func DefaultPort(e Engine) int {
	return registry[e].defaultPort
}

// RequiresDatabase is whether a connection to this engine may not be saved without a database name.
// It is true where the name is the connection rather than a default, which is PostgreSQL and only
// PostgreSQL among the engines here.
func RequiresDatabase(e Engine) bool {
	return registry[e].databaseIsConnection
}

// SupportsCatalog is whether a catalog on this engine means anything.
func SupportsCatalog(e Engine) bool {
	entry, ok := registry[e]
	return ok && entry.supportsCatalog
}

// Engines lists what the platform can open, in display order.
func Engines() []domain.Dialect {
	items := make([]domain.Dialect, 0, len(order))
	for _, engine := range order {
		s := registry[engine]
		items = append(items, domain.Dialect{
			Key:              string(engine),
			Driver:           s.driver,
			DefaultPort:      s.defaultPort,
			RequiresDatabase: s.databaseIsConnection,
			SupportsCatalog:  s.supportsCatalog,
		})
	}
	return items
}

// Notes is what this engine does differently from the plain reading of a question, in the words a
// person writing one needs before they write it. It travels with a dataset's description rather
// than with the prompt: an engine is a property of the connection, and a prompt that listed every
// engine would spend its context on the ones this conversation cannot reach.
func Notes(engine Engine) string {
	switch engine {
	case PostgreSQL:
		return "Exact aggregates: percentile is exact. A time column carries a zone, and date_trunc returns a timestamp."
	case StarRocks, Doris:
		return "percentile is approximate, not exact. Strings compare case-sensitively. A window function needs a partition and an order."
	case ClickHouse:
		return "Identifiers are case-sensitive. percentile is approximate. Counting may be written as count() with no argument."
	case MySQL:
		return "percentile is not available; ask for min, max or avg instead. date_trunc is not a function: cut the time by a grain instead."
	}
	return ""
}
