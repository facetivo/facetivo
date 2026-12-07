package documents

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (h *Handler) ListVersions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	query := r.URL.Query()
	var before int64
	if query.Has("before") {
		var err error
		before, err = httpx.PositiveInt64(query.Get("before"), "before")
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	result, err := h.docs.ListVersions(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), before, httpx.IntQuery(query.Get("limit"), 30))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h *Handler) GetVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	version, err := httpx.PositiveInt64(r.PathValue("version"), "version")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.docs.GetVersion(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), version)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"version": item})
}

func (h *Handler) RestoreVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	version, err := httpx.PositiveInt64(r.PathValue("version"), "version")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body struct {
		ExpectedVersion int64 `json:"expectedVersion"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.docs.RestoreVersion(r.Context(), httpx.Actor(r.Context()), r.PathValue("id"), version, body.ExpectedVersion)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"document": documentFull{Document: *item, CanEdit: true}})
}
