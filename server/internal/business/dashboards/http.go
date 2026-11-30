package dashboards

import (
	"errors"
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

// panelAskBody is one panel and what narrows it: the board's values by filter id, and the filters
// themselves so a condition can be written the way its column is declared.
type panelAskBody struct {
	Panel domain.DashboardPanel `json:"panel"`
	// GroupID is the space the board is open in: its dataset grants are the group's, the same rule a
	// statement sent to /datasets/ask follows.
	GroupID string `json:"groupId"`
	// Conditions are what narrows the panel, already resolved: a board's filter value and a condition
	// the panel carries are the same thing by the time they reach here.
	Conditions []panelCondition `json:"conditions,omitempty"`
}

// panelCondition is one comparison, named the way its column is: the caller resolved its own filters,
// this side only writes them.
type panelCondition struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// AskPanel answers one panel. It writes the statement here — the panel model is this side's — and
// hands it to the dataset side to resolve, check and run.
func (h *Handler) AskPanel(w http.ResponseWriter, r *http.Request) {
	var body panelAskBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	actor := httpx.Actor(r.Context())
	groupID := strings.TrimSpace(body.GroupID)
	statement := strings.TrimSpace(body.Panel.SQL)
	if statement != "" {
		if body.Panel.Dataset != "" || len(body.Panel.Question) != 0 || len(body.Panel.Filters) != 0 || len(body.Conditions) != 0 {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"panel": "A SQL panel supplies its query and filters in the statement."}))
			return
		}
	} else {
		var err error
		statement, err = h.service.panelStatement(r.Context(), actor, groupID, body.Panel, body.Conditions)
		if err != nil {
			var apiError *httpx.Error
			if errors.As(err, &apiError) {
				httpx.Fail(w, r, err)
				return
			}
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"panel": err.Error()}))
			return
		}
	}
	result, err := h.service.declarations.AskSQLInDomain(r.Context(), actor,
		groupID, strings.TrimSpace(body.Panel.DomainID), statement)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

// ComparePanel answers a panel for the period on the board and for the period before it. The
// comparison is computed from the panel's own question; nothing has to be stored for it.
func (h *Handler) ComparePanel(w http.ResponseWriter, r *http.Request) {
	var body panelCompareBody
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	result, err := h.service.ComparePanel(r.Context(), httpx.Actor(r.Context()), body, time.Now())
	if err != nil {
		// A panel that names a column its dataset does not have is a mistake in the panel; anything
		// else — a refusal, a missing dataset, a failed query — is said the way every ask says it.
		var written *statementError
		if errors.As(err, &written) {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{"panel": written.Error()}))
			return
		}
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
	result, err := h.service.List(r.Context(), httpx.Actor(r.Context()),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 20), listHome(r))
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
