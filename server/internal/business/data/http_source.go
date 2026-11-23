package data

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type dataSourceListResponse struct {
	Items    []domain.DataSource `json:"items"`
	Total    int                 `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"pageSize"`
}

// Handler is this module's HTTP surface: the connections, the datasets that describe them, and the
// trail of what changed. It is wired to the same services the tools use.
type Handler struct {
	sources  *SourceService
	datasets *DatasetService
}

func NewHandler(sources *SourceService, datasets *DatasetService) *Handler {
	return &Handler{sources: sources, datasets: datasets}
}

func (h *Handler) ListDataSources(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.sources.List(r.Context(), DataSourceListParams{
		Query:    query.Get("q"),
		Page:     httpx.IntQuery(query.Get("page"), 1),
		PageSize: httpx.IntQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, dataSourceListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (h *Handler) GetDataSource(w http.ResponseWriter, r *http.Request) {
	item, err := h.sources.Get(r.Context(), r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

// handleListDataSourceTables is the catalogue a dataset form offers, so schema and table are picked
// from what the engine has rather than typed from memory.
func (h *Handler) ListDataSourceTables(w http.ResponseWriter, r *http.Request) {
	items, err := h.sources.Tables(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"),
		r.URL.Query().Get("schema"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// ListDataSourceSchemas is the first half of that catalogue: the databases a connection can read.
// The tables are a second question, asked inside the schema somebody picked.
func (h *Handler) ListDataSourceSchemas(w http.ResponseWriter, r *http.Request) {
	items, err := h.sources.Schemas(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// DebugSQL runs one statement from the console's SQL workbench. The body is the statement and,
// optionally, how many rows to read; everything that decides whether it may run is in the service.
func (h *Handler) DebugSQL(w http.ResponseWriter, r *http.Request) {
	var body DebugSQLInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.sources.DebugSQL(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("dataSourceID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"result": result})
}

func (h *Handler) CreateDataSource(w http.ResponseWriter, r *http.Request) {
	var body CreateDataSourceInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.sources.Create(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dataSource": item})
}

func (h *Handler) UpdateDataSource(w http.ResponseWriter, r *http.Request) {
	var body UpdateDataSourceInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.sources.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

func (h *Handler) DeleteDataSource(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	err := h.sources.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) TestDataSource(w http.ResponseWriter, r *http.Request) {
	result, err := h.sources.Test(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// handleTestDataSourceDraft probes a connection nobody has saved yet, the same
// way a provider's models can be listed before the provider exists.
func (h *Handler) TestDataSourceDraft(w http.ResponseWriter, r *http.Request) {
	var body TestDraftInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.sources.TestDraft(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// handleListDialects answers "what can I connect to". It is a literal path
// rather than an id, and the mux prefers a literal over a wildcard.
func (h *Handler) ListDialects(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": h.sources.Dialects()})
}

// The grants of one connection: who may query through it, and nothing else about it.
func (h *Handler) ListDataSourceGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := h.sources.Grants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

// PUT rather than POST: the body is the whole list, because a page showing four names and a
// request that says "these four" is one decision.
func (h *Handler) SetDataSourceGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.DatasourceGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := h.sources.SetGrants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("dataSourceID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}
