# Ask

A run that needs a decision from a person stops and asks, then continues with the answer.
Without this, a model either guesses or refuses; neither is a good outcome for a question
like "which dataset did you mean".

## Shape

`ask_user` is a builtin tool whose result is not a value but a pause.

```
model calls ask_user(question, options?, kind)
run stops with reason "awaiting_input", the question is shown
the next message resumes the run with the answer appended
```

Three kinds, each with a different rendering:

| Kind | The person does | The model gets back |
| --- | --- | --- |
| `choice` | picks one of a list | the chosen option |
| `free` | types text | the text |
| `confirm` | approves or refuses a proposed action | approval, or refusal with a reason |

## Interactions

A parked question has three ways out, and they are not three flavours of the same thing —
each leaves the run in a different state.

| | What the person does | What the run does | What the model reads |
| --- | --- | --- | --- |
| **Confirm** | picks rows, or writes an answer | resumes with the answer as the tool result | the chosen values, or the text |
| **Skip** | declines to answer | resumes with a skipped result | `{"skipped": true}` |
| **Close** | puts the question away | **stays parked**; nothing is sent | nothing — it is still waiting |

**Skip is not "you decide".** It is "not answering now". The model resumes and has to
carry on without the answer, so its prompt tells it to ask only about things it can
proceed without — and to say how it will proceed if the answer does not come. Treating a
skip as delegation would hand it a decision the person explicitly did not make.

**Close is not a skip.** It is local: the panel collapses so it stops covering the
composer, and the conversation stays `awaiting_input`. Reopening it — from the transcript,
or by asking again — shows the same question with the same options. It spends no tokens
and changes no state, which is what makes it safe to do by accident.

The difference matters on reload: a skipped turn resumes with a receipt saying it was
skipped, while a closed turn comes back asking.

### Where they live

- Confirm is the footer action, and it is the only one that is ever disabled (nothing
  chosen, nothing written).
- Skip is beside it, always available: a question nobody may decline is not a question.
- Close is on the panel's edge, not in the footer — it acts on the panel, not on the
  answer.

### Consequences worth writing down

- A skipped question still produces a tool-call row, marked skipped: the transcript shows
  that somebody was asked and declined.
- A closed question produces nothing new; the row stays `awaiting_input` until it is
  answered, skipped, or the conversation is abandoned.
- Skipping does not close the door: the model may ask a narrower version again in the same
  run, which is usually better than a re-used question.
- A question with no options still has all three: write an answer, skip, or close.

## What it owns

- the pause: the run is not failed, not cancelled, and not re-asked from scratch;
- the pending question, so a page reload still shows it;
- the resumption: the next message continues the same run, same context, same transcript.

## Who answers

Resumption uses the identity of whoever sends the next message, not the identity that
started the run. A shared conversation is not a shared session: the answer is an action
taken by the person who took it, and their permissions apply to whatever follows.

## Not this

- Not a way to ask permission for something the model could have decided. If a question can
  be answered from the conversation, asking is a bug.
- Not blocking forever: a pending question that nobody answers expires with a reason,
  rather than holding the run open.
- Not a UI concept. How the question is rendered belongs to the surface; the harness only
  knows that a question is pending and that some answer arrived.

## Today

`ask_user` exists and suspends: the tool returns an `Await` value (question, options,
multiple), the engine recognises it, marks the call `awaiting_input`, and ends the request
with an `awaiting` event instead of `done`. The pending question carries the parked call's
id, so a client can key the panel on it.

Resumption is the next message: if the conversation has a call waiting, that message becomes
the tool's result and the run continues — no new turn is started, and the identity is
whoever answered.

Skip is `POST /conversations/{id}/skip`, a streaming endpoint like the message one: it
finishes the call with `{"skipped": true}` and resumes the same run. It is the same code
path as an answer with an empty one, which is why it needed no new machinery in the engine.

Close is client state and nothing else: the panel collapses to a chip in the thread, the
server keeps the call `awaiting_input`, and reopening shows the same question with the same
options. It costs no request, so it is safe to do by accident.

Missing: expiry, validation of an answer against the options offered, and `kind` — the tool
takes `options` + `multiple` today and has no semantic notion of choice / free / confirm.

## Open

- Expiry: how long a pending question survives, and what the run does when it expires.
- Whether an answer can differ from the options offered (free text on a `choice`) or must
  be validated against them.
- Whether a pending question is visible to other members of a shared conversation.
