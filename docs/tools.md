# Tools

A tool is one capability the model may call. This file is about the *protocol* — how a
tool is described, offered, dispatched and answered. What a tool *means* is not here; that
belongs to whoever wrote it.

## Sources

One registry, three sources. Nothing above the registry knows the difference.

| Source | Who writes it | Examples |
| --- | --- | --- |
| `builtin` | the harness itself | `ask_user`, `tool_schema`, `context` |
| `domain` | a platform domain, permission check included | `dataset_ask`, `workbench_put` |
| `openapi` | derived from an imported spec | an internal service's operations |

**A domain contributes; the harness offers.** `agent.Provider` is the boundary, and it has three
methods:

```go
type Provider interface {
    Name() string
    Tools() []Tool      // names, descriptions, schemas, and the domain's own permission checks
    Instructions() string // what the prompt should say about them, or ""
}
```

The registry is built from the harness's own two always-offered tools, the builtin context
provider, and whatever domain providers the composition root registers. Nothing above that
interface knows memory from notes from data — not the registry, not `agent`, not the prompt
builder.

`Instructions()` exists because *when to call* is knowledge the domain has and the harness does
not: `memory_put` and `datasource_query` need completely different advice, and the only honest
place to write that advice down is beside the tool. So the prompt is assembled from parts — the
person's configuration, the tool listing, one section per provider in registration order, then the
harness's closing section — and `Prompt` appends each section without reading it. A registry with
no providers produces a prompt with no `## Memory` in it, which is the property the test asserts.

What a section may **not** contain is an inventory. Which datasources exist, which memories are
stored, how many notes there are: that is data, it changes without a prompt being redeployed, and
writing it into a description would make the description a snapshot of a database. A section says
how to find out (`datasource_list`), never what the answer currently is.

A provider cannot ask to be offered from the first step, because the parameter it would ask in
does not exist: `NewToolRegistry(harness []agent.Tool, providers ...agent.Provider)` gives that
treatment to its first argument only. Adding a domain is a constructor beside its tools and one
line in `main.go`; forgetting the line means the domain does not exist to a run, which is the
point — no tool reaches the model by being named in the prompt.

**The protocol is the harness's; the meaning is not.** A domain tool carries its own
permission check — `memory_put`, `note_put` and their search/forget pairs go through the memory
and note services, so an HTTP request and a model call are authorized by the same code. The dispatcher calls the domain's service and never becomes a second
authorization path, and never re-implements a domain rule on the way through.

An `openapi` source is an import, not a proxy: operations are chosen at import time, each
bound to a name, a description and the credential it uses. What the spec does not say
(descriptions, examples, which parameters are required) is not invented at call time.

### Channel tools

A WeCom WebSocket can receive messages, reply to the original callback, and deliver proactive
messages. An approved incoming message starts a turn for the Agent configured on the trigger.
In reply-tool mode, the Agent sees `channel_reply` and the configured reply conditions. The
tool resolves the chat from the callback. In final-answer mode, `begin_final_answer` moves the
Agent into the step that streams assistant text to that chat. The trigger also delivers completed
answers from models that respond directly.

Agent and conversation declarations expose `channel_send` with their approved destinations
and conditions. The Agent decides when to call `channel_send` and writes the message body.
Credentials, connection URLs, and recipient IDs stay on the server.

See [Workbench integrations](integrations.md) for configuration and delivery history.

## When to call, as opposed to what it takes

A schema says what a tool takes. It cannot say when the tool is the right move, and a model
left to infer that either never reaches for it or reaches for it constantly. That prose belongs
in the system prompt, next to the catalogue, and only when the run actually has those tools:

| Tool | Prompt says |
| --- | --- |
| `memory_put` | a fact true next week — a preference, a name, a standing constraint. Not the state of the work |
| `note_put` | what this conversation must not lose, written while it can still be read back |
| `memory_search` / `note_search` | how to find out what you were already told; both are text matches |
| `datasource_schema` / `datasource_query` | read the shape before the numbers; `truncated: true` is not a small table |

