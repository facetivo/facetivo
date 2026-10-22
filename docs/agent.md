# Agent

An agent is a conversation whose settings somebody saved. It is not a process, a teammate, or a
workflow: it is the same run the workbench already performs, with its instructions, model and
tools chosen in advance and written down under a name.

This file describes the record and the editor that exist.

## What one holds

The name is the smallest part. Everything else is a choice the workbench already asks for when a
thread is started, made once:

| Field | Answers |
| --- | --- |
| `name`, `description`, `icon` | what a person picks it by; the name is unique per owner |
| `provider_id`, `model_id` | who answers |
| `context_window`, `reasoning_effort` | how much it may read, and how hard it thinks |
| `system_prompt` | how it works |
| `tools` | which capabilities it may reach for |
| `asks` | whether it may stop and ask a person |
| `starters` | up to four things it is good at starting with, shown on a blank thread |
| `owner_id` | whose it is |
| `version` | the optimistic lock every mutable row carries |

The set is deliberately the conversation's own columns. An agent that could say something a
conversation cannot is a second run path, and the second run path is where the two drift.

## The copy, not the pointer

Starting a thread from an agent **copies** the configuration into the conversation and records
where it came from: `agent_id`, `agent_name`, `agent_version`. The conversation is the record; the
agent is a template. The version is the agent row's lock number at the moment of the copy — a label.
What the thread was written under is the copied text, not the number.

Three reasons, each one a rule this repository already keeps:

- **A transcript is honest about what produced it.** The same reason a message copies its provider,
  model and usage (`docs/record.md`): an agent edited tomorrow did not write yesterday's reply.
- **A prompt is a cache prefix.** Rewriting the instructions under a running thread invalidates the
  whole transcript behind them, which is the one cost `docs/tools.md` is built to avoid.
- **The run path does not grow a second branch.** `runSteps` reads a conversation. A pointer would
  make it read a conversation and an agent and decide which wins.

"Start again with the agent as it is now" is therefore an explicit act: a new conversation. The old
one keeps the instructions it was written under, and the page can say they are not the agent's
current ones by comparing the copy with the row.

## Tools

`tools` is an allowlist over the registry, not a grant. Everything a tool does is still authorized
as the person the run belongs to — the difference between "may reach for it" and "may do it".

**Absent means every tool; an empty list means none.** The two are different answers, and a page
drawing switches has to be able to say which one it is showing. `null` on the wire and JSON null in
the column are "every tool", which is the default an agent starts with; `[]` is "no tools", which is
a real answer for an agent that is only a way of talking. Collapsing them would make the last
switch impossible to turn off.

The list names domain tools and builtin capabilities. `context` is the builtin it can name: a
conversation gets it by default because its allowlist is absent, which means every tool, and an
agent gets it when its own list includes it. The harness's always-offered two are not in the list:
`tool_schema` is how the catalogue works at all, and `ask_user` is decided by the run (`asks`,
below), because a tool the run cannot offer must not be a setting an agent can turn on.

Narrowing is for focus and cost. The catalogue sits in the cached prompt prefix, and a shorter
catalogue is money not spent explaining tools nobody will call.

The filter has to reach every question the registry answers: the catalogue in the prompt, the
sections a domain wrote, the schemas a run may disclose, and the two checks (`Visible`, `Get`) that
decide whether a name is callable. One method, `ToolRegistry.For(names, asks)`, returning a narrowed
registry, is better than a parameter on five methods: the narrowed registry is the thing the run
holds, and a missed method is a compile error rather than a tool that leaks.

A provider's `Instructions()` survives only when at least one of its tools does. A paragraph about
memory in a conversation with no memory tools is a prompt teaching a model to call what it cannot.
A name in `tools` that no longer exists is dropped at run time rather than refused: a provider
removed from a deployment must not make every agent that mentioned it unusable. A name that never
existed is a validation error when the agent is saved.

## Asking

`ask_user` is a property of the run, not of the agent. An interactive conversation may stop and ask;
an agent may say `asks = false` for its own reasons — a triage agent that must decide rather than
defer — and every thread it starts inherits that decision. The tool is then absent from the
catalogue and its prompt section is not appended, because a tool the run cannot offer must not be
advice the model is given.

## Context

`context` is a builtin tool, not a line in the system prompt. It returns the current date and time
in the server's zone, the UTC offset, the same instant in UTC, the weekday, and the interface
language the request asked for.

The prompt is a cache prefix, so a clock written into it would be rewritten on every step and would
invalidate the transcript behind it. A result here is one more message after the prefix, which the
next request reuses like any other.

