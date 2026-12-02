package data

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

// Source identity always carries its declarations; aliases and return types grant no access.
type reference struct {
	dataset   string
	column    domain.DatasetColumn
	statistic bool // Collection counts need aggregate permission; WHERE/ON use the original F/J.
	condition bool // CASE conditions retain Filterable requirements across aliases.
	selector  bool
	expanded  bool
}

// Each analysis returns an independent result; SQL grouping stays separate from unreleased sources.
type expression struct {
	plan            *queryplan.Expr
	returns         string
	refs            []reference
	aggregate       bool
	statisticResult bool
	window          bool
	row             bool
	children        []expression
	precedence      int
	countable       bool // Only direct field transport preserves presence-count permission.
	// moment is how the source stores time, carried so a conversion can be written without parsing
	// the SQL it came from.
	moment queryplan.Moment
	field  *fieldOrigin
}

type fieldOrigin struct {
	dataset  string
	path     string
	column   domain.DatasetColumn
	deps     []reference
	expanded bool
}

type name struct {
	value        expression
	column       *domain.DatasetColumn
	measureError string
}

type resolver struct {
	engine        string
	fields        map[string]string
	depth         int
	own           string
	sources       map[string]map[string]name
	scope         *scopeSet
	compiler      *queryCompiler
	groupingKeys  map[string]bool
	clauseAliases map[string]expression
	inputRows     rowRelease
	// A published measure may use private inputs inside its approved statistic.
	publishingMeasure bool
	// momentOn is the column the expression being read is compared with, carried so `now` can be
	// written in that column's own clock and shape. Nil everywhere else: a clock with no column to
	// agree with is written the engine's way.
	momentOn *queryplan.Moment
}

type compiledQuestion struct {
	asked   dialect.Asked
	plan    queryplan.Bound
	outputs map[string]expression
	rows    rowRelease
}

// queryCompiler owns CTE symbols for one statement. The dataset scope stays responsible
// for authorized declarations, connection selection and execution policy.
type queryCompiler struct {
	engine string
	scope  *scopeSet
	ctes   map[string]compiledQuestion
	withs  []queryplan.With[*queryplan.Expr]
	legacy map[string]string
}

func compileQuestion(q *domain.Question, written dialect.Dialect, depth int, scope *scopeSet) (compiledQuestion, map[string]string) {
	bound, fields := prepareQueryPlan(q, written.Name, depth, scope)
	if len(fields) == 0 {
		bound.asked, fields = dialect.Lower(bound.plan, written)
	}
	return bound, fields
}

func prepareQueryPlan(q *domain.Question, engine string, depth int, scope *scopeSet) (compiledQuestion, map[string]string) {
	bound, fields := bindQueryPlan(q, engine, depth, scope)
	if len(fields) == 0 {
		fields = queryplan.RewriteTime(bound.plan, time.Now())
	}
	return bound, fields
}

func bindQueryPlan(q *domain.Question, engine string, depth int, scope *scopeSet) (compiledQuestion, map[string]string) {
	c := &queryCompiler{engine: engine, scope: scope, ctes: map[string]compiledQuestion{}}
	return c.question(q, depth)
}

