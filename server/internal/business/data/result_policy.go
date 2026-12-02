package data

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/platform/querylang"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func effectiveResultMode(mode domain.DatasetResultMode) domain.DatasetResultMode {
	if mode == "" {
		return domain.DatasetResultDetail
	}
	return mode
}

func enumerableColumn(column domain.DatasetColumn) bool {
	return column.Dimension && column.Filterable && querylang.IsScalar(column.DataType)
}

// columnValues accepts one declared field and constructs the complete query on the server.
func (s *DatasetService) columnValues(ctx context.Context, actor *domain.User,
	slug, groupID, domainID, field string) (*domain.QueryResult, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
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
		result, err := s.queryChecked(ctx, actor, plan)
		if err != nil {
			return nil, err
		}
		result.SQL, result.Source = "", ""
		return result, nil
	}
	return nil, httpx.ValidationError(map[string]string{"field": "Choose a published dimension available for value lists."})
}
