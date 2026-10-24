package service

import (
	"context"
	"fmt"
	"sort"

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/datasource"
	"github.com/facetivo/facetivo/server/internal/dialect"
	"github.com/facetivo/facetivo/server/internal/domain"
)

// datasetListIn takes no arguments. Which datasets exist is data rather than instruction — the
// prompt is the same for every deployment and every person — and a list narrowed by a guess hides
// the one that was needed.
type datasetListIn struct{}

// datasetBrief is what picking one takes: the slug to name it by, what it is for, and how much is in
// it. Not the kind or the connection — a question may name neither, and a list that carries them is
// a list a model copies back into `from` as though the question had to repeat them.
type datasetBrief struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ColumnCount  int    `json:"columnCount"`
	MeasureCount int    `json:"measureCount"`
}

func briefOf(one domain.DatasetSummary) datasetBrief {
	return datasetBrief{
		Slug:         one.Slug,
		Name:         one.Name,
		Description:  one.Description,
		ColumnCount:  one.ColumnCount,
		MeasureCount: one.MeasureCount,
	}
}

// NewDatasetListTool is where a run over the semantic layer starts: what there is to ask, under the
// slugs every other dataset tool takes.
func NewDatasetListTool(datasets *DatasetService) agent.Tool {
	return agent.Define("dataset_list",
		"List the datasets this conversation may ask: a slug to call each one by, what it is for, and "+
			"how many columns and numbers it declares. A dataset is a table described by what its "+
			"columns mean, and a business question should be asked of one rather than of a table.",
		func(ctx context.Context, in datasetListIn) (any, error) {
			rt, ok := runtimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			items, err := datasets.Reachable(ctx, rt.Actor)
			if err != nil {
				return nil, err
			}
			listed := make([]datasetBrief, 0, len(items))
			for _, one := range items {
				listed = append(listed, briefOf(one))
			}
			return map[string]any{"datasets": listed}, nil
		},
		agent.Appearance{Icon: "schema"})
}

// datasetDescribeIn is one look at one dataset.
type datasetDescribeIn struct {
	Dataset string `json:"dataset" desc:"The slug of a dataset, as dataset_list returned it."`
}

