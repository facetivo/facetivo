package sources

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

type Handler struct {
	service *SourceService
}

func NewHandler(source *SourceService) *Handler { return &Handler{service: source} }

func (h *Handler) ListDataSources(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.List(r.Context(), DataSourceListParams{
		Query:    query.Get("q"),
		Page:     httpx.IntQuery(query.Get("page"), 1),
		PageSize: httpx.IntQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, dataSourceListResponse(result))
}

func (h *Handler) GetDataSource(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), r.PathValue("dataSourceID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

func (h *Handler) ListDataSourceCatalogs(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Catalogs(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) ListDataSourceTables(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	items, err := h.service.Tables(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"),
		query.Get("catalog"), query.Get("schema"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) ListDataSourceSchemas(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Schemas(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"), r.URL.Query().Get("catalog"))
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
	result, err := h.service.DebugSQL(r.Context(), httpx.Actor(r.Context()),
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
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), body)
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
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataSource": item})
}

func (h *Handler) DeleteDataSource(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	err := h.service.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) TestDataSource(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Test(r.Context(), httpx.Actor(r.Context()), r.PathValue("dataSourceID"))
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
	result, err := h.service.TestDraft(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// handleListDialects answers "what can I connect to". It is a literal path
// rather than an id, and the mux prefers a literal over a wildcard.
func (h *Handler) ListDialects(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": h.service.Dialects()})
}

// The grants of one connection: who may query through it, and nothing else about it.
func (h *Handler) ListDataSourceGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := h.service.Grants(r.Context(), httpx.Actor(r.Context()),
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
	grants, err := h.service.SetGrants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("dataSourceID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}
