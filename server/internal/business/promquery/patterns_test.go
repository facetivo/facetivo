package promquery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestMetricDiscoveryPagesOnlyMatchingNames(t *testing.T) {
	input := []string{"http_other", "private_requests_000", "", "http_requests_000"}
	for i := 104; i >= 0; i-- {
		input = append(input, fmt.Sprintf("http_requests_%03d", i))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("limit") {
			t.Error("the label endpoint must return candidates beyond the first page")
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": input})
	}))
	defer server.Close()
	client := newClient()
	connection := Connection{BaseURL: server.URL, Auth: Auth{Mode: authNone}}
	cursor, count := "", 0
	for _, size := range []int{50, 50, 5} {
		page, err := client.metrics(t.Context(), connection, Credentials{}, "requests", cursor, "http_.*")
		if err != nil || len(page.Names) != size {
			t.Fatalf("page after %q: %d names, %v", cursor, len(page.Names), err)
		}
		for _, name := range page.Names {
			if want := fmt.Sprintf("http_requests_%03d", count); name != want {
				t.Fatalf("position %d = %q, want %q", count, name, want)
			}
			count++
		}
		cursor = page.NextCursor
		if page.Truncated != (size == 50) || (size == 50 && cursor != page.Names[size-1]) || (size < 50 && cursor != "") {
			t.Fatalf("unexpected continuation: %q, truncated %t", cursor, page.Truncated)
		}
	}
}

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
	result, err := client.metrics(t.Context(), connection, Credentials{}, "requests", "", "http_.*", "rpc_.*")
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
