package answers

import (
	"database/sql"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo stores reusable query results and coordinates concurrent refreshes.
type Repo struct {
	db platformdb.Conn
}

func NewRepo(pool *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(pool)} }
