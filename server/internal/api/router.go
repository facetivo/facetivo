package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/business/scheduledtasks"

	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/business/dashboards"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/memories"
	"github.com/facetivo/facetivo/server/internal/business/notes"

	"github.com/facetivo/facetivo/server/internal/business/documents"

	"github.com/facetivo/facetivo/server/internal/business/groups"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/objects"

	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/platform/auth"
	"github.com/facetivo/facetivo/server/internal/platform/config"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type API struct {
	cfg              config.Config
	users            *accounts.UserService
	groups           *groups.Service
	roles            *accounts.RoleService
	providers        *providers.Handler
	dataHandler      *data.Handler
	dashboards       *dashboards.Handler
	agents           *agents.Handler
	documents        *documents.Handler
	conversations    *conversations.Service
	conversationHTTP *conversations.Handler
	connectors       *connectors.ConnectorService
	scheduledTasks   *scheduledtasks.ScheduledTaskService
	presets          *presets.Service
	titles           *titles.Handler
	memories         *memories.Handler
	notes            *notes.Handler
	objects          *objects.Handler
	signIn           *accounts.SignIn
	session          *auth.Session
	startedAt        time.Time
}

func New(cfg config.Config, users *accounts.UserService, groups *groups.Service,
	roles *accounts.RoleService, providers *providers.Handler,
	dataHandler *data.Handler, dashboards *dashboards.Handler,
	agents *agents.Handler, documents *documents.Handler,
	threads *conversations.Service, presets *presets.Service,
	titles *titles.Handler,
	memories *memories.Handler, notes *notes.Handler, objects *objects.Handler,
	signIn *accounts.SignIn, session *auth.Session) *API {
	return &API{
		cfg: cfg, users: users, groups: groups, roles: roles, providers: providers,
		dataHandler: dataHandler, agents: agents,
		documents:     documents,
		conversations: threads, conversationHTTP: conversations.NewHandler(threads),
		presets: presets, titles: titles, dashboards: dashboards,
		memories: memories, notes: notes, objects: objects,
		signIn: signIn, session: session, startedAt: time.Now(),
	}
}

func (a *API) WithConnectors(connectors *connectors.ConnectorService) *API {
	a.connectors = connectors
	return a
}

func (a *API) WithScheduledTasks(tasks *scheduledtasks.ScheduledTaskService) *API {
	a.scheduledTasks = tasks
	return a
}

func (a *API) Router() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", a.handleHealth)

	// Which door this deployment has decides which routes exist. A standalone
	// process serves the form and signs its own session; an external one has no
	// password to check, so the login, logout and password routes are absent
	// rather than merely guarded.
	mux.HandleFunc("GET /api/auth/config", a.handleAuthConfig)
	mux.Handle("GET /api/auth/me", a.requireAuth(a.handleMe))
	mux.Handle("PATCH /api/auth/me", a.requireAuth(a.handleUpdateProfile))
	if a.cfg.IsStandalone() {
		mux.HandleFunc("POST /api/auth/login", a.handleLogin)
		mux.HandleFunc("POST /api/auth/logout", a.handleLogout)
		mux.Handle("PATCH /api/auth/me/password", a.requireAuth(a.handleChangePassword))
	}

	if a.cfg.HasRole(config.RoleAdmin) || a.cfg.HasRole(config.RoleWorkbench) {
		if a.connectors != nil {
			mux.Handle("GET /api/connectors", a.requireAuth(a.listConnectors))
			mux.Handle("GET /api/connectors/{connectorID}/destinations", a.requireAuth(a.listConnectorDestinations))
			mux.Handle("POST /api/connectors", a.requireAuth(a.createConnector))
			mux.Handle("PUT /api/connectors/{connectorID}", a.requireAuth(a.updateConnector))
			mux.Handle("DELETE /api/connectors/{connectorID}", a.requireAuth(a.deleteConnector))
		}
		if a.scheduledTasks != nil {
			mux.Handle("GET /api/scheduled-tasks", a.requireAuth(a.listScheduledTasks))
			mux.Handle("POST /api/scheduled-tasks", a.requireAuth(a.createScheduledTask))
			mux.Handle("GET /api/scheduled-tasks/{taskID}", a.requireAuth(a.getScheduledTask))
			mux.Handle("PUT /api/scheduled-tasks/{taskID}", a.requireAuth(a.updateScheduledTask))
			mux.Handle("DELETE /api/scheduled-tasks/{taskID}", a.requireAuth(a.deleteScheduledTask))
			mux.Handle("GET /api/scheduled-tasks/{taskID}/runs", a.requireAuth(a.listScheduledTaskRuns))
			mux.Handle("POST /api/scheduled-tasks/{taskID}/run", a.requireAuth(a.runScheduledTaskNow))
			mux.Handle("POST /api/scheduled-tasks/{taskID}/reset-conversation", a.requireAuth(a.resetScheduledTaskConversation))
		}
	}
	if a.cfg.HasRole(config.RoleAdmin) {
		a.mountAdmin(mux)
	}

	mux.HandleFunc("/", a.handleNoRoute)

	var h http.Handler = mux
	h = httpx.SecurityHeaders(h)
	h = httpx.Recoverer(h)
	h = httpx.RequestLogger(slog.Default())(h)
	return httpx.RequestID(h)
}

