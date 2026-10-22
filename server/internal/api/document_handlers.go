package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

// handleListDocuments returns the caller's pages as a flat list. Flat rather than nested: the tree
// is a shape a page paints, and a server that nested them would have to decide what happens to a
// page whose parent is gone.
func (a *API) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	items, err := a.documents.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateDocument(w http.ResponseWriter, r *http.Request) {
	var body service.DocumentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.documents.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"document": item})
}

func (a *API) handleGetDocument(w http.ResponseWriter, r *http.Request) {
	item, err := a.documents.Get(r.Context(), actorFrom(r.Context()), r.PathValue("slug"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"document": item})
}

func (a *API) handleUpdateDocument(w http.ResponseWriter, r *http.Request) {
	var body service.DocumentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.documents.Update(r.Context(), actorFrom(r.Context()), r.PathValue("slug"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"document": item})
}

// handleMoveDocument is both gestures of a drag: a new parent, and a place among that parent's
// children. One endpoint, because a page's position is one fact.
func (a *API) handleMoveDocument(w http.ResponseWriter, r *http.Request) {
	var body service.MoveInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.documents.Move(r.Context(), actorFrom(r.Context()), r.PathValue("slug"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"document": item})
}

func (a *API) handleDeleteDocument(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	if err := a.documents.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("slug"),
		version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