func (c *queryCompiler) question(q *domain.Question, depth int) (compiledQuestion, map[string]string) {
	scope := c.scope
	out := compiledQuestion{outputs: map[string]expression{}}
	fields := map[string]string{}
	fail := func(path, message string) (compiledQuestion, map[string]string) {
		fields[path] = message
		return out, fields
	}
	if q == nil || depth > askMaxDepth {
		return fail("", "this question is written out of too many others")
	}
	if len(q.With) != 0 {
		if depth != 1 {
			return fail("with", "CTE definitions must be bound at the root of the query")
		}
		for _, named := range q.With {
			_, duplicate := c.ctes[named.Name]
			if duplicate || !querylang.PlainName(named.Name) {
				return fail("with", "a CTE needs a unique plain name")
			}
			if named.Query == nil {
				return fail("with", "a CTE needs a query")
			}
			inner, bad := c.question(named.Query, depth+1)
			if len(bad) != 0 {
				return out, prefixedFields("with."+named.Name, bad)
			}
			c.ctes[named.Name] = inner
			c.withs = append(c.withs, queryplan.With[*queryplan.Expr]{Name: named.Name, Body: inner.plan})
		}
	}
	if len(q.UnionAll) != 0 {
		return c.union(q, depth)
	}
	own := strings.TrimSpace(q.From.As)
	if own != "" && !querylang.PlainName(own) {
		return fail("from.as", fmt.Sprintf("%q is not a name", own))
	}
	if len(q.Joins) > 0 && own == "" {
		return fail("from.as", "a question with a join has to name its own source too")
	}
	r := &resolver{engine: c.engine, fields: fields, depth: depth,
		own: own, sources: map[string]map[string]name{}, scope: scope, compiler: c}
	joined := len(q.Joins) != 0
	base, _, names, input, sourceFields := r.source(q.From, own, joined)
	if len(sourceFields) != 0 {
		return out, prefixedFields("from", sourceFields)
	}
	r.sources[own] = names
	r.inputRows = input
	out.plan.From, out.plan.FromAlias = base, own
	out.plan.Distinct, out.plan.LimitZero = q.Distinct, q.LimitZero
	if q.From.CTE != "" && base.Table == own {
		// `from recent` reads a table called recent: writing `as recent` again says nothing and is
		// one more name for a reader to reconcile.
		out.plan.FromAlias = ""
	}
	out.plan.Limit, out.plan.Offset = q.Limit, clampOffset(q.Offset)
	if depth == 1 && !q.LimitZero {
		out.plan.Limit = clampLimit(q.Limit)
	}
	usedAliases := map[string]bool{own: true}
	for i, join := range q.Joins {
		alias := strings.TrimSpace(join.As)
		if alias == "" {
			return fail("joins", "a join needs an `as`")
		}
		if !querylang.PlainName(alias) {
			return fail("joins", fmt.Sprintf("%q is not a name", alias))
		}
		if alias == own {
			return fail("joins", fmt.Sprintf("%q is already this question's own source", alias))
		}
		if usedAliases[alias] {
			return fail("joins", fmt.Sprintf("%q already names a source of this question", alias))
		}
		usedAliases[alias] = true
		kind := strings.ToLower(strings.TrimSpace(join.Kind))
		if kind != "" && kind != domain.JoinLeft && kind != domain.JoinInner && kind != domain.JoinCross && kind != domain.JoinSemi && kind != domain.JoinAnti {
			return fail("joins", fmt.Sprintf("%q is not a kind of join", join.Kind))
		}
		if join.Source.Unnest != nil {
			path := fmt.Sprintf("joins[%d].source.unnest", i)
			if kind != domain.JoinCross || join.On.Kind != "" || join.On.Query != nil {
				return fail(path, "an array expansion requires a cross join without a condition")
			}
			rendered, ok := r.unnest(join.Source, alias, path)
			if !ok {
				return out, fields
			}
			out.plan.Joins = append(out.plan.Joins, rendered)
			r.inputRows.summarized = false
			continue
		}
		rightBase, right, names, release, bad := r.source(join.Source, alias, joined)
		if len(bad) != 0 {
			for path, message := range bad {
				fields[fmt.Sprintf("joins[%d].source", i)+"."+path] = message
				fields["joins"] = "source." + path + ": " + message
			}
			return out, fields
		}
		r.sources[alias] = names
		r.inputRows = r.inputRows.join(release, kind)
		rendered := queryplan.Join[*queryplan.Expr]{Alias: alias, Kind: kind, Right: right}
		if right == nil {
			rendered.Base = &rightBase
		}
		if kind == domain.JoinCross {
			if join.On.Kind != "" || join.On.Query != nil {
				return fail("joins", "a cross join has no condition")
			}
		} else {
			path := fmt.Sprintf("joins[%d].on", i)
			condition, ok := r.analyze(join.On, path, false)
			if !ok {
				return fail("joins", path+": the condition could not be written")
			}

			if condition.aggregate || condition.window {
				return fail(path, "on runs before anything is aggregated")
			}
			if condition.returns != datasource.TypeBoolean {
				return fail(path, "on needs a boolean condition")
			}
			// A statistic inside a condition is still a statistic: counting a set in ON reads a
			// number out of a column, which needs that column's aggregate authorization even
			// though an ordinary comparison in the same place needs none of the column's flags.
			if message := statisticsIn(condition.refs); message != "" {
				fields[path] = message
				return fail("joins", path+": the condition could not be written")
			}
			if message := checkExpandedFilters(condition.refs); message != "" {
				return fail(path, message)
			}
			rendered.On = condition.plan
		}
		if kind == domain.JoinSemi || kind == domain.JoinAnti {
			delete(r.sources, alias)
		}
		out.plan.Joins = append(out.plan.Joins, rendered)
	}
	if len(q.Select) == 0 {
		return fail("select", "a question that selects nothing has no answer in it")
	}
	if len(q.GroupSets) != 0 {
		if len(q.Group) != 0 || len(q.GroupKeys) != 0 {
			return fail("groupSets", "provide grouping keys inside the grouping sets")
		}
		sets, keys, ok := r.compileGroupingSets(q.GroupSets)
		if !ok {
			return out, fields
		}
		out.plan.GroupSets, r.groupingKeys = sets, keys
	}
	selects := make([]expression, len(q.Select))
	for i, selection := range q.Select {
		path := fmt.Sprintf("select[%d]", i)
		key := selectionKey(selection)
		if key == "" {
			return fail(path+".key", "this expression has no name of its own")
		}
		if !querylang.PlainName(key) && !(key == selection.Expr.OutputName() && answerName(key)) {
			return fail(path+".key", fmt.Sprintf("%q is not a name an answer can carry", key))
		}
		if _, exists := out.outputs[key]; exists {
			return fail(path+".key", fmt.Sprintf("%q names more than one selection", key))
		}
		value, ok := r.analyze(selection.Expr, path, false)
		if !ok {
			return out, fields
		}
		if querylang.OutputAliasesCanReplaceSources(c.engine) {
			conflicts, same := false, false
			for _, source := range r.sources {
				if input, exists := source[key]; exists {
					conflicts = true
					same = same || input.value.plan.Identity() == value.plan.Identity()
				}
			}
			if conflicts && !same {
				return fail(path+".key", "The output alias conflicts with an input field on ClickHouse; choose a distinct alias.")
			}
		}
		if depth == 1 || q.Distinct {
			if opaqueOutput(value) {
				return fail(path, "opaque values and containers of opaque values may not be displayed; select declared fields instead")
			}
			if message := checkReferences(value.refs, "show"); message != "" {
				return fail(path, message)
			}
		}
		selects[i], out.outputs[key] = value, value
		out.plan.Select = append(out.plan.Select, queryplan.Selection[*queryplan.Expr]{Expression: value.plan, Alias: key, Returns: value.returns})
	}
	groups := r.groupingKeys
	if groups == nil {
		groups = map[string]bool{}
	}
	positions := map[int]bool{}
	for _, position := range q.Group {
		if position < 1 || position > len(selects) {
			return fail("select", fmt.Sprintf("group %d is not one of the selections", position))
		}
		value := selects[position-1]
		if value.aggregate || value.window {
			return fail("select", fmt.Sprintf("group %d is a measure; a group is made of values", position))
		}
		if opaqueOutput(value) {
			return fail(fmt.Sprintf("select[%d]", position-1), "a group cannot hold an opaque state")
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			return fail(fmt.Sprintf("select[%d]", position-1), message)
		}
		groups[value.plan.Identity()] = true
		if !positions[position] {
			out.plan.Group = append(out.plan.Group, position)
			positions[position] = true
		}
	}
	for i, key := range q.GroupKeys {
		path := fmt.Sprintf("groupKeys[%d]", i)
		value, ok := r.analyze(key, path, false)
		if !ok {
			return out, fields
		}
		if value.aggregate || value.window || opaqueOutput(value) {
			return fail(path, "a grouping key must be a row value without an opaque state")
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			return fail(path, message)
		}
		if !groups[value.plan.Identity()] {
			groups[value.plan.Identity()] = true
			out.plan.GroupKeys = append(out.plan.GroupKeys, value.plan)
		}
	}
	grouped := len(groups) != 0 || len(q.GroupSets) != 0
	for _, value := range selects {
		grouped = grouped || value.aggregate
	}
	out.rows = r.inputRows
	if selectedStatistic(selects, true) {
		out.rows.summarized = true
	}
	if out.rows.required && !c.scope.enumerating {
		if !out.rows.summarized && (q.Distinct || q.Limit != 0 || q.LimitZero || q.Offset != 0) {
			return fail("select", aggregateResultRequired)
		}
		if depth == 1 && (!out.rows.summarized || !selectedStatistic(selects, false)) {
			return fail("select", aggregateResultRequired)
		}
		if !out.rows.summarized {
			for i, value := range selects {
				if value.window {
					return fail(fmt.Sprintf("select[%d]", i), "Aggregate before applying a window.")
				}
			}
		}
	}
	for i, e := range q.Where {
		path := fmt.Sprintf("where[%d]", i)
		value, ok := r.analyze(e, path, false)
		if !ok {
			continue
		}
		if value.aggregate || value.window {
			fields[path] = "where runs before anything is aggregated, so it cannot hold a measure"
			continue
		}
		if message := checkReferences(value.refs, "filter"); message != "" {
			fields[path] = message
			continue
		}
		if value.returns != datasource.TypeBoolean {
			fields[path] = "where needs a boolean condition"
			continue
		}
		out.plan.Where = append(out.plan.Where, value.plan)
	}
	having := make([]expression, len(q.Having))
	r.clauseAliases = out.outputs
	for i, e := range q.Having {
		path := fmt.Sprintf("having[%d]", i)
		value, ok := r.analyze(e, path, false)
		if !ok {
			continue
		}
		if value.window {
			fields[path] = "HAVING cannot use a window; filter it in an outer query"
			continue
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			fields[path] = message
			continue
		}
		if message := checkExpandedFilters(value.refs); message != "" {
			fields[path] = message
			continue
		}
		if value.returns != datasource.TypeBoolean {
			fields[path] = "having needs a boolean condition"
			continue
		}
		grouped = true
		having[i] = value
		out.plan.Having = append(out.plan.Having, value.plan)
	}
	r.clauseAliases = nil
	orders := make([]expression, len(q.Order))
	for i, order := range q.Order {
		path := fmt.Sprintf("order[%d]", i)
		if order.Nulls != "" && order.Nulls != "first" && order.Nulls != "last" {
			return fail(path, "NULL ordering must be first or last")
		}
		var value expression
		var ok bool
		alias := ""
		if order.Expr.Query != nil {
			r.error(path, "exists and in subqueries are not supported; use FROM or JOIN")
			continue
		}
		if order.Expr.Kind == domain.ExprColumn && order.Expr.From == "" && order.Expr.Grain == "" {
			value, ok = out.outputs[order.Expr.Name]
			if ok {
				alias = order.Expr.Name
			}
		}
		if !ok {
			value, ok = r.analyze(order.Expr, path, false)
		}
		if !ok {
			continue
		}
		if opaqueOutput(value) {
			fields[path] = "an order cannot hold an opaque state"
			continue
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			fields[path] = message
			continue
		}
		if q.Distinct && alias == "" {
			for _, selection := range q.Select {
				key := selectionKey(selection)
				if out.outputs[key].plan.Identity() == value.plan.Identity() {
					alias = key
					break
				}
			}
			if alias == "" {
				return fail(path, "ORDER BY with DISTINCT must use an output column")
			}
		}
		grouped = grouped || value.aggregate
		orders[i] = value
		sql := value.plan
		if alias != "" {
			sql = queryplan.Ref("", alias)
		}
		out.plan.Order = append(out.plan.Order, queryplan.Sort[*queryplan.Expr]{Expression: sql, Desc: order.Desc, Nulls: order.Nulls})
	}
	// Grouping validates SQL only; it never releases refs or synthesizes GROUP.
	if grouped {
		for i, value := range selects {
			if !groupCompatible(value, groups) {
				fields["select"] = fmt.Sprintf("select[%d] is a value that is not grouped by; add it to group", i)
			}
		}
		for i, value := range having {
			if !groupCompatible(value, groups) {
				fields[fmt.Sprintf("having[%d]", i)] = "having reads a value that is not grouped by"
			}
		}
		for i, value := range orders {
			if !groupCompatible(value, groups) {
				fields[fmt.Sprintf("order[%d]", i)] = "order reads a value that is not grouped by"
			}
		}
	}
	if depth == 1 {
		// Include the names registered by every source, including those reached through JOIN.
		out.plan.With = c.withs
	}
	return out, fields
}

