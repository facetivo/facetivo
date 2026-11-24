package scheduledtasks

import (
	"database/sql"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

type Repo struct {
	db *sql.DB
}

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

var ErrNotFound = platformdb.ErrNotFound
