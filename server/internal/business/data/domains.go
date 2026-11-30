package data

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type datasetDomainInput struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	DataSourceID    string `json:"dataSourceId"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

type datasetDomainList struct {
	Items           []domain.DatasetDomain `json:"items"`
	StandaloneCount int                    `json:"standaloneCount"`
}

func (r *Repo) listDatasetDomains(ctx context.Context, p DatasetListParams, management bool) (datasetDomainList, error) {
	clause, args := datasetListWhere(p)
	join := "JOIN"
	where := ""
	if management {
		join = "LEFT JOIN"
	} else if p.IgnoreAdmission && p.Home != nil {
		join = "LEFT JOIN"
		where = `WHERE t.total IS NOT NULL OR EXISTS (SELECT 1 FROM dataset_domain_grants g
			WHERE g.domain_id = dd.id AND g.principal_type = 'group' AND g.principal_id = ?::uuid)`
		args = append(args, *p.Home)
	}
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(`
		WITH totals AS (
			SELECT d.domain_id, count(*) AS total FROM datasets d `+clause+` GROUP BY d.domain_id
		)
		SELECT dd.id::text, dd.name, dd.description, dd.datasource_id::text, dd.version, COALESCE(t.total, 0)
		FROM dataset_domains dd `+join+` totals t ON t.domain_id = dd.id `+where+`
		UNION ALL
		SELECT '', '', '', '', 0, total FROM totals WHERE domain_id IS NULL
		ORDER BY 2, 1`), args...)
	result := datasetDomainList{Items: []domain.DatasetDomain{}}
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.DatasetDomain
		if err := rows.Scan(&item.ID, &item.Name, &item.Description, &item.DataSourceID, &item.Version, &item.DatasetCount); err != nil {
			return result, err
		}
		if item.ID == "" {
			result.StandaloneCount = item.DatasetCount
			continue
		}
		if !management {
			item.DataSourceID, item.Version = "", 0
		}
		result.Items = append(result.Items, item)
	}
	return result, rows.Err()
}

func (s *DatasetService) domainConnection(ctx context.Context, id string) (string, error) {
	var source string
	err := s.repo.db.QueryRowContext(ctx, `SELECT datasource_id FROM dataset_domains WHERE id = $1`, id).Scan(&source)
	return source, err
}

func (s *DatasetService) saveDatasetDomain(ctx context.Context, actor *domain.User, id string, in datasetDomainInput) (domain.DatasetDomain, error) {
	var item domain.DatasetDomain
	permission := domain.PermDatasetsCreate
	if id != "" {
		permission = domain.PermDatasetsUpdate
	}
	if err := authorization.Require(ctx, s.authz, actor, permission); err != nil {
		return item, err
	}
	name, description := strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return item, httpx.ValidationError(map[string]string{"name": "Give the domain a name of up to 100 characters."})
	}
	if utf8.RuneCountInString(description) > 2000 {
		return item, httpx.ValidationError(map[string]string{"description": "Keep the description under 2,000 characters."})
	}

	var row *sql.Row
	if id == "" {
		sourceID, err := uuid.Parse(strings.TrimSpace(in.DataSourceID))
		if err != nil {
			return item, httpx.ValidationError(map[string]string{"dataSourceId": "Select a connection."})
		}
		row = s.repo.db.QueryRowContext(ctx, `
			INSERT INTO dataset_domains (id, name, description, datasource_id)
			VALUES ($1, $2, $3, $4) RETURNING id, name, description, datasource_id, version, 0`,
			platformdb.NewID(), name, description, sourceID.String())
	} else {
		if _, err := uuid.Parse(id); err != nil {
			return item, httpx.ErrNotFound
		}
		if in.DataSourceID != "" {
			return item, httpx.ValidationError(map[string]string{"dataSourceId": "A domain's connection is fixed at creation."})
		}
		row = s.repo.db.QueryRowContext(ctx, `
			WITH edited AS (
				UPDATE dataset_domains SET name = $2, description = $3, version = version + 1
				WHERE id = $1 AND version = $4 RETURNING id, name, description, datasource_id, version
			)
			SELECT edited.*, (SELECT count(*) FROM datasets WHERE domain_id = edited.id) FROM edited`,
			id, name, description, in.ExpectedVersion)
	}
	err := row.Scan(&item.ID, &item.Name, &item.Description, &item.DataSourceID, &item.Version, &item.DatasetCount)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return item, httpx.ErrConflict
	case platformdb.UniqueConstraint(err) == "dataset_domains_name_uniq":
		return item, httpx.ValidationError(map[string]string{"name": "A dataset domain already uses that name."})
	case platformdb.IsForeignKeyViolation(err):
		return item, httpx.ValidationError(map[string]string{"dataSourceId": "That connection does not exist."})
	default:
		return item, err
	}
}

func (h *Handler) ListDatasetDomains(w http.ResponseWriter, r *http.Request) {
	h.listDatasetDomains(w, r, false)
}

func (h *Handler) ListManagedDatasetDomains(w http.ResponseWriter, r *http.Request) {
	h.listDatasetDomains(w, r, true)
}

func (h *Handler) listDatasetDomains(w http.ResponseWriter, r *http.Request, admin bool) {
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	var p DatasetListParams
	management := false
	var err error
	if admin {
		for _, permission := range []string{domain.PermDatasetsUpdate, domain.PermDatasetsCreate} {
			management, err = authorization.Allow(ctx, h.datasets.authz, actor, permission)
			if management || err != nil {
				break
			}
		}
	} else {
		home := r.URL.Query().Get("home")
		p.Home = &home
	}
	if err == nil && !management {
		p, err = h.datasets.catalogScope(ctx, actor, p)
	}
	if err == nil {
		var result datasetDomainList
		result, err = h.datasets.repo.listDatasetDomains(ctx, p, management)
		if err == nil {
			httpx.JSON(w, http.StatusOK, result)
			return
		}
	}
	httpx.Fail(w, r, err)
}

func (h *Handler) CreateDatasetDomain(w http.ResponseWriter, r *http.Request) {
	h.writeDatasetDomain(w, r, "", http.StatusCreated)
}

func (h *Handler) UpdateDatasetDomain(w http.ResponseWriter, r *http.Request) {
	h.writeDatasetDomain(w, r, r.PathValue("domainID"), http.StatusOK)
}

func (h *Handler) DeleteDatasetDomain(w http.ResponseWriter, r *http.Request) {
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	if err := authorization.Require(ctx, h.datasets.authz, actor, domain.PermDatasetsDelete); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(r.PathValue("domainID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	version := httpx.IntQuery(r.URL.Query().Get("version"), 0)
	result, err := h.datasets.repo.db.ExecContext(ctx, "DELETE FROM dataset_domains WHERE id = $1 AND version = $2", id.String(), version)
	if platformdb.IsForeignKeyViolation(err) {
		err = httpx.NewError(http.StatusConflict, "dataset_domain_in_use", "Move the datasets out of this domain before deleting it.")
	}
	if err == nil {
		var affected int64
		affected, err = result.RowsAffected()
		if err == nil && affected == 0 {
			err = httpx.ErrConflict
		}
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) writeDatasetDomain(w http.ResponseWriter, r *http.Request, id string, status int) {
	var input datasetDomainInput
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.datasets.saveDatasetDomain(r.Context(), httpx.Actor(r.Context()), id, input)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"domain": item})
}
