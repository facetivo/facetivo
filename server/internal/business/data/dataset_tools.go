package data

import (
	"context"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// datasetListIn takes no arguments. Which datasets exist is data rather than instruction — the
// prompt is the same for every deployment and every person — and a list narrowed by a guess hides
// the one that was needed.
type datasetListIn struct{}

// datasetBrief is what picking one takes: the slug to name it by, what it is for, and how much is in
// it. Not the kind or the connection — a question may name neither, and a list that carries them is
// a list a model copies back into `from` as though the question had to repeat them.
type datasetBrief struct {
	DomainID     string `json:"domainId,omitempty"`
	DomainName   string `json:"domainName,omitempty"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	ColumnCount  int    `json:"columnCount"`
	MeasureCount int    `json:"measureCount"`
}

func briefOf(one domain.DatasetSummary) datasetBrief {
	return datasetBrief{
		DomainID:     one.DomainID,
		DomainName:   one.DomainName,
		Slug:         one.Slug,
		Name:         one.Name,
		Description:  one.Description,
		ColumnCount:  one.ColumnCount,
		MeasureCount: one.MeasureCount,
	}
}

// NewDatasetListTool is where a run over the semantic layer starts: what there is to ask, under the
// slugs every other dataset tool takes.
func NewDatasetListTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_list",
		"List the datasets this conversation may ask: a slug to call each one by, what it is for, and "+
			"its data domain if it has one, and how many columns and numbers it declares. A dataset is a table described by what its "+
			"columns mean, and a business question should be asked of one rather than of a table.",
		func(ctx context.Context, in datasetListIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			if err := datasets.RequireQueryGroup(ctx, rt.Actor, rt.GroupID); err != nil {
				return nil, err
			}
			items, err := datasets.Reachable(ctx, rt.Actor, rt.GroupID)
			if err != nil {
				return nil, err
			}
			listed := make([]datasetBrief, 0, len(items))
			for _, one := range items {
				listed = append(listed, briefOf(one))
			}
			return map[string]any{"datasets": listed}, nil
		},
		tooling.Appearance{Icon: "schema"})
}

// datasetDescribeIn is one look at one dataset.
type datasetDescribeIn struct {
	Dataset string `json:"dataset" desc:"The slug of a dataset, as dataset_list returned it."`
}

// datasetReferenceIn names a dataset, and optionally one table on the datasource behind it.
type datasetReferenceIn struct {
	Dataset string `json:"dataset" desc:"The slug of a dataset, as dataset_list returned it."`
	Table   string `json:"table,omitempty" desc:"One table to describe, written as the statement reads it, with or without its schema. Leave it out for a physical dataset's own table."`
}

// NewDatasetReferenceTool exposes what a dataset points at. It is a separate tool rather than part of
// describe because it is a paragraph, and a run that is only picking columns should not pay for it.
func NewDatasetReferenceTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_reference",
		"Read how a table behind a dataset is stored: keys, partition columns, distribution, indexes. "+
			"A physical dataset answers for its own table with no argument; a dataset that is a "+
			"statement answers with the statement itself, and for whatever table you name in `table` — "+
			"the names are in the statement. Ask when a question would read a lot of rows and the shape "+
			"of the data decides whether it reads a few instead: filter on the partition column, join on "+
			"the key. It says nothing about what may be asked — dataset_describe answers that.",
		func(ctx context.Context, in datasetReferenceIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Reference(ctx, rt.Actor, in.Dataset, rt.GroupID, in.Table)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetDescribeTool is how a run learns what it may do with a dataset. Asking a dataset without
// reading it first is how a model selects a column the dataset does not show, or aggregates one it
// does not allow — refusals that read as the platform being difficult rather than as a question that
// was never going to work.
func NewDatasetDescribeTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_describe",
		"Describe one dataset: every column with what it may be used for (shown in an answer, named "+
			"in a condition, aggregated, read at a grain), its published measures, and any dataDefinitions "+
			"available in the current personal or group workspace with their name, kind, expression and display labels. Read this "+
			"before asking a dataset anything. Take every name in a question from here. "+
			"When shardKeys is present, use literal equality for each key for normal reads. If shardFanout is true, flat DISTINCT, COUNT(DISTINCT key1, key2) and GROUP BY may read multiple shards when they determine the remaining shard keys. "+
			"Fields, array elements and map values carry their own declarations. Use original field paths "+
			"such as profile.spending.total, orders[1].amount or metrics['key'].amount. Array indices start at 1. "+
			"Published array fields support row expansion on StarRocks, ClickHouse and PostgreSQL. "+
			"Read element and its fields for their usage permissions. Without an element declaration, use expansion to count rows.",
		func(ctx context.Context, in datasetDescribeIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Shape(ctx, rt.Actor, in.Dataset, rt.GroupID)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

// NewDatasetAskTool answers a SQL question over published datasets.
//
// The statement is the platform's SQL rather than the database's: `from` names a dataset, `*` means
// the columns that dataset declares, and a measure is used by name instead of being aggregated again.

func NewDatasetAskTool(datasets *DatasetService) tooling.Tool {
	return tooling.Define("dataset_ask",
		"Run a SELECT over published datasets. When reading multiple distinct datasets, choose their shared "+
			"domain from dataset_list, pass its domainId, and read each schema with dataset_describe. "+
			"Use literal equality in WHERE for every declared shard key for single-shard reads. If dataset_describe reports shardFanout, DISTINCT, COUNT(DISTINCT ...) and ordinary GROUP BY can cover any unfixed shard keys. "+
			"The statement is the platform's SQL, not the database's: from names a dataset, * means the columns the "+
			"dataset declares. Use @name for the current data definition; "+
			"qualify it as o.@name when there are multiple sources. Reference published measures "+
			"directly (revenue or o.revenue in a join), without aggregating them again. "+
			"If a legacy measure cannot bind in a JOIN, project it in a single-source CTE first. "+
			"Expand a published array field using CROSS JOIN UNNEST(o.items) AS i(item). "+
			"Each UNNEST takes one array and keeps the element field permissions. Multiple expansions multiply rows. "+
			"A column typed bitmap is a set: build it with bitmap_union, combine two with "+
			"bitmap_and, bitmap_or, bitmap_andnot or bitmap_xor, size it with bitmap_count, "+
			"ask about a member with bitmap_contains (or array_contains, for an array); a column typed "+
			"map<key,value> is a lookup table: element_at(map, key) for the value under one key, "+
			"map_size(map) for how many it holds, and map_keys(map) for the names when the column says "+
			"keys: true. Returns the columns, the rows, "+
			"and whether there were more. Set fresh to true when checking for newly available data. "+
			"A refusal names the line and column of the statement, or "+
			"the path in the question it was read into; read it and say what it says.",
		func(ctx context.Context, in askInput) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.askSQLInDomain(ctx, rt.Actor, rt.GroupID, strings.TrimSpace(in.DomainID), in.SQL, in.Fresh || rt.FreshData)
		},
		// The slug is the call's subject in a list of calls; the statement is a paragraph nobody
		// reads at a glance.
		tooling.Appearance{Icon: "schema", Summary: []string{"sql"}})
}

// askInput is a SELECT with an optional preselected domain.
type askInput struct {
	SQL      string `json:"sql" desc:"One SELECT over published datasets, in the platform's SQL."`
	DomainID string `json:"domainId,omitempty" desc:"The domain ID selected from dataset_list for a query over multiple datasets."`
	Fresh    bool   `json:"fresh,omitempty" desc:"Read the data directly without using a cached answer. Use for readiness checks."`
	// Put is what says this answer is going to be referred to later. What happens then is not this
	// tool's business — the run stores it and hands back an id — but the word has to be part of what
	// the tool accepts, or a model has no way to say it.
	Put *askPut `json:"put,omitempty" desc:"Store this answer, so anything holding the objectId that comes back reads it instead of asking again. Omit for an answer that is only read."`
}

// askPut is where an answer goes, when it is worth keeping.
//
// One object rather than fields beside `sql`, because a prefix and a pair mean nothing without the
// decision to store: the nesting makes "only when it is being kept" a fact about the shape rather
// than a sentence in a description that a model has to remember.
type askPut struct {
	// Prefix is what makes an answer findable later without an id in hand: the store generates a name
	// and appends it, so the same prefix can be asked for again and again and gets every answer that
	// was written under it. Left out, the answer is addressed only by the id the store hands back.
	Prefix string            `json:"prefix,omitempty" desc:"Where to put it, as a plain string: document/<the documentId a document_* result carries>/revenue/. A name is generated and appended to this, so a call that runs again writes beside its last run instead of over it, and a reader asking for the prefix gets them newest first. Keep the trailing slash if you want the name in a segment of its own."`
	Meta   map[string]string `json:"meta,omitempty" desc:"The rest of what it is, as pairs: {\"report\":\"revenue\",\"period\":\"week-45\"}. A prefix is one dimension; these are the others a reader filters on."`
}

// DatasetTools is the semantic layer as a provider: what there is, what it means, and how to ask it.
func DatasetTools(datasets *DatasetService) tooling.Provider {
	provider := tooling.ProviderOf("datasets", datasetInstructions,
		NewDatasetListTool(datasets), NewDatasetDescribeTool(datasets), NewDatasetReferenceTool(datasets), NewDatasetAskTool(datasets),
	)
	return tooling.WithReplyChartInstructions(provider, datasetReplyChartInstructions)
}
