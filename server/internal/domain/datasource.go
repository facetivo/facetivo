package domain

import "time"

// DataSource is one database the platform can reach. It is the connection, not
// the data: nothing here knows which tables exist on the other side.
//
// Engine is the dialect — "starrocks", not "mysql" — because two engines can
// share a wire protocol while differing in everything a query has to respect.
// The physical driver behind it is the registry's business, never the caller's.
type DataSource struct {
	ID       string `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Engine   string `json:"engine"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Database string `json:"database"`
	// Catalog is where the tables live on the engines that have more than one: a StarRocks or Doris
	// cluster reads an Iceberg or Hive source as `catalog.database.table`. Empty is the engine's own.
	Catalog  string `json:"catalog"`
	Username string `json:"username"`

	// Params is the escape hatch for driver options the platform does not model.
	Params  map[string]string `json:"params"`
	Enabled bool              `json:"enabled"`
	// Restricted decides who may query through this connection: anyone holding the capability
	// when it is off, and only the principals granted to it when it is on.
	Restricted bool  `json:"restricted"`
	Version    int64 `json:"version"`

	// PasswordHint is the masked preview; the password itself never leaves the
	// server, same as a provider credential.
	PasswordHint string `json:"passwordHint"`
	HasPassword  bool   `json:"hasPassword"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DataSourceSummary is one connection as a run is told about it: the slug it will pass to every
// other data tool, and enough to tell one from another. Not the host, not the username, and
// certainly not the credential — a model choosing a database needs to know which one it is.
type DataSourceSummary struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Engine   string `json:"engine"`
	Database string `json:"database"`
	// Catalog is where the tables live on the engines that have more than one: a StarRocks or Doris
	// cluster reads an Iceberg or Hive source as `catalog.database.table`. Empty is the engine's own.
	Catalog  string `json:"catalog"`
}

// PrincipalType is who a grant is made to. A role is not one of them, deliberately: a role
// already decides capabilities, so a role grant would be a second way of writing down what
// `role_permissions` says once.
type PrincipalType string

const (
	PrincipalUser  PrincipalType = "user"
	PrincipalGroup PrincipalType = "group"
)

// DatasourceGrant is one decision about one connection: this person, or this group, may query
// through it. Name is filled when the grant is read back, so a page draws a list of names
// rather than a list of uuids.
type DatasourceGrant struct {
	PrincipalType PrincipalType `json:"principalType"`
	PrincipalID   string        `json:"principalId"`
	Name          string        `json:"name,omitempty"`
}

// Dialect is one engine as the console needs to draw it. There is no label
// here: names live in the console's catalogs, the same way a built-in role
// carries no name in the database. Driver is exposed on purpose — an operator
// debugging "why did my StarRocks connection refuse to talk" is entitled to see
// that it is opened with the MySQL driver.
type Dialect struct {
	Key         string `json:"key"`
	Driver      string `json:"driver"`
	DefaultPort int    `json:"defaultPort"`
	// RequiresDatabase says whether a form has to fill in a database name: true where the name is
	// the connection rather than a default. The console asks the registry instead of deciding,
	// because which engines those are is dialect knowledge and already lives in one place.
	RequiresDatabase bool `json:"requiresDatabase"`
	// SupportsCatalog says whether the form has a catalog to fill in: tables outside the engine are
	// addressed as catalog.database.table, and only some engines have that third part.
	SupportsCatalog bool `json:"supportsCatalog"`
}

// DataSourceProbe answers "does this connection work". A failed probe is a
// result, not an error: the caller asked a question and "no, because …" is the
// answer it wants.
type DataSourceProbe struct {
	OK        bool  `json:"ok"`
	LatencyMS int64 `json:"latencyMs"`
	// Server is the version the engine reported, which is also how a dialect
	// proves it is talking to the thing it claims to be: a StarRocks endpoint
	// answers "5.4.1", not "8.0.36".
	Server string `json:"server"`
	Error  string `json:"error,omitempty"`
}
