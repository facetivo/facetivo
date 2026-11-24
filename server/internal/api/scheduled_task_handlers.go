package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/scheduledtasks"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (a *API) listScheduledTasks(w http.ResponseWriter, r *http.Request) {
	items, err := a.scheduledTasks.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) getScheduledTask(w http.ResponseWriter, r *http.Request) {
	item, err := a.scheduledTasks.Get(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"task": item})
}

func (a *API) createScheduledTask(w http.ResponseWriter, r *http.Request) {
	var in scheduledtasks.ScheduledTaskInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.scheduledTasks.Save(r.Context(), actorFrom(r.Context()), "", in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"task": item})
}

func (a *API) updateScheduledTask(w http.ResponseWriter, r *http.Request) {
	var in scheduledtasks.ScheduledTaskInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.scheduledTasks.Save(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"task": item})
}

func (a *API) deleteScheduledTask(w http.ResponseWriter, r *http.Request) {
	if err := a.scheduledTasks.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("taskID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) listScheduledTaskRuns(w http.ResponseWriter, r *http.Request) {
	items, err := a.scheduledTasks.Runs(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) runScheduledTaskNow(w http.ResponseWriter, r *http.Request) {
	item, err := a.scheduledTasks.RunNow(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"run": item})
}

func (a *API) resetScheduledTaskConversation(w http.ResponseWriter, r *http.Request) {
	item, err := a.scheduledTasks.ResetConversation(r.Context(), actorFrom(r.Context()), r.PathValue("taskID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"task": item})
}
