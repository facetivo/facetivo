package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

// handleListTools is the catalogue a person choosing between tools reads. It is the registry's
// own answer — name, sentence, domain, glyph — rather than a table kept in a page: a page's copy
// of what a tool does would be somebody else's knowledge written down a second time.
func (a *API) handleListTools(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": a.agents.Tools()})
}

// handleListAgents returns every agent the caller may use: their own, shared with them, or open to
// the platform. The `access` field says which, so the page can draw the editable ones differently.
func (a *API) handleListAgents(w http.ResponseWriter, r *http.Request) {
	items, err := a.agents.List(r.Context(), actorFrom(r.Context()))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	var body service.AgentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.agents.Create(r.Context(), actorFrom(r.Context()), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"agent": item})
}

func (a *API) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	item, err := a.agents.Get(r.Context(), actorFrom(r.Context()), r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"agent": item})
}

func (a *API) handleUpdateAgent(w http.ResponseWriter, r *http.Request) {
	var body service.AgentInput
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	item, err := a.agents.Update(r.Context(), actorFrom(r.Context()), r.PathValue("agentID"), body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"agent": item})
}

func (a *API) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	version := int64(intQuery(r.URL.Query().Get("version"), 0))
	if err := a.agents.Delete(r.Context(), actorFrom(r.Context()), r.PathValue("agentID"),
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
func (a *API) handleAgentShareTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := a.agents.ShareTargets(r.Context(), actorFrom(r.Context()),
		r.URL.Query().Get("q"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, targets)
}

func (a *API) handleListAgentGrants(w http.ResponseWriter, r *http.Request) {
	grants, err := a.agents.Grants(r.Context(), actorFrom(r.Context()),
		r.PathValue("agentID"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (a *API) handleSetAgentGrants(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Grants []domain.AgentGrant `json:"grants"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	grants, err := a.agents.SetGrants(r.Context(), actorFrom(r.Context()),
		r.PathValue("agentID"), body.Grants)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"grants": grants})
}

func (a *API) handleStartAgentConversation(w http.ResponseWriter, r *http.Request) {
	item, err := a.conversations.Create(r.Context(), actorFrom(r.Context()),
		service.CreateConversationInput{AgentID: r.PathValue("agentID")},
		httpx.LocaleOptional(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"conversation": item})
}
