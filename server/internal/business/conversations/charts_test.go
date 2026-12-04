package conversations

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/provider"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestAssistantChartHistoryKeepsItsOriginalFormat(t *testing.T) {
	live := "```chart\n" +
		`{"sql":"select region, sum(amount) as revenue from orders group by 1","viz":{"type":"bar","x":"region","y":"revenue"}}` + "\n```"
	inline := "```chart\n" +
		`{"title":"每日营收","data":{"columns":["day","revenue"],"rows":[["2026-11-01",1200]]}}` + "\n```"

	history := []domain.Message{
		{Role: domain.RoleUser, Content: "Show revenue by region."},
		{Role: domain.RoleAssistant, Content: "Revenue by region:\n\n" + live},
		{Role: domain.RoleUser, Content: "Show me the daily total instead."},
		{Role: domain.RoleAssistant, Content: inline},
		{Role: domain.RoleUser, Content: "Now compare the results."},
	}

	messages := requestMessages("system", history, nil, nil, "")
	if len(messages) != len(history)+1 {
		t.Fatalf("got %d messages, want the system prompt and %d history messages", len(messages), len(history))
	}
	for index, stored := range history {
		sent := messages[index+1]
		if sent.Role != string(stored.Role) || sent.Content != stored.Content {
			t.Errorf("history entry %d sent as %q %q, want %q %q", index, sent.Role, sent.Content, stored.Role, stored.Content)
		}
	}
}

// The references decide where the pictures go: words, picture, words, picture — so that a sentence
// can mean the picture just above it.
func TestPicturesGoWhereTheirReferencesSit(t *testing.T) {
	const first, second = "6f7a1d2c-1111-4b1c-9a10-0c6a2d7e1b40", "8c2b3e4d-2222-4c2d-8b21-1d7b3e8f2c51"
	content := "[[img:" + first + "]]这张图帮我看下[[img:" + second + "]]再帮我看看这张图"
	parts := interleave(content, map[string]provider.Image{
		first:  {Bytes: []byte("one"), Type: "image/png"},
		second: {Bytes: []byte("two"), Type: "image/png"},
	})

	want := []string{"picture:one", "text:这张图帮我看下", "picture:two", "text:再帮我看看这张图"}
	if len(parts) != len(want) {
		t.Fatalf("got %d parts, want %d: %+v", len(parts), len(want), parts)
	}
	for at, part := range parts {
		got := "text:" + part.Text
		if part.Image != nil {
			got = "picture:" + string(part.Image.Bytes)
		}
		if got != want[at] {
			t.Errorf("part %d = %q, want %q", at, got, want[at])
		}
	}
}

// A reference that names an object nobody could read is left as words: the sentence around it is
// still the sentence somebody wrote.
func TestAReferenceToNothingStaysWords(t *testing.T) {
	const missing = "00000000-0000-4000-8000-000000000000"
	parts := interleave("see [img:"+missing+"]", nil)
	if len(parts) != 1 || parts[0].Text != "see [img:"+missing+"]" {
		t.Fatalf("parts = %+v", parts)
	}
}

// Nothing is kept beside the text: the words a reader would see are the content with the references
// taken out, and that is what an empty turn is judged by.
func TestAPictureOnItsOwnIsStillATurn(t *testing.T) {
	const id = "6f7a1d2c-1111-4b1c-9a10-0c6a2d7e1b40"
	if strings.TrimSpace(withoutPictures("[[img:"+id+"]]")) != "" {
		t.Error("a reference was counted as words")
	}
	if got := pictureRefs("[[img:" + id + "]] again [[img:" + id + "]]"); len(got) != 1 {
		t.Errorf("refs = %v, want the id once", got)
	}
}
