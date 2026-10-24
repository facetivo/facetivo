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
		{"标题：VPC 流量分析。", "VPC 流量分析"},
		{"two lines\nand a second", "two lines"},
		{"  spaced  ", "spaced"},
		{strings.Repeat("长", 80), strings.Repeat("长", 60)},
		{"“中文引号”", "中文引号"},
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
