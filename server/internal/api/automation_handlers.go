package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

func (a *API) listScheduledTasks(w http.ResponseWriter, r *http.Request) {
	items, err := a.tasks.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) createScheduledTask(w http.ResponseWriter, r *http.Request) {
	var in service.ScheduledTaskInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	task, err := a.tasks.Save(r.Context(), actorFrom(r.Context()), "", in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"task": task})
}
func (a *API) updateScheduledTask(w http.ResponseWriter, r *http.Request) {
	var in service.ScheduledTaskInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	task, err := a.tasks.Save(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"task": task})
}
func (a *API) deleteScheduledTask(w http.ResponseWriter, r *http.Request) {
	if err := a.tasks.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("taskID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
func (a *API) listScheduledTaskRuns(w http.ResponseWriter, r *http.Request) {
	items, err := a.tasks.Runs(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func (a *API) runScheduledTask(w http.ResponseWriter, r *http.Request) {
	run, err := a.tasks.RunNow(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"run": run})
}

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
	var in service.IMConnectorInput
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
	var in service.IMConnectorInput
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
