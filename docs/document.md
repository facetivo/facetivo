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

## Where the trust boundary is

An HTML page is somebody else's markup, and the application drawing it is same-origin with the
console, the session cookie and every tool call. So the body is never trusted, and the rule is the
one the chat renderer already keeps:

**nothing is sanitized on the way in; everything is sanitized on the way out.**

Storing sanitized text would mean the page somebody saved is not the page they wrote: the editor
would hand back a lossy copy on the next load, and every tightening of the rules would silently
rewrite pages already written. Sanitizing at render keeps the body the author's text and the
sanitizer a property of the build — it can be tightened tomorrow without touching a row.

The renderer walks a tree instead of setting markup: parse, allow what a document is made of, turn
the rest into elements. There is no `innerHTML` on that path, so a hole in the allowlist degrades
to something ugly rather than to something running.

## What survives, and what does not

| Kept | Dropped, with its contents |
| --- | --- |
| structure: headings, lists, tables with `colspan`/`rowspan`, `figure`/`figcaption`, `details`/`summary`, `dl`, `section`, `article`, `blockquote`, `pre`, `hr` | `script` — its text is not part of the document |
| marks: `em`, `strong`, `code`, `mark`, `abbr`, `kbd`, `sub`, `sup`, `del`, `ins` | `style`, and every `style` attribute — a colour is not worth an injection surface, and a page must not restyle the application |
| text, links (`http`, `https`, `mailto`), images (`http`, `https`) | `iframe`, `object`, `embed`, `video` — nothing loaded from elsewhere as a frame |
| `id`, for a link inside the page | form controls: `input`, `button`, `select`, `textarea` |
| | `class` — an application class on somebody's `<div>` is how a page impersonates a control |
| | every `on*` handler, and any URL whose scheme is not on the list: `javascript:`, `data:`, `vbscript:` |
| | `svg` and `math`, which bring their own `script` and `foreignObject` surfaces |

The table describes the scrubbed reading. A page that needs something it drops — a script or a
stylesheet — is offered the other reading, and is drawn in a frame instead; that is the section after
next.

Two details are not obvious from that table.

`id` is kept but prefixed — `id="setup"` is drawn as `id="user-content-setup"` — because an element
that claims an id the application already uses is the first step of DOM clobbering. A link written
`href="#setup"` is rewritten to match, so anchors inside a page still land where they say.

Links open away from the application, and images are fetched with `referrer-policy: no-referrer`:
reading a page does not tell the far end which page it was.

Static HTML opens directly as an article. When a body needs to run scripts or apply its own styles,
the reading pane offers to run that version and explains the choice. The Workbench document URL
uses the document ID, so readers can follow the same link after its reference name changes.

## Reading a page as written

A page whose behaviour is its point — sortable tables, filters, a chart drawn by script, a layout that
needs its own stylesheet — is not served by that allowlist. So the same body has a second reading: it
is handed whole to a frame.

```html
<iframe sandbox="allow-scripts" srcdoc="…"></iframe>
```

The wall is `allow-scripts` **without** `allow-same-origin`. That pair gives the frame an opaque
origin, and an opaque origin has no cookie jar, no `localStorage` and no reach into the parent
document. Measured inside a frame running this document:

| Probe | Value |
| --- | --- |
| `location.origin` | `null` |
| `document.cookie` | throws `SecurityError` |
| `localStorage.length` | throws `SecurityError` |
| `parent.document.title` | throws `SecurityError` |
| `window.open()` | `null` |
| `fetch(…)` | blocked — `connect-src 'none'` |

Adding `allow-same-origin` to that attribute would hand the page this application's origin and undo
every line of the table. It is absent on purpose, and it must stay absent.

The frame carries a policy of its own: inline and `https:` scripts and styles, images and fonts from
anywhere, no `fetch` and no `XHR` (`connect-src 'none'`), no form submission, no `base`. A report
carries its data; reaching a server is what a dataset is for, not what a page's script is for. Live
data arrives through the window that hosts the frame, and only that way — see *Asking for data*.

**The prompt is not the boundary.** The prompt says what is about to happen — this page will run code
— and what it records is the digests of the bodies that were on screen, not the page they belong to. A slug
is an address, and an address is not what runs: the same page can be rewritten by a run, by another
tab, or by the person editing it, and each of those is a body nobody has agreed to yet. So a page
that changed asks again, in the words that say it changed. What the click does *not* do is grant
anything: the frame could reach nothing before it and can reach nothing after it. The reader is being
informed, not trusted.

The digest is written by the server, in the same statement that writes the body (`documents.body_sha256`,
`document_drafts.body_sha256`), so there is one way to produce the pair and no way for them to
disagree: one hash per write rather than one per keystroke, and the number belongs to the stored
page rather than to whichever window happens to be looking at it. It is SHA-256 and not a cheap
hash because the thing being defended against can compute — a body shaped to collide with an allowed
one would inherit its consent.

