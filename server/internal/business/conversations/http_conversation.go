package conversations

import (
	"net/http"
	"strconv"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Handler is this module's HTTP surface: threads, their turns, and the events a page follows.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) LatestForAgent(w http.ResponseWriter, r *http.Request) {
	id, err := h.service.LatestForAgent(r.Context(), httpx.Actor(r.Context()),
		r.URL.Query().Get("agentId"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversationId": id})
}

func (h *Handler) ListConversations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	items, next, err := h.service.List(r.Context(), httpx.Actor(r.Context()),
		query.Get("cursor"), query.Get("group"), limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": next})
}

func (h *Handler) CreateConversation(w http.ResponseWriter, r *http.Request) {
	var body CreateConversationInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), body,
		httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"conversation": item})
}

func (h *Handler) GetConversation(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversation": item})
}

func (h *Handler) UpdateConversation(w http.ResponseWriter, r *http.Request) {
	var body UpdateConversationInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"conversation": item})
}

func (h *Handler) DeleteConversation(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"), version); err != nil {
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
func (h *Handler) RateMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rating int `json:"rating"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := h.service.RateMessage(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("messageID"), body.Rating); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
