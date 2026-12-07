package api

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/sqlruns"

	"github.com/facetivo/facetivo/server/internal/business/conversations/transport"

	"github.com/facetivo/facetivo/server/internal/business/analytics"
	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/briefs"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/externals"
	"github.com/facetivo/facetivo/server/internal/business/integrations"
	"github.com/facetivo/facetivo/server/internal/business/mcptools"
	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/business/promquery"

	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/business/dashboards"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/memories"
	"github.com/facetivo/facetivo/server/internal/business/notes"

	"github.com/facetivo/facetivo/server/internal/business/documents"

	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/handbook"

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
	sources          *sources.Handler
	prometheus       *promquery.Handler
	sqlRuns          *sqlruns.Handler
	audit            *audit.Handler
	analytics        *analytics.Handler
	dashboards       *dashboards.Handler
	agents           *agents.Handler
	documents        *documents.Handler
	conversations    *conversations.Service
	conversationHTTP *transport.Handler
	connectors       *connectors.ConnectorService
	integrations     *integrations.Handler
	externalTools    *externals.Handler
	mcpTools         *mcptools.Handler
	contentLanguage  *contentlanguage.Service
	briefs           *briefs.Handler
	handbook         *handbook.Handler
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
	dataHandler *data.Handler, sourceHTTP *sources.Handler, dashboards *dashboards.Handler, sqlRuns *sqlruns.Handler,
	auditHTTP *audit.Handler, analyticsHTTP *analytics.Handler,
	agents *agents.Handler, documents *documents.Handler,
	threads *conversations.Service, presets *presets.Service,
	titles *titles.Handler,
	memories *memories.Handler, notes *notes.Handler, objects *objects.Handler,
	signIn *accounts.SignIn, session *auth.Session) *API {
	return &API{
		cfg: cfg, users: users, groups: groups, roles: roles, providers: providers,
		dataHandler: dataHandler, sources: sourceHTTP, sqlRuns: sqlRuns, audit: auditHTTP, analytics: analyticsHTTP, agents: agents,
		documents:     documents,
		conversations: threads, conversationHTTP: transport.NewHandler(threads),
		presets: presets, titles: titles, dashboards: dashboards,
		memories: memories, notes: notes, objects: objects,
		signIn: signIn, session: session, startedAt: time.Now(),
	}
}

func (a *API) WithPrometheus(service *promquery.Service) *API {
	a.prometheus = promquery.NewHandler(service)
	return a
}

func (a *API) WithConnectors(connectors *connectors.ConnectorService) *API {
	a.connectors = connectors
	return a
}

func (a *API) WithIntegrations(service *integrations.Service) *API {
	a.integrations = integrations.NewHandler(service, actorFrom)
	return a
}

func (a *API) WithExternalTools(service *externals.Service) *API {
	a.externalTools = externals.NewHandler(service, a.conversations)
	return a
}

func (a *API) WithMCPTools(handler *mcptools.Handler) *API {
	a.mcpTools = handler
	return a
}

func (a *API) WithContentLanguage(service *contentlanguage.Service) *API {
	a.contentLanguage = service
	return a
}

func (a *API) WithBriefs(handler *briefs.Handler) *API {
	a.briefs = handler
	return a
}

func (a *API) WithHandbook(handler *handbook.Handler) *API {
	a.handbook = handler
	return a
}

func (a *API) Router() http.Handler {
	var h http.Handler = a.mux()
	h = httpx.SecurityHeaders(h)
	h = httpx.Recoverer(h)
	h = httpx.RequestLogger(slog.Default())(h)
	return httpx.RequestID(h)
}

const (
	apiPath       = "/api"
	adminPath     = apiPath + "/admin"
	workbenchPath = apiPath + "/workbench"
)

