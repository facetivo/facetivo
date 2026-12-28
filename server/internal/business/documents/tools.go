package documents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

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
	Slug             string  `json:"slug" desc:"Page slug in this workspace."`
	Full             bool    `json:"full,omitempty" desc:"Only for whole-page tasks. For a local edit use search or offset instead."`
	Overview         bool    `json:"overview,omitempty" desc:"Metadata and revision only."`
	Search           *string `json:"search,omitempty" desc:"Exact case-sensitive text or HTML element ID. Returns the matching source excerpt."`
	Offset           *int    `json:"offset,omitempty" desc:"Zero-based Unicode character offset. Use nextOffset to continue."`
	Limit            *int    `json:"limit,omitempty" desc:"Characters per excerpt, 1–8192. Defaults to 480 for search or 1200 for a range."`
	ExpectedRevision string  `json:"expectedRevision,omitempty" desc:"Only for continuing an earlier excerpt. Omit to get the latest version."`
}

type documentWriteIn struct {
	Slug             string  `json:"slug,omitempty" desc:"Existing page to replace. NEVER set on creation."`
	Title            string  `json:"title,omitempty" desc:"Required when creating a page."`
	Body             *string `json:"body" desc:"Complete Markdown or HTML."`
	Format           string  `json:"format,omitempty" desc:"markdown (default) or html. Fixed at creation."`
	ExpectedRevision string  `json:"expectedRevision,omitempty" desc:"Required for replacement. Copy revision from the latest read or write."`
}

type documentInsertIn struct {
	Slug             string `json:"slug"`
	ExpectedRevision string `json:"expectedRevision" desc:"Copy revision from the latest read or write."`
	After            string `json:"after,omitempty" desc:"Insert after this unique exact text. Omit to append."`
	Text             string `json:"text" desc:"Exact text including newlines."`
}

type documentEditIn struct {
	Slug             string  `json:"slug"`
	ExpectedRevision string  `json:"expectedRevision" desc:"Copy revision from the latest read or write."`
	Title            *string `json:"title,omitempty" desc:"New page title. Omit find and replace to rename only."`
	Find             string  `json:"find,omitempty" desc:"Exact text copied from document_read."`
	Replace          *string `json:"replace,omitempty" desc:"Required with find. An empty string deletes the match."`
	All              bool    `json:"all,omitempty" desc:"Replace every occurrence instead of requiring a unique match."`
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
		"Find a page by title when its slug is unknown.",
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
		"Read a page. Use search for text or an HTML ID, offset for a range or overview for metadata. Long pages are paged in chat.",
		func(ctx context.Context, in documentReadIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			id, w, err := toolCopy(ctx, d, rt, in.Slug, in.ExpectedRevision, false)
			if err != nil {
				return nil, err
			}
			out := documentResult(id, w)
			if err := in.excerpt(out, w.Body, rt.ToolCallID != ""); err != nil {
				return nil, err
			}
			return out, nil
		}, tooling.Appearance{Icon: "note", Summary: []string{"slug", "search"}})
}

func NewDocumentWriteTool(d *Service) tooling.Tool {
	return tooling.Define("document_write",
		"Create a page using ONLY title, format and body. The server assigns the slug. To replace an existing page also supply slug and expectedRevision.",
		func(ctx context.Context, in documentWriteIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			if in.Body != nil && utf8.RuneCountInString(*in.Body) > maxDocumentBodyRunes {
				return nil, fmt.Errorf("a page is at most %d characters", maxDocumentBodyRunes)
			}
			if in.Body == nil {
				return nil, errors.New("supply the complete page body")
			}
			slug, title := strings.TrimSpace(in.Slug), strings.TrimSpace(in.Title)
			var id string
			var w *WorkingCopy
			if slug == "" {
				if title == "" || in.ExpectedRevision != "" {
					return nil, errors.New("supply a title to create a page, or a slug to replace one")
				}
				format := strings.TrimSpace(in.Format)
				if format == "" {
					format = string(domain.DocumentMarkdown)
				}
				page, err := d.Create(ctx, rt.Actor,
					DocumentInput{Title: &title, Format: &format, GroupID: &rt.GroupID, DraftOnly: true})
				if err != nil {
					return nil, err
				}
				id, w = page.ID, &WorkingCopy{Version: page.Version}
			} else {
				var err error
				id, w, err = toolCopy(ctx, d, rt, slug, in.ExpectedRevision, true)
				if err != nil {
					return nil, err
				}
				if title == "" {
					title = w.Title
				}
			}
			return saveToolCopy(ctx, d, rt, id, w, title, *in.Body)
		}, tooling.Appearance{Icon: "note", Summary: []string{"slug", "title"}})
}

