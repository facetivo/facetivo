package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// AskSQL runs a statement in one space: empty is the person's own, a group id is that space, and
// which dataset grants count follows from it.
func (s *DatasetService) AskSQL(ctx context.Context, actor *domain.User, groupID,
	text string) (*domain.QueryResult, error) {
	return s.AskSQLInDomain(ctx, actor, groupID, "", text)
}

// AskSQLInDomain runs a statement within the selected domain, using the caller's dataset grants.
func (s *DatasetService) AskSQLInDomain(ctx context.Context, actor *domain.User, groupID, domainID, text string) (*domain.QueryResult, error) {
	return s.askSQLInDomain(ctx, actor, groupID, domainID, text, false)
}

func (s *DatasetService) askSQLInDomain(ctx context.Context, actor *domain.User, groupID, domainID, text string, fresh bool) (*domain.QueryResult, error) {
	question, declared, domainID, err := s.resolveSQL(ctx, actor, groupID, domainID, text)
	if err != nil {
		return nil, err
	}
	return s.runDatasetQuery(ctx, actor, *question, declared, domainID, fresh)
}

func (s *DatasetService) resolveSQL(ctx context.Context, actor *domain.User, groupID, domainID, text string) (*domain.Question, map[string]*domain.Dataset, string, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, nil, "", err
	}
	domainID, err := queryDomainID(domainID)
	if err != nil {
		return nil, nil, "", err
	}
	query, err := sqlparse.Parse(text)
	if err != nil {
		return nil, nil, "", sqlRefusal(err)
	}
	declared, err := s.declarations(ctx, actor, groupID, query)
	if err != nil {
		return nil, nil, "", err
	}
	ctx = WithDataDefinitionSnapshot(ctx)
	scope := definitions.ForWorkspace(actor, groupID)
	question, err := sqlparse.ToQuestionWithDefinitionChecks(query, declared, s.definitionLookup(ctx, scope),
		func(q *sqlparse.Query, uses []sqlparse.DefinitionUse) error {
			return s.checkMetricRequirements(ctx, scope, uses, q.CheckCondition)
		})
	if err != nil {
		var parseError *sqlparse.Error
		if !errors.As(err, &parseError) {
			return nil, nil, "", err
		}
		return nil, nil, "", sqlRefusal(err)
	}
	return question, declared, domainID, nil
}

func (s *DatasetService) definitionLookup(ctx context.Context, scope definitions.Scope) sqlparse.DataDefinitionLookup {
	type key struct{ datasetID, name string }
	parsed := make(map[key]domain.Expr)
	return func(dataset *domain.Dataset, name string) (domain.Expr, bool, error) {
		ref := key{dataset.ID, name}
		if body, found := parsed[ref]; found {
			return body, true, nil
		}
		item, err := s.currentDataDefinition(ctx, scope, dataset.ID, name)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.Expr{}, false, nil
		}
		if err != nil {
			return domain.Expr{}, false, err
		}
		body, err := sqlparse.ParseDatasetExpression(item.Expression, dataset)
		if err != nil {
			return domain.Expr{}, false, sqlRefusal(fmt.Errorf("data definition @%s: %w", name, err))
		}
		parsed[ref] = body
		return body, true, nil
	}
}

func (s *DatasetService) declarations(ctx context.Context, actor *domain.User, groupID string,
	query *sqlparse.Query) (map[string]*domain.Dataset, error) {
	out := map[string]*domain.Dataset{}
	seen := map[*sqlparse.Query]bool{}
	var walk func(*sqlparse.Query, int) error
	walk = func(q *sqlparse.Query, depth int) error {
		if q == nil || depth > compiler.MaxDepth {
			return httpx.ValidationError(map[string]string{"sql": "This query has too many nested sources."})
		}
		if seen[q] {
			return nil
		}
		seen[q] = true
		for _, branch := range q.UnionAll {
			if err := walk(branch, depth+1); err != nil {
				return err
			}
		}
		for _, source := range q.From {
			if source.Unnest != nil {
				continue
			}
			if source.Query != nil {
				if err := walk(source.Query, depth+1); err != nil {
					return err
				}
				continue
			}
			if _, seen := out[source.Dataset]; seen {
				continue
			}
			item, err := s.loadDataset(ctx, actor, source.Dataset, groupID)
			if err != nil {
				return err
			}
			if item.Slug != source.Dataset {
				return httpx.NewError(http.StatusConflict, "query_binding_changed", "The dataset name changed during binding; ask again.")
			}
			out[source.Dataset] = item
		}
		return nil
	}
	if err := walk(query, 1); err != nil {
		return nil, err
	}
	return out, nil
}

func sqlRefusal(err error) error {
	return httpx.ValidationError(map[string]string{"sql": err.Error()})
}
