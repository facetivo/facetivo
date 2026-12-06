package credential

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBasicAndBearer(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://api.example.test", nil)
	if err := ApplyBasic(req, "alice", "a : password"); err != nil {
		t.Fatal(err)
	}
	if user, secret, ok := req.BasicAuth(); !ok || user != "alice" || secret != "a : password" {
		t.Fatal("Basic credentials not installed")
	}
	if err := ApplyBasic(req, "al:ice", "a"); err == nil {
		t.Fatal("colon in username accepted")
	}
	if err := ApplyBearer(req, "a.b-restricted_token+="); err != nil ||
		req.Header.Get("Authorization") != "Bearer a.b-restricted_token+=" {
		t.Fatal("Bearer credential not installed")
	}
	for _, token := range []string{"foo bar", "foo\r\nbar", "foo%bar", "bar=baz", ""} {
		if ValidateBearer(token) == nil {
			t.Fatal("invalid Bearer syntax accepted")
		}
	}
}

func TestPersonalOAuthAuthorizationExchangeAndRefresh(t *testing.T) {
	const callback = "https://facetivo.example.test/api/workbench/external-oauth/callback"
	const state = "state-OAAzJiYjRnYXRp"
	var calls atomic.Int32
	var verifier string
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		if err := req.ParseForm(); err != nil {
			t.Error(err)
		}
		clientID, secret, basic := req.BasicAuth()
		if !basic || clientID != url.QueryEscape("client+namespace") || secret != url.QueryEscape("a secret:%") {
			t.Error("confidential OAuth credentials did not use RFC 6749 Basic encoding")
		}
		if req.Form.Get("resource") != "https://external.example.test/mcp" || req.Form.Has("client_secret") {
			t.Error("expected bound resource and no secret in form")
		}
		rw.Header().Set("Content-Type", "application/json")
		switch req.Form.Get("grant_type") {
		case "authorization_code":
			if req.Form.Get("code_verifier") != verifier || req.Form.Get("redirect_uri") != callback || req.Form.Get("code") != "grant-code" {
				t.Error("authorization-code form omitted parameters")
			}
			io.WriteString(rw, `{"access_token":"authenticated-token","token_type":"Bearer","refresh_token":"refresh-me","scope":"read reports","expires_in":3600}`)
		case "refresh_token":
			if req.Form.Get("refresh_token") != "refresh-me" {
				t.Error("unexpected refresh token")
			}
			io.WriteString(rw, `{"access_token":"rotated-token","token_type":"bearer","expires_in":"240"}`)
		default:
			t.Error("wrong grant")
			rw.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer issuer.Close()
	cfg := OAuthConfig{AuthorizationURL: issuer.URL + "/authorize?scope=old&state=old&prompt=consent&client_secret=discard",
		TokenURL: issuer.URL + "/token", ClientID: "client+namespace", ClientSecret: "a secret:%",
		Scopes: []string{"read", "reports"}, Resource: "https://external.example.test/mcp"}

	authorization, verifier, err := StartOAuth(cfg, state, callback)
	if err != nil {
		t.Fatal(err)
	}
	other, second, err := StartOAuth(cfg, state, callback)
	if err != nil || other == authorization || second == verifier {
		t.Fatal("PKCE verifier not renewed")
	}
	authURL, err := url.Parse(authorization)
	if err != nil {
		t.Fatal(err)
	}
	query := authURL.Query()
	s256 := sha256.Sum256([]byte(verifier))
	for key, wanted := range map[string]string{
		"prompt": "consent", "redirect_uri": callback, "state": state, "resource": cfg.Resource, "scope": "read reports",
		"client_id": cfg.ClientID, "response_type": "code", "code_challenge_method": "S256",
		"code_challenge": base64.RawURLEncoding.EncodeToString(s256[:]),
	} {
		if query.Get(key) != wanted {
			t.Errorf("missing authorization parameter %s", key)
		}
	}
	if query.Has("client_secret") || strings.Contains(authorization, verifier) {
		t.Fatal("secret or verifier exposed to the browser")
	}

	grant, err := ExchangeCode(context.Background(), issuer.Client(), cfg, "grant-code", callback, verifier)
	if err != nil || grant.AccessToken != "authenticated-token" || grant.RefreshToken != "refresh-me" ||
		grant.Scope != "read reports" || time.Until(grant.ExpiresAt) < 59*time.Minute {
		t.Fatal("authorization code did not produce the expected credentials", err)
	}
	refreshed, err := RefreshOAuth(context.Background(), issuer.Client(), cfg, grant.RefreshToken)
	if err != nil || refreshed.AccessToken != "rotated-token" || refreshed.RefreshToken != "refresh-me" || time.Until(refreshed.ExpiresAt) < 3*time.Minute {
		t.Fatal("refresh did not preserve the previous token when a replacement was absent", err)
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected token request count")
	}
}

func TestTokenRedirectAndErrorsDoNotExposeCredentials(t *testing.T) {
	var reached atomic.Bool
	destination := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		reached.Store(true)
	}))
	defer destination.Close()
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/redirect":
			http.Redirect(rw, req, destination.URL, http.StatusTemporaryRedirect)
		case "/reject":
			rw.WriteHeader(http.StatusBadRequest)
			io.WriteString(rw, `{"error":"invalid_grant","error_description":"secret-in-response"}`)
		case "/invalid":
			io.WriteString(rw, `{"access_token":"secret-a","token_type":"MAC"}`)
		case "/huge":
			io.WriteString(rw, strings.Repeat("x", maxTokenResponse+1))
		default:
			rw.WriteHeader(http.StatusForbidden)
			io.WriteString(rw, `{"error":"secret-in-response"}`)
		}
	}))
	defer issuer.Close()
	for path, wanted := range map[string]error{
		"/redirect": ErrTokenRejected,
		"/reject":   ErrInvalidGrant,
		"/invalid":  ErrInvalidToken,
		"/huge":     ErrInvalidToken,
		"/other":    ErrTokenRejected,
	} {
		cfg := OAuthConfig{AuthorizationURL: issuer.URL + "/auth", TokenURL: issuer.URL + path, ClientID: "fixture"}
		_, err := RefreshOAuth(context.Background(), issuer.Client(), cfg, "secret-refresh")
		if !errors.Is(err, wanted) || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), issuer.URL) {
			t.Fatalf("unexpected token error for %s: %v", path, err)
		}
	}
	if reached.Load() {
		t.Fatal("followed a credential redirect")
	}
}

