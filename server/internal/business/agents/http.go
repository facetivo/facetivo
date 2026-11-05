package agents

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/conversations"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// handleListTools is the catalogue a person choosing between tools reads. It is the registry's
// own answer — name, sentence, domain, glyph — rather than a table kept in a page: a page's copy
// of what a tool does would be somebody else's knowledge written down a second time.
// Handler is this module's HTTP surface.
type Handler struct {
	service *Service
	// threads opens a conversation from an agent: what that thread inherits is the conversation's
	// business, so this handler asks it rather than assembling one.
	threads *conversations.Service
}

func NewHandler(service *Service, threads *conversations.Service) *Handler {
	return &Handler{service: service, threads: threads}
}

func (h *Handler) ListTools(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": h.service.Tools()})
}

// agentListResponse is one page of what the caller may use, and how many there are in all: a
// list that silently stopped at a round number was a list somebody had to guess the size of.
type agentListResponse struct {
	Items    []domain.Agent `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}

// handleListAgents returns every agent the caller may use: their own, shared with them, or open to
// the platform. The `access` field says which, so the page can draw the editable ones differently.
// `home` narrows it to one space, which is the only way a page of it can be that space's page.
func (h *Handler) ListAgents(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := h.service.List(r.Context(), httpx.Actor(r.Context()),
		httpx.OptionalQuery(query, "home"), query.Get("q"),
		httpx.IntQuery(query.Get("page"), 1), httpx.IntQuery(query.Get("pageSize"), 20))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, agentListResponse{
		Items: result.Items, Total: result.Total, Page: result.Page, PageSize: result.PageSize,
	})
}

func (h *Handler) CreateAgent(w http.ResponseWriter, r *http.Request) {
	var body AgentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Create(r.Context(), httpx.Actor(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"agent": item})
}

func (h *Handler) GetAgent(w http.ResponseWriter, r *http.Request) {
	item, err := h.service.Get(r.Context(), httpx.Actor(r.Context()), r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"agent": item})
}

func (h *Handler) UpdateAgent(w http.ResponseWriter, r *http.Request) {
	var body AgentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := h.service.Update(r.Context(), httpx.Actor(r.Context()), r.PathValue("agentID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"agent": item})
}

func (h *Handler) DeleteAgent(w http.ResponseWriter, r *http.Request) {
	version := int64(httpx.IntQuery(r.URL.Query().Get("version"), 0))
	if err := h.service.Delete(r.Context(), httpx.Actor(r.Context()), r.PathValue("agentID"),
		version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// handleStartAgentConversation is the short way to begin a thread with an agent: the page says
// which agent, and the conversation says the rest. The generic create route takes an `agentId`
// too; both end in the same service call.
// handleAgentShareTargets is the search behind the sharing dialog: people by name or username,
// and the groups the caller may name. It answers with ids and names, never an email or a role.
func (h *Handler) AgentShareTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := h.service.ShareTargets(r.Context(), httpx.Actor(r.Context()),
		r.URL.Query().Get("q"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, targets)
}

func (h *Handler) ListAgentGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := h.service.Grants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (h *Handler) SetAgentGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.AgentGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := h.service.SetGrants(r.Context(), httpx.Actor(r.Context()),
		r.PathValue("agentID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (h *Handler) StartAgentConversation(w http.ResponseWriter, r *http.Request) {
	item, err := h.threads.Create(r.Context(), httpx.Actor(r.Context()),
		conversations.CreateConversationInput{AgentID: r.PathValue("agentID")},
		httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"conversation": item})
}
