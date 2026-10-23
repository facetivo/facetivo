package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

type dataSourceListResponse struct {
	Items    []domain.DataSource `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

func (a *API) handleListDataSources(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.datasources.List(r.Context(), store.DataSourceListParams{
		Query:    query.Get("q"),
		Page:     intQuery(query.Get("page"), 1),
		PageSize: intQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, dataSourceListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (a *API) handleGetDataSource(w http.ResponseWriter, r *http.Request) {
	item, err := a.datasources.Get(r.Context(), r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

// handleListDataSourceTables is the catalogue a dataset form offers, so schema and table are picked
// from what the engine has rather than typed from memory.
func (a *API) handleListDataSourceTables(w http.ResponseWriter, r *http.Request) {
	items, err := a.datasources.Tables(r.Context(), actorFrom(r.Context()), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateDataSource(w http.ResponseWriter, r *http.Request) {
	var body service.CreateDataSourceInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.datasources.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dataSource": item})
}

func (a *API) handleUpdateDataSource(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateDataSourceInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.datasources.Update(r.Context(), actorFrom(r.Context()), r.PathValue("dataSourceID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

func (a *API) handleDeleteDataSource(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	err := a.datasources.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("dataSourceID"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleTestDataSource(w http.ResponseWriter, r *http.Request) {
	result, err := a.datasources.Test(r.Context(), actorFrom(r.Context()), r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// handleTestDataSourceDraft probes a connection nobody has saved yet, the same
// way a provider's models can be listed before the provider exists.
func (a *API) handleTestDataSourceDraft(w http.ResponseWriter, r *http.Request) {
	var body service.TestDraftInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := a.datasources.TestDraft(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// handleListDialects answers "what can I connect to". It is a literal path
// rather than an id, and the mux prefers a literal over a wildcard.
func (a *API) handleListDialects(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": a.datasources.Dialects()})
}

// The grants of one connection: who may query through it, and nothing else about it.
func (a *API) handleListDataSourceGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := a.datasources.Grants(r.Context(), actorFrom(r.Context()),
		r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

// PUT rather than POST: the body is the whole list, because a page showing four names and a
// request that says "these four" is one decision.
func (a *API) handleSetDataSourceGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.DatasourceGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := a.datasources.SetGrants(r.Context(), actorFrom(r.Context()),
		r.PathValue("dataSourceID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}
