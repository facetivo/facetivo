package memories

import (
	"context"
	"errors"
	"fmt"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// Memory is the part of a conversation that outlives it. These tools are what a model uses to
// read and write it.
//
// They are domain tools, not harness ones: every call goes through the service, so the write
// permission is checked by the same code an HTTP request would hit, and a role without it gets
// an answer the model can read rather than a second authorization path.
//
// They are text tools, and the description says so: `memory_search` is a substring match, not
// a search engine, and a model told otherwise would ask one word and expect ideas back.
type memorySearchIn struct {
	Query string `json:"query" desc:"Text to look for, matched as a substring of what is stored."`
	Limit int    `json:"limit,omitempty" desc:"How many notes to return, 10 by default, 50 at most."`
	Page  int    `json:"page,omitempty" desc:"Use nextPage from the previous result with the same query and limit."`
}

type memoryPutIn struct {
	Content string `json:"content" desc:"The note, in one or two sentences, as it should read later."`
}

type memoryForgetIn struct {
	ID string `json:"id" desc:"The id of the note to remove, as memory_search returned it."`
}

func NewMemorySearchTool(m *Service) tooling.Tool {
	return tooling.Define("memory_search", memorySearchPrompt, func(ctx context.Context, in memorySearchIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("memory works inside a run")
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 10
		}
		if limit > 50 {
			limit = 50
		}
		found, err := m.List(ctx, rt.Actor, in.Query, in.Page, limit)
		if err != nil {
			return nil, err
		}
		items := found.Items
		if len(items) == 0 {
			return map[string]any{"memories": []any{}, "note": "Nothing stored matches that."}, nil
		}
		shaped := make([]map[string]string, 0, len(items))
		for _, item := range items {
			shaped = append(shaped, map[string]string{"id": item.ID, "content": item.Content})
		}
		result := map[string]any{"memories": shaped}
		if next := platformdb.NextPage(found.Page, found.PageSize, found.Total); next > 0 {
			result["nextPage"] = next
		}
		return result, nil
	},
		tooling.Appearance{Icon: "memory", Summary: []string{"query"}})
}

func NewMemoryPutTool(m *Service) tooling.Tool {
	return tooling.Define("memory_put", memoryPutPrompt, func(ctx context.Context, in memoryPutIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("memory works inside a run")
		}
		content := strings.TrimSpace(in.Content)
		if content == "" {
			return nil, errors.New("a memory needs something to remember")
		}
		if len([]rune(content)) > maxMemoryRunes {
			return nil, fmt.Errorf("keep it under %d characters", maxMemoryRunes)
		}
		memory, err := m.Create(ctx, rt.Actor, content, rt.ConversationID)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": memory.ID, "content": memory.Content, "note": "Stored."}, nil
	},
		tooling.Appearance{Icon: "memory", Summary: []string{"content"}})
}

func NewMemoryForgetTool(m *Service) tooling.Tool {
	return tooling.Define("memory_forget", memoryForgetPrompt, func(ctx context.Context, in memoryForgetIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("memory works inside a run")
		}
		if err := m.Delete(ctx, rt.Actor, strings.TrimSpace(in.ID)); err != nil {
			// A note that is already gone is not a failure the model can act on; anything
			// else — a missing permission, a bad id — is, so it is handed back as an error.
			return nil, err
		}
		return map[string]string{"note": "Removed."}, nil
	},
		tooling.Appearance{Icon: "memory", Summary: []string{"id"}})
}

const memorySearchPrompt = `Look through what you have been asked to remember, by text. It is a substring match, not a
search for ideas: one word that would appear in the note, not a sentence describing it. Read it before asking a
person something they may already have told you.`

const memoryPutPrompt = `Keep a fact for later conversations. Write it as a statement that stands on its own — a reader who
sees only this line should know what it means — and only when the person said something worth carrying: a
preference, a name, a constraint, a decision. Do not store what is already in the conversation, and do not store
what you inferred.`

const memoryForgetPrompt = `Remove a note from memory by its id. Search for it first if you do not have the id, and say
what you removed.`

// memoryInstructions is what a model has to be told to use these well. A description says what a
// tool does; what a model gets wrong is when. This text lives here because this file is the only
// place that knows what a memory is — the harness appends it without reading it.
const memoryInstructions = `## Memory

` + "`memory_put`" + ` keeps something that will still be true next week: a preference, a name, a standing
constraint, a decision that outlives this task. Write one when the person states one, in their words,
as a sentence that stands on its own — not the state of the work in hand, and not what you inferred
from it.

` + "`memory_search`" + ` is how you find out what you were already told, and ` + "`memory_forget`" + ` removes one by id.
The search is a text match: one word that would appear in the note, not a sentence describing it.

These are not this conversation's notes (` + "`note_put`" + `): a note is what this thread must not lose, a
memory is what outlives it. All three are disclosed before they are called — ` + "`tool_schema`" + ` with the
tool's name, once — after which they stay callable for several turns.`

// MemoryTools is the memory domain as a provider. Everything about how these tools are written
// stays here: the registry knows they exist, the prompt names them, and who may call them is the
// memory service's own permission check.
func MemoryTools(m *Service) tooling.Provider {
	return tooling.ProviderOf("memory", memoryInstructions,
		NewMemorySearchTool(m), NewMemoryPutTool(m), NewMemoryForgetTool(m),
	)
}
