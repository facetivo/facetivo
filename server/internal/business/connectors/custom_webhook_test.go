package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestCustomWebhookURLValidation(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{"https://hooks.example.com/facetivo?token=abc", true},
		{"https://hooks.example.com:443/facetivo", true},
		{"https://8.8.8.8/hook", true},
		{"https://localhost/hook", false},
		{"https://metadata.google.internal/computeMetadata/v1", false},
		{"https://hooks.example.com:8443/hook", false},
		{"https://127.0.0.1/hook", false},
		{"https://192.168.1.1/hook", false},
		{"https://[::ffff:127.0.0.1]/hook", false},
		{"http://hooks.example.com/hook", false},
		{"https://user:secret@hooks.example.com/hook", false},
		{"https://hooks.example.com/hook#fragment", false},
	} {
		if got := validCustomWebhookURL(tc.raw); got != tc.valid {
			t.Errorf("validCustomWebhookURL(%q) = %v, want %v", tc.raw, got, tc.valid)
		}
	}
	for _, raw := range []string{"10.2.3.4", "100.64.0.1", "169.254.169.254", "192.0.2.1", "198.18.0.1", "203.0.113.2", "fc00::1", "fe80::1", "2001:db8::1"} {
		if publicWebhookIP(netip.MustParseAddr(raw)) {
			t.Errorf("private/reserved address %s accepted", raw)
		}
	}
}

func TestCustomWebhookHeaders(t *testing.T) {
	if !validCustomWebhookHeaders(map[string]string{"Authorization": "Bearer my-key", "X-Trace": "hello"}) {
		t.Fatal("valid auth headers rejected")
	}
	for _, key := range []string{"Host", "Content-Type", "Proxy-Authorization", "bad\nname", "Content-Length"} {
		if validCustomWebhookHeaders(map[string]string{key: "value"}) {
			t.Errorf("dangerous header %q accepted", key)
		}
	}
	if validCustomWebhookHeaders(map[string]string{"Authorization": "Bearer secret\r\nHost: internal"}) {
		t.Fatal("header injection accepted")
	}
}

func TestCustomWebhookCredentialChange(t *testing.T) {
	original := customWebhookCredential{URL: "https://one.example.com/hook", Headers: map[string]string{"Authorization": "Bearer old"}}
	if err := updateCustomWebhookCredential(&original, "https://two.example.com/hook", nil); err == nil {
		t.Fatal("URL change carried old Authorization header")
	}
	if original.URL != "https://one.example.com/hook" {
		t.Fatal("failed update modified URL")
	}
	clear := map[string]string{}
	if err := updateCustomWebhookCredential(&original, "https://two.example.com/hook", &clear); err != nil || original.URL != "https://two.example.com/hook" || len(original.Headers) != 0 {
		t.Fatalf("explicit clear failed: %+v, err=%v", original, err)
	}
	old := map[string]string{"Authorization": "Bearer new"}
	if err := updateCustomWebhookCredential(&original, "", &old); err != nil {
		t.Fatal(err)
	}
	if err := updateCustomWebhookCredential(&original, "", nil); err != nil || original.Headers["Authorization"] != "Bearer new" {
		t.Fatal("keeping existing URL should keep headers")
	}
}

func TestCustomWebhookPOSTAndErrorPrivacy(t *testing.T) {
	secret := "test-secret-only"
	status := http.StatusAccepted
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("Authorization") != "Bearer "+secret || r.URL.Query().Get("key") != secret {
			t.Errorf("unexpected webhook request headers: method=%s content-type=%s", r.Method, r.Header.Get("Content-Type"))
		}
		var payload customWebhookPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Event != "scheduled_task.completed" || payload.RunID != "run-1" || payload.Result != "done" {
			t.Errorf("unexpected payload: %+v", payload)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte("do not log " + secret))
	}))
	defer server.Close()
	client := server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	credential := customWebhookCredential{URL: server.URL + "/?key=" + secret, Headers: map[string]string{"Authorization": "Bearer " + secret}}
	payload := customWebhookPayload{Event: "scheduled_task.completed", RunID: "run-1", Result: "done"}
	if err := sendCustomWebhook(context.Background(), client, credential, payload); err != nil {
		t.Fatal(err)
	}
	status = http.StatusFound
	if err := sendCustomWebhook(context.Background(), client, credential, payload); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("unsafe redirect handling: %v", err)
	}
	status = http.StatusUnauthorized
	if err := sendCustomWebhook(context.Background(), client, credential, payload); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("secret leaked in error: %v", err)
	}
}
