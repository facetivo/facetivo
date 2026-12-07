package mcptools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

type oauthClient struct {
	ID        string   `json:"client_id"`
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Method    string   `json:"token_endpoint_auth_method"`
	secret    []byte
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct {
		oauthClient
		Grants    []string `json:"grant_types"`
		Responses []string `json:"response_types"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := decoder.Decode(&in); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeOAuthError(w, invalidClientMetadata)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "MCP client"
	}
	if in.Method == "" {
		in.Method = "client_secret_basic"
	}
	if utf8.RuneCountInString(in.Name) > 100 || strings.ContainsFunc(in.Name, unicode.IsControl) ||
		!slices.Contains([]string{"none", "client_secret_post", "client_secret_basic"}, in.Method) ||
		(len(in.Responses) > 0 && (len(in.Responses) != 1 || in.Responses[0] != "code")) ||
		slices.ContainsFunc(in.Grants, func(grant string) bool { return grant != "authorization_code" && grant != "refresh_token" }) {
		writeOAuthError(w, invalidClientMetadata)
		return
	}
	if len(in.Redirects) == 0 || len(in.Redirects) > 10 || slices.ContainsFunc(in.Redirects, func(raw string) bool { return redirectURL(raw) == nil }) {
		writeOAuthError(w, oauthFailure{http.StatusBadRequest, "invalid_redirect_uri", "Register an HTTPS or loopback redirect URL."})
		return
	}
	in.ID = uuid.NewString()
	var secret string
	if in.Method != "none" {
		secret = rand.Text()
		hash := sha256.Sum256([]byte(secret))
		in.secret = hash[:]
	}
	redirects, _ := json.Marshal(in.Redirects)
	_, err = h.db.ExecContext(r.Context(), `INSERT INTO mcp_oauth_clients (id, issuer, name, redirect_uris, auth_method, secret_hash)
		VALUES ($1,$2,$3,$4,$5,$6)`, in.ID, origin+OAuthPath, in.Name, redirects, in.Method, in.secret)
	if err != nil {
		oauthServerError(w, r, err)
		return
	}
	response := map[string]any{
		"client_id": in.ID, "client_name": in.Name, "redirect_uris": in.Redirects, "token_endpoint_auth_method": in.Method,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
	}
	if secret != "" {
		response["client_secret"] = secret
		response["client_secret_expires_at"] = 0
	}
	httpx.JSON(w, http.StatusCreated, response)
}

func (h *Handler) loadClient(ctx context.Context, origin, id string) (oauthClient, error) {
	if _, err := uuid.Parse(id); err != nil {
		return oauthClient{}, invalidClient
	}
	var client oauthClient
	var redirects []byte
	err := h.db.QueryRowContext(ctx, `SELECT id, name, redirect_uris, auth_method, secret_hash
		FROM mcp_oauth_clients WHERE id=$1 AND issuer=$2`, id, origin+OAuthPath).
		Scan(&client.ID, &client.Name, &redirects, &client.Method, &client.secret)
	if errors.Is(err, sql.ErrNoRows) {
		return client, invalidClient
	}
	if err != nil {
		return client, err
	}
	err = json.Unmarshal(redirects, &client.Redirects)
	return client, err
}

func redirectURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Hostname() == "" || u.User != nil || strings.Contains(raw, "#") ||
		(u.Scheme != "https" && (u.Scheme != "http" || !loopback(u.Hostname()))) {
		return nil
	}
	if _, err := url.ParseQuery(u.RawQuery); err != nil {
		return nil
	}
	return u
}

func (client oauthClient) redirect(raw string) *url.URL {
	requested := redirectURL(raw)
	if requested == nil {
		return nil
	}
	for _, value := range client.Redirects {
		if raw == value {
			return requested
		}
		if registered := redirectURL(value); registered != nil && registered.Scheme == "http" && requested.Scheme == "http" &&
			loopback(registered.Hostname()) && registered.Hostname() == requested.Hostname() &&
			registered.EscapedPath() == requested.EscapedPath() && registered.RawQuery == requested.RawQuery && registered.ForceQuery == requested.ForceQuery {
			return requested
		}
	}
	return nil
}

func (h *Handler) authenticateClient(r *http.Request, origin string) (oauthClient, error) {
	id, secret := r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	method := "none"
	if r.Header.Get("Authorization") != "" {
		var ok bool
		if id != "" || secret != "" {
			return oauthClient{}, invalidClient
		}
		id, secret, ok = r.BasicAuth()
		if !ok {
			return oauthClient{}, invalidClient
		}
		method = "client_secret_basic"
	} else if secret != "" {
		method = "client_secret_post"
	}
	client, err := h.loadClient(r.Context(), origin, id)
	if err != nil {
		return client, err
	}
	if client.Method != method {
		return client, invalidClient
	}
	if method != "none" {
		hash := sha256.Sum256([]byte(secret))
		if subtle.ConstantTimeCompare(hash[:], client.secret) != 1 {
			return client, invalidClient
		}
	}
	return client, nil
}
