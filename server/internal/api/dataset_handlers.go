package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

type datasetListResponse struct {
	Items    []domain.Dataset `json:"items"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

func (a *API) handleListDatasets(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.datasets.List(r.Context(), actorFrom(r.Context()), store.DatasetListParams{
		Query:        query.Get("q"),
		DataSourceID: query.Get("dataSourceId"),
		Page:         intQuery(query.Get("page"), 1),
		PageSize:     intQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, datasetListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (a *API) handleGetDataset(w http.ResponseWriter, r *http.Request) {
	item, err := a.datasets.Get(r.Context(), r.PathValue("datasetID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataset": item})
}

// handleDatasetShape is what a drawing reads before it knows what to call its columns: the columns
// by the name a question uses, and the display name each carries per language.
//
// Addressed by slug, because a chart fence has one: a panel names its dataset the way a question
// does, and the uuid is the editor's address for the row rather than a name anybody writes down.
func (a *API) handleDatasetShape(w http.ResponseWriter, r *http.Request) {
	shape, err := a.datasets.Shape(r.Context(), actorFrom(r.Context()), r.PathValue("slug"), "")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataset": shape})
}

func (a *API) handleCreateDataset(w http.ResponseWriter, r *http.Request) {
	var body service.DatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.datasets.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dataset": item})
}

func (a *API) handleUpdateDataset(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateDatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.datasets.Update(r.Context(), actorFrom(r.Context()), r.PathValue("datasetID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataset": item})
}

// askBody is one question, and optionally the window it is asked over.
//
// The window is beside the question rather than inside it on purpose: a question asked over a window
// that moves with the clock would be a different question every day, and then nothing computed
// yesterday could be reused today.
type askBody struct {
	domain.Question
	Range *domain.Range `json:"range,omitempty"`
}

// handleAskDataset answers one question about one dataset. The spec names things; the SQL it turns
// into is the platform's, and the statement is recorded with `dataset` as its source so that a number
// can be traced back to the question somebody asked for it.
func (a *API) handleAskDataset(w http.ResponseWriter, r *http.Request) {
	var body askBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var result *domain.QueryResult
	var err error
	if body.Range != nil {
		result, err = a.datasets.AskRange(r.Context(), actorFrom(r.Context()), body.Question, *body.Range)
	} else {
		result, err = a.datasets.Ask(r.Context(), actorFrom(r.Context()), body.Question)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (a *API) handleDeleteDataset(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	err := a.datasets.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("datasetID"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// handleSuggestDataset is what the page asks before it has a dataset: the columns a table or a
// statement actually has, each with the meaning its type suggests.
func (a *API) handleSuggestDataset(w http.ResponseWriter, r *http.Request) {
	var body service.SuggestDatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	columns, err := a.datasets.Suggest(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"columns": columns})
}

// handlePreviewDataset runs the dataset before it is saved — the table, or the query as a
// subquery — so a virtual dataset can be seen rather than trusted.
func (a *API) handlePreviewDataset(w http.ResponseWriter, r *http.Request) {
	var body service.PreviewInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := a.datasets.Preview(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (a *API) handleListDatasetGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := a.datasets.Grants(r.Context(), actorFrom(r.Context()),
		r.PathValue("datasetID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (a *API) handleSetDatasetGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.DatasourceGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := a.datasets.SetGrants(r.Context(), actorFrom(r.Context()),
		r.PathValue("datasetID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}
