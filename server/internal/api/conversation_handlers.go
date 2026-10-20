package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

func (a *API) handleListConversations(w http.ResponseWriter, r *http.Request) {
	items, err := a.conversations.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var body service.CreateConversationInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.conversations.Create(r.Context(), actorFrom(r.Context()), body)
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
	items, err := a.conversations.Messages(r.Context(), actorFrom(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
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

	send := func(event string, payload any) {
		data, err := json.Marshal(payload)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
		flusher.Flush()
	}

	message, err := a.conversations.Send(r.Context(), actorFrom(r.Context()),
		r.PathValue("conversationID"), body.Content, func(delta string) error {
			send("delta", map[string]string{"text": delta})
			return nil
		})
	if err != nil {
		send("error", map[string]string{"message": upstreamText(err)})
		return
	}
	send("done", message)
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
