package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
)

// AskSQL runs a statement in one space: empty is the person's own, a group id is that space, and
// which dataset grants count follows from it.
func (s *DatasetService) AskSQL(ctx context.Context, actor *domain.User, groupID,
	text string) (*domain.QueryResult, error) {
	return s.AskSQLInDomain(ctx, actor, groupID, "", text)
}

// AskSQLInDomain runs a statement within the selected domain, using the caller's dataset grants.
func (s *DatasetService) AskSQLInDomain(ctx context.Context, actor *domain.User, groupID, domainID, text string) (*domain.QueryResult, error) {
	question, declared, domainID, err := s.resolveSQL(ctx, actor, groupID, domainID, text)
	if err != nil {
		return nil, err
	}
	return s.askBound(ctx, actor, *question, declared, domainID)
}

func (s *DatasetService) resolveSQL(ctx context.Context, actor *domain.User, groupID, domainID, text string) (*domain.Question, map[string]*domain.Dataset, string, error) {
	return s.resolveSQLWithPins(ctx, actor, groupID, domainID, text, nil)
}

func (s *DatasetService) resolveSQLWithPins(ctx context.Context, actor *domain.User, groupID, domainID, text string, pins map[int]int64) (*domain.Question, map[string]*domain.Dataset, string, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, nil, "", err
	}
	if domainID != "" {
		id, err := uuid.Parse(domainID)
		if err != nil {
			return nil, nil, "", httpx.ValidationError(map[string]string{"domainId": "Select a dataset domain."})
		}
		domainID = id.String()
	}
	query, err := sqlparse.Parse(text)
	if err != nil {
		return nil, nil, "", sqlRefusal(err)
	}
	declared, err := s.declarations(ctx, actor, groupID, query)
	if err != nil {
		return nil, nil, "", err
	}
	question, err := sqlparse.ToQuestionWithDataDefinitions(query, declared, s.definitionLookup(ctx, workspaceDefinitionScope(actor, groupID), pins))
	if err != nil {
		var parseError *sqlparse.Error
		if !errors.As(err, &parseError) {
			return nil, nil, "", err
		}
		return nil, nil, "", sqlRefusal(err)
	}
	return question, declared, domainID, nil
}

func (s *DatasetService) definitionLookup(ctx context.Context, scope definitionScope, pins map[int]int64) sqlparse.DataDefinitionLookup {
	type key struct {
		dataset, name string
		version       int64
	}
	type resolved struct {
		body    domain.Expr
		version int64
	}
	seen := map[key]resolved{}
	return func(dataset *domain.Dataset, name string, version int64, insertion int) (domain.Expr, bool, error) {
		k := key{dataset.ID, name, version}
		value, found := seen[k]
		if !found {
			item, err := s.repo.dataDefinition(ctx, scope, dataset.ID, name, version)
			if errors.Is(err, sql.ErrNoRows) {
				return domain.Expr{}, false, nil
			}
			if err != nil {
				return domain.Expr{}, false, err
			}
			body, err := dataDefinitionBody(item, dataset)
			if err != nil {
				return domain.Expr{}, false, err
			}
			value = resolved{body, item.Version}
			seen[k] = value
		}
		if pins != nil && version == 0 {
			pins[insertion] = value.version
		}
		return value.body, true, nil
	}
}

// PinDataDefinitions returns platform SQL with the versions of the current workspace's definitions.
// SQL without data definition references retains its original save behavior.
func (s *DatasetService) PinDataDefinitions(ctx context.Context, actor *domain.User, groupID, domainID, text string) (string, error) {
	if !strings.Contains(text, "@") || !sqlparse.HasDataDefinitionToken(text) {
		return text, nil
	}
	pins := map[int]int64{}
	question, declared, domainID, err := s.resolveSQLWithPins(ctx, actor, groupID, domainID, text, pins)
	if err != nil {
		return "", err
	}
	if _, err := s.prepareBound(ctx, actor, *question, declared, domainID); err != nil {
		return "", err
	}
	return pinDefinitions(text, pins), nil
}

func pinDefinitions(text string, pins map[int]int64) string {
	if len(pins) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, at := range slices.Sorted(maps.Keys(pins)) {
		out.WriteString(text[last:at])
		fmt.Fprintf(&out, "#%d", pins[at])
		last = at
	}
	out.WriteString(text[last:])
	return out.String()
}

// Group membership is independent of role, ownership, dataset grants and management capabilities.
func (s *DatasetService) requireQueryGroup(ctx context.Context, actor *domain.User, groupID string) error {
	if actor == nil {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	if run, ok := tooling.RuntimeFrom(ctx); ok && (run.ConversationID != "" || run.DataScopeAgentID != "") &&
		(run.Actor == nil || run.Actor.ID != actor.ID || run.GroupID != groupID) {
		return httpx.ErrForbidden
	}
	if groupID == "" {
		return nil
	}
	// Asking is reading: a space open to everyone is a space anybody may ask in, without a membership
	// row to join first.
	seen, err := s.groups.CanSee(ctx, groupID, actor.ID)
	if err != nil {
		return err
	}
	if !seen {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query in a group requires membership of that group.")
	}
	return nil
}

func (s *DatasetService) declarations(ctx context.Context, actor *domain.User, groupID string,
	query *sqlparse.Query) (map[string]*domain.Dataset, error) {
	out := map[string]*domain.Dataset{}
	seen := map[*sqlparse.Query]bool{}
	var walk func(*sqlparse.Query, int) error
	walk = func(q *sqlparse.Query, depth int) error {
		if q == nil || depth > askMaxDepth {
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
