package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/business/data/sqlruns"

	"github.com/facetivo/facetivo/server/internal/business/conversations/transport"

	"github.com/facetivo/facetivo/server/internal/business/analytics"
	"github.com/facetivo/facetivo/server/internal/business/audit"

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
func newRouteTestAPI(mode string) *API {
	return &API{
		cfg: config.Config{
			AuthMode: mode, SessionName: "facetivo_session",
		},
		users:            &accounts.UserService{},
		groups:           &groups.Service{},
		roles:            &accounts.RoleService{},
		providers:        &providers.Handler{},
		dataHandler:      &data.Handler{},
		sources:          &sources.Handler{},
		sqlRuns:          &sqlruns.Handler{},
		audit:            &audit.Handler{},
		analytics:        &analytics.Handler{},
		dashboards:       &dashboards.Handler{},
		agents:           &agents.Handler{},
		documents:        &documents.Handler{},
		conversations:    &conversations.Service{},
		conversationHTTP: transport.NewHandler(&conversations.Service{}),
		connectors:       &connectors.ConnectorService{},
		presets:          &presets.Service{},
		titles:           &titles.Handler{},
		memories:         &memories.Handler{},
		notes:            &notes.Handler{},
		objects:          &objects.Handler{},
	}
}

func TestRouterSurfaces(t *testing.T) {
	type route struct{ method, path string }
	shared := []route{
		{"GET", "/auth/me"},
		{"PATCH", "/auth/me"},
		{"GET", "/users?q=invite"},
		{"GET", "/providers"},
		{"GET", "/groups?mine=1"},
		{"POST", "/groups"},
		{"GET", "/groups/123"},
		{"GET", "/groups/123/access"},
		{"PATCH", "/groups/123"},
		{"DELETE", "/groups/123"},
		{"GET", "/groups/123/members"},
		{"POST", "/groups/123/members"},
		{"PATCH", "/groups/123/members/456"},
		{"DELETE", "/groups/123/members/456"},
		{"GET", "/datasources"},
		{"GET", "/datasets"},
		{"GET", "/timezones"},
		{"GET", "/datasets/123"},
	}
	admin := []route{
		{"GET", "/overview"},
		{"POST", "/users"},
		{"GET", "/users/123"},
		{"PATCH", "/users/123"},
		{"DELETE", "/users/123"},
		{"GET", "/roles"},
		{"POST", "/roles"},
		{"PATCH", "/roles/member"},
		{"DELETE", "/roles/member"},
		{"GET", "/roles/member/permissions"},
		{"PUT", "/roles/member/permissions"},
		{"GET", "/roles/member/members"},
		{"GET", "/permissions"},
		{"GET", "/settings/title-model"},
		{"PUT", "/settings/title-model"},
		{"POST", "/providers"},
		{"GET", "/providers/123"},
		{"PATCH", "/providers/123"},
		{"DELETE", "/providers/123"},
		{"POST", "/providers/123/models"},
		{"POST", "/providers/123/test"},
		{"POST", "/providers/discover"},
		{"POST", "/datasources"},
		{"GET", "/datasources/dialects"},
		{"POST", "/datasources/test"},
		{"GET", "/datasources/source/schemas"},
		{"GET", "/datasources/source/tables"},
		{"GET", "/datasources/123"},
		{"PATCH", "/datasources/123"},
		{"DELETE", "/datasources/123"},
		{"POST", "/datasources/123/test"},
		{"POST", "/datasources/123/query"},
		{"GET", "/datasources/123/grants"},
		{"PUT", "/datasources/123/grants"},
		{"POST", "/datasets"},
		{"POST", "/datasets/suggest"},
		{"POST", "/datasets/preview"},
		{"POST", "/datasets/shard-route/preview"},
		{"PATCH", "/datasets/123"},
		{"DELETE", "/datasets/123"},
		{"GET", "/datasets/123/grants"},
		{"PUT", "/datasets/123/grants"},
		{"GET", "/audit/entities"},
		{"GET", "/audit/queries"},
		{"GET", "/audit/verify"},
		{"GET", "/analytics/insights"},
		{"GET", "/analytics/people"},
		{"GET", "/analytics/person/123"},
		{"GET", "/analytics/sessions"},
		{"GET", "/analytics/sessions/123"},
	}
	workbench := []route{
		{"GET", "/tools"},
		{"GET", "/agents"},
		{"POST", "/agents"},
		{"GET", "/agents/share-targets"},
		{"GET", "/agents/123"},
		{"PATCH", "/agents/123"},
		{"DELETE", "/agents/123"},
		{"GET", "/agents/123/grants"},
		{"PUT", "/agents/123/grants"},
		{"POST", "/agents/123/conversations"},
		{"GET", "/memories"},
		{"POST", "/memories"},
		{"PATCH", "/memories/123"},
		{"DELETE", "/memories/123"},
		{"GET", "/presets"},
		{"GET", "/presets/spaces"},
		{"GET", "/presets/by-key/summary"},
		{"GET", "/presets/123"},
		{"POST", "/presets"},
		{"PATCH", "/presets/123"},
		{"DELETE", "/presets/123"},
		{"GET", "/conversations/123/presets"},
		{"PUT", "/conversations/123/presets/summary"},
		{"DELETE", "/conversations/123/presets/summary"},
		{"POST", "/conversations/123/shares"},
		{"GET", "/conversations/123/shares"},
		{"DELETE", "/shares/token"},
		{"GET", "/conversations/123/notes"},
		{"POST", "/conversations/123/notes"},
		{"DELETE", "/conversations/123/notes/456"},
		{"GET", "/objects"},
		{"POST", "/objects"},
		{"GET", "/objects/123"},
		{"GET", "/objects/123/body"},
		{"DELETE", "/objects/123"},
		{"GET", "/document-trust"},
		{"PUT", "/document-trust"},
		{"GET", "/documents"},
		{"POST", "/documents"},
		{"GET", "/documents/123"},
		{"GET", "/documents/123/body"},
		{"GET", "/documents/123/versions"},
		{"GET", "/documents/123/versions/1"},
		{"POST", "/documents/123/versions/1/restore"},
		{"GET", "/documents/123/draft/body"},
		{"PATCH", "/documents/123"},
		{"PUT", "/documents/123/draft"},
		{"DELETE", "/documents/123/draft"},
		{"POST", "/documents/123/move"},
		{"DELETE", "/documents/123"},
		{"GET", "/conversations"},
		{"POST", "/conversations"},
		{"GET", "/conversations/123"},
		{"PATCH", "/conversations/123"},
		{"DELETE", "/conversations/123"},
		{"POST", "/conversations/123/turns"},
		{"GET", "/conversations/123/snapshot"},
		{"GET", "/conversations/123/events"},
		{"POST", "/turns/123/cancel"},
		{"POST", "/interactions/123/respond"},
		{"PUT", "/messages/123/feedback"},
		{"POST", "/datasets/ask"},
		{"GET", "/datasets/sales/shape"},
		{"GET", "/datasets/sales/values"},
		{"GET", "/datasets/sales/reference"},
		{"GET", "/dashboards"},
		{"POST", "/dashboards"},
		{"POST", "/dashboards/drafts"},
		{"GET", "/dashboards/123/draft"},
		{"PUT", "/dashboards/123/draft"},
		{"DELETE", "/dashboards/123/draft"},
		{"POST", "/dashboards/123/draft/publish"},
		{"GET", "/dashboards/123"},
		{"GET", "/dashboards/123/versions"},
		{"GET", "/dashboards/123/versions/1"},
		{"POST", "/dashboards/123/versions/1/restore"},
		{"PUT", "/dashboards/123"},
		{"DELETE", "/dashboards/123"},
		{"POST", "/dashboards/123/move"},
		{"GET", "/dashboard-folders"},
		{"POST", "/dashboard-folders"},
		{"PATCH", "/dashboard-folders/123"},
		{"DELETE", "/dashboard-folders/123"},
		{"POST", "/panels/ask"},
		{"POST", "/analytics/session"},
		{"POST", "/events"},
		{"GET", "/connectors"},
		{"POST", "/connectors"},
		{"POST", "/connectors/test"},
		{"POST", "/connectors/123/test"},
		{"GET", "/connectors/123/destinations"},
		{"PUT", "/connectors/123"},
		{"DELETE", "/connectors/123"},
	}

	for _, mode := range []string{config.AuthModeStandalone, config.AuthModeExternal} {
		t.Run(mode, func(t *testing.T) {
			handler := newRouteTestAPI(mode).Router()
			check := func(base string, item route, want int) {
				t.Helper()
				path := base + item.path
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, httptest.NewRequest(item.method, path, nil))
				if recorder.Code != want {
					t.Errorf("%s %s: status %d, want %d", item.method, path, recorder.Code, want)
				}
			}

			for _, item := range shared {
				for _, base := range []string{apiPath, adminPath, workbenchPath} {
					check(base, item, http.StatusUnauthorized)
				}
			}
			for _, surface := range []struct {
				routes []route
				base   string
				other  string
			}{
				{admin, adminPath, workbenchPath},
				{workbench, workbenchPath, adminPath},
			} {
				for _, item := range surface.routes {
					check(apiPath, item, http.StatusUnauthorized)
					check(surface.base, item, http.StatusUnauthorized)
					check(surface.other, item, http.StatusNotFound)
				}
			}
			for _, path := range []string{"/panels/compare", "/panels/sql/compare"} {
				item := route{"POST", path}
				check(workbenchPath, item, http.StatusUnauthorized)
				check(apiPath, item, http.StatusNotFound)
				check(adminPath, item, http.StatusNotFound)
			}
			for _, base := range []string{apiPath, adminPath, workbenchPath} {
				check(base, route{"GET", "/health"}, http.StatusOK)
				check(base, route{"GET", "/auth/config"}, http.StatusOK)
				check(base, route{"GET", "/document-catalog"}, http.StatusNotFound)
				for _, method := range []string{"GET", "PUT", "DELETE"} {
					check(base, route{method, "/datasets/123/relations"}, http.StatusNotFound)
				}
				login, logout, password := http.StatusNotFound, http.StatusNotFound, http.StatusNotFound
				if mode == config.AuthModeStandalone {
					login, logout, password = http.StatusUnprocessableEntity, http.StatusNoContent, http.StatusUnauthorized
				}
				check(base, route{"POST", "/auth/login"}, login)
				check(base, route{"POST", "/auth/logout"}, logout)
				check(base, route{"PATCH", "/auth/me/password"}, password)
			}
			reset := http.StatusNotFound
			if mode == config.AuthModeStandalone {
				reset = http.StatusUnauthorized
			}
			for _, base := range []string{apiPath, adminPath} {
				check(base, route{"POST", "/users/123/password"}, reset)
			}
			check(workbenchPath, route{"POST", "/users/123/password"}, http.StatusNotFound)
		})
	}
}

func TestWorkbenchPublicShareRoutes(t *testing.T) {
	mux := newRouteTestAPI(config.AuthModeExternal).mux()

	for _, route := range []struct{ path, pattern string }{
		{"/shared/token", "/shared/{token}"},
		{"/shared/token/objects/123", "/shared/{token}/objects/{objectID}"},
	} {
		for _, base := range []string{apiPath, workbenchPath} {
			_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, base+route.path, nil))
			if want := "GET " + base + route.pattern; pattern != want {
				t.Errorf("GET %s%s: matched %q, want %q", base, route.path, pattern, want)
			}
			_, pattern = mux.Handler(httptest.NewRequest(http.MethodPost, base+route.path, nil))
			if pattern != "/" {
				t.Errorf("POST %s%s should fall through, got %q", base, route.path, pattern)
			}
		}
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, adminPath+route.path, nil))
		if pattern != "/" {
			t.Errorf("GET %s%s should fall through, got %q", adminPath, route.path, pattern)
		}
	}
}
