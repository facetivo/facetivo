package credential

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxTokenResponse = 128 << 10
	maxOAuthExpiry   = 30 * 24 * time.Hour
	defaultTimeout   = 10 * time.Second
)

const (
	ClientAuthNone  = "none"
	ClientAuthBasic = "client_secret_basic"
	ClientAuthPost  = "client_secret_post"
)

var (
	ErrInvalidGrant  = errors.New("the authorization grant is no longer valid")
	ErrTokenRequest  = errors.New("the token endpoint could not be reached")
	ErrTokenRejected = errors.New("the token endpoint rejected the request")
	ErrInvalidToken  = errors.New("the token endpoint returned an invalid response")
	pkceValue        = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

type OAuthConfig struct {
	AuthorizationURL string
	TokenURL         string
	ClientID         string
	ClientSecret     string
	ClientAuthMethod string
	Scopes           []string
	Resource         string
}

// Token contains secret values. Callers must keep this out of logs and API responses.
type Token struct {
	AccessToken  string
	RefreshToken string
	Scope        string
	// ExpiresAt is zero only when an ordinary OAuth endpoint omitted expires_in.
	ExpiresAt time.Time
}

func ValidateOAuth(cfg OAuthConfig) error {
	if _, err := endpointURL(cfg.AuthorizationURL, true); err != nil {
		return errors.New("enter a valid HTTPS authorization URL")
	}
	if _, err := endpointURL(cfg.TokenURL, false); err != nil {
		return errors.New("enter a valid HTTPS token URL")
	}
	if strings.TrimSpace(cfg.ClientID) == "" || !utf8.ValidString(cfg.ClientID) ||
		!utf8.ValidString(cfg.ClientSecret) || len(cfg.ClientID) > 2048 || len(cfg.ClientSecret) > 32<<10 {
		return errors.New("enter a valid OAuth client ID and secret")
	}
	switch authMethod(cfg) {
	case ClientAuthNone:
		if cfg.ClientSecret != "" {
			return errors.New("a public OAuth client must not have a client secret")
		}
	case ClientAuthBasic, ClientAuthPost:
		if cfg.ClientSecret == "" {
			return errors.New("enter an OAuth client secret")
		}
	default:
		return errors.New("choose a supported OAuth client authentication method")
	}
	if !validScopes(cfg.Scopes) {
		return errors.New("enter valid OAuth scope tokens")
	}
	if cfg.Resource != "" {
		if _, err := endpointURL(cfg.Resource, true); err != nil {
			return errors.New("enter a valid HTTPS OAuth resource")
		}
	}
	return nil
}

func authMethod(cfg OAuthConfig) string {
	if cfg.ClientAuthMethod != "" {
		return cfg.ClientAuthMethod
	}
	if cfg.ClientSecret == "" {
		return ClientAuthNone
	}
	return ClientAuthBasic
}

func endpointURL(value string, allowQuery bool) (*url.URL, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		len(value) > 4096 || strings.Contains(value, "#") || !allowQuery && (parsed.RawQuery != "" || parsed.ForceQuery) {
		return nil, errors.New("invalid HTTPS endpoint")
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, errors.New("invalid HTTPS endpoint")
		}
	} else if strings.HasSuffix(parsed.Host, ":") {
		return nil, errors.New("invalid HTTPS endpoint")
	}
	return parsed, nil
}

func validScopes(scopes []string) bool {
	if len(scopes) > 128 {
		return false
	}
	for _, scope := range scopes {
		if len(scope) == 0 || len(scope) > 2048 || strings.ContainsFunc(scope, func(r rune) bool {
			return r < '!' || r > '~' || r == '"' || r == '\\'
		}) {
			return false
		}
	}
	return true
}

func redirectValid(value string) bool {
	uri, err := url.Parse(value)
	return err == nil && uri.Hostname() != "" && uri.User == nil && !strings.Contains(value, "#") &&
		(uri.Scheme == "https" || uri.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, uri.Hostname()))
}

// StartOAuth builds the provider redirect. The caller stores state and verifier in a short-lived,
// single-use attempt bound to the workspace, connector and signed-in user.
func StartOAuth(cfg OAuthConfig, state, redirectURI string) (authorizationURL, verifier string, err error) {
	if err := ValidateOAuth(cfg); err != nil {
		return "", "", err
	}
	if len(state) < 16 || len(state) > 512 || !redirectValid(redirectURI) {
		return "", "", errors.New("missing OAuth attempt state or callback URL")
	}
	var randomness [32]byte
	if _, err := rand.Read(randomness[:]); err != nil {
		return "", "", errors.New("could not generate a PKCE verifier")
	}
	verifier = base64.RawURLEncoding.EncodeToString(randomness[:])
	challenge := sha256.Sum256([]byte(verifier))
	endpoint, _ := endpointURL(cfg.AuthorizationURL, true)
	params, err := url.ParseQuery(endpoint.RawQuery)
	if err != nil {
		return "", "", errors.New("invalid OAuth authorization URL parameters")
	}
	for _, name := range []string{"scope", "resource", "client_secret", "client_assertion"} {
		params.Del(name)
	}
	params.Set("response_type", "code")
	params.Set("client_id", cfg.ClientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("state", state)
	params.Set("code_challenge_method", "S256")
	params.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	if len(cfg.Scopes) > 0 {
		params.Set("scope", strings.Join(cfg.Scopes, " "))
	}
	if cfg.Resource != "" {
		params.Set("resource", cfg.Resource)
	}
	endpoint.RawQuery = params.Encode()
	return endpoint.String(), verifier, nil
}

func ExchangeCode(ctx context.Context, client *http.Client, cfg OAuthConfig, code, redirectURI, verifier string) (Token, error) {
	if err := ValidateOAuth(cfg); err != nil {
		return Token{}, err
	}
	if code == "" || len(code) > 8192 || !redirectValid(redirectURI) || !pkceValue.MatchString(verifier) {
		return Token{}, ErrInvalidGrant
	}
	return personalToken(ctx, client, cfg, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirectURI}, "code_verifier": {verifier},
	})
}