func groupCompatible(value expression, groups map[string]bool) bool {
	if groups[value.plan.Identity()] {
		return true
	}
	if value.row {
		return false
	}
	for _, child := range value.children {
		if !groupCompatible(child, groups) {
			return false
		}
	}
	return true
}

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
			cte := r.compiler.keepLegacyCTE(source.CTE, digestAnswer(source.Query), inner.plan)
			return queryplan.Base[*queryplan.Expr]{Table: cte}, nil, r.derivedOutputs(inner, alias, cte), inner.rows, nil
		}
		return queryplan.Base[*queryplan.Expr]{Query: &inner.plan}, &inner.plan, r.derivedOutputs(inner, alias, ""), inner.rows, nil
	}
	item := r.scope.bound[source.Dataset]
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
		origin := &fieldOrigin{dataset: datasetIdentity(item), path: column.Name, column: column}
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
	return isState(kind) || kind == "blob" || kind == datasource.TypeOther || kind == datasource.TypeMap || kind == datasource.TypeStruct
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

func (r *resolver) analyzeAccess(e domain.Expr, path string, inside bool) (expression, bool) {
	arity := 1
	if e.Kind == domain.ExprIndex {
		arity = 2
	}
	if len(e.Args) != arity || e.Name != "" || e.From != "" || e.Fn != "" || e.Op != "" ||
		e.Grain != "" || e.Zone != "" || e.Type != "" || e.Value != "" || len(e.Whens) != 0 || e.Else != nil ||
		(e.Kind == domain.ExprField && !querylang.PlainName(e.Field)) || (e.Kind == domain.ExprIndex && e.Field != "") {
		return r.error(path, "invalid field or index expression")
	}
	base, ok := r.analyze(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	if base.field == nil {
		return r.error(path, "this value has no declared field structure")
	}
	parent := base.field
	origin := &fieldOrigin{dataset: parent.dataset, path: parent.path,
		deps: append([]reference(nil), parent.deps...), expanded: parent.expanded}
	var sql *queryplan.Expr
	if e.Kind == domain.ExprField {
		if base.returns != datasource.TypeStruct {
			return r.error(path, "only a struct has named fields")
		}
		found := false
		for _, field := range parent.column.Fields {
			if field.Name == e.Field {
				origin.column, found = field, true
				break
			}
		}
		if !found {
			return r.error(path, fmt.Sprintf("no declared field %q in %q", e.Field, parent.path))
		}
		origin.path += "." + e.Field
		sql = operation(path, "this database cannot access struct fields", queryplan.Field, e.Field, base.plan)
	} else {
		kind, keyType := base.returns, datasource.TypeNumber
		switch kind {
		case datasource.TypeArray:
			if parent.column.Element == nil {
				return r.error(path, "this array has no declared element type")
			}
			selector := e.Args[1]
			index, err := strconv.ParseInt(selector.Value, 10, 32)
			if selector.Kind != domain.ExprLiteral || selector.Type != datasource.TypeNumber || err != nil || index < 1 {
				return r.error(path+".args[1]", "an array index is a positive integer literal, starting at 1")
			}
			origin.column = *parent.column.Element
			origin.path += "[]"
		case datasource.TypeMap:
			if parent.column.Key == nil || parent.column.Value == nil {
				return r.error(path, "this map has no declared key or value type")
			}
			keyType, origin.column = parent.column.Key.DataType, *parent.column.Value
			origin.path += "{}"
		default:
			if shape, legacy := datasource.MapShapeOf(kind); legacy {
				keyType = shape.Key
				origin.column = parent.column
				origin.column.DataType = shape.Value
				kind = datasource.TypeMap
			} else {
				return r.error(path, "only an array or map can be indexed")
			}
		}
		selector, good := r.analyze(e.Args[1], path+".args[1]", inside)
		if !good {
			return expression{}, false
		}
		if selector.returns != keyType || selector.aggregate {
			return r.error(path+".args[1]", "the selector must match the declared key type and may not aggregate")
		}
		if message := r.expressionAccess(selector.refs, "filter"); message != "" {
			return r.error(path+".args[1]", message)
		}
		for _, ref := range selector.refs {
			ref.condition, ref.selector = true, true
			origin.deps = append(origin.deps, ref)
		}
		sql = operation(path, "this database cannot index arrays or maps", queryplan.Index, "", base.plan, selector.plan)
		sql.Type = kind
	}
	return expression{plan: sql, returns: origin.column.DataType, refs: fieldReferences(origin),
		aggregate: base.aggregate, row: base.row, children: []expression{base}, precedence: 100,
		countable: true, moment: queryplan.MomentOf(origin.column), field: origin}, true
}

func (r *resolver) analyze(e domain.Expr, path string, insideAggregate bool) (expression, bool) {
	// Reject expression subqueries on every compiler path, independently of parser checks.
	if e.Query != nil || e.Kind == domain.ExprExists {
		return r.error(path, "exists and in subqueries are not supported; use FROM or JOIN")
	}
	if e.Kind != domain.ExprCall && (e.Distinct || e.Window != nil || e.Filter != nil) {
		return r.error(path, "only a function call can use DISTINCT, FILTER or OVER")
	}
	switch e.Kind {
	case domain.ExprField, domain.ExprIndex:
		return r.analyzeAccess(e, path, insideAggregate)
	case domain.ExprColumn:
		alias := e.From
		if alias == "" {
			alias = r.own
		}
		table, ok := r.sources[alias]
		if !ok {
			return r.error(path, fmt.Sprintf("%q is not a source of this question", e.From))
		}
		found, ok := table[e.Name]
		if !ok {
			if value, hasAlias := r.clauseAliases[e.Name]; e.From == "" && e.Grain == "" && hasAlias {
				found = name{value: value}
			} else {
				return r.error(path, fmt.Sprintf("no column or measure named %q", e.Name))
			}
		}
		if found.measureError != "" {
			return r.error(path, found.measureError)
		}
		value := found.value
		if insideAggregate && value.aggregate {
			return r.error(path, fmt.Sprintf("%q is already a measure, so it may not sit inside another aggregate", e.Name))
		}
		if e.Grain == "" {
			return value, true
		}
		if found.column == nil {
			// A derived source has no declaration of its own, but its outputs still carry the moment
			// they were read from. A bucket over one is the same round, with no second permission
			// path and no declaration to invent.
			at := value.moment
			if at.DataType != datasource.TypeDate && at.DataType != datasource.TypeDateTime &&
				at.DataType != datasource.TypeInstant && at.DataType != datasource.TypeTime &&
				!(at.DataType == datasource.TypeNumber && at.EpochUnit != "") {
				// A measure or an ordinary derived name has no moment to read at a grain: allowing
				// one would be a second, unchecked way to bucket an answer.
				return r.error(path, fmt.Sprintf("%q is not a column of this dataset", e.Name))
			}
			at.Target = e.Zone
			sql := operation(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain), queryplan.TruncateTime, e.Grain, operand(value, 50, false))
			sql.Moment = at
			value.plan, value.countable, value.precedence = sql, false, 100
			return value, true
		}
		column := *found.column
		if !column.Temporal {
			return r.error(path, fmt.Sprintf("%q is not a time, so it has no grain", e.Name))
		}
		if !domain.IsGrain(e.Grain) || !grainFits(column, e.Grain) {
			return r.error(path, fmt.Sprintf("%q is a %s: it is read by %s, not by the %s", e.Name, column.DataType, strings.Join(grainsFor(column), ", "), e.Grain))
		}
		roundSQL := value.plan
		if column.DataType == datasource.TypeNumber {
			roundSQL = operand(value, 50, false)
		}
		at := queryplan.MomentOf(column)
		at.Target = e.Zone
		sql := operation(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain), queryplan.TruncateTime, e.Grain, roundSQL)
		sql.Moment = at
		value.plan, value.countable, value.precedence = sql, false, 100
		// The same rule the other grain path states: what a bucket is, is a reading of the clock it
		// was cut in. A text column is the one that does not change — a slice is still the text.
		switch column.DataType {
		case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
			held := at.Zone
			if at.Target != "" {
				held = at.Target
			}
			value.returns = datasource.TypeDateTime
			value.moment = queryplan.Moment{DataType: datasource.TypeDateTime, Zone: held}
		}
		return value, true
	case domain.ExprLiteral:
		if e.Type == domain.TypeNull && e.Value == "" {
			return expression{plan: literalPlan(e, path), returns: domain.TypeNull, precedence: 100}, true
		}
		if e.Type != domain.TypeNull && !datasource.KnownType(e.Type) {
			return r.error(path, fmt.Sprintf("%q is not a kind of value", e.Type))
		}
		if !querylang.ValidLiteral(e.Type, e.Value) {
			return r.error(path, fmt.Sprintf("%q is not a %s", e.Value, e.Type))
		}
		sql := literalPlan(e, path)
		if layout, temporal := queryplan.TemporalLiteralLayout(e.Type, e.Value); temporal {
			if _, err := time.Parse(layout, e.Value); err != nil {
				return r.error(path, fmt.Sprintf("%q is not a valid %s literal", e.Value, e.Type))
			}
			sql.Op = queryplan.TemporalLiteral
		}
		return expression{plan: sql, returns: e.Type, precedence: 100}, true
	case domain.ExprCall:
		if e.Window != nil {
			if insideAggregate || r.publishingMeasure {
				return r.error(path, "a window cannot be used inside an aggregate or published measure")
			}
			return r.analyzeWindow(e, path)
		}
		return r.analyzeCall(e, path, insideAggregate)
	case domain.ExprBinary:
		return r.analyzeBinary(e, path, insideAggregate)
	case domain.ExprUnary:
		if !oneSided(e.Op) {
			return r.error(path, fmt.Sprintf("%q is not an operator that takes one side", e.Op))
		}
		if len(e.Args) != 1 {
			return r.error(path, fmt.Sprintf("%q takes one side", e.Op))
		}
		value, ok := r.analyze(e.Args[0], path+".args[0]", insideAggregate)
		if !ok {
			return expression{}, false
		}
		out := combine(value)
		out.returns = datasource.TypeBoolean
		if e.Op == domain.OpNot {
			if value.returns != datasource.TypeBoolean {
				return r.error(path, "not takes a boolean")
			}
			out.plan = queryplan.Node(queryplan.Not, "", value.plan)
		} else {
			out.plan = operation(path, "this database cannot write "+e.Op, queryplan.Compare, e.Op, operand(value, 30, true))
		}
		out.precedence = 30
		if e.Op == domain.OpNot {
			out.precedence = 20
		}
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
		return out, true
	case domain.ExprCase:
		if len(e.Whens) == 0 {
			return r.error(path, "a case needs at least one when")
		}
		out := expression{precedence: 100}
		var branches []*queryplan.Expr
		parts := []expression{}
		for i, arm := range e.Whens {
			cond, ok := r.analyze(arm.Cond, fmt.Sprintf("%s.whens[%d].cond", path, i), insideAggregate)
			if !ok {
				return expression{}, false
			}
			if cond.returns != datasource.TypeBoolean {
				return r.error(path, "a case condition must be boolean")
			}
			then, ok := r.analyze(arm.Then, fmt.Sprintf("%s.whens[%d].then", path, i), insideAggregate)
			if !ok {
				return expression{}, false
			}
			if out.returns == "" || out.returns == domain.TypeNull {
				out.returns = then.returns
			} else if then.returns != domain.TypeNull && out.returns != then.returns {
				return r.error(path, "case branches must have matching types")
			}
			conditionRefs := append([]reference(nil), cond.refs...)
			for i := range conditionRefs {
				conditionRefs[i].condition = true
			}
			cond.refs = conditionRefs
			parts = append(parts, cond, then)
			branches = append(branches, cond.plan, then.plan)
		}
		if e.Else != nil {
			value, ok := r.analyze(*e.Else, path+".else", insideAggregate)
			if !ok {
				return expression{}, false
			}
			if out.returns == domain.TypeNull {
				out.returns = value.returns
			} else if value.returns != domain.TypeNull && value.returns != out.returns {
				return r.error(path, "case branches must have matching types")
			}
			parts = append(parts, value)
			branches = append(branches, value.plan)
		}
		combined := combine(parts...)
		out.refs, out.aggregate, out.window, out.children = combined.refs, combined.aggregate, combined.window, combined.children
		out.plan = queryplan.Node(queryplan.Case, "", branches...)
		return out, true
	case domain.ExprList:
		return r.error(path, "a list is only valid on the right of in")
	default:
		return r.error(path, fmt.Sprintf("%q is not a kind of expression this build knows", e.Kind))
	}
}

