package mcptools

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/google/uuid"
)

const (
	accessPrefix  = "fct_mcp_a_"
	refreshPrefix = "fct_mcp_r_"
	accessTTL     = 10 * time.Minute
	refreshTTL    = 30 * 24 * time.Hour
)

type oauthFailure struct {
	Status      int    `json:"-"`
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

var (
	invalidClient         = oauthFailure{http.StatusUnauthorized, "invalid_client", "Invalid OAuth client credentials."}
	invalidClientMetadata = oauthFailure{http.StatusBadRequest, "invalid_client_metadata", "Invalid OAuth client metadata."}
	invalidRequest        = oauthFailure{http.StatusBadRequest, "invalid_request", "Invalid OAuth request."}
	invalidGrant          = oauthFailure{http.StatusBadRequest, "invalid_grant", "The code or refresh token is invalid or expired."}
	invalidTarget         = oauthFailure{http.StatusBadRequest, "invalid_target", "Use the Facetivo MCP server URL as the resource."}
	invalidScope          = oauthFailure{http.StatusBadRequest, "invalid_scope", "The requested scopes are unavailable."}
)

func (e oauthFailure) Error() string { return e.Description }

func (e oauthFailure) apiError() *httpx.Error { return httpx.NewError(e.Status, e.Code, e.Description) }

func writeOAuthError(w http.ResponseWriter, err oauthFailure) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, err.Status, err)
}

func oauthServerError(w http.ResponseWriter, r *http.Request, err error) {
	httpx.Logger(r.Context()).Error("MCP OAuth request failed", "error", err)
	writeOAuthError(w, oauthFailure{http.StatusInternalServerError, "server_error", "Facetivo could not process the OAuth request."})
}

func oauthError(w http.ResponseWriter, r *http.Request, err error) {
	var failure oauthFailure
	if errors.As(err, &failure) {
		if failure == invalidClient && strings.HasPrefix(strings.ToLower(r.Header.Get("Authorization")), "basic ") {
			w.Header().Set("WWW-Authenticate", `Basic realm="Facetivo MCP OAuth"`)
		}
		writeOAuthError(w, failure)
		return
	}
	oauthServerError(w, r, err)
}

type oauthGrant struct {
	ID              string
	User            string
	Resource        string
	Scope           string
	RefreshHash     []byte
	ExpiresAt       time.Time
	FixedExpiration bool
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	Type         string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

func (h *Handler) Token(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/x-www-form-urlencoded" || r.ParseForm() != nil {
		writeOAuthError(w, invalidRequest)
		return
	}
	for _, key := range []string{"client_id", "client_secret", "grant_type", "code", "redirect_uri", "code_verifier", "refresh_token", "resource", "scope"} {
		if len(r.PostForm[key]) > 1 {
			writeOAuthError(w, invalidRequest)
			return
		}
	}
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	client, err := h.authenticateClient(r, origin)
	if err != nil {
		oauthError(w, r, err)
		return
	}
	var out tokenResponse
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		out, err = h.exchangeCode(r, client)
	case "refresh_token":
		out, err = h.refresh(r, client)
	default:
		err = oauthFailure{http.StatusBadRequest, "unsupported_grant_type", "Use authorization_code or refresh_token."}
	}
	if err != nil {
		oauthError(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) exchangeCode(r *http.Request, client oauthClient) (tokenResponse, error) {
	var out tokenResponse
	ctx := r.Context()
	code, verifier := r.PostForm.Get("code"), r.PostForm.Get("code_verifier")
	if code == "" || !validVerifier(verifier) {
		return out, invalidGrant
	}
	hash := sha256.Sum256([]byte(code))
	var grant oauthGrant
	var callback, challenge string
	var workspaces []byte
	err := h.db.QueryRowContext(ctx, `SELECT user_id, workspaces, resource, redirect_uri, challenge, scope
		FROM mcp_oauth_codes WHERE code_hash=$1 AND client_id=$2 AND expires_at>now()`, hash[:], client.ID).
		Scan(&grant.User, &workspaces, &grant.Resource, &callback, &challenge, &grant.Scope)
	if errors.Is(err, sql.ErrNoRows) {
		return out, invalidGrant
	}
	if err != nil {
		return out, err
	}
	digest := sha256.Sum256([]byte(verifier))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(digest[:])), []byte(challenge)) != 1 ||
		r.PostForm.Get("redirect_uri") != callback {
		return out, invalidGrant
	}
	if resource := r.PostForm.Get("resource"); resource != "" && resource != grant.Resource {
		return out, invalidTarget
	}
	if err := h.checkGrantActor(ctx, grant); err != nil {
		return out, err
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var days int
	err = tx.QueryRowContext(ctx, `DELETE FROM mcp_oauth_codes WHERE code_hash=$1 AND expires_at>clock_timestamp()
		RETURNING grant_duration_days`, hash[:]).Scan(&days)
	if errors.Is(err, sql.ErrNoRows) {
		return out, invalidGrant
	}
	if err != nil {
		return out, err
	}
	grant.ID = uuid.NewString()
	now := time.Now()
	grant.FixedExpiration = days > 0
	grant.ExpiresAt = now.Add(refreshTTL)
	if grant.FixedExpiration {
		grant.ExpiresAt = now.Add(time.Duration(days) * 24 * time.Hour)
	}
	out, accessHash, refreshHash := mintTokens(grant)
	_, err = tx.ExecContext(ctx, `INSERT INTO mcp_oauth_grants
		(id,client_id,user_id,workspaces,resource,scope,refresh_hash,expires_at,fixed_expiration) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		grant.ID, client.ID, grant.User, workspaces, grant.Resource, grant.Scope, refreshHash[:], grant.ExpiresAt, grant.FixedExpiration)
	if err != nil {
		return tokenResponse{}, err
	}
	return finishTokens(ctx, tx, grant, now, out, accessHash)
}

func (h *Handler) refresh(r *http.Request, client oauthClient) (tokenResponse, error) {
	var out tokenResponse
	ctx := r.Context()
	raw := r.PostForm.Get("refresh_token")
	value, prefixed := strings.CutPrefix(raw, refreshPrefix)
	id, secret, found := strings.Cut(value, ".")
	parsed, parseErr := uuid.Parse(id)
	if !prefixed || !found || parseErr != nil || secret == "" || len(raw) > 128 {
		return out, invalidGrant
	}
	grant := oauthGrant{ID: parsed.String()}
	err := h.db.QueryRowContext(ctx, `SELECT user_id, resource FROM mcp_oauth_grants
		WHERE id=$1 AND client_id=$2 AND expires_at>now()`, grant.ID, client.ID).
		Scan(&grant.User, &grant.Resource)
	if errors.Is(err, sql.ErrNoRows) {
		return out, invalidGrant
	}
	if err != nil {
		return out, err
	}
	if resource := r.PostForm.Get("resource"); resource != "" && resource != grant.Resource {
		return out, invalidTarget
	}
	if err := h.checkGrantActor(ctx, grant); err != nil {
		return out, err
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT scope, refresh_hash, expires_at, fixed_expiration FROM mcp_oauth_grants
		WHERE id=$1 AND expires_at>now() FOR UPDATE`, grant.ID).
		Scan(&grant.Scope, &grant.RefreshHash, &grant.ExpiresAt, &grant.FixedExpiration)
	if errors.Is(err, sql.ErrNoRows) {
		return out, invalidGrant
	}
	if err != nil {
		return out, err
	}
	// The grant can expire while this refresh waits for the row lock.
	now := time.Now()
	if !grant.ExpiresAt.After(now) {
		return out, invalidGrant
	}
	hash := sha256.Sum256([]byte(raw))
	if subtle.ConstantTimeCompare(hash[:], grant.RefreshHash) != 1 {
		if err := revokeOnReplay(ctx, tx, grant.ID, hash); err != nil {
			return out, err
		}
		return out, invalidGrant
	}
	if scopes := strings.Fields(r.PostForm.Get("scope")); len(scopes) > 0 {
		granted := strings.Fields(grant.Scope)
		if !slices.Contains(scopes, toolScope) || slices.ContainsFunc(scopes, func(scope string) bool { return !slices.Contains(granted, scope) }) {
			return out, invalidScope
		}
		grant.Scope = toolScope
		if slices.Contains(scopes, "offline_access") {
			grant.Scope += " offline_access"
		}
	}
	out, accessHash, refreshHash := mintTokens(grant)
	_, err = tx.ExecContext(ctx, `INSERT INTO mcp_oauth_used_refresh_tokens (token_hash,grant_id,expires_at)
		VALUES ($1,$2,$3)`, hash[:], grant.ID, grant.ExpiresAt)
	if err != nil {
		return tokenResponse{}, err
	}
	if !grant.FixedExpiration {
		grant.ExpiresAt = now.Add(refreshTTL)
	}
	_, err = tx.ExecContext(ctx, `UPDATE mcp_oauth_grants SET refresh_hash=$2,expires_at=$3,scope=$4 WHERE id=$1`,
		grant.ID, refreshHash[:], grant.ExpiresAt, grant.Scope)
	if err != nil {
		return tokenResponse{}, err
	}
	return finishTokens(ctx, tx, grant, now, out, accessHash)
}