// datasetShape is what a question author is told about a dataset: the meaning of its columns and the
// numbers it declares.
//
// Not the dataset itself. Where the rows live — a table, a statement — is not something a question
// may name, and handing it over would invite a question to reason about storage instead of meaning.
type datasetShape struct {
	Slug        string         `json:"slug"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Columns     []columnShape  `json:"columns"`
	Measures    []measureShape `json:"measures"`
	// DefaultLocale is the language the labels are written in, which is what a reader falls back to
	// when their own language has none. A drawing needs it for the same reason a reader does.
	DefaultLocale string `json:"defaultLocale"`
	Engine        string `json:"engine"`
	// EngineNotes is what that engine does differently, said once, next to the columns it applies to.
	EngineNotes string `json:"engineNotes,omitempty"`
	// Functions is what this engine can be asked to compute: the vocabulary a call may name, with
	// the arity and the classification the resolver will hold it to. It travels here rather than in
	// the prompt because it is the engine's answer, and a second list would drift from it.
	Functions []functionShape `json:"functions"`
}

// functionShape is one name a call may use.
type functionShape struct {
	Name       string `json:"name"`
	Arity      int    `json:"arity"`
	Aggregates bool   `json:"aggregates"`
	Returns    string `json:"returns"`
}

// columnShape says what a column may be used for, in the words of the thing a question does with it.
type columnShape struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Show: it may appear in the answer. Filter: a condition may name it. Aggregate: a measure may
	// sum, count or average it. Time: it may be read at a grain.
	Show        bool   `json:"show"`
	Filter      bool   `json:"filter"`
	Aggregate   bool   `json:"aggregate"`
	Time        bool   `json:"time"`
	Description string `json:"description,omitempty"`
	// Labels is the display name per language. A question is written with `name`; a table is read
	// under `labels`, and a panel that wants neither says so with its own label.
	Labels map[string]string `json:"labels,omitempty"`
	Tags   []string          `json:"tags,omitempty"`
}

// measureShape is a number the dataset declares, already aggregated.
type measureShape struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
}

// oneDescription is the description a question works from. A model reads one language, so the map
// is resolved before it is handed over: the dataset's default language, then whatever is written if
// that one is empty. Sending the map would invite a question to answer in both.
func oneDescription(text map[string]string, defaultLocale string) string {
	if value := localizedText(text, defaultLocale, defaultLocale); value != "" {
		return value
	}
	for _, locale := range domain.ContentLocales {
		if value := text[locale]; value != "" {
			return value
		}
	}
	return ""
}

// functionsOf is the engine's vocabulary, sorted so the answer is the same text every time.
func functionsOf() []functionShape {
	names := dialect.Functions()
	sort.Strings(names)
	out := make([]functionShape, 0, len(names))
	for _, name := range names {
		declared, ok := dialect.Lookup(name)
		if !ok {
			continue
		}
		out = append(out, functionShape{Name: name, Arity: declared.Arity,
			Aggregates: declared.Aggregates, Returns: declared.Returns})
	}
	return out
}

func shapeOf(item *domain.Dataset) datasetShape {
	shape := datasetShape{
		Slug:          item.Slug,
		Name:          item.Name,
		Description:   item.Description,
		DefaultLocale: item.DefaultLocale,
		Engine:        item.SourceEngine,
		EngineNotes:   datasource.Notes(datasource.Engine(item.SourceEngine)),
		Functions:     functionsOf(),
		Columns:       make([]columnShape, 0, len(item.Columns)),
		Measures:      make([]measureShape, 0, len(item.Measures)),
	}
	for _, column := range item.Columns {
		shape.Columns = append(shape.Columns, columnShape{
			Name:        column.Name,
			Type:        column.DataType,
			Show:        column.Dimension,
			Filter:      column.Filterable,
			Aggregate:   column.Aggregatable,
			Time:        column.Temporal,
			Description: oneDescription(column.Description, item.DefaultLocale),
			Labels:      column.Labels,
			Tags:        column.Tags,
		})
	}
	for _, measure := range item.Measures {
		shape.Measures = append(shape.Measures, measureShape{
			Name:        measure.Name,
			Description: oneDescription(measure.Description, item.DefaultLocale),
			Labels:      measure.Labels,
			Tags:        measure.Tags,
		})
	}
	return shape
}

// Shape is one dataset as a question author sees it — what `dataset_describe` tells a run, and what
// a drawing reads to put a name over a column.
//
// Addressed by slug rather than by id because that is what the caller has: a chart fence names a
// dataset by slug, and the id is a row's address rather than a name. The same two checks apply —
// the capability to ask datasets, and reach — so this cannot become a way of reading the description
// of a dataset the question would refuse.
func (s *DatasetService) Shape(ctx context.Context, actor *domain.User,
	slug string) (datasetShape, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermDatasetsQuery); err != nil {
		return datasetShape{}, err
	}
	item, err := s.loadDataset(ctx, actor, slug)
	if err != nil {
		return datasetShape{}, err
	}
	return shapeOf(item), nil
}

// NewDatasetDescribeTool is how a run learns what it may do with a dataset. Asking a dataset without
// reading it first is how a model selects a column the dataset does not show, or aggregates one it
// does not allow — refusals that read as the platform being difficult rather than as a question that
// was never going to work.
func NewDatasetDescribeTool(datasets *DatasetService) agent.Tool {
	return agent.Define("dataset_describe",
		"Describe one dataset: every column with what it may be used for (shown in an answer, named "+
			"in a condition, aggregated, read at a grain) and the numbers it declares. Read this "+
			"before asking a dataset anything. Take every name in a question from here.",
		func(ctx context.Context, in datasetDescribeIn) (any, error) {
			rt, ok := runtimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			item, err := datasets.Describe(ctx, rt.Actor, in.Dataset)
			if err != nil {
				return nil, err
			}
			return shapeOf(item), nil
		},
		agent.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetAskTool answers one question about one dataset. The arguments are the question itself,
// which is the same object the endpoint accepts: a tree, not SQL, so there is nothing to parse and
// nothing to trust.
func NewDatasetAskTool(datasets *DatasetService) agent.Tool {
	return agent.Define("dataset_ask",
		"Ask one dataset a question, written as a tree rather than as SQL: what the answer carries, "+
			"what narrows the rows, what they are grouped by. Returns the columns, the rows and whether "+
			"there were more. A selection that aggregates is a number and one that does not is a value; "+
			"every value has to be grouped by once the answer holds a number. Add `range` when the same "+
			"bucketed question will be asked again over a window that moves: the buckets already "+
			"computed are kept and only the ones that are new are read. "+
			"A call carries its arguments in `args`, and an aggregate names the column it aggregates "+
			"there — a total by region is "+
			`{"select":[{"key":"total","expr":{"kind":"call","fn":"sum",`+
			`"args":[{"kind":"column","name":"amount"}]}},`+
			`{"key":"region","expr":{"kind":"column","name":"region"}}],`+
			`"from":{"dataset":"orders"},"group":[1]}. `+
			"`sum` with no `args` is refused, and `group` points at positions in `select`.",
		func(ctx context.Context, in askInput) (any, error) {
			rt, ok := runtimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			if in.Range != nil {
				return datasets.AskRange(ctx, rt.Actor, in.Question, *in.Range)
			}
			return datasets.Ask(ctx, rt.Actor, in.Question)
		},
		// The dataset is the call's subject: the slug is what tells two questions apart in a list of
		// calls, and the rest of the tree is a paragraph nobody reads at a glance.
		agent.Appearance{Icon: "schema", Summary: []string{"from.dataset"}})
}

// askInput is a question and the window it may be asked over. The window is beside the tree rather
// than in it because it is not part of what is being asked: the same question read over a window that
// moves with the clock has to keep one identity, or no bucket computed yesterday could be reused.
type askInput struct {
	domain.Question
	Range *domain.Range `json:"range,omitempty" desc:"Read the answer one bucket at a time over this window. Needs a selection of kind slice, which says which column the window narrows."`
}

// datasetInstructions is the semantic layer's own section: the order to work in, and the four things
// a model gets wrong when it treats a dataset as a table with nicer names.
//
// It carries no inventory — which datasets exist is data, and `dataset_list` is how a run finds out.
const datasetInstructions = `## Datasets

A dataset is a table described by what its columns mean, and it is what a business question should
be asked of. Nothing about the ones you can reach is written here: ` + "`dataset_list`" + ` names them,
` + "`dataset_describe`" + ` says what each column may be used for. Read a dataset before asking it, and take
every name in a question from its description.

A question is the same query with its clauses named: the select list is select, the source is
from.dataset, conditions are where, grouping is group, order and limit keep their names, and
date_trunc is the column's grain. A join is joins. If you can write the SQL, you can write the tree.

Five things the SQL does not tell you, and each of them is refused rather than guessed at:

- An aggregate carries its column in args, and not in name:
  {"kind":"call","fn":"sum","args":[{"kind":"column","name":"amount"}]}
  A call with no arguments is refused.
- Every select entry is carried under a key: a dataset column needs none, because its name is one,
  and a computed value needs one, because sum over amount has no name of its own. A group position
  and a drawing both name keys.
- group names positions in select, not columns.
- What a column may do — show, filter, aggregate — is declared by the dataset. Read it with
  dataset_describe before asking, and take every name from there. A column that filters and does
  not show is the ordinary case of a quantity you narrow by and never print.
- A derived value must be a column the dataset declares; a case over a column you may not show is
  not a substitute. If the question needs one that does not exist, say so.

having compares numbers and where cannot, because nothing has been aggregated yet; a joined answer
is another question, and it has to be grouped so that it holds one row per value.

The result says when it was ` + "`truncated`" + `, and ` + "`queryId`" + ` is what to quote if a number is questioned
later.

A series that will be read again tomorrow is asked with a ` + "`range`" + `: select the column the window
narrows as kind ` + "`slice`" + ` with the grain it is read by, group by that position, and give the two ends
of the window. A bucket the clock has left behind is then answered once and kept, so asking the same
series tomorrow reads only the bucket that is new — that is what a range is for, and asking one that
nobody will read again is a slower question, not a better one. What follows: the axis is a column of
the question's own dataset; an answer cut into buckets is those buckets in order (so no ` + "`order`" + ` and
no ` + "`limit`" + `); the finest grain is the hour; a window's ends fall on a slice boundary, and ` + "`zone`" + `
says which one when those days are not UTC ones — leave it out and the ends are refused rather than
shifted; ` + "`slices`" + ` says when each bucket was read. ` + "`zone`" + ` cuts the slices, not the buckets: the
source computes a bucket from the column, so the zone changes which rows each slice reads and which
instant a bucket stands for, never what the bucket is.

