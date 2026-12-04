package transport

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleConversationPresets answers what this thread has installed, with the presets themselves so a
// page can draw them without a second call per id.
func (h *Handler) ConversationPresets(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	id := r.PathValue("conversationID")
	state, err := h.service.Handbook(r.Context(), actor, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, state)
}

// Install presets by the listed key, resolving matching names only within the current conversation's home.
func (h *Handler) InstallPreset(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	id := r.PathValue("conversationID")
	if _, err := h.service.Get(r.Context(), actor, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	assembly, preset, err := h.service.Install(r.Context(), actor, id, r.PathValue("key"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"assembly": assembly, "preset": preset})
}

func (h *Handler) DropPreset(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r.Context())
	id := r.PathValue("conversationID")
	if _, err := h.service.Get(r.Context(), actor, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	assembly, err := h.service.Drop(r.Context(), actor, id, r.PathValue("key"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"assembly": assembly})
}