func (h *Handler) checkGrantActor(ctx context.Context, grant oauthGrant) error {
	actor, err := h.users.Get(ctx, grant.User)
	if errors.Is(err, httpx.ErrNotFound) || (err == nil && !h.active(actor)) {
		return invalidGrant
	}
	return err
}

func (h *Handler) active(actor *domain.User) bool {
	return actor != nil && actor.Status == domain.StatusActive && (!h.users.Local() || !actor.MustChangePassword)
}

func revokeOnReplay(ctx context.Context, tx *sql.Tx, id string, hash [sha256.Size]byte) error {
	var replay bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM mcp_oauth_used_refresh_tokens
		WHERE token_hash=$1 AND grant_id=$2 AND expires_at>now())`, hash[:], id).Scan(&replay)
	if err != nil || !replay {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mcp_oauth_grants WHERE id=$1`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func mintTokens(grant oauthGrant) (tokenResponse, [sha256.Size]byte, [sha256.Size]byte) {
	out := tokenResponse{
		AccessToken: accessPrefix + rand.Text(), RefreshToken: refreshPrefix + grant.ID + "." + rand.Text(),
		Type: "Bearer", Scope: grant.Scope,
	}
	return out, sha256.Sum256([]byte(out.AccessToken)), sha256.Sum256([]byte(out.RefreshToken))
}

func finishTokens(ctx context.Context, tx *sql.Tx, grant oauthGrant, now time.Time, out tokenResponse, hash [sha256.Size]byte) (tokenResponse, error) {
	lifetime := min(accessTTL, grant.ExpiresAt.Sub(now))
	out.ExpiresIn = int(lifetime / time.Second)
	_, err := tx.ExecContext(ctx, `INSERT INTO mcp_oauth_access_tokens (token_hash,grant_id,expires_at) VALUES ($1,$2,$3)`,
		hash[:], grant.ID, now.Add(lifetime))
	if err != nil {
		return tokenResponse{}, err
	}
	if err := tx.Commit(); err != nil {
		return tokenResponse{}, err
	}
	return out, nil
}

func validVerifier(value string) bool {
	if len(value) < 43 || len(value) > 128 {
		return false
	}
	return !strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r))
	})
}