The reader's own typing is the one exception, and not really one: the source is on screen beside the
preview, so body that has not been stored yet is text its author is looking at — and what they send
is allowed as it is stored, so the page does not stop three seconds after they typed. Anything that
arrives from somewhere else — a run, another tab — is a stored body with a digest, and has to be
allowed on its own.

A page keeps a short list of the digests it has been allowed at rather than only the last one: what
was published and what is being drafted are two bodies, and discarding a draft goes back to one that
was already allowed rather than asking about a page nobody changed.

A digest belongs to the body **on screen**, and that is not always the draft. Reading shows what is
published, so allowing a page that is being read allows the published body: a draft nobody can see
must not be able to answer for the text in front of them, and it must not be able to borrow that
answer either. The one case where reading has no published body to show is a page that has never been
published at all — a page a run has just written. There the draft is the only body there is, so it is
what is shown and what the digest belongs to, with a row in the band saying that this is a draft and
not the page; the alternative is an empty room with nothing to run and no way to ask.

What the frame gives up with the permission: forms do not submit, windows do not open, the application
cannot be navigated, nothing downloads, and `alert`/`confirm` are ignored. What it keeps: it draws, it
computes, and it can take as long as it likes.

There is no stop control, and none is missing. Stopping would take back the picture and leave the
execution — the code has run, and nothing in this pane can un-run it. A button that looked like an
undo would be a promise the pane cannot keep, so the answer stands: a body that has been confirmed
reads as written for the rest of the session, and a new session asks again.

Its height is reported back to the pane with `postMessage`, measured from the page's **body** rather
than from the frame's scroll height — the scroll height is never smaller than the frame itself, so
measuring it makes the height a ratchet that only grows and a page that got shorter keeps the frame
it once needed. The pane asks once on load as well, because the first report can arrive before it is
listening. The message has no origin to check — a sandboxed frame has none — so the check is the
window it came from.

Two consequences of a frame whose own URL is `about:srcdoc` are worth naming:

- **A fragment link would leave the page.** `href="#part-two"` resolves against the *parent's* URL,
  so clicking it loads the application inside the frame instead of jumping. Clicks on fragment links
  are intercepted and applied to the document's own fragment, which is also what a page's
  `onhashchange` routing listens for — so a single-page report navigates normally.
- **The frame resizes as the page grows.** A chart drawn while its view was hidden measured nothing,
  and has to be told the view is back — the same call a window resize would ask for. That is the
  page's job, and a report that forgets it looks broken through no fault of the frame.

`script-src https:` is how a report loads ECharts or D3 from a CDN, and a page that does reaches it:
the sandbox is about what a page can touch in *this* application, not about the network the page was
written against.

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

A page that has been confirmed may ask for live data:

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

**Why a channel rather than a request.** The frame has no cookie (`null` origin) and no network
(`connect-src 'none'`), so it cannot fetch anything; that is the property the sandbox rests on, and
the first thing a live-data feature would have to give up. Instead the window opens one
`MessageChannel` per frame and transfers one port into it. The port matters: an opaque origin reports
`event.origin === 'null'`, which is no origin at all, so a message on `window` cannot be attributed to
the frame that sent it and two frames on one page would be indistinguishable. A port is a private
handle, and no other frame can reach it.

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

## A run writes here too

Five tools, and no delete: `document_list`, `document_read`, `document_write`, `document_edit`,
`document_insert`. What a run can do to a page is what an editor does to one — look at the tree, read
it, write it, correct part of it, add to it. Removing a page or moving one is not on the list, because
a conversation is not the place where somebody's outline is decided.

`document_edit` and `document_insert` are the pair worth learning: an edit replaces one exact piece of
text, an insert adds after one. Both refuse an anchor that is not there, and both refuse one that is
there twice — the second occurrence is a question only the model can answer, and guessing is how a page
ends up saying something nobody wrote. An insert with no anchor appends to the end, which is where a
new section usually goes.

**A run writes the draft, never the page.** What it produced is text nobody has read yet, and the
person who owns the page is the one who publishes it; a page a run creates is created with an empty
body and its content as the draft. So `document_read` answers with the draft when there is one and
says which it gave (`state`), and two writers never fight over the published row.

The draft has its own write order, `seq`: every write takes the next number, and a writer that
computed its change from an older number is refused rather than applied. That is the whole
concurrency story — no locks, no merge. A run that read a page and lost the race is told to read it
again, which is true; and a person typing is never refused, because their keystrokes are the truth
about what they see.

For the pane, a run's write is an ordinary draft:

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
