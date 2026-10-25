# Memory

Memory is what survives a conversation. A note belongs to the person who asked for it, not
to the thread it was written in: closing a thread, or losing it, does not lose the note.

## What a memory is

One row, one fact, in one or two sentences. It is a note, not a document — which is why the
size limit is 2000 characters and why there is no chunking, no embedding, and no retrieval
pipeline behind it.

| Field | Meaning |
| --- | --- |
| `content` | the note itself, written so it stands on its own |
| `sourceConversationId` | where it came from, for tracing. Not an owner, and not a scope |
| `createdAt` / `updatedAt` | when it was kept, and when it last changed |

## Matching

`ILIKE '%query%'` — a substring, case-insensitive. The same match is used by the API, by the
console's search box, and by `memory_search`, so what a person finds by typing a word is what
the model finds by asking for it.

This is the whole of retrieval for now. A memory that needs to be found by meaning rather
than by text would be a different feature, with a different cost, and it is deliberately not
this one.

## Tools

Three, and they are **deferred** like every other domain tool: named in the prompt with one
sentence each, made callable by reading their arguments once with `tool_schema`, resident for
eight turns after the last read or call. A model cannot use a tool it has not heard of, so the
name is always in the prompt; the arguments are the part worth not paying for until the
conversation turns to remembering.

| Tool | Arguments | Does |
| --- | --- | --- |
| `memory_search` | `query`, `limit` | substring match over the caller's notes |
| `memory_put` | `content` | keeps a note, stamped with the conversation it came from |
| `memory_forget` | `id` | removes one note by id |

The section of the prompt that says *when* to reach for these comes with the tools, from this
domain — `docs/tools.md` explains why the harness does not write it. It carries the part a schema
cannot: write a note that stands on its own, keep only what the person said and not what was
inferred, search by a word rather than by a sentence.

Tools read the owner from the run's context. A model cannot ask for someone else's memory,
because there is no argument in which to ask.

## Notes: the same idea, scoped to a thread

A note is a conversation's own scratchpad. Same shape, same substring match, different owner
and lifetime: it goes when the thread goes, and it is **never injected into a request** — a
note is found by asking for it, which is what keeps a long conversation from carrying every
note it ever wrote.

| Tool | Arguments | Does |
| --- | --- | --- |
| `note_search` | `query`, `limit` | substring match over this thread's notes |
| `note_put` | `content` | writes one down |
| `note_forget` | `id` | removes one by id |

The tools read the conversation from the run's context, so a model cannot reach another
thread's notes for the same reason it cannot reach another person's memory: there is no
argument in which to ask.

Notes are read and written under `/api/conversations/{id}/notes`, gated by ownership of the
conversation rather than by a capability — whoever may read a conversation may read what it
wrote down.

A note is what makes a compaction safe: when older messages are replaced by a summary, the
summary says so and points here, which is the one place that still holds what somebody asked
to keep. See `context.md`.

## API

| Method | Path | Permission |
| --- | --- | --- |
| `GET` | `/api/memories?query=` | signed in — it is your own list |
| `POST` | `/api/memories` | signed in — it is your own note |
| `PATCH` | `/api/memories/{id}` | the note's owner |
| `DELETE` | `/api/memories/{id}` | the note's owner |

A memory is the reader's own list, so neither reading nor writing it is a capability — not even the
write, which is the one that changes what the assistant will say next time.

## Where it shows up

The plus in the composer's left corner opens the list of things that can be attached to a
turn. Memory is the first — and so far the only — entry: it opens a dialog with the notes,
a text search, a field to add one, and a way to throw one away.
