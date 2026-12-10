package documents

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// Pages, as tools.
//
// A page is where a conversation's work becomes something somebody keeps: a report, a weekly note, a
// dashboard laid out by hand. The tools here are the same service the editor and the API call, so a
// run can only do what its reader could do in the pane — no second door, no wider key.
//
// Writing is immediate rather than proposed. A draft shown to the person for approval is a second
// editor with its own state; what the pane offers instead is the undo every editor already has, and
// an edit that arrives as an edit is one Ctrl+Z away.
type documentListIn struct {
	Page int `json:"page,omitempty" desc:"Use nextPage from the previous result to list more branches."`
}

const documentToolPage = 100

type documentReadIn struct {
	Slug string `json:"slug" desc:"The page, by the slug document_list returned."`
}

type documentWriteIn struct {
	Slug  string `json:"slug,omitempty" desc:"The page to rewrite. Leave it out to create a page."`
	Title string `json:"title,omitempty" desc:"What the page is called. Required when creating one."`
	Body  string `json:"body" desc:"The whole body, as it should read when written."`
	// The format is how the page is read, chosen once: the same characters as markdown and as html
	// are two different pages.
	Format string `json:"format,omitempty" desc:"markdown (default) or html. Fixed when the page is created."`
}

type documentInsertIn struct {
	Slug string `json:"slug" desc:"The page to add to, by its slug."`
	// The anchor is text, not a line number: a page is edited by somebody else between the read
	// and the write, and a line number would point at whatever moved into it.
	After string `json:"after,omitempty" desc:"Insert directly after this text, copied from document_read. Leave it out to add to the end of the page."`
	Text  string `json:"text" desc:"What to insert, exactly as it should read — newlines included."`
}

type documentEditIn struct {
	Slug    string `json:"slug" desc:"The page to change, by its slug."`
	Find    string `json:"find" desc:"The exact text to replace, copied from document_read."`
	Replace string `json:"replace" desc:"What to put in its place. An empty string deletes it."`
	All     bool   `json:"all,omitempty" desc:"Replace every occurrence, not just the one."`
}

// pageByName is how a run turns the name it was given into the page it means: inside the home the
// run works in. A name alone does not identify a page — two people may each have a "notes" — so the
// name is resolved here rather than by the store.
func pageByName(ctx context.Context, d *Service, rt tooling.Runtime,
	slug string) (*domain.Document, error) {
	var group *string
	if rt.GroupID != "" {
		home := rt.GroupID
		group = &home
	}
	return d.BySlug(ctx, rt.Actor, group, slug)
}

func documentArtifact(id string, seq, version int64, draft bool) map[string]any {
	artifact := map[string]any{"documentId": id, "publishedVersion": version}
	if draft {
		artifact["draftSeq"] = seq
	}
	return artifact
}

func NewDocumentListTool(d *Service) tooling.Tool {
	return tooling.Define("document_list",
		"List pages with their slugs, titles, formats and where they sit in the tree. Call it before "+
			"reading or writing one whose slug you do not already have.",
		func(ctx context.Context, in documentListIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			// The thread's scope: its own pages, or the pages of the group it works in. A run that
			// listed every group's pages would be answering with material the question never asked
			// about — and the home is a parameter now, so the narrowing is the read itself.
			listed, err := d.List(ctx, rt.Actor, rt.GroupID, in.Page, documentToolPage)
			if err != nil {
				return nil, err
			}
			nodes := listed.Nodes
			if len(nodes) == 0 {
				return map[string]any{"pages": []any{}, "note": "There are no pages yet."}, nil
			}
			// A page with an unfinished copy reads as that copy, so the list says so: otherwise a
			// run reads a page, then edits it, and cannot tell why the text it just wrote is back.
			drafts, err := d.DraftsOf(ctx, rt.Actor)
			if err != nil {
				return nil, err
			}
			parentOf := make(map[string]string, len(nodes))
			for _, node := range nodes {
				parentOf[node.ID] = node.Slug
			}
			pages := make([]map[string]any, 0, len(nodes))
			for _, node := range nodes {
				page := map[string]any{
					"slug":       node.Slug,
					"documentId": node.ID,
					"title":      node.Title,
					"format":     string(node.Format),
					"updated":    node.UpdatedAt.Format("2006-01-02 15:04"),
				}
				if node.ParentID != nil {
					if parent, ok := parentOf[*node.ParentID]; ok {
						page["inside"] = parent
					}
				}
				if drafts[node.ID] {
					page["draft"] = true
				}
				pages = append(pages, page)
			}
			result := map[string]any{"pages": pages}
			if next := platformdb.NextPage(listed.Page, listed.PageSize, listed.Total); next > 0 {
				result["nextPage"] = next
			}
			return result, nil
		},
		tooling.Appearance{Icon: "note"})
}

