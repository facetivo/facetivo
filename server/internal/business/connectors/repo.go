package connectors

import (
	"database/sql"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo owns the shared connector identity. Each category's own tables are read
// through the same parent record, so a connector is never addressed on its own.
type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

var ErrNotFound = platformdb.ErrNotFound
