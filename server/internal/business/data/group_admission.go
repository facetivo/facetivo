package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const (
	admitAll      = "all"
	admitSelected = "selected"
)

type admissionChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type groupDataAdmission struct {
	Mode     string            `json:"mode"`
	Version  int64             `json:"version"`
	Datasets []admissionChoice `json:"datasets"`
	Domains  []admissionChoice `json:"domains"`
}

type groupAdmissionInput struct {
	Mode            string   `json:"mode"`
	ExpectedVersion int64    `json:"expectedVersion"`
	DatasetIDs      []string `json:"datasetIds"`
	DomainIDs       []string `json:"domainIds"`
}

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readGroupDataAdmission(ctx context.Context, reader rowReader, groupID string) (groupDataAdmission, error) {
	var policy groupDataAdmission
	var datasets, domains []byte
	err := reader.QueryRowContext(ctx, `
		SELECT coalesce(a.mode, 'all'), coalesce(a.version, 0),
		       coalesce((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'name', d.name) ORDER BY lower(d.name), d.id)
		                 FROM group_admitted_datasets ad JOIN datasets d ON d.id = ad.dataset_id
		                 WHERE ad.group_id = g.id), '[]'),
		       coalesce((SELECT jsonb_agg(jsonb_build_object('id', d.id, 'name', d.name) ORDER BY lower(d.name), d.id)
		                 FROM group_admitted_domains ad JOIN dataset_domains d ON d.id = ad.domain_id
		                 WHERE ad.group_id = g.id), '[]')
		FROM groups g LEFT JOIN group_data_admission a ON a.group_id = g.id WHERE g.id = $1`,
		groupID).Scan(&policy.Mode, &policy.Version, &datasets, &domains)
	if errors.Is(err, sql.ErrNoRows) {
		return policy, httpx.ErrNotFound
	}
	if err != nil {
		return policy, err
	}
	if err := json.Unmarshal(datasets, &policy.Datasets); err != nil {
		return policy, err
	}
	return policy, json.Unmarshal(domains, &policy.Domains)
}

func admissionIDs(ids []string, field string) ([]string, error) {
	out := make([]string, 0, len(ids))
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, httpx.ValidationError(map[string]string{field: "Select existing catalog entries."})
		}
		if !seen[id] {
			out = append(out, id.String())
		}
		seen[id] = true
	}
	return out, nil
}

func addedAdmissionIDs(ids []string, existing []admissionChoice) []string {
	known := make(map[string]bool, len(existing))
	for _, item := range existing {
		known[item.ID] = true
	}
	var added []string
	for _, id := range ids {
		if !known[id] {
			added = append(added, id)
		}
	}
	return added
}

func checkAdmissionChoices(ctx context.Context, tx rowReader, actorID, groupID string,
	datasets, domains []string) error {
	p := DatasetListParams{VisibleTo: actorID, Home: &groupID, IgnoreAdmission: true}
	clause, args := datasetListWhere(p)
	if len(datasets) > 0 {
		var count int
		err := tx.QueryRowContext(ctx, platformdb.Parametrize(`SELECT count(*) FROM datasets d `+clause+` AND d.id = ANY(?::uuid[])`),
			append(args, platformdb.UUIDArray(datasets))...).Scan(&count)
		if err != nil {
			return err
		}
		if count != len(datasets) {
			return httpx.ValidationError(map[string]string{"datasetIds": "One or more selected datasets are unavailable to this group."})
		}
	}
	if len(domains) > 0 {
		var count int
		err := tx.QueryRowContext(ctx, platformdb.Parametrize(`
			WITH accessible AS (SELECT DISTINCT d.domain_id FROM datasets d `+clause+`)
			SELECT count(*) FROM dataset_domains dd
			WHERE dd.id = ANY(?::uuid[]) AND (
				dd.id IN (SELECT domain_id FROM accessible)
				OR EXISTS (SELECT 1 FROM dataset_domain_grants g
					WHERE g.domain_id = dd.id AND g.principal_type = 'group' AND g.principal_id = ?::uuid)
			)`), append(args, platformdb.UUIDArray(domains), groupID)...).Scan(&count)
		if err != nil {
			return err
		}
		if count != len(domains) {
			return httpx.ValidationError(map[string]string{"domainIds": "One or more selected domains are unavailable to this group."})
		}
	}
	return nil
}

