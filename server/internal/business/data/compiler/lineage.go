package compiler

import (
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

func statisticsIn(refs []reference) string {
	statistics := make([]reference, 0, len(refs))
	for _, ref := range refs {
		if ref.statistic {
			statistics = append(statistics, ref)
		}
	}
	if len(statistics) == 0 {
		return ""
	}
	return checkReferences(statistics, "aggregate")
}

func checkReferences(refs []reference, use string) string {
	for _, ref := range refs {
		column := ref.column
		switch use {
		case "aggregate":
			if ref.condition {
				if !column.Filterable {
					return fmt.Sprintf("%q may not be used as a statistical condition; the dataset does not declare it filterable", column.Name)
				}
				continue
			}
			if !column.Aggregatable {
				return fmt.Sprintf("%q may not be aggregated; the dataset declares no measure for it", column.Name)
			}
		case "filter":
			if !column.Filterable {
				return fmt.Sprintf("%q may not be compared; the dataset does not allow a condition on it", column.Name)
			}
		case "show":
			if ref.selector {
				if !column.Filterable {
					return fmt.Sprintf("%q may not select a collection element; it is not filterable", column.Name)
				}
				continue
			}
			if ref.statistic {
				if ref.condition {
					if !column.Filterable {
						return fmt.Sprintf("%q may not be used as a statistical condition; the dataset does not declare it filterable", column.Name)
					}
					continue
				}
				if !column.Aggregatable {
					return fmt.Sprintf("%q has no statistical authorization; use a declared measure", column.Name)
				}
			} else if !column.Dimension {
				return fmt.Sprintf("%q may not appear in a result; it is not a dimension", column.Name)
			}
		default:
			return "unknown field-use check"
		}
	}
	return ""
}

func checkExpandedFilters(refs []reference) string {
	for _, ref := range refs {
		if ref.expanded {
			if message := checkReferences([]reference{ref}, "filter"); message != "" {
				return message
			}
		}
	}
	return ""
}

// columnOf is the column an expression names directly, for the rules that need the column rather
// than its value.
func (r *resolver) columnOf(e domain.Expr) (*domain.DatasetColumn, bool) {
	if e.Kind == domain.ExprField || e.Kind == domain.ExprIndex {
		value, ok := r.analyzeAccess(e, "field", false)
		if ok && value.field != nil {
			return &value.field.column, true
		}
		return nil, false
	}
	if e.Kind != domain.ExprColumn {
		return nil, false
	}
	alias := e.From
	if alias == "" {
		alias = r.own
	}
	table, ok := r.sources[alias]
	if !ok {
		return nil, false
	}
	found, ok := table[e.Name]
	if !ok || found.column == nil {
		return nil, false
	}
	return found.column, true
}

func isOpaque(kind string) bool {
	if _, ok := datasource.MapShapeOf(kind); ok {
		return true
	}
	return querylang.IsAggregateState(kind) || kind == "blob" || kind == datasource.TypeOther || kind == datasource.TypeMap || kind == datasource.TypeStruct
}

func opaqueOutput(value expression) bool {
	if isOpaque(value.returns) {
		return true
	}
	if value.returns == datasource.TypeArray {
		for _, ref := range value.refs {
			if !ref.selector && isOpaque(ref.column.DataType) {
				return true
			}
		}
	}
	return false
}

func (r *resolver) error(path, message string) (expression, bool) {
	r.fields[path] = message
	return expression{}, false
}

func (r *resolver) expressionAccess(refs []reference, use string) string {
	if r.publishingMeasure {
		return ""
	}
	return checkReferences(refs, use)
}

func combine(values ...expression) expression {
	out := expression{precedence: 100}
	for _, value := range values {
		out.refs = append(out.refs, value.refs...)
		out.aggregate = out.aggregate || value.aggregate
		out.statisticResult = out.statisticResult || value.statisticResult
		out.window = out.window || value.window
		out.children = append(out.children, value)
	}
	return out
}

func answerName(key string) bool {
	if key == "" || len(key) > 512 {
		return false
	}
	for _, ch := range key {
		if ch < 32 || ch == 127 {
			return false
		}
	}
	return true
}

func fieldReferences(origin *fieldOrigin) []reference {
	out := append([]reference(nil), origin.deps...)
	var visit func(domain.DatasetColumn, string)
	visit = func(column domain.DatasetColumn, path string) {
		declared := column
		declared.Name = path
		out = append(out, reference{dataset: origin.dataset, column: declared, expanded: origin.expanded})
		for _, field := range column.Fields {
			visit(field, path+"."+field.Name)
		}
		if column.Element != nil {
			visit(*column.Element, path+"[]")
		}
		if column.Value != nil {
			visit(*column.Value, path+"{}")
		}
	}
	visit(origin.column, origin.path)
	return out
}