func RefreshOAuth(ctx context.Context, client *http.Client, cfg OAuthConfig, refreshToken string) (Token, error) {
	if err := ValidateOAuth(cfg); err != nil {
		return Token{}, err
	}
	if refreshToken == "" || len(refreshToken) > maxTokenResponse {
		return Token{}, ErrInvalidGrant
	}
	token, err := personalToken(ctx, client, cfg, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refreshToken},
	})
	if err != nil {
		return Token{}, err
	}
	if token.RefreshToken == "" {
		token.RefreshToken = refreshToken
	}
	return token, nil
}

func personalToken(ctx context.Context, client *http.Client, cfg OAuthConfig, values url.Values) (Token, error) {
	method := authMethod(cfg)
	if method != ClientAuthBasic {
		values.Set("client_id", cfg.ClientID)
	}
	if method == ClientAuthPost {
		values.Set("client_secret", cfg.ClientSecret)
	}
	if cfg.Resource != "" {
		values.Set("resource", cfg.Resource)
	}
	return tokenRequest(ctx, client, cfg.TokenURL, values, func(req *http.Request) {
		if method == ClientAuthBasic {
			// RFC 6749 encodes each component before building the Basic credentials.
			req.SetBasicAuth(url.QueryEscape(cfg.ClientID), url.QueryEscape(cfg.ClientSecret))
		}
	}, "")
}

type tokenWire struct {
	AccessToken     string          `json:"access_token"`
	RefreshToken    string          `json:"refresh_token"`
	Type            string          `json:"token_type"`
	IssuedTokenType string          `json:"issued_token_type"`
	Scope           string          `json:"scope"`
	ExpiresIn       json.RawMessage `json:"expires_in"`
	Error           string          `json:"error"`
}

func tokenRequest(ctx context.Context, client *http.Client, endpoint string, fields url.Values,
	setAuth func(*http.Request), issuedTokenType string,
) (Token, error) {
	if client == nil {
		return Token{}, ErrTokenRequest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(fields.Encode()))
	if err != nil {
		return Token{}, ErrTokenRequest
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if setAuth != nil {
		setAuth(req)
	}
	// Preserve the caller's transport and egress policy, while bounding this grant exchange and
	// preventing 307/308 from forwarding its credentials to another endpoint.
	tokenClient := *client
	tokenClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if tokenClient.Timeout <= 0 || tokenClient.Timeout > defaultTimeout {
		tokenClient.Timeout = defaultTimeout
	}
	resp, err := tokenClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Token{}, errors.Join(ErrTokenRequest, ctx.Err())
		}
		return Token{}, ErrTokenRequest
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Token{}, ErrTokenRejected
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenResponse+1))
	if err != nil || len(body) > maxTokenResponse {
		return Token{}, ErrInvalidToken
	}
	var wire tokenWire
	decodeErr := json.Unmarshal(body, &wire)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if decodeErr == nil && wire.Error == "invalid_grant" {
			return Token{}, ErrInvalidGrant
		}
		return Token{}, fmt.Errorf("%w: HTTP %d", ErrTokenRejected, resp.StatusCode)
	}
	if decodeErr != nil || wire.Error != "" || !strings.EqualFold(wire.Type, "Bearer") ||
		ValidateBearer(wire.AccessToken) != nil || issuedTokenType != "" && wire.IssuedTokenType != issuedTokenType ||
		wire.Scope != "" && !validScopes(strings.Split(wire.Scope, " ")) {
		return Token{}, ErrInvalidToken
	}
	expiresAt, err := tokenExpiry(wire.ExpiresIn)
	if err != nil {
		return Token{}, err
	}
	return Token{AccessToken: wire.AccessToken, RefreshToken: wire.RefreshToken, Scope: wire.Scope, ExpiresAt: expiresAt}, nil
}

func tokenExpiry(value json.RawMessage) (time.Time, error) {
	if len(value) == 0 {
		return time.Time{}, nil
	}
	raw := string(value)
	if strings.HasPrefix(raw, `"`) && json.Unmarshal(value, &raw) != nil {
		return time.Time{}, ErrInvalidToken
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || seconds <= 0 || seconds > int64(maxOAuthExpiry/time.Second) {
		return time.Time{}, ErrInvalidToken
	}
	return time.Now().UTC().Add(time.Duration(seconds) * time.Second), nil
}
