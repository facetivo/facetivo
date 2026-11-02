package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/scheduledtasks"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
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
	var in scheduledtasks.ScheduledTaskInput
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
	var in scheduledtasks.ScheduledTaskInput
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
