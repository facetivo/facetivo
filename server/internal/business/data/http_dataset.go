package data

import (
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/google/uuid"
)

type datasetListResponse[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

type datasetCatalogSection[T any] struct {
	DomainID   string `json:"domainId"`
	DomainName string `json:"domainName"`
	Items      []T    `json:"items"`
}

type datasetCatalogResponse[T any] struct {
	Sections []datasetCatalogSection[T] `json:"sections"`
	Total    int                        `json:"total"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"pageSize"`
}

func datasetListView[T any](result DatasetListResult, items []T, grouped bool) any {
	if !grouped {
		return datasetListResponse[T]{items, result.Total, result.Page, result.PageSize}
	}
	sections := make([]datasetCatalogSection[T], 0)
	// The repository orders each page by domain before ordering rows within it.
	for start := 0; start < len(result.Items); {
		first := result.Items[start]
		end := start + 1
		for end < len(result.Items) && result.Items[end].DomainID == first.DomainID {
			end++
		}
		sections = append(sections, datasetCatalogSection[T]{first.DomainID, first.DomainName, items[start:end]})
		start = end
	}
	return datasetCatalogResponse[T]{sections, result.Total, result.Page, result.PageSize}
}

// Hide physical bindings from the workspace projection while keeping the legacy wire format.
type workbenchDataset struct {
	*domain.Dataset
	DataSourceID   string                    `json:"dataSourceId,omitempty"`
	DataSourceName string                    `json:"dataSourceName,omitempty"`
	DataSourceSlug string                    `json:"dataSourceSlug,omitempty"`
	SourceEngine   string                    `json:"sourceEngine,omitempty"`
	SourceCatalog  string                    `json:"sourceCatalog,omitempty"`
	Catalog        string                    `json:"catalog,omitempty"`
	Schema         string                    `json:"schema,omitempty"`
	Table          string                    `json:"table,omitempty"`
	Statement      string                    `json:"statement,omitempty"`
	ShardRoute     *domain.DatasetShardRoute `json:"shardRoute,omitempty"`
}

func (h *Handler) ListDatasets(w http.ResponseWriter, r *http.Request) {
	h.listDatasets(w, r, false)
}

func (h *Handler) ListWorkbenchDatasets(w http.ResponseWriter, r *http.Request) {
	h.listDatasets(w, r, true)
}

func (h *Handler) listDatasets(w http.ResponseWriter, r *http.Request, workbench bool) {
	query := r.URL.Query()
	var home *string
	if workbench || query.Has("home") {
		value := query.Get("home")
		home = &value
	}
	var domainID *string
	if query.Has("domainId") {
		value := query.Get("domainId")
		if value != "" {
			id, err := uuid.Parse(value)
			if err != nil {
				httpx.Fail(w, r, httpx.ValidationError(map[string]string{"domainId": "Select a dataset domain."}))
				return
			}
			value = id.String()
		}
		domainID = &value
	}
	result, err := h.datasets.List(r.Context(), httpx.Actor(r.Context()), DatasetListParams{
		Query:        query.Get("q"),
		DataSourceID: query.Get("dataSourceId"),
		DomainID:     domainID,
		Home:         home,
		Page:         httpx.IntQuery(query.Get("page"), 1),
		PageSize:     httpx.IntQuery(query.Get("pageSize"), 20),
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grouped := query.Get("groupBy") == "domain"
	if workbench {
		items := make([]workbenchDataset, 0, len(result.Items))
		for i := range result.Items {
			items = append(items, workbenchDataset{Dataset: &result.Items[i]})
		}
		httpx.JSON(w, http.StatusOK, datasetListView(result, items, grouped))
		return
	}
	for i := range result.Items {
		result.Items[i].ShardRoute = nil
	}
	httpx.JSON(w, http.StatusOK, datasetListView(result, result.Items, grouped))
}

func (h *Handler) GetDataset(w http.ResponseWriter, r *http.Request) {
	h.getDataset(w, r, false)
}

func (h *Handler) GetWorkbenchDataset(w http.ResponseWriter, r *http.Request) {
	h.getDataset(w, r, true)
}

func (h *Handler) getDataset(w http.ResponseWriter, r *http.Request, workbench bool) {
	query := r.URL.Query()
	management := query.Get("management") == "1" || query.Get("management") == "true"
	item, err := h.datasets.Read(r.Context(), httpx.Actor(r.Context()), r.PathValue("datasetID"),
		strings.TrimSpace(query.Get("group")), management && !workbench)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if workbench {
		httpx.JSON(w, http.StatusOK, map[string]any{"dataset": workbenchDataset{Dataset: item}})
		return
	}
	if !management {
		item.ShardRoute = nil
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataset": item})
}

type datasetShapeResponse struct {
	Dataset      datasetShape              `json:"dataset"`
	SQLFunctions []querylang.SQLCapability `json:"sqlFunctions,omitempty"`
	SQLFeatures  []querylang.SQLCapability `json:"sqlFeatures,omitempty"`
}

// handleDatasetShape is what a panel's field list reads before it knows what to offer: the columns by
// the name a question writes, what each may be used for, and the display name it carries per language.
//
// Addressed by slug, because a chart fence has one: a panel names its dataset the way a question
// does, and the uuid is the editor's address for the row rather than a name anybody writes down.
func (h *Handler) DatasetShape(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	shape, err := h.datasets.describeShape(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"),
		strings.TrimSpace(query.Get("group")), query.Get("expressions") == "true")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result := datasetShapeResponse{Dataset: shape}
	if query.Get("expressions") == "true" {
		result.SQLFunctions = shape.SQLFunctions
		result.SQLFeatures = shape.SQLFeatures
	}
	result.Dataset.SQLFunctions, result.Dataset.SQLFeatures = nil, nil
	httpx.JSON(w, http.StatusOK, result)
}

func (h *Handler) DatasetColumnValues(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	actor, slug := httpx.Actor(r.Context()), r.PathValue("slug")
	group, domainID, field := strings.TrimSpace(query.Get("group")), strings.TrimSpace(query.Get("domainId")), query.Get("field")
	if query.Get("mapKeys") == "true" {
		keys, err := h.datasets.mapKeys(r.Context(), actor, slug, group, domainID, field)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": keys})
		return
	}
	offset := httpx.IntQuery(query.Get("offset"), 0)
	if offset < 0 {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"offset": "Choose a nonnegative offset."}))
		return
	}
	result, err := h.datasets.columnValues(r.Context(), actor, slug, group, domainID, field, query.Get("q"), offset)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// DatasetReference is what a dataset points at: for a table, its own definition; for a statement, the
// tables it reads. Read-only, and it grants nothing: it answers why one statement over the same table
// reads less than another.
func (h *Handler) DatasetReference(w http.ResponseWriter, r *http.Request) {
	result, err := h.datasets.Reference(r.Context(), httpx.Actor(r.Context()), r.PathValue("slug"),
		strings.TrimSpace(r.URL.Query().Get("group")), r.URL.Query().Get("table"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"reference": result})
}

func (h *Handler) CreateDataset(w http.ResponseWriter, r *http.Request) {
	var body DatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.datasets.Create(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dataset": item})
}

func (h *Handler) UpdateDataset(w http.ResponseWriter, r *http.Request) {
	var body UpdateDatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.datasets.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("datasetID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dataset": item})
}

// askBody is a statement over the datasets it names, already written.
//
// It is not a tree and it is not a question: whoever wants an answer writes the statement — the
// columns, the grouping, the conditions, the literals — and hands it over whole. This side resolves
// the names in FROM against their declarations, checks every field it touches, and runs it. It does
// not turn anybody's model into SQL, because a statement over a dataset is not a thing this side can
// write better than the caller who knows what it wants.
type askBody struct {
	SQL string `json:"sql"`
	// GroupID is the workspace the question is asked in, which decides which grant counts: a grant
	// to that group inside one, or a grant to the asker in their own space.
	GroupID  string `json:"groupId"`
	DomainID string `json:"domainId"`
}

// AskDataset runs a statement. The datasets it names are resolved from FROM, each field it touches is
// checked against the declaration that owns it, and the answer is recorded with its source.
func (h *Handler) AskDataset(w http.ResponseWriter, r *http.Request) {
	var body askBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	statement := strings.TrimSpace(body.SQL)
	if statement == "" {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{
			"sql": "Ask with a statement.",
		}))
		return
	}
	result, err := h.datasets.AskSQLInDomain(r.Context(), httpx.Actor(r.Context()),
		strings.TrimSpace(body.GroupID), strings.TrimSpace(body.DomainID), statement)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h *Handler) DeleteDataset(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	err := h.datasets.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("datasetID"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// handleSuggestDataset is what the page asks before it has a dataset: the columns a table or a
// statement actually has, each with the meaning its type suggests.
func (h *Handler) SuggestDataset(w http.ResponseWriter, r *http.Request) {
	var body SuggestDatasetInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	columns, err := h.datasets.Suggest(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"columns": columns})
}

// handlePreviewDataset runs the dataset before it is saved — the table, or the query as a
// subquery — so a virtual dataset can be seen rather than trusted.
func (h *Handler) PreviewDataset(w http.ResponseWriter, r *http.Request) {
	var body PreviewInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.datasets.Preview(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h *Handler) PreviewDatasetShardRoute(w http.ResponseWriter, r *http.Request) {
	var body ShardRoutePreviewInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	target, err := h.datasets.PreviewShardRoute(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, target)
}

func (h *Handler) ListDatasetGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := h.datasets.Grants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("datasetID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (h *Handler) SetDatasetGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.DatasourceGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := h.datasets.SetGrants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("datasetID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}
