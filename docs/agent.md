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
| `name`, `description`, `icon` | what a person picks it by; name and description are maps keyed by content language |
| `system_prompt` | how it works; one prompt shared by every language |
| `default_locale` | which content language is the fallback; the default name is unique per owner |
| `provider_id`, `model_id` | who answers |
| `context_window`, `reasoning_effort` | how much it may read, and how hard it thinks |
| `tools` | which capabilities it may reach for |
| `asks` | whether it may stop and ask a person |
| `starters` | up to four questions per content language, shown on a blank thread |
| `owner_id` | whose it is |
| `visibility` | who may use it beyond the owner: private (grants) or platform |
| `version` | the optimistic lock every mutable row carries |

The set is deliberately the conversation's own columns plus the decisions a template needs: a
name, an owner, a tool allowlist, and who may use it. An agent that could say something a
conversation cannot is a second run path, and the second run path is where the two drift.

## The copy, not the pointer

Starting a thread from an agent **copies** the configuration into the conversation and records
where it came from: `agent_id`, `agent_name`, `agent_version`. The conversation is the record; the
agent is a template. The version is the agent row's lock number at the moment of the copy — a label.
What the thread was written under is the copied text, not the number.

The copy is resolved for the reader at that moment: the title and `agent_name` use the reader's
language, then the agent's default. The `system_prompt` is copied as the one shared string. The
starter map and its default locale are copied whole, so a blank thread can still switch language
without the agent. A later edit never rewrites any of it.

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

## Content languages

`name` and `description` are maps keyed by a content language, and `starters` is a map of those
languages to up to four questions. `default_locale` names which of them is the fallback. The content
languages are the interface languages the build shows (`en` and `zh` today; `domain.ContentLocales`
and the frontend catalog are the two halves of that list). There is no `*` bucket: a fallback is a
language, not a fourth thing that can drift from every real translation.

A reader resolves a value by exact language, then base tag, then `default_locale`. The conversation
title and `agent_name` are resolved at creation and stored as strings; the system prompt is copied
unchanged; the starter map and `agent_default_locale` are copied so the blank thread can resolve per
reader. No machine translation happens at render time: what is shown is what the author wrote.

The name is special in one way: the unique index is on the default language's name, so a row has one
identity even when it has several names for reading. Changing the default locale or the name in it
can conflict with another agent and is validated like any other rename; translations do not affect
uniqueness.

Instructions are deliberately **not** in the content map. The system prompt is behaviour, not
reader-facing copy: one prompt is copied to every thread, and the model is asked to answer in the
reader's language. Translating the prompt would make each language a different agent, with its own
behaviour and its own testing burden. An author who truly needs different behaviour should make a
second agent, not a second translation of the prompt.

The editor has **one** content-language switch in the bar under the section links. It applies to
Identity and Starters together; Instructions stays one shared prompt. The default language is
chosen in the same bar. Each language tab shows whether it has any content. The interface language
(`facetivo.locale`) is a different control: one is "which language am I editing", the other is
"which language is this browser showing".

Existing content is Chinese, so the migration makes `zh` the default for old rows. New agents start
with `en`, the platform's default interface language, and the author can change it before saving.

## Ownership

An agent belongs to the person who made it. Creating one needs `ai:agents:create`; editing,
deleting, and deciding who else may use it need being its owner. The owner remains the only editor.

There are two ways to let somebody else use an agent, and they answer different questions:

- **A grant** names a person or a group. A group is a named set of accounts (`groups`,
  `group_members`), not a role: it answers "which people belong together", and a grant to it is one
  decision for all of them. Grants live in `agent_grants`, one row per principal.
- **`visibility = platform`** is the agent's own column. Every active account may use it, so the
  page can say "open to the platform" without reading a special row out of a grants table.

A grant is *use*, not *edit*. A grantee can read the agent and start a thread from it; the editor
opens read-only for them, and the API refuses `PATCH`, `DELETE`, and the grant list. Reading the
instructions is part of using an agent, which is why a private agent's prompt is not a secret from
the people it was shared with.

