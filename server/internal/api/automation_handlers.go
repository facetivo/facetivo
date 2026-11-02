package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) listIMConnectors(w http.ResponseWriter, r *http.Request) {
	items, err := a.connectors.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) listIMDestinations(w http.ResponseWriter, r *http.Request) {
	items, err := a.connectors.Destinations(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) createIMConnector(w http.ResponseWriter, r *http.Request) {
	var in connectors.IMConnectorInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.connectors.Save(r.Context(), actorFrom(r.Context()), "", in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"connector": item})
}
func (a *API) updateIMConnector(w http.ResponseWriter, r *http.Request) {
	var in connectors.IMConnectorInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.connectors.Save(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"connector": item})
}
func (a *API) deleteIMConnector(w http.ResponseWriter, r *http.Request) {
	if err := a.connectors.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
