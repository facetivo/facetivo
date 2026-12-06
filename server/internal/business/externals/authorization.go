package externals

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/externals/credential"
	"github.com/facetivo/facetivo/server/internal/business/externals/protocol"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const authorizationTTL = 10 * time.Minute

var authorizationRequired = httpx.NewError(401, "external_authorization_required", "Authorize this connection before using its tools.")

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}

func (s *Service) resolveOAuth(ctx context.Context, auth Auth, kind, endpoint string) (Auth, error) {
	if auth.AuthorizationURL == "" && auth.TokenURL == "" && kind == mcp {
		metadata, err := s.client.DiscoverOAuth(ctx, endpoint, nil)
		if err != nil {
			return auth, fail("auth", "MCP OAuth metadata could not be loaded. Check the endpoint or configure the issuer and URLs.")
		}
		auth.AuthorizationURL, auth.TokenURL, auth.Issuer, auth.Resource = metadata.AuthorizationURL, metadata.TokenURL, metadata.Issuer, metadata.Resource
	}
	if kind == mcp {
		if auth.Resource == "" {
			auth.Resource = endpoint
		}
		if auth.Resource != endpoint {
			return auth, fail("auth.resource", "Use the canonical MCP connection URL as the OAuth resource.")
		}
	}
	if auth.Issuer == "" || s.client.ValidateURL(auth.Issuer) != nil {
		return auth, fail("auth.issuer", "Enter the HTTPS issuer for this OAuth client.")
	}
	issuer, _ := url.Parse(auth.Issuer)
	if issuer.RawQuery != "" || issuer.Fragment != "" {
		return auth, fail("auth.issuer", "Enter an issuer without a query or fragment.")
	}
	if s.client.ValidateURL(auth.AuthorizationURL) != nil {
		return auth, fail("auth.authorizationUrl", "Enter a valid HTTPS authorization URL.")
	}
	authorization, _ := url.Parse(auth.AuthorizationURL)
	if !sameOrigin(issuer, authorization) {
		return auth, fail("auth.authorizationUrl", "The authorization URL must use the OAuth issuer's origin.")
	}
	// Some issuers publish an exchange endpoint on a separate HTTPS origin.
	if s.client.ValidateURL(auth.TokenURL) != nil {
		return auth, fail("auth.tokenUrl", "Enter a valid HTTPS token URL.")
	}
	return auth, nil
}

func (item Connection) oauthConfig(secret Secret) credential.OAuthConfig {
	return credential.OAuthConfig{AuthorizationURL: item.Auth.AuthorizationURL, TokenURL: item.Auth.TokenURL,
		ClientID: item.Auth.ClientID, ClientSecret: secret.ClientSecret, ClientAuthMethod: item.Auth.ClientAuthMethod, Scopes: item.Auth.Scopes, Resource: item.Auth.Resource}
}

func (s *Service) redirect(issuer string) string {
	hash := sha256.Sum256([]byte(issuer))
	return s.callback + "/" + hex.EncodeToString(hash[:16])
}

func (s *Service) startOAuth(ctx context.Context, actor *domain.User, item Connection, callID string, callVersion int64) (string, error) {
	if item.Auth.Mode != oauth || s.callback == "" {
		return "", httpx.ErrForbidden
	}
	secret, err := s.secret(item)
	if err != nil {
		return "", err
	}
	value := make([]byte, 32)
	if _, err = rand.Read(value); err != nil {
		return "", err
	}
	state := base64.RawURLEncoding.EncodeToString(value)
	hash := sha256.Sum256([]byte(state))
	address, verifier, err := credential.StartOAuth(item.oauthConfig(secret), state, s.redirect(item.Auth.Issuer))
	if err != nil {
		return "", fail("auth", "The OAuth authorization request could not be built.")
	}
	sealed, err := s.vault.Seal([]byte(verifier))
	if err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM external_tool_oauth_sessions WHERE expires_at <= now()`); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO external_tool_oauth_sessions
		(state_hash,connection_id,user_id,call_id,call_version,auth_version,verifier,expires_at)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8)`, hash[:], item.ID, actor.ID, callID, callVersion, item.authVersion, sealed, time.Now().Add(authorizationTTL)); err != nil {
		return "", err
	}
	return address, tx.Commit()
}

func (s *Service) finishOAuth(ctx context.Context, actor *domain.User, state, code, issuer, issuerKey string) (oauthSession, error) {
	session := oauthSession{}
	if actor == nil || len(state) != 43 || len(code) > 8192 {
		return session, httpx.ErrForbidden
	}
	hash := sha256.Sum256([]byte(state))
	item, err := scan(s.db.QueryRowContext(ctx, `SELECT c.id,c.owner_id,COALESCE(c.group_id::text,''),c.name,c.kind,c.endpoint,c.spec,c.auth,c.credential,c.operations,c.version,c.auth_version
		FROM external_tool_connections c JOIN external_tool_oauth_sessions a ON a.connection_id=c.id
		WHERE a.state_hash=$1 AND a.user_id=$2 AND a.expires_at>now() AND a.auth_version=c.auth_version`, hash[:], actor.ID))
	if err != nil {
		return session, err
	}
	if item.Auth.Mode != oauth || !strings.HasSuffix(s.redirect(item.Auth.Issuer), "/"+issuerKey) ||
		(issuer != "" && issuer != item.Auth.Issuer) || (item.groupID == "" && item.ownerID != actor.ID) {
		return session, httpx.ErrForbidden
	}
	if err := s.access(ctx, actor, item.groupID, false); err != nil {
		return session, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return session, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `DELETE FROM external_tool_oauth_sessions
		WHERE state_hash=$1 AND user_id=$2 AND expires_at>now()
		RETURNING connection_id,user_id,COALESCE(call_id::text,''),call_version,auth_version,verifier`, hash[:], actor.ID).
		Scan(&session.ConnectionID, &session.UserID, &session.CallID, &session.CallVersion, &session.AuthVersion, &session.Verifier)
	if errors.Is(err, sql.ErrNoRows) {
		return session, httpx.ErrNotFound
	}
	if err != nil {
		return session, err
	}
	err = s.saveOAuthGrant(ctx, tx, actor, item, session.Verifier, code)
	// Consume the state on a rejected or cancelled exchange, together with any grant.
	return session, errors.Join(tx.Commit(), err)
}

