package dashboards

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Handler is this module's HTTP surface. A dashboard is read and written whole, so there is no row-level
// route here: `version` on the way out is the optimistic lock on the way in.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

// panelAskBody runs one published dataset with resolved filter values.
type panelAskBody struct {
	Panel structuredPanelQuery `json:"panel"`
	// GroupID identifies the workspace whose dataset grants apply.
	GroupID string `json:"groupId"`
	// Conditions are the current group filter values. Panel.Filters holds the panel's fixed conditions.
	Conditions []panelCondition `json:"conditions,omitempty"`
}

// panelCondition is one comparison, named the way its column is: the caller resolved its own filters,
// this side only writes them.
type panelCondition struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
	// clock is an internally resolved relative boundary, before storage encoding.
	clock *time.Time
}

// AskPanel executes the structured query of a dataset panel.
func (h *Handler) AskPanel(w http.ResponseWriter, r *http.Request) {
	var body panelAskBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	panel, err := structuredPanelOf(body.Panel)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.queryStructuredPanel(r.Context(), httpx.Actor(r.Context()),
		strings.TrimSpace(body.GroupID), panel, body.Conditions)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

type panelCompareBody struct {
	panelAskBody
	Compare compareSpec `json:"compare"`
}

// ComparePanel compares periods for a structured dataset panel.
func (h *Handler) ComparePanel(w http.ResponseWriter, r *http.Request) {
	var body panelCompareBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	panel, err := structuredPanelOf(body.Panel)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.compareStructuredPanel(r.Context(), httpx.Actor(r.Context()),
		strings.TrimSpace(body.GroupID), panel, body.Conditions, body.Compare, time.Now())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

type sqlPanelCompareBody struct {
	Panel      sqlPanelQuery    `json:"panel"`
	GroupID    string           `json:"groupId"`
	Conditions []panelCondition `json:"conditions,omitempty"`
	Compare    compareSpec      `json:"compare"`
}

// CompareSQLPanel compares periods of the result of a SQL statement.
func (h *Handler) CompareSQLPanel(w http.ResponseWriter, r *http.Request) {
	var body sqlPanelCompareBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	panel := body.Panel
	panel.SQL, panel.DomainID = strings.TrimSpace(panel.SQL), strings.TrimSpace(panel.DomainID)
	if panel.SQL == "" {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"panel.sql": "Supply a SQL statement for this panel."}))
		return
	}
	result, err := h.service.compareSQLPanel(r.Context(), httpx.Actor(r.Context()),
		strings.TrimSpace(body.GroupID), panel, body.Conditions, body.Compare, time.Now())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// dashboardListResponse is one page, and how many there are in all: the panel builds a tree of places
// from it, and a tree that stopped at a round number is a dashboard somebody will insist is missing.
type dashboardListResponse struct {
	Items    []domain.DashboardSummary `json:"items"`
	Total    int                       `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"pageSize"`
}

func listHome(r *http.Request) *string {
	query := r.URL.Query()
	if !query.Has("group") {
		return nil
	}
	home := strings.TrimSpace(query.Get("group"))
	return &home
}

func (h *Handler) ListDashboards(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.List(r.Context(), httpx.Actor(r.Context()), listHome(r), query.Get("q"),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, dashboardListResponse(result))
}

// handleCreateDashboard writes one dashboard. Its id is the address, so a name can be changed
// this: an address somebody sent has to keep meaning the same dashboard.
func (h *Handler) CreateDashboard(w http.ResponseWriter, r *http.Request) {
	var body DashboardInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dashboard": item})
}

func (h *Handler) CreateDraft(w http.ResponseWriter, r *http.Request) {
	var body DashboardInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	board, draft, err := h.service.CreateDraft(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"dashboard": board, "draft": draft})
}

func (h *Handler) GetDraft(w http.ResponseWriter, r *http.Request) {
	draft, err := h.service.Draft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (h *Handler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	var body DashboardDraftInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	draft, err := h.service.SaveDraft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"draft": draft})
}

func (h *Handler) PublishDraft(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedDraftVersion int64 `json:"expectedDraftVersion"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	board, err := h.service.PublishDraft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body.ExpectedDraftVersion)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dashboard": board})
}

func (h *Handler) DiscardDraft(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err := h.service.DiscardDraft(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) GetDashboard(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dashboard": item})
}

func (h *Handler) UpdateDashboard(w http.ResponseWriter, r *http.Request) {
	var body DashboardInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dashboard": item})
}

func (h *Handler) DeleteDashboard(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("id"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListFolders says where dashboards can be put. The page builds the tree from this and the dashboard
// list together: one tree, not one per endpoint. `total` is what the tree would hold if it were not
// cut at the ceiling, so a tree that hit it can say so.
func (h *Handler) ListFolders(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.Folders(r.Context(), httpx.Actor(r.Context()), listHome(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": result.Items, "total": result.Total})
}

func (h *Handler) CreateFolder(w http.ResponseWriter, r *http.Request) {
	var body FolderInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.CreateFolder(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"folder": item})
}

func (h *Handler) RenameFolder(w http.ResponseWriter, r *http.Request) {
	var body FolderInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.RenameFolder(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"folder": item})
}

func (h *Handler) DeleteFolder(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteFolder(r.Context(), httpx.Actor(r.Context()), r.PathValue("id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// moveDashboardBody is only where: what a dashboard is does not change by being put somewhere.
type moveDashboardBody struct {
	FolderID *string `json:"folderId"`
}

func (h *Handler) MoveDashboard(w http.ResponseWriter, r *http.Request) {
	var body moveDashboardBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Move(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), body.FolderID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"dashboard": item})
}
