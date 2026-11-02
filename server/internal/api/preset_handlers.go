package api

import (
	"net/http"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/business/presets"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) handleListPresets(w http.ResponseWriter, r *http.Request) {
	items, err := a.presets.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// handlePresetSpaces answers where this person may write: their own space is not in the list,
// because it is not a row anywhere — the page adds it.
func (a *API) handlePresetSpaces(w http.ResponseWriter, r *http.Request) {
	items, err := a.presets.Spaces(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreatePreset(w http.ResponseWriter, r *http.Request) {
	var body presets.Input
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.presets.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"preset": item})
}

func (a *API) handleUpdatePreset(w http.ResponseWriter, r *http.Request) {
	var body presets.Input
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.presets.Update(r.Context(), actorFrom(r.Context()),
		r.PathValue("presetID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"preset": item})
}

func (a *API) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	version, _ := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err := a.presets.Delete(r.Context(), actorFrom(r.Context()),
		r.PathValue("presetID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
