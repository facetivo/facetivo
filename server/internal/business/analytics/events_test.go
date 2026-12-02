package analytics

import (
	"strings"
	"testing"
)

// An entity is a word from a closed list the client picks from — never a path, never a value out of
// a text box — so anything that is not one is refused rather than stored.
func TestAnEntityIsAWordNotAPath(t *testing.T) {
	cases := map[string]string{
		"dataset":               "dataset",
		"conversation":          "conversation",
		"  team_member  ":       "team_member",
		"":                      "",
		"/s/me/datasets":        "",
		"dataset?q=营收":          "",
		"Dataset":               "",
		"data-set":              "",
		strings.Repeat("a", 41): "",
	}
	for raw, want := range cases {
		if got := normaliseEntity(raw); got != want {
			t.Errorf("normaliseEntity(%q) = %q, want %q", raw, got, want)
		}
	}
}
