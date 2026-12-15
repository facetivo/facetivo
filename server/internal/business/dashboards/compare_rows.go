package dashboards

import (
	"fmt"
	"slices"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// Only the current question is a ranking. Look up those groups in the
// earlier period, including a shifted time bucket when it is part of the key.
type comparisonRows struct {
	current *domain.QueryResult
	keys    []string
	timeKey string
	back    func(time.Time) time.Time
	loc     *time.Location
	storage queryplan.Moment
	bounded bool
}

func (m *comparisonRows) matchGroups(q *domain.Question, decl *domain.Dataset) {
	if len(q.Group)+len(q.GroupKeys)+len(q.GroupSets) == 0 || q.LimitZero {
		return
	}
	q.Offset = 0
	// HAVING matches the actual groups (including dimensions that may be
	// displayed but not used in WHERE). Never push a filter through a window,
	// change the routing predicates, or construct unbounded expression trees.
	if predicate, ok := m.groupPredicate(q, decl); ok {
		q.Having = append(q.Having, predicate)
		q.Limit = len(m.current.Rows)
		return
	}
	// Complex groupings and windows need the original set of groups. Read
	// up to the normal compiler ceiling, then check for unresolved keys.
	m.bounded = true
	q.Limit = compiler.MaxRows
}

func (m *comparisonRows) incomplete(before *domain.QueryResult, rows [][]any) bool {
	if before == nil || !(before.Truncated || m.bounded && len(before.Rows) >= compiler.MaxRows) {
		return false
	}
	return slices.ContainsFunc(rows, func(row []any) bool { return row == nil })
}

func (m *comparisonRows) groupPredicate(q *domain.Question, decl *domain.Dataset) (domain.Expr, bool) {
	if decl.Kind == domain.DatasetTable || decl.ShardRoute != nil || len(q.Joins)+len(q.GroupKeys)+len(q.GroupSets) != 0 ||
		len(q.Group) == 0 || len(m.current.Rows) == 0 || len(m.current.Rows)*len(q.Group) > 2048 {
		return domain.Expr{}, false
	}
	for _, item := range panelExpressions(q) {
		if item.WalkUntil(func(node *domain.Expr) bool { return node.Window != nil }) {
			return domain.Expr{}, false
		}
	}
	// Keep group comparison literals small even for long dimension names.
	// One column of typed group values per SELECT position. The result
	// includes aliases, so the name need not match the dataset column.
	values := make([][]domain.Expr, len(q.Group))
	budget := 64 << 10
	for k, pos := range q.Group {
		at := pos - 1
		if at < 0 || at >= len(q.Select) || at >= len(m.current.Columns) {
			return domain.Expr{}, false
		}
		name, field := m.current.Columns[at], q.Select[at].Expr
		clock := name == m.timeKey && name != ""
		if !clock && !slices.Contains(m.keys, name) {
			return domain.Expr{}, false
		}
		col, _, ok := querylang.ResolveDatasetField(decl, field.OutputName())
		if !ok || !col.Dimension || field.Kind != domain.ExprColumn {
			return domain.Expr{}, false
		}
		kind := col.DataType
		if clock && field.Grain != "" && kind == datasource.TypeDate {
			kind = datasource.TypeDateTime
		} else if clock || field.Grain != "" || col.Temporal || (kind != datasource.TypeText && kind != datasource.TypeNumber && kind != datasource.TypeBoolean) {
			return domain.Expr{}, false
		}
		for _, row := range m.current.Rows {
			if at >= len(row) {
				return domain.Expr{}, false
			}
			value := domain.Expr{Kind: domain.ExprLiteral, Type: kind}
			switch {
			case row[at] == nil:
				value.Type = domain.TypeNull
			case clock:
				bucket, ok := readBucketMoment(row[at], m.loc, m.storage)
				if !ok {
					return domain.Expr{}, false
				}
				value.Value = m.back(bucket).Format(panelDateTimeLayout)
			default:
				value.Value = fmt.Sprint(row[at])
			}
			budget -= len(value.Value)
			if budget < 0 || !querylang.ValidLiteral(value.Type, value.Value) {
				return domain.Expr{}, false
			}
			values[k] = append(values[k], value)
		}
	}
	// A single dimension is an IN list. For several, keep complete
	// tuples together so a cross product cannot crowd out requested groups.
	if len(values) == 1 {
		return matchGroupValues(q.Select[q.Group[0]-1].Expr, values[0]), true
	}
	alternatives := make([]domain.Expr, len(m.current.Rows))
	for i := range m.current.Rows {
		tuple := make([]domain.Expr, len(q.Group))
		for k, pos := range q.Group {
			tuple[k] = matchGroupValues(q.Select[pos-1].Expr, values[k][i:i+1])
		}
		alternatives[i] = combineGroups(domain.OpAnd, tuple)
	}
	return combineGroups(domain.OpOr, alternatives), true
}

func matchGroupValues(field domain.Expr, values []domain.Expr) domain.Expr {
	var alternatives []domain.Expr
	list := domain.Expr{Kind: domain.ExprList}
	for _, v := range values {
		if v.Type == domain.TypeNull {
			if len(alternatives) == 0 {
				alternatives = append(alternatives, domain.Expr{Kind: domain.ExprUnary, Op: domain.OpIsNull, Args: []domain.Expr{field}})
			}
		} else {
			list.Args = append(list.Args, v)
		}
	}
	if len(list.Args) > 0 {
		op, right := domain.OpIn, list
		if len(list.Args) == 1 {
			op, right = domain.OpEq, list.Args[0]
		}
		alternatives = append(alternatives, domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{field, right}})
	}
	return combineGroups(domain.OpOr, alternatives)
}

// A balanced tree keeps compiler and database nesting logarithmic.
func combineGroups(op string, terms []domain.Expr) domain.Expr {
	if len(terms) == 1 {
		return terms[0]
	}
	mid := len(terms) / 2
	return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{combineGroups(op, terms[:mid]), combineGroups(op, terms[mid:])}}
}
