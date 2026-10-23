package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotModified(t *testing.T) {
	const tag = `"d0c5b1a7"`

	cases := []struct {
		name     string
		incoming string
		want     bool
	}{
		{"no header", "", false},
		{"same tag", `"d0c5b1a7"`, true},
		{"another tag", `"81e0af42"`, false},
		{"a list that contains it", `"81e0af42", "d0c5b1a7"`, true},
		{"star", "*", true},
		{"padding", `  "d0c5b1a7"  `, true},
		{"weak against strong", `W/"d0c5b1a7"`, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/documents/x/body", nil)
			if tc.incoming != "" {
				r.Header.Set("If-None-Match", tc.incoming)
			}
			w := httptest.NewRecorder()

			got := NotModified(w, r, tag)

			if got != tc.want {
				t.Fatalf("answered %v, want %v", got, tc.want)
			}
			if tc.want && w.Code != http.StatusNotModified {
				t.Fatalf("status %d, want 304", w.Code)
			}
			// Either way the response carries what a next request needs to revalidate: a 200 without
			// an ETag is a 200 that will be asked for in full next time.
			if header := w.Header().Get("ETag"); header != tag {
				t.Fatalf("ETag %q, want %q", header, tag)
			}
			if cache := w.Header().Get("Cache-Control"); cache != "private, no-cache" {
				t.Fatalf("Cache-Control %q, want private, no-cache", cache)
			}
			if tc.want && w.Body.Len() != 0 {
				t.Fatalf("a 304 carried %d bytes", w.Body.Len())
			}
		})
	}
}
