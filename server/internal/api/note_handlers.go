package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
)

// Notes are read and written per conversation, and the conversation decides who may: there is
// no note that exists outside a thread.
func (a *API) handleListNotes(w http.ResponseWriter, r *http.Request) {
	items, err := a.notes.List(r.Context(), actorFrom(r.Context()),
		r.PathValue("conversationID"), r.URL.Query().Get("query"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.notes.Create(r.Context(), actorFrom(r.Context()),
		r.PathValue("conversationID"), body.Content)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"note": item})
}

func (a *API) handleDeleteNote(w http.ResponseWriter, r *http.Request) {
	if err := a.notes.Delete(r.Context(), actorFrom(r.Context()),
		r.PathValue("conversationID"), r.PathValue("noteID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
