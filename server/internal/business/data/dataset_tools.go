package data

import (
	"context"
	"encoding/json"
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
		"List accessible dataset slugs, domains, descriptions and field counts.",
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
		"Inspect dataset storage, SQL, indexes, keys and partitions to plan efficient reads. Specify table for a SQL dataset.",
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
		"Read fields, permissions, measures, workspace dataDefinitions, shard keys and supported SQL before querying. Published array fields support row expansion with declared element permissions.",
		func(ctx context.Context, in datasetDescribeIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("datasets are not reachable from this run")
			}
			return datasets.Shape(ctx, rt.Actor, in.Dataset, rt.GroupID)
		},
		tooling.Appearance{Icon: "schema", Summary: []string{"dataset"}})
}

type datasetAskTool struct {
	tooling.Tool
	service *DatasetService
}

func (t datasetAskTool) Appearance() tooling.Appearance { return tooling.ToolAppearance(t.Tool) }

// AuthorizeResult rebinds the original SQL under the current actor, group,
// agent scope, field policies and definitions. It never queries the engine.
// Changed declarations invalidate the old snapshot, even for identical SQL.
func (t datasetAskTool) AuthorizeResult(ctx context.Context, args, binding string) bool {
	rt, ok := tooling.RuntimeFrom(ctx)
	var in askInput
	if !ok || binding == "" || t.service == nil || json.Unmarshal([]byte(args), &in) != nil {
		return false
	}
	q, declared, domainID, err := t.service.resolveSQL(ctx, rt.Actor, rt.GroupID, strings.TrimSpace(in.DomainID), in.SQL)
	if err != nil {
		return false
	}
	plan, err := t.service.prepareBound(ctx, rt.Actor, *q, declared, domainID)
	return err == nil && plan.answerKey() == binding
}

func NewDatasetAskTool(datasets *DatasetService) tooling.Tool {
	tool := tooling.Define("dataset_ask",
		"Query published datasets with SELECT. Alias every calculation, e.g. sum(amount) AS total. Use a shared domainId for multiple datasets. Use @name or o.@name for definitions and o.revenue for a measure. Project legacy measures in a single-source CTE before joining. Use CROSS JOIN UNNEST(o.items) AS i(item) for arrays, element_at for map values, map_keys only with keys permission. Use fresh for readiness checks.",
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
	return datasetAskTool{Tool: tool, service: datasets}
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
