package agent

import (
	"strings"
)

// Catalogue is one tool as the prompt describes it: a name, and a sentence about when to reach
// for it.
//
// It carries no state, and that is deliberate. The prompt is the primary disclosure — a model
// cannot ask for what it does not know exists — and the *state* of disclosure is the request's
// tools: what is in them is callable, what is not has to be read first. Writing that state here
// as well would mean a prompt that changes during a conversation, and a prompt is the prefix a
// provider caches.
type Catalogue struct {
	Name        string
	Description string
}

// ToolsPrompt is the built-in instruction about tools, appended to whatever the person
// configured. It says three things a tool description cannot: that the set is closed, that
// arguments are read rather than guessed, that the request's tools are what is callable right
// now, and how to read the rest.
//
// Every sentence here is true for every step of every conversation, which is the property that
// makes the prompt cacheable: nothing in it depends on what has been disclosed so far.
//
// Deferring the arguments is the whole point of it. Thirty tools with full schemas resent on
// every step is the context budget spent on tools nobody called; names and one sentence each is
// a catalogue, and the schema is fetched by the one step that needs it.
const ToolsPrompt = `## Tools

%s
Arguments are disclosed, not assumed: this prompt describes what a tool is for, not what it
takes. The tools whose arguments this request carries are the ones you can call. A tool that is
not among them has to be read first — ` + "`tool_schema`" + ` with its name, once — and it is callable for
several turns after that. Guessing an argument is worse than reading it, and a call to a tool
you have not read is refused with what to do about it.`

// Prompt assembles the whole system prompt: what the person configured, the tool listing, one
// section per provider, and the harness's own closing section.
//
// The person's instructions come first because they are the reason the conversation exists, and
// nothing after them depends on the conversation's state — including which tools are callable,
// which is said by the request rather than here. A prompt assembled from state would be a prefix
// thrown away every time that state moved.
//
// `asks` is the one exception, and it is not state: it is whether this agent may stop and ask a
// person at all. An agent that cannot ask has no section teaching it when to, for the same reason
// it has no `ask_user` in its catalogue — a prompt that named a tool the run cannot offer would be
// advice about a capability that is not there.
func Prompt(configured string, catalogue []Catalogue, instructions []string, asks bool) string {
	sections := make([]string, 0, 3+len(instructions))
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		sections = append(sections, trimmed)
	}
	if listing := renderCatalogue(catalogue); listing != "" {
		sections = append(sections, strings.Replace(ToolsPrompt, "%s", listing, 1))
	}
	// What the domains said about their own tools, in the order they registered. The harness does
	// not know what a section is about — it knows a provider may have written one.
	for _, section := range instructions {
		if trimmed := strings.TrimSpace(section); trimmed != "" {
			sections = append(sections, trimmed)
		}
	}
	if asks {
		sections = append(sections, AskPrompt)
	}
	return strings.Join(sections, "\n\n")
}

// renderCatalogue is every tool, once, in one list, in a fixed order.
func renderCatalogue(catalogue []Catalogue) string {
	if len(catalogue) == 0 {
		return ""
	}
	lines := make([]string, 0, len(catalogue))
	for _, tool := range catalogue {
		line := "- " + tool.Name
		if description := strings.TrimSpace(tool.Description); description != "" {
			line += " — " + description
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