The prose itself is not written here and not written by the harness: each row above belongs to the
provider that owns the tool, which is why `Provider.Instructions()` exists. This file records the
*rule*, not the wording.

The rule underneath: **a tool's description is for choosing between tools; the prompt is for
knowing when a class of work applies at all.** Every tool added to the registry should come with
an answer to "when", even if the answer is "the description already says it" and the section is
consequently empty.

## The contract

```
name         unique within the conversation's catalogue
description  one sentence, written for a model choosing between tools
parameters   JSON Schema over the arguments
run(ctx, args) → result | error
```

`run` receives a context that carries the deadline and the caller's identity. It returns
either a result or an error, and both are fed back to the model: a tool that fails is
information, not a failed run.

## Deferred catalogue

Disclosure is two things, and only one of them is a schema.

The **prompt** lists every tool with one sentence — a model cannot ask for what it does not
know exists. The **request** carries the full schema only for the tools that are *resident*:
the ones offered from the first step, and the ones this conversation has read the arguments of
recently. Reading one is `tool_schema`.

### Residency, not a flag

Residency is a window, because both of the simple answers are wrong in opposite directions:

| Policy | What it costs |
| --- | --- |
| always resident | every step of every conversation pays for schemas nobody is calling |
| forget on use | the same schema is bought again on the next turn, forever |

So a tool is resident for **eight turns after it was last read or called**, and every call
refreshes that. A conversation that keeps using `note_put` keeps its schema; one that changed
subject three turns ago stops carrying it. The clock is turns rather than seconds: what a
resident tool costs is room in a request, and a request is one turn.

The record is `conversations.disclosed_tools`, a map from a tool's name to two turns: the one it
was first disclosed on and the one it was last touched. The window is measured from the second;
entries that have fallen out of it are dropped when another is written, so the map does not grow
with the conversation.

This matters most for the catalogues that are still growing — the analysis tools will be
numbered in the dozens, and a permanent resident set is the difference between a window spent on
work and a window spent on menus. `ask_user` and `tool_schema` are the only two that are
resident by definition.

### What is offered from the first step

`ask_user` and `tool_schema`, and nothing else: a run that cannot ask a question or read a schema
is not a run. Every other tool is named by the prompt and made callable by reading its arguments
once — after which it is resident for eight turns, so the reading is paid at the start of a
conversation rather than at every use.

## Where disclosure sits, and why the prompt does not carry it

A provider caches the prefix of a request: everything up to the first changed byte is reused, and
everything after it is computed and paid for again. The request is serialised `system → tools →
messages`, so **anything that moves anywhere in `system` or `tools` invalidates the whole
transcript behind it**, and where inside that prefix the change sits only decides how many static
bytes are lost with it.

That leaves exactly one useful answer for the prompt: it must not change. So it is assembled from
what the person configured, the full catalogue (one line per tool, fixed order), one section per
domain, and the harness's closing section — and **no statement about what is callable**, because
that statement would be rewritten on every disclosure, and the rewrite would cost the transcript.

The `tools` array is what says it instead. A model is handed its callable functions; a tool that is
in the array is callable and a tool that is not has to be read first. Repeating that in prose is a
second place for the same fact, and the one that drags the cache down with it.

Two things follow, and a third is a price:

- The catalogue is not split into "callable" and "not callable yet" lists, and nothing else in the
  prompt depends on disclosure. The same conversation sends the same bytes on every step — the
  prompt is a constant, which is a property a test can hold on to.
- The array is ordered by **first disclosure, oldest first**, not alphabetically: a tool somebody
  just read is appended, so the schemas already there keep their positions. An alphabetical array
  would insert it in the middle and rewrite everything after it.
- A disclosure still costs one re-prefill, because the schema has to be in `tools` before the model
  can make the call. That cannot be avoided while schemas are deferred; what can be avoided is
  paying for it twice, and paying for it in the middle of the prompt.

