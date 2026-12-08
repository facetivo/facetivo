package compiler

import (
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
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
	datasets      map[string]*domain.Dataset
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
	plan    queryplan.Bound
	outputs map[string]expression
	rows    rowRelease
}

// queryCompiler owns CTE symbols and field lineage for one statement.
type queryCompiler struct {
	engine      string
	datasets    map[string]*domain.Dataset
	enumerating bool
	shardedRead bool
	shardRoute  ShardResolver
	ctes        map[string]compiledQuestion
	withs       []queryplan.With[*queryplan.Expr]
	legacy      map[string]string
}

// MaxDepth bounds nested SELECTs and CTEs in a governed query.
const MaxDepth = 12

// Bind resolves an already authorized question against a snapshot of dataset declarations.
// For a value list, enumerate permits the caller's single-column DISTINCT query.
func Bind(q *domain.Question, engine string, datasets map[string]*domain.Dataset, enumerate bool) (queryplan.Bound, map[string]string) {
	return BindRouted(q, engine, datasets, enumerate, nil)
}

// BindRouted resolves a routed dataset only after its WHERE predicates have been bound and checked.
func BindRouted(q *domain.Question, engine string, datasets map[string]*domain.Dataset, enumerate bool, route ShardResolver) (queryplan.Bound, map[string]string) {
	c := &queryCompiler{engine: engine, datasets: datasets, enumerating: enumerate, ctes: map[string]compiledQuestion{}, shardRoute: route}
	bound, fields := c.question(q, 1)
	return bound.plan, fields
}

func (c *queryCompiler) question(q *domain.Question, depth int) (compiledQuestion, map[string]string) {
	out := compiledQuestion{outputs: map[string]expression{}}
	fields := map[string]string{}
	fail := func(path, message string) (compiledQuestion, map[string]string) {
		fields[path] = message
		return out, fields
	}
	if q == nil || depth > MaxDepth {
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
		own: own, sources: map[string]map[string]name{}, datasets: c.datasets, compiler: c}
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
	if out.rows.required && !c.enumerating {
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
		out.plan.Order = append(out.plan.Order, queryplan.Sort[*queryplan.Expr]{Expression: sql, Desc: order.Desc, Nulls: order.Nulls, Returns: value.returns})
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
	if len(fields) == 0 {
		flat := depth == 1 && len(q.With)+len(q.Joins) == 0
		if err := c.checkShardRead(q.From, own, &out.plan, &out.plan.From, flat); err != nil {
			return fail("where", err.Error())
		}
		for i, join := range q.Joins {
			if err := c.checkShardRead(join.Source, strings.TrimSpace(join.As), &out.plan, out.plan.Joins[i].Base, false); err != nil {
				return fail("where", err.Error())
			}
		}
	}
	return out, fields
}
