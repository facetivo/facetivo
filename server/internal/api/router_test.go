package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/agents"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/business/dashboards"
	"github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/documents"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/business/memories"
	"github.com/facetivo/facetivo/server/internal/business/notes"
	"github.com/facetivo/facetivo/server/internal/business/objects"
	"github.com/facetivo/facetivo/server/internal/business/presets"
	"github.com/facetivo/facetivo/server/internal/business/providers"
	"github.com/facetivo/facetivo/server/internal/business/titles"
	"github.com/facetivo/facetivo/server/internal/platform/config"
)

// These requests have no credentials and must stop at authentication without calling database-backed business methods.
func newRouteTestAPI(roles []string, mode string) *API {
	return &API{
		cfg: config.Config{
			Roles: roles, AuthMode: mode, SessionName: "facetivo_session",
		},
		users:            &accounts.UserService{},
		groups:           &groups.Service{},
		roles:            &accounts.RoleService{},
		providers:        &providers.Handler{},
		dataHandler:      &data.Handler{},
		dashboards:       &dashboards.Handler{},
		agents:           &agents.Handler{},
		documents:        &documents.Handler{},
		conversations:    &conversations.Service{},
		conversationHTTP: conversations.NewHandler(&conversations.Service{}),
		connectors:       &connectors.ConnectorService{},
		presets:          &presets.Service{},
		titles:           &titles.Handler{},
		memories:         &memories.Handler{},
		notes:            &notes.Handler{},
		objects:          &objects.Handler{},
	}
}

