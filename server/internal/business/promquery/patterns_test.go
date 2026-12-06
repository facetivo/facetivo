package promquery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestMetricPatternsLimitDiscoveryBeforeAndAfterUpstream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("match[]"); got != `{__name__!="",__name__=~"(?:http_.*)|(?:rpc_.*)",__name__=~".*requests.*"}` {
			t.Errorf("upstream matchers = %q", got)
		}
		// Return out-of-scope names as if this compatible upstream ignored the selectors.
		fmt.Fprint(w, `{"status":"success","data":["http_requests_total","rpc_requests_total","http_duration","internal_requests_total","other_http_requests",""]}`)
	}))
	defer server.Close()
	client := newClient()
	connection := Connection{BaseURL: server.URL, Auth: Auth{Mode: authNone}}
	result, err := client.metrics(t.Context(), connection, Credentials{}, "requests", "http_.*", "rpc_.*")
	if err != nil || !slices.Equal(result.Names, []string{"http_requests_total", "rpc_requests_total"}) {
		t.Fatalf("unrelated metric names reached the catalogue: %+v, %v", result, err)
	}
	if _, err := compileMetricPattern("http)|anything(?:"); err == nil {
		t.Fatal("invalid pattern was accepted")
	}
}

func TestAgentPatternSelectionOverridesWorkspaceDefaults(t *testing.T) {
	all := []MetricPattern{{ID: "api", Default: true}, {ID: "runtime"}}
	tests := []struct {
		name      string
		workspace WorkspacePatterns
		agent     AgentPatterns
		limited   bool
		ids       []string
	}{
		{"all metrics", WorkspacePatterns{Patterns: all}, AgentPatterns{}, false, []string{"api", "runtime"}},
		{"inherit selected", WorkspacePatterns{Patterns: all, Limited: true}, AgentPatterns{}, true, []string{"api"}},
		{"override selected", WorkspacePatterns{Patterns: all, Limited: true}, AgentPatterns{Custom: true, PatternIDs: []string{"runtime"}}, true, []string{"runtime"}},
		{"explicit empty", WorkspacePatterns{Patterns: all}, AgentPatterns{Custom: true}, true, []string{}},
		{"removed pattern", WorkspacePatterns{Patterns: all}, AgentPatterns{Custom: true, PatternIDs: []string{"removed"}}, true, []string{}},
	}
	for _, input := range tests {
		t.Run(input.name, func(t *testing.T) {
			limited, patterns := effectivePatterns(input.workspace, input.agent)
			ids := make([]string, 0, len(patterns))
			for _, pattern := range patterns {
				ids = append(ids, pattern.ID)
			}
			if limited != input.limited || !slices.Equal(input.ids, ids) {
				t.Fatalf("got %v %v, want %v %v", limited, ids, input.limited, input.ids)
			}
		})
	}
}
