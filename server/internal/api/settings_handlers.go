package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

func (a *API) handleGetTitleModel(w http.ResponseWriter, r *http.Request) {
	model, err := a.titles.Get(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"model": model})
}

func (a *API) handleSetTitleModel(w http.ResponseWriter, r *http.Request) {
	var body service.TitleModel
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	model, err := a.titles.Set(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"model": model})
}
