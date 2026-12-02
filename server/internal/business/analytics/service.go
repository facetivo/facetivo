package analytics

import (
	"database/sql"

	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

type Repo struct {
	db platformdb.Conn
}

func NewRepo(db *sql.DB) *Repo { return &Repo{db: platformdb.Fenced(db)} }

type Service struct {
	repo  *Repo
	authz authorization.Overrides
}

func New(repo *Repo, authz authorization.Overrides) *Service {
	return &Service{repo: repo, authz: authz}
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }
