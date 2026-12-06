package promquery

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

const (
	fixtureRegion = "us-east-1"
	fixtureKey    = "AKIDEXAMPLE"
	fixtureSecret = "example-secret"
	fixtureToken  = "fixture-session-token"
)

func TestAuthenticationAndRangeRequests(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", fixtureKey)
	t.Setenv("AWS_SECRET_ACCESS_KEY", fixtureSecret)
	t.Setenv("AWS_SESSION_TOKEN", fixtureToken)
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	testCases := []struct {
		name  string
		auth  Auth
		creds Credentials
	}{
		{"anonymous", Auth{Mode: authNone}, Credentials{}},
		{"basic", Auth{Mode: authBasic, Username: "operator"}, Credentials{Password: "proof"}},
		{"bearer", Auth{Mode: authBearer}, Credentials{Token: "proof"}},
		{"static sigv4", Auth{Mode: authSigV4, Region: fixtureRegion, Service: "aps", Credentials: awsStatic},
			Credentials{AccessKeyID: fixtureKey, SecretAccessKey: fixtureSecret, SessionToken: fixtureToken}},
		{"default AWS chain", Auth{Mode: authSigV4, Region: fixtureRegion, Service: "aps", Credentials: awsDefault}, Credentials{}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/workspaces/ws-test/api/v1/query_range" {
					t.Errorf("unexpected method or path: %s %s", r.Method, r.URL.Path)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				switch tc.auth.Mode {
				case authNone:
					if r.Header.Get("Authorization") != "" {
						t.Error("anonymous request had credentials")
					}
				case authBasic:
					user, secret, ok := r.BasicAuth()
					if !ok || user != "operator" || secret != "proof" {
						t.Error("incorrect Basic auth")
					}
				case authBearer:
					if r.Header.Get("Authorization") != "Bearer proof" {
						t.Error("incorrect Bearer auth")
					}
				case authSigV4:
					verifySigV4(t, r, body)
				}
				if !strings.Contains(string(body), "query=sum%28up%29") || !strings.Contains(string(body), "step=60") {
					t.Errorf("unexpected form: %s", body)
				}
				fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"job":"api"},"values":[[55,"3"],[115,"+Inf"]]}]}}`)
			}))
			defer server.Close()
			client := newClient()
			client.http.Transport = server.Client().Transport
			client.now = func() time.Time { return at }
			result, err := client.query(t.Context(), Connection{BaseURL: server.URL + "/workspaces/ws-test", Auth: tc.auth}, tc.creds,
				RunInput{Expression: "sum(up)", Window: Window{
					Start: at.Add(-time.Hour).Format(time.RFC3339), End: at.Format(time.RFC3339), StepSeconds: 60,
				}}, agentSeriesLimit, false)
			if err != nil || result.Type != "matrix" || len(result.Series) != 1 ||
				result.Series[0].Labels["job"] != "api" || result.Series[0].Samples[1].Value != "+Inf" {
				t.Fatalf("unexpected response: %+v %v", result, err)
			}
		})
	}
}

func verifySigV4(t *testing.T, r *http.Request, body []byte) {
	t.Helper()
	scope := "20261206/us-east-1/aps/aws4_request"
	auth := r.Header.Get("Authorization")
	rest, found := strings.CutPrefix(auth, "AWS4-HMAC-SHA256 Credential="+fixtureKey+"/"+scope+", SignedHeaders=")
	signed, signature, ok := strings.Cut(rest, ", Signature=")
	if !found || !ok || r.Header.Get("X-Amz-Security-Token") != fixtureToken || r.Header.Get("X-Amz-Date") != "20261206T100000Z" {
		t.Error("missing or malformed SigV4 headers")
		return
	}
	var headers strings.Builder
	for _, name := range strings.Split(signed, ";") {
		value := r.Header.Get(name)
		switch name {
		case "host":
			value = r.Host
		case "content-length":
			value = strconv.FormatInt(r.ContentLength, 10)
		}
		fmt.Fprintf(&headers, "%s:%s\n", name, strings.Join(strings.Fields(value), " "))
	}
	payload := sha256.Sum256(body)
	if r.Header.Get("X-Amz-Content-Sha256") != hex.EncodeToString(payload[:]) {
		t.Error("incorrect SigV4 payload hash")
	}
	encodedQuery := strings.ReplaceAll(r.URL.Query().Encode(), "+", "%20")
	canonical := strings.Join([]string{r.Method, r.URL.EscapedPath(), encodedQuery, headers.String(), signed, hex.EncodeToString(payload[:])}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	statement := "AWS4-HMAC-SHA256\n20261206T100000Z\n" + scope + "\n" + hex.EncodeToString(digest[:])
	key := []byte("AWS4" + fixtureSecret)
	for _, part := range []string{"20261206", fixtureRegion, "aps", "aws4_request", statement} {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(part))
		key = mac.Sum(nil)
	}
	if signature != hex.EncodeToString(key) {
		t.Error("request did not match the independent SigV4 signature")
	}
}

func TestMetricDiscoverySignedGET(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/workspaces/ws-test/api/v1/label/__name__/values" ||
			r.URL.Query().Get("match[]") != `{__name__!="",__name__=~".*otel\\.test.*"}` {
			t.Errorf("unexpected metric discovery request: %s %s", r.Method, r.URL.String())
		}
		verifySigV4(t, r, nil)
		fmt.Fprint(w, `{"status":"success","data":["otel.test_metric"]}`)
	}))
	defer server.Close()
	client := newClient()
	client.http.Transport = server.Client().Transport
	client.now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC) }
	result, err := client.metrics(t.Context(),
		Connection{BaseURL: server.URL + "/workspaces/ws-test", Auth: Auth{Mode: authSigV4, Region: fixtureRegion, Service: "aps", Credentials: awsStatic}},
		Credentials{AccessKeyID: fixtureKey, SecretAccessKey: fixtureSecret, SessionToken: fixtureToken}, "otel.test", "")
	if err != nil || len(result.Names) != 1 || result.Names[0] != "otel.test_metric" {
		t.Fatalf("unexpected metrics: %+v %v", result, err)
	}
}

func TestConnectionValidation(t *testing.T) {
	auth := Auth{Mode: authSigV4, Region: fixtureRegion, Credentials: awsDefault}
	for _, candidate := range []string{"https://aps-workspaces.us-east-1.amazonaws.com/workspaces/ws-test",
		"https://aps-workspaces.us-east-1.api.aws/workspaces/ws-test"} {
		item, err := validateConnection(ConnectionInput{Name: "AMP", BaseURL: candidate, Auth: auth}, Connection{})
		if err != nil || item.Auth.Service != "aps" {
			t.Fatalf("AWS endpoint rejected: %+v %v", item, err)
		}
	}
	for _, candidate := range []string{"http://aps-workspaces.us-east-1.amazonaws.com", "https://user:pass@example.org",
		"https://aps-workspaces.us-east-1.amazonaws.com.example.org", "https://aps-workspaces.us-east-1.amazonaws.com:9990",
		"https://aps-workspaces.us-west-2.amazonaws.com", "https://aps-workspaces.us-east-1.amazonaws.com/?secret=abc"} {
		if _, err := validateConnection(ConnectionInput{Name: "AMP", BaseURL: candidate, Auth: auth}, Connection{}); err == nil {
			t.Errorf("ineligible server-credential endpoint accepted: %s", candidate)
		}
	}
}

func TestCredentialsAreNotForwardedAcrossRedirects(t *testing.T) {
	redirected := make(chan struct{}, 1)
	dst := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected <- struct{}{}
		w.WriteHeader(http.StatusOK)
	}))
	defer dst.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dst.URL, http.StatusTemporaryRedirect)
	}))
	defer source.Close()
	client := newClient()
	client.http.Transport = source.Client().Transport
	_, err := client.query(t.Context(), Connection{BaseURL: source.URL, Auth: Auth{Mode: authBearer}},
		Credentials{Token: "proof"}, RunInput{Expression: "up"}, agentSeriesLimit, false)
	if err == nil || !strings.Contains(err.Error(), "redirected") || len(redirected) != 0 {
		t.Fatalf("redirect did not stop at the configured endpoint: %v", err)
	}
}

func TestConnectionAudienceDefaultsAndUpdates(t *testing.T) {
	base := ConnectionInput{Name: "Prometheus", BaseURL: "https://example.net", Auth: Auth{Mode: authNone}}
	item, err := validateConnection(base, Connection{})
	if err != nil || item.Restricted {
		t.Fatalf("new connection should be open: %+v %v", item, err)
	}
	restricted := true
	team := "c10b49aa-a4a6-468f-9d7b-5732375d01a8"
	legacy := base
	legacy.GroupIDs = []string{team}
	item, err = validateConnection(legacy, Connection{})
	if err != nil || !item.Restricted || len(item.Grants) != 1 || item.Grants[0].PrincipalType != "group" {
		t.Fatalf("legacy team grant changed: %+v %v", item, err)
	}
	item.ID = team
	edited, err := validateConnection(base, item)
	if err != nil || !edited.Restricted || len(edited.Grants) != 1 {
		t.Fatalf("connection-only edit changed the audience: %+v %v", edited, err)
	}
	base.Restricted = &restricted
	base.Grants = []domain.DatasourceGrant{{PrincipalType: "user", PrincipalID: team}}
	edited, err = validateConnection(base, item)
	if err != nil || !edited.Restricted || len(edited.Grants) != 1 || edited.Grants[0].PrincipalType != "user" {
		t.Fatalf("explicit person grant was not accepted: %+v %v", edited, err)
	}
	restricted = false
	edited, err = validateConnection(base, item)
	if err != nil || edited.Restricted || len(edited.Grants) != 1 {
		t.Fatalf("open track should preserve selections for a future restriction: %+v %v", edited, err)
	}
}
