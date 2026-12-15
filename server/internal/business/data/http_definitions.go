package data

import (
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
	"github.com/facetivo/facetivo/server/internal/business/data/schema"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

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
	scope := definitions.ForWorkspace(actor, groupID)
	if r.Method == http.MethodGet {
		items, err := s.repo.definitions.List(ctx, scope, declaration.ID)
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

func (s *DatasetService) writeDataDefinition(w http.ResponseWriter, r *http.Request, scope definitions.Scope, dataset *domain.Dataset) error {
	ctx, name := r.Context(), r.PathValue("name")
	if !sqlparse.ValidDataDefinitionName(name) {
		return httpx.ValidationError(map[string]string{"name": "Use up to 64 lowercase letters, numbers and underscores, starting with a letter or underscore."})
	}
	var input struct {
		Kind            string                     `json:"kind"`
		Description     string                     `json:"description"`
		Expression      string                     `json:"expression"`
		Labels          map[string]string          `json:"labels"`
		Requires        *domain.MetricRequirements `json:"requires"`
		ExpectedVersion int64                      `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		return err
	}
	if r.Method == http.MethodDelete {
		if err := s.repo.definitions.Retire(ctx, scope, dataset.ID, name, input.ExpectedVersion); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	item := domain.DataDefinition{Name: name, Kind: input.Kind, Requires: input.Requires,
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
	if input.Labels != nil {
		labels, problem := domain.NormalizeContent(input.Labels, schema.MaxLabelRunes)
		if problem != "" {
			return httpx.ValidationError(map[string]string{"labels": problem})
		}
		item.Labels = labels
	}
	if err := s.validateDataDefinition(ctx, dataset, item); err != nil {
		return err
	}
	saved, err := s.repo.definitions.Save(ctx, scope, dataset.ID, item, input.ExpectedVersion)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusOK, saved)
	return nil
}