// inWorkspace is the line between a person and a run: a run works in one workspace and reads only
// that workspace's material. The author still owns their own pages everywhere — that is their
// business with the application, not with the model they happen to be talking to.
func inWorkspace(pageGroup, runGroup string) error {
	if pageGroup == runGroup {
		return nil
	}
	if runGroup == "" {
		return errors.New("that page belongs to a group, and this thread works in your own space")
	}
	return errors.New("that page belongs to another space, and this thread works in a group")
}

func NewDocumentReadTool(d *Service) tooling.Tool {
	return tooling.Define("document_read",
		"Read one page: its title, format, and the whole body. Read before editing, and read again "+
			"after somebody else may have written to it.",
		func(ctx context.Context, in documentReadIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			slug := strings.TrimSpace(in.Slug)
			if slug == "" {
				return nil, errors.New("name the page: call document_list first")
			}
			// What is being worked on, not what was published: a page with an unfinished copy
			// reads as that copy, and the answer says which one it gave.
			page, err := pageByName(ctx, d, rt, slug)
			if err != nil {
				return nil, err
			}
			working, err := d.WorkingCopy(ctx, rt.Actor, page.ID)
			if err != nil {
				return nil, err
			}
			if err := inWorkspace(working.GroupID, rt.GroupID); err != nil {
				return nil, err
			}
			state := "published"
			if working.Draft {
				state = "draft"
			}
			return map[string]any{
				"artifact": documentArtifact(page.ID, working.Seq, working.Version, working.Draft),
				"slug":     working.Slug,
				"title":    working.Title,
				"format":   string(working.Format),
				"state":    state,
				"version":  working.Version,
				"seq":      working.Seq,
				"body":     working.Body,
			}, nil
		},
		tooling.Appearance{Icon: "note", Summary: []string{"slug"}})
}

func NewDocumentWriteTool(d *Service) tooling.Tool {
	return tooling.Define("document_write",
		"Write a whole page: create one, or replace the body of one that exists. Use document_edit "+
			"for a change to part of a page — this replaces everything in it.",
		func(ctx context.Context, in documentWriteIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			slug := strings.TrimSpace(in.Slug)
			title := strings.TrimSpace(in.Title)

			// A page made by a run is a page with a draft on it: the body nobody has read yet is
			// not what other people see until its owner publishes it.
			if slug == "" {
				if title == "" {
					return nil, errors.New("a new page needs a title")
				}
				format := strings.TrimSpace(in.Format)
				if format == "" {
					format = string(domain.DocumentMarkdown)
				}
				home := rt.GroupID
				page, err := d.Create(ctx, rt.Actor,
					DocumentInput{Title: &title, Format: &format, GroupID: &home, DraftOnly: true})
				if err != nil {
					return nil, err
				}
				working, err := d.WriteWorkingCopy(ctx, rt.Actor, page.ID, title, in.Body, WorkingCopy{Version: page.Version})
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"artifact": documentArtifact(page.ID, working.Seq, working.Version, true),
					"slug":     working.Slug,
					"title":    working.Title,
					"format":   string(working.Format),
					"state":    "draft",
					"seq":      working.Seq,
					"note":     "Created, as a draft. Its owner publishes it.",
				}, nil
			}

			// The seq is read rather than remembered: a run that writes twice must not fail on its
			// own second write, and one that writes after somebody else gets a conflict to report
			// instead of a silent overwrite.
			page, err := pageByName(ctx, d, rt, slug)
			if err != nil {
				return nil, err
			}
			working, err := d.WorkingCopy(ctx, rt.Actor, page.ID)
			if err != nil {
				return nil, err
			}
			if title == "" {
				title = working.Title
			}
			saved, err := d.WriteWorkingCopy(ctx, rt.Actor, page.ID, title, in.Body, *working)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"artifact": documentArtifact(page.ID, saved.Seq, saved.Version, true),
				"slug":     saved.Slug,
				"title":    saved.Title,
				"format":   string(saved.Format),
				"state":    "draft",
				"seq":      saved.Seq,
				"note":     "Written to the draft. Its owner publishes it.",
			}, nil
		},
		tooling.Appearance{Icon: "note", Summary: []string{"slug", "title"}})
}

