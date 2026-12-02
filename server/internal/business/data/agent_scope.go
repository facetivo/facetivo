package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type agentDataScopeView struct {
	Custom   bool              `json:"custom"`
	Version  int64             `json:"version"`
	Datasets []admissionChoice `json:"datasets"`
	Domains  []admissionChoice `json:"domains"`
}

func (s *DatasetService) readAgentDataScope(ctx context.Context, actor *domain.User, groupID, agentID string) (agentDataScopeView, error) {
	view := agentDataScopeView{Datasets: []admissionChoice{}, Domains: []admissionChoice{}}
	var raw []byte
	err := s.repo.db.QueryRowContext(ctx, `SELECT version, data_scope FROM agents WHERE id = $1 AND group_id = $2`,
		agentID, groupID).Scan(&view.Version, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return view, httpx.ErrNotFound
	}
	if err != nil || len(raw) == 0 {
		return view, err
	}
	view.Custom = true
	var scope domain.AgentDataScope
	if err := json.Unmarshal(raw, &scope); err != nil {
		return view, err
	}
	clause, args := datasetListWhere(DatasetListParams{VisibleTo: actor.ID, Home: &groupID, IgnoreAdmission: true})
	if len(scope.DatasetIDs) != 0 {
		rows, err := s.repo.db.QueryContext(ctx, platformdb.Parametrize(`SELECT d.id::text, d.name FROM datasets d `+clause+`
			AND d.id = ANY(?::uuid[]) ORDER BY lower(d.name), d.id`), append(args, platformdb.UUIDArray(scope.DatasetIDs))...)
		if err != nil {
			return view, err
		}
		defer rows.Close()
		for rows.Next() {
			var choice admissionChoice
			if err := rows.Scan(&choice.ID, &choice.Name); err != nil {
				return view, err
			}
			view.Datasets = append(view.Datasets, choice)
		}
		if err := rows.Err(); err != nil {
			return view, err
		}
	}
	if len(scope.DomainIDs) != 0 {
		domains, err := s.repo.listDatasetDomains(ctx, DatasetListParams{VisibleTo: actor.ID, Home: &groupID, IgnoreAdmission: true}, false)
		if err != nil {
			return view, err
		}
		for _, item := range domains.Items {
			if slices.Contains(scope.DomainIDs, item.ID) {
				view.Domains = append(view.Domains, admissionChoice{ID: item.ID, Name: item.Name})
			}
		}
	}
	return view, nil
}

func (s *DatasetService) setAgentDataScope(ctx context.Context, actor *domain.User, groupID, agentID string,
	expectedVersion int64, requested *domain.AgentDataScope) (*domain.AgentDataScope, int64, error) {
	var scope *domain.AgentDataScope
	if requested != nil {
		datasets, err := admissionIDs(requested.DatasetIDs, "datasetIds")
		if err != nil {
			return nil, 0, err
		}
		domains, err := admissionIDs(requested.DomainIDs, "domainIds")
		if err != nil {
			return nil, 0, err
		}
		scope = &domain.AgentDataScope{DatasetIDs: datasets, DomainIDs: domains}
	}
	tx, err := s.repo.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	var name string
	var version int64
	var currentJSON []byte
	err = tx.QueryRowContext(ctx, `
		SELECT name_key, version, data_scope FROM agents
		WHERE id = $1 AND group_id = $2 FOR UPDATE`, agentID, groupID).Scan(&name, &version, &currentJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, httpx.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if version != expectedVersion {
		return nil, 0, httpx.ErrConflict
	}
	var previous *domain.AgentDataScope
	if len(currentJSON) > 0 {
		if err := json.Unmarshal(currentJSON, &previous); err != nil {
			return nil, 0, err
		}
	}
	var encoded []byte
	if scope != nil {
		if err := checkAdmissionChoices(ctx, tx, actor.ID, groupID, scope.DatasetIDs, scope.DomainIDs); err != nil {
			return nil, 0, err
		}
		encoded, err = json.Marshal(scope)
		if err != nil {
			return nil, 0, err
		}
	}
	if err := tx.QueryRowContext(ctx, `
		UPDATE agents SET data_scope = $2, version = version + 1, updated_at = now()
		WHERE id = $1 RETURNING version`, agentID, encoded).Scan(&version); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	s.repo.audit.Record(ctx, actor, domain.AuditAgent, agentID, name, domain.AuditUpdate,
		audit.Diff(audit.FieldChange{Field: "dataScope", Before: previous, After: scope}))
	return scope, version, nil
}

// AgentDataScope is mounted behind the agent's group settings permission.
func (h *Handler) AgentDataScope(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	actor, groupID := httpx.Actor(r.Context()), r.PathValue("groupID")
	if r.Method == http.MethodGet {
		view, err := h.datasets.readAgentDataScope(r.Context(), actor, groupID, id.String())
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, view)
		return
	}
	var input struct {
		ExpectedVersion int64           `json:"expectedVersion"`
		DataScope       json.RawMessage `json:"dataScope"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(input.DataScope) == 0 {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"dataScope": "Choose inheritance or a custom scope."}))
		return
	}
	var selection *domain.AgentDataScope
	decoder := json.NewDecoder(bytes.NewReader(input.DataScope))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&selection); err != nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"dataScope": "Choose a valid data scope."}))
		return
	}
	scope, version, err := h.datasets.setAgentDataScope(r.Context(), actor, groupID,
		id.String(), input.ExpectedVersion, selection)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataScope": scope, "version": version})
}
