package notes

import (
	"context"
	"errors"
	"fmt"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// The short-term counterpart of memory: what this thread needs to keep, written down so a
// compaction can drop the messages it came from. Scoped by the run's own conversation, so
// there is no argument in which a model could reach another thread's notes.
type noteSearchIn struct {
	Query string `json:"query" desc:"Text to look for, matched as a substring of what is written down."`
	Limit int    `json:"limit,omitempty" desc:"How many notes to return, 10 by default, 50 at most."`
	Page  int    `json:"page,omitempty" desc:"Use nextPage from the previous result with the same query and limit."`
}

type notePutIn struct {
	Content string `json:"content" desc:"The note, in one or two sentences, as it should read later."`
}

type noteForgetIn struct {
	ID string `json:"id" desc:"The id of the note to remove, as note_search returned it."`
}

func NewNoteSearchTool(n *Service) tooling.Tool {
	return tooling.Define("note_search", noteSearchPrompt, func(ctx context.Context, in noteSearchIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("notes work inside a run")
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 50 {
			limit = 50
		}
		found, err := n.List(ctx, rt.Actor, rt.ConversationID, in.Query, in.Page, limit)
		if err != nil {
			return nil, err
		}
		items := found.Items
		if len(items) == 0 {
			return map[string]any{"notes": []any{}, "note": "Nothing written down here matches that."}, nil
		}
		shaped := make([]map[string]string, 0, len(items))
		for _, item := range items {
			shaped = append(shaped, map[string]string{"id": item.ID, "content": item.Content})
		}
		result := map[string]any{"notes": shaped}
		if next := platformdb.NextPage(found.Page, found.PageSize, found.Total); next > 0 {
			result["nextPage"] = next
		}
		return result, nil
	},
		tooling.Appearance{Icon: "note", Summary: []string{"query"}})
}

func NewNotePutTool(n *Service) tooling.Tool {
	return tooling.Define("note_put", notePutPrompt, func(ctx context.Context, in notePutIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("notes work inside a run")
		}
		content := strings.TrimSpace(in.Content)
		if content == "" {
			return nil, errors.New("a note needs something written in it")
		}
		if len([]rune(content)) > maxNoteRunes {
			return nil, fmt.Errorf("keep it under %d characters", maxNoteRunes)
		}
		item, err := n.Create(ctx, rt.Actor, rt.ConversationID, content)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": item.ID, "content": item.Content, "note": "Written down."}, nil
	},
		tooling.Appearance{Icon: "note", Summary: []string{"content"}})
}

func NewNoteForgetTool(n *Service) tooling.Tool {
	return tooling.Define("note_forget", noteForgetPrompt, func(ctx context.Context, in noteForgetIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("notes work inside a run")
		}
		if err := n.Delete(ctx, rt.Actor, rt.ConversationID, strings.TrimSpace(in.ID)); err != nil {
			return nil, err
		}
		return map[string]string{"note": "Removed."}, nil
	},
		tooling.Appearance{Icon: "note", Summary: []string{"id"}})
}

const noteSearchPrompt = `Read back something you wrote down in this conversation. It is a substring match on the notes,
not a search for ideas, and it only sees this thread — anything worth keeping across conversations is memory, not a
note. Look here before asking the person to repeat something the conversation already established.`

const notePutPrompt = `Write down what this conversation must not lose: a constraint that was stated, a decision that
was made, a number or a name the work turns on. One or two sentences, standing on their own. These notes are not sent
with every turn — they are searched when needed — so write them for a reader who is looking, not for one who is reading
straight through.`

const noteForgetPrompt = `Remove a note from this conversation by its id. Search for it first if you do not have the id,
and say what you removed.`

// noteInstructions is the notes domain's own section: what a note is for, what it is not, and how
// to start using the tools. Appended by the harness, written here.
const noteInstructions = `## Notes

` + "`note_put`" + ` writes down what this conversation must not lose: a constraint that was stated, a number
or a name the work turns on, where the work stands. Write it while the work is small enough to be read
back, not after older messages have been summarised away — notes are not sent with every turn, they
are searched when needed.

` + "`note_search`" + ` reads them back and ` + "`note_forget`" + ` removes one by id. The search is a text match, and it
sees this thread only: anything worth keeping across conversations is memory (` + "`memory_put`" + `), not a
note. All three are disclosed before they are called — ` + "`tool_schema`" + ` with the tool's name, once.`

// NoteTools is the notes domain as a provider: the same three shapes as memory, belonging to a
// thread instead of to a person.
func NoteTools(n *Service) tooling.Provider {
	return tooling.ProviderOf("notes", noteInstructions,
		NewNoteSearchTool(n), NewNotePutTool(n), NewNoteForgetTool(n),
	)
}
