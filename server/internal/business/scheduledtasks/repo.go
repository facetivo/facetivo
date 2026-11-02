package scheduledtasks

import (
	"database/sql"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo stores task schedules, runs and their queued delivery records.
type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

var ErrNotFound = platformdb.ErrNotFound
