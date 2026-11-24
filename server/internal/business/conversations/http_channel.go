package conversations

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func (h *Handler) ConversationChannels(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Channels(r.Context(), httpx.Actor(r.Context()), r.PathValue("conversationID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) BindChannel(w http.ResponseWriter, r *http.Request) {
	var in domain.ConversationChannelInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.BindChannel(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"channel": item})
}

func (h *Handler) UpdateChannel(w http.ResponseWriter, r *http.Request) {
	var in domain.ConversationChannelInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.UpdateChannel(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), r.PathValue("channelID"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"channel": item})
}

func (h *Handler) DeleteChannel(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteChannel(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("conversationID"), r.PathValue("channelID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
