# Tools

A tool is one capability the model may call. This file is about the *protocol* — how a
tool is described, offered, dispatched and answered. What a tool *means* is not here; that
belongs to whoever wrote it.

## Sources

One registry, three sources. Nothing above the registry knows the difference.

| Source | Who writes it | Examples |
| --- | --- | --- |
| `builtin` | the harness itself | `ask_user`, `load_skill` |
| `domain` | a platform domain, permission check included | `dataset_ask`, `workbench_put` |
| `openapi` | derived from an imported spec | an internal service's operations |

**The protocol is the harness's; the meaning is not.** A domain tool carries its own
permission check. The dispatcher calls the domain's service and never becomes a second
authorization path, and never re-implements a domain rule on the way through.

An `openapi` source is an import, not a proxy: operations are chosen at import time, each
bound to a name, a description and the credential it uses. What the spec does not say
(descriptions, examples, which parameters are required) is not invented at call time.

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

**The prompt is the catalogue.** Every step's instructions list the tools that exist — a
name and one sentence each — and say how to learn more. A model cannot ask for what it does
not know is there, so the list is in the prompt rather than inferred from the request.

**The schema is how it learns the arguments.** `tool_schema` takes a name and returns the
contract: the JSON Schema, the description, and the right to call it from the next step on.
It is the disclosure mechanism, not the disclosure itself — a skill catalogue, a permission
check, or a tool that explains itself in prose would all be others.

```
prompt:      ask_user, tool_schema are callable; dataset_ask exists, arguments unread
step 1       call tool_schema("dataset_ask")  → contract, and it becomes callable
step 2       call dataset_ask(...)            → the actual work
```

Thirty tools with full schemas, resent every step, is the whole context budget. Two lists in
the prompt and one schema on demand is a catalogue. What it costs is a step per tool first
used — which is the trade: a schema sent and unused is paid for on every step, a schema read
is paid for once.

Two tools are always offered: `ask_user` (a run that cannot ask is stuck) and `tool_schema`
(asking for a tool's arguments is the door). Everything else — builtin or not — waits to be
read. A call to a tool whose arguments were never read is refused with a result saying so,
rather than run on guessed arguments.

Right now nothing is deferred: the registry holds those two tools and no others, so the
prompt's catalogue has a single "Ready to call" list and the mechanism is dormant. It is kept
rather than removed because the first tool that is expensive to describe — a domain tool, an
imported operation — will need it, and the shape it imposes on the loop is cheaper to keep
than to add later.

## Dispatch

```
call → look up by name → validate arguments against schema
     → permission check (the tool's own) → run with deadline
     → result, truncated to a budget the model can afford to read
```

- An unknown or disabled tool is a result: `{"error": "unknown tool"}`.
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

## Not this

- MCP is not a source here. The transport has churned and the parts that matter — auth
  binding, per-tool permissions — are left to the implementer. The registry is an
  interface so a fourth source stays cheap; nothing else depends on the decision.
- A skill is not a tool. A skill is content — instructions, optionally with scripts and
  resources — that changes how the model works on a problem; `load_skill` is the tool, and
  it is not built either. Loading a skill grants instructions, not trust, and not a sandbox.
- Tools do not carry conversation state. What a tool needs to know comes in its arguments.
- Tools do not assemble context or decide what the model sees; that is not their job.

## Today

The protocol exists end to end for `builtin`: two tools (`ask_user`, `tool_schema`), schemas
derived from each tool's Go input struct rather than hand-written, `tool_calls` reassembled
from stream fragments, dispatch, a recorded row per call, and the result re-entering the
transcript as a `tool` message. A turn runs up to eight steps.

The deferred catalogue is what that shape was for and it exists: the prompt carries the list,
`tool_schema` carries the arguments, and the request carries only what this run has read. It
has no member today — both tools are always on — which means the two-loop path (read, then
call) is exercised by tests rather than by ordinary use until a domain tool lands.

A tool's schema coming from its argument type is the property worth keeping: the decoder
refuses unknown fields, so what the model is told and what the tool accepts are the same
struct.

A call survives a second step because both halves of it are stored and both are sent back:
the call rows are read per reply row, and a thinking model's own working-out is stored
beside its text so it can be handed back. DeepSeek in thinking mode refuses to continue
without that, and refuses a transcript that omits the field even when the model thought
nothing — see `docs/context.md`.

Missing: `domain` and `openapi` sources, the two-level catalogue, result truncation, and any
UI that shows a call rather than only the text around it.

## Open

- Deferred catalogue: does opening one tool's schema evict another, or accumulate until a
  budget forces eviction?
- `openapi` tools: bind one resource per imported operation at import time, or map
  operations to resources when a call arrives?
- Where the argument-schema subset is enforced — at registration, so a bad tool never
  reaches a step, or at call time.