func TestMutualTLSWithPinnedCustomCA(t *testing.T) {
	ca, caKey, caPEM, _ := generateCertificate(t, nil, nil, true, 1)
	_, _, serverPEM, serverKey := generateCertificate(t, ca, caKey, false, 2)
	_, _, clientPEM, clientKey := generateCertificate(t, ca, caKey, false, 3)
	cert, roots, err := ParseMTLS(clientPEM, clientKey, caPEM)
	if err != nil || cert == nil || roots == nil {
		t.Fatal("mTLS configuration did not parse", err)
	}
	if ValidateMTLS(clientPEM, serverKey, caPEM) == nil || ValidateMTLS(clientPEM, clientKey, serverPEM) == nil ||
		ValidateMTLS(clientPEM+"secret", clientKey, caPEM) == nil {
		t.Fatal("an invalid certificate bundle or conflicting key was accepted")
	}
	serverCert, err := tls.X509KeyPair([]byte(serverPEM), []byte(serverKey))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) != 1 || r.TLS.PeerCertificates[0].SerialNumber.Int64() != 3 {
			t.Error("expected the configured mTLS client identity")
		}
		rw.WriteHeader(http.StatusNoContent)
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{serverCert}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert}
	server.StartTLS()
	defer server.Close()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: roots, Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12,
	}}}
	res, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("mTLS status %d", res.StatusCode)
	}
}

