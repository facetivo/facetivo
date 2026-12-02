package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// QueryStructuredDataset builds a structured, single-dataset query against an authorized snapshot.
// The same snapshot is used for filter construction, compilation and the answer cache.
func (s *DatasetService) QueryStructuredDataset(ctx context.Context, actor *domain.User, groupID, domainID, slug string,
	build func(*domain.Dataset) (domain.Question, error)) (*domain.QueryResult, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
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
	validBase := question.From == (domain.Source{Dataset: question.From.Dataset, As: question.From.As}) &&
		(question.From.Dataset == "" || question.From.Dataset == decl.Slug)
	if !validBase || len(question.With)+len(question.UnionAll) != 0 || !onlyArrayExpansions(question.Joins) {
		return nil, httpx.ValidationError(map[string]string{"from.dataset": "A structured panel reads its selected dataset. Use Dataset SQL for multiple sources."})
	}
	if err := s.bindStructuredDefinitions(ctx, definitions.ForWorkspace(actor, groupID), decl, &question); err != nil {
		return nil, err
	}
	question.From.Dataset = decl.Slug
	return s.runCachedDatasetQuery(ctx, actor, question, map[string]*domain.Dataset{decl.Slug: decl}, domainID)
}

func onlyArrayExpansions(joins []domain.Join) bool {
	for _, join := range joins {
		source := join.Source
		if join.Kind != domain.JoinCross || source.Unnest == nil ||
			source != (domain.Source{Unnest: source.Unnest, Element: source.Element}) {
			return false
		}
	}
	return true
}

func (s *DatasetService) bindStructuredDefinitions(ctx context.Context, scope definitions.Scope,
	dataset *domain.Dataset, question *domain.Question) error {
	type resolved struct {
		kind string
		body domain.Expr
	}
	seen := map[domain.DataDefinitionRef]resolved{}
	bind := func(expr *domain.Expr, kind string) error {
		if expr.Kind != domain.ExprDataDefinition {
			return nil
		}
		ref := domain.DataDefinitionRef{Name: expr.Name, Version: expr.DefinitionVersion}
		field := "panel.question"
		if !sqlparse.ValidDataDefinitionName(ref.Name) || ref.Version <= 0 {
			return httpx.ValidationError(map[string]string{field: "Select a versioned data definition."})
		}
		item, found := seen[ref]
		if !found {
			definition, err := s.repo.definitions.Get(ctx, scope, dataset.ID, ref.Name, ref.Version)
			if errors.Is(err, sql.ErrNoRows) {
				return httpx.ValidationError(map[string]string{field: fmt.Sprintf("Data definition @%s#%d is unavailable in this dataset and workspace.", ref.Name, ref.Version)})
			}
			if err != nil {
				return err
			}
			body, err := dataDefinitionBody(definition, dataset)
			if err != nil {
				return err
			}
			item = resolved{kind: definition.Kind, body: body}
			seen[ref] = item
		}
		if item.kind != kind {
			return httpx.ValidationError(map[string]string{field: fmt.Sprintf("Data definition @%s#%d must be a %s here.", ref.Name, ref.Version, kind)})
		}
		*expr = item.body
		return nil
	}
	for i := range question.Select {
		if err := bind(&question.Select[i].Expr, "metric"); err != nil {
			return err
		}
	}
	for i := range question.Order {
		if err := bind(&question.Order[i].Expr, "metric"); err != nil {
			return err
		}
	}
	for i := range question.Where {
		if err := bind(&question.Where[i], "filter"); err != nil {
			return err
		}
	}
	return nil
}
