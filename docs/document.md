# Document

A page is a row of text in a tree. There is no block model: the body is what an editor edits, what
a search reads and what a renderer draws, so there is one representation rather than three that
have to be kept in agreement.

## Two formats, one column

| Field | Answers |
| --- | --- |
| `title` | the name shown to readers in the directory, document and conversation attachment |
| `slug` | space-scoped name used by Agent tools, generated from the title unless supplied in the create request |
| `format` | how `body` is read: `markdown`, or `html` |
| `body` | the page itself, as text, in either format |
| `parent_id`, `position` | the tree, and the order somebody put the siblings in |
| `owner_id` | whose it is |
| `version` | the optimistic lock every mutable row carries |

`format` belongs to the page rather than to the reader, because it decides what the text *means*:
the same characters read as markdown are not the same page as those characters read as HTML.
Declaring the other format converts nothing. A page that arrives as markup, is declared markdown
and then declared back comes back with every character it arrived with.

The second format exists for the page that is markup rather than prose: an exported report, a
snippet from another wiki, anything that needs a table with a `rowspan` or a `<details>` that
folds. Markdown cannot express those, and converting the page into markdown just to store it would
mean the reader seeing something other than what the author wrote.

## Rendering HTML documents

Opening an HTML document runs its scripts and styles in a sandbox. Editing and version history
use the same renderer when displaying a preview. The reading view shows the published body, or
the draft when the document has never been published and the reader can access it. Conversation
tool cards show a static summary.

```html
<iframe sandbox="allow-scripts" srcdoc="…"></iframe>
```

The frame has an opaque origin. It cannot access the session cookie, local storage or the
parent document. The Content Security Policy permits inline scripts and HTTPS script resources,
such as the ECharts bundle. It blocks `fetch`, XHR and other connections with
`connect-src 'none'`. Live queries go through the host using the reader's session and the
document's workspace. The sandbox also blocks form submission, popups and top-level navigation.

The server stores the source verbatim and records a digest so clients can reuse cached body text
when polling document metadata. Publication and workspace permissions determine which body the
reader can access.

The frame reports its content height to the document pane. Fragment links update the frame's own
hash. If a chart was initialized while hidden, call `chart.resize()` when showing it.


## A filter shared by charts in an HTML report

A report can keep a region or date selection once in the page. Its script chooses which figures
respond and maps the selected value to a filterable field in each query. A note, a company-wide
benchmark or a chart with no mapping can stay as it is. The selection lasts for the open report.

For example, a page can show orders by channel as a bar chart and as a share-of-total chart.
Both can use the same grouped result. Changing region updates one query and draws both charts
from the returned rows. When the second chart needs a different aggregation, it can issue its
own request. Each request still uses the reader's space, dataset access and the query's domain.

Keep each chart instance while the selection changes and call its ECharts `setOption` method.
Give independent queries distinct, stable `label` values. In the document script, capture a refresh
number before the request and check it before showing either the answer or an error. This keeps a
slow request for the previous region from replacing the latest selection. Render empty results
and errors at the affected chart. A reader can keep using the other charts.

## Whose page it is

A page has a **home**: a person, or a group. `documents.group_id` is null for a personal page and the
group's id for a team one.

Personal is private — its owner and nobody else. A group's page is readable and writable by every
member of that group, because groups are flat: `group_members` has no role, so there is no second
question about who may edit.

The tree is one tree per home. `GET /documents` returns every page the reader may see, each node
saying which home it belongs to, and the panel draws a section per home rather than one mixed list
with badges. A page's parent has to be in the same home: moving one into another tree would publish
or hide it without saying so, so `Move` refuses it.

Whoever creates a group is a member of it. A group is also a home for pages, and one its own creator
is locked out of is a group that has to be debugged before it can be used.

Nothing else is shared: no per-page grant, no link sharing, no cross-group visibility. A page written
by a run lands in the home the run was in — the conversation owner's own tree, unless it was written
into a group.

Deleting a group that still has pages is refused (`ON DELETE RESTRICT`). A page is text somebody
wrote, and a deleted group is not a reason to lose it.

## How a page is addressed

Workbench links to a document by its immutable ID at `/s/{space}/doc/{id}`. Renaming its title preserves that link. The library, outline and conversation attachments show the title.

Agent tools resolve the document's `slug` within the conversation's personal or group space. `document_list` supplies the reference used by `document_read`, `document_write`, `document_edit` and `document_insert`. Separate spaces can each have a page named `notes`. A generated name gets a numeric suffix on collision. A conflicting name supplied explicitly to the API returns `document_slug_taken`. The library search also accepts these names.

## Asking for data

A running HTML document can ask for live data:

```js
const answer = await facetivo.ask(
  'select count(*) as orders from "shop-orders-pg"',
  { label: 'region filter' },
)
// { columns: ['orders'], rows: [[600]], rowCount: 1, truncated: false, elapsedMs: 12 }
```

A statement, not a tree: it names the dataset it reads, so the page says one thing instead of two
that have to agree. The second argument names what is being read, in the page's own words. It goes nowhere on success;
it is what a refusal is reported under, because "some fields need attention" does not say which
part of the page is broken.

