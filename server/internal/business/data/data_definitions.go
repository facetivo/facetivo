package data

import (
	"context"
	"errors"
	"sync"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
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
	declaration.ShardKeys = nil
	if declaration.ShardRoute != nil {
		declaration.ShardRoute = nil
		declaration.Table = "dataset_source"
	}
	plan, fields := prepareQueryPlan(&q, written.Name, map[string]*domain.Dataset{dataset.Slug: &declaration}, false, nil)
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

type dataDefinitionSnapshotKey struct{}

type dataDefinitionKey struct {
	scope     definitions.Scope
	datasetID string
	name      string
}

type dataDefinitionSnapshot struct {
	mu    sync.Mutex
	items map[dataDefinitionKey]domain.DataDefinition
}

// WithDataDefinitionSnapshot shares the first resolution of each current definition across related
// queries, such as the two periods of a dashboard comparison.
func WithDataDefinitionSnapshot(ctx context.Context) context.Context {
	if _, ok := ctx.Value(dataDefinitionSnapshotKey{}).(*dataDefinitionSnapshot); ok {
		return ctx
	}
	return context.WithValue(ctx, dataDefinitionSnapshotKey{}, &dataDefinitionSnapshot{
		items: make(map[dataDefinitionKey]domain.DataDefinition),
	})
}

func (s *DatasetService) currentDataDefinition(ctx context.Context, scope definitions.Scope,
	datasetID, name string) (domain.DataDefinition, error) {
	snapshot, ok := ctx.Value(dataDefinitionSnapshotKey{}).(*dataDefinitionSnapshot)
	if !ok {
		return s.repo.definitions.Get(ctx, scope, datasetID, name, 0)
	}
	key := dataDefinitionKey{scope, datasetID, name}
	snapshot.mu.Lock()
	defer snapshot.mu.Unlock()
	if definition, found := snapshot.items[key]; found {
		return definition, nil
	}
	definition, err := s.repo.definitions.Get(ctx, scope, datasetID, name, 0)
	if err == nil {
		snapshot.items[key] = definition
	}
	return definition, err
}
