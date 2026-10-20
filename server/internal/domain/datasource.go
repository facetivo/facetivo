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
	Username string `json:"username"`

	// Params is the escape hatch for driver options the platform does not model.
	Params  map[string]string `json:"params"`
	Enabled bool              `json:"enabled"`
	Version int64             `json:"version"`

	// PasswordHint is the masked preview; the password itself never leaves the
	// server, same as a provider credential.
	PasswordHint string `json:"passwordHint"`
	HasPassword  bool   `json:"hasPassword"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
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
