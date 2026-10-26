package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/facetivo/facetivo/server/internal/auth"
	"github.com/facetivo/facetivo/server/internal/config"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/service"
)

type API struct {
	cfg           config.Config
	users         *service.UserService
	groups        *service.GroupService
	roles         *service.RoleService
	providers     *service.ProviderService
	datasources   *service.DataSourceService
	datasets      *service.DatasetService
	agents        *service.AgentService
	documents     *service.DocumentService
	conversations *service.ConversationService
	presets       *service.PresetService
	titles        *service.TitleService
	tasks         *service.ScheduledTaskService
	connectors    *service.IMConnectorService
	memories      *service.MemoryService
	notes         *service.NoteService
	signIn        *service.SignIn
	session       *auth.Session
	startedAt     time.Time
}

func New(cfg config.Config, users *service.UserService, groups *service.GroupService,
	roles *service.RoleService, providers *service.ProviderService,
	datasources *service.DataSourceService, datasets *service.DatasetService,
	agents *service.AgentService, documents *service.DocumentService,
	conversations *service.ConversationService, presets *service.PresetService,
	titles *service.TitleService,
	memories *service.MemoryService, notes *service.NoteService,
	signIn *service.SignIn, session *auth.Session) *API {
	return &API{
		cfg: cfg, users: users, groups: groups, roles: roles, providers: providers,
		datasources: datasources, datasets: datasets, agents: agents,
		documents:     documents,
		conversations: conversations, presets: presets, titles: titles,
		memories: memories, notes: notes,
		signIn: signIn, session: session, startedAt: time.Now(),
	}
}