func TestRouterRoleIsolation(t *testing.T) {
	shared := []struct{ method, path string }{
		{"GET", "/api/users?q=invite"},
		{"GET", "/api/providers"},
		{"GET", "/api/tools"},
		{"GET", "/api/agents"},
		{"POST", "/api/agents"},
		{"GET", "/api/agents/share-targets"},
		{"GET", "/api/agents/123"},
		{"PATCH", "/api/agents/123"},
		{"DELETE", "/api/agents/123"},
		{"GET", "/api/agents/123/grants"},
		{"PUT", "/api/agents/123/grants"},
		{"POST", "/api/agents/123/conversations"},
		{"GET", "/api/groups?mine=1"},
		{"POST", "/api/groups"},
		{"GET", "/api/groups/123"},
		{"GET", "/api/groups/123/access"},
		{"PATCH", "/api/groups/123"},
		{"DELETE", "/api/groups/123"},
		{"GET", "/api/groups/123/members"},
		{"POST", "/api/groups/123/members"},
		{"PATCH", "/api/groups/123/members/456"},
		{"DELETE", "/api/groups/123/members/456"},
		{"GET", "/api/memories"},
		{"POST", "/api/memories"},
		{"PATCH", "/api/memories/123"},
		{"DELETE", "/api/memories/123"},
		{"GET", "/api/presets"},
		{"GET", "/api/presets/spaces"},
		{"GET", "/api/presets/by-key/summary"},
		{"GET", "/api/presets/123"},
		{"POST", "/api/presets"},
		{"PATCH", "/api/presets/123"},
		{"DELETE", "/api/presets/123"},
		{"GET", "/api/conversations/123/presets"},
		{"PUT", "/api/conversations/123/presets/summary"},
		{"DELETE", "/api/conversations/123/presets/summary"},
		{"POST", "/api/conversations/123/shares"},
		{"GET", "/api/conversations/123/shares"},
		{"DELETE", "/api/shares/token"},
		{"GET", "/api/conversations/123/notes"},
		{"POST", "/api/conversations/123/notes"},
		{"DELETE", "/api/conversations/123/notes/456"},
		{"GET", "/api/objects"},
		{"POST", "/api/objects"},
		{"GET", "/api/objects/123"},
		{"GET", "/api/objects/123/body"},
		{"DELETE", "/api/objects/123"},
		{"GET", "/api/document-trust"},
		{"PUT", "/api/document-trust"},
		{"GET", "/api/documents"},
		{"POST", "/api/documents"},
		{"GET", "/api/documents/123"},
		{"GET", "/api/documents/123/body"},
		{"GET", "/api/documents/123/draft/body"},
		{"PATCH", "/api/documents/123"},
		{"PUT", "/api/documents/123/draft"},
		{"DELETE", "/api/documents/123/draft"},
		{"POST", "/api/documents/123/move"},
		{"DELETE", "/api/documents/123"},
		{"GET", "/api/conversations"},
		{"POST", "/api/conversations"},
		{"GET", "/api/conversations/123"},
		{"PATCH", "/api/conversations/123"},
		{"DELETE", "/api/conversations/123"},
		{"POST", "/api/conversations/123/turns"},
		{"GET", "/api/conversations/123/snapshot"},
		{"GET", "/api/conversations/123/events"},
		{"POST", "/api/turns/123/cancel"},
		{"POST", "/api/interactions/123/respond"},
		{"PUT", "/api/messages/123/feedback"},
		{"GET", "/api/datasources"},
		{"GET", "/api/datasets"},
		{"GET", "/api/timezones"},
		{"POST", "/api/datasets/ask"},
		{"GET", "/api/datasets/sales/shape"},
		{"GET", "/api/datasets/sales/reference"},
		{"GET", "/api/datasets/123"},
		{"GET", "/api/datasets/123/relations"},
		{"GET", "/api/dashboards"},
		{"POST", "/api/dashboards"},
		{"GET", "/api/dashboards/123"},
		{"PUT", "/api/dashboards/123"},
		{"DELETE", "/api/dashboards/123"},
		{"POST", "/api/dashboards/123/move"},
		{"GET", "/api/dashboard-folders"},
		{"POST", "/api/dashboard-folders"},
		{"PATCH", "/api/dashboard-folders/123"},
		{"DELETE", "/api/dashboard-folders/123"},
		{"POST", "/api/panels/ask"},
		{"POST", "/api/analytics/session"},
		{"POST", "/api/events"},
		{"GET", "/api/connectors"},
		{"POST", "/api/connectors"},
		{"GET", "/api/connectors/123/destinations"},
		{"PUT", "/api/connectors/123"},
		{"DELETE", "/api/connectors/123"},
	}
	management := []struct{ method, path string }{
		{"GET", "/api/overview"},
		{"POST", "/api/users"},
		{"GET", "/api/users/123"},
		{"PATCH", "/api/users/123"},
		{"DELETE", "/api/users/123"},
		{"GET", "/api/roles"},
		{"POST", "/api/roles"},
		{"PATCH", "/api/roles/member"},
		{"DELETE", "/api/roles/member"},
		{"GET", "/api/roles/member/permissions"},
		{"PUT", "/api/roles/member/permissions"},
		{"GET", "/api/roles/member/members"},
		{"GET", "/api/permissions"},
		{"GET", "/api/settings/title-model"},
		{"PUT", "/api/settings/title-model"},
		{"POST", "/api/providers"},
		{"GET", "/api/providers/123"},
		{"PATCH", "/api/providers/123"},
		{"DELETE", "/api/providers/123"},
		{"POST", "/api/providers/123/models"},
		{"POST", "/api/providers/123/test"},
		{"POST", "/api/providers/discover"},
		{"POST", "/api/datasources"},
		{"GET", "/api/datasources/dialects"},
		{"POST", "/api/datasources/test"},
		{"GET", "/api/datasources/source/schemas"},
		{"GET", "/api/datasources/source/tables"},
		{"GET", "/api/datasources/123"},
		{"PATCH", "/api/datasources/123"},
		{"DELETE", "/api/datasources/123"},
		{"POST", "/api/datasources/123/test"},
		{"POST", "/api/datasources/123/query"},
		{"GET", "/api/datasources/123/grants"},
		{"PUT", "/api/datasources/123/grants"},
		{"POST", "/api/datasets"},
		{"POST", "/api/datasets/suggest"},
		{"POST", "/api/datasets/preview"},
		{"PATCH", "/api/datasets/123"},
		{"DELETE", "/api/datasets/123"},
		{"GET", "/api/datasets/123/grants"},
		{"PUT", "/api/datasets/123/grants"},
		{"PUT", "/api/datasets/123/relations"},
		{"DELETE", "/api/datasets/123/relations"},
		{"GET", "/api/audit/entities"},
		{"GET", "/api/audit/queries"},
		{"GET", "/api/audit/verify"},
		{"GET", "/api/analytics/insights"},
		{"GET", "/api/analytics/people"},
		{"GET", "/api/analytics/person/123"},
		{"GET", "/api/analytics/sessions"},
		{"GET", "/api/analytics/sessions/123"},
	}

	for _, deployment := range []struct {
		name  string
		roles []string
		admin bool
	}{
		{"workbench-only", []string{config.RoleWorkbench}, false},
		{"admin-only", []string{config.RoleAdmin}, true},
		{"combined", []string{config.RoleAdmin, config.RoleWorkbench}, true},
		{"without-roles", nil, false},
	} {
		for _, mode := range []string{config.AuthModeStandalone, config.AuthModeExternal} {
			t.Run(deployment.name+"/"+mode, func(t *testing.T) {
				// Combined roles also construct the real Router here, so duplicate registrations fail the test directly.
				handler := newRouteTestAPI(deployment.roles, mode).Router()
				for _, surface := range []struct {
					name    string
					routes  []struct{ method, path string }
					present bool
				}{
					{"shared", shared, len(deployment.roles) > 0},
					{"management", management, deployment.admin},
					{"removed-catalog", []struct{ method, path string }{{"GET", "/api/document-catalog"}}, false},
					{"reset-password", []struct{ method, path string }{{"POST", "/api/users/123/password"}}, deployment.admin && mode == config.AuthModeStandalone},
				} {
					t.Run(surface.name, func(t *testing.T) {
						want := http.StatusNotFound
						if surface.present {
							want = http.StatusUnauthorized
						}
						for _, route := range surface.routes {
							recorder := httptest.NewRecorder()
							handler.ServeHTTP(recorder, httptest.NewRequest(route.method, route.path, nil))
							if recorder.Code != want {
								t.Errorf("%s %s: status %d, want %d; response %s", route.method, route.path, recorder.Code, want, recorder.Body.String())
							}
						}
					})
				}
			})
		}
	}
}

func TestWorkbenchPublicShareRoutes(t *testing.T) {
	api := newRouteTestAPI([]string{config.RoleWorkbench}, config.AuthModeExternal)
	mux := http.NewServeMux()
	api.mountWorkbench(mux)
	mux.HandleFunc("/", api.handleNoRoute)

	// Public reads look up share tokens; verify routes through real mux matching without invoking database-backed business methods.
	for _, route := range []struct{ path, pattern string }{
		{"/api/shared/token", "GET /api/shared/{token}"},
		{"/api/shared/token/objects/123", "GET /api/shared/{token}/objects/{objectID}"},
	} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, route.path, nil))
		if pattern != route.pattern {
			t.Errorf("GET %s: matched %q, want %q", route.path, pattern, route.pattern)
		}
		_, pattern = mux.Handler(httptest.NewRequest(http.MethodPost, route.path, nil))
		if pattern != "/" {
			t.Errorf("POST %s: non-read methods should not match share routes, got %q", route.path, pattern)
		}
	}
}
