# Context

What the model sees on a given step, and the arithmetic that decides whether it fits.

## What goes in

| Part | Source | Changes per step |
| --- | --- | --- |
| Instructions | the conversation's system prompt, then the harness's own | no |
| Tool catalogue | the registry, in the prompt: a name and one sentence each | the ready/deferred split moves |
| Tool schemas | the request's `tools`: only what this run has read | when a schema is read |
| History | the conversation's messages, in `seq` order | yes |
| Tool results | inside history, as `role = 'tool'` | yes |

## The budget (not implemented)

There is no budget check yet: history goes to the provider whole, and a conversation that
outgrows the window fails there rather than here. What is decided, for when it exists:

- The budget comes from the conversation's `context_window`, not from the model's maximum —
  a thread pinned at 128K should behave like a 128K thread, not like one that happens to be
  usable up to 1M.
- Remedies run cheapest first: drop stale tool results, then summarise older turns, then
  refuse the step with a reason the caller can act on. Truncating a single message
  mid-sentence is not on that list: half a sentence is worse than a summary.
- Counting is an estimate and stays one. It exists to choose between those remedies; it is
  not a billing figure — that comes from the provider's own usage report, per message.

## The shape an endpoint accepts

Choosing what to send is not enough: a transcript can be the right length and still be
refused. These four rules are the wire's, not ours, and every one of them is a 400 rather
than a silent repair.

| Rule | Why the vendor refuses it |
| --- | --- |
| An assistant turn must have text, tool calls, or both | "content or tool_calls must be set" — an empty turn is not a thing that happened |
| A `tool` result must answer a call the transcript shows being made | a result whose call is missing has nothing to attach to |
| A call's `arguments` must be a JSON object | an empty string is not JSON; a call with no arguments sends `{}` |
| In thinking mode, every assistant turn hands back its `reasoning_content` — empty included | the vendor needs it to continue the reasoning it started, and the field's *absence* is what it objects to, not its emptiness |

The last one is the one that reads like a contradiction and is not: a model can think
nothing and still require the field saying so. It applies to a request carrying `tools`,
which is every request of a run — so the field goes out on every assistant turn of a run,
whether or not it called anything.

The consequence for storage: an assistant turn that only called tools is kept as a row
with empty text and its calls beside it, and `reasoning` is a column, not a display
nicety. Dropping either on the way in produces a conversation that cannot be continued —
not one that reads differently.

## Not this

- Context does not decide what a tool means, or what a skill says. It assembles.
- Context does not rewrite the transcript. Summaries live beside it, not in place of it.

## Today

History is sent whole, in `seq` order, with the conversation's `system_prompt` in front and
the harness's own instruction behind it: the tool catalogue, how to read a tool's arguments,
and when a question is worth a turn. Each assistant turn carries the calls it made and its
own `reasoning`, so the transcript is accepted by a real endpoint rather than only by a
permissive one.

The request's `tools` carries only what the run has read — see `docs/tools.md` — so the
catalogue is in the prompt and the schemas are on demand.

No budget check and no summarisation: a long conversation is passed to the provider as-is
and either works or fails there.

## Open

- Whether the estimate is one counter updated per step, or recomputed per step.
- Whether a summary is stored as a message (visible in the transcript) or beside it
  (invisible but used).