Pass `{ domainId }` to ask across multiple datasets in one data domain. Use the domain ID reported by the
dataset catalog. Live Markdown chart fences carry the same `domainId` field beside `sql`.

It also says how long the page is willing to wait, in `timeoutMs`:

```js
const answer = await facetivo.ask(
  `select creative_id as creative from "dwd_tracklog_sample_rt" where dt between '${from}' and '${to}'`,
  { label: 'seven-day scan', timeoutMs: 600000 },
)
```

`ask()` makes a direct request for the answer. The page's wait defaults to five minutes and
is clamped to one second through one hour. When the wait expires it rejects with
`code: 'timeout'`, and the server can still finish the query.

The statement is the same one a `chart` fence carries, and the answer is the same answer a chart
receives. A rejected ask throws an `Error` carrying `code` — `dataset_not_found`, `forbidden`, and so
on — and, when the refusal is about the question itself, `fields`: the paths that were refused
(`where[2]`), repeated into `message` as well, so a page that only logs that still reads them. The
page is the only thing that knows what it built, so those paths are what let it point at the clause
instead of reporting that something went wrong. Nothing else is exposed: no SQL, no connection, no
record of who else asked.

### Submitting a background query

`facetivo.submit(sql, { label, domainId })` queues a job and resolves to `{ runId }`.
`facetivo.poll(runId)` reads its current state once and returns `{ status, answer?, error? }`.
Call it again after a delay while the status is `queued` or `running`.
On `succeeded`, `answer` has the same shape as the result of `ask()`. On `failed`,
`timed_out` or `interrupted`, read `error.code`, `error.message`, and any
`error.fields`. Invalid submissions and failed status requests reject with an `Error`.

```js
const { runId } = await facetivo.submit(
  'select count(*) as orders from "shop-orders-pg"',
  { label: 'Order total' },
)
const deadline = Date.now() + 10 * 60 * 1000
while (Date.now() < deadline) {
  const run = await facetivo.poll(runId)
  if (run.status === 'succeeded') {
    render(run.answer)
    await facetivo.release(runId)
    break
  }
  if (run.error) {
    showError(run.error)
    await facetivo.release(runId)
    break
  }
  await new Promise(resolve => setTimeout(resolve, 1000))
}
```

The document controls the polling interval and how long to wait. Each bridge call has a
30-second deadline. Leaving the page stops its requests while an already submitted job can
finish. The submitting frame can poll the result repeatedly until it calls
`facetivo.release(runId)`. Release discards the finished job and result. Unreleased jobs
expire ten minutes after finishing. A reload creates a new frame.

These jobs use the temporary dataset query API. They execute fresh under the connection
and dataset timeouts. The result retains up to 2,000 rows and 2 MiB of row data. Check
`truncated` before treating returned rows as the full result.

**Both paths run as the reader.** The host uses the reader's session and the document's workspace.
For background runs, the worker checks access before executing and the server checks it again
before returning rows. The frame holds no credentials.

The host opens a private `MessageChannel` for each frame. The frame calls `facetivo` over that
channel, and the host makes the authenticated request. Each frame receives its own replies.

Asks made before the port arrives are queued, so a page never has to know about the handshake: the
shim in the head defines `facetivo` before the page's first line runs.

**What a failure is worth handing on.** The pane sees every ask, including the ones a page catches
and swallows, so the pane — not the page — is what reports a refusal. It reports two kinds of line
and keeps them apart: the code, the sentence and the refused paths are the server's; the label and
the clipped question are the page's, and say so. A report that mixes evidence with a description is
one a model believes whole.

The bar's one action is copy. There is no "send to the agent", and that is deliberate on both
counts: a page that could put words in a conversation would be a page speaking to the model in
somebody else's voice, and the reader is the one who knows whether a failure is worth reporting at
all. Copying keeps the decision — and the description of what happened — with the person who saw it.

## What is deliberately not done

**No sanitizing in the API.** The server stores text and has no opinion about tags. A renderer is
where a document is dangerous, so a renderer is where the rules live; an API that also rewrote
bodies would be a second place for the same decision.

**No styles in the scrubbed pane.** A `<style>` in the application's DOM applies to the application:
`body { display: none }` would hide the console, and a page that could name `.wb-doc-head` could
impersonate it. Styling is a property of the frame, so a page that wants its own look is a page that is
run as written.

**No sharing yet.** A page belongs to its owner, and nothing of anybody else's is in it. Sharing
brings its own permission question when it arrives; the format is not part of it.

## Reading and editing

The editor tokenises the body in the format's own language, and the pane beside it draws the same
text with the same renderer the rest of the product uses — one typographic system, so a page and an
answer are not two products wearing one name. The width of the split is a preference and is
remembered in the browser; the format is not a preference and is saved with the page.

The page is also read in the column beside a conversation, which is where a run's edit can be
watched and answered. That is the same component: it measures its own width rather than asking
where it is, so it shows the editor beside the preview when there is room for two readable columns
and one surface at a time when there is not — and a column that is dragged or maximized changes its
mind on its own.

