package conversations

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A chart is a picture and a copy of the numbers. What a later step needs is what it was called:
// the rows are already in the transcript once, and carrying them again every turn is the context
// this exists to give back.
func TestAChartReachesTheModelAsItsTitle(t *testing.T) {
	fence := "```chart\n" +
		`{"title": "revenue by day", "data": {"columns": ["day"], "rows": [["2026-11-01", 120]]},` + "\n" +
		` "viz": {"type": "line", "x": "day", "y": "revenue"}}` + "\n```"

	for _, want := range []struct {
		name string
		in   string
		out  string
	}{
		{
			name: "prose is left alone",
			in:   "Two lines.\n\nAnd a second paragraph.",
			out:  "Two lines.\n\nAnd a second paragraph.",
		},
		{
			name: "one fence keeps its title",
			in:   "Here is the week.\n\n" + fence + "\n\nIt is up on last week.",
			out:  "Here is the week.\n\n[chart: revenue by day]\n\nIt is up on last week.",
		},
		{
			name: "a fence that never named itself says only that it was there",
			in:   "Look:\n\n```chart\n{\"viz\": {\"type\": \"table\"}}\n```\nDone.",
			out:  "Look:\n\n[chart]\nDone.",
		},
		{
			name: "a row is named by every panel in it",
			in: "```chart\n" +
				`{"row": [{"title": "orders", "viz": {"type": "table"}},` + "\n" +
				` {"title": "revenue", "viz": {"type": "number"}}]}` + "\n```",
			out: "[chart: orders / revenue]",
		},
		{
			name: "a title written per language is read as one",
			in:   "```chart\n{\"title\": {\"zh\": \"每日营收\", \"en\": \"revenue by day\"}, \"viz\": {}}\n```",
			out:  "[chart: revenue by day]",
		},
		{
			name: "another language is still a name",
			in:   "```chart\n{\"title\": {\"zh\": \"每日营收\"}, \"viz\": {}}\n```",
			out:  "[chart: 每日营收]",
		},
		{
			name: "a code block that is not a chart is somebody's prose",
			in:   "```json\n{\"title\": \"revenue by day\"}\n```",
			out:  "```json\n{\"title\": \"revenue by day\"}\n```",
		},
		{
			name: "a fence nobody closed is taken to the end",
			in:   "Working:\n\n```chart\n{\"title\": \"revenue\", \"viz\": {}}",
			out:  "Working:\n\n[chart: revenue]",
		},
		{
			name: "a spec that cannot be read is still a chart",
			in:   "```chart\nnot: [valid\n```",
			out:  "[chart]",
		},
		{
			name: "an empty fence is a chart with nothing in it",
			in:   "```chart\n```",
			out:  "[chart]",
		},
		{
			name: "a fence indented inside a list is a fence",
			in:   "- the week\n\n  ```chart\n  {\"title\": \"revenue\", \"viz\": {}}\n  ```",
			out:  "- the week\n\n  [chart: revenue]",
		},
		{
			name: "two fences are two lines",
			in:   fence + "\n\nand\n\n" + fence,
			out:  "[chart: revenue by day]\n\nand\n\n[chart: revenue by day]",
		},
		{
			name: "a long title is a line, not the rows it replaced",
			in:   "```chart\n{\"title\": \"" + strings.Repeat("长", 120) + "\", \"viz\": {}}\n```",
			out:  "[chart: " + strings.Repeat("长", maxTitleRunes) + "…]",
		},
	} {
		if got := chartless(want.in); got != want.out {
			t.Errorf("%s:\n got %q\nwant %q", want.name, got, want.out)
		}
	}
}

// What a person said is what they said: a reply loses its rows, and nothing else is trimmed.
func TestOnlyAReplyIsHeardThroughItsTitles(t *testing.T) {
	fence := "```chart\n{\"title\": \"revenue\", \"viz\": {}}\n```"
	history := []domain.Message{
		{Role: domain.RoleUser, Content: "draw this:\n\n" + fence},
		{Role: domain.RoleAssistant, Content: "here:\n\n" + fence},
	}
	messages := requestMessages("system", history, nil)
	if len(messages) != 3 {
		t.Fatalf("messages = %d, want the system prompt and two", len(messages))
	}
	if !strings.Contains(messages[1].Content, fence) {
		t.Error("what the person wrote was rewritten")
	}
	if strings.Contains(messages[2].Content, "rows") || !strings.Contains(messages[2].Content, "[chart: revenue]") {
		t.Errorf("the reply carried its rows anyway: %q", messages[2].Content)
	}
}

// The summariser reads the whole of it, because what it writes is a row somebody reads: a summary
// built from shortened replies would put the placeholder into a transcript.
func TestTheSummariserReadsEveryReplyAsItWasWritten(t *testing.T) {
	fence := "```chart\n{\"title\": \"revenue\", \"data\": {\"columns\": [\"k\"], \"rows\": [[1]]}}\n```"
	history := []domain.Message{
		{Role: domain.RoleUser, Content: "draw this"},
		{Role: domain.RoleAssistant, Content: "here:\n\n" + fence},
	}
	messages := wholeMessages("summarise", history, nil)
	if !strings.Contains(messages[2].Content, "rows") {
		t.Fatalf("the summariser was handed a shortened reply: %q", messages[2].Content)
	}
}

// What the exchange costs, on a chart of a size a reply actually writes: the rows are the whole of
// it, and what is kept is a line. The ratio is the point of the exercise, so it is asserted rather
// than assumed.
func TestAChartCostsItsTitleNotItsRows(t *testing.T) {
	rows := make([]string, 40)
	for day := range rows {
		rows[day] = `["2026-11-` + string(rune('A'+day%26)) + `", ` + "1200" + `, "east"]`
	}
	fence := "```chart\n" + `{"title": "revenue by day", "data": {"columns": ["day", "total", "region"],` +
		"\n" + ` "rows": [` + strings.Join(rows, ",") + `]}, "viz": {"type": "line"}}` + "\n```"

	kept := chartless(fence)
	t.Logf("%d chars -> %d chars (%q)", len(fence), len(kept), kept)
	if len(kept) > len(fence)/20 {
		t.Fatalf("kept %d of %d characters, which is not a stand-in", len(kept), len(fence))
	}
}