func (a *API) mux() *http.ServeMux {
	mux := http.NewServeMux()
	admin := surfaceRoutes{mux: mux, base: adminPath, legacy: true}
	workbench := surfaceRoutes{mux: mux, base: workbenchPath, legacy: true}
	a.mountAdmin(admin)
	a.mountWorkbench(workbench)

	// Shared handlers have one legacy registration and a path in each API.
	a.mountShared(admin)
	workbench.legacy = false
	a.mountShared(workbench)
	if a.integrations != nil {
		mux.HandleFunc("POST "+apiPath+"/inbound/webhooks/{endpointID}", a.integrations.ReceiveWebhook)
	}

	mux.HandleFunc("/", a.handleNoRoute)
	return mux
}

type surfaceRoutes struct {
	mux    *http.ServeMux
	base   string
	legacy bool
}

// Register aliases directly so methods, escaped path parameters and streaming use the same handler.
func (routes surfaceRoutes) handle(pattern string, handler http.Handler) {
	method, path, _ := strings.Cut(pattern, " ")
	routes.mux.Handle(method+" "+routes.base+path, handler)
	if routes.legacy {
		routes.mux.Handle(method+" "+apiPath+path, handler)
	}
}

func (routes surfaceRoutes) scoped(pattern string, handler http.Handler) {
	routes.legacy = false
	routes.handle(pattern, handler)
}

func (routes surfaceRoutes) handleFunc(pattern string, handler http.HandlerFunc) {
	routes.handle(pattern, handler)
}

func (a *API) mountShared(routes surfaceRoutes) {
	routes.handleFunc("GET /health", a.handleHealth)

	// Which door this deployment has decides which routes exist. A standalone
	// process serves the form and signs its own session; an external one has no
	// password to check, so the login, logout and password routes are absent
	// rather than merely guarded.
	routes.handleFunc("GET /auth/config", a.handleAuthConfig)
	routes.handle("GET /auth/me", a.requireAuth(a.handleMe))
	routes.handle("PATCH /auth/me", a.requireAuth(a.handleUpdateProfile))
	routes.handle("GET /settings/content-language", a.requireAuth(a.getContentLanguage))
	if a.cfg.IsStandalone() {
		routes.handleFunc("POST /auth/login", a.handleLogin)
		routes.handleFunc("POST /auth/logout", a.handleLogout)
		routes.handle("PATCH /auth/me/password", a.requireAuth(a.handleChangePassword))
	}

	// Member invitations and model selection need catalog reads, not platform management writes.
	routes.handle("GET /users", a.requireAuth(a.handleListUsers))
	routes.handle("GET /providers", a.requireAuth(a.providers.ListProviders))

	// The data catalog depends on this list, which returns a public projection without passwords.
	routes.handle("GET /datasources", a.requireAuth(a.sources.ListDataSources))

	// The zone names a column may declare, read from the same database the statements resolve
	// against. A form offers them; nothing is stored here.
	routes.handle("GET /timezones", a.requireAuth(a.dataHandler.ListTimeZones))

	routes.handle("GET /groups", a.requireAuth(a.handleListGroups))
	routes.handle("POST /groups", a.requireAuth(a.handleCreateGroup))
	routes.handle("GET /groups/{groupID}", a.requireAuth(a.handleGetGroup))
	routes.handle("GET /groups/{groupID}/access", a.requireAuth(a.handleGroupAccess))
	routes.handle("PATCH /groups/{groupID}", a.requireAuth(a.handleUpdateGroup))
	routes.handle("DELETE /groups/{groupID}", a.requireAuth(a.handleDeleteGroup))
	routes.handle("GET /groups/{groupID}/members", a.requireAuth(a.handleListGroupMembers))
	routes.handle("POST /groups/{groupID}/members", a.requireAuth(a.handleAddGroupMember))
	routes.handle("PATCH /groups/{groupID}/members/{userID}", a.requireAuth(a.handleSetGroupMemberRole))
	routes.handle("DELETE /groups/{groupID}/members/{userID}", a.requireAuth(a.handleRemoveGroupMember))
}

// handleNoRoute answers every unmatched path. A request that uses the wrong
// method on a known path lands here too: the mux gives the catch-all precedence
// over its own 405, which keeps one error envelope for every miss.
func (a *API) handleNoRoute(w http.ResponseWriter, r *http.Request) {
	httpx.Fail(w, r, httpx.NewError(http.StatusNotFound, "not_found", "No route matches this request."))
}