Every run is authorized as the person running it, never as the author. A shared agent's tools are
checked against the runner's permissions; there is no "run as the author" mode, for the same reason
there is no system account. Deleting an agent leaves its threads. `conversations.agent_id` is
`ON DELETE SET NULL`, and the conversation keeps `agent_name` and the copied configuration, so the
transcript still says what wrote it.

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
| `GET` | `/api/agents` | signed in; every agent the caller may use — own, granted, platform |
| `POST` | `/api/agents` | `ai:agents:create` |
| `GET` | `/api/agents/{id}` | the caller may use it; `access` says how |
| `PATCH`, `DELETE` | `/api/agents/{id}` | owner |
| `GET` | `/api/agents/share-targets` | signed in; people by name, groups the caller may name |
| `GET`, `PUT` | `/api/agents/{id}/grants` | owner; the PUT replaces the whole list |
| `POST` | `/api/agents/{id}/conversations` | `ai:conversations:create`, and the caller may use the agent |

`PATCH` takes `expectedVersion` and `DELETE` takes `?version=`, like every other mutable record.

Starting a thread this way is the ordinary `POST /api/conversations` with `agentId` set. The
separate path exists so a page can say "start this agent" without building a conversation body;
both end in the same service call.

## Where it shows up

- The rail gains a second workspace beside the conversations: an agent list and, next to it, one
  scrolling editor. It is a routed master-detail page (`/agents`, `/agents/new`, `/agents/:id`)
  rather than a panel that swaps the chat sidebar out, so the list stays put while a document is
  being edited and Back means what it looks like.
- The editor's sections are identity, conversation starters, model, instructions, tools, sharing
  and advanced, in one column, with a strip of links under the bar that jumps to each. Identity and
  starters sit next to each other because they share the content-language switch above; the switch
  is fixed under the section links, so changing language never means scrolling back to the top.
  The bar itself holds the name in the selected content language, the model summary, the dirty
  marker, Save and Start chat. The default-language choice sits beside the switch and drives the
  name, description and starters together; instructions stay one prompt for all languages. A
  shared agent opens with the same sections minus sharing, read-only, with no Save and no delete.
- Sharing has two rows: visibility (private or platform), saved with the form; and a dialog for
  people and groups, which writes the grant list whole. The list shows a Shared or Platform tag on
  an agent that is not the reader's own.
- Starting a chat is a button in that bar. The conversation is created by the server with the
  agent's configuration copied into it; the page does not build the thread. Its title is the
  agent's name, its head carries a chip saying which agent it came from, and a blank thread shows
  the starters.
- The transcript is untouched by any of this. There is no agent badge on a message, because the
  message already records the provider, model and usage that produced it and the conversation
  records what it was made from.

## Rollout

**P0 — built.** `agents`, its store and service, the CRUD routes, the agent-snapshot conversation
columns (`agent_id`, `agent_name`, `agent_version`, `agent_default_locale`, `tools`, `asks`,
`starters`), `ToolRegistry.For`, `GET /api/tools`, the routed editor, the builtin `context` tool,
sharing (visibility and grants), content languages for name, description and starters, one shared
system prompt, and a thread that says what it was made from.

P1's remaining piece is an administrator-curated published set. P2 adds configuration history, if
the copy turns out not to be enough — it usually is, because the conversation holds the instructions
themselves rather than a pointer to them.

## Today

The record, the editor and the filtered registry exist. An agent can be created, edited, used for a
thread and deleted; the thread keeps its copy and its provenance after the agent is gone. It can be
shared with people, with groups, or opened to the platform; a shared copy is read-only and runs as
its reader. The tools section draws the sources the registry reports, the run sends only the schema
it has read, and a run that cannot ask has neither `ask_user` nor the paragraph teaching it to. The
context tool is one card among them: a conversation gets it, an agent chooses it. Names,
descriptions and starters are written in as many content languages as the build shows, with one
default language; the page and the conversation title pick the reader's language, then that default.
Instructions are one shared prompt, not a map.

## Open

- Whether a grant should ever carry edit, or the owner is always the only editor. Today the second:
  sharing an agent is lending a way of working, not the pen that wrote it.
- Whether an administrator-curated published set (as opposed to an owner opening an agent to the
  platform) is wanted; the platform column already answers "everybody".
- Whether an agent may pin a dataset, so a thread about sales cannot be talked into asking about
  payroll. The tool already checks permissions; this would be scope, not security.
- Whether "start a thread with the agent as it is now" deserves a button on the old thread, or
  whether the old thread is simply history.
