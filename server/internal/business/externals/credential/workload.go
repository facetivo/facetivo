package credential

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	WorkloadTokenExchange = "token_exchange"
	WorkloadEntra         = "entra"

	accessTokenType = "urn:ietf:params:oauth:token-type:access_token"
	jwtTokenType    = "urn:ietf:params:oauth:token-type:jwt"
	assertionType   = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	maxAssertionTTL = 24 * time.Hour
	maxExchangeTTL  = time.Hour
	maxEntraTTL     = 2 * time.Hour
)

var ErrWorkloadAssertion = errors.New("no current workload assertion is available")

// WorkloadSource comes exclusively from platform deployment configuration. Connectors carry a
// source alias. They cannot change where the projected file is read, where its JWT is sent, or
// which external resource receives the resulting access token.
type WorkloadSource struct {
	TokenFile         string   `json:"tokenFile"`
	TokenURL          string   `json:"tokenUrl"`
	ResourceEndpoint  string   `json:"resourceEndpoint"`
	AssertionAudience string   `json:"assertionAudience"`
	Audience          string   `json:"audience"`
	ClientID          string   `json:"clientId,omitempty"`
	Mode              string   `json:"mode,omitempty"`
	Scopes            []string `json:"scopes,omitempty"`
}

func ValidateWorkloadSource(source WorkloadSource) error {
	if !filepath.IsAbs(source.TokenFile) {
		return errors.New("the projected assertion must use an absolute deployment file path")
	}
	if _, err := endpointURL(source.TokenURL, false); err != nil {
		return errors.New("the workload token endpoint must be HTTPS")
	}
	if _, err := endpointURL(source.ResourceEndpoint, true); err != nil {
		return errors.New("the workload resource endpoint must be HTTPS")
	}
	if !validScopes([]string{source.AssertionAudience}) || !validScopes([]string{source.Audience}) || !validScopes(source.Scopes) {
		return errors.New("enter fixed workload assertion and access-token audiences")
	}
	switch source.Mode {
	case "", WorkloadTokenExchange:
		return nil
	case WorkloadEntra:
		scope := strings.TrimRight(source.Audience, "/") + "/.default"
		if source.ClientID == "" || len(source.Scopes) != 1 || source.Scopes[0] != scope {
			return errors.New("Entra workload identity needs a client ID and the fixed resource .default scope")
		}
		return nil
	default:
		return errors.New("unsupported workload identity mode")
	}
}

func ExchangeWorkload(ctx context.Context, client *http.Client, source WorkloadSource) (Token, error) {
	if err := ValidateWorkloadSource(source); err != nil {
		return Token{}, err
	}
	assertion, err := loadAssertion(source)
	if err != nil {
		return Token{}, err
	}
	fields := url.Values{}
	if len(source.Scopes) > 0 {
		fields.Set("scope", strings.Join(source.Scopes, " "))
	}
	if source.ClientID != "" {
		fields.Set("client_id", source.ClientID)
	}
	issuedType := accessTokenType
	maxTTL := maxExchangeTTL
	if source.Mode == WorkloadEntra {
		fields.Set("grant_type", "client_credentials")
		fields.Set("client_assertion_type", assertionType)
		fields.Set("client_assertion", assertion)
		issuedType = ""
		maxTTL = maxEntraTTL
	} else {
		fields.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
		fields.Set("audience", source.Audience)
		fields.Set("subject_token", assertion)
		fields.Set("subject_token_type", jwtTokenType)
		fields.Set("requested_token_type", accessTokenType)
	}
	token, err := tokenRequest(ctx, client, source.TokenURL, fields, nil, issuedType)
	if err != nil {
		return Token{}, err
	}
	if token.ExpiresAt.IsZero() || token.ExpiresAt.After(time.Now().Add(maxTTL)) {
		return Token{}, ErrInvalidToken
	}
	token.RefreshToken = ""
	return token, nil
}

func loadAssertion(source WorkloadSource) (string, error) {
	stat, err := os.Stat(source.TokenFile)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxTokenResponse {
		return "", ErrWorkloadAssertion
	}
	projected, err := os.Open(source.TokenFile)
	if err != nil {
		return "", ErrWorkloadAssertion
	}
	defer projected.Close()
	fi, err := projected.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxTokenResponse {
		return "", ErrWorkloadAssertion
	}
	body, err := io.ReadAll(io.LimitReader(projected, maxTokenResponse+1))
	if err != nil || len(body) > maxTokenResponse {
		return "", ErrWorkloadAssertion
	}
	assertion := strings.TrimSpace(string(body))
	// Recipient verifies the cryptographic signature. This local check only avoids forwarding a
	// mistaken projection with the wrong audience, an expired token or an unsecured JWS.
	if !assertionMatches(assertion, source.AssertionAudience, time.Now()) {
		return "", ErrWorkloadAssertion
	}
	return assertion, nil
}

func assertionMatches(assertion, audience string, now time.Time) bool {
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return false
	}
	read := func(part string, dst any) bool {
		wire, err := base64.RawURLEncoding.Strict().DecodeString(part)
		return err == nil && json.Unmarshal(wire, dst) == nil
	}
	var header struct {
		Alg string `json:"alg"`
	}
	var claims struct {
		Audience json.RawMessage `json:"aud"`
		Expires  json.Number     `json:"exp"`
	}
	if !read(parts[0], &header) || header.Alg == "" || strings.EqualFold(header.Alg, "none") || !read(parts[1], &claims) {
		return false
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(parts[2]); err != nil {
		return false
	}
	expires, err := strconv.ParseInt(string(claims.Expires), 10, 64)
	if err != nil || expires <= now.Unix() || expires > now.Add(maxAssertionTTL).Unix() {
		return false
	}
	var multiple []string
	if json.Unmarshal(claims.Audience, &multiple) == nil {
		return len(multiple) == 1 && multiple[0] == audience
	}
	var single string
	return json.Unmarshal(claims.Audience, &single) == nil && single == audience
}
