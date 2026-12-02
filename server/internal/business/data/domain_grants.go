package data

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type domainAccess struct {
	Version int64                    `json:"version"`
	Grants  []domain.DatasourceGrant `json:"grants"`
}

func (s *DatasetService) validateGrants(ctx context.Context, grants []domain.DatasourceGrant) error {
	users := make([]string, 0, len(grants))
	groups := make([]string, 0, len(grants))
	seen := make(map[string]bool, len(grants))
	for i := range grants {
		grant := &grants[i]
		id, err := uuid.Parse(strings.TrimSpace(grant.PrincipalID))
		if err != nil {
			return httpx.ValidationError(map[string]string{"grants": "Every grant needs a valid person or group."})
		}
		grant.PrincipalID = id.String()
		key := string(grant.PrincipalType) + ":" + grant.PrincipalID
		if seen[key] {
			continue
		}
		seen[key] = true
		switch grant.PrincipalType {
		case domain.PrincipalUser:
			users = append(users, grant.PrincipalID)
		case domain.PrincipalGroup:
			groups = append(groups, grant.PrincipalID)
		default:
			return httpx.ValidationError(map[string]string{"grants": "A grant goes to a person or to a group."})
		}
	}
	found, err := s.groups.PrincipalsExist(ctx, users, groups)
	if err != nil {
		return err
	}
	if !found {
		return httpx.ValidationError(map[string]string{"grants": "One of those accounts or groups does not exist."})
	}
	return nil
}

func (h *Handler) DatasetDomainAccess(w http.ResponseWriter, r *http.Request) {
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	if err := authorization.Require(ctx, h.datasets.authz, actor, domain.PermDatasetsUpdate); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(r.PathValue("domainID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	var access domainAccess
	if r.Method == http.MethodPut {
		var input struct {
			ExpectedVersion int64                    `json:"expectedVersion"`
			Grants          []domain.DatasourceGrant `json:"grants"`
		}
		if err = httpx.DecodeJSON(r, &input); err == nil {
			access, err = h.datasets.replaceDomainGrants(ctx, actor, id.String(), input.ExpectedVersion, input.Grants)
		}
	} else {
		access, err = h.datasets.repo.readDomainAccess(ctx, id.String())
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, access)
}

func (r *Repo) readDomainAccess(ctx context.Context, id string) (domainAccess, error) {
	var access domainAccess
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return access, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, "SELECT version FROM dataset_domains WHERE id = $1", id).Scan(&access.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return access, httpx.ErrNotFound
	}
	if err != nil {
		return access, err
	}
	access.Grants, err = readResourceGrants(ctx, tx, "dataset_domain_grants", "domain_id", id)
	if err != nil {
		return access, err
	}
	return access, tx.Commit()
}

func (s *DatasetService) replaceDomainGrants(ctx context.Context, actor *domain.User, id string, expectedVersion int64,
	grants []domain.DatasourceGrant) (domainAccess, error) {
	var access domainAccess
	if err := s.validateGrants(ctx, grants); err != nil {
		return access, err
	}
	tx, err := s.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return access, err
	}
	defer tx.Rollback()

	var name string
	err = tx.QueryRowContext(ctx, `
		UPDATE dataset_domains SET version = version + 1
		WHERE id = $1 AND version = $2 RETURNING name, version`, id, expectedVersion).Scan(&name, &access.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return access, httpx.ErrConflict
	}
	if err != nil {
		return access, err
	}
	before, err := readResourceGrants(ctx, tx, "dataset_domain_grants", "domain_id", id)
	if err != nil {
		return access, err
	}
	if err := writeResourceGrants(ctx, tx, "dataset_domain_grants", "domain_id", id, actor.ID, grants); err != nil {
		return access, err
	}
	access.Grants, err = readResourceGrants(ctx, tx, "dataset_domain_grants", "domain_id", id)
	if err != nil {
		return access, err
	}
	if err := tx.Commit(); err != nil {
		return access, err
	}
	s.repo.audit.Record(ctx, actor, domain.AuditDatasetDomain, id, name, domain.AuditGrants,
		audit.Diff(audit.FieldChange{Field: "grants", Before: before, After: access.Grants}))
	return access, nil
}