func NewDocumentEditTool(d *Service) tooling.Tool {
	return tooling.Define("document_edit",
		"Change part of a page: replace one exact piece of text with another. The text has to be "+
			"copied from document_read, and it has to occur once — pass all=true to replace every "+
			"occurrence.",
		func(ctx context.Context, in documentEditIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			slug := strings.TrimSpace(in.Slug)
			if slug == "" {
				return nil, errors.New("name the page: call document_list first")
			}
			if in.Find == "" {
				return nil, errors.New("nothing to find: copy the text to change from document_read")
			}
			page, err := pageByName(ctx, d, rt, slug)
			if err != nil {
				return nil, err
			}
			working, err := d.WorkingCopy(ctx, rt.Actor, page.ID)
			if err != nil {
				return nil, err
			}
			if err := inWorkspace(working.GroupID, rt.GroupID); err != nil {
				return nil, err
			}

			// Ambiguity is a question, not a guess: replacing the first of three identical
			// sentences is how a page ends up saying something nobody wrote.
			found := strings.Count(working.Body, in.Find)
			if found == 0 {
				return nil, fmt.Errorf("that text is not in %q; read the page again and copy it exactly", working.Slug)
			}
			if found > 1 && !in.All {
				return nil, fmt.Errorf("that text appears %d times in %q; give more of the surrounding text, or pass all", found, working.Slug)
			}

			body := strings.Replace(working.Body, in.Find, in.Replace, 1)
			replaced := 1
			if in.All {
				body = strings.ReplaceAll(working.Body, in.Find, in.Replace)
				replaced = found
			}
			saved, err := d.WriteWorkingCopy(ctx, rt.Actor, page.ID, working.Title, body, *working)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"artifact": documentArtifact(page.ID, saved.Seq, saved.Version, true),
				"slug":     saved.Slug,
				"state":    "draft",
				"seq":      saved.Seq,
				"replaced": replaced,
				"note":     "Changed in the draft. Its owner publishes it.",
			}, nil
		},
		tooling.Appearance{Icon: "note", Summary: []string{"slug", "find"}})
}

func NewDocumentInsertTool(d *Service) tooling.Tool {
	return tooling.Define("document_insert",
		"Add text to a page without touching what is already there: after a heading or a line you "+
			"copy from document_read, or at the end. The text goes in exactly as given, newlines "+
			"included, so write the blank line you want.",
		func(ctx context.Context, in documentInsertIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			slug := strings.TrimSpace(in.Slug)
			if slug == "" {
				return nil, errors.New("name the page: call document_list first")
			}
			if strings.TrimSpace(in.Text) == "" {
				return nil, errors.New("nothing to insert")
			}
			page, err := pageByName(ctx, d, rt, slug)
			if err != nil {
				return nil, err
			}
			working, err := d.WorkingCopy(ctx, rt.Actor, page.ID)
			if err != nil {
				return nil, err
			}
			if err := inWorkspace(working.GroupID, rt.GroupID); err != nil {
				return nil, err
			}

			// No anchor means the end of the page, which is where a new section goes nine times in
			// ten. An anchor means exactly one place: two identical headings are two pages the
			// model cannot tell apart from here, so it is asked to say which.
			body := ""
			after := strings.TrimSpace(in.After)
			if after == "" {
				body = working.Body
				if body != "" && !strings.HasSuffix(body, "\n") {
					body += "\n"
				}
				body += in.Text
			} else {
				found := strings.Count(working.Body, in.After)
				if found == 0 {
					return nil, fmt.Errorf("that text is not in %q; read the page again and copy it exactly", working.Slug)
				}
				if found > 1 {
					return nil, fmt.Errorf("that text appears %d times in %q; copy more of the line you mean", found, working.Slug)
				}
				at := strings.Index(working.Body, in.After) + len(in.After)
				body = working.Body[:at] + in.Text + working.Body[at:]
			}

			saved, err := d.WriteWorkingCopy(ctx, rt.Actor, page.ID, working.Title, body, *working)
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"artifact": documentArtifact(page.ID, saved.Seq, saved.Version, true),
				"slug":     saved.Slug,
				"state":    "draft",
				"seq":      saved.Seq,
				"note":     "Added to the draft. Its owner publishes it.",
			}, nil
		},
		tooling.Appearance{Icon: "note", Summary: []string{"slug", "text"}})
}

