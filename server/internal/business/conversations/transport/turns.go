package transport

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (h *Handler) SubmitTurn(w http.ResponseWriter, r *http.Request) {
	var in conversations.SubmitTurnInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out, err := h.service.SubmitTurn(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"), in, httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, out)
}
func (h *Handler) ConversationSnapshot(w http.ResponseWriter, r *http.Request) {
	snapshot, err := h.service.Snapshot(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, snapshot)
}
func (h *Handler) CancelTurn(w http.ResponseWriter, r *http.Request) {
	t, err := h.service.CancelTurn(r.Context(), httpx.Actor(r.Context()), r.PathValue("turnID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]any{"turn": t})
}
func (h *Handler) RespondInteraction(w http.ResponseWriter, r *http.Request) {
	var in store.RespondInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	t, err := h.service.RespondInteraction(r.Context(), httpx.Actor(r.Context()), r.PathValue("interactionID"), in)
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
func (h *Handler) ConversationEvents(w http.ResponseWriter, r *http.Request) {
	after, err := eventAfter(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cid := r.PathValue("conversationID")
	actor := httpx.Actor(r.Context())
	initial, active, err := h.service.Follow(r.Context(), actor, cid, after)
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
	// A frame before anything happens, so that a proxy in front has something to forward. An empty
	// body after the headers is a body no buffering layer will pass on until it fills or times out —
	// which is how a stream that is working looks dead for two minutes.
	_, _ = fmt.Fprint(w, ": keep-alive\n\n")
	flusher.Flush()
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
	// The frame that says nothing more is coming. Without it a stream that can never carry another
	// event stays open until something in the middle decides the silence is a fault — which is how
	// a finished conversation ends up showing "reconnecting".
	end := func() bool {
		_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := fmt.Fprintf(w, "event: end\ndata: {\"cursor\": %d}\n\n", after); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send(initial) {
		return
	}
	flusher.Flush()
	if !active {
		end()
		return
	}
	poll := time.NewTicker(250 * time.Millisecond)
	alive := time.NewTicker(keepAliveInterval)
	defer poll.Stop()
	defer alive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-poll.C:
			events, active, err := h.service.Follow(r.Context(), actor, cid, after)
			if err != nil {
				return
			}
			if !send(events) {
				return
			}
			if !active {
				end()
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
