package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

const dataDefinitionFields = `v.name, v.kind, v.description, v.expression, v.version`
const dataDefinitionJoin = ` FROM dataset_definitions d JOIN dataset_definition_versions v
	USING (scope_type, scope_id, dataset_id, name)
	WHERE d.scope_type = $1 AND d.scope_id = $2 AND d.dataset_id = $3`

type definitionScope struct {
	kind domain.PrincipalType
	id   string
}

// An empty group means the signed-in person's own workspace.
func workspaceDefinitionScope(actor *domain.User, groupID string) definitionScope {
	if groupID == "" {
		return definitionScope{domain.PrincipalUser, actor.ID}
	}
	return definitionScope{domain.PrincipalGroup, groupID}
}

func scanDataDefinition(from interface{ Scan(...any) error }) (domain.DataDefinition, error) {
	var item domain.DataDefinition
	err := from.Scan(&item.Name, &item.Kind, &item.Description, &item.Expression, &item.Version)
	return item, err
}

func (r *Repo) dataDefinitions(ctx context.Context, scope definitionScope, datasetID string) ([]domain.DataDefinition, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT "+dataDefinitionFields+dataDefinitionJoin+
		" AND NOT d.retired AND v.version = d.version ORDER BY v.name", scope.kind, scope.id, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]domain.DataDefinition, 0)
	for rows.Next() {
		item, err := scanDataDefinition(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repo) dataDefinition(ctx context.Context, scope definitionScope, datasetID, name string, version int64) (domain.DataDefinition, error) {
	return scanDataDefinition(r.db.QueryRowContext(ctx, "SELECT "+dataDefinitionFields+dataDefinitionJoin+`
		AND d.name = $4 AND (($5::bigint = 0 AND NOT d.retired AND v.version = d.version) OR v.version = $5)`,
		scope.kind, scope.id, datasetID, name, version))
}

func (r *Repo) saveDataDefinition(ctx context.Context, scope definitionScope, datasetID string, item domain.DataDefinition,
	expectedVersion int64) (domain.DataDefinition, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	if expectedVersion == 0 {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO dataset_definitions (group_id, owner_id, dataset_id, name, version)
			VALUES (CASE WHEN $1 = 'group' THEN $2::uuid END, CASE WHEN $1 = 'user' THEN $2::uuid END, $3, $4, 1)
			ON CONFLICT (scope_type, scope_id, dataset_id, name) DO UPDATE
			SET version = dataset_definitions.version + 1, retired = false
			WHERE dataset_definitions.retired RETURNING version`,
			scope.kind, scope.id, datasetID, item.Name).Scan(&item.Version)
	} else {
		err = tx.QueryRowContext(ctx, `
			UPDATE dataset_definitions SET version = version + 1
			WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3
			AND name = $4 AND version = $5 AND NOT retired RETURNING version`,
			scope.kind, scope.id, datasetID, item.Name, expectedVersion).Scan(&item.Version)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return item, httpx.ErrConflict
	}
	if err != nil {
		return item, err
	}
	if _, err = tx.ExecContext(ctx, `
		INSERT INTO dataset_definition_versions (scope_type, scope_id, dataset_id, name, version, kind, description, expression)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, scope.kind, scope.id, datasetID, item.Name, item.Version, item.Kind,
		item.Description, item.Expression); err != nil {
		return item, err
	}
	return item, tx.Commit()
}

func (s *DatasetService) dataDefinitionDataset(ctx context.Context, actor *domain.User, groupID, datasetID string) (*domain.Dataset, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	item, err := s.repo.GetDatasetMetadata(ctx, datasetID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	allowed, err := s.repo.CanQueryDataset(ctx, item, actor.ID, groupID)
	if err != nil {
		return nil, err
	}
	if !item.Enabled || !allowed {
		return nil, datasetUnavailable()
	}
	return item, nil
}

func (s *DatasetService) validateDataDefinition(ctx context.Context, dataset *domain.Dataset, item domain.DataDefinition) error {
	body, err := sqlparse.ParseDatasetExpression(item.Expression, dataset)
	if err != nil {
		return httpx.ValidationError(map[string]string{"expression": err.Error()})
	}
	written, err := s.datasetDialect(ctx, dataset)
	if err != nil {
		return err
	}
	// Validate the expression in the same SQL position in which the definition is intended to run.
	q := domain.Question{
		From:   domain.Source{Dataset: dataset.Slug},
		Select: []domain.Select{{Key: "data_definition_value", Expr: body}},
	}
	if item.Kind == "filter" {
		q.Select[0].Expr = domain.Expr{Kind: domain.ExprCall, Fn: "count"}
		q.Where = []domain.Expr{body}
	}
	// A definition is validated here and released only when embedded in a real query.
	declaration := *dataset
	declaration.ResultMode = domain.DatasetResultDetail
	result, fields := compileQuestion(&q, written, 1, &scopeSet{bound: map[string]*domain.Dataset{dataset.Slug: &declaration}})
	if len(fields) > 0 {
		for _, message := range fields {
			return httpx.ValidationError(map[string]string{"expression": message})
		}
	}
	if item.Kind == "metric" && result.outputs[q.Select[0].Key].returns != datasource.TypeNumber {
		return httpx.ValidationError(map[string]string{"expression": "A metric must return a number."})
	}
	return nil
}

func (h *Handler) DatasetDefinitions(w http.ResponseWriter, r *http.Request) {
	s := h.datasets
	ctx, actor := r.Context(), httpx.Actor(r.Context())
	groupID := r.PathValue("groupID")
	if groupID != "" {
		group, err := uuid.Parse(groupID)
		if err != nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		groupID = group.String()
	}
	dataset, err := uuid.Parse(r.PathValue("datasetID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	if run, ok := tooling.RuntimeFrom(ctx); ok && run.GroupID != groupID {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	declaration, err := s.dataDefinitionDataset(ctx, actor, groupID, dataset.String())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	scope := workspaceDefinitionScope(actor, groupID)
	if r.Method == http.MethodGet {
		items, err := s.repo.dataDefinitions(ctx, scope, declaration.ID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	if err := s.writeDataDefinition(w, r, scope, declaration); err != nil {
		httpx.Fail(w, r, err)
	}
}

func (s *DatasetService) writeDataDefinition(w http.ResponseWriter, r *http.Request, scope definitionScope, dataset *domain.Dataset) error {
	ctx, name := r.Context(), r.PathValue("name")
	if !sqlparse.ValidDataDefinitionName(name) {
		return httpx.ValidationError(map[string]string{"name": "Use up to 64 lowercase letters, numbers and underscores, starting with a letter or underscore."})
	}
	var input struct {
		Kind            string `json:"kind"`
		Description     string `json:"description"`
		Expression      string `json:"expression"`
		ExpectedVersion int64  `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		return err
	}
	if r.Method == http.MethodDelete {
		result, err := s.repo.db.ExecContext(ctx, `
			UPDATE dataset_definitions SET retired = true
			WHERE scope_type = $1 AND scope_id = $2 AND dataset_id = $3
			AND name = $4 AND version = $5 AND NOT retired`, scope.kind, scope.id, dataset.ID, name, input.ExpectedVersion)
		if err != nil {
			return err
		}
		if count, err := result.RowsAffected(); err != nil {
			return err
		} else if count == 0 {
			return httpx.ErrConflict
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	item := domain.DataDefinition{Name: name, Kind: input.Kind,
		Description: strings.TrimSpace(input.Description), Expression: strings.TrimSpace(input.Expression)}
	if item.Kind != "metric" && item.Kind != "filter" {
		return httpx.ValidationError(map[string]string{"kind": "Choose a metric or a filter."})
	}
	if len([]rune(item.Description)) > 500 {
		return httpx.ValidationError(map[string]string{"description": "Keep the description under 500 characters."})
	}
	if item.Expression == "" || len(item.Expression) > 4000 {
		return httpx.ValidationError(map[string]string{"expression": "Enter one expression up to 4000 bytes."})
	}
	if err := s.validateDataDefinition(ctx, dataset, item); err != nil {
		return err
	}
	saved, err := s.repo.saveDataDefinition(ctx, scope, dataset.ID, item, input.ExpectedVersion)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, saved)
	return nil
}

func dataDefinitionBody(item domain.DataDefinition, dataset *domain.Dataset) (domain.Expr, error) {
	body, err := sqlparse.ParseDatasetExpression(item.Expression, dataset)
	if err != nil {
		return domain.Expr{}, httpx.ValidationError(map[string]string{
			"sql": fmt.Sprintf("Data definition @%s#%d: %s", item.Name, item.Version, err),
		})
	}
	return body, nil
}
