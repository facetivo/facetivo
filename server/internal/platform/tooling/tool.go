package tooling

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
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

// Provider is a domain that offers tools. It is how a capability gets into the catalogue: the
// harness asks what a domain contributes instead of listing its tools by name, and nothing above
// this interface knows that memory, notes and data are different things.
//
// A provider contributes tools, not privileges: what is offered before anything has been read is
// decided by the harness, and there is no parameter here in which a domain could ask for it.
type Provider interface {
	// Name is what the provider is, for a log line and for the error a duplicate tool produces.
	Name() string
	Tools() []Tool
	// Instructions is what a model has to be told in order to use these tools well, in the
	// provider's own words. The harness appends it to the prompt and does not read it: which
	// domain needs a section, and what that section says, is the domain's business.
	Instructions() string
}

// ToolAppearance is what a tool says about how a call to it reads. The zero Appearance is a
// complete answer: no glyph of its own, and nothing to say about its arguments.
func ToolAppearance(tool Tool) Appearance {
	if said, ok := tool.(interface{ Appearance() Appearance }); ok {
		return said.Appearance()
	}
	return Appearance{}
}

// Await is a tool stopping the run to ask something: one question, and the answers it
// offers. The engine recognises this value and suspends the turn; nothing else about a
// tool's result has to be special-cased.
//
// The call id is filled in when the question is read back out of storage, never by the
// tool: it is the identity of the parked call, which is what an answer resolves.
type Await struct {
	ID                string        `json:"id,omitempty"`
	Version           int64         `json:"version,omitempty"`
	TurnID            string        `json:"turnId,omitempty"`
	Question          string        `json:"question,omitempty"`
	Options           []AwaitOption `json:"options,omitempty"`
	Multiple          bool          `json:"multiple,omitempty"`
	Kind              string        `json:"kind,omitempty"`
	ConnectionID      string        `json:"connectionId,omitempty"`
	ConnectionName    string        `json:"connectionName,omitempty"`
	ConnectionVersion int64         `json:"connectionVersion,omitempty"`
	GroupID           string        `json:"-"`
}

// AwaitOption is one answer a question offers: a short label, which is what a reply comes
// back as, and a sentence of explanation where the label alone is not enough to choose by.
type AwaitOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Appearance is how a call to a tool reads on the page: the glyph to draw beside it, and which of
// the call's own arguments somebody reading it wants.
//
// Declared where the tool is declared, because that is where the knowledge is: the page cannot
// know that `memory_put` writes a memory, and a table of tools kept in the page would be that
// knowledge written down a second time by somebody who did not write the tool.
//
// Optional, and read the way an interface is: a tool that says nothing is drawn generically
// rather than being made to answer, which is the answer for every tool this package did not write.
type Appearance struct {
	// Icon names a glyph rather than being one: what a note looks like is the page's business,
	// and a page with a different set of pictures draws the same calls.
	Icon string
	// Summary is the arguments worth a reader's eye, in order, as paths into the call's arguments
	// ("filter.label"). The ones that are there are joined into the one line beside the name, and
	// one that is not says nothing rather than drawing attention to its absence.
	Summary []string
}

// How much of one argument a line beside a tool's name may show. Longer than a chip, shorter than
// the argument: what a reader needs is which one it was, not what it said in full.
const summaryLimit = 120

// Describe is the appearance's own strings, read out of a call's arguments.
func (a Appearance) Describe(arguments string) []string {
	if len(a.Summary) == 0 {
		return nil
	}
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return nil
	}
	values := make([]string, 0, len(a.Summary))
	for _, path := range a.Summary {
		value, ok := lookupArgument(decoded, path)
		if !ok {
			continue
		}
		// One line: a chip with a newline in it is a chip of adjustable height, which is the one
		// thing a row beside a name cannot afford.
		value = strings.Join(strings.Fields(value), " ")
		if value == "" {
			continue
		}
		values = append(values, Truncate(value, summaryLimit))
	}
	return values
}

// lookupArgument walks a dotted path into decoded JSON. An index into an array is written as a
// number, so "options.0.label" is the first option's label.
func lookupArgument(value any, path string) (string, bool) {
	for _, step := range strings.Split(path, ".") {
		switch node := value.(type) {
		case map[string]any:
			next, ok := node[step]
			if !ok {
				return "", false
			}
			value = next
		case []any:
			index, err := strconv.Atoi(step)
			if err != nil || index < 0 || index >= len(node) {
				return "", false
			}
			value = node[index]
		default:
			return "", false
		}
	}
	switch node := value.(type) {
	case string:
		return node, true
	case float64:
		return strconv.FormatFloat(node, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(node), true
	}
	// An object or a list is not a line beside a name; saying so is better than "[object]".
	return "", false
}

// Define is what a tool is — and, when the tool has something to say about it, how a call to it
// reads. The appearance is last and optional because most of what a reader needs is the name.
func Define[In any](name, description string, run func(context.Context, In) (any, error),
	looks ...Appearance) Tool {
	var appearance Appearance
	if len(looks) > 0 {
		appearance = looks[0]
	}
	return defined[In]{name: name, description: description, appearance: appearance, run: run}
}

type defined[In any] struct {
	name        string
	description string
	appearance  Appearance
	run         func(context.Context, In) (any, error)
}

func (d defined[In]) Appearance() Appearance { return d.appearance }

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
