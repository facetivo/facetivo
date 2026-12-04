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
| Working-out | `messages.reasoning`, from the turn in hand only | the boundary moves with each new question |

### Handbook entries in a conversation

A conversation can adopt a playbook and apply multiple guidelines. These are instructions for how
to work. Selecting a different playbook replaces the current one. Slash keys still select playbooks
and guidelines from the current workspace.

Group settings can select default briefs, a playbook and guidelines. An agent inherits this selection
and can add or exclude individual briefs and guidelines, replace the playbook, or explicitly start
without a playbook. A new conversation records its effective defaults at creation, alongside its
other agent settings. The conversation can still adopt or remove instructions. Default briefs are
available for the Agent to consult when relevant using their published text.

Briefs are reference material. The Handbook picker attaches up to five published briefs to a
single message. The row keeps their titles, links and versions, and the current turn receives the
complete referenced body with its source, scope and effective dates. The worker checks access
before passing the evidence to a model. Later turns keep the reference metadata in their history.
Agent can find current workspace briefs with `brief_search` and read them in full with `brief_read`.

### The working-out of earlier turns is not sent

Reasoning is stored on the reply row and read back by the page, live and again when a thread is
opened. The model is not that reader. It answers the last thing a person said, and everything
thought before that is text it pays for on every turn and can do nothing with — in one real
thread that was as many characters as every answer in it put together, and it is charged to the
window the budget is measured against.

So it goes out for the turn in hand and not for the turns before it, decided at the one place
where requests are built (`requestMessages`), never by rewriting what is stored. The turn in hand
keeps its own because a model midway through a tool loop is entitled to the reasoning behind the
call it just made. The field itself is still sent, empty: a vendor in thinking mode objects to a
transcript that leaves `reasoning_content` out, not to one that says nothing was thought.

This is the first thing that happens to a transcript and it happens before anything is measured,
because it is free and it is the one pass that makes the conversation easier to read as well as
shorter.

The summary call gets the strongest form of it: every turn without its working-out, including the
one turn that would otherwise keep its own. A compaction is a handover of what was said and
decided, and how it was arrived at is not part of a handover — a summary that keeps the reasoning
hands on the wrong half. It is also the one call where nothing in the transcript is being
continued, so there is no turn in hand to protect.

## The budget

The budget comes from the conversation's `context_window`, not from the model's maximum — a
thread pinned at 128K behaves like a 128K thread, not like one that happens to be usable up
to 1M.

The trigger is **three quarters of the window**. The window is in tokens and this process does
not count tokens, so the trigger is measured in characters — and the conversion is measured
too, not assumed: the endpoint reports what the last request cost, and the characters that
produced it give the ratio for this conversation, in this language, with these tools. Three
characters per token is right for English prose and wrong by a factor of two for Chinese; the
cost of getting it wrong is a compaction that never fires while the window fills.

Before the first reply there is nothing to measure, so three is used until there is. A ratio
outside one to six characters per token is not trusted — a flat-rate prompt or an estimated
usage — and three is used instead.

### What runs today: a summary

When the budget is exceeded, the conversation is replaced by a summary of itself **before a
step is sent** — the first step of a turn, or any step after it: a run grows between steps,
and a step carrying three tool results can be the one that no longer fits.

- everything before the last thing the person said is summarised — the turn in hand is never
  part of what a compaction takes away;
- it is refused when it would replace less than half of the conversation: a call that buys
  nothing is money spent carrying the same conversation;
- the summary is written as a message of the conversation with `replaces_through` set to the
  seq it stands in for. A request is that summary followed by everything after the seq it
  stands in for — the summary is placed first by what it is, not by when its row was created,
  because a compaction inside a turn is written after rows that belong after it. **Nothing is
  deleted**: what the thread said is a record, what a request carries is a decision about that
  record, and the page still shows every message;
- the cut is the last thing the person said, so the work the model is in the middle of stays
  whole — **unless the turn itself no longer fits**, which a long run interleaving tool calls
  can reach. Then the cut moves inside the turn: the newest exchanges are kept, chosen from the
  end until what remains is under budget, and it never starts the kept part on a tool result
  (that answers a call which is now inside the summary, and providers refuse it). The question
  being answered survives in the summary rather than verbatim.

The summary is written under an instruction that asks for state rather than narration: what
was asked for, what was decided, every constraint anybody stated, the facts that were
established, and where the work stands. It is preceded by a line that says what it is and what
is gone, and points at the two places that can still reach the rest — `note_search` for this
thread's notes, `memory_search` for what is remembered across threads. A summary that does not
say it is one leaves its reader answering confidently from a reconstruction.

A compaction is best effort. If the summary cannot be written the conversation is left as long
as it was, and the request that follows fails on its own terms — a failure the reader can see
and retry — rather than the turn being lost to housekeeping.

### What does not run yet

Dropping stale tool results, which is cheaper than a summary and comes first on the list. It
matters for conversations that are long because of what tools returned, not because of what
was said.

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

The budget is enforced and the summary is written, both before the step that needs them. The
turn's two moments go out on the stream (`compacting`, `compacted` — see
`docs/chat-stream.md`), which is what lets the page draw the seam where the cut is: the line
says it is working while the summary call runs, then stands there afterwards with the summary
behind a hover.

## Open

- Whether the estimate is one counter updated per step, or recomputed per step.
