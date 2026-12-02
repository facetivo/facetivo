package data

import (
	"database/sql"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"

	"github.com/facetivo/facetivo/server/internal/business/data/answers"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Repo persists datasets, domain grants and workspace definitions.
type Repo struct {
	db          platformdb.Conn
	audit       *audit.Repo
	answers     *answers.Repo
	definitions *definitions.Repo
}

func NewRepo(pool *sql.DB, log *audit.Repo) *Repo {
	return &Repo{db: platformdb.Fenced(pool), audit: log, answers: answers.NewRepo(pool), definitions: definitions.NewRepo(pool)}
}
