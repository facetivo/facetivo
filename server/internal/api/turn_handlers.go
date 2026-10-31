package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
	"github.com/facetivo/facetivo/server/internal/store"
)

func (a *API) handleSubmitTurn(w http.ResponseWriter, r *http.Request) {
	var in service.SubmitTurnInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out, err := a.conversations.SubmitTurn(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"), in, httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, out)
}
func (a *API) handleConversationSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := a.conversations.Snapshot(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, snapshot)
}
func (a *API) handleCancelTurn(w http.ResponseWriter, r *http.Request) {
	t, err := a.conversations.CancelTurn(r.Context(), actorFrom(r.Context()), r.PathValue("turnID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"turn": t})
}
func (a *API) handleRespondInteraction(w http.ResponseWriter, r *http.Request) {
	var in store.RespondInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := a.conversations.RespondInteraction(r.Context(), actorFrom(r.Context()), r.PathValue("interactionID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"turn": t})
}
func eventAfter(r *http.Request) (int64, error) {
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" {
		raw = r.URL.Query().Get("after")
	}
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, httpx.ValidationError(map[string]string{"after": "Provide a non-negative cursor."})
	}
	return n, nil
}
func (a *API) handleConversationEvents(w http.ResponseWriter, r *http.Request) {
	after, err := eventAfter(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cid := r.PathValue("conversationID")
	actor := actorFrom(r.Context())
	initial, err := a.conversations.Events(r.Context(), actor, cid, after)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Fail(w, r, httpx.NewError(http.StatusInternalServerError, "stream_unsupported", "This server cannot stream responses."))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	controller := http.NewResponseController(w)
	send := func(events []domain.StoredEvent) bool {
		for _, e := range events {
			_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Cursor, e.Data); err != nil {
				return false
			}
			flusher.Flush()
			after = e.Cursor
		}
		return true
	}
	if !send(initial) {
		return
	}
	flusher.Flush()
	poll := time.NewTicker(250 * time.Millisecond)
	alive := time.NewTicker(keepAliveInterval)
	defer poll.Stop()
	defer alive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-poll.C:
			events, err := a.conversations.Events(r.Context(), actor, cid, after)
			if err != nil { return }
			if !send(events) {
				return
			}
		case <-alive.C:
			_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
