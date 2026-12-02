package data

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// SuggestDatasetInput asks what to prefill: a table to describe, or a statement to ask about.
type SuggestDatasetInput struct {
	DataSourceID string             `json:"dataSourceId"`
	Catalog      string             `json:"catalog"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
}

func (s *DatasetService) Suggest(ctx context.Context, actor *domain.User,
	in SuggestDatasetInput) ([]domain.DatasetColumn, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.sources.Lookup(ctx, in.DataSourceID)
	if err != nil {
		return nil, err
	}

	var columns []datasource.Column
	switch in.Kind {
	case domain.DatasetVirtual:
		if strings.TrimSpace(in.Statement) == "" {
			return nil, httpx.ValidationError(map[string]string{
				"statement": "A virtual dataset is a query: write it first.",
			})
		}
		columns, err = s.sources.StatementColumns(ctx, actor, item.Slug, in.Statement)
	case domain.DatasetPhysical:
		catalog := strings.TrimSpace(in.Catalog)
		if message := catalogProblem(item, catalog, in.Schema); message != "" {
			return nil, httpx.ValidationError(map[string]string{"catalog": message})
		}
		table := strings.TrimSpace(in.Table)
		if table == "" {
			return nil, httpx.ValidationError(map[string]string{
				"table": "A physical dataset is a table: name it first.",
			})
		}
		if schema := strings.TrimSpace(in.Schema); schema != "" {
			table = schema + "." + table
		}
		columns, err = s.sources.TableColumnsInCatalog(ctx, actor, item.Slug, catalog, table)
	default:
		return nil, httpx.ValidationError(map[string]string{
			"kind": "A dataset is either a table or a query.",
		})
	}
	if err != nil {
		return nil, err
	}

	return schema.Suggest(columns)
}

// PreviewInput asks what a dataset would return, before it exists: a table, or a query.
type PreviewInput struct {
	DataSourceID string             `json:"dataSourceId"`
	Catalog      string             `json:"catalog"`
	Kind         domain.DatasetKind `json:"kind"`
	Schema       string             `json:"schema"`
	Table        string             `json:"table"`
	Statement    string             `json:"statement"`
	Limit        int                `json:"limit"`
}

// previewRow is what one look at a dataset may return: the first rows, and nothing kept.
const previewRows = 20

// Preview runs the dataset as the platform would — the table, or the query wrapped as a subquery —
// and hands back the first rows. It exists so a virtual dataset can be seen before it is saved:
// reading the columns proves the SQL parses, not that it returns what somebody meant.
func (s *DatasetService) Preview(ctx context.Context, actor *domain.User,
	in PreviewInput) (*domain.QueryResult, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	if err := authorization.Require(ctx, s.authz, actor, domain.PermDataSourcesUpdate); err != nil {
		return nil, err
	}
	item, err := s.sources.Lookup(ctx, in.DataSourceID)
	if err != nil {
		return nil, translateDataset(err)
	}
	limit := in.Limit
	if limit <= 0 || limit > 200 {
		limit = previewRows
	}

	var statement string
	switch in.Kind {
	case domain.DatasetPhysical:
		catalog := strings.TrimSpace(in.Catalog)
		if message := catalogProblem(item, catalog, in.Schema); message != "" {
			return nil, httpx.ValidationError(map[string]string{"catalog": message})
		}
		table := strings.TrimSpace(in.Table)
		if schema := strings.TrimSpace(in.Schema); schema != "" {
			table = schema + "." + table
		}
		if !previewTablePattern.MatchString(table) {
			return nil, httpx.ValidationError(map[string]string{
				"table": "That is not a table name this platform will read.",
			})
		}
		if catalog != "" {
			table, err = datasource.NewNamespace(catalog, "").QualifiedTable(table)
			if err != nil {
				return nil, httpx.ValidationError(map[string]string{"table": err.Error()})
			}
		}
		statement = fmt.Sprintf("SELECT * FROM %s LIMIT %d", table, limit)
	case domain.DatasetVirtual:
		inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(in.Statement), ";"))
		if inner == "" {
			return nil, httpx.ValidationError(map[string]string{
				"statement": "There is nothing to preview yet.",
			})
		}
		statement = fmt.Sprintf("SELECT * FROM (%s) AS dataset_preview LIMIT %d", inner, limit)
	default:
		return nil, httpx.ValidationError(map[string]string{
			"kind": "A dataset is either a table or a query.",
		})
	}
	result, err := s.sources.Query(ctx, actor, "", "user", item.Slug, statement)
	if err != nil {
		// The engine's words, not ours: "relation \"nowhere\" does not exist" is the answer somebody
		// editing a query needs, and it is the same refusal the query itself would get.
		return nil, httpx.NewError(http.StatusBadRequest, "preview_failed", err.Error())
	}
	return result, nil
}

// A preview reads a table by name, so the name is checked the same way the schema statements check
// theirs: letters, digits, underscores, dollars and a single dot.
var previewTablePattern = regexp.MustCompile(`^[A-Za-z0-9_$]+(\.[A-Za-z0-9_$]+)?$`)