func generateCertificate(t *testing.T, parent *x509.Certificate, parentKey *ecdsa.PrivateKey, authority bool, serial int64) (*x509.Certificate, *ecdsa.PrivateKey, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(serial), Subject: pkix.Name{CommonName: "External fixture"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: authority,
		BasicConstraintsValid: true, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
	}
	if authority {
		cert.KeyUsage |= x509.KeyUsageCertSign
		cert.ExtKeyUsage = nil
		parent = cert
		parentKey = key
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return parsed, key, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))
}

func TestWorkloadIdentityExchangeAndEntra(t *testing.T) {
	const projectedAudience = "external-federation"
	const resource = "https://reporting.example.test"
	file := filepath.Join(t.TempDir(), "token")
	writeAssertion := func(audiences []string, expires time.Time) {
		t.Helper()
		audiencesJSON, _ := json.Marshal(audiences)
		token := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256"}`)) + "." +
			base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, `{"aud":%s,"exp":%d}`, audiencesJSON, expires.Unix())) +
			"." + base64.RawURLEncoding.EncodeToString([]byte("signature"))
		if err := os.WriteFile(file, []byte(token), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeAssertion([]string{projectedAudience}, time.Now().Add(10*time.Minute))
	var grants []string
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Error(err)
		}
		grant := req.Form.Get("grant_type")
		grants = append(grants, grant)
		assertion, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		}
		switch grant {
		case "urn:ietf:params:oauth:grant-type:token-exchange":
			if req.Form.Get("audience") != resource || req.Form.Get("subject_token") != string(assertion) ||
				req.Form.Get("subject_token_type") != jwtTokenType || req.Form.Get("requested_token_type") != accessTokenType {
				t.Error("workload STS form is not bound")
			}
			fmt.Fprintf(rw, `{"access_token":"workload-token","token_type":"Bearer","expires_in":600,"issued_token_type":%q}`, accessTokenType)
		case "client_credentials":
			if req.Form.Get("client_assertion") != string(assertion) || req.Form.Get("client_assertion_type") != assertionType ||
				req.Form.Get("scope") != resource+"/.default" || req.Form.Get("client_id") != "registered-client" {
				t.Error("Entra assertion request is not bound")
			}
			io.WriteString(rw, `{"access_token":"entra-token","token_type":"Bearer","expires_in":5400}`)
		}
	}))
	defer issuer.Close()
	source := WorkloadSource{TokenFile: file, AssertionAudience: projectedAudience, Audience: resource,
		TokenURL: issuer.URL + "/token", ResourceEndpoint: resource + "/mcp"}
	first, err := ExchangeWorkload(context.Background(), issuer.Client(), source)
	if err != nil || first.AccessToken != "workload-token" || time.Until(first.ExpiresAt) < 9*time.Minute {
		t.Fatal("STS exchange failed", err)
	}
	source.Mode = WorkloadEntra
	source.ClientID = "registered-client"
	source.Scopes = []string{resource + "/.default"}
	second, err := ExchangeWorkload(context.Background(), issuer.Client(), source)
	if err != nil || second.AccessToken != "entra-token" {
		t.Fatal("Entra assertion exchange failed", err)
	}
	for _, invalid := range [][]string{{"wrong-audience"}, {projectedAudience, "other-audience"}} {
		writeAssertion(invalid, time.Now().Add(time.Minute))
		if _, err := ExchangeWorkload(context.Background(), issuer.Client(), source); !errors.Is(err, ErrWorkloadAssertion) {
			t.Fatal("forwarded an assertion from the wrong audience")
		}
	}
	writeAssertion([]string{projectedAudience}, time.Now().Add(-time.Minute))
	if _, err := ExchangeWorkload(context.Background(), issuer.Client(), source); !errors.Is(err, ErrWorkloadAssertion) {
		t.Fatal("forwarded an expired assertion")
	}
	if !slices.Equal(grants, []string{"urn:ietf:params:oauth:grant-type:token-exchange", "client_credentials"}) {
		t.Fatal("invalid projected JWT made an outbound request")
	}
}
