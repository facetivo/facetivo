package agent

import (
	"strings"
)

// Catalogue is one tool as the prompt describes it: a name, a sentence about when to reach
// for it, and whether its arguments have been read yet.
//
// The prompt is the primary disclosure — a model cannot ask for what it does not know
// exists — and the schema is one way of disclosing more. Keeping both in mind matters:
// listing a tool here is what makes it findable, and calling `tool_schema` is what makes it
// callable.
type Catalogue struct {
	Name        string
	Description string
	Ready       bool
}

// ToolsPrompt is the built-in instruction about tools, appended to whatever the person
// configured. It says three things a tool description cannot: that the set is closed, that
// arguments are read rather than guessed, and how to read them.
//
// Deferring the arguments is the whole point of it. Thirty tools with full schemas resent on
// every step is the context budget spent on tools nobody called; names and one sentence each
// is a catalogue, and the schema is fetched by the one step that needs it.
const ToolsPrompt = `## Tools

%s
Arguments are disclosed, not assumed: this prompt describes what a tool is for, not what it
takes. Call ` + "`tool_schema`" + ` with a tool's name to read its arguments; from then on it can be
called. Guessing an argument is worse than reading it — a rejected call costs the same turn
as a lookup and gets less done.`

// MemoryPrompt is the part a tool description cannot carry. A description says what a tool
// does; what a model gets wrong is *when*, and leaving that to be guessed produces the two
// failures this section exists to prevent: a memory that is really the state of the task in
// hand, and a note written after the messages it summarised are already gone.
const MemoryPrompt = `## Memory

Two places to keep something, and they are not interchangeable:

- ` + "`memory_put`" + ` — a fact that will still be true next week: a preference, a name, a standing
  constraint, a decision that outlives this task. Write one when the person states one, in
  their words, as a sentence that stands on its own. Not the state of the work in hand, and
  not what you inferred from it.
- ` + "`note_put`" + ` — what this conversation must not lose: a constraint that was stated, a number or
  a name the work turns on, where the work stands. Write it while the work is small enough to
  be read back, not after older messages have been summarised away.

Search before asking: ` + "`memory_search`" + ` and ` + "`note_search`" + ` are how you find out what you were already
told. Both are text matches — one word that would appear in the note, not a sentence describing
it — and a question already answered there is a question not to ask again.`

// Prompt assembles what the harness always says, in front of what the person said. The
// person's own instructions come first because they are the reason the conversation exists.
func Prompt(configured string, catalogue []Catalogue) string {
	sections := make([]string, 0, 3)
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		sections = append(sections, trimmed)
	}
	if listing := renderCatalogue(catalogue); listing != "" {
		sections = append(sections, strings.Replace(ToolsPrompt, "%s", listing, 1))
	}
	if keepsMemory(catalogue) {
		sections = append(sections, MemoryPrompt)
	}
	sections = append(sections, AskPrompt)
	return strings.Join(sections, "\n\n")
}

// renderCatalogue splits the tools by whether their arguments have been read, because that
// is the difference the model has to act on: one list it may call, one list it must first
// look at.
func renderCatalogue(catalogue []Catalogue) string {
	if len(catalogue) == 0 {
		return ""
	}
	var ready, deferred []string
	for _, tool := range catalogue {
		line := "- " + tool.Name
		if description := strings.TrimSpace(tool.Description); description != "" {
			line += " — " + description
		}
		if tool.Ready {
			ready = append(ready, line)
		} else {
			deferred = append(deferred, line)
		}
	}

	var out strings.Builder
	if len(ready) > 0 {
		out.WriteString("Ready to call:\n")
		out.WriteString(strings.Join(ready, "\n"))
		out.WriteString("\n")
	}
	if len(deferred) > 0 {
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString("Read the arguments first with tool_schema:\n")
		out.WriteString(strings.Join(deferred, "\n"))
		out.WriteString("\n")
	}
	return strings.TrimRight(out.String(), "\n")
}

// keepsMemory says whether this run has the tools the section is about. A prompt that
// describes tools a run was not given is a prompt teaching the model to call nothing.
func keepsMemory(catalogue []Catalogue) bool {
	for _, tool := range catalogue {
		if tool.Name == "memory_put" || tool.Name == "note_put" {
			return true
		}
	}
	return false
}
