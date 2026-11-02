package titles

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Handler is this module's HTTP surface.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) GetTitleModel(w http.ResponseWriter, r *http.Request) {
	model, err := h.service.Get(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"model": model})
}

func (h *Handler) SetTitleModel(w http.ResponseWriter, r *http.Request) {
	var body TitleModel
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	model, err := h.service.Set(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"model": model})
}
