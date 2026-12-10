package api

import (
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/mcptools"
)

func (a *API) mountWorkbench(routes surfaceRoutes) {
	if h := a.mcpTools; h != nil {
		routes.mux.Handle(mcptools.ResourcePath, h)
		routes.mux.HandleFunc("GET "+mcptools.ResourceMeta, h.ResourceMetadata)
		routes.mux.HandleFunc("GET "+mcptools.IssuerMeta, h.IssuerMetadata)
		routes.mux.HandleFunc("GET "+mcptools.OAuthPath+"/authorize", h.Authorize)
		routes.mux.HandleFunc("POST "+mcptools.OAuthPath+"/register", h.Register)
		routes.mux.HandleFunc("POST "+mcptools.OAuthPath+"/token", h.Token)
		routes.mux.Handle("GET "+mcptools.OAuthPath+"/consent", a.requireAuth(h.Consent))
		browser := http.NewCrossOriginProtection()
		routes.mux.Handle("POST "+mcptools.OAuthPath+"/consent", browser.Handler(a.requireAuth(h.Consent)))
		routes.scoped("GET /mcp/grants", a.requireAuth(h.ListGrants))
		routes.scoped("GET /mcp/grants/{grantID}/permissions", a.requireAuth(h.GrantPermissions))
		routes.scoped("PUT /mcp/grants/{grantID}/permissions", browser.Handler(a.requireAuth(h.GrantPermissions)))
		routes.scoped("DELETE /mcp/grants/{grantID}", browser.Handler(a.requireAuth(h.RevokeGrant)))
	}
	if h := a.externalTools; h != nil {
		routes.scoped("GET /external-tools/connections", a.requireAuth(h.List))
		routes.scoped("POST /external-tools/connections", a.requireAuth(h.Create))
		routes.scoped("PUT /external-tools/connections/{id}", a.requireAuth(h.Update))
		routes.scoped("DELETE /external-tools/connections/{id}", a.requireAuth(h.Delete))
		routes.scoped("POST /external-tools/connections/{id}/discover", a.requireAuth(h.Discover))
		routes.scoped("PUT /external-tools/connections/{id}/operations", a.requireAuth(h.Operations))
		routes.scoped("POST /external-tools/connections/{id}/authorizations/start", a.requireAuth(h.AuthorizeConnection))
		routes.scoped("GET /external-tools/catalog", a.requireAuth(h.Catalog))
		routes.scoped("GET /external-tools/identities", a.requireAuth(h.Identities))
		routes.scoped("GET /external-tools/authorizations", a.requireAuth(h.Authorizations))
		routes.scoped("DELETE /external-tools/authorizations/{id}", a.requireAuth(h.RevokeAuthorization))
		routes.scoped("POST /external-tools/authorizations/start", a.requireAuth(h.AuthorizeCall))
		routes.scoped("GET /external-tools/oauth/callback/{issuer}", a.requireAuth(h.OAuthCallback))
	}
	if h := a.prometheus; h != nil {
		routes.scoped("GET /prometheus/connections", a.requireAuth(h.WorkspaceConnections))
		routes.scoped("GET /prometheus/connections/{connectionID}/metrics", a.requireAuth(h.WorkspaceMetrics))
		routes.scoped("POST /prometheus/connections/{connectionID}/query", a.requireAuth(h.WorkspaceQuery))
		routes.scoped("GET /prometheus/patterns", a.requireAuth(h.WorkspacePatterns))
		routes.scoped("PUT /prometheus/patterns", a.requireAuth(h.WorkspacePatterns))
		routes.scoped("GET /agents/{agentID}/prometheus-patterns", a.requireAuth(h.AgentPatterns))
		routes.scoped("PUT /agents/{agentID}/prometheus-patterns", a.requireAuth(h.AgentPatterns))
		routes.scoped("GET /groups/{groupID}/prometheus/patterns", a.requireAuth(a.requireGroupDataEditor(h.WorkspacePatterns)))
		routes.scoped("PUT /groups/{groupID}/prometheus/patterns", a.requireAuth(a.requireGroupDataEditor(h.WorkspacePatterns)))
		routes.scoped("GET /groups/{groupID}/agents/{agentID}/prometheus-patterns", a.requireAuth(a.requireGroupDataEditor(h.AgentPatterns)))
		routes.scoped("PUT /groups/{groupID}/agents/{agentID}/prometheus-patterns", a.requireAuth(a.requireGroupDataEditor(h.AgentPatterns)))
	}

	routes.scoped("POST /datasets/sql/runs", a.requireAuth(a.sqlRuns.SQLRuns("workbench", "submit")))
	routes.scoped("GET /sql/runs", a.requireAuth(a.sqlRuns.SQLRuns("workbench", "list")))
	routes.scoped("GET /sql/runs/{runID}", a.requireAuth(a.sqlRuns.SQLRuns("workbench", "get")))
	routes.scoped("POST /sql/runs/{runID}/cancel", a.requireAuth(a.sqlRuns.SQLRuns("workbench", "cancel")))
	routes.scoped("GET /sql/runs/{runID}/results/{position}", a.requireAuth(a.sqlRuns.SQLRuns("workbench", "result")))
	routes.scoped("POST /dataset-queries", a.requireAuth(a.sqlRuns.DatasetQuery))
	routes.scoped("GET /dataset-queries/{runID}", a.requireAuth(a.sqlRuns.DatasetQuery))
	routes.scoped("DELETE /dataset-queries/{runID}", a.requireAuth(a.sqlRuns.DatasetQuery))

	routes.scoped("GET /datasets", a.requireAuth(a.dataHandler.ListWorkbenchDatasets))
	routes.scoped("GET /datasets/{datasetID}", a.requireAuth(a.dataHandler.GetWorkbenchDataset))
	routes.scoped("GET /datasets/{datasetID}/definitions", a.requireAuth(a.withConversationDataScope(a.dataHandler.DatasetDefinitions)))
	routes.scoped("PUT /datasets/{datasetID}/definitions/{name}", a.requireAuth(a.dataHandler.DatasetDefinitions))
	routes.scoped("DELETE /datasets/{datasetID}/definitions/{name}", a.requireAuth(a.dataHandler.DatasetDefinitions))
	routes.scoped("GET /dataset-domains", a.requireAuth(a.dataHandler.ListDatasetDomains))
	routes.scoped("GET /groups/{groupID}/data-admission", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.GroupDataAdmission)))
	routes.scoped("PUT /groups/{groupID}/data-admission", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.GroupDataAdmission)))
	routes.scoped("GET /groups/{groupID}/data-admission/catalog", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.GroupAdmissionCatalog)))
	routes.scoped("GET /groups/{groupID}/agents/{agentID}/data-scope", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.AgentDataScope)))
	routes.scoped("PUT /groups/{groupID}/agents/{agentID}/data-scope", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.AgentDataScope)))
	routes.scoped("GET /groups/{groupID}/datasets/{datasetID}/definitions", a.requireAuth(a.withConversationDataScope(a.dataHandler.DatasetDefinitions)))
	routes.scoped("PUT /groups/{groupID}/datasets/{datasetID}/definitions/{name}", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.DatasetDefinitions)))
	routes.scoped("DELETE /groups/{groupID}/datasets/{datasetID}/definitions/{name}", a.requireAuth(a.requireGroupDataEditor(a.dataHandler.DatasetDefinitions)))

	// One person's notes, not a shared workspace: the owner is the caller, never a parameter.
	routes.handle("GET /memories", a.requireAuth(a.memories.ListMemories))
	routes.handle("POST /memories", a.requireAuth(a.memories.CreateMemory))
	routes.handle("PATCH /memories/{memoryID}", a.requireAuth(a.memories.UpdateMemory))
	routes.handle("DELETE /memories/{memoryID}", a.requireAuth(a.memories.DeleteMemory))
	if a.briefs != nil {
		routes.scoped("GET /briefs", a.requireAuth(a.briefs.List))
		routes.scoped("POST /briefs", a.requireAuth(a.briefs.Create))
		routes.scoped("GET /briefs/{briefID}", a.requireAuth(a.briefs.Get))
		routes.scoped("PATCH /briefs/{briefID}", a.requireAuth(a.briefs.Update))
		routes.scoped("DELETE /briefs/{briefID}", a.requireAuth(a.briefs.Delete))
		routes.scoped("POST /briefs/import", a.requireAuth(a.briefs.Import))
	}
	if a.handbook != nil {
		routes.scoped("GET /groups/{groupID}/handbook-defaults", a.requireAuth(a.handbook.Group))
		routes.scoped("PUT /groups/{groupID}/handbook-defaults", a.requireAuth(a.handbook.Group))
		routes.scoped("GET /agents/{agentID}/handbook-defaults", a.requireAuth(a.handbook.Agent))
		routes.scoped("PUT /agents/{agentID}/handbook-defaults", a.requireAuth(a.handbook.Agent))
		routes.scoped("GET /handbook/defaults", a.requireAuth(a.handbook.Effective))
	}

	// Presets are a workbench idea: written in somebody's own space or their group's, installed into
	// one conversation's context. No platform permission — who may write is answered by membership.
	routes.handle("GET /presets", a.requireAuth(a.handleListPresets))
	routes.handle("GET /presets/spaces", a.requireAuth(a.handlePresetSpaces))
	routes.handle("GET /presets/by-key/{key}", a.requireAuth(a.handleNamedPreset))
	routes.handle("GET /presets/{presetID}", a.requireAuth(a.handleGetPreset))
	routes.handle("POST /presets", a.requireAuth(a.handleCreatePreset))
	routes.handle("PATCH /presets/{presetID}", a.requireAuth(a.handleUpdatePreset))
	routes.handle("DELETE /presets/{presetID}", a.requireAuth(a.handleDeletePreset))
	routes.handle("GET /conversations/{conversationID}/presets",
		a.requireAuth(a.conversationHTTP.ConversationPresets))
	routes.handle("PUT /conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.conversationHTTP.InstallPreset))
	routes.handle("DELETE /conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.conversationHTTP.DropPreset))

	routes.handle("POST /conversations/{conversationID}/shares",
		a.requireAuth(a.conversationHTTP.CreateShare))
	routes.handle("GET /conversations/{conversationID}/shares",
		a.requireAuth(a.conversationHTTP.ListShares))
	routes.handle("DELETE /shares/{token}", a.requireAuth(a.conversationHTTP.RevokeShare))
	// A share is read by whoever holds the link, which is why this one route sits outside the door:
	// the token is the authorization, and it can be revoked.
	routes.handleFunc("GET /shared/{token}", a.conversationHTTP.SharedConversation)
	routes.handleFunc("GET /shared/{token}/objects/{objectID}", a.conversationHTTP.SharedObject)
	routes.handle("GET /conversations/{conversationID}/notes", a.requireAuth(a.notes.ListNotes))
	routes.handle("POST /conversations/{conversationID}/notes", a.requireAuth(a.notes.CreateNote))
	routes.handle("DELETE /conversations/{conversationID}/notes/{noteID}", a.requireAuth(a.notes.DeleteNote))

	// An object that was put away, read back by id. A chart fence in a reply names one, so the
	// drawing costs a read instead of a query — and a reader who may not see the object sees no chart.
	routes.handle("GET /objects", a.requireAuth(a.objects.ListObjects))
	// The way in for bytes a run did not produce: the entity is the object, the query says where it
	// goes. One request, because a row that exists before its bytes do is a state nothing here wants.
	routes.handle("POST /objects", a.requireAuth(a.objects.CreateObject))
	routes.handle("GET /objects/{objectID}", a.requireAuth(a.objects.GetObject))
	// The bytes are a resource of their own, under the content type they were stored with: a reader
	// that wants the picture and a reader that wants the metadata are asking two different questions.
	routes.handle("GET /objects/{objectID}/body", a.requireAuth(a.objects.GetObjectBody))
	routes.handle("DELETE /objects/{objectID}", a.requireAuth(a.objects.DeleteObject))

	// The workbench writes its own usage events; operational analytics reads are available only in the management plane.
	routes.handle("POST /analytics/session", a.requireAuth(a.analytics.StartSession))
	routes.handle("POST /events", a.requireAuth(a.analytics.RecordEvents))
	// One door, one shape: a statement over the datasets it names. Whoever wants an answer writes the
	// statement; this side resolves, checks and runs it.
	routes.handle("POST /datasets/ask", a.requireAuth(a.withConversationDataScope(a.dataHandler.AskDataset)))
	// A drawing reads this: a panel names a dataset by slug, and the names over its columns come
	// from here rather than from the answer, which only carries the keys.
	routes.handle("GET /datasets/{slug}/shape", a.requireAuth(a.withConversationDataScope(a.dataHandler.DatasetShape)))
	routes.handle("GET /datasets/{slug}/values", a.requireAuth(a.withConversationDataScope(a.dataHandler.DatasetColumnValues)))
	routes.handle("GET /datasets/{slug}/reference", a.requireAuth(a.dataHandler.DatasetReference))
	// A dashboard is a page of answers: no platform permission, because who may write one is answered by
	// membership, and each panel still asks its own dataset for permission when it is drawn.
	routes.handle("GET /dashboards", a.requireAuth(a.dashboards.ListDashboards))
	// Folders are their own thing: a tree of places, with dashboards at the leaves.
	routes.handle("GET /dashboard-folders", a.requireAuth(a.dashboards.ListFolders))
	routes.handle("POST /dashboard-folders", a.requireAuth(a.dashboards.CreateFolder))
	routes.handle("PATCH /dashboard-folders/{id}", a.requireAuth(a.dashboards.RenameFolder))
	routes.handle("DELETE /dashboard-folders/{id}", a.requireAuth(a.dashboards.DeleteFolder))
	routes.handle("POST /dashboards/{id}/move", a.requireAuth(a.dashboards.MoveDashboard))
	routes.handle("POST /dashboards", a.requireAuth(a.dashboards.CreateDashboard))
	routes.handle("POST /dashboards/drafts", a.requireAuth(a.dashboards.CreateDraft))
	routes.handle("GET /dashboards/{id}/draft", a.requireAuth(a.dashboards.GetDraft))
	routes.handle("PUT /dashboards/{id}/draft", a.requireAuth(a.dashboards.SaveDraft))
	routes.handle("DELETE /dashboards/{id}/draft", a.requireAuth(a.dashboards.DiscardDraft))
	routes.handle("POST /dashboards/{id}/draft/publish", a.requireAuth(a.dashboards.PublishDraft))
	// Structured panel queries carry a dataset and a question. SQL queries use /datasets/ask.
	routes.handle("POST /panels/ask", a.requireAuth(a.withConversationDataScope(a.dashboards.AskPanel)))
	routes.scoped("POST /panels/compare", a.requireAuth(a.withConversationDataScope(a.dashboards.ComparePanel)))
	routes.scoped("POST /panels/sql/compare", a.requireAuth(a.withConversationDataScope(a.dashboards.CompareSQLPanel)))
	routes.handle("GET /dashboards/{id}", a.requireAuth(a.dashboards.GetDashboard))
	routes.handle("GET /dashboards/{id}/versions", a.requireAuth(a.dashboards.ListVersions))
	routes.handle("GET /dashboards/{id}/versions/{version}", a.requireAuth(a.dashboards.GetVersion))
	routes.handle("POST /dashboards/{id}/versions/{version}/restore", a.requireAuth(a.dashboards.RestoreVersion))
	routes.handle("PUT /dashboards/{id}", a.requireAuth(a.dashboards.UpdateDashboard))
	routes.handle("DELETE /dashboards/{id}", a.requireAuth(a.dashboards.DeleteDashboard))

	// A saved way of working. An agent belongs to whoever wrote it, and a thread started from one
	// copies its configuration rather than pointing at it — `docs/agent.md`.
	routes.handle("GET /tools", a.requireAuth(a.agents.ListTools))
	routes.handle("GET /agents", a.requireAuth(a.agents.ListAgents))
	routes.handle("POST /agents", a.requireAuth(a.agents.CreateAgent))
	routes.handle("GET /agents/share-targets", a.requireAuth(a.agents.AgentShareTargets))
	routes.handle("GET /agents/{agentID}", a.requireAuth(a.agents.GetAgent))
	routes.handle("PATCH /agents/{agentID}", a.requireAuth(a.agents.UpdateAgent))
	routes.handle("DELETE /agents/{agentID}", a.requireAuth(a.agents.DeleteAgent))
	routes.handle("GET /agents/{agentID}/grants", a.requireAuth(a.agents.ListAgentGrants))
	routes.handle("PUT /agents/{agentID}/grants", a.requireAuth(a.agents.SetAgentGrants))

	// Which documents run as written is a setting about a document, a writer or a place — never a
	// property of the document being read.
	routes.handle("GET /document-trust", a.requireAuth(a.documents.Trusts))
	routes.handle("PUT /document-trust", a.requireAuth(a.documents.SetTrust))

	routes.handle("GET /documents", a.requireAuth(a.documents.List))
	routes.handle("POST /documents", a.requireAuth(a.documents.Create))
	routes.handle("GET /documents/{id}", a.requireAuth(a.documents.Get))
	// The text, on its own resource: a page is kilobytes of words beside a few hundred bytes of
	// metadata, and only the words are worth a conditional request.
	routes.handle("GET /documents/{id}/body", a.requireAuth(a.documents.GetBody))
	routes.handle("GET /documents/{id}/versions", a.requireAuth(a.documents.ListVersions))
	routes.handle("GET /documents/{id}/versions/{version}", a.requireAuth(a.documents.GetVersion))
	routes.handle("POST /documents/{id}/versions/{version}/restore", a.requireAuth(a.documents.RestoreVersion))
	routes.handle("GET /documents/{id}/draft/body", a.requireAuth(a.documents.GetDraftBody))
	routes.handle("PATCH /documents/{id}", a.requireAuth(a.documents.Update))
	routes.handle("PUT /documents/{id}/draft", a.requireAuth(a.documents.SaveDraft))
	routes.handle("DELETE /documents/{id}/draft", a.requireAuth(a.documents.DiscardDraft))
	routes.handle("POST /documents/{id}/move", a.requireAuth(a.documents.Move))
	routes.handle("DELETE /documents/{id}", a.requireAuth(a.documents.Delete))

	routes.handle("POST /agents/{agentID}/conversations",
		a.requireAuth(a.agents.StartAgentConversation))

	routes.handle("GET /conversations", a.requireAuth(a.conversationHTTP.ListConversations))
	routes.handle("POST /conversations", a.requireAuth(a.conversationHTTP.CreateConversation))
	routes.handle("GET /conversations/{conversationID}", a.requireAuth(a.conversationHTTP.GetConversation))
	routes.handle("PATCH /conversations/{conversationID}", a.requireAuth(a.conversationHTTP.UpdateConversation))
	routes.handle("DELETE /conversations/{conversationID}", a.requireAuth(a.conversationHTTP.DeleteConversation))
	routes.handle("POST /conversations/{conversationID}/turns", a.requireAuth(a.conversationHTTP.SubmitTurn))
	routes.handle("GET /conversations/{conversationID}/snapshot", a.requireAuth(a.conversationHTTP.ConversationSnapshot))
	routes.handle("GET /conversations/{conversationID}/events", a.requireAuth(a.conversationHTTP.ConversationEvents))
	routes.handle("POST /turns/{turnID}/cancel", a.requireAuth(a.conversationHTTP.CancelTurn))
	routes.handle("POST /interactions/{interactionID}/respond", a.requireAuth(a.conversationHTTP.RespondInteraction))
	routes.handle("PUT /messages/{messageID}/feedback", a.requireAuth(a.conversationHTTP.RateMessage))
	a.mountIntegrations(routes)

	if a.connectors != nil {
		routes.handle("GET /connectors", a.inWorkspace(false, a.listConnectors))
		routes.handle("GET /connectors/{connectorID}/destinations", a.inWorkspace(false, a.listConnectorDestinations))
		routes.handle("POST /connectors/test", a.inWorkspace(true, a.testWeComConnection))
		routes.handle("POST /connectors/{connectorID}/test", a.inWorkspace(true, a.testWeComConnection))
		routes.scoped("POST /connectors/{connectorID}/debug", a.inWorkspace(true, a.startWeComDebug))
		routes.scoped("GET /connectors/{connectorID}/debug", a.inWorkspace(true, a.getWeComDebug))
		routes.scoped("GET /connectors/{connectorID}/debug/{sessionID}", a.inWorkspace(true, a.getWeComDebug))
		routes.scoped("DELETE /connectors/{connectorID}/debug/{sessionID}", a.inWorkspace(true, a.stopWeComDebug))
		routes.handle("POST /connectors", a.inWorkspace(true, a.createConnector))
		routes.handle("PUT /connectors/{connectorID}", a.inWorkspace(true, a.updateConnector))
		routes.handle("DELETE /connectors/{connectorID}", a.inWorkspace(true, a.deleteConnector))
	}
}
