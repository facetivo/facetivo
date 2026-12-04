package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) startWeComDebug(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in connectors.WeComDebugInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	session, err := a.connectors.StartWeComDebug(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"session": session})
}

func (a *API) getWeComDebug(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, err := a.connectors.WeComDebug(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), r.PathValue("sessionID"), r.URL.Query().Get("before"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"session": session})
}

func (a *API) stopWeComDebug(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := a.connectors.StopWeComDebug(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), r.PathValue("sessionID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) listConnectors(w http.ResponseWriter, r *http.Request) {
	items, err := a.connectors.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) listConnectorDestinations(w http.ResponseWriter, r *http.Request) {
	items, err := a.connectors.Destinations(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), r.URL.Query().Get("view"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) createConnector(w http.ResponseWriter, r *http.Request) {
	var in connectors.ConnectorInput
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
func (a *API) updateConnector(w http.ResponseWriter, r *http.Request) {
	var in connectors.ConnectorInput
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
func (a *API) deleteConnector(w http.ResponseWriter, r *http.Request) {
	if err := a.connectors.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) testWeComConnection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in connectors.WeComTestInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"body": "Enter the Bot ID and secret."}))
		return
	}
	status, err := a.connectors.TestWeCom(r.Context(), actorFrom(r.Context()), r.PathValue("connectorID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": status})
}