func (s *DatasetService) replaceGroupAdmission(ctx context.Context, actor *domain.User, groupID string,
	in groupAdmissionInput) (groupDataAdmission, error) {
	var policy groupDataAdmission
	if in.Mode != admitAll && in.Mode != admitSelected {
		return policy, httpx.ValidationError(map[string]string{"mode": "Choose all accessible data or a selection."})
	}
	datasets, err := admissionIDs(in.DatasetIDs, "datasetIds")
	if err != nil {
		return policy, err
	}
	domains, err := admissionIDs(in.DomainIDs, "domainIds")
	if err != nil {
		return policy, err
	}

	tx, err := s.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return policy, err
	}
	defer tx.Rollback()

	var name string
	err = tx.QueryRowContext(ctx, "SELECT name FROM groups WHERE id = $1 FOR UPDATE", groupID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return policy, httpx.ErrNotFound
	}
	if err != nil {
		return policy, err
	}
	before, err := readGroupDataAdmission(ctx, tx, groupID)
	if err != nil {
		return policy, err
	}
	if before.Version != in.ExpectedVersion {
		return policy, httpx.ErrConflict
	}
	if err := checkAdmissionChoices(ctx, tx, actor.ID, groupID,
		addedAdmissionIDs(datasets, before.Datasets), addedAdmissionIDs(domains, before.Domains)); err != nil {
		return policy, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO group_data_admission (group_id, mode, version) VALUES ($1, $2, 1)
		ON CONFLICT (group_id) DO UPDATE SET mode = excluded.mode, version = group_data_admission.version + 1`,
		groupID, in.Mode); err != nil {
		return policy, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM group_admitted_datasets WHERE group_id = $1", groupID); err != nil {
		return policy, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO group_admitted_datasets (group_id, dataset_id) SELECT $1, unnest($2::uuid[])`,
		groupID, platformdb.UUIDArray(datasets)); err != nil {
		return policy, admissionWriteError(err)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM group_admitted_domains WHERE group_id = $1", groupID); err != nil {
		return policy, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO group_admitted_domains (group_id, domain_id) SELECT $1, unnest($2::uuid[])`,
		groupID, platformdb.UUIDArray(domains)); err != nil {
		return policy, admissionWriteError(err)
	}
	policy, err = readGroupDataAdmission(ctx, tx, groupID)
	if err != nil {
		return policy, err
	}
	if err := tx.Commit(); err != nil {
		return policy, err
	}
	s.repo.audit.Record(ctx, actor, domain.AuditGroup, groupID, name, domain.AuditUpdate, audit.Diff(
		audit.FieldChange{Field: "mode", Before: before.Mode, After: policy.Mode},
		audit.FieldChange{Field: "datasets", Before: before.Datasets, After: policy.Datasets},
		audit.FieldChange{Field: "domains", Before: before.Domains, After: policy.Domains},
	))
	return policy, nil
}

func admissionWriteError(err error) error {
	if platformdb.IsForeignKeyViolation(err) {
		return httpx.ErrConflict
	}
	return err
}

// GroupDataAdmission is mounted behind the group settings edit permission.
func (h *Handler) GroupDataAdmission(w http.ResponseWriter, r *http.Request) {
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	groupID := r.PathValue("groupID")
	var policy groupDataAdmission
	var err error
	if r.Method == http.MethodPut {
		var input groupAdmissionInput
		if err = httpx.DecodeJSON(r, &input); err == nil {
			policy, err = h.datasets.replaceGroupAdmission(ctx, actor, groupID, input)
		}
	} else {
		policy, err = readGroupDataAdmission(ctx, h.datasets.repo.db, groupID)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, policy)
}

// GroupAdmissionCatalog offers Access-eligible choices to somebody who can edit group settings.
func (h *Handler) GroupAdmissionCatalog(w http.ResponseWriter, r *http.Request) {
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	groupID := r.PathValue("groupID")
	query := r.URL.Query()
	p := DatasetListParams{
		VisibleTo: actor.ID, Home: &groupID, IgnoreAdmission: true,
		Query: query.Get("q"), Page: httpx.IntQuery(query.Get("page"), 1), PageSize: httpx.IntQuery(query.Get("pageSize"), 20),
	}
	if query.Get("kind") == "domain" {
		p.Query = ""
		domains, err := h.datasets.repo.listDatasetDomains(ctx, p, false)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, domains)
		return
	}
	result, err := h.datasets.repo.ListDatasets(ctx, p)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	type entry struct {
		admissionChoice
		Slug       string `json:"slug"`
		DomainName string `json:"domainName,omitempty"`
	}
	items := make([]entry, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, entry{admissionChoice{ID: item.ID, Name: item.Name}, item.Slug, item.DomainName})
	}
	httpx.JSON(w, http.StatusOK, datasetListResponse[entry]{items, result.Total, result.Page, result.PageSize})
}
