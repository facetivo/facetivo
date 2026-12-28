package analytics

import (
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Use identical explicit bounds for totals, journeys, people, visits and trails.
func windowOf(w http.ResponseWriter, r *http.Request) (Window, bool) {
	q := r.URL.Query()
	win := Window{
		To: time.Now().UTC(), Zone: q.Get("tz"), Path: q.Get("path"), Start: q.Get("start") == "true", End: q.Get("end") == "true",
		Actor: q.Get("actor"), Limit: min(100, max(1, httpx.IntQuery(q.Get("pageSize"), insightRows))),
		Offset: max(0, httpx.IntQuery(q.Get("offset"), 0)),
	}
	if win.Zone == "" {
		win.Zone = "UTC"
	}
	if win.Path == "" {
		win.Path = q.Get("entity")
	}
	for field, target := range map[string]*time.Time{"from": &win.From, "to": &win.To} {
		if value := q.Get(field); value != "" {
			at, err := time.Parse(time.RFC3339, value)
			if err != nil {
				httpx.Fail(w, r, httpx.ValidationError(map[string]string{field: "Choose an ISO date and time."}))
				return win, false
			}
			*target = at
		}
	}
	if win.From.IsZero() {
		win.From = win.To.AddDate(0, 0, -7)
	}
	return win, true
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
	if len(body.Events) > 50 {
		httpx.Fail(w, r, httpx.ValidationError(map[string]string{"events": "Send up to 50 events at a time."}))
		return
	}
	stored, err := h.service.RecordEvents(r.Context(), httpx.Actor(r.Context()), body.Events)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"stored": stored})
}

// Insights is the behaviour page.
func (h *Handler) Insights(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	win.Actor = ""
	win.Summary = r.URL.Query().Get("summary") == "true"
	out, err := h.service.Insights(r.Context(), httpx.Actor(r.Context()), win)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// Sessions is the drill-down: the visits that touched one kind of thing.
func (h *Handler) Sessions(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	rows, err := h.service.Sessions(r.Context(), httpx.Actor(r.Context()), win)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, rows)
}

// SessionSequence is one visit, in order.
func (h *Handler) SessionSequence(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	rows, err := h.service.SessionSequence(r.Context(), httpx.Actor(r.Context()), win, r.PathValue("sessionID"), r.URL.Query().Get("visit"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, rows)
}

// People is the person filter: who used the product in the window.
func (h *Handler) People(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	win.Actor = ""
	rows, err := h.service.People(r.Context(), httpx.Actor(r.Context()), win, strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, rows)
}

// TokenUsage returns account totals or the selected account's model breakdown.
func (h *Handler) TokenUsage(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	report, err := h.service.TokenUsage(r.Context(), httpx.Actor(r.Context()), win, q.Get("q"), q.Get("sort"), q.Get("dir"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

// PersonDetail is one person's own numbers — the aggregate behind a name, no sessions in it.
func (h *Handler) PersonDetail(w http.ResponseWriter, r *http.Request) {
	win, ok := windowOf(w, r)
	if !ok {
		return
	}
	win.Actor = r.PathValue("actorID")
	detail, err := h.service.PersonDetail(r.Context(), httpx.Actor(r.Context()), win)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, detail)
}

// StartSession names a visit before the page reports anything about it.
func (h *Handler) StartSession(w http.ResponseWriter, r *http.Request) {
	id, err := h.service.StartSession(r.Context(), httpx.Actor(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"sessionId": id})
}
