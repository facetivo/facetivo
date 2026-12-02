package data

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func effectiveResultMode(mode domain.DatasetResultMode) domain.DatasetResultMode {
	if mode == "" {
		return domain.DatasetResultDetail
	}
	return mode
}

// rowRelease describes the result of a query level. It survives derived sources even when
// every selected field is omitted by the next level, because row cardinality is observable.
type rowRelease struct {
	required   bool
	summarized bool
}

func (r rowRelease) join(right rowRelease, kind string) rowRelease {
	lookup := kind == domain.JoinSemi || kind == domain.JoinAnti
	return rowRelease{
		required:   r.required || right.required,
		summarized: r.summarized && (right.summarized || lookup && !right.required),
	}
}

const aggregateResultRequired = "This query reads an Aggregate only dataset. Return an aggregate or a published measure."

func selectedStatistic(values []expression, foldsRows bool) bool {
	for _, value := range values {
		if value.statisticResult && !value.window && (!foldsRows || value.aggregate) {
			return true
		}
	}
	return false
}

func enumerableColumn(column domain.DatasetColumn) bool {
	return column.Dimension && column.Filterable && unionScalar(column.DataType)
}

// columnValues accepts one declared field and constructs the complete query on the server.
func (s *DatasetService) columnValues(ctx context.Context, actor *domain.User,
	slug, groupID, domainID, field string) (*domain.QueryResult, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	dataset, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return nil, err
	}
	for _, column := range dataset.Columns {
		if column.Name != field || !enumerableColumn(column) {
			continue
		}
		value := domain.Expr{Kind: domain.ExprColumn, Name: column.Name}
		question := domain.Question{
			From: domain.Source{Dataset: dataset.Slug}, Distinct: true, Limit: 500,
			Select: []domain.Select{{Expr: value, Key: column.Name}},
			Order:  []domain.Sort{{Expr: value}},
		}
		plan, err := s.prepareResult(ctx, actor, question, map[string]*domain.Dataset{dataset.Slug: dataset}, domainID, true)
		if err != nil {
			return nil, err
		}
		result, err := s.sources.queryChecked(ctx, actor, plan)
		if err != nil {
			return nil, err
		}
		result.SQL, result.Source = "", ""
		return result, nil
	}
	return nil, httpx.ValidationError(map[string]string{"field": "Choose a published dimension available for value lists."})
}
