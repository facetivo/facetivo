package api

import (
	"net/http"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/business/presets"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// presetListResponse is one page of the library, and how much of it there is.
type presetListResponse struct {
	Items    []domain.Preset `json:"items"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
}

// handleListPresets is one page of the library. `home` narrows it to one space: a library page is
// that space's, while a conversation asking what it may install wants every space at once.
func (a *API) handleListPresets(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.presets.ListByKind(r.Context(), actorFrom(r.Context()), httpx.OptionalQuery(query, "home"),
		domain.PresetKind(query.Get("kind")), query.Get("q"), httpx.IntQuery(query.Get("page"), 1),
		httpx.IntQuery(query.Get("pageSize"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, presetListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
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

func (a *API) handleGetPreset(w http.ResponseWriter, r *http.Request) {
	item, err := a.presets.Get(r.Context(), actorFrom(r.Context()), r.PathValue("presetID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"preset": item})
}

func (a *API) handleNamedPreset(w http.ResponseWriter, r *http.Request) {
	item, err := a.presets.Named(r.Context(), actorFrom(r.Context()), r.PathValue("key"), r.URL.Query().Get("home"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"preset": item})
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
