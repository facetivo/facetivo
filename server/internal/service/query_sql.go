package service

import (
	"context"
	"net/http"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/sqlparse"
)

// AskSQL 保留 HTTP 等无可信群组上下文入口的个人模式。
func (s *DatasetService) AskSQL(ctx context.Context, actor *domain.User, text string) (*domain.QueryResult, error) {
	return s.AskSQLInGroup(ctx, actor, "", text)
}

// AskSQLInGroup 只接受服务端可信上下文的群组；星号、字段检查与执行复用同一授权声明快照。
func (s *DatasetService) AskSQLInGroup(ctx context.Context, actor *domain.User, groupID, text string) (*domain.QueryResult, error) {
	if err := s.requireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	query, err := sqlparse.Parse(text)
	if err != nil {
		return nil, sqlRefusal(err)
	}
	declared, err := s.declarations(ctx, actor, groupID, query)
	if err != nil {
		return nil, err
	}
	question, err := sqlparse.ToQuestion(query, declared)
	if err != nil {
		return nil, sqlRefusal(err)
	}
	return s.askBound(ctx, actor, *question, declared)
}

// 群组身份与角色、创建者身份无关，不能由数据集授权或管理能力代替。
func (s *DatasetService) requireQueryGroup(ctx context.Context, actor *domain.User, groupID string) error {
	if actor == nil {
		return httpx.NewError(http.StatusForbidden, "forbidden", "A dataset query needs an authenticated user.")
	}
	if groupID == "" {
		return nil
	}
	member, err := s.store.IsGroupMember(ctx, groupID, actor.ID)
	if err != nil {
		return err
	}
	if !member {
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