Since the prompt cannot say which tools are callable, the refusal has to teach: a call to a tool
whose arguments were never read comes back as an error naming the tool and saying to read it once
with `tool_schema` and call again. The static wording of `## Tools` says the same thing in advance,
so the refusal is a reminder rather than a surprise.

## Dispatch

```
call → look up by name → validate arguments against schema
     → permission check (the tool's own) → run with deadline
     → result, truncated to a budget the model can afford to read
```

- An unknown or disabled tool is a result: `{"error": "unknown tool"}`.
- A refusal that names fields keeps them: `{"error": "…", "fields": {"where[2]": "…"}}`. The
  sentence says what is wrong, the paths say where, and a model repairing a tree — or a page
  repairing its own query — needs both to act on it.
- A timeout is a result with a distinguishable reason, not a thrown exception.
- Results are truncated by size before they reach the model; the full result is still
  recorded.
- Every call is recorded whether or not its content is readable by the caller.

## What a call leaves in the transcript

A call is two rows, not one: the assistant turn that asked (empty text, the call beside it)
and the `tool` message that answers, joined by the call's id.

Both halves have to come back to the endpoint on the next step, and this is where a
transcript starts being refused rather than merely long: an assistant turn with no text and
no calls, a result whose call is not in the transcript, a call whose arguments are not JSON.
`docs/context.md` has the table. The mock upstream enforces the same rules, because a stand-in
that accepts anything hides exactly these bugs until a real vendor finds them.

## How a call reads

A tool says how a call to it should look, where it is declared, because that is where the
knowledge is — the page cannot know that `memory_put` writes a memory, and a table of tools kept
in the page would be that knowledge written down a second time by somebody who did not write the
tool:

```go
agent.Define("memory_put", memoryPutPrompt, run,
    agent.Appearance{Icon: "memory", Summary: []string{"content"}})
```

- `Icon` **names** a glyph rather than being one. The page maps names to pictures, so a tool can
  name a picture without knowing what any of them look like, and a build with a different set
  draws the same calls.
- `Summary` is which of the call's own arguments a reader wants, in order, as paths into them
  (`"filter.label"`, `"options.0.label"`). They are read out of the arguments the model actually
  sent, whitespace collapsed and each cut to a chip's length. A path that is not there says
  nothing rather than pointing at its absence.

The appearance is optional and read the way an interface is: a tool that says nothing is drawn
generically — its name and no glyph of its own — which is the right answer for a tool this
process did not write.

The values travel **with the result**, as `call` on a `tool` message, rather than in a catalogue
the page has to join: which argument is worth a glance is the tool's answer, not the page's
guess, and a result row is the one place that already knows what was called.

## External tools

- Workbench connects OpenAPI operations and remote MCP Streamable HTTP tools through **Resources → External tools**.
  Publish individual operations in the workspace, then choose which of them each Agent can use.
  Their argument schemas use the same progressive disclosure as built-in tools.
- Connections resolve credentials on the server. A personal OAuth tool can suspend an interactive
  conversation and resume only the waiting call after authorization. Timer and inbound runs
  exclude personal OAuth tools from the catalogue.

See [external tool connections](external-tools.md) for deployment and authorization setup.

## MCP server

External Agents can discover and call authorized tools through Facetivo's
[MCP server](mcp-server.md). Each user approves workspace and tool pairs via OAuth and can
revoke individual client authorizations from the Workbench account menu.

## Boundaries

- A skill is not a tool. A skill is content — instructions, optionally with scripts and
  resources — that changes how the model works on a problem; `load_skill` is the tool, and
  it is not built either. Loading a skill grants instructions, not trust, and not a sandbox.
- Tools do not carry conversation state. What a tool needs to know comes in its arguments.
- Tools do not assemble context or decide what the model sees; that is not their job.

## Today

