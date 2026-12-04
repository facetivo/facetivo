package webhook_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/connectors/im"
	"github.com/facetivo/facetivo/server/internal/business/connectors/webhook"
)

func TestWebhookDeliveryReceipts(t *testing.T) {
	for _, kind := range []string{"custom", "wecom"} {
		t.Run(kind, func(t *testing.T) {
			send := func(s *httptest.Server) error {
				if kind == "wecom" {
					return im.SendWebhookRequest(context.Background(), s.Client(), s.URL, "message")
				}
				return webhook.Send(context.Background(), s.Client(), webhook.Credential{URL: s.URL}, webhook.Payload{Content: "message"})
			}
			for _, test := range []struct {
				name    string
				status  int
				unknown bool
			}{
				{"closed after reading the POST", 0, true}, {"accepted then gateway failed", 502, true}, {"explicit refusal", 403, false},
			} {
				t.Run(test.name, func(t *testing.T) {
					s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						_, _ = io.Copy(io.Discard, r.Body)
						if test.status == 0 {
							c, _, err := w.(http.Hijacker).Hijack()
							if err != nil {
								t.Error(err)
								return
							}
							c.Close()
							return
						}
						w.WriteHeader(test.status)
					}))
					defer s.Close()
					err := send(s)
					var rejected webhook.Rejection
					if err == nil || errors.Is(err, webhook.ErrUnconfirmed) != test.unknown || errors.As(err, &rejected) == test.unknown {
						t.Fatalf("incorrect delivery receipt: %v", err)
					}
				})
			}
			if kind == "wecom" {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "{}") }))
				defer s.Close()
				if err := send(s); !errors.Is(err, webhook.ErrUnconfirmed) {
					t.Fatalf("missing WeCom receipt: %v", err)
				}
			}
		})
	}
}
