package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Tool is one capability a model may call. The schema is derived from the input type, so
// what a model is told and what the decoder accepts cannot drift apart.
type Tool interface {
	Name() string
	Description() string
	Schema() map[string]any
	Invoke(ctx context.Context, args json.RawMessage) (any, error)
}

// Await is a tool stopping the run to ask something: one question, and the answers it
// offers. The engine recognises this value and suspends the turn; nothing else about a
// tool's result has to be special-cased.
//
// The call id is filled in when the question is read back out of storage, never by the
// tool: it is the identity of the parked call, which is what an answer resolves.
type Await struct {
	ID       string        `json:"id,omitempty"`
	Question string        `json:"question"`
	Options  []AwaitOption `json:"options,omitempty"`
	Multiple bool          `json:"multiple,omitempty"`
}

// AwaitOption is one answer a question offers: a short label, which is what a reply comes
// back as, and a sentence of explanation where the label alone is not enough to choose by.
type AwaitOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Define is what a tool is. The input struct is the argument contract: its `json`, `desc`
// and `enum` tags become the JSON Schema, and the same struct is what Invoke decodes into.
func Define[In any](name, description string, run func(context.Context, In) (any, error)) Tool {
	return defined[In]{name: name, description: description, run: run}
}

type defined[In any] struct {
	name        string
	description string
	run         func(context.Context, In) (any, error)
}

func (d defined[In]) Name() string { return d.name }

func (d defined[In]) Description() string { return d.description }

func (d defined[In]) Schema() map[string]any {
	var zero In
	return InputSchema(reflect.TypeOf(zero))
}

func (d defined[In]) Invoke(ctx context.Context, args json.RawMessage) (any, error) {
	decoded := new(In)
	body := bytes.TrimSpace(args)
	if len(body) == 0 {
		body = []byte("{}")
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	// A model that invents a field is asking for something the tool does not do; saying so
	// is more useful than ignoring it.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(decoded); err != nil {
		return nil, fmt.Errorf("arguments do not match the tool contract: %w", err)
	}
	return d.run(ctx, *decoded)
}

// Truncate cuts text and shows the cut: a quoted statement is worth keeping its beginning,
// and a reader who needs the rest can see there is one.
func Truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// Ends is the head and the tail of a text in whole lines: what somebody reads of a long
// output anyway, and enough to tell whether what mattered is in there. Half a line is a
// different statement, so it is not done.
func Ends(text string, lines int) string {
	all := strings.Split(text, "\n")
	if len(all) <= 2*lines {
		return text
	}
	return strings.Join(all[:lines], "\n") + "\n…\n" + strings.Join(all[len(all)-lines:], "\n")
}