The column holds tabs, because a conversation is often about more than one page and closing one to
look at another loses the place somebody was reading. A new tab is a list to pick from rather than a
file tree: the tree is what a person browses when they are looking for something, and a tab is what
they are already holding. A page opens in the tab it is already in, never twice side by side, and a
run that writes a page gives it a tab of its own. Tabs are not a document feature either — the strip
is part of the frame, so the next surface that belongs beside a conversation joins it.

## Editing with an Agent

Each write saves the writer's private draft. An editor publishes it separately.
These tools cannot move or delete pages. Use
`document_list` to look up a slug in the current workspace. Each `document_read`
returns the title, format, state, revision, published version, draft sequence
and length in Unicode code points. It reads the writer's draft when one exists.

| Read parameters in addition to `slug` | Result |
| --- | --- |
| `overview: true` | Metadata only, useful for renaming a page. |
| `search: "review-owner"` | The first exact, case-sensitive match with surrounding source text. Includes `found`, total `matches` and the zero-based `matchOffset` when found. |
| `offset: 1200, limit: 600` | Up to 600 characters starting at character 1,200, counted from zero. |
| `full: true` | The complete body. The model's context limit still applies. |
| No selector | Native chat reads up to 1,200 characters on pages longer than 4,096 characters. Smaller pages and unqualified MCP reads return the whole body. |

Search defaults to 480 characters per excerpt. Range reads default to 1,200.
Both accept `limit` from 1 to 8,192. When `nextOffset` is present, copy it to
`offset` and supply the same `search` if one was used. Pass `expectedRevision`
to ensure the remaining excerpts come from the same version. A search advances
past a match even when the next match is inside the same excerpt. `partial` marks
an incomplete body. The workbench shows it as source text.

For a new page, send `title`, `format` and `body` to `document_write`. The server
assigns the slug. The save result includes the new revision and character count.
For an existing page, native edits require `expectedRevision`
from the latest read or successful write. A revision identifies the document,
published version and the draft generation. The sequence alone can repeat after
a discarded draft. Legacy MCP calls without the revision retain the previous
write behavior. Supplying it enables the same stale-read check.

- `document_edit` changes the title, an exact `find` and `replace` pair, or both.
  Set `replace` to the empty string for deletion. A match must be unique unless
  `all` is true.
- `document_insert` adds `text` after a unique `after` anchor. Omit the anchor
  to append. Appending adds a newline if the page lacks a trailing one. With
  an anchor, include any desired newlines in the inserted text.
- `document_write` with a slug replaces the entire body. A partial read should
  never be sent back as a replacement.

To change one HTML label, first locate the element using `document_read`.

```json
{ "slug": "regional-review", "search": "review-owner" }
```

Copy the exact source span into `find` and the returned `revision` into
`expectedRevision` for `document_edit`. This example assumes that the search
returned this span and revision.

```json
{
  "slug": "regional-review",
  "expectedRevision": "09db8e402aaf5198",
  "find": "<span id=\"review-owner\">华南销售部</span>",
  "replace": "<span id=\"review-owner\">渠道运营组</span>"
}
```

If a concurrent save changes the revision, read the affected text again without
`expectedRevision` and reconcile the change. The save checks the published
version and draft generation transactionally.

The editor handles an Agent's save like any other draft change.

- It polls, so a page written while it is open arrives on its own — a draft that changed and a page
  that was published are two different kinds of news, so the pane watches both.
- The change is applied **as an edit**, through the editor rather than over it, so Ctrl+Z takes it
  back in one step — the same undo a keystroke gets.
- Undone text is a change like any other: it autosaves as a draft, and publishing is what makes it
  the page again.

The poll is cheap because the text is not part of it. A page is kilobytes of words beside a few
hundred bytes of metadata, so the two are two resources:

| | |
| --- | --- |
| `GET /api/workbench/documents/{id}` | what the page is — title, format, version, the draft's `seq`, where it sits — and the digest of each text |
| `GET /api/workbench/documents/{id}/body` | the published text, plain, validated by its digest |
| `GET /api/workbench/documents/{id}/draft/body` | the unfinished text, plain, 404 when there is none |

The pane asks for the metadata every few seconds, and the metadata has an ETag, so a page that has not
moved costs a 304 and no body. The text is asked for only when its digest moves — the digest doing a
validator's work *before* the request rather than after it. Both text resources carry an ETag all the
same: a conditional request for one is answered 304 like any other resource, which is what a client
that does not track digests would use. A save answers with the row it wrote, digest included, so the
poll after it does not fetch back the text this tab has just sent.

Why not one response with a private header saying "I already have this body"? It saves the same bytes
and it was built first, but it made *left out* and *empty* the same string, needed a field to tell
them apart, and invented a grammar for something HTTP already has. A conditional request is all or
nothing **per resource** — which is the whole reason the expensive thing has to be its own resource.

If somebody is typing when the draft changes underneath them, nothing is overwritten. Their text
stays, the newer draft is not hidden, and the pane says the page changed elsewhere — which is a
conflict with a way out in each direction.
