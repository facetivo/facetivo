package conversations

import (
	"context"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// askPrompt is the one thing the ask tool's own description cannot say: when a question is
// worth a whole turn, and where the answers go.
//
// A model that guesses wrong spends the turn anyway, and spends it somewhere nobody was
// looking. The expensive mistake is asking about something it could have found out itself,
// so that is what this rules out.
const askPrompt = `When a decision is the person's to make rather than yours — which of two readings is
meant, which dataset an analysis should use, whether something is authorised — ask with ask_user and stop.
Put the answers the question has in options rather than in the sentence: they are what somebody picks, and
choices written out inside prose are ones they have to take apart before they can reply. Each option is a
short label, with a sentence of explanation where the label alone would not be enough to choose by. Find out
for yourself what you can find out yourself: a question about something already written down wastes somebody's turn.`

const (
	maxQuestionBytes = 2000
	maxOptions       = 6
	maxOptionBytes   = 200
	maxOptionRunes   = 400
)

type askIn struct {
	Question string      `json:"question" desc:"What you need decided, in one sentence."`
	Options  []askOption `json:"options,omitempty" desc:"The answers to pick from. Leave empty when the answer is something they write."`
	Multiple bool        `json:"multiple,omitempty" desc:"Whether more than one option may be chosen."`
}

type askOption struct {
	Label       string `json:"label" desc:"Short label; this is what the reply comes back as."`
	Description string `json:"description,omitempty" desc:"A sentence, when the label alone is not enough to choose by."`
}

// NewAskTool is the builtin that suspends a turn. It is contributed even when nothing else
// is available: a conversation with no tools at all is exactly the one that most needs to
// ask where to go next.
func NewAskTool() tooling.Tool {
	return tooling.Define("ask_user",
		"Ask the person a question and pause this run until they answer. For what only they can decide, "+
			"not for anything a tool could have told you. The answer arrives as the next thing they say.",
		func(_ context.Context, in askIn) (any, error) {
			question := strings.TrimSpace(in.Question)
			if question == "" {
				return nil, fmt.Errorf("a question is required")
			}
			if len(question) > maxQuestionBytes {
				return nil, fmt.Errorf("that question is longer than this platform will put in front of somebody")
			}
			options, err := readOptions(in.Options)
			if err != nil {
				return nil, err
			}
			if in.Multiple && len(options) == 0 {
				return nil, fmt.Errorf("a question that takes several answers needs some to pick from")
			}
			return tooling.Await{Question: question, Options: options, Multiple: in.Multiple}, nil
		},
		// A question is the one call whose subject is the question itself, and it is the whole of
		// what a reader glancing at the row needs to know.
		tooling.Appearance{Icon: "question", Summary: []string{"question"}})
}

// readOptions refuses the answers that would not be answerable. Two that read the same are
// refused rather than deduplicated: a reply comes back as a label, so a question offering
// the same label twice could not tell which was meant.
func readOptions(given []askOption) ([]tooling.AwaitOption, error) {
	if len(given) > maxOptions {
		return nil, fmt.Errorf("a question offers at most six answers: one with more is a form, not a question")
	}
	var options []tooling.AwaitOption
	seen := map[string]bool{}
	for _, option := range given {
		label := strings.TrimSpace(option.Label)
		if label == "" {
			return nil, fmt.Errorf("every answer a question offers needs a label to pick it by")
		}
		if len(label) > maxOptionBytes {
			return nil, fmt.Errorf("that answer's label is longer than this platform will put on a button")
		}
		if seen[label] {
			return nil, fmt.Errorf("two of the answers offered say the same thing: %s", label)
		}
		seen[label] = true
		description := strings.TrimSpace(option.Description)
		if len([]rune(description)) > maxOptionRunes {
			return nil, fmt.Errorf("that answer's explanation is longer than a sentence or two")
		}
		options = append(options, tooling.AwaitOption{Label: label, Description: description})
	}
	return options, nil
}

// AskPrompt is the instruction that goes with ask_user. Kept out of the tool description
// because it is about judgement, not about the tool's shape.
const AskPrompt = askPrompt
