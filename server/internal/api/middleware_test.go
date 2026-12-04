package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/platform/auth"
	"github.com/facetivo/facetivo/server/internal/platform/config"
)

// The carrier decides what a stale token means: a browser that dropped its cookie and a script that
// sent the wrong header are two different afternoons.
func TestConnectorRoutesUseSharedResourceName(t *testing.T) {
	api := &API{cfg: config.Config{AuthMode: config.AuthModeStandalone}, connectors: &connectors.ConnectorService{}}
	handler := api.Router()
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/connectors"},
		{http.MethodPost, "/api/connectors"},
		{http.MethodPost, "/api/connectors/test"},
		{http.MethodPost, "/api/connectors/123/test"},
		{http.MethodGet, "/api/connectors/123/destinations"},
		{http.MethodPut, "/api/connectors/123"},
		{http.MethodDelete, "/api/connectors/123"},
	} {
		for _, path := range []string{route.path, strings.Replace(route.path, "/api/connectors", "/api/im-connectors", 1)} {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(route.method, path, nil))
			want := http.StatusUnauthorized
			if path != route.path {
				want = http.StatusNotFound
			}
			if recorder.Code != want {
				t.Errorf("%s %s: got %d, want %d", route.method, path, recorder.Code, want)
			}
		}
	}
}

func TestSessionTokenSaysWhichCarrierArrived(t *testing.T) {
	cases := []struct {
		name   string
		cookie string
		header string
		token  string
		source string
	}{
		{"the cookie", "abc", "", "abc", "cookie"},
		{"the header", "", "Bearer def", "def", "bearer"},
		// A browser sends both; the cookie is the one this deployment set.
		{"both", "abc", "Bearer def", "abc", "cookie"},
		{"neither", "", "", "", ""},
		// Not a bearer credential, so not a credential: the header is passed through untouched by
		// anything reading it as a token.
		{"another scheme", "", "Basic Zm9vOmJhcg==", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			if tc.cookie != "" {
				request.AddCookie(&http.Cookie{Name: "facetivo_session", Value: tc.cookie})
			}
			if tc.header != "" {
				request.Header.Set("Authorization", tc.header)
			}
			token, source := sessionToken(request, "facetivo_session")
			if token != tc.token || source != tc.source {
				t.Fatalf("token=%q source=%q, want %q and %q", token, source, tc.token, tc.source)
			}
		})
	}
}

// A refusal the caller cannot see into still has to be readable by whoever runs this: the line carries
// the carrier and the reason, and the answer stays one 401.
func TestRefusalIsLoggedAndStillAnswers401(t *testing.T) {
	defer func(previous *slog.Logger) { slog.SetDefault(previous) }(slog.Default())
	var lines bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&lines, nil)))

	api := &API{
		cfg:     config.Config{SessionName: "facetivo_session", AuthMode: config.AuthModeStandalone},
		session: auth.NewSession("0123456789012345678901234567890123", time.Hour),
	}
	handler := api.requireAuth(func(http.ResponseWriter, *http.Request) {
		t.Fatal("a request without a credential reached the handler")
	})

	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
	noCredential := lines.String()
	for _, want := range []string{`msg="no credential"`, "cookie=false", "authorization=false"} {
		if !strings.Contains(noCredential, want) {
			t.Errorf("the refusal line is missing %q:\n%s", want, noCredential)
		}
	}

	// The same request with a cookie that is not a token: the reason has to say so.
	lines.Reset()
	stale := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	stale.AddCookie(&http.Cookie{Name: "facetivo_session", Value: "not-a-jwt"})
	recorder = httptest.NewRecorder()
	handler(recorder, stale)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
	refused := lines.String()
	for _, want := range []string{`msg="credential refused"`, "source=cookie", "malformed"} {
		if !strings.Contains(refused, want) {
			t.Errorf("the refusal line is missing %q:\n%s", want, refused)
		}
	}
}
