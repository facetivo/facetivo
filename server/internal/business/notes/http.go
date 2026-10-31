package notes

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Notes are read and written per conversation, and the conversation decides who may: there is
// no note that exists outside a thread.
// Handler is this module's HTTP surface.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) ListNotes(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.List(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), r.URL.Query().Get("query"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) CreateNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), body.Content)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"note": item})
}

func (h *Handler) DeleteNote(w http.ResponseWriter, r *http.Request) {
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), r.PathValue("noteID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