A conversation includes it by default. An agent includes it when its allowlist does: an agent that
kept "every tool" does, and one narrowed to the datasets does not until somebody adds it. The
language is a hint, not an instruction — the model still answers in the language the person writes
in — and the zone is the server's. A per-person time zone is not stored anywhere yet, so the
answer can say which zone it used.

## Ownership

An agent belongs to the person who made it. Creating one needs `ai:agents:create`; reading, editing
and deleting it need only being its owner, because it holds nobody else's data.

Sharing is a later layer and it is a grant, not a copy: a person or a group may *use* an agent, and
every run still uses the runner's own permissions. There is no "run as the author" mode, for the
same reason there is no system account: an agent carrying its author's authority would be a way to
lend a permission, and permissions here are not lent.

Deleting an agent leaves its threads. `conversations.agent_id` is `ON DELETE SET NULL`, and the
conversation keeps `agent_name` and the copied configuration, so the transcript still says what
wrote it.

## Not this

- **Not a workflow.** It has no steps, edges, variables or branch. Its orchestration is the loop
  `docs/run.md` describes: the model chooses the next tool from the catalogue. A graph is a
  different product; this one does not grow one.
- **Not a subagent.** An agent cannot call another agent in the first version: the recursion has no
  natural bound, and the cost of a run that spawns runs is a budget nobody can state.
- **Not a live binding.** Editing an agent changes what the next thread is made of, never a thread
  that already exists.
- **Not a place to store knowledge.** Memory belongs to a person and notes to a thread
  (`docs/memory.md`); datasets are what an agent asks questions of. An agent carrying a private copy
  of either would be a second place for the same fact.

## API

| Method | Path | Permission |
| --- | --- | --- |
| `GET` | `/api/tools` | signed in; the registry's selectable tools, grouped by source |
| `GET` | `/api/agents` | signed in; the list is the caller's own |
| `POST` | `/api/agents` | `ai:agents:create` |
| `GET`, `PATCH`, `DELETE` | `/api/agents/{id}` | ownership |
| `POST` | `/api/agents/{id}/conversations` | `ai:conversations:create`, and ownership of the agent |

`PATCH` takes `expectedVersion` and `DELETE` takes `?version=`, like every other mutable record.

Starting a thread this way is the ordinary `POST /api/conversations` with `agentId` set. The
separate path exists so a page can say "start this agent" without building a conversation body;
both end in the same service call.

## Where it shows up

- The rail gains a second workspace beside the conversations: an agent list and, next to it, one
  scrolling editor. It is a routed master-detail page (`/agents`, `/agents/new`, `/agents/:id`)
  rather than a panel that swaps the chat sidebar out, so the list stays put while a document is
  being edited and Back means what it looks like.
- The editor's sections are identity, model, instructions, tools, conversation starters and
  advanced, in one column, with a strip of links under the bar that jumps to each. The bar itself
  holds the name, the model summary, the dirty marker, Save and Start chat.
- Starting a chat is a button in that bar. The conversation is created by the server with the
  agent's configuration copied into it; the page does not build the thread. Its title is the
  agent's name, its head carries a chip saying which agent it came from, and a blank thread shows
  the starters.
- The transcript is untouched by any of this. There is no agent badge on a message, because the
  message already records the provider, model and usage that produced it and the conversation
  records what it was made from.

## Rollout

**P0 — built.** `agents`, its store and service, the CRUD routes, the six new conversation columns
(`agent_id`, `agent_name`, `agent_version`, `tools`, `asks`, `starters`), `ToolRegistry.For`,
`GET /api/tools`, the routed editor, the builtin `context` tool, and a thread that says what it was
made from.

P1 adds sharing. P2 adds configuration history, if the copy turns out not to be enough — it usually
is, because the conversation holds the instructions themselves rather than a pointer to them.

## Today

The record, the editor and the filtered registry exist. An agent can be created, edited, used for a
thread and deleted; the thread keeps its copy and its provenance after the agent is gone. The tools
section draws the sources the registry reports, the run sends only the schema it has read, and a
run that cannot ask has neither `ask_user` nor the paragraph teaching it to. The context tool is
one card among them: a conversation gets it, an agent chooses it.

## Open

- Whether a published agent — one an administrator curates for everyone — is a grant to a group or
  a fourth visibility state. A grant says the same thing with a table that already exists.
- Whether starters are per-locale. Today they are content in the author's language, like the name
  and instructions; a locale map with a default is the shape to add when an agent can be read by
  somebody who does not share its author's language, not an entry in the UI catalogs.
- Whether an agent may pin a dataset, so a thread about sales cannot be talked into asking about
  payroll. The tool already checks permissions; this would be scope, not security.
- Whether "start a thread with the agent as it is now" deserves a button on the old thread, or
  whether the old thread is simply history.
