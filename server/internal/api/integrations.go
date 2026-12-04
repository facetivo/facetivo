package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

func (a *API) mountIntegrations(routes surfaceRoutes) {
	if a.integrations == nil {
		return
	}
	routes.scoped("GET /integrations", a.inWorkspace(false, a.integrations.Index))
	routes.scoped("GET /integrations/outbound", a.inWorkspace(false, a.listOutboundDeclarations))
	routes.scoped("POST /integrations/bindings", a.inWorkspace(false, a.integrations.CreateBinding))
	routes.scoped("PUT /integrations/bindings/{bindingID}", a.inWorkspace(false, a.integrations.UpdateBinding))
	routes.scoped("DELETE /integrations/bindings/{bindingID}", a.inWorkspace(false, a.integrations.DeleteBinding))
	routes.scoped("POST /integrations/bindings/{bindingID}/test", a.inWorkspace(false, a.integrations.TestBinding))
	routes.scoped("POST /integrations/preview-schedule", a.inWorkspace(false, a.integrations.PreviewSchedule))
	routes.scoped("POST /integrations/endpoints", a.inWorkspace(true, a.integrations.CreateEndpoint))
	routes.scoped("DELETE /integrations/endpoints/{endpointID}", a.inWorkspace(true, a.integrations.DeleteEndpoint))
	routes.scoped("GET /integrations/runs", a.inWorkspace(false, a.integrations.ListRuns))
	routes.scoped("GET /integrations/runs/{runID}", a.inWorkspace(false, a.integrations.GetRun))
	routes.scoped("POST /integrations/runs/{runID}/retry", a.inWorkspace(false, a.integrations.RetryRun))
	routes.scoped("POST /integrations/runs/{runID}/deliveries/{toolID}/retry", a.inWorkspace(false, a.integrations.RetryDelivery))
}

// inWorkspace resolves the same group rights used by the Workbench space switcher.
func (a *API) inWorkspace(manage bool, next http.HandlerFunc) http.HandlerFunc {
	return a.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		group := r.URL.Query().Get("group")
		if group == "" {
			next(w, r)
			return
		}
		id, err := uuid.Parse(group)
		if err != nil {
			httpx.Fail(w, r, httpx.ErrNotFound)
			return
		}
		ctx := r.Context()
		access, err := a.groups.Access(ctx, actorFrom(ctx), id.String())
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !access.CanEnter || manage && !access.CanManage {
			httpx.Fail(w, r, httpx.ErrForbidden)
			return
		}
		next(w, r.WithContext(workspace.WithAccess(ctx, id.String(), access.CanManage)))
	})
}

func (a *API) listOutboundDeclarations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := actorFrom(ctx)
	query := r.URL.Query()
	ownerType, ownerID := query.Get("ownerType"), query.Get("ownerId")
	items, inherited, overridden := []integrations.Binding{}, []integrations.Binding{}, []integrations.Binding{}
	agentID := ""
	if ownerType == "draft" {
		agentID = query.Get("agentId")
		if agentID != "" {
			if err := a.conversations.CheckIntegrationTarget(ctx, actor.ID, "agent", agentID, ""); err != nil {
				httpx.Fail(w, r, err)
				return
			}
		}
	} else {
		var err error
		items, err = a.integrations.Outbound(ctx, actor.ID, ownerType, ownerID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if ownerType == "conversation" {
			conversation, err := a.conversations.Get(ctx, actor, ownerID)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			agentID = conversation.AgentID
		}
	}
	if agentID != "" {
		defaults, err := a.integrations.EffectiveOutbound(ctx, actor.ID, agentID, "")
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		local := make(map[[3]string]bool, len(items))
		for _, declaration := range items {
			local[outboundDestination(declaration)] = true
		}
		for _, declaration := range defaults {
			if local[outboundDestination(declaration)] {
				overridden = append(overridden, declaration)
			} else {
				inherited = append(inherited, declaration)
			}
		}
	}
	if a.connectors == nil {
		httpx.Fail(w, r, httpx.ErrNotFound)
		return
	}
	connections, err := a.connectors.List(ctx, actor)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"bindings": items, "inherited": inherited, "overridden": overridden, "connections": connections})
}

func outboundDestination(binding integrations.Binding) [3]string {
	key := [3]string{binding.ConnectionID}
	if binding.Recipient != nil {
		key[1], key[2] = binding.Recipient.ChatType, binding.Recipient.ChatID
	}
	return key
}