func (s *Service) saveOAuthGrant(ctx context.Context, tx *sql.Tx, actor *domain.User, item Connection, sealedVerifier []byte, code string) error {
	if code == "" {
		return authorizationRequired
	}
	secret, err := s.secret(item)
	if err != nil {
		return err
	}
	verifier, err := s.vault.Open(sealedVerifier)
	if err != nil {
		return httpx.ErrForbidden
	}
	token, err := credential.ExchangeCode(ctx, s.client.HTTPClient(protocol.Auth{}), item.oauthConfig(secret), code, s.redirect(item.Auth.Issuer), string(verifier))
	if err != nil {
		return fail("auth", "The authorization provider could not complete the request.")
	}
	if !containsScopes(token.Scope, item.Auth.Scopes) {
		return fail("auth.scopes", "The authorization did not grant all required scopes.")
	}
	sealed, err := s.seal(token)
	if err != nil {
		return err
	}
	return expectChanged(tx.ExecContext(ctx, `INSERT INTO external_tool_grants
		(connection_id,user_id,auth_version,token) SELECT id,$2,auth_version,$3 FROM external_tool_connections WHERE id=$1 AND auth_version=$4
		ON CONFLICT (connection_id,user_id) DO UPDATE SET auth_version=EXCLUDED.auth_version,token=EXCLUDED.token,updated_at=now()
		WHERE external_tool_grants.auth_version<=EXCLUDED.auth_version`, item.ID, actor.ID, sealed, item.authVersion))
}

func containsScopes(granted string, required []string) bool {
	if granted == "" {
		return true
	} // OAuth may omit scope when it matches the request.
	available := strings.Fields(granted)
	return !slices.ContainsFunc(required, func(scope string) bool { return !slices.Contains(available, scope) })
}

func (s *Service) personalToken(ctx context.Context, actor *domain.User, item Connection, secret Secret, refresh bool) (string, error) {
	// The grant belongs to the account, so an issuer round trip must not hold the turn lease lock.
	tx, err := s.db.BeginTx(platformdb.WithoutLease(ctx), nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var sealed []byte
	err = tx.QueryRowContext(ctx, `SELECT token FROM external_tool_grants WHERE connection_id=$1 AND user_id=$2 AND auth_version=$3 FOR UPDATE`,
		item.ID, actor.ID, item.authVersion).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", authorizationRequired
	}
	if err != nil {
		return "", err
	}
	data, err := s.vault.Open(sealed)
	if err != nil {
		return "", errors.New("could not read the saved authorization")
	}
	token, err := readJSON[credential.Token](data)
	if err != nil {
		return "", err
	}
	if !refresh && (token.ExpiresAt.IsZero() || time.Until(token.ExpiresAt) > 30*time.Second) {
		return token.AccessToken, nil
	}
	if token.RefreshToken == "" {
		return "", authorizationRequired
	}
	next, err := credential.RefreshOAuth(ctx, s.client.HTTPClient(protocol.Auth{}), item.oauthConfig(secret), token.RefreshToken)
	if errors.Is(err, credential.ErrInvalidGrant) {
		return "", authorizationRequired
	}
	if err != nil {
		return "", err
	}
	if !containsScopes(next.Scope, item.Auth.Scopes) {
		return "", authorizationRequired
	}
	sealed, err = s.seal(next)
	if err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE external_tool_grants SET token=$4,updated_at=now() WHERE connection_id=$1 AND user_id=$2 AND auth_version=$3`,
		item.ID, actor.ID, item.authVersion, sealed); err != nil {
		return "", err
	}
	return next.AccessToken, tx.Commit()
}

func (s *Service) listUserGrants(ctx context.Context, actor *domain.User) ([]grant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id,c.name,COALESCE(c.group_id::text,''),g.updated_at
		FROM external_tool_grants g JOIN external_tool_connections c ON c.id=g.connection_id
		WHERE g.user_id=$1 AND g.auth_version=c.auth_version ORDER BY lower(c.name),c.id`, actor.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []grant{}
	for rows.Next() {
		var item grant
		if err := rows.Scan(&item.ID, &item.Name, &item.GroupID, &item.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) revokeUserGrant(ctx context.Context, actor *domain.User, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM external_tool_oauth_sessions WHERE connection_id=$1 AND user_id=$2`, id, actor.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM external_tool_grants WHERE connection_id=$1 AND user_id=$2`, id, actor.ID); err != nil {
		return err
	}
	return tx.Commit()
}