// mountAdmin is the management plane. A workbench-only process never calls this,
// so the admin routes do not exist there rather than being merely guarded.
func (a *API) mountAdmin(mux *http.ServeMux) {
	mux.Handle("GET /api/overview", a.requireAuth(a.handleOverview))

	mux.Handle("GET /api/users", a.requireAuth(a.handleListUsers))
	mux.Handle("POST /api/users", a.requireAuth(a.handleCreateUser))
	mux.Handle("GET /api/users/{userID}", a.requireAuth(a.handleGetUser))
	mux.Handle("PATCH /api/users/{userID}", a.requireAuth(a.handleUpdateUser))
	mux.Handle("DELETE /api/users/{userID}", a.requireAuth(a.handleDeleteUser))
	if a.cfg.IsStandalone() {
		// Somebody else's secret can only be replaced where secrets are the way in.
		mux.Handle("POST /api/users/{userID}/password", a.requireAuth(a.handleResetPassword))
	}

	mux.Handle("GET /api/roles", a.requireAuth(a.handleListRoles))
	mux.Handle("POST /api/roles", a.requireAuth(a.handleCreateRole))
	mux.Handle("PATCH /api/roles/{roleKey}", a.requireAuth(a.handleUpdateRole))
	mux.Handle("DELETE /api/roles/{roleKey}", a.requireAuth(a.handleDeleteRole))
	mux.Handle("GET /api/roles/{roleKey}/permissions", a.requireAuth(a.handleListRolePermissions))
	mux.Handle("PUT /api/roles/{roleKey}/permissions", a.requireAuth(a.handleSetRolePermissions))
	mux.Handle("GET /api/roles/{roleKey}/members", a.requireAuth(a.handleListRoleMembers))
	mux.Handle("GET /api/permissions", a.requireAuth(a.handleListPermissions))

	mux.Handle("GET /api/settings/title-model", a.requireAuth(a.titles.GetTitleModel))
	mux.Handle("PUT /api/settings/title-model", a.requireAuth(a.titles.SetTitleModel))

	mux.Handle("GET /api/providers", a.requireAuth(a.providers.ListProviders))
	mux.Handle("POST /api/providers", a.requireAuth(a.providers.CreateProvider))
	mux.Handle("GET /api/providers/{providerID}", a.requireAuth(a.providers.GetProvider))
	mux.Handle("PATCH /api/providers/{providerID}", a.requireAuth(a.providers.UpdateProvider))
	mux.Handle("DELETE /api/providers/{providerID}", a.requireAuth(a.providers.DeleteProvider))
	mux.Handle("POST /api/providers/{providerID}/models", a.requireAuth(a.providers.DiscoverProviderModels))
	mux.Handle("POST /api/providers/{providerID}/test", a.requireAuth(a.providers.TestProvider))
	mux.Handle("POST /api/providers/discover", a.requireAuth(a.providers.DiscoverDraft))

	// One person's notes, not a shared workspace: the owner is the caller, never a parameter.
	mux.Handle("GET /api/memories", a.requireAuth(a.memories.ListMemories))
	mux.Handle("POST /api/memories", a.requireAuth(a.memories.CreateMemory))
	mux.Handle("PATCH /api/memories/{memoryID}", a.requireAuth(a.memories.UpdateMemory))
	mux.Handle("DELETE /api/memories/{memoryID}", a.requireAuth(a.memories.DeleteMemory))

	// Presets are a workbench idea: written in somebody's own space or their group's, installed into
	// one conversation's context. No platform permission — who may write is answered by membership.
	mux.Handle("GET /api/presets", a.requireAuth(a.handleListPresets))
	mux.Handle("GET /api/presets/spaces", a.requireAuth(a.handlePresetSpaces))
	mux.Handle("POST /api/presets", a.requireAuth(a.handleCreatePreset))
	mux.Handle("PATCH /api/presets/{presetID}", a.requireAuth(a.handleUpdatePreset))
	mux.Handle("DELETE /api/presets/{presetID}", a.requireAuth(a.handleDeletePreset))
	mux.Handle("GET /api/conversations/{conversationID}/presets",
		a.requireAuth(a.conversationHTTP.ConversationPresets))
	mux.Handle("PUT /api/conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.conversationHTTP.InstallPreset))
	mux.Handle("DELETE /api/conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.conversationHTTP.DropPreset))

	mux.Handle("POST /api/conversations/{conversationID}/shares",
		a.requireAuth(a.conversationHTTP.CreateShare))
	mux.Handle("GET /api/conversations/{conversationID}/shares",
		a.requireAuth(a.conversationHTTP.ListShares))
	mux.Handle("DELETE /api/shares/{token}", a.requireAuth(a.conversationHTTP.RevokeShare))
	// A share is read by whoever holds the link, which is why this one route sits outside the door:
	// the token is the authorization, and it can be revoked.
	mux.HandleFunc("GET /api/shared/{token}", a.conversationHTTP.SharedConversation)
	mux.HandleFunc("GET /api/shared/{token}/objects/{objectID}", a.conversationHTTP.SharedObject)
	mux.Handle("GET /api/conversations/{conversationID}/notes", a.requireAuth(a.notes.ListNotes))
	mux.Handle("POST /api/conversations/{conversationID}/notes", a.requireAuth(a.notes.CreateNote))
	mux.Handle("DELETE /api/conversations/{conversationID}/notes/{noteID}", a.requireAuth(a.notes.DeleteNote))

	// An object that was put away, read back by id. A chart fence in a reply names one, so the
	// drawing costs a read instead of a query — and a reader who may not see the object sees no chart.
	mux.Handle("GET /api/objects", a.requireAuth(a.objects.ListObjects))
	// The way in for bytes a run did not produce: the entity is the object, the query says where it
	// goes. One request, because a row that exists before its bytes do is a state nothing here wants.
	mux.Handle("POST /api/objects", a.requireAuth(a.objects.CreateObject))
	mux.Handle("GET /api/objects/{objectID}", a.requireAuth(a.objects.GetObject))
	// The bytes are a resource of their own, under the content type they were stored with: a reader
	// that wants the picture and a reader that wants the metadata are asking two different questions.
	mux.Handle("GET /api/objects/{objectID}/body", a.requireAuth(a.objects.GetObjectBody))
	mux.Handle("DELETE /api/objects/{objectID}", a.requireAuth(a.objects.DeleteObject))

	// A database this platform can reach but does not own. The connection is opened server-side
	// and never in the browser, which is why testing one is an endpoint of its own.
	mux.Handle("GET /api/datasources", a.requireAuth(a.dataHandler.ListDataSources))
	mux.Handle("POST /api/datasources", a.requireAuth(a.dataHandler.CreateDataSource))
	mux.Handle("GET /api/datasources/dialects", a.requireAuth(a.dataHandler.ListDialects))
	mux.Handle("POST /api/datasources/test", a.requireAuth(a.dataHandler.TestDataSourceDraft))
	mux.Handle("GET /api/datasources/{slug}/schemas", a.requireAuth(a.dataHandler.ListDataSourceSchemas))
	mux.Handle("GET /api/datasources/{slug}/tables", a.requireAuth(a.dataHandler.ListDataSourceTables))
	mux.Handle("GET /api/datasources/{dataSourceID}", a.requireAuth(a.dataHandler.GetDataSource))
	mux.Handle("PATCH /api/datasources/{dataSourceID}", a.requireAuth(a.dataHandler.UpdateDataSource))
	mux.Handle("DELETE /api/datasources/{dataSourceID}", a.requireAuth(a.dataHandler.DeleteDataSource))
	mux.Handle("POST /api/datasources/{dataSourceID}/test", a.requireAuth(a.dataHandler.TestDataSource))
	mux.Handle("POST /api/datasources/{dataSourceID}/query", a.requireAuth(a.dataHandler.DebugSQL))
	mux.Handle("GET /api/datasources/{dataSourceID}/grants", a.requireAuth(a.dataHandler.ListDataSourceGrants))
	mux.Handle("PUT /api/datasources/{dataSourceID}/grants", a.requireAuth(a.dataHandler.SetDataSourceGrants))

	// What a table means, rather than where it is: the semantic layer a question is asked through.
	mux.Handle("GET /api/audit/entities", a.requireAuth(a.dataHandler.AuditEntities))
	mux.Handle("GET /api/audit/queries", a.requireAuth(a.dataHandler.AuditQueries))
	// What people do in the product. Written by the browser, read by the operator; the two are
	// separate permissions even though they are the same table.
	mux.Handle("POST /api/analytics/session", a.requireAuth(a.dataHandler.StartSession))
	mux.Handle("POST /api/events", a.requireAuth(a.dataHandler.RecordEvents))
	mux.Handle("GET /api/analytics/insights", a.requireAuth(a.dataHandler.Insights))
	// The drill-down: an entity's visits, and one visit's sequence. Ids belong here, not on a
	// dashboard.
	mux.Handle("GET /api/analytics/people", a.requireAuth(a.dataHandler.People))
	// A person's numbers are one grant; their sessions are another.
	mux.Handle("GET /api/analytics/person/{actorID}", a.requireAuth(a.dataHandler.PersonDetail))
	mux.Handle("GET /api/analytics/sessions", a.requireAuth(a.dataHandler.Sessions))
	mux.Handle("GET /api/analytics/sessions/{sessionID}", a.requireAuth(a.dataHandler.SessionSequence))
	mux.Handle("GET /api/audit/verify", a.requireAuth(a.dataHandler.VerifyAudit))
	mux.Handle("GET /api/datasets", a.requireAuth(a.dataHandler.ListDatasets))
	// The zone names a column may declare, read from the same database the statements resolve
	// against. A form offers them; nothing is stored here.
	mux.Handle("GET /api/timezones", a.requireAuth(a.dataHandler.ListTimeZones))
	mux.Handle("POST /api/datasets", a.requireAuth(a.dataHandler.CreateDataset))
	mux.Handle("POST /api/datasets/suggest", a.requireAuth(a.dataHandler.SuggestDataset))
	mux.Handle("POST /api/datasets/preview", a.requireAuth(a.dataHandler.PreviewDataset))
	// One door, one shape: a statement over the datasets it names. Whoever wants an answer writes the
	// statement; this side resolves, checks and runs it.
	mux.Handle("POST /api/datasets/ask", a.requireAuth(a.dataHandler.AskDataset))
	// A drawing reads this: a panel names a dataset by slug, and the names over its columns come
	// from here rather than from the answer, which only carries the keys.
	mux.Handle("GET /api/datasets/{slug}/shape", a.requireAuth(a.dataHandler.DatasetShape))
	mux.Handle("GET /api/datasets/{slug}/reference", a.requireAuth(a.dataHandler.DatasetReference))
	mux.Handle("GET /api/datasets/{datasetID}", a.requireAuth(a.dataHandler.GetDataset))
	mux.Handle("PATCH /api/datasets/{datasetID}", a.requireAuth(a.dataHandler.UpdateDataset))
	mux.Handle("DELETE /api/datasets/{datasetID}", a.requireAuth(a.dataHandler.DeleteDataset))
	mux.Handle("GET /api/datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.ListDatasetGrants))
	mux.Handle("PUT /api/datasets/{datasetID}/grants", a.requireAuth(a.dataHandler.SetDatasetGrants))
	// A join is decided for the pair, so the relation is stored once and read from either side.
	mux.Handle("GET /api/datasets/{datasetID}/relations", a.requireAuth(a.dataHandler.ListDatasetRelations))
	mux.Handle("PUT /api/datasets/{datasetID}/relations", a.requireAuth(a.dataHandler.SetDatasetRelation))
	mux.Handle("DELETE /api/datasets/{datasetID}/relations", a.requireAuth(a.dataHandler.RemoveDatasetRelation))

	// A dashboard is a page of answers: no platform permission, because who may write one is answered by
	// membership, and each panel still asks its own dataset for permission when it is drawn.
	mux.Handle("GET /api/dashboards", a.requireAuth(a.dashboards.ListDashboards))
	// Folders are their own thing: a tree of places, with dashboards at the leaves.
	mux.Handle("GET /api/dashboard-folders", a.requireAuth(a.dashboards.ListFolders))
	mux.Handle("POST /api/dashboard-folders", a.requireAuth(a.dashboards.CreateFolder))
	mux.Handle("PATCH /api/dashboard-folders/{id}", a.requireAuth(a.dashboards.RenameFolder))
	mux.Handle("DELETE /api/dashboard-folders/{id}", a.requireAuth(a.dashboards.DeleteFolder))
	mux.Handle("POST /api/dashboards/{id}/move", a.requireAuth(a.dashboards.MoveDashboard))
	mux.Handle("POST /api/dashboards", a.requireAuth(a.dashboards.CreateDashboard))
	// A panel is a question this side writes and the dataset side runs: one door for the panel as it
	// is being edited, before it is saved to any dashboard.
	mux.Handle("POST /api/panels/ask", a.requireAuth(a.dashboards.AskPanel))
	mux.Handle("GET /api/dashboards/{id}", a.requireAuth(a.dashboards.GetDashboard))
	mux.Handle("PUT /api/dashboards/{id}", a.requireAuth(a.dashboards.UpdateDashboard))
	mux.Handle("DELETE /api/dashboards/{id}", a.requireAuth(a.dashboards.DeleteDashboard))

	// A saved way of working. An agent belongs to whoever wrote it, and a thread started from one
	// copies its configuration rather than pointing at it — `docs/agent.md`.
	mux.Handle("GET /api/tools", a.requireAuth(a.agents.ListTools))
	mux.Handle("GET /api/agents", a.requireAuth(a.agents.ListAgents))
	mux.Handle("POST /api/agents", a.requireAuth(a.agents.CreateAgent))
	mux.Handle("GET /api/agents/share-targets", a.requireAuth(a.agents.AgentShareTargets))
	mux.Handle("GET /api/agents/{agentID}", a.requireAuth(a.agents.GetAgent))
	mux.Handle("PATCH /api/agents/{agentID}", a.requireAuth(a.agents.UpdateAgent))
	mux.Handle("DELETE /api/agents/{agentID}", a.requireAuth(a.agents.DeleteAgent))
	mux.Handle("GET /api/agents/{agentID}/grants", a.requireAuth(a.agents.ListAgentGrants))
	mux.Handle("PUT /api/agents/{agentID}/grants", a.requireAuth(a.agents.SetAgentGrants))

	// Which documents run as written is a setting about a document, a writer or a place — never a
	// property of the document being read.
	mux.Handle("GET /api/document-trust", a.requireAuth(a.documents.Trusts))
	mux.Handle("PUT /api/document-trust", a.requireAuth(a.documents.SetTrust))

	mux.Handle("GET /api/documents", a.requireAuth(a.documents.List))
	mux.Handle("POST /api/documents", a.requireAuth(a.documents.Create))
	mux.Handle("GET /api/documents/{id}", a.requireAuth(a.documents.Get))
	// The text, on its own resource: a page is kilobytes of words beside a few hundred bytes of
	// metadata, and only the words are worth a conditional request.
	mux.Handle("GET /api/documents/{id}/body", a.requireAuth(a.documents.GetBody))
	mux.Handle("GET /api/documents/{id}/draft/body", a.requireAuth(a.documents.GetDraftBody))
	mux.Handle("PATCH /api/documents/{id}", a.requireAuth(a.documents.Update))
	mux.Handle("PUT /api/documents/{id}/draft", a.requireAuth(a.documents.SaveDraft))
	mux.Handle("DELETE /api/documents/{id}/draft", a.requireAuth(a.documents.DiscardDraft))
	mux.Handle("POST /api/documents/{id}/move", a.requireAuth(a.documents.Move))
	mux.Handle("DELETE /api/documents/{id}", a.requireAuth(a.documents.Delete))

	mux.Handle("POST /api/agents/{agentID}/conversations",
		a.requireAuth(a.agents.StartAgentConversation))

	mux.Handle("GET /api/conversations", a.requireAuth(a.conversationHTTP.ListConversations))
	mux.Handle("POST /api/conversations", a.requireAuth(a.conversationHTTP.CreateConversation))
	mux.Handle("GET /api/conversations/{conversationID}", a.requireAuth(a.conversationHTTP.GetConversation))
	mux.Handle("PATCH /api/conversations/{conversationID}", a.requireAuth(a.conversationHTTP.UpdateConversation))
	mux.Handle("DELETE /api/conversations/{conversationID}", a.requireAuth(a.conversationHTTP.DeleteConversation))
	mux.Handle("GET /api/conversations/{conversationID}/channels", a.requireAuth(a.conversationHTTP.ConversationChannels))
	mux.Handle("POST /api/conversations/{conversationID}/channels", a.requireAuth(a.conversationHTTP.BindChannel))
	mux.Handle("PATCH /api/conversations/{conversationID}/channels/{channelID}", a.requireAuth(a.conversationHTTP.UpdateChannel))
	mux.Handle("DELETE /api/conversations/{conversationID}/channels/{channelID}", a.requireAuth(a.conversationHTTP.DeleteChannel))
	mux.Handle("POST /api/conversations/{conversationID}/turns", a.requireAuth(a.conversationHTTP.SubmitTurn))
	mux.Handle("GET /api/conversations/{conversationID}/snapshot", a.requireAuth(a.conversationHTTP.ConversationSnapshot))
	mux.Handle("GET /api/conversations/{conversationID}/events", a.requireAuth(a.conversationHTTP.ConversationEvents))
	mux.Handle("POST /api/turns/{turnID}/cancel", a.requireAuth(a.conversationHTTP.CancelTurn))
	mux.Handle("POST /api/interactions/{interactionID}/respond", a.requireAuth(a.conversationHTTP.RespondInteraction))
	mux.Handle("PUT /api/messages/{messageID}/feedback", a.requireAuth(a.conversationHTTP.RateMessage))

	mux.Handle("GET /api/groups", a.requireAuth(a.handleListGroups))
	mux.Handle("POST /api/groups", a.requireAuth(a.handleCreateGroup))
	mux.Handle("GET /api/groups/{groupID}", a.requireAuth(a.handleGetGroup))
	mux.Handle("PATCH /api/groups/{groupID}", a.requireAuth(a.handleUpdateGroup))
	mux.Handle("DELETE /api/groups/{groupID}", a.requireAuth(a.handleDeleteGroup))
	mux.Handle("GET /api/groups/{groupID}/members", a.requireAuth(a.handleListGroupMembers))
	mux.Handle("POST /api/groups/{groupID}/members", a.requireAuth(a.handleAddGroupMember))
	mux.Handle("PATCH /api/groups/{groupID}/members/{userID}", a.requireAuth(a.handleSetGroupMemberRole))
	mux.Handle("DELETE /api/groups/{groupID}/members/{userID}", a.requireAuth(a.handleRemoveGroupMember))
}

// handleNoRoute answers every unmatched path. A request that uses the wrong
// method on a known path lands here too: the mux gives the catch-all precedence
// over its own 405, which keeps one error envelope for every miss.
func (a *API) handleNoRoute(w http.ResponseWriter, r *http.Request) {
	httpx.Fail(w, r, httpx.NewError(http.StatusNotFound, "not_found", "No route matches this request."))
}
