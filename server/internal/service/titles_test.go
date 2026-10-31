package service

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestTidyTitle(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Quarterly revenue review", "Quarterly revenue review"},
		{"\"Quarterly revenue review\"", "Quarterly revenue review"},
		{"Title: Weekly cost report.", "Weekly cost report"},
		{"\u6807\u9898：VPC \u6d41\u91cf\u5206\u6790。", "VPC \u6d41\u91cf\u5206\u6790"},
		{"two lines\nand a second", "two lines"},
		{"  spaced  ", "spaced"},
		{strings.Repeat("\u957f", 80), strings.Repeat("\u957f", 60)},
		{"“\u4e2d\u6587\u5f15\u53f7”", "\u4e2d\u6587\u5f15\u53f7"},
	}
	for _, tc := range cases {
		if got := tidyTitle(tc.in); got != tc.want {
			t.Errorf("tidyTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Only a thread that still carries the name it was opened with is renamed: the placeholder, or the
// agent's own name. Anything else is a title somebody chose.
func TestUntitled(t *testing.T) {
	if !untitled(&domain.Conversation{Title: defaultConversationTitle}) {
		t.Fatal("the placeholder is not treated as untitled")
	}
	if !untitled(&domain.Conversation{Title: "Smoke Agent", AgentName: "Smoke Agent"}) {
		t.Fatal("an agent's own name is not treated as untitled")
	}
	if untitled(&domain.Conversation{Title: "Smoke Agent v2", AgentName: "Smoke Agent"}) {
		t.Fatal("a title that differs from the agent name was treated as untitled")
	}
	if untitled(&domain.Conversation{Title: "Quarterly revenue"}) {
		t.Fatal("a person's title was treated as untitled")
	}
}
