package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

func effectiveResultMode(mode domain.DatasetResultMode) domain.DatasetResultMode {
	if mode == "" {
		return domain.DatasetResultDetail
	}
	return mode
}

func enumerableColumn(column domain.DatasetColumn) bool {
	return column.Dimension && column.Filterable && querylang.IsScalar(column.DataType)
}

type columnValuePage struct {
	*domain.QueryResult
	NextOffset int `json:"nextOffset,omitempty"`
}

// columnValues accepts one declared field and constructs the complete query on the server.
func (s *DatasetService) columnValues(ctx context.Context, actor *domain.User,
	slug, groupID, domainID, field, search string, offset int) (*columnValuePage, error) {
	const pageSize = 100
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	dataset, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return nil, err
	}
	column, value, ok := querylang.ResolveDatasetField(dataset, field)
	if !ok || !enumerableColumn(column) {
		return nil, httpx.ValidationError(map[string]string{"field": "Choose a published dimension available for value lists."})
	}
	key := value.OutputName()
	// A literal key can contain control characters or be long. It does not become a SQL alias.
	if strings.Contains(field, "[") {
		key = "value"
	}
	question := domain.Question{
		From: domain.Source{Dataset: dataset.Slug}, Distinct: true, Limit: pageSize + 1, Offset: offset,
		Select: []domain.Select{{Expr: value, Key: key}},
		Order:  []domain.Sort{{Expr: value}},
	}
	if term := strings.TrimSpace(search); term != "" {
		if column.DataType != datasource.TypeText || !utf8.ValidString(term) || strings.ContainsRune(term, 0) {
			return nil, httpx.ValidationError(map[string]string{"q": "Search values of a text field with plain text."})
		}
		lower := func(e domain.Expr) domain.Expr {
			return domain.Expr{Kind: domain.ExprCall, Fn: "lower", Args: []domain.Expr{e}}
		}
		termExpr := domain.Expr{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: term}
		question.Where = []domain.Expr{{Kind: domain.ExprCall, Fn: "text_contains", Args: []domain.Expr{lower(value), lower(termExpr)}}}
	}
	result, err := s.readColumnChoices(ctx, actor, dataset, domainID, question)
	if err != nil {
		return nil, err
	}
	page := &columnValuePage{QueryResult: result}
	if len(result.Rows) > pageSize {
		result.Rows = result.Rows[:pageSize]
		result.RowCount = len(result.Rows)
		result.Truncated = true
	}
	if result.Truncated && len(result.Rows) > 0 {
		page.NextOffset = offset + len(result.Rows)
	}
	return page, nil
}

func (s *DatasetService) mapKeys(ctx context.Context, actor *domain.User,
	slug, groupID, domainID, field string) ([]string, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return nil, err
	}
	dataset, err := s.loadDataset(ctx, actor, slug, groupID)
	if err != nil {
		return nil, err
	}
	column, expr, ok := querylang.ResolveDatasetField(dataset, field)
	if !ok || !column.AllowMapKeys {
		return nil, httpx.ValidationError(map[string]string{"field": "Choose a map that allows listing its keys."})
	}
	result, err := s.readColumnChoices(ctx, actor, dataset, domainID, domain.Question{
		From: domain.Source{Dataset: dataset.Slug}, Limit: 50,
		Select: []domain.Select{{Key: "keys", Expr: domain.Expr{Kind: domain.ExprCall, Fn: "map_keys", Args: []domain.Expr{expr}}}},
	})
	if err != nil {
		return nil, err
	}
	// StarRocks returns an array as JSON text through the MySQL protocol. Preserve numeric keys
	// losslessly and cap the sample presented by the picker.
	keys := make([]string, 0)
	seen := make(map[string]bool)
	for _, row := range result.Rows {
		if len(row) == 0 || row[0] == nil {
			continue
		}
		entries, typed := row[0].([]any)
		if !typed {
			reader := json.NewDecoder(strings.NewReader(fmt.Sprint(row[0])))
			reader.UseNumber()
			if err := reader.Decode(&entries); err != nil {
				return nil, fmt.Errorf("read map key sample: %w", err)
			}
		}
		for _, entry := range entries {
			if entry != nil {
				key := fmt.Sprint(entry)
				if !seen[key] {
					keys = append(keys, key)
					seen[key] = true
				}
			}
			if len(keys) == 100 {
				slices.Sort(keys)
				return keys, nil
			}
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (s *DatasetService) readColumnChoices(ctx context.Context, actor *domain.User,
	dataset *domain.Dataset, domainID string, question domain.Question) (*domain.QueryResult, error) {
	plan, err := s.prepareResult(ctx, actor, question, map[string]*domain.Dataset{dataset.Slug: dataset}, domainID, true)
	if err != nil {
		return nil, err
	}
	result, err := s.queryChecked(ctx, actor, plan)
	if err != nil {
		return nil, err
	}
	result.SQL, result.Source = "", ""
	return result, nil
}
