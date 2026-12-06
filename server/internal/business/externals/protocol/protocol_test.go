package protocol

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func testTLS(t *testing.T, handler http.Handler) (*Client, *httptest.Server, *x509.CertPool) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewClient([]string{endpoint.Host})
	if err != nil {
		t.Fatal(err)
	}
	return client, server, roots
}

func TestTransportRequiresApprovedHTTPSAndDoesNotFollowRedirects(t *testing.T) {
	var calls atomic.Int64
	allowed, ref, roots := testTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/redirect":
			w.Header().Set("Location", "/not-called")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/large":
			_, _ = w.Write([]byte(strings.Repeat("x", maxResponse+1)))
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	blocked, err := NewClient(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{ref.URL, "http://example.com", "https://example.com:444", "https://user@example.com", "https://[::1]", "https://localhost"} {
		if !errors.Is(blocked.ValidateURL(address), ErrDestination) {
			t.Errorf("unapproved URL passed validation: %s", address)
		}
	}
	blocked.resolve = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("127.0.0.1")}, nil
	}
	if !errors.Is(blocked.ValidateURL("https://example.com:8443"), ErrDestination) {
		t.Fatal("unapproved port passed validation")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if _, err := blocked.Do(req, Auth{}); !errors.Is(err, ErrDestination) {
		t.Fatalf("unsafe DNS answer was not blocked: %v", err)
	}
	op := Operation{ID: "redirect", Method: http.MethodGet, Path: "/redirect"}
	_, err = allowed.Invoke(t.Context(), ref.URL, op, nil, Auth{RootCAs: roots})
	var status *HTTPError
	if !errors.As(err, &status) || status.StatusCode != 307 || calls.Load() != 1 {
		t.Fatalf("redirect followed or not understood: %v, requests = %d", err, calls.Load())
	}
	op.Path = "/large"
	if _, err := allowed.Invoke(t.Context(), ref.URL, op, nil, Auth{RootCAs: roots}); !errors.Is(err, ErrResponseSize) {
		t.Fatalf("oversized response was not rejected: %v", err)
	}
}

const openAPIFixture = `
openapi: 3.1.1
info:
  title: Reports
  version: '1'
servers:
  - url: https://ignored.example.org
security:
  - bearer: []
paths:
  /reports/{name}:
    parameters:
      - $ref: '#/components/parameters/ReportName'
    get:
      operationId: getReport
      summary: Read a report
      parameters:
        - name: columns
          in: query
          schema: {type: array, items: {type: string}}
    post:
      operationId: publishReport
      security:
        - mutual: []
          delegated: [report:write]
        - bearer: []
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Report'}
components:
  parameters:
    ReportName:
      name: name
      in: path
      required: true
      schema: {type: string}
  schemas:
    Report:
      type: object
      properties: {message: {type: string}}
  securitySchemes:
    bearer: {type: http, scheme: bearer}
    mutual: {type: mutualTLS}
    delegated:
      type: oauth2
      flows:
        authorizationCode:
          authorizationUrl: https://login.example.org/authorize
          tokenUrl: https://login.example.org/token
          scopes: {report:write: Publish reports}
`

func TestOpenAPIImportAndInvokeUsesApprovedOperation(t *testing.T) {
	operations, err := ParseOpenAPI([]byte(openAPIFixture))
	if err != nil || len(operations) != 2 {
		t.Fatalf("parsed %d operations, %v", len(operations), err)
	}
	get, post := operations[0], operations[1]
	if get.ID != "getReport" || !get.ReadOnly || len(get.Security) != 1 || get.SecuritySchemes["bearer"].Scheme != "bearer" ||
		post.ReadOnly || len(post.Security) != 2 || post.Security[0]["delegated"][0] != "report:write" ||
		post.SecuritySchemes["mutual"].Type != "mutualTLS" || post.SecuritySchemes["delegated"].Flows["authorizationCode"].TokenURL == "" ||
		!strings.Contains(string(post.InputSchema), `"message":{"type":"string"}`) {
		t.Fatalf("operation or auth metadata lost: %+v, %+v", get, post)
	}
	var calls atomic.Int64
	client, ref, roots := testTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.EscapedPath() != "/workspace/reports/Revenue%20APAC" || r.Header.Get("Authorization") != "Bearer test-token" || r.Method != http.MethodGet ||
			strings.Join(r.URL.Query()["columns"], ",") != "total,date" {
			t.Errorf("unexpected approved request: %s %s", r.Method, r.URL.EscapedPath())
		}
		_, _ = fmt.Fprint(w, `{"rows":4}`)
	}))
	auth := Auth{BearerToken: "test-token", RootCAs: roots}
	args := json.RawMessage(`{"path":{"name":"Revenue APAC"},"query":{"columns":["total","date"]}}`)
	answer, err := client.Invoke(t.Context(), ref.URL+"/workspace", get, args, auth)
	if err != nil || string(answer) != `{"rows":4}` {
		t.Fatalf("request response %s %v", answer, err)
	}
	for _, raw := range []string{
		`{"path":{"name":"a/foo"}}`, `{"path":{"name":"%2E%2E"}}`, `{"path":{"name":".."}}`,
		`{"path":{"name":"ok"},"url":"https://disallowed.example"}`, `{"path":{"name":"ok"},"headers":{"authorization":"Bearer secret"}}`,
	} {
		if _, err := client.Invoke(t.Context(), ref.URL, get, json.RawMessage(raw), auth); err == nil {
			t.Errorf("unexpectedly allowed argument shape: %s", raw)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("invalid arguments reached the endpoint")
	}
	if _, err := ParseOpenAPI([]byte(strings.Replace(openAPIFixture, "#/components/parameters/ReportName", "https://ignored.example/parameter", 1))); err == nil {
		t.Fatal("remote references were accepted")
	}
}

func TestOpenAPIRefusesUnstablePathsBeforeSending(t *testing.T) {
	var calls atomic.Int64
	client, server, roots := testTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.EscapedPath() != "/team%20space/v1/reports/%E5%91%A8%E6%8A%A5" {
			t.Errorf("request escaped the configured base or changed its path: %s", r.URL.EscapedPath())
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	op := Operation{ID: "getReport", Method: http.MethodGet, Path: "/reports/{name}",
		Parameters: []Parameter{{Name: "name", In: "path", Required: true}}}
	args := json.RawMessage(`{"path":{"name":"周报"}}`)
	auth := Auth{RootCAs: roots}
	for _, suffix := range []string{
		"/api?token=fixture", "/api?", "/api#fragment", "/api#", "/api/../v1", "/api/./v1", "/api//v1",
		"/api/%2e%2e/v1", "/api/%252e%252e/v1", "/api%2fv1", "/api%5cv1", "/api/.;v/v1", "/api/%20%2e%2e/v1",
	} {
		endpoint := server.URL + suffix
		if err := client.ValidateOpenAPIEndpoint(endpoint); err == nil {
			t.Errorf("accepted unsafe configured base %q", suffix)
		}
		if _, err := client.Invoke(t.Context(), endpoint, op, args, auth); err == nil {
			t.Errorf("invoked URL with unsafe configured base %q", suffix)
		}
	}
	for _, path := range []string{"//example.org/path", "/reports/../{name}", "/reports/%2e%2e/{name}", "/reports/..;matrix/{name}"} {
		invalid := op
		invalid.Path = path
		if checkTemplatePath(path) == nil {
			t.Errorf("accepted unsafe OpenAPI template %q", path)
		}
		if _, err := client.Invoke(t.Context(), server.URL+"/v1", invalid, args, auth); err == nil {
			t.Errorf("invoked unsafe OpenAPI template %q", path)
		}
	}
	for _, pathArg := range []string{".", "..", " .. ", "x/y", `x\y`, "%2e%2e", "%252e%252e", "..;x", "one?path=two", "#anchor"} {
		data, _ := json.Marshal(map[string]any{"path": map[string]string{"name": pathArg}})
		if _, err := client.Invoke(t.Context(), server.URL+"/v1", op, data, auth); err == nil {
			t.Errorf("invoked unsafe path argument %q", pathArg)
		}
	}
	partial := op
	partial.Path = "/reports/{prefix}{name}"
	partial.Parameters = append([]Parameter{{Name: "prefix", In: "path", Required: true}}, partial.Parameters...)
	if _, err := client.Invoke(t.Context(), server.URL+"/v1", partial, json.RawMessage(`{"path":{"name":"weekly"}}`), auth); err == nil {
		t.Error("an unresolved template parameter reached invocation")
	}
	if calls.Load() != 0 {
		t.Fatal("rejected endpoint, template, or argument reached the server")
	}
	endpoint := server.URL + "/team%20space/v1/"
	if err := client.ValidateOpenAPIEndpoint(endpoint); err != nil {
		t.Fatalf("rejected canonical base: %v", err)
	}
	if _, err := client.Invoke(t.Context(), endpoint, op, args, auth); err != nil || calls.Load() != 1 {
		t.Fatalf("canonical operation failed: %v", err)
	}
}

type failedResponseReader struct{}

func (failedResponseReader) Read([]byte) (int, error) {
	return 0, &url.Error{Op: "read", URL: "https://example.org/?token=fixture-secret", Err: io.ErrUnexpectedEOF}
}

func TestTransportErrorsDoNotIncludeCredentialURLs(t *testing.T) {
	client, err := NewClient(nil)
	if err != nil {
		t.Fatal(err)
	}
	client.resolve = func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, &url.Error{Op: "resolve", URL: "https://example.org/?token=fixture-secret", Err: errors.New("fixture-secret")}
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.org/?token=fixture-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(request, Auth{}); err != errRequest {
		t.Fatalf("transport must return a safe error: %v", err)
	}
	body := boundedBody{ReadCloser: io.NopCloser(failedResponseReader{}), remaining: maxResponse}
	if _, err := io.ReadAll(&body); err != errResponseRead {
		t.Fatalf("response read must return a safe error: %v", err)
	}
}

func TestMCPDiscoveryAndServerSentToolResult(t *testing.T) {
	var invocations, shutdown atomic.Int64
	client, ref, roots := testTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("request did not use configured MCP target and authorization")
		}
		if r.Method == http.MethodDelete {
			if r.Header.Get("Mcp-Session-Id") == "fixture-session" && r.Header.Get("MCP-Protocol-Version") == currentMCPVersion {
				shutdown.Add(1)
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != http.MethodPost || !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			t.Error("invalid Streamable HTTP request")
		}
		var rpc struct {
			Method string          `json:"method"`
			ID     int             `json:"id"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if rpc.Method != "initialize" && (r.Header.Get("MCP-Session-Id") != "fixture-session" || r.Header.Get("MCP-Protocol-Version") != currentMCPVersion) {
			t.Error("session and version headers were not carried through")
		}
		w.Header().Set("Content-Type", "application/json")
		switch rpc.Method {
		case "initialize":
			w.Header().Set("MCP-Session-Id", "fixture-session")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":%q,"capabilities":{"tools":{}}}}`, rpc.ID, currentMCPVersion)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			if len(rpc.Params) == 0 {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"prepare","inputSchema":{"type":"object"},"annotations":{"readOnlyHint":true}}],"nextCursor":"next"}}`, rpc.ID)
			} else {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"report","inputSchema":{"type":"object"}}]}}`, rpc.ID)
			}
		case "tools/call":
			invocations.Add(1)
			if string(rpc.Params) != `{"name":"report","arguments":{"topic":"sales"}}` {
				t.Error("unexpected MCP call arguments")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/message\"}\n\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"Done\"}]}}\n\n", rpc.ID)
		default:
			t.Errorf("unexpected MCP method %s", rpc.Method)
			w.WriteHeader(404)
		}
	}))
	auth := Auth{BearerToken: "test-token", RootCAs: roots}
	operations, err := client.DiscoverMCP(t.Context(), ref.URL+"/mcp", auth)
	if err != nil || len(operations) != 2 || operations[0].ReadOnly || operations[1].ID != "report" {
		t.Fatalf("MCP discovery: %+v %v", operations, err)
	}
	answer, err := client.Invoke(t.Context(), ref.URL+"/mcp", operations[1], json.RawMessage(`{"topic":"sales"}`), auth)
	if err != nil || !strings.Contains(string(answer), "Done") || invocations.Load() != 1 || shutdown.Load() != 2 {
		t.Fatalf("MCP result did not follow session lifecycle: %s, %v, calls %d, shutdowns %d", answer, err, invocations.Load(), shutdown.Load())
	}
}

