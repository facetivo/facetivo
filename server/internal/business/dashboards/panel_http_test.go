package dashboards

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanelEndpointsRejectTheOtherQueryShape(t *testing.T) {
	handler := NewHandler(nil) // Validation must finish before any request can reach execution.
	for _, test := range []struct {
		name string
		run  http.HandlerFunc
		body string
		want string
	}{
		{"structured read", handler.AskPanel, `{"panel":{"sql":"SELECT id FROM orders"}}`, "panel.sql"},
		{"structured compare", handler.ComparePanel, `{"panel":{"sql":"SELECT id FROM orders"},"compare":{"kinds":["previous"]}}`, "panel.sql"},
		{"mixed structured compare", handler.ComparePanel, `{"panel":{"sql":"SELECT id FROM orders","dataset":"orders","question":{}}}`, "panel.sql"},
		{"SQL compare rejects a dataset", handler.CompareSQLPanel, `{"panel":{"sql":"SELECT id FROM orders","dataset":"orders"}}`, "unknown field"},
		{"SQL compare rejects a question", handler.CompareSQLPanel, `{"panel":{"question":{}}}`, "unknown field"},
		{"SQL compare requires SQL", handler.CompareSQLPanel, `{"panel":{"sql":" "}}`, "panel.sql"},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			test.run(response, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(test.body)))
			if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), test.want) {
				t.Fatalf("expected a validation error mentioning %q, got %d %s", test.want, response.Code, response.Body)
			}
		})
	}
}
