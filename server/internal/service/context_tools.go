package service

import (
	"context"
	"time"

	"github.com/facetivo/facetivo/server/internal/agent"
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
func NewContextTool() agent.Tool {
	return agent.Define("context",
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
			if rt, ok := runtimeFrom(ctx); ok {
				out.InterfaceLanguage = rt.Locale
			}
			return out, nil
		},
		agent.Appearance{Icon: "clock"})
}

// ContextTools is the builtin source for runtime facts. It is registered like a domain provider,
// not with HarnessTools: its one tool is a capability an author chooses, while ask_user and
// tool_schema are not choices at all.
func ContextTools() agent.Provider {
	return toolProvider{
		name:         "context",
		instructions: contextInstructions,
		tools:        []agent.Tool{NewContextTool()},
	}
}
