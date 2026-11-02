package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

func (a *API) handleListConversations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	items, next, err := a.conversations.List(r.Context(), actorFrom(r.Context()),
		query.Get("cursor"), query.Get("group"), limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": next})
}

func (a *API) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var body service.CreateConversationInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.conversations.Create(r.Context(), actorFrom(r.Context()), body,
		httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"conversation": item})
}

func (a *API) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	item, err := a.conversations.Get(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversation": item})
}

func (a *API) handleUpdateConversation(w http.ResponseWriter, r *http.Request) {
	var body service.UpdateConversationInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.conversations.Update(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversation": item})
}

func (a *API) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	if err := a.conversations.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"), version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (a *API) handleListMessages(w http.ResponseWriter, r *http.Request) {
	conversationID := r.PathValue("conversationID")
	items, err := a.conversations.Messages(r.Context(), actorFrom(r.Context()), conversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// The transcript alone cannot say the turn is parked: the question lives on the tool
	// call, so it travels beside the messages.
	pending, err := a.conversations.PendingQuestion(r.Context(), actorFrom(r.Context()), conversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// How full the window is travels with the transcript: the ring above the composer would
	// otherwise need a second request that has to be kept in step with this one.
	context, err := a.conversations.ContextUsage(r.Context(), actorFrom(r.Context()), conversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// Whether the turn is still open is not in the rows: every finished step is `complete`, so the
	// transcript of a turn in progress reads like a turn that ended. The client needs the fact
	// itself — a rating row belongs under the reply, and a reply that is still being written has no
	// end to put it under.
	turn, err := a.conversations.TurnState(r.Context(), actorFrom(r.Context()), conversationID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"items": items, "pending": pending, "context": context, "turn": turn,
	})
}

// handleSendMessage is the one streaming endpoint. Deltas go out as they arrive so
// the browser can render the answer being written; the finished message comes last
// so the client can replace its local copy with the stored one.
func (a *API) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Content string `json:"content"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	a.streamTurn(w, r, func(emit func(service.Event) error) (*domain.Message, error) {
		return a.conversations.Send(r.Context(), actorFrom(r.Context()),
			r.PathValue("conversationID"), body.Content, httpx.LocaleOptional(r), emit)
	})
}

// handleSkipQuestion resumes a parked turn with nothing. Skipping is a kind of answer —
// an empty one — so it streams the same way and the model keeps talking from there.
func (a *API) handleSkipQuestion(w http.ResponseWriter, r *http.Request) {
	a.streamTurn(w, r, func(emit func(service.Event) error) (*domain.Message, error) {
		return a.conversations.Skip(r.Context(), actorFrom(r.Context()),
			r.PathValue("conversationID"), httpx.LocaleOptional(r), emit)
	})
}

// How often a turn says "still connected" into a stream that has nothing to say. Short enough to
// keep a proxy from idling the connection out, long enough to be a rounding error in bandwidth.
const keepAliveInterval = 15 * time.Second

// streamTurn owns the shape of every streaming turn: same headers, same events, same
// treatment of a parked run. Only which step starts it differs.
func (a *API) streamTurn(w http.ResponseWriter, r *http.Request,
	run func(emit func(service.Event) error) (*domain.Message, error)) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.Fail(w, r, httpx.NewError(http.StatusInternalServerError, "stream_unsupported",
			"This server cannot stream responses."))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	// One writer at a time: the turn writes from its own goroutine and the keep-alive below
	// writes from another, and an http.ResponseWriter is not safe to share.
	var writing sync.Mutex
	write := func(frame string) {
		writing.Lock()
		defer writing.Unlock()
		fmt.Fprint(w, frame)
		flusher.Flush()
	}

	// A title is written from its own goroutine, which can outlive the turn: a frame for a stream
	// that has already been answered is not an error, it is just late.
	var streaming atomic.Bool
	streaming.Store(true)
	defer streaming.Store(false)

	// One frame is one JSON object and its kind is a field in it, not a name on the line above it:
	// a client switches on `type`, and the wire does not invent a second vocabulary for the same
	// thing a transcript already names.
	send := func(kind string, payload any) {
		if !streaming.Load() {
			return
		}
		frame := map[string]any{"type": kind}
		if object, ok := payload.(map[string]any); ok {
			for key, value := range object {
				frame[key] = value
			}
		} else if payload != nil {
			frame["value"] = payload
		}
		data, err := json.Marshal(frame)
		if err != nil {
			return
		}
		write(fmt.Sprintf("data: %s\n\n", data))
	}

	// A comment line every so often, for two reasons: a proxy that idles out a silent connection
	// has something to forward, and the write deadline (which only applies to writes) is what
	// notices a client that has gone away. A stream can legitimately say nothing for minutes —
	// a model thinking, a slow query — and saying "still here" is cheaper than being cut off.
	stop := make(chan struct{})
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		ticker := time.NewTicker(keepAliveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				write(": keep-alive\n\n")
			}
		}
	}()
	defer func() {
		close(stop)
		<-gone
	}()

	message, err := run(func(event service.Event) error {
		// A compaction is named twice, once at each end: the first says the wait has a
		// reason, the second hands over the summary so the seam can be drawn without waiting
		// for the end of the turn — and says `null` when there is no summary, because the
		// attempt is over either way.
		if event.Title != "" {
			send("title", map[string]any{"title": event.Title})
			return nil
		}
		switch event.Compaction {
		case service.CompactionStarted:
			send("compacting", nil)
			return nil
		case service.CompactionEnded:
			send("compacted", map[string]any{"message": event.Summary})
			return nil
		}
		// One model call ended and the next is starting. Said before anything else, because the
		// client keeps the working-out of a step apart from the next step's: two thoughts glued
		// into one block is a paragraph nobody wrote.
		if event.Step > 0 {
			send("step", map[string]any{"index": event.Step})
			return nil
		}
		delta := event.Delta
		// The working-out gets its own event name: a client that only knows `delta` must not
		// append it to the answer, because it is not what the model said.
		if delta.Reasoning != "" {
			send("reasoning", map[string]any{"text": delta.Reasoning})
			return nil
		}
		send("delta", map[string]any{"text": delta.Text})
		return nil
	})
	if errors.Is(err, service.ErrAwaitingInput) {
		// The turn is not over; it is parked on a question. The next message is the answer.
		send("awaiting", map[string]any{"message": message})
		return
	}
	if err != nil {
		code := service.ErrorCode(err)
		send("error", map[string]any{
			"code":      code,
			"message":   upstreamText(err),
			"retryable": retryable(code),
		})
		return
	}
	send("done", map[string]any{"message": message})
}

// handleCancelConversation records a stop against the reply being written. The
// response is empty: the acknowledgement is the stream ending, not this call.
func (a *API) handleCancelConversation(w http.ResponseWriter, r *http.Request) {
	if err := a.conversations.Cancel(r.Context(), actorFrom(r.Context()),
		r.PathValue("conversationID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// handleRateMessage records what the reader thinks of one reply. The response is empty: the
// page already drew the choice, and a rating has nothing to say back.
func (a *API) handleRateMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rating int `json:"rating"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := a.conversations.RateMessage(r.Context(), actorFrom(r.Context()),
		r.PathValue("messageID"), body.Rating); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// retryable says whether resending may work, not whether to retry automatically.
func retryable(code string) bool {
	switch code {
	case "upstream_unavailable", "upstream_rate_limited", "internal":
		return true
	default:
		return false
	}
}

// upstreamText keeps stream errors readable: the console shows this string
// verbatim, so a wrapped error would leak the transport details.
func upstreamText(err error) string {
	var apiErr *httpx.Error
	if errors.As(err, &apiErr) {
		return apiErr.Message
	}
	return err.Error()
}
