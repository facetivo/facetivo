package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) getContentLanguage(w http.ResponseWriter, r *http.Request) {
	if a.contentLanguage == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	setting, err := a.contentLanguage.Get(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, setting)
}

func (a *API) reviewContentLanguage(w http.ResponseWriter, r *http.Request) {
	if a.contentLanguage == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	report, err := a.contentLanguage.Review(r.Context(), actorFrom(r.Context()), r.URL.Query().Get("locale"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (a *API) setContentLanguage(w http.ResponseWriter, r *http.Request) {
	if a.contentLanguage == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	var input contentlanguage.Setting
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	actor := actorFrom(r.Context())
	result, err := a.contentLanguage.Set(r.Context(), actor, input)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if result.Setting.Version > input.Version {
		httpx.Logger(r.Context()).Info("platform content language changed", "actor_id", actor.ID, "locale", result.Setting.Locale)
	}
	httpx.JSON(w, http.StatusOK, result)
}
