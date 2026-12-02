package data

import (
	"context"
	"errors"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/platform/dialect"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func (s *DatasetService) dataDefinitionDataset(ctx context.Context, actor *domain.User, groupID, datasetID string) (*domain.Dataset, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	item, err := s.repo.GetDatasetMetadata(ctx, datasetID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	allowed, err := s.repo.CanQueryDataset(ctx, item, actor.ID, groupID)
	if err != nil {
		return nil, err
	}
	if !item.Enabled || !allowed {
		return nil, datasetUnavailable()
	}
	return item, nil
}

func (s *DatasetService) validateDataDefinition(ctx context.Context, dataset *domain.Dataset, item domain.DataDefinition) error {
	body, err := sqlparse.ParseDatasetExpression(item.Expression, dataset)
	if err != nil {
		return httpx.ValidationError(map[string]string{"expression": err.Error()})
	}
	written, err := s.datasetDialect(ctx, dataset)
	if err != nil {
		return err
	}
	// Validate the expression in the same SQL position in which the definition is intended to run.
	q := domain.Question{
		From:   domain.Source{Dataset: dataset.Slug},
		Select: []domain.Select{{Key: "data_definition_value", Expr: body}},
	}
	if item.Kind == "filter" {
		q.Select[0].Expr = domain.Expr{Kind: domain.ExprCall, Fn: "count"}
		q.Where = []domain.Expr{body}
	}
	// A definition is validated here and released only when embedded in a real query.
	declaration := *dataset
	declaration.ResultMode = domain.DatasetResultDetail
	plan, fields := prepareQueryPlan(&q, written.Name, map[string]*domain.Dataset{dataset.Slug: &declaration}, false)
	if len(fields) == 0 {
		_, fields = dialect.Lower(plan, written)
	}
	if len(fields) > 0 {
		for _, message := range fields {
			return httpx.ValidationError(map[string]string{"expression": message})
		}
	}
	if item.Kind == "metric" && plan.Select[0].Returns != datasource.TypeNumber {
		return httpx.ValidationError(map[string]string{"expression": "A metric must return a number."})
	}
	return nil
}

func dataDefinitionBody(item domain.DataDefinition, dataset *domain.Dataset) (domain.Expr, error) {
	body, err := sqlparse.ParseDatasetExpression(item.Expression, dataset)
	if err != nil {
		return domain.Expr{}, httpx.ValidationError(map[string]string{
			"sql": fmt.Sprintf("Data definition @%s#%d: %s", item.Name, item.Version, err),
		})
	}
	return body, nil
}
