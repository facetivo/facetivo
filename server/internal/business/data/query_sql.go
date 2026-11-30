package data

import (
	"context"
	"net/http"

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
	question, err := sqlparse.ToQuestion(query, declared)
	if err != nil {
		return nil, nil, "", sqlRefusal(err)
	}
	return question, declared, domainID, nil
}

// Group membership is independent of role, ownership, dataset grants and management capabilities.
func (s *DatasetService) requireQueryGroup(ctx context.Context, actor *domain.User, groupID string) error {
	if actor == nil {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	if run, ok := tooling.RuntimeFrom(ctx); ok && run.DataScopeAgentID != "" &&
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
	var walk func(*sqlparse.Query, int) error
	walk = func(q *sqlparse.Query, depth int) error {
		if q == nil || depth > askMaxDepth {
			return httpx.ValidationError(map[string]string{"sql": "This query has too many nested sources."})
		}
		for _, source := range q.From {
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
