package mcptools

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type authorization struct {
	client      oauthClient
	redirect    *url.URL
	redirectURI string
	resource    string
	scope       string
	state       string
	challenge   string
}

func (h *Handler) authorization(r *http.Request, origin string, query url.Values) (authorization, error) {
	var request authorization
	for _, key := range []string{"client_id", "redirect_uri", "resource", "scope", "state", "response_type", "code_challenge", "code_challenge_method"} {
		if len(query[key]) > 1 {
			return request, invalidRequest
		}
	}
	client, err := h.loadClient(r.Context(), origin, query.Get("client_id"))
	if err != nil {
		return request, err
	}
	request.client = client
	request.redirectURI = query.Get("redirect_uri")
	request.redirect = client.redirect(request.redirectURI)
	request.state = query.Get("state")
	if request.redirect == nil {
		return request, invalidRequest
	}
	if query.Get("response_type") != "code" {
		return request, oauthFailure{http.StatusBadRequest, "unsupported_response_type", "Use the authorization code flow."}
	}
	request.challenge = query.Get("code_challenge")
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(request.challenge)
	if query.Get("code_challenge_method") != "S256" || err != nil || len(decoded) != sha256.Size {
		return request, oauthFailure{http.StatusBadRequest, "invalid_request", "An S256 PKCE challenge is required."}
	}
	request.resource = query.Get("resource")
	if request.resource != origin+ResourcePath {
		return request, invalidTarget
	}
	request.scope = toolScope
	if words := strings.Fields(query.Get("scope")); len(words) > 0 {
		if !slices.Contains(words, toolScope) {
			return request, invalidScope
		}
		for _, scope := range words {
			switch scope {
			case toolScope:
			case "offline_access":
				request.scope = toolScope + " offline_access"
			default:
				return request, invalidScope
			}
		}
	}
	return request, nil
}

func (request authorization) callback(issuer, code string, failure *oauthFailure) string {
	params := request.redirect.Query()
	for _, key := range []string{"code", "state", "error", "error_description", "iss"} {
		params.Del(key)
	}
	if request.state != "" {
		params.Set("state", request.state)
	}
	params.Set("iss", issuer)
	if failure != nil {
		params.Set("error", failure.Code)
		params.Set("error_description", failure.Description)
	} else {
		params.Set("code", code)
	}
	redirect := *request.redirect
	redirect.RawQuery = params.Encode()
	return redirect.String()
}

func (h *Handler) Authorize(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(r.URL.RawQuery) > 8<<10 {
		writeOAuthError(w, invalidRequest)
		return
	}
	request, err := h.authorization(r, origin, query)
	if err != nil {
		var failure oauthFailure
		if request.redirect != nil && errors.As(err, &failure) {
			http.Redirect(w, r, request.callback(origin+OAuthPath, "", &failure), http.StatusFound)
			return
		}
		oauthError(w, r, err)
		return
	}
	http.Redirect(w, r, h.workbenchOrigin+ConsentPage+"?"+query.Encode(), http.StatusFound)
}

func (h *Handler) Consent(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct {
		Request    string               `json:"request"`
		Approve    bool                 `json:"approve"`
		Workspaces []workspaceSelection `json:"workspaces"`
		Duration   string               `json:"duration"`
	}
	if r.Method == http.MethodPost {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			httpx.Fail(w, r, invalidRequest.apiError())
			return
		}
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	} else {
		in.Request = r.URL.RawQuery
	}
	query, err := url.ParseQuery(in.Request)
	if err != nil || len(in.Request) > 8<<10 {
		httpx.Fail(w, r, invalidRequest.apiError())
		return
	}
	request, err := h.authorization(r, origin, query)
	if err != nil {
		var failure oauthFailure
		if errors.As(err, &failure) {
			err = failure.apiError()
		}
		httpx.Fail(w, r, err)
		return
	}
	actor := httpx.Actor(r.Context())
	if !h.active(actor) {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	if r.Method == http.MethodPost && !in.Approve {
		failure := oauthFailure{http.StatusBadRequest, "access_denied", "The user declined access."}
		httpx.JSON(w, http.StatusOK, map[string]string{"redirectUrl": request.callback(origin+OAuthPath, "", &failure)})
		return
	}
	workspaces, err := h.threads.MCPWorkspaces(r.Context(), actor)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if r.Method == http.MethodGet {
		httpx.JSON(w, http.StatusOK, map[string]any{
			"clientName": request.client.Name, "redirectHost": request.redirect.Host, "workspaces": workspaces,
		})
		return
	}
	days, err := grantDurationDays(in.Duration)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	approved, err := approveWorkspaces(workspaces, in.Workspaces)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	code := rand.Text()
	hash := sha256.Sum256([]byte(code))
	_, err = h.db.ExecContext(r.Context(), `INSERT INTO mcp_oauth_codes
		(code_hash,client_id,user_id,workspaces,resource,redirect_uri,challenge,scope,expires_at,grant_duration_days)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8, now()+interval '5 minutes',$9)`,
		hash[:], request.client.ID, actor.ID, approved, request.resource, request.redirectURI, request.challenge, request.scope, days)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"redirectUrl": request.callback(origin+OAuthPath, code, nil)})
}

func grantDurationDays(duration string) (int, error) {
	switch duration {
	case "", "renewable":
		return 0, nil
	case "1d":
		return 1, nil
	case "7d":
		return 7, nil
	case "30d":
		return 30, nil
	default:
		return 0, httpx.ValidationError(map[string]string{"duration": "Choose automatic renewal or a duration of 1, 7, or 30 days."})
	}
}

type workspaceSelection struct {
	ID    string   `json:"id"`
	Tools []string `json:"tools"`
}

func approveWorkspaces(offered []conversations.MCPWorkspace, selected []workspaceSelection) ([]byte, error) {
	if len(selected) == 0 {
		return nil, httpx.ValidationError(map[string]string{"workspaces": "Choose at least one workspace and tool."})
	}
	available := make(map[string]conversations.MCPWorkspace, len(offered))
	for _, workspace := range offered {
		available[workspace.ID] = workspace
	}
	approved := make([]conversations.MCPWorkspace, 0, len(selected))
	for _, selection := range selected {
		workspace, ok := available[selection.ID]
		if !ok || len(selection.Tools) == 0 {
			return nil, httpx.ErrForbidden
		}
		delete(available, selection.ID)
		allowed := make(map[string]conversations.MCPTool, len(workspace.Tools))
		for _, tool := range workspace.Tools {
			allowed[tool.Name] = tool
		}
		workspace.Tools = make([]conversations.MCPTool, 0, len(selection.Tools))
		for _, name := range selection.Tools {
			tool, ok := allowed[name]
			if !ok {
				return nil, httpx.ErrForbidden
			}
			delete(allowed, name)
			workspace.Tools = append(workspace.Tools, tool)
		}
		approved = append(approved, workspace)
	}
	return json.Marshal(approved)
}
