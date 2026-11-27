package data

import (
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// windowOf reads the window every read on this page shares: seven days unless asked.
func windowOf(w http.ResponseWriter, r *http.Request) (time.Time, time.Time, bool) {
	query := r.URL.Query()
	to := time.Now().UTC()
	from := to.AddDate(0, 0, -7)
	for name, target := range map[string]*time.Time{"from": &from, "to": &to} {
		value := query.Get(name)
		if value == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			httpx.Fail(w, r, httpx.ValidationError(map[string]string{
				name: "a moment is written as 2026-10-01T00:00:00Z",
			}))
			return from, to, false
		}
		*target = at
	}
	return from, to, true
}

// RecordEvents takes a batch from a browser and answers 202. It never fails the page.
func (h *Handler) RecordEvents(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Events []EventInput `json:"events"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"events": err.Error()}))
		return
	}
	stored, err := h.datasets.RecordEvents(r.Context(), httpx.Actor(r.Context()), body.Events)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"stored": stored})
}

// Insights is the behaviour page.
func (h *Handler) Insights(w http.ResponseWriter, r *http.Request) {
	from, to, ok := windowOf(w, r)
	if !ok {
		return
	}
	out, err := h.datasets.Insights(r.Context(), httpx.Actor(r.Context()), from, to)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// Sessions is the drill-down: the visits that touched one kind of thing.
func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	from, to, ok := windowOf(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	rows, err := h.datasets.Sessions(r.Context(), httpx.Actor(r.Context()),
		query.Get("entity"), query.Get("actor"), from, to)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

// SessionSequence is one visit, in order.
func (h *Handler) SessionSequence(w http.ResponseWriter, r *http.Request) {
	rows, err := h.datasets.SessionSequence(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("sessionID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

// People is the person filter: who used the product in the window.
func (h *Handler) People(w http.ResponseWriter, r *http.Request) {
	from, to, ok := windowOf(w, r)
	if !ok {
		return
	}
	rows, err := h.datasets.People(r.Context(), httpx.Actor(r.Context()), from, to)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": rows})
}

// PersonDetail is one person's own numbers — the aggregate behind a name, no sessions in it.
func (h *Handler) PersonDetail(w http.ResponseWriter, r *http.Request) {
	from, to, ok := windowOf(w, r)
	if !ok {
		return
	}
	detail, err := h.datasets.PersonDetail(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("actorID"), from, to)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, detail)
}

// StartSession names a visit before the page reports anything about it.
func (h *Handler) StartSession(w http.ResponseWriter, r *http.Request) {
	id, err := h.datasets.StartSession(r.Context(), httpx.Actor(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"sessionId": id})
}
