package compiler

import (
	"fmt"
	"maps"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

func (r *resolver) source(source domain.Source, alias string, joined bool) (queryplan.Base[*queryplan.Expr], *queryplan.Bound, map[string]name, rowRelease, map[string]string) {
	bad := func(message string) (queryplan.Base[*queryplan.Expr], *queryplan.Bound, map[string]name, rowRelease, map[string]string) {
		return queryplan.Base[*queryplan.Expr]{}, nil, nil, rowRelease{}, map[string]string{"": message}
	}
	if source.Unnest != nil || source.Element != "" {
		return bad("an array expansion is only valid on the right of a cross join")
	}
	if source.CTE != "" && source.Query == nil && source.Dataset == "" {
		inner, exists := r.compiler.ctes[source.CTE]
		if !exists {
			return bad(fmt.Sprintf("no earlier CTE named %q", source.CTE))
		}
		return queryplan.Base[*queryplan.Expr]{Table: source.CTE}, nil, r.derivedOutputs(inner, alias, source.CTE), inner.rows, nil
	}
	if (source.Dataset == "") == (source.Query == nil) {
		return bad("a source is a dataset or a question, not both or neither")
	}
	names := map[string]name{}
	if source.Query != nil {
		inner, fields := r.compiler.question(source.Query, r.depth+1)
		if len(fields) != 0 {
			return queryplan.Base[*queryplan.Expr]{}, nil, nil, rowRelease{}, prefixedFields("query", fields)
		}
		// A question the statement named is read by its name: written once, into the `with` clause,
		// and materialized or inlined by the engine as it sees fit. Writing the body here instead
		// would take that decision away, which is the reason a step is named at all.
		if source.CTE != "" {
			cte := r.compiler.keepLegacyCTE(source.CTE, queryFingerprint(source.Query), inner.plan)
			return queryplan.Base[*queryplan.Expr]{Table: cte}, nil, r.derivedOutputs(inner, alias, cte), inner.rows, nil
		}
		return queryplan.Base[*queryplan.Expr]{Query: &inner.plan}, &inner.plan, r.derivedOutputs(inner, alias, ""), inner.rows, nil
	}
	item := r.datasets[source.Dataset]
	if item == nil {
		return bad("The SQL names a dataset outside its authorized binding.")
	}
	release := rowRelease{required: item.ResultMode == domain.DatasetResultAggregate}
	for _, declared := range item.Columns {
		column := declared
		if _, exists := names[column.Name]; exists {
			return bad("a dataset declares duplicate field names")
		}
		sql := queryplan.Ref(alias, column.Name)
		if column.Expression != "" {
			sql = &queryplan.Expr{Op: queryplan.Native, Value: column.Expression, Name: column.Name, Qualifier: alias}
		}
		origin := &fieldOrigin{dataset: item.BindingIdentity(), path: column.Name, column: column}
		value := expression{plan: sql, returns: column.DataType, refs: fieldReferences(origin), row: true, precedence: 100, countable: true, moment: queryplan.MomentOf(column), field: origin}
		if column.Expression != "" {
			// Parenthesize declared SQL as a whole inside arithmetic or comparisons.
			value.precedence = 0
		}
		names[column.Name] = name{value: value, column: &column}
	}
	if len(item.Measures) == 0 {
		return baseOf(item), nil, names, release, nil
	}
	measureColumns := names
	names = maps.Clone(names)
	if joined {
		measureColumns = maps.Clone(measureColumns)
		for key, entry := range measureColumns {
			if entry.column.Expression != "" {
				entry.measureError = fmt.Sprintf("Calculated column %q uses native SQL that cannot be bound to a JOIN alias in this measure.", key)
				measureColumns[key] = entry
			}
		}
	}
	for _, measure := range item.Measures {
		if _, exists := names[measure.Name]; exists {
			return bad("a dataset declares duplicate field names")
		}
		names[measure.Name] = resolveMeasure(r.engine, item, measureColumns, alias, joined, measure)
	}
	return baseOf(item), nil, names, release, nil
}

// derivedOutputs binds query outputs to the reading alias and preserves their field lineage.
func (r *resolver) derivedOutputs(inner compiledQuestion, alias, fallback string) map[string]name {
	if alias == "" {
		alias = fallback
	}
	names := make(map[string]name, len(inner.outputs))
	for key, value := range inner.outputs {
		value.plan = queryplan.Ref(alias, key)
		value.aggregate, value.window, value.row, value.children, value.precedence = false, false, true, nil, 100
		// An unapproved intermediate aggregation must not turn its raw keys into approved ones.
		value.statisticResult = value.statisticResult && inner.rows.summarized
		names[key] = name{value: value}
	}
	return names
}

func (r *resolver) unnest(source domain.Source, alias, path string) (queryplan.Join[*queryplan.Expr], bool) {
	refuse := func(message string) (queryplan.Join[*queryplan.Expr], bool) {
		r.fields[path] = message
		return queryplan.Join[*queryplan.Expr]{}, false
	}
	if source.Dataset != "" || source.Query != nil || source.CTE != "" || source.As != "" || !querylang.PlainName(source.Element) {
		return refuse("an array expansion takes an array field and one element column name")
	}
	array, ok := r.analyze(*source.Unnest, path, false)
	if !ok {
		return queryplan.Join[*queryplan.Expr]{}, false
	}
	if array.field == nil || array.returns != datasource.TypeArray || array.aggregate || array.window {
		return refuse("UNNEST requires a declared array field")
	}
	parent := array.field
	// Legacy arrays can contribute rows for counting, but their undeclared elements stay opaque.
	element := domain.DatasetColumn{DataType: datasource.TypeOther}
	if parent.column.Element != nil {
		element = *parent.column.Element
	}
	origin := &fieldOrigin{dataset: parent.dataset, path: parent.path + "[]",
		column: element, deps: parent.deps, expanded: true}
	expansion := operation(path, "this database does not support dataset array expansion", queryplan.ExpandArray, source.Element, array.plan)
	expansion.Value = alias
	field := *expansion
	field.Op = queryplan.ExpandedField
	value := expression{plan: &field,
		returns: origin.column.DataType, refs: fieldReferences(origin), row: true, precedence: 100,
		countable: true, moment: queryplan.MomentOf(origin.column), field: origin}
	r.sources[alias] = map[string]name{source.Element: {value: value}}
	return queryplan.Join[*queryplan.Expr]{Kind: domain.JoinCross, Unnest: expansion}, true
}

// statisticsIn applies the aggregate rule to the statistics a condition contains, and to nothing
// else in it: a plain comparison between two keys is the pair's business.

func baseOf(item *domain.Dataset) queryplan.Base[*queryplan.Expr] {
	if item.Kind == domain.DatasetTable {
		// Rows the platform keeps: written as constants, so the engine reads them like any small table.
		return queryplan.Base[*queryplan.Expr]{Local: localOf(item)}
	}
	if item.Statement != "" {
		return queryplan.Base[*queryplan.Expr]{SQL: item.Statement}
	}
	return queryplan.Base[*queryplan.Expr]{Catalog: item.SourceCatalog, Schema: item.Schema, Table: item.Table}
}

// localOf is a table dataset as the dialect reads it: the columns it declares, and the rows it holds,
// in the order the columns are declared.
func localOf(item *domain.Dataset) *dialect.LocalTable {
	columns := make([]dialect.LocalColumn, len(item.Columns))
	for i, column := range item.Columns {
		columns[i] = dialect.LocalColumn{Name: column.Name, Type: column.DataType}
	}
	return &dialect.LocalTable{Columns: columns, Rows: item.Rows}
}
