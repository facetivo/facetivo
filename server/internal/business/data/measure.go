package data

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// bindPublishedMeasures runs only on administrator writes. Unchanged legacy definitions remain
// available to the queries they already served, even if an administrator edits other metadata.
func (s *DatasetService) bindPublishedMeasures(ctx context.Context, write DatasetWrite, existing *domain.Dataset) error {
	item := &domain.Dataset{Slug: write.Slug, Kind: write.Kind, DataSourceID: write.DataSourceID, ShardRoute: write.ShardRoute}
	previous := map[string]domain.DatasetMeasure{}
	if existing != nil {
		item.Columns, item.Measures = existing.Columns, append([]domain.DatasetMeasure(nil), existing.Measures...)
		for _, measure := range existing.Measures {
			previous[measure.Name] = measure
		}
	}
	if write.Columns != nil {
		item.Columns = *write.Columns
	}
	if write.Measures != nil {
		item.Measures = *write.Measures
	}
	if len(item.Measures) == 0 {
		return nil
	}
	written, err := s.datasetDialect(ctx, item)
	if err != nil {
		return err
	}
	if fields := compiler.BindPublishedMeasures(item, previous, written); len(fields) != 0 {
		return httpx.ValidationError(fields)
	}
	return nil
}

func (s *DatasetService) datasetDialect(ctx context.Context, item *domain.Dataset) (dialect.Dialect, error) {
	if item.ShardRoute != nil {
		if written, ok := dialect.For(datasource.Engine(item.ShardRoute.Engine)); ok {
			return written, nil
		}
		return dialect.Dialect{}, httpx.NewError(422, "dialect_unknown", "The shard route's engine is unavailable.")
	}
	if item.DataSourceID == "" {
		return dialect.Local(), nil
	}
	source, err := s.sources.Lookup(ctx, item.DataSourceID)
	if err != nil {
		return dialect.Dialect{}, err
	}
	written, ok := dialect.For(datasource.Engine(source.Engine))
	if !ok {
		return dialect.Dialect{}, httpx.NewError(422, "dialect_unknown", fmt.Sprintf("this build cannot write %s", source.Engine))
	}
	return written, nil
}