func operand(value expression, precedence int, right bool) *queryplan.Expr {
	if value.precedence < precedence || (right && value.precedence == precedence) {
		return queryplan.Node(queryplan.Parentheses, "", value.plan)
	}
	return value.plan
}

// comparison is the set of operators that ask about a value rather than compute one. Only those put
// a column and a moment side by side, and only there does `now` have a clock to be written in.
func comparison(op string) bool {
	switch op {
	case domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte,
		domain.OpDistinct, domain.OpNotDistinct, domain.OpIn, domain.OpNotIn:
		return true
	}
	return false
}

func (r *resolver) analyzeBinary(e domain.Expr, path string, inside bool) (expression, bool) {
	if !knownOp(e.Op) {
		return r.error(path, fmt.Sprintf("%q is not an operator this build knows", e.Op))
	}
	if oneSided(e.Op) {
		return r.error(path, fmt.Sprintf("%q takes one side", e.Op))
	}
	if len(e.Args) != 2 {
		return r.error(path, fmt.Sprintf("%q takes two sides", e.Op))
	}
	left, ok := r.analyze(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	var right expression
	if orderedComparison(e.Op) && !sortableMoment(left.moment) {
		return r.error(path, "this stored time layout cannot be compared by range without changing the time column")
	}
	if e.Op == domain.OpIn || e.Op == domain.OpNotIn {
		list := e.Args[1]
		if list.Kind != domain.ExprList || list.Query != nil || len(list.Args) == 0 {
			return r.error(path+".args[1]", "in requires a nonempty value list; subqueries are not supported")
		}
		var sqls []*queryplan.Expr
		values := []expression{}
		for i, entry := range list.Args {
			value, ok := r.analyze(entry, fmt.Sprintf("%s.args[1].args[%d]", path, i), inside)
			if !ok {
				return expression{}, false
			}
			if boundary := timeBoundary(entry, left, path); boundary != nil {
				value.plan, value.returns = boundary, left.returns
			}
			if value.returns != domain.TypeNull && value.returns != left.returns {
				return r.error(path, "in values must match the left operand type")
			}
			values, sqls = append(values, value), append(sqls, value.plan)
		}
		right = combine(values...)
		right.plan = queryplan.Node(queryplan.List, "", sqls...)
	} else {
		// The column on the left is what the right-hand moment has to be written for: `now` becomes
		// the instant it stands for, in that column's clock, so the engine can fold it and a
		// partition can be pruned. Only while this side is read, and only for a comparison.
		outer := r.momentOn
		if comparison(e.Op) && left.moment.DataType != "" {
			hint := left.moment
			// A date keeps no clock of its own — the day it names is the same day everywhere — but
			// the column may still have declared which one its days were cut in, and that is what
			// decides where "seven days ago" falls.
			if hint.Zone == "" && len(left.refs) == 1 {
				hint.Zone = left.refs[0].column.TimeZone()
			}
			r.momentOn = &hint
		}
		right, ok = r.analyze(e.Args[1], path+".args[1]", inside)
		r.momentOn = outer
		if !ok {
			return expression{}, false
		}
		if orderedComparison(e.Op) && !sortableMoment(right.moment) {
			return r.error(path, "this stored time layout cannot be compared by range without changing the time column")
		}
		for _, pair := range []struct {
			literal domain.Expr
			value   *expression
			column  expression
		}{{e.Args[1], &right, left}, {e.Args[0], &left, right}} {
			if !comparison(e.Op) {
				break
			}
			if boundary := timeBoundary(pair.literal, pair.column, path); boundary != nil {
				pair.value.plan, pair.value.returns = boundary, pair.column.returns
			}
			if (pair.column.moment.Layout != "" || pair.column.moment.EpochUnit != "") &&
				pair.value.returns != pair.column.returns && pair.value.returns != domain.TypeNull {
				return r.error(path, "use a typed date or timestamp literal or a value in the stored time format")
			}
		}
	}
	out := combine(left, right)
	out.returns, out.precedence = datasource.TypeBoolean, 30
	operationKind := queryplan.Compare
	switch e.Op {
	case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
		if left.returns != datasource.TypeNumber || right.returns != datasource.TypeNumber {
			return r.error(path, "arithmetic requires two numbers")
		}
		operationKind = queryplan.Arithmetic
		out.returns, out.precedence = datasource.TypeNumber, 40
		if e.Op == domain.OpMul || e.Op == domain.OpDiv || e.Op == domain.OpMod {
			out.precedence = 50
		}
	case domain.OpAnd, domain.OpOr:
		if left.returns != datasource.TypeBoolean || right.returns != datasource.TypeBoolean {
			return r.error(path, "and/or require two booleans")
		}
		out.plan = queryplan.Node(queryplan.AndOr, e.Op, left.plan, right.plan)
		out.precedence = 100
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
		return out, true
	case domain.OpLike:
		if left.returns != datasource.TypeText || right.returns != datasource.TypeText {
			return r.error(path, "like requires two text values")
		}
	}
	if operationKind == queryplan.Arithmetic {
		lhs, rhs := operand(left, out.precedence, false), operand(right, out.precedence, true)
		out.plan = queryplan.Node(operationKind, e.Op, lhs, rhs)
	} else {
		if isOpaque(left.returns) || isOpaque(right.returns) {
			return r.error(path, "opaque states require an explicit set operation")
		}
		out.plan = operation(path, "this database cannot write "+e.Op, queryplan.Compare, e.Op, operand(left, 30, true), operand(right, 30, true))
		// A comparison can be carried through aliases before a statistic consumes it.
		refs := append([]reference(nil), out.refs...)
		for i := range refs {
			refs[i].condition = true
		}
		out.refs = refs
	}
	return out, true
}

func (r *resolver) analyzeCall(e domain.Expr, path string, inside bool) (expression, bool) {
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	if strings.HasPrefix(fn, "cast_") && e.Filter == nil && !e.Distinct {
		return r.analyzeCast(e, fn, path, inside)
	}
	spec, known := querylang.Function(fn)
	if !known {
		if fn == "count_distinct" {
			return r.error(path, "Use COUNT(DISTINCT value) for a distinct count.")
		}
		return r.error(path, fmt.Sprintf("%q is not a function this build knows", e.Fn))
	}
	if e.Distinct && (!spec.Distinct || len(e.Args) != 1) {
		return r.error(path, "COUNT(DISTINCT ...) requires one argument")
	}
	if e.Filter != nil && !spec.Filter {
		return r.error(path, "FILTER requires a supported aggregate")
	}
	if spec.Window == querylang.RankingWindow || spec.Window == querylang.OffsetWindow {
		return r.error(path, fn+" requires OVER")
	}
	if spec.Rule == querylang.Grouping {
		return r.analyzeGrouping(e, path, inside)
	}
	sqlAggregate := spec.Aggregate
	if sqlAggregate && inside {
		return r.error(path, fmt.Sprintf("%q folds rows, and it may not sit inside another aggregate", fn))
	}
	switch spec.Rule {
	case querylang.Extremum:
		return r.analyzeArgExtremum(e, fn, path, inside)
	case querylang.Grain:
		return r.analyzeGrain(e, path, inside)
	case querylang.DateShift:
		return r.analyzeShift(e, path, inside)
	case querylang.DateDifference:
		return r.analyzeDiff(e, path, inside)
	case querylang.ToDate:
		return r.analyzeToDate(e, path, inside)
	case querylang.AtZone:
		return r.analyzeAtZone(e, path, inside)
	}
	if !spec.Accepts(len(e.Args)) {
		return r.error(path, spec.ArityError(len(e.Args)))
	}
	if spec.Rule == querylang.CollectionLookup {
		base, ok := r.analyze(e.Args[0], path+".args[0]", inside)
		if !ok {
			return expression{}, false
		}
		if base.field != nil && (base.returns == datasource.TypeArray || base.returns == datasource.TypeMap) {
			return r.analyzeAccess(domain.Expr{Kind: domain.ExprIndex, Args: e.Args}, path, inside)
		}
	}
	var values []expression
	var args []*queryplan.Expr
	var types []string
	for i, arg := range e.Args {
		value, ok := r.analyze(arg, fmt.Sprintf("%s.args[%d]", path, i), inside || sqlAggregate)
		if !ok {
			return expression{}, false
		}
		values, args, types = append(values, value), append(args, value.plan), append(types, value.returns)
	}
	out := combine(values...)
	if spec.Access == querylang.Statistical {
		if message := r.expressionAccess(out.refs, "aggregate"); message != "" {
			return r.error(path, message)
		}
	}
	returns, valid := spec.ResolveTypes(types)
	if spec.Rule == querylang.ArrayContains && values[0].field != nil && values[0].field.column.Element != nil {
		valid = valid && values[0].field.column.Element.DataType == types[1]
	}
	if !valid {
		return r.error(path, fmt.Sprintf("%s has incompatible argument types: %s", fn, strings.Join(types, ", ")))
	}
	out.returns = returns
	switch spec.Access {
	case querylang.Presence:
		if len(values) != 0 && !values[0].countable {
			if message := r.expressionAccess(out.refs, "filter"); message != "" {
				return r.error(path, message)
			}
		}
	case querylang.Keys:
		column, ok := r.columnOf(e.Args[0])
		if values[0].field != nil {
			column, ok = &values[0].field.column, true
		}
		if !ok || !column.AllowMapKeys {
			return r.error(path, "this column does not allow its keys to be listed")
		}
		// The names are what was authorized, not a value read off the column, so the reference ends
		// here rather than being checked again as a projection of the map.
		out.refs = nil
	}
	if spec.Rule == querylang.Percentile && (values[1].aggregate || !groupCompatible(values[1], nil) || len(values[1].refs) != 0) {
		return r.error(path, "percentile probability must be a constant")
	}
	if spec.Rule == querylang.Percentile && e.Args[1].Kind == domain.ExprLiteral {
		probability, err := strconv.ParseFloat(e.Args[1].Value, 64)
		if err != nil || probability < 0 || probability > 1 {
			return r.error(path, "percentile probability must be between 0 and 1")
		}
	}
	if spec.Rule == querylang.ArrayContains {
		// PostgreSQL uses value = ANY(array); parenthesize a conditional value as a whole.
		args[1] = operand(values[1], 30, true)
	}
	if spec.Rule == querylang.Clock && r.momentOn != nil && queryplan.CanEncodeClock(*r.momentOn) {
		out.plan = operation(path, "the stored time column cannot encode the query clock", queryplan.ClockLiteral, "")
		out.plan.Moment, out.returns = *r.momentOn, r.momentOn.DataType
		return out, true
	}
	message := "this database cannot write " + fn
	if e.Distinct {
		message = "COUNT(DISTINCT ...) requires a database connection"
	}
	out.plan = operation(path, message, queryplan.Call, fn, args...)
	out.plan.Types, out.plan.Distinct = types, e.Distinct
	if e.Filter != nil {
		predicate, ok := r.aggregateFilter(*e.Filter, path)
		if !ok {
			return expression{}, false
		}
		out.plan.Filter = predicate.plan
	}
	if !spec.Available(r.engine) || (e.Distinct && !spec.AllowsDistinct(r.engine)) {
		return r.error(path, message)
	}
	// Discharge the input only after the function's own permissions have been satisfied.
	if spec.Access != querylang.Preserve {
		out.refs = nil
	}
	if sqlAggregate {
		out.aggregate, out.row, out.children = true, false, nil
		out.statisticResult = true
	}
	return out, true
}

// keepLegacyCTE accepts older structured questions that carry the body on each reference.
func (c *queryCompiler) keepLegacyCTE(name, written string, asked queryplan.Bound) string {
	if c.legacy == nil {
		c.legacy = map[string]string{}
	}
	final := name
	for at := 2; ; at++ {
		previous, taken := c.legacy[final]
		_, named := c.ctes[final]
		if !taken && !named {
			break
		}
		if taken && previous == written {
			return final
		}
		final = fmt.Sprintf("%s_%d", name, at)
	}
	c.legacy[final] = written
	c.withs = append(c.withs, queryplan.With[*queryplan.Expr]{Name: final, Body: asked})
	return final
}

func operation(path, message string, op queryplan.Operation, name string, args ...*queryplan.Expr) *queryplan.Expr {
	node := queryplan.Node(op, name, args...)
	node.Failure = queryplan.Failure{Path: path, Message: message}
	return node
}

func literalPlan(expr domain.Expr, path string) *queryplan.Expr {
	node := operation(path, fmt.Sprintf("%q is not a %s", expr.Value, expr.Type), queryplan.Literal, "")
	node.Type, node.Value = expr.Type, expr.Value
	return node
}
