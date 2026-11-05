package memories

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleListMemories returns the caller's own notes, newest first, optionally narrowed by a
// substring the interface is looking for. Nothing here takes an owner: the owner is whoever
// is asking.
// Handler is this module's HTTP surface.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) ListMemories(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.List(r.Context(), httpx.Actor(r.Context()), query.Get("query"),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": result.Items, "total": result.Total, "page": result.Page, "pageSize": result.PageSize,
	})
}

func (h *Handler) CreateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content              string `json:"content"`
		SourceConversationID string `json:"sourceConversationId"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), body.Content,
		body.SourceConversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"memory": item})
}

func (h *Handler) UpdateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("memoryID"), body.Content)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"memory": item})
}

func (h *Handler) DeleteMemory(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("memoryID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