// WithAutomations keeps existing API constructors usable by tests without background workers.
func (a *API) WithAutomations(tasks *service.ScheduledTaskService, connectors *service.IMConnectorService) *API {
	a.tasks, a.connectors = tasks, connectors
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
		a.mountAutomations(mux)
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
func (a *API) mountAutomations(mux *http.ServeMux) {
	if a.tasks != nil {
		mux.Handle("GET /api/scheduled-tasks", a.requireAuth(a.listScheduledTasks))
		mux.Handle("POST /api/scheduled-tasks", a.requireAuth(a.createScheduledTask))
		mux.Handle("PUT /api/scheduled-tasks/{taskID}", a.requireAuth(a.updateScheduledTask))
		mux.Handle("DELETE /api/scheduled-tasks/{taskID}", a.requireAuth(a.deleteScheduledTask))
		mux.Handle("GET /api/scheduled-tasks/{taskID}/runs", a.requireAuth(a.listScheduledTaskRuns))
		mux.Handle("POST /api/scheduled-tasks/{taskID}/run", a.requireAuth(a.runScheduledTask))
	}
	if a.connectors != nil {
		mux.Handle("GET /api/im-connectors", a.requireAuth(a.listIMConnectors))
		mux.Handle("GET /api/im-connectors/{connectorID}/destinations", a.requireAuth(a.listIMDestinations))
		mux.Handle("POST /api/im-connectors", a.requireAuth(a.createIMConnector))
		mux.Handle("PUT /api/im-connectors/{connectorID}", a.requireAuth(a.updateIMConnector))
		mux.Handle("DELETE /api/im-connectors/{connectorID}", a.requireAuth(a.deleteIMConnector))
	}
}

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

	mux.Handle("GET /api/settings/title-model", a.requireAuth(a.handleGetTitleModel))
	mux.Handle("PUT /api/settings/title-model", a.requireAuth(a.handleSetTitleModel))

	mux.Handle("GET /api/providers", a.requireAuth(a.handleListProviders))
	mux.Handle("POST /api/providers", a.requireAuth(a.handleCreateProvider))
	mux.Handle("GET /api/providers/{providerID}", a.requireAuth(a.handleGetProvider))
	mux.Handle("PATCH /api/providers/{providerID}", a.requireAuth(a.handleUpdateProvider))
	mux.Handle("DELETE /api/providers/{providerID}", a.requireAuth(a.handleDeleteProvider))
	mux.Handle("POST /api/providers/{providerID}/models", a.requireAuth(a.handleDiscoverProviderModels))
	mux.Handle("POST /api/providers/{providerID}/test", a.requireAuth(a.handleTestProvider))
	mux.Handle("POST /api/providers/discover", a.requireAuth(a.handleDiscoverDraft))

	// One person's notes, not a shared workspace: the owner is the caller, never a parameter.
	mux.Handle("GET /api/memories", a.requireAuth(a.handleListMemories))
	mux.Handle("POST /api/memories", a.requireAuth(a.handleCreateMemory))
	mux.Handle("PATCH /api/memories/{memoryID}", a.requireAuth(a.handleUpdateMemory))
	mux.Handle("DELETE /api/memories/{memoryID}", a.requireAuth(a.handleDeleteMemory))

	// Presets are a workbench idea: written in somebody's own space or their group's, installed into
	// one conversation's context. No platform permission — who may write is answered by membership.
	mux.Handle("GET /api/presets", a.requireAuth(a.handleListPresets))
	mux.Handle("GET /api/presets/spaces", a.requireAuth(a.handlePresetSpaces))
	mux.Handle("POST /api/presets", a.requireAuth(a.handleCreatePreset))
	mux.Handle("PATCH /api/presets/{presetID}", a.requireAuth(a.handleUpdatePreset))
	mux.Handle("DELETE /api/presets/{presetID}", a.requireAuth(a.handleDeletePreset))
	mux.Handle("GET /api/conversations/{conversationID}/presets",
		a.requireAuth(a.handleConversationPresets))
	mux.Handle("PUT /api/conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.handleInstallPreset))
	mux.Handle("DELETE /api/conversations/{conversationID}/presets/{key}",
		a.requireAuth(a.handleDropPreset))

	mux.Handle("GET /api/conversations/{conversationID}/notes", a.requireAuth(a.handleListNotes))
	mux.Handle("POST /api/conversations/{conversationID}/notes", a.requireAuth(a.handleCreateNote))
	mux.Handle("DELETE /api/conversations/{conversationID}/notes/{noteID}", a.requireAuth(a.handleDeleteNote))

	// A database this platform can reach but does not own. The connection is opened server-side
	// and never in the browser, which is why testing one is an endpoint of its own.
	mux.Handle("GET /api/datasources", a.requireAuth(a.handleListDataSources))
	mux.Handle("POST /api/datasources", a.requireAuth(a.handleCreateDataSource))
	mux.Handle("GET /api/datasources/dialects", a.requireAuth(a.handleListDialects))
	mux.Handle("POST /api/datasources/test", a.requireAuth(a.handleTestDataSourceDraft))
	mux.Handle("GET /api/datasources/{slug}/tables", a.requireAuth(a.handleListDataSourceTables))
	mux.Handle("GET /api/datasources/{dataSourceID}", a.requireAuth(a.handleGetDataSource))
	mux.Handle("PATCH /api/datasources/{dataSourceID}", a.requireAuth(a.handleUpdateDataSource))
	mux.Handle("DELETE /api/datasources/{dataSourceID}", a.requireAuth(a.handleDeleteDataSource))
	mux.Handle("POST /api/datasources/{dataSourceID}/test", a.requireAuth(a.handleTestDataSource))
	mux.Handle("GET /api/datasources/{dataSourceID}/grants", a.requireAuth(a.handleListDataSourceGrants))
	mux.Handle("PUT /api/datasources/{dataSourceID}/grants", a.requireAuth(a.handleSetDataSourceGrants))

	// What a table means, rather than where it is: the semantic layer a question is asked through.
	mux.Handle("GET /api/datasets", a.requireAuth(a.handleListDatasets))
	mux.Handle("POST /api/datasets", a.requireAuth(a.handleCreateDataset))
	mux.Handle("POST /api/datasets/suggest", a.requireAuth(a.handleSuggestDataset))
	mux.Handle("POST /api/datasets/preview", a.requireAuth(a.handlePreviewDataset))
	mux.Handle("POST /api/datasets/ask", a.requireAuth(a.handleAskDataset))
	// A drawing reads this: a panel names a dataset by slug, and the names over its columns come
	// from here rather than from the answer, which only carries the keys.
	mux.Handle("GET /api/datasets/{slug}/shape", a.requireAuth(a.handleDatasetShape))
	mux.Handle("GET /api/datasets/{datasetID}", a.requireAuth(a.handleGetDataset))
	mux.Handle("PATCH /api/datasets/{datasetID}", a.requireAuth(a.handleUpdateDataset))
	mux.Handle("DELETE /api/datasets/{datasetID}", a.requireAuth(a.handleDeleteDataset))
	mux.Handle("GET /api/datasets/{datasetID}/grants", a.requireAuth(a.handleListDatasetGrants))
	mux.Handle("PUT /api/datasets/{datasetID}/grants", a.requireAuth(a.handleSetDatasetGrants))

	// A saved way of working. An agent belongs to whoever wrote it, and a thread started from one
	// copies its configuration rather than pointing at it — `docs/agent.md`.
	mux.Handle("GET /api/tools", a.requireAuth(a.handleListTools))
	mux.Handle("GET /api/agents", a.requireAuth(a.handleListAgents))
	mux.Handle("POST /api/agents", a.requireAuth(a.handleCreateAgent))
	mux.Handle("GET /api/agents/share-targets", a.requireAuth(a.handleAgentShareTargets))
	mux.Handle("GET /api/agents/{agentID}", a.requireAuth(a.handleGetAgent))
	mux.Handle("PATCH /api/agents/{agentID}", a.requireAuth(a.handleUpdateAgent))
	mux.Handle("DELETE /api/agents/{agentID}", a.requireAuth(a.handleDeleteAgent))
	mux.Handle("GET /api/agents/{agentID}/grants", a.requireAuth(a.handleListAgentGrants))
	mux.Handle("PUT /api/agents/{agentID}/grants", a.requireAuth(a.handleSetAgentGrants))

	mux.Handle("GET /api/documents", a.requireAuth(a.handleListDocuments))
	mux.Handle("POST /api/documents", a.requireAuth(a.handleCreateDocument))
	mux.Handle("GET /api/documents/{slug}", a.requireAuth(a.handleGetDocument))
	// The text, on its own resource: a page is kilobytes of words beside a few hundred bytes of
	// metadata, and only the words are worth a conditional request.
	mux.Handle("GET /api/documents/{slug}/body", a.requireAuth(a.handleGetDocumentBody))
	mux.Handle("GET /api/documents/{slug}/draft/body", a.requireAuth(a.handleGetDraftBody))
	mux.Handle("PATCH /api/documents/{slug}", a.requireAuth(a.handleUpdateDocument))
	mux.Handle("PUT /api/documents/{slug}/draft", a.requireAuth(a.handleSaveDraft))
	mux.Handle("DELETE /api/documents/{slug}/draft", a.requireAuth(a.handleDiscardDraft))
	mux.Handle("POST /api/documents/{slug}/move", a.requireAuth(a.handleMoveDocument))
	mux.Handle("DELETE /api/documents/{slug}", a.requireAuth(a.handleDeleteDocument))

	mux.Handle("POST /api/agents/{agentID}/conversations",
		a.requireAuth(a.handleStartAgentConversation))

	mux.Handle("GET /api/conversations", a.requireAuth(a.handleListConversations))
	mux.Handle("POST /api/conversations", a.requireAuth(a.handleCreateConversation))
	mux.Handle("GET /api/conversations/{conversationID}", a.requireAuth(a.handleGetConversation))
	mux.Handle("PATCH /api/conversations/{conversationID}", a.requireAuth(a.handleUpdateConversation))
	mux.Handle("DELETE /api/conversations/{conversationID}", a.requireAuth(a.handleDeleteConversation))
	mux.Handle("GET /api/conversations/{conversationID}/messages", a.requireAuth(a.handleListMessages))
	mux.Handle("POST /api/conversations/{conversationID}/messages", a.requireAuth(a.handleSendMessage))
	mux.Handle("POST /api/conversations/{conversationID}/skip", a.requireAuth(a.handleSkipQuestion))
	mux.Handle("POST /api/conversations/{conversationID}/cancel",
		a.requireAuth(a.handleCancelConversation))
	mux.Handle("PUT /api/messages/{messageID}/feedback", a.requireAuth(a.handleRateMessage))

	mux.Handle("GET /api/groups", a.requireAuth(a.handleListGroups))
	mux.Handle("POST /api/groups", a.requireAuth(a.handleCreateGroup))
	mux.Handle("GET /api/groups/{groupID}", a.requireAuth(a.handleGetGroup))
	mux.Handle("PATCH /api/groups/{groupID}", a.requireAuth(a.handleUpdateGroup))
	mux.Handle("DELETE /api/groups/{groupID}", a.requireAuth(a.handleDeleteGroup))
	mux.Handle("GET /api/groups/{groupID}/members", a.requireAuth(a.handleListGroupMembers))
	mux.Handle("POST /api/groups/{groupID}/members", a.requireAuth(a.handleAddGroupMember))
	mux.Handle("DELETE /api/groups/{groupID}/members/{userID}", a.requireAuth(a.handleRemoveGroupMember))
}

// handleNoRoute answers every unmatched path. A request that uses the wrong
// method on a known path lands here too: the mux gives the catch-all precedence
// over its own 405, which keeps one error envelope for every miss.
func (a *API) handleNoRoute(w http.ResponseWriter, r *http.Request) {
	httpx.Fail(w, r, httpx.NewError(http.StatusNotFound, "not_found", "No route matches this request."))
}
