package titles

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
	if !Untitled(&domain.Conversation{Title: DefaultConversationTitle}) {
		t.Fatal("the placeholder is not treated as untitled")
	}
	if !Untitled(&domain.Conversation{Title: "Smoke Agent", AgentName: "Smoke Agent"}) {
		t.Fatal("an agent's own name is not treated as untitled")
	}
	if Untitled(&domain.Conversation{Title: "Smoke Agent v2", AgentName: "Smoke Agent"}) {
		t.Fatal("a title that differs from the agent name was treated as untitled")
	}
	if Untitled(&domain.Conversation{Title: "Quarterly revenue"}) {
		t.Fatal("a person's title was treated as untitled")
	}
}

// The name of a thread is what somebody called it: their first line, in one line, short enough
// for a list to show.
func TestATitleIsTheFirstLineOfWhatWasTyped(t *testing.T) {
	cases := []struct{ said, want string }{
		{"Check yesterday's usage", "Check yesterday's usage"},
		{"Check yesterday's usage\nThen break it down by source", "Check yesterday's usage"},
		{"  Multiple   spaces\nSecond line", "Multiple spaces"},
		{"", ""},
		{"   \n  ", ""},
	}
	for _, one := range cases {
		if got := tidyTitle(one.said); got != one.want {
			t.Fatalf("title of %q = %q, want %q", one.said, got, one.want)
		}
	}

	long := strings.Repeat("\u5f88\u957f\u7684\u4e00\u6bb5\u8bdd ", 20)
	if got := []rune(tidyTitle(long)); len(got) > 61 {
		t.Fatalf("a long title was not cut: %d runes", len(got))
	}
}

// A model that thinks before it answers opens with the working-out: the title is the line after it,
// and a reply that never finished thinking is not a title.
func TestATitleSkipsTheWorkingOut(t *testing.T) {
	answer := "<think>\nWe need a short title.\n</think>\n\n物化视图的含义"
	if got := tidyTitle(answer); got != "" && strings.Contains(got, "think") {
		t.Fatalf("the working-out leaked into the title: %q", got)
	}
	if got := tidyTitle(answer); got == "" {
		t.Fatal("a title after the working-out was dropped")
	}
	if got := tidyTitle("<think>still going"); got != "" {
		t.Fatalf("an unfinished thought became a title: %q", got)
	}
}

// A thread is named the moment somebody types, not when the model gets round to answering: the
// placeholder is their own first line, tidied the same way a model's answer would be.
func TestAProvisionalTitleIsTheFirstLine(t *testing.T) {
	cases := []struct{ said, want string }{
		{"Check yesterday's usage\nand today", "Check yesterday's usage"},
		{"  spaced   out  ", "spaced out"},
		{"", ""},
		{"   \n  ", ""},
		{"<think>thinking</think>the real question", "the real question"},
	}
	for _, one := range cases {
		if got := Provisional(one.said); got != one.want {
			t.Fatalf("provisional(%q) = %q, want %q", one.said, got, one.want)
		}
	}
}

// A thread is not named by a picture's address: what somebody typed around the picture is the name.
func TestAPictureReferenceIsNotPartOfATitle(t *testing.T) {
	one := "6f7a1d2c-1111-4b1c-9a10-0c6a2d7e1b40"
	two := "8c2b3e4d-2222-4c2d-8b21-1d7b3e8f2c51"
	if got := Provisional("[[img:" + one + "]]这张是什么颜色？[[img:" + two + "]]这张呢？"); strings.Contains(got, "img:") {
		t.Fatalf("title = %q", got)
	}
	if got := Provisional("[[img:" + one + "]][[img:" + two + "]]"); got != "" {
		t.Fatalf("a message that is only pictures was named %q", got)
	}
}
