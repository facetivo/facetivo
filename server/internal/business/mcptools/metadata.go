package mcptools

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const (
	ResourcePath = "/api/workbench/mcp"
	OAuthPath    = "/api/workbench/mcp/oauth"
	ResourceMeta = "/.well-known/oauth-protected-resource" + ResourcePath
	IssuerMeta   = "/.well-known/oauth-authorization-server" + OAuthPath
	ConsentPage  = "/s/me/mcp/authorize"
	toolScope    = "mcp:tools"
)

var errOrigin = httpx.NewError(http.StatusBadRequest, "invalid_origin", "MCP OAuth requires an HTTPS origin or loopback HTTP.")

func (h *Handler) origin(r *http.Request) (string, error) {
	if h.publicOrigin != "" {
		return h.publicOrigin, nil
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return CanonicalOrigin(scheme + "://" + r.Host)
}

// CanonicalOrigin accepts a public API or Workbench origin, with HTTP reserved for local development.
func CanonicalOrigin(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(value, "#") || (u.Path != "" && u.Path != "/") {
		return "", errOrigin
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname())) {
		return "", errOrigin
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (u.Scheme == "https" && port == "443") || (u.Scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return u.Scheme + "://" + host, nil
}

func loopback(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func (h *Handler) ResourceMetadata(w http.ResponseWriter, r *http.Request) {
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"resource": origin + ResourcePath, "authorization_servers": []string{origin + OAuthPath},
		"scopes_supported": []string{toolScope}, "bearer_methods_supported": []string{"header"},
	})
}

func (h *Handler) IssuerMetadata(w http.ResponseWriter, r *http.Request) {
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	issuer := origin + OAuthPath
	httpx.JSON(w, http.StatusOK, map[string]any{
		"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
		"token_endpoint": issuer + "/token", "registration_endpoint": issuer + "/register",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "scopes_supported": []string{toolScope, "offline_access"},
		"token_endpoint_auth_methods_supported":          []string{"none", "client_secret_basic", "client_secret_post"},
		"authorization_response_iss_parameter_supported": true,
	})
}
