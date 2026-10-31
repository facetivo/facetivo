package api

import (
	"net/http"
	"strconv"
	"time"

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

// How often a turn says "still connected" into a stream that has nothing to say. Short enough to
// keep a proxy from idling the connection out, long enough to be a rounding error in bandwidth.
const keepAliveInterval = 15 * time.Second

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