The protocol exists end to end: schemas derived from each tool's Go input struct rather than
hand-written, `tool_calls` reassembled from stream fragments, dispatch, a recorded row per call,
and the result re-entering the transcript as a `tool` message. A turn runs up to a thousand steps —
model calls, not tool calls; one step can carry every call a model asked for at once. The number is
a guard against a model that loops and sits far above what a question needs, because a limit a real
question can reach is a limit that turns work away. A turn that spends it says so (`tool_budget`)
rather than ending with its tool calls and no answer.

`builtin` and `domain` are the two sources that exist. The harness brings `ask_user` and
`tool_schema` always; the builtin context provider adds one optional tool, and five domains bring
the rest:

| Provider | Tools |
| --- | --- |
| `memory` | `memory_put`, `memory_search`, `memory_forget` |
| `notes` | `note_put`, `note_search`, `note_forget` |
| `datasources` | `datasource_list`, `datasource_schema`, `datasource_query` |
| `datasets` | `dataset_list`, `dataset_describe`, `dataset_ask` |
| `documents` | `document_list`, `document_read`, `document_write`, `document_edit`, `document_insert` |
| `dashboards` | `dashboard_list`, `dashboard_read`, `dashboard_create`, `dashboard_update` |
| `context` (builtin) | `context` |

Pages are the domain where a run changes something a person keeps rather than answers a question.
It is five verbs and no delete: what an editor does is look, read, write, correct and add, and a run
that could remove a page or move one would be a run deciding the shape of somebody's tree.

The verbs write the page's **draft**, not what it published: a run's text is text nobody has read
yet, and the person it belongs to is the one who publishes it. The draft carries a write order
(`seq`), and a write computed from an older number is refused instead of applied — so two writers
never overwrite each other silently, and a page a run creates is created with an empty body and its
content in the draft. For the pane, that arrival is an ordinary draft change, which is why an agent's
edit is one Ctrl+Z. See `docs/document.md`.

Dashboard tools create or revise the same shared draft that editors open in Artifacts and Dashboards.
Read a board before updating it and use both returned versions. An editor explicitly publishes the
draft from the dashboard. See `docs/dashboards.md`.

A name claimed twice is refused where it is claimed: the registry panics at registration rather
than letting the later provider win, because a collision means two providers wrote the same verb.

The deferred catalogue therefore has members and is used the way it was designed: `context`,
`memory_*`, `note_*`, `datasource_*`, `dataset_*`, `document_*` and `dashboard_*` are named by the prompt, made
callable by one `tool_schema` read, and stay resident for eight turns — a conversation doing data work keeps the
data schemas and drops the note ones. Only the harness's two are offered with arguments from the
first step.

An agent may narrow the catalogue. `ToolRegistry.For(names, asks)` returns the registry a run
actually holds: only the names the agent allows, and `ask_user` only when the run may ask. The
narrowing reaches the prompt listing, each provider's section, the schemas `tool_schema` may read,
and both dispatch checks — so a tool left out is not offered, not described, and not callable. It
is a subset, never a grant: what a tool does is still authorized as the person the run belongs to.
`GET /api/tools` is the same listing for a person choosing them, in the providers' registration
order; the page does not keep its own copy of what a tool is for.

A tool's schema coming from its argument type is the property worth keeping: the decoder
refuses unknown fields, so what the model is told and what the tool accepts are the same
struct.

A call survives a second step because both halves of it are stored and both are sent back:
the call rows are read per reply row, and a thinking model's own working-out is stored
beside its text so it can be handed back. DeepSeek in thinking mode refuses to continue
without that, and refuses a transcript that omits the field even when the model thought
nothing — see `docs/context.md`.

Missing: the `openapi` source, result truncation at the dispatch boundary (data results cap their
own rows, which is a different thing and lives in `docs/query.md`).

## Open

- `openapi` tools: bind one resource per imported operation at import time, or map
  operations to resources when a call arrives?
- Where the argument-schema subset is enforced — at registration, so a bad tool never
  reaches a step, or at call time.
