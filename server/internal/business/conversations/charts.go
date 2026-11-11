package conversations

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A reply that drew something keeps the drawing and the sentence under it. What a later step does
// not need is a second copy of the numbers: the transcript already has them once, and a chart of
// forty rows is a lot of context to say "revenue by day".
//
// So a `chart` fence reaches the model as its title — `[chart: revenue by day]` — while the
// transcript keeps the fence itself, because that is what the card is drawn from when the
// conversation is opened again. A model that needs the numbers asks for them again; one that needs
// to say what it showed needs the title, which is why a reply is asked to write one.
func chartless(content string) string {
	if !strings.Contains(content, "chart") {
		return content
	}
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	for index := 0; index < len(lines); index++ {
		marker, opened := fenceOpener(lines[index])
		if !opened {
			out = append(out, lines[index])
			continue
		}
		// The body runs to the line that closes the same fence. A fence nobody closed — a reply cut
		// off mid-write — is taken to the end rather than left as the numbers it was trying to be.
		end := index + 1
		for ; end < len(lines); end++ {
			if strings.HasPrefix(strings.TrimSpace(lines[end]), marker) {
				break
			}
		}
		// The stand-in sits where the fence sat, indent and all: a chart inside a list is still
		// inside that list.
		indent := lines[index][:len(lines[index])-len(strings.TrimLeft(lines[index], " \t"))]
		out = append(out, indent+chartPlaceholder(lines[index+1:end]))
		index = end
	}
	return strings.Join(out, "\n")
}

// heard is what one message contributes to a request. A reply is read for what it said; its charts
// were already drawn, and the rows behind them are not what a conversation goes on about.
func heard(message domain.Message) string {
	if message.Role == domain.RoleAssistant {
		return chartless(message.Content)
	}
	return message.Content
}

// fenceOpener reports the fence's marker and whether this line opens a chart. The info string has to
// be `chart` and nothing else: `chart-notes` is somebody's prose in a code block, and a fence that is
// still being streamed has no info string yet.
func fenceOpener(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	for _, marker := range []string{"```", "~~~"} {
		if strings.HasPrefix(trimmed, marker) &&
			strings.TrimSpace(strings.TrimPrefix(trimmed, marker)) == "chart" {
			return marker, true
		}
	}
	return "", false
}

// chartPlaceholder is what stands in for one fence. The titles are the whole of what is kept, so a
// fence that never said what it was called says only that there was one.
func chartPlaceholder(body []string) string {
	if len(body) == 0 {
		return "[chart]"
	}
	if titles := chartTitles(strings.Join(body, "\n")); len(titles) > 0 {
		return "[chart: " + strings.Join(titles, " / ") + "]"
	}
	return "[chart]"
}

// chartTitles reads what a panel called itself. A panel is one on its own or one of several in a
// `row`, and either way the title is the part worth carrying.
//
// A spec that cannot be read is a spec with no title: what it said is not this side's to guess, and
// the placeholder that says only "there was a chart" is true of it as well.
func chartTitles(source string) []string {
	var spec struct {
		Title any   `yaml:"title"`
		Row   []any `yaml:"row"`
	}
	if err := yaml.Unmarshal([]byte(source), &spec); err != nil {
		return nil
	}
	titles := make([]string, 0, 1+len(spec.Row))
	if title := titleText(spec.Title); title != "" {
		titles = append(titles, title)
	}
	for _, panel := range spec.Row {
		fields, ok := panel.(map[string]any)
		if !ok {
			continue
		}
		if title := titleText(fields["title"]); title != "" {
			titles = append(titles, title)
		}
	}
	// In the order the panels were written, since that is the order they are drawn in — and a panel
	// named twice is still one panel.
	seen := map[string]bool{}
	kept := titles[:0]
	for _, title := range titles {
		if seen[title] {
			continue
		}
		seen[title] = true
		kept = append(kept, title)
	}
	return kept
}

// titleText is a title written either as one line or as one line per language. The language asked
// for is English when there is one, because the prompt is written in it; otherwise the first by key,
// so the same spec names itself the same way twice.
func titleText(value any) string {
	switch title := value.(type) {
	case string:
		return truncateTitle(title)
	case map[string]any:
		if english, ok := title["en"].(string); ok && strings.TrimSpace(english) != "" {
			return truncateTitle(english)
		}
		for _, key := range slices.Sorted(maps.Keys(title)) {
			if text, ok := title[key].(string); ok && strings.TrimSpace(text) != "" {
				return truncateTitle(text)
			}
		}
	}
	return ""
}

// maxTitleRunes is as long as a stand-in may get. A title is a line, and one that is not costing
// more to carry than the rows it replaced would make the whole exercise pointless.
const maxTitleRunes = 80

func truncateTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	runes := []rune(title)
	if len(runes) <= maxTitleRunes {
		return title
	}
	return string(runes[:maxTitleRunes]) + "…"
}
