package data

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// QueryStructuredDataset builds a structured, single-dataset query against an authorized snapshot.
// The same snapshot is used for filter construction, compilation and the answer cache.
func (s *DatasetService) QueryStructuredDataset(ctx context.Context, actor *domain.User, groupID, domainID, slug string,
	build func(*domain.Dataset) (domain.Question, error)) (*domain.QueryResult, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	domainID, err := queryDomainID(domainID)
	if err != nil {
		return nil, err
	}
	decl, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return nil, err
	}
	question, err := build(decl)
	if err != nil {
		return nil, err
	}
	if (question.From != (domain.Source{}) && question.From != (domain.Source{Dataset: decl.Slug})) ||
		len(question.Joins)+len(question.With)+len(question.UnionAll) != 0 {
		return nil, httpx.ValidationError(map[string]string{"from.dataset": "A structured panel reads its selected dataset. Use Dataset SQL for multiple sources."})
	}
	question.From.Dataset = decl.Slug
	return s.runCachedDatasetQuery(ctx, actor, question, map[string]*domain.Dataset{decl.Slug: decl}, domainID)
}
