# Run

One user message starts a run. Everything the model does before it answers happens inside
it: the steps, the tool calls between them, the reason it stopped.

A **step** is one upstream call. A run of one step is the common case; a run of twelve is a
model that keeps looking things up. Steps roll over whenever the model asks for a tool, and
each step reserves its own reply row, so a step's text keeps its own place in the transcript
instead of being appended to the one before it.

## Stop reasons

| Reason | Meaning |
| --- | --- |
| `answered` | the model produced an answer and asked for nothing else |
| `awaiting_input` | the run is paused on a question, resumable |
| `call_budget` | the step count ran out; the last text is still kept |
| `cancelled` | a reader stopped it; text so far is kept as `partial` |
| `error` | the upstream call failed; what arrived before it is kept |

The reason belongs in the run's record rather than being inferred later from the shape of the
transcript. Today nothing stores it: what survives each ending is the message's own status
(`complete`, `partial`) and, for a parked run, the call's `awaiting_input`.

**A failed call is an ending, not a detour.** There is no fallback to another provider: a
silent retry elsewhere would make the transcript claim something produced an answer that did
not. Same for the model — a conversation that changes models changes when its reader changes
it, not when a call fails.

## Budgets

The executor limits a turn to 1,000 model steps. One step can request several
tools. Exhausting this limit produces `tool_budget`.

Each request also has a [context budget](context.md#what-happens-before-a-model-call).
The executor measures the projected input, reserves room for the answer, and
reduces or summarizes history when necessary. The current question and each
tool exchange stay intact. If the required input still exceeds the budget,
the turn fails with `context_window_exceeded`. The transcript remains available.

## Cancellation

A reader stops a run by recording a request against it. Whoever is writing the run — this
process or another one — polls for that request between steps and inside a running tool's
context.

A closed connection is a different thing and is **not** treated as a stop: a proxy can keep
one alive, and once reads become polling there is no connection to close. What a closed
connection does mean is that the text already arrived still has to be written down, which is
why the writes that finish a turn run on a context of their own.

## What survives a run

- Text produced before a tool call, even if the run then fails.
- Partial text from a cancelled or failed run, marked `partial` with a reason.
- Every tool call, whether or not its result is still in context.

## Not this

- A run does not decide what the model may see — that is context.
- A run does not execute tools itself; it hands them to the dispatcher.
- A run does not spawn other runs. Parallel tool calls are still one run.

## Open

- Whether a run that stops at `tool_budget` can be continued explicitly ("keep going") as
  a new run over the same context.
- Whether the deadline is per tool, per run, or both.