When a dataset cannot answer — a column it does not show, a number it does not declare, a rule that
refuses you — that is an answer too: say what is missing. ` + "`datasource_query`" + ` can reach the same rows
without any of this, and whether to go around the description is not yours to decide. Ask, and name
what the dataset could not do.

An answer worth looking at is drawn, not listed: a series over time, a comparison across a few
groups, and a handful of numbers that belong together — three numbers side by side are a row of
three panels, not a sentence with three numbers in it. Write it as a fence named ` + "`chart`" + ` whose
body is the question and how to draw the answer, never the rows themselves — the answer is read
when the reply is read, so the drawing stays the size of the sentence that introduces it:

` + "```chart" + `
{"dataset": "shop-orders-pg",
 "question": {"select": [{"expr": {"kind": "column", "name": "ordered_on"}, "key": "day"},
                         {"expr": {"kind": "call", "fn": "sum",
                                   "args": [{"kind": "column", "name": "amount"}]}, "key": "revenue"}],
              "group": [1]},
 "viz": {"type": "line", "x": "day", "y": "revenue"}}
` + "```" + `

` + "`viz`" + ` is left out for a table, and is otherwise ` + "`number`" + `, ` + "`line`" + ` or ` + "`bar`" + `; a line and a bar
also name the key along the bottom and the key of values, which have to be keys the answer carries.
One fence is one answer: a question that comes back with several columns is a
table, and a table standing where a number should be is a card nobody can read at that width — a
number is one cell.

