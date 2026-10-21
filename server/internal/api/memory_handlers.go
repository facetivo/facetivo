package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
)

// handleListMemories returns the caller's own notes, newest first, optionally narrowed by a
// substring the interface is looking for. Nothing here takes an owner: the owner is whoever
// is asking.
func (a *API) handleListMemories(w http.ResponseWriter, r *http.Request) {
	items, err := a.memories.List(r.Context(), actorFrom(r.Context()), r.URL.Query().Get("query"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content              string `json:"content"`
		SourceConversationID string `json:"sourceConversationId"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.memories.Create(r.Context(), actorFrom(r.Context()), body.Content,
		body.SourceConversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"memory": item})
}

func (a *API) handleUpdateMemory(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.memories.Update(r.Context(), actorFrom(r.Context()),
		r.PathValue("memoryID"), body.Content)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"memory": item})
}

func (a *API) handleDeleteMemory(w http.ResponseWriter, r *http.Request) {
	if err := a.memories.Delete(r.Context(), actorFrom(r.Context()),
		r.PathValue("memoryID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
