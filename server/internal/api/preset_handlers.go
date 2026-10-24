package api

import (
	"net/http"
	"strconv"

	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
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
	var body service.PresetInput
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
	var body service.PresetInput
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

// handleConversationPresets answers what this thread has installed, with the presets themselves so a
// page can draw them without a second call per id.
func (a *API) handleConversationPresets(w http.ResponseWriter, r *http.Request) {
	actor := actorFrom(r.Context())
	id := r.PathValue("conversationID")
	if _, err := a.conversations.Get(r.Context(), actor, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	assembly, installed, err := a.presets.Snapshot(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"assembly":  assembly,
		"installed": installed,
	})
}

// handleInstallPreset takes a key rather than an id: it is what a person reads in the list and what a
// model names when it asks for one, and the space it resolves in is the caller's own.
func (a *API) handleInstallPreset(w http.ResponseWriter, r *http.Request) {
	actor := actorFrom(r.Context())
	id := r.PathValue("conversationID")
	if _, err := a.conversations.Get(r.Context(), actor, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	assembly, preset, err := a.presets.Install(r.Context(), actor, id, r.PathValue("key"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"assembly": assembly, "preset": preset})
}

func (a *API) handleDropPreset(w http.ResponseWriter, r *http.Request) {
	actor := actorFrom(r.Context())
	id := r.PathValue("conversationID")
	if _, err := a.conversations.Get(r.Context(), actor, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	assembly, err := a.presets.Drop(r.Context(), actor, id, r.PathValue("key"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"assembly": assembly})
}
