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
	question, declared, err := s.bindStructuredDataset(ctx, actor, groupID, slug, build)
	if err != nil {
		return nil, err
	}
	return s.runDatasetQuery(ctx, actor, question, declared, domainID, false)
}

// ValidateStructuredDataset checks a panel against the same permissions, expressions and dialect
// as execution. It prepares the query without opening the datasource or reading the answer cache.
func (s *DatasetService) ValidateStructuredDataset(ctx context.Context, actor *domain.User, groupID, slug string,
	build func(*domain.Dataset) (domain.Question, error)) error {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return err
	}
	question, declared, err := s.bindStructuredDataset(ctx, actor, groupID, slug, build)
	if err != nil {
		return err
	}
	asked, err := s.prepareBound(ctx, actor, question, declared, "")
	if err == nil && !asked.local {
		_, err = asked.statement()
	}
	return err
}

func (s *DatasetService) bindStructuredDataset(ctx context.Context, actor *domain.User, groupID, slug string,
	build func(*domain.Dataset) (domain.Question, error)) (domain.Question, map[string]*domain.Dataset, error) {
	decl, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return domain.Question{}, nil, err
	}
	question, err := build(decl)
	if err != nil {
		return domain.Question{}, nil, err
	}
	validBase := question.From == (domain.Source{Dataset: question.From.Dataset, As: question.From.As}) &&
		(question.From.Dataset == "" || question.From.Dataset == decl.Slug)
	if !validBase || len(question.With)+len(question.UnionAll) != 0 || !onlyArrayExpansions(question.Joins) {
		return domain.Question{}, nil, httpx.ValidationError(map[string]string{"from.dataset": "A structured panel reads its selected dataset. Use Dataset SQL for multiple sources."})
	}
	if err := s.bindStructuredDefinitions(WithDataDefinitionSnapshot(ctx), definitions.ForWorkspace(actor, groupID), decl, &question); err != nil {
		return domain.Question{}, nil, err
	}
	question.From.Dataset = decl.Slug
	return question, map[string]*domain.Dataset{decl.Slug: decl}, nil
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
	seen := map[string]resolved{}
	bind := func(expr *domain.Expr, kind string) error {
		if expr.Kind != domain.ExprDataDefinition {
			return nil
		}
		name := expr.Name
		field := "panel.question"
		if !sqlparse.ValidDataDefinitionName(name) {
			return httpx.ValidationError(map[string]string{field: "Select a data definition."})
		}
		item, found := seen[name]
		if !found {
			definition, err := s.currentDataDefinition(ctx, scope, dataset.ID, name)
			if errors.Is(err, sql.ErrNoRows) {
				return httpx.ValidationError(map[string]string{field: fmt.Sprintf("Data definition %q is unavailable in this dataset and workspace.", name)})
			}
			if err != nil {
				return err
			}
			body, err := sqlparse.ParseDatasetExpression(definition.Expression, dataset)
			if err != nil {
				return httpx.ValidationError(map[string]string{field: fmt.Sprintf("Data definition %q: %s", name, err)})
			}
			item = resolved{kind: definition.Kind, body: body}
			seen[name] = item
		}
		if item.kind != kind {
			return httpx.ValidationError(map[string]string{field: fmt.Sprintf("Data definition %q must be a %s here.", name, kind)})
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
