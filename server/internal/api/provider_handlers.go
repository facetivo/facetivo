package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

type providerListResponse struct {
	Items    []domain.Provider `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}

func (a *API) handleListProviders(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.providers.List(r.Context(), store.ProviderListParams{
		Query:    query.Get("q"),
		Page:     intQuery(query.Get("page"), 1),
		PageSize: intQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, providerListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (a *API) handleGetProvider(w http.ResponseWriter, r *http.Request) {
	item, err := a.providers.Get(r.Context(), r.PathValue("providerID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"provider": item})
}

func (a *API) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	var body service.CreateProviderInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.providers.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"provider": item})
}

func (a *API) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateProviderInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.providers.Update(r.Context(), actorFrom(r.Context()), r.PathValue("providerID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"provider": item})
}

func (a *API) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	if err := a.providers.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("providerID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleDiscoverProviderModels(w http.ResponseWriter, r *http.Request) {
	models, err := a.providers.Discover(r.Context(), actorFrom(r.Context()), r.PathValue("providerID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": models})
}

func (a *API) handleTestProvider(w http.ResponseWriter, r *http.Request) {
	result, err := a.providers.Test(r.Context(), actorFrom(r.Context()), r.PathValue("providerID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (a *API) handleDiscoverDraft(w http.ResponseWriter, r *http.Request) {
	var body service.DiscoverDraftInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	models, err := a.providers.DiscoverDraft(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": models})
}