func saveToolCopy(ctx context.Context, d *Service, rt tooling.Runtime, id string, w *WorkingCopy, title, body string) (map[string]any, error) {
	saved, err := d.WriteWorkingCopy(ctx, rt.Actor, id, title, body, *w)
	if err != nil {
		return nil, err
	}
	out := documentResult(id, saved)
	out["length"] = utf8.RuneCountInString(saved.Body)
	out["note"] = "Draft saved successfully. Its owner publishes it."
	return out, nil
}

func NewDocumentEditTool(d *Service) tooling.Tool {
	return tooling.Define("document_edit", "Rename a page or replace exact text from document_read. Keep the rest unchanged.",
		func(ctx context.Context, in documentEditIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			if (in.Find == "" && (in.Title == nil || in.Replace != nil || in.All)) || (in.Find != "" && in.Replace == nil) {
				return nil, errors.New("supply a title, a nonempty find and its replacement, or both")
			}
			id, w, err := toolCopy(ctx, d, rt, in.Slug, in.ExpectedRevision, true)
			if err != nil {
				return nil, err
			}
			title, body := w.Title, w.Body
			if in.Title != nil {
				title = strings.TrimSpace(*in.Title)
				if title == "" {
					return nil, errors.New("a title cannot be blank")
				}
			}
			replaced := 0
			if in.Find != "" {
				replaced = strings.Count(body, in.Find)
				if replaced == 0 {
					return nil, fmt.Errorf("that text is not in %q. Read the page again and copy it exactly", w.Slug)
				}
				if replaced > 1 && !in.All {
					return nil, fmt.Errorf("that text appears %d times in %q. Give more surrounding text or pass all", replaced, w.Slug)
				}
				body = strings.ReplaceAll(body, in.Find, *in.Replace)
			}
			out, err := saveToolCopy(ctx, d, rt, id, w, title, body)
			if err != nil {
				return nil, err
			}
			out["replaced"] = replaced
			return out, nil
		}, tooling.Appearance{Icon: "note", Summary: []string{"slug", "find"}})
}

func NewDocumentInsertTool(d *Service) tooling.Tool {
	return tooling.Define("document_insert",
		"Insert text after a unique anchor or append it.",
		func(ctx context.Context, in documentInsertIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, errors.New("pages work inside a run")
			}
			if strings.TrimSpace(in.Text) == "" {
				return nil, errors.New("nothing to insert")
			}
			id, working, err := toolCopy(ctx, d, rt, in.Slug, in.ExpectedRevision, true)
			if err != nil {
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

			return saveToolCopy(ctx, d, rt, id, working, working.Title, body)
		},
		tooling.Appearance{Icon: "note", Summary: []string{"slug", "text"}})
}

const documentInstructions = `## Pages

Use document tools for reports and dashboard tools for native dashboards. Creating or editing a page requires a tool call.
Use ` + "`document_list`" + ` for slugs. With ` + "`document_read`" + `, use search for an exact phrase, offset and limit for a range, or overview for a title. To edit a named HTML element, call document_read with its ID as search (e.g. {"slug":"weekly","search":"sales-total"}). Copy the exact source from the excerpt. Omit full for local edits, including after compaction. To continue, pass nextOffset as offset with the same search and expectedRevision.
Use ` + "`document_write`" + ` to create with title, format and body only (slug is generated), or explicitly rewrite an existing page. For local changes use ` + "`document_edit`" + ` (title or exact find and replace) or ` + "`document_insert`" + ` (after unique text or append). Include newlines.
Copy revision from the latest read or successful write into expectedRevision for each change to an existing page. Reuse a recent result when it has the needed text. On conflict, read the affected text without expectedRevision and reconcile the changes. Fields listed in appliedInFull were saved and are hidden only in history. Never resubmit them or use a partial result as a whole page.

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

Clarify ambiguous changes before editing. For a clear request, save the draft using the appropriate
document tool. Confirm a change only after a successful write returns the new revision for this
request. A chat reply alone saves nothing. The owner can undo the edit and publishes separately.`

// DocumentTools supplies the page tools and their shared instructions.
func DocumentTools(d *Service) tooling.Provider {
	return tooling.ProviderOf("documents", documentInstructions,
		NewDocumentListTool(d), NewDocumentReadTool(d), NewDocumentWriteTool(d),
		NewDocumentEditTool(d), NewDocumentInsertTool(d))
}