func TestMCPOAuthDiscoveryAndAudience(t *testing.T) {
	client, ref, roots := testTLS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := "https://" + r.Host
		switch r.URL.Path {
		case "/reports/mcp":
			w.Header().Set("WWW-Authenticate", `Basic realm="a, b", Bearer resource_metadata="`+origin+`/metadata", scope="report:read"`)
			w.WriteHeader(http.StatusUnauthorized)
		case "/metadata", "/.well-known/oauth-protected-resource/reports/mcp":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q],"scopes_supported":["report:write"]}`, origin+"/reports/mcp", origin+"/tenant")
		case "/.well-known/openid-configuration/tenant":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"code_challenge_methods_supported":["S256"],"token_endpoint_auth_methods_supported":["none"]}`,
				origin+"/tenant", origin+"/auth", origin+"/token")
		case "/mismatch":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, origin, origin+"/tenant")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	metadata, err := client.DiscoverOAuth(t.Context(), ref.URL+"/reports/mcp", nil, roots)
	if err != nil || metadata.Resource != ref.URL+"/reports/mcp" || metadata.Issuer != ref.URL+"/tenant" || metadata.TokenURL != ref.URL+"/token" ||
		strings.Join(metadata.Scopes, " ") != "report:read" || len(metadata.TokenEndpointAuthMethods) != 1 {
		t.Fatalf("incorrect OAuth metadata: %+v %v", metadata, err)
	}
	metadata, err = client.DiscoverOAuth(t.Context(), ref.URL+"/reports/mcp", &HTTPError{StatusCode: 401}, roots)
	if err != nil || strings.Join(metadata.Scopes, " ") != "report:write" {
		t.Fatalf("well-known fallback did not discover supported scopes: %+v %v", metadata, err)
	}
	challenges := []string{`Bearer resource_metadata="` + ref.URL + `/mismatch"`, `Bearer resource_metadata="https://elsewhere.example/metadata"`}
	for _, challenge := range challenges {
		if _, err := client.DiscoverOAuth(t.Context(), ref.URL+"/reports/mcp", &HTTPError{StatusCode: 401, WWWAuthenticate: challenge}, roots); err == nil {
			t.Error("accepted OAuth metadata unaffiliated with the configured resource")
		}
	}
}