// documentInstructions is the pages domain's section. What a page is, which of these four to reach
// for, and the one thing a model gets wrong about them: a page is not a chat reply.
const documentInstructions = `## Pages

A page is a document somebody keeps, such as a report or a weekly note. For a native Workbench dashboard, use the Dashboard tools when available. ` + "`document_list`" + ` shows
the tree, ` + "`document_read`" + ` reads one in full, and ` + "`document_write`" + ` creates or replaces one.
` + "`document_edit`" + ` replaces a piece of one and ` + "`document_insert`" + ` adds a piece to it — prefer those
two over a rewrite, because they keep the rest of the page byte for byte what its author wrote. An
insert goes after a line you copied, or at the end when you leave the anchor out, and the text lands
exactly as written: include the blank lines a markdown section needs.

Every write here lands in the page's **draft**, never in what its owner published: they read it and
publish it, and until they do, nobody else sees it. ` + "`document_read`" + ` gives you the draft when there
is one and says so (` + "`state`" + `, ` + "`seq`" + `), and the ` + "`seq`" + ` is what the write sends back — if the
page moved in between, the write is refused instead of undoing somebody's typing. When that happens,
read it again rather than retrying the same text.

A page is written in markdown or html, and the format is chosen when the page is created and never
after: the same characters read the two ways are two different pages.

To draw a live dataset chart in a Markdown page, put a ` + "`chart`" + ` fence in the document body.

` + "```chart" + `
{"sql": "SELECT region, SUM(amount) AS revenue FROM \"shop-orders-pg\" GROUP BY region",
 "viz": {"type": "bar", "x": "region", "y": "revenue"}}
` + "```" + `

Choose bar or line with SQL result keys for x and y, or number for a single value. Leave out viz
for a table. For a live panel that reads multiple datasets, include domainId beside sql.

An html page can ask for live data while its reader has it running:

    const answer = await facetivo.ask(
      'SELECT region AS region FROM "shop-orders-pg" GROUP BY region ORDER BY region LIMIT 12',
      { label: 'region filter' })
    // { columns, rows, rowCount, truncated, elapsedMs }

The first argument is SQL, naming the dataset by slug in FROM. The second argument is options, not
part of the question. ` + "`label`" + ` is the name of the thing being read — the control, the card, the
table — and it is what a refusal is reported under. On success it goes nowhere; on failure it is
the difference between "the page could not read its data" and "the region filter could not read its
data", which is what makes the failure something its reader can describe back to you.

For a statement that reads multiple datasets, choose the data domain from dataset_list and pass
its domainId in the options.

For an interactive HTML report, put shared filters in the document once. Give each chart an
explicit mapping from the filter to a filterable field in its dataset. Leave independent charts
alone. When several charts use the same answer, ask once and render each chart from those rows.
For different aggregations, issue separate asks with stable chart labels. Keep a refresh counter
so a response from a previous selection cannot repaint the current charts. Show a query error or
an empty result beside the chart it belongs to. Keep SQL structure under the author's control:
use predefined predicates for enumerated choices and validate typed values before building a query.
An ECharts report initializes its charts once, then updates their options when answers arrive.

For a direct ask, options.timeoutMs controls how long the page waits for the response. It defaults
to five minutes and is clamped to one second through one hour. Expiry rejects with
` + "`code: 'timeout'`" + ` and does not cancel the server's query.

For a long query, submit it and poll explicitly:

    const { runId } = await facetivo.submit(
      'SELECT ordered_on AS day, SUM(amount) AS revenue FROM "shop-orders-pg" GROUP BY ordered_on ORDER BY day LIMIT 30',
      { label: 'revenue by day' })
    const state = await facetivo.poll(runId)

Each poll reads the status once. Wait about a second and poll again while the status is queued
or running. Render state.answer when status is succeeded. For failed, timed_out, or interrupted,
show state.error and stop. A failed submit or status request rejects.
Set an overall deadline and stop polling when a newer filter selection supersedes the run.
Submitted queries execute fresh and retain up to 2,000 rows and 2 MiB of row data.
Check answer.truncated before treating its rows as the full result. Once the page receives
a finished answer or error, call facetivo.release(runId) to discard the job and result.
Unreleased jobs expire ten minutes after completing.

A reader can change a filter and run the query again. It runs as whoever is
reading — the page holds no credential, and an ask for what they may not see comes back as an
` + "`Error`" + ` carrying a ` + "`code`" + `. The frame has an opaque origin: it cannot reach the application it sits
in, submit a form, open a window, or use fetch/XHR. Its policy still permits HTTPS resource loads,
so this is not blanket network isolation.

A page whose numbers are settled should not ask for them every time it is opened. Store the answer
first — ` + "`dataset_ask`" + ` with ` + "`put`" + ` returns an ` + "`objectId`" + ` — and write that id into the page:

    const answer = await facetivo.object('<the objectId the ask returned>')
    // { columns, rows, rowCount, truncated, elapsedMs, computedAt }

The same fields as an ask, and ` + "`computedAt`" + ` is when they were true. It reads and never stores
anything: the id is in the page's own text, the bytes are in the table, and opening the page again
costs no query. The frame cannot put anything away — nothing it stored would survive a reload, and
it has no identity to own a row.

An id is one way to say what a page draws. The other is to store the answer under a prefix — a
` + "`put`" + ` carrying the prefix and the pairs on the ask that produced it, or ` + "`object_put`" + ` afterwards — and
let the page read whatever was written there:

    const held = await facetivo.objects({ prefix: 'document/<its documentId>/revenue/',
                                          meta: { period: 'week-45' }, limit: 1 })
    const answer = held.items[0] && await facetivo.object(held.items[0].id)

The name on the end is generated, so the page names the prefix and never the whole key: every ask
made under that prefix stays, which is what keeps a page working when it is written again. A listing
says ` + "`more`" + ` and takes ` + "`before`" + ` — the ` + "`createdAt`" + ` of the oldest row held — so a page shows a
history rather than one number, and ` + "`answer.computedAt`" + ` says when the figures were true. An empty
listing is the page's cue to ask for the data itself, which is what a report with nothing settled yet
does.

Use an ask instead only where the page re-reads by design: a filter that changes, a date range the
reader picks. A report of a closed week is not that, and asking again for numbers that were already
settled is the cost storing them exists to remove. An id that is gone — deleted, reclaimed, or never
readable by this reader — rejects like a missing one, which is the page's cue to fall back to a
statement, so a page that reads both ways wants the same fields from each.

HTML documents run in a sandbox when opened or previewed. Render the report layout before the
first answer arrives, and show a loading state beside each chart while its data is pending.

What you write happens immediately — there is no proposal to accept. It lands in the page's own
editor as an edit, so its owner can take it back with Ctrl+Z the way they take back typing, and it
stays a draft until they publish it. Ask when a page could reasonably go two ways: one question costs
less than an edit somebody has to notice and unwind.`

// DocumentTools is the pages domain as a provider: four tools, and the section that says what a page
// is for.
func DocumentTools(d *Service) tooling.Provider {
	return tooling.ProviderOf("documents", documentInstructions,
		NewDocumentListTool(d), NewDocumentReadTool(d), NewDocumentWriteTool(d),
		NewDocumentEditTool(d), NewDocumentInsertTool(d))
}