A table is read under the display name of each column, in the reader's own language, and the
description of a dataset says what those names are (` + "`labels`" + `). Do not repeat a name the dataset
already gives, and do not write a header for a column it names. What it cannot name is a computed
key, and that is what a panel labels — in one language, or one per language:

` + "```chart" + `
{"dataset": "shop-orders-pg",
 "question": {"select": [{"expr": {"kind": "column", "name": "region"}},
                          {"expr": {"kind": "call", "fn": "sum",
                                    "args": [{"kind": "column", "name": "amount"}]}, "key": "revenue"}],
              "group": [1]},
 "labels": {"revenue": {"en": "Revenue", "zh": "收入"}}}
` + "```" + `

Answers that belong on one line go in one fence as a ` + "`row`" + `:

` + "```chart" + `
{"row": [
  {"dataset": "shop-orders-pg", "question": {"select": [...]}, "viz": {"type": "number"}},
  {"dataset": "shop-orders-pg", "question": {"select": [...]}, "viz": {"type": "number"}}
]}
` + "```" + `

Each panel in a row is its own card with its own answer. A row divides its width into shares: a
panel without a ` + "`span`" + ` takes one, and ` + "`span`" + ` says how many it takes — so ` + "`2`" + ` beside ` + "`1`" + ` is two
thirds and a third. A fence with no ` + "`row`" + ` is one panel on a line of its own: the whole width, and
a ` + "`span`" + ` there means nothing.

A panel can carry a ` + "`title`" + `, and in a reply it should not: the sentence above the fence is its
title already, and two titles over one drawing is one too many. The field exists for a dashboard
panel, which has no sentence above it. A title, like a label, is a line of text or one line per
language: ` + "`\"title\": \"收入\"`" + ` or ` + "`\"title\": {\"en\": \"Revenue\", \"zh\": \"收入\"}`" + "."

// DatasetTools is the semantic layer as a provider: what there is, what it means, and how to ask it.
func DatasetTools(datasets *DatasetService) agent.Provider {
	return toolProvider{name: "datasets", instructions: datasetInstructions, tools: []agent.Tool{
		NewDatasetListTool(datasets), NewDatasetDescribeTool(datasets), NewDatasetAskTool(datasets),
	}}
}
