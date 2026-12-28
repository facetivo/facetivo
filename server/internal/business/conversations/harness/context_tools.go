package harness

import (
	"context"
	"time"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// contextInstructions is the part a tool description cannot carry: which questions the clock
// actually answers, and what the interface language is not.
//
// It is a stable section, like every other provider's. The tool returns a moment; writing that
// moment into the prompt instead would rewrite the cache prefix on every step.
const contextInstructions = `## Context

When an answer depends on the current date or time — "today", "this week", "how long ago" — call
` + "`context`" + ` and use what it returns. Do not guess a date from training data. Its timeZone is this
server's zone; say which zone you used when the answer could differ in another one. Its
interfaceLanguage is what the request's Accept-Language said, and it is a hint rather than an
instruction: answer in the language the person writes in.`

// contextIn takes no arguments. Asking for the clock is not a question with parameters.
type contextIn struct{}

// contextOut is what a person means by "now", with the ambiguity left in rather than guessed away:
// a wall clock and its zone, the same instant in UTC, and the interface language of the request.
type contextOut struct {
	Now               string `json:"now"`
	Date              string `json:"date"`
	Weekday           string `json:"weekday"`
	TimeZone          string `json:"timeZone"`
	UTCOffset         string `json:"utcOffset"`
	UTC               string `json:"utc"`
	InterfaceLanguage string `json:"interfaceLanguage,omitempty"`
}

// NewContextTool is how a run asks what time it is. It is a tool rather than a line in the system
// prompt because the prompt is a cache prefix: a clock written there would invalidate the whole
// transcript on every step. A result here is one more message after the prefix, which the next
// request reuses like any other.
func NewContextTool() tooling.Tool {
	return tooling.Define("context",
		"Read the current date, time, time zone, and the request's interface language. Call it when "+
			"an answer depends on \"today\", \"this week\", or local time; do not guess a date from "+
			"training data.",
		func(ctx context.Context, _ contextIn) (any, error) {
			now := time.Now()
			zone := now.Location().String()
			// A process started without TZ calls its location "Local", which tells a reader
			// nothing. The offset does: UTC+08:00 is an answer even when the name is not.
			if zone == "" || zone == "Local" {
				if offset := now.Format("-07:00"); offset == "+00:00" {
					zone = "UTC"
				} else {
					zone = "UTC" + offset
				}
			}
			out := contextOut{
				Now:       now.Format(time.RFC3339),
				Date:      now.Format("2006-01-02"),
				Weekday:   now.Weekday().String(),
				TimeZone:  zone,
				UTCOffset: now.Format("-07:00"),
				UTC:       now.UTC().Format(time.RFC3339),
			}
			if rt, ok := tooling.RuntimeFrom(ctx); ok {
				out.InterfaceLanguage = rt.Locale
			}
			return out, nil
		},
		tooling.Appearance{Icon: "clock"})
}

const ContextReadMessage = "context_read_message"

type ReadMessageInput struct {
	MessageID string   `json:"messageId" desc:"Copy messageId from the original query result preview or conversation summary."`
	Offset    int      `json:"offset" desc:"Zero-based row offset in the original message. Row 1 is offset 0."`
	Limit     int      `json:"limit,omitempty" desc:"1 to 100 rows, default 20."`
	Columns   []string `json:"columns,omitempty" desc:"Optional exact output names to read, in order."`
}

// The conversation supplies an authorized reader. Keep this tool out of
// the global catalogue and MCP, which have no native result-message context.
func NewContextReadMessageTool(read func(context.Context, ReadMessageInput) (any, error)) tooling.Tool {
	return tooling.Define(ContextReadMessage,
		"Read omitted rows from a dataset_ask result message in this conversation. Use its messageId and zero-based offset. This reads the original rows without running SQL.",
		read, tooling.Appearance{Icon: "schema", Summary: []string{"offset", "limit"}})
}

// ContextTools offers the clock independently of the conversation's reader.
func ContextTools() tooling.Provider {
	return tooling.ProviderOf("context", contextInstructions, NewContextTool())
}
