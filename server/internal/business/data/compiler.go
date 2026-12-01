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
	sql        string
	returns    string
	refs       []reference
	aggregate  bool
	row        bool
	children   []expression
	precedence int
	countable  bool // Only direct field transport preserves presence-count permission.
	// moment is how the source stores time, carried so a conversion can be written without parsing
	// the SQL it came from.
	moment dialect.Moment
	// at is the moment this expression already stands for, when it was written as a constant of the
	// statement's own clock rather than read from a row; `fixed` says whether it is one. A fixed
	// expression can be moved and rewritten, which is how a window of time becomes one constant.
	at    time.Time
	fixed bool
	field *fieldOrigin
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
	boundMeasure bool
}

type resolver struct {
	dialect dialect.Dialect
	fields  map[string]string
	depth   int
	own     string
	sources map[string]map[string]name
	scope   *scopeSet
	// A published measure may use private inputs inside its approved statistic.
	publishingMeasure bool
	// momentOn is the column the expression being read is compared with, carried so `now` can be
	// written in that column's own clock and shape. Nil everywhere else: a clock with no column to
	// agree with is written the engine's way.
	momentOn *dialect.Moment
}

type compiledQuestion struct {
	asked   dialect.Asked
	outputs map[string]expression
}

func compileQuestion(q *domain.Question, written dialect.Dialect, depth int, scope *scopeSet) (compiledQuestion, map[string]string) {
	out := compiledQuestion{outputs: map[string]expression{}}
	fields := map[string]string{}
	fail := func(path, message string) (compiledQuestion, map[string]string) {
		fields[path] = message
		return out, fields
	}
	if q == nil || depth > askMaxDepth {
		return fail("", "this question is written out of too many others")
	}
	if depth > 1 && (q.Limit > 0 || q.Offset > 0) {
		return fail("limit", "a nested question is read whole; a limit or an offset belongs to the question that asks")
	}
	own := strings.TrimSpace(q.From.As)
	if own != "" && !dialect.PlainName(own) {
		return fail("from.as", fmt.Sprintf("%q is not a name", own))
	}
	if len(q.Joins) > 0 && own == "" {
		return fail("from.as", "a question with a join has to name its own source too")
	}
	r := &resolver{dialect: written, fields: fields, depth: depth,
		own: own, sources: map[string]map[string]name{}, scope: scope}
	joined := len(q.Joins) != 0
	base, _, names, sourceFields := r.source(q.From, own, joined)
	if len(sourceFields) != 0 {
		return out, prefixedFields("from", sourceFields)
	}
	r.sources[own] = names
	out.asked.From, out.asked.FromAlias = base, own
	if q.From.CTE != "" && base.Table == own {
		// `from recent` reads a table called recent: writing `as recent` again says nothing and is
		// one more name for a reader to reconcile.
		out.asked.FromAlias = ""
	}
	if depth == 1 {
		out.asked.Limit, out.asked.Offset = clampLimit(q.Limit), clampOffset(q.Offset)
	}
	for i, join := range q.Joins {
		alias := strings.TrimSpace(join.As)
		if alias == "" {
			return fail("joins", "a join needs an `as`")
		}
		if !dialect.PlainName(alias) {
			return fail("joins", fmt.Sprintf("%q is not a name", alias))
		}
		if alias == own {
			return fail("joins", fmt.Sprintf("%q is already this question's own source", alias))
		}
		if _, exists := r.sources[alias]; exists {
			return fail("joins", fmt.Sprintf("%q already names a source of this question", alias))
		}
		kind := strings.ToLower(strings.TrimSpace(join.Kind))
		if kind != "" && kind != domain.JoinLeft && kind != domain.JoinInner && kind != domain.JoinCross {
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
			out.asked.Joins = append(out.asked.Joins, rendered)
			continue
		}
		rightBase, right, names, bad := r.source(join.Source, alias, joined)
		if len(bad) != 0 {
			for path, message := range bad {
				fields[fmt.Sprintf("joins[%d].source", i)+"."+path] = message
				fields["joins"] = "source." + path + ": " + message
			}
			return out, fields
		}
		r.sources[alias] = names
		rendered := dialect.Join{Alias: alias, Kind: kind, Right: right}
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

			if condition.aggregate {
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
			rendered.On = condition.sql
		}
		out.asked.Joins = append(out.asked.Joins, rendered)
	}
	if len(q.Select) == 0 {
		return fail("select", "a question that selects nothing has no answer in it")
	}
	selects := make([]expression, len(q.Select))
	for i, selection := range q.Select {
		path := fmt.Sprintf("select[%d]", i)
		key := selectionKey(selection)
		if key == "" {
			return fail(path+".key", "this expression has no name of its own")
		}
		if !dialect.PlainName(key) && !(key == selection.Expr.OutputName() && answerName(key)) {
			return fail(path+".key", fmt.Sprintf("%q is not a name an answer can carry", key))
		}
		if _, exists := out.outputs[key]; exists {
			return fail(path+".key", fmt.Sprintf("%q names more than one selection", key))
		}
		value, ok := r.analyze(selection.Expr, path, false)
		if !ok {
			return out, fields
		}
		if written.Name == "clickhouse" {
			conflicts, same := false, false
			for _, source := range r.sources {
				if input, exists := source[key]; exists {
					conflicts = true
					same = same || input.value.sql == value.sql
				}
			}
			if conflicts && !same {
				return fail(path+".key", "The output alias conflicts with an input field on ClickHouse; choose a distinct alias.")
			}
		}
		if depth == 1 {
			if opaqueOutput(value) {
				return fail(path, "opaque values and containers of opaque values may not be displayed; select declared fields instead")
			}
			if message := checkReferences(value.refs, "show"); message != "" {
				return fail(path, message)
			}
		}
		selects[i], out.outputs[key] = value, value
		out.asked.Select = append(out.asked.Select, dialect.Selection{Expression: value.sql, Alias: key, Returns: value.returns})
	}
	groups := map[string]bool{}
	positions := map[int]bool{}
	for _, position := range q.Group {
		if position < 1 || position > len(selects) {
			return fail("select", fmt.Sprintf("group %d is not one of the selections", position))
		}
		value := selects[position-1]
		if value.aggregate {
			return fail("select", fmt.Sprintf("group %d is a measure; a group is made of values", position))
		}
		if opaqueOutput(value) {
			return fail(fmt.Sprintf("select[%d]", position-1), "a group cannot hold an opaque state")
		}
		if message := checkReferences(value.refs, "show"); message != "" {
			return fail(fmt.Sprintf("select[%d]", position-1), message)
		}
		groups[value.sql] = true
		if !positions[position] {
			out.asked.Group = append(out.asked.Group, position)
			positions[position] = true
		}
	}
	grouped := len(groups) != 0
	for _, value := range selects {
		grouped = grouped || value.aggregate
	}
	for i, e := range q.Where {
		path := fmt.Sprintf("where[%d]", i)
		value, ok := r.analyze(e, path, false)
		if !ok {
			continue
		}
		if value.aggregate {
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
		out.asked.Where = append(out.asked.Where, value.sql)
	}
	having := make([]expression, len(q.Having))
	for i, e := range q.Having {
		path := fmt.Sprintf("having[%d]", i)
		value, ok := r.analyze(e, path, false)
		if !ok {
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
		out.asked.Having = append(out.asked.Having, value.sql)
	}
	orders := make([]expression, len(q.Order))
	for i, order := range q.Order {
		path := fmt.Sprintf("order[%d]", i)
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
		grouped = grouped || value.aggregate
		orders[i] = value
		sql := value.sql
		if alias != "" {
			sql = written.Quote(alias)
		}
		out.asked.Order = append(out.asked.Order, dialect.Sort{Expression: sql, Desc: order.Desc})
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
		out.asked.With = scope.withs
	}
	return out, fields
}

// analyzeAtZone reads `at_time_zone('Asia/Shanghai', ordered_on)`: the same moment as a wall clock
// reading in another zone. The two kinds of time move in opposite directions, and the column's type
// is what says which one this is: an instant is one moment shown differently, and a reading has to
// be placed in the clock it came from before it can be shown in the new one.
func (r *resolver) analyzeAtZone(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 2 {
		return r.error(path, "at_time_zone takes a zone and a time")
	}
	zone := e.Args[0]
	if zone.Kind != domain.ExprLiteral || zone.Type != datasource.TypeText || strings.TrimSpace(zone.Value) == "" {
		return r.error(path, "the first argument of at_time_zone is a zone written as text: "+
			"'UTC', 'Asia/Shanghai', 'Etc/GMT+8'")
	}
	value, ok := r.timeValue(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	// A calendar day and a time of day have no clock to move — the same day is the same day
	// wherever it is read — so a conversion of either is the value itself.
	if value.moment.DataType == datasource.TypeDate || value.moment.DataType == datasource.TypeTime {
		return value, true
	}
	sql, ok := r.dialect.Zone(value.sql, value.moment, zone.Value)
	if !ok {
		return r.error(path, "this database cannot read that time in "+zone.Value)
	}
	// What comes back is that reading, in that zone: a wall time, whichever of the two went in.
	out := value
	out.sql, out.returns, out.countable, out.precedence = sql, datasource.TypeDateTime, false, 100
	out.moment = dialect.Moment{DataType: datasource.TypeDateTime, Zone: zone.Value}
	return out, true
}

// grainWord is the grain an argument names. Every date operation here takes it the same way — as the
// first argument, written as text — so a statement never has to say what a `2` means.
func (r *resolver) grainWord(arg domain.Expr, path, what string) (string, bool) {
	if arg.Kind != domain.ExprLiteral || arg.Type != datasource.TypeText || !domain.IsGrain(arg.Value) {
		r.error(path, "the first argument of "+what+" is a grain written as text: one of "+
			strings.Join(domain.Grains(), ", "))
		return "", false
	}
	return arg.Value, true
}

// timeValue analyzes an argument that has to be a moment, and says so if it is not.
func (r *resolver) timeValue(arg domain.Expr, path string, inside bool) (expression, bool) {
	value, ok := r.analyze(arg, path, inside)
	if !ok {
		return expression{}, false
	}
	if value.returns != datasource.TypeDate && value.returns != datasource.TypeDateTime &&
		value.returns != datasource.TypeInstant {
		return r.error(path, fmt.Sprintf("%q is not a time", value.returns))
	}
	return value, true
}

// analyzeShift reads `date_add('day', 7, ordered_on)` and its subtraction: a time moved by a count of
// grains. The grain is the platform's own vocabulary, so no statement has to say what a bare number
// counts.
func (r *resolver) analyzeShift(e domain.Expr, path string, inside bool) (expression, bool) {
	fn := strings.ToLower(strings.TrimSpace(e.Fn))
	if len(e.Args) != 3 {
		return r.error(path, fn+" takes a grain, a count and a time")
	}
	unit, ok := r.grainWord(e.Args[0], path+".args[0]", fn)
	if !ok {
		return expression{}, false
	}
	amount, ok := r.analyze(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	if amount.returns != datasource.TypeNumber {
		return r.error(path+".args[1]", "the count is a number")
	}
	value, ok := r.timeValue(e.Args[2], path+".args[2]", inside)
	if !ok {
		return expression{}, false
	}
	// The statement's own clock, moved by a fixed amount, is still a constant — and one constant is
	// worth more than an expression: an engine folds it at plan time, and a partition column compared
	// with it can be pruned. Left as arithmetic, a bare literal is `unknown` to PostgreSQL and
	// `'2026-11-09' - interval` is read as an interval.
	if value.fixed && r.momentOn != nil {
		if moved, ok := movedMoment(value.at, fn, unit, e.Args[1]); ok {
			if literal, ok := momentLiteral(moved, *r.momentOn); ok {
				out := value
				out.sql, out.countable, out.precedence, out.at = literal, false, 100, moved
				return out, true
			}
		}
	}
	sql, ok := r.dialect.Call(fn, []string{unit, operand(amount, 50, false), value.sql}, nil)
	if !ok {
		return r.error(path, "this database cannot move a time by the "+unit)
	}
	out := combine(amount, value)
	out.sql, out.returns, out.moment = sql, value.returns, value.moment
	return out, true
}

// analyzeDiff reads `date_diff('day', started_at, ended_at)`: how many of a fixed grain lie between
// two moments. Months and years are not fixed — a month is 28 to 31 days — so a difference in them is
// refused rather than answered with a number that looks like the others and is not.
func (r *resolver) analyzeDiff(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 3 {
		return r.error(path, "date_diff takes a grain and two times")
	}
	unit, ok := r.grainWord(e.Args[0], path+".args[0]", "date_diff")
	if !ok {
		return expression{}, false
	}
	switch unit {
	case domain.GrainMonth, domain.GrainQuarter, domain.GrainYear:
		return r.error(path, "a "+unit+" is not a fixed number of days: ask for the difference in "+
			"days and read the time at the "+unit+" instead")
	}
	from, ok := r.timeValue(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	to, ok := r.timeValue(e.Args[2], path+".args[2]", inside)
	if !ok {
		return expression{}, false
	}
	sql, ok := r.dialect.Call("date_diff", []string{unit, from.sql, to.sql}, nil)
	if !ok {
		return r.error(path, "this database cannot tell the "+unit+" between two times")
	}
	out := combine(from, to)
	out.sql, out.returns = sql, datasource.TypeNumber
	return out, true
}

// analyzeToDate reads `to_date(<time>)`: the day a moment falls on, without a clock.
func (r *resolver) analyzeToDate(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 1 {
		return r.error(path, "to_date takes one time")
	}
	value, ok := r.timeValue(e.Args[0], path+".args[0]", inside)
	if !ok {
		return expression{}, false
	}
	sql, ok := r.dialect.Call("to_date", []string{value.sql}, nil)
	if !ok {
		return r.error(path, "this database has no way to take the day of a time")
	}
	out := value
	out.sql, out.returns, out.countable, out.precedence = sql, datasource.TypeDate, false, 100
	return out, true
}

// analyzeGrain reads `date_trunc('day', <value>)` when the value is not a bare column — the clock,
// or a time the statement computed. A column carries its own grain (the parser puts it there); this
// is the same operation over something that has no declaration to consult, so the engine's word for
// the bucket is what is left to decide.
func (r *resolver) analyzeGrain(e domain.Expr, path string, inside bool) (expression, bool) {
	if len(e.Args) != 2 {
		return r.error(path, "date_trunc takes a grain and a value")
	}
	unit := e.Args[0]
	if unit.Kind != domain.ExprLiteral || unit.Type != datasource.TypeText || !domain.IsGrain(unit.Value) {
		return r.error(path, "the first argument of date_trunc is a grain written as text: one of "+strings.Join(domain.Grains(), ", "))
	}
	value, ok := r.analyze(e.Args[1], path+".args[1]", inside)
	if !ok {
		return expression{}, false
	}
	if value.field != nil {
		column := value.field.column
		if !column.Temporal || !grainFits(column, unit.Value) {
			return r.error(path, "this declared field is not a time that can be read at that grain")
		}
	} else {
		switch value.returns {
		case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant:
		case datasource.TypeText:
			// A text moment is sliced by the layout its declaration gives it, and a value that is not a
			// column has no declaration here.
			return r.error(path, "a text value has no layout to read at a grain: give the column the "+
				"grain instead, or hold the moment as a time")
		case datasource.TypeNumber:
			return r.error(path, "a number carries no unit here, so it cannot be read at a grain")
		default:
			return r.error(path, fmt.Sprintf("%q is not a time", value.returns))
		}
	}
	at := value.moment
	if at.DataType == "" {
		at.DataType = value.returns
	}
	sql, ok := r.dialect.Round(value.sql, at, unit.Value)
	if !ok {
		return r.error(path, "this database cannot read that value by the "+unit.Value)
	}
	out := value
	out.sql, out.countable, out.precedence, out.field = sql, false, 100, nil
	if out.returns != datasource.TypeText {
		// A bucket is a reading of the clock it was cut in — the target zone when one was named, the
		// value's own otherwise — and it is a timestamp: a day gains the hours it did not have, and
		// an epoch gains a date.
		held := at.Zone
		if at.Target != "" {
			held = at.Target
		}
		out.returns, out.moment = datasource.TypeDateTime, dialect.Moment{DataType: datasource.TypeDateTime, Zone: held}
	}
	return out, true
}

func groupCompatible(value expression, groups map[string]bool) bool {
	if groups[value.sql] {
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

func (r *resolver) source(source domain.Source, alias string, joined bool) (dialect.Base, *dialect.Asked, map[string]name, map[string]string) {
	bad := func(message string) (dialect.Base, *dialect.Asked, map[string]name, map[string]string) {
		return dialect.Base{}, nil, nil, map[string]string{"": message}
	}
	if source.Unnest != nil || source.Element != "" {
		return bad("an array expansion is only valid on the right of a cross join")
	}
	if (source.Dataset == "") == (source.Query == nil) {
		return bad("a source is a dataset or a question, not both or neither")
	}
	names := map[string]name{}
	qualify := func(field string) string {
		sql := r.dialect.Quote(field)
		if alias != "" {
			sql = r.dialect.Quote(alias) + "." + sql
		}
		return sql
	}
	if source.Query != nil {
		inner, fields := compileQuestion(source.Query, r.dialect, r.depth+1, r.scope)
		if len(fields) != 0 {
			return dialect.Base{}, nil, nil, prefixedFields("query", fields)
		}
		// A question the statement named is read by its name: written once, into the `with` clause,
		// and materialized or inlined by the engine as it sees fit. Writing the body here instead
		// would take that decision away, which is the reason a step is named at all.
		if source.CTE != "" {
			written, err := dialect.Render(inner.asked, r.dialect)
			if err != nil {
				return bad(err.Error())
			}
			cte := r.scope.keepWith(source.CTE, written, inner.asked)
			qualifier := alias
			if qualifier == "" {
				qualifier = cte
			}
			qualified := func(field string) string {
				return r.dialect.Quote(qualifier) + "." + r.dialect.Quote(field)
			}
			for key, value := range inner.outputs {
				value.sql, value.aggregate, value.row, value.children, value.precedence = qualified(key), false, true, nil, 100
				names[key] = name{value: value}
			}
			return dialect.Base{Table: cte}, nil, names, nil
		}
		sql, err := dialect.Render(inner.asked, r.dialect)
		if err != nil {
			return bad(err.Error())
		}
		for key, value := range inner.outputs {
			// Derived outputs are ordinary row values with full lineage, not local SQL aggregates.
			value.sql, value.aggregate, value.row, value.children, value.precedence = qualify(key), false, true, nil, 100
			names[key] = name{value: value}
		}
		return dialect.Base{SQL: sql}, &inner.asked, names, nil
	}
	item := r.scope.bound[source.Dataset]
	if item == nil {
		return bad("The SQL names a dataset outside its authorized binding.")
	}
	for _, declared := range item.Columns {
		column := declared
		if _, exists := names[column.Name]; exists {
			return bad("a dataset declares duplicate field names")
		}
		sql := qualify(column.Name)
		if column.Expression != "" {
			sql = column.Expression
		}
		origin := &fieldOrigin{dataset: datasetIdentity(item), path: column.Name, column: column}
		value := expression{sql: sql, returns: column.DataType, refs: fieldReferences(origin), row: true, precedence: 100, countable: true, moment: momentOf(column), field: origin}
		if column.Expression != "" {
			// Parenthesize declared SQL as a whole inside arithmetic or comparisons.
			value.precedence = 0
		}
		names[column.Name] = name{value: value, column: &column}
	}
	if len(item.Measures) == 0 {
		return baseOf(item), nil, names, nil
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
		names[measure.Name] = resolveMeasure(r.dialect, item, measureColumns, alias, joined, measure)
	}
	return baseOf(item), nil, names, nil
}

func (r *resolver) unnest(source domain.Source, alias, path string) (dialect.Join, bool) {
	refuse := func(message string) (dialect.Join, bool) {
		r.fields[path] = message
		return dialect.Join{}, false
	}
	if source.Dataset != "" || source.Query != nil || source.CTE != "" || source.As != "" || !dialect.PlainName(source.Element) {
		return refuse("an array expansion takes an array field and one element column name")
	}
	array, ok := r.analyze(*source.Unnest, path, false)
	if !ok {
		return dialect.Join{}, false
	}
	if array.field == nil || array.returns != datasource.TypeArray || array.aggregate {
		return refuse("UNNEST requires a declared array field")
	}
	if r.dialect.Unnest == nil {
		return refuse("this database does not support dataset array expansion")
	}
	parent := array.field
	// Legacy arrays can contribute rows for counting, but their undeclared elements stay opaque.
	element := domain.DatasetColumn{DataType: datasource.TypeOther}
	if parent.column.Element != nil {
		element = *parent.column.Element
	}
	origin := &fieldOrigin{dataset: parent.dataset, path: parent.path + "[]",
		column: element, deps: parent.deps, expanded: true}
	value := expression{sql: r.dialect.Quote(alias) + "." + r.dialect.Quote(source.Element),
		returns: origin.column.DataType, refs: fieldReferences(origin), row: true, precedence: 100,
		countable: true, moment: momentOf(origin.column), field: origin}
	r.sources[alias] = map[string]name{source.Element: {value: value}}
	return dialect.Join{Kind: domain.JoinCross, Unnest: r.dialect.Unnest(array.sql, alias, source.Element)}, true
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
		(e.Kind == domain.ExprField && !dialect.PlainName(e.Field)) || (e.Kind == domain.ExprIndex && e.Field != "") {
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
	var sql string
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
		if r.dialect.Field == nil {
			return r.error(path, "this database cannot access struct fields")
		}
		sql, ok = r.dialect.Field(base.sql, e.Field)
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
		if r.dialect.Index == nil {
			return r.error(path, "this database cannot index arrays or maps")
		}
		sql, ok = r.dialect.Index(base.sql, selector.sql, kind)
	}
	if !ok {
		return r.error(path, "this database cannot write this field access")
	}
	return expression{sql: sql, returns: origin.column.DataType, refs: fieldReferences(origin),
		aggregate: base.aggregate, row: base.row, children: []expression{base}, precedence: 100,
		countable: true, moment: momentOf(origin.column), field: origin}, true
}

func (r *resolver) analyze(e domain.Expr, path string, insideAggregate bool) (expression, bool) {
	// Reject expression subqueries on every compiler path, independently of parser checks.
	if e.Query != nil || e.Kind == domain.ExprExists {
		return r.error(path, "exists and in subqueries are not supported; use FROM or JOIN")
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
			return r.error(path, fmt.Sprintf("no column or measure named %q", e.Name))
		}
		if found.measureError != "" {
			return r.error(path, found.measureError)
		}
		if found.boundMeasure {
			r.scope.boundMeasureUsed = true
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
			sql, ok := r.dialect.Round(operand(value, 50, false), at, e.Grain)
			if !ok {
				return r.error(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain))
			}
			value.sql, value.countable, value.precedence = sql, false, 100
			return value, true
		}
		column := *found.column
		if !column.Temporal {
			return r.error(path, fmt.Sprintf("%q is not a time, so it has no grain", e.Name))
		}
		if !domain.IsGrain(e.Grain) || !grainFits(column, e.Grain) {
			return r.error(path, fmt.Sprintf("%q is a %s: it is read by %s, not by the %s", e.Name, column.DataType, strings.Join(grainsFor(column), ", "), e.Grain))
		}
		roundSQL := value.sql
		if column.DataType == datasource.TypeNumber {
			roundSQL = operand(value, 50, false)
		}
		at := momentOf(column)
		at.Target = e.Zone
		sql, ok := r.dialect.Round(roundSQL, at, e.Grain)
		if !ok {
			return r.error(path, fmt.Sprintf("this database cannot read %q by the %s", e.Name, e.Grain))
		}
		value.sql, value.countable, value.precedence = sql, false, 100
		// The same rule the other grain path states: what a bucket is, is a reading of the clock it
		// was cut in. A text column is the one that does not change — a slice is still the text.
		switch column.DataType {
		case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant, datasource.TypeNumber:
			held := at.Zone
			if at.Target != "" {
				held = at.Target
			}
			value.returns = datasource.TypeDateTime
			value.moment = dialect.Moment{DataType: datasource.TypeDateTime, Zone: held}
		}
		return value, true
	case domain.ExprLiteral:
		if !datasource.KnownType(e.Type) {
			return r.error(path, fmt.Sprintf("%q is not a kind of value", e.Type))
		}
		sql, ok := r.dialect.Literal(e.Type, e.Value)
		if !ok {
			return r.error(path, fmt.Sprintf("%q is not a %s", e.Value, e.Type))
		}
		return expression{sql: sql, returns: e.Type, precedence: 100}, true
	case domain.ExprCall:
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
			out.sql = "NOT (" + value.sql + ")"
		} else {
			sql, ok := r.dialect.Compare(operand(value, 30, true), e.Op, "")
			if !ok {
				return r.error(path, "this database cannot write "+e.Op)
			}
			out.sql = sql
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
		out := expression{sql: "CASE", precedence: 100}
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
			if out.returns == "" {
				out.returns = then.returns
			} else if out.returns != then.returns {
				return r.error(path, "case branches must have matching types")
			}
			conditionRefs := append([]reference(nil), cond.refs...)
			for i := range conditionRefs {
				conditionRefs[i].condition = true
			}
			cond.refs = conditionRefs
			parts = append(parts, cond, then)
			out.sql += " WHEN " + cond.sql + " THEN " + then.sql
		}
		if e.Else != nil {
			value, ok := r.analyze(*e.Else, path+".else", insideAggregate)
			if !ok {
				return expression{}, false
			}
			if value.returns != out.returns {
				return r.error(path, "case branches must have matching types")
			}
			parts = append(parts, value)
			out.sql += " ELSE " + value.sql
		}
		combined := combine(parts...)
		out.refs, out.aggregate, out.children = combined.refs, combined.aggregate, combined.children
		out.sql += " END"
		return out, true
	case domain.ExprList:
		return r.error(path, "a list is only valid on the right of in")
	default:
		return r.error(path, fmt.Sprintf("%q is not a kind of expression this build knows", e.Kind))
	}
}

func operand(value expression, precedence int, right bool) string {
	if value.precedence < precedence || (right && value.precedence == precedence) {
		return "(" + value.sql + ")"
	}
	return value.sql
}

// comparison is the set of operators that ask about a value rather than compute one. Only those put
// a column and a moment side by side, and only there does `now` have a clock to be written in.
func comparison(op string) bool {
	switch op {
	case domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte,
		domain.OpIn, domain.OpNotIn, domain.OpLike, domain.OpNotLike:
		return true
	}
	return false
}

// movedMoment moves a moment by a fixed amount — the whole arithmetic a window does. It is Go's
// calendar rather than the engine's so that the answer is the same everywhere: a month is a month,
// not thirty days.
func movedMoment(when time.Time, fn, unit string, count domain.Expr) (time.Time, bool) {
	if count.Kind != domain.ExprLiteral || count.Type != datasource.TypeNumber {
		return time.Time{}, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(count.Value))
	if err != nil || n < 0 || n > 100000 {
		return time.Time{}, false
	}
	if fn == "date_sub" {
		n = -n
	}
	switch unit {
	case "second":
		return when.Add(time.Duration(n) * time.Second), true
	case "minute":
		return when.Add(time.Duration(n) * time.Minute), true
	case "hour":
		return when.Add(time.Duration(n) * time.Hour), true
	case "day":
		return when.AddDate(0, 0, n), true
	case "week":
		return when.AddDate(0, 0, 7*n), true
	case "month":
		return when.AddDate(0, n, 0), true
	case "quarter":
		return when.AddDate(0, 3*n, 0), true
	case "year":
		return when.AddDate(0, 12*n, 0), true
	}
	return time.Time{}, false
}

// momentLiteral writes the moment a statement runs at as a constant of the column's own kind, in the
// column's own clock.
//
// A bare `now()` is exact, but no optimizer can fold it into a constant, and a partition column
// compared against it cannot be pruned. A literal can — but only when the column says which clock
// its values are: without one there is no wall clock to write, and a literal guessed in the wrong
// zone is a boundary that is hours off. So a column that has not declared a zone keeps `now()`.
func momentLiteral(when time.Time, at dialect.Moment) (string, bool) {
	if at.Zone == "" {
		return "", false
	}
	loc, err := time.LoadLocation(at.Zone)
	if err != nil {
		return "", false
	}
	switch at.DataType {
	case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeText, datasource.TypeNumber:
		return dialect.Instant(when, at, loc)
	}
	// An instant carries its own zone in the value, so `now()` is already unambiguous there, and an
	// offset literal is read differently by the engines that have one.
	return "", false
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
	if e.Op == domain.OpIn || e.Op == domain.OpNotIn {
		list := e.Args[1]
		if list.Kind != domain.ExprList || list.Query != nil || len(list.Args) == 0 {
			return r.error(path+".args[1]", "in requires a nonempty value list; subqueries are not supported")
		}
		sqls := []string{}
		values := []expression{}
		for i, entry := range list.Args {
			value, ok := r.analyze(entry, fmt.Sprintf("%s.args[1].args[%d]", path, i), inside)
			if !ok {
				return expression{}, false
			}
			if value.returns != left.returns {
				return r.error(path, "in values must match the left operand type")
			}
			values, sqls = append(values, value), append(sqls, value.sql)
		}
		right = combine(values...)
		right.sql = strings.Join(sqls, ", ")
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
	}
	out := combine(left, right)
	out.returns, out.precedence = datasource.TypeBoolean, 30
	var symbol string
	switch e.Op {
	case domain.OpAdd, domain.OpSub, domain.OpMul, domain.OpDiv, domain.OpMod:
		if left.returns != datasource.TypeNumber || right.returns != datasource.TypeNumber {
			return r.error(path, "arithmetic requires two numbers")
		}
		out.returns, out.precedence = datasource.TypeNumber, 40
		switch e.Op {
		case domain.OpAdd:
			symbol = "+"
		case domain.OpSub:
			symbol = "-"
		case domain.OpMul:
			symbol = "*"
			out.precedence = 50
		case domain.OpDiv:
			symbol = "/"
			out.precedence = 50
		case domain.OpMod:
			symbol = "%"
			out.precedence = 50
		}
	case domain.OpAnd, domain.OpOr:
		if left.returns != datasource.TypeBoolean || right.returns != datasource.TypeBoolean {
			return r.error(path, "and/or require two booleans")
		}
		symbol = "AND"
		if e.Op == domain.OpOr {
			symbol = "OR"
		}
		out.sql = "(" + left.sql + " " + symbol + " " + right.sql + ")"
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
	if symbol != "" {
		out.sql = operand(left, out.precedence, false) + " " + symbol + " " + operand(right, out.precedence, true)
	} else {
		if isOpaque(left.returns) || isOpaque(right.returns) {
			return r.error(path, "opaque states require an explicit set operation")
		}
		sql, ok := r.dialect.Compare(operand(left, 30, true), e.Op, operand(right, 30, true))
		if !ok {
			return r.error(path, "this database cannot write "+e.Op)
		}
		out.sql = sql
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
	if fn == "element_at" && len(e.Args) == 2 {
		base, ok := r.analyze(e.Args[0], path+".args[0]", inside)
		if !ok {
			return expression{}, false
		}
		if base.field != nil && (base.returns == datasource.TypeArray || base.returns == datasource.TypeMap) {
			return r.analyzeAccess(domain.Expr{Kind: domain.ExprIndex, Args: e.Args}, path, inside)
		}
	}
	switch fn {
	case "date_trunc":
		return r.analyzeGrain(e, path, inside)
	case "date_add", "date_sub":
		return r.analyzeShift(e, path, inside)
	case "date_diff":
		return r.analyzeDiff(e, path, inside)
	case "to_date":
		return r.analyzeToDate(e, path, inside)
	case "at_time_zone":
		return r.analyzeAtZone(e, path, inside)
	}
	arity, sqlAggregate, discharge := -1, false, false
	switch fn {
	case "sum", "avg", "min", "max":
		arity, sqlAggregate, discharge = 1, true, true
	case "percentile":
		arity, sqlAggregate, discharge = 2, true, true
	case "now":
		arity = 0
	case "count":
		sqlAggregate = true
	case "count_distinct":
		arity, sqlAggregate = 1, true
	case "bitmap_union", "hll_union":
		arity, sqlAggregate = 1, true
	case "upper", "lower", "trim", "length", "abs", "bitmap_count", "hll_cardinality", "map_size", "map_keys":
		arity = 1
	case "floor", "ceil":
		arity = 1
	case "round", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor", "bitmap_contains",
		"bitmap_intersects", "bitmap_intersect_count", "array_contains", "element_at", "nullif":
		arity = 2
	case "substr":
		arity = 3
	case "trunc":
		// One argument truncates to a whole number, two truncate to that many decimals; the engines
		// that cannot spell the one-argument form are given `truncate(x, 0)` instead.
		arity = -1
	case "concat", "coalesce":
	default:
		return r.error(path, fmt.Sprintf("%q is not a function this build knows", e.Fn))
	}
	if sqlAggregate && inside {
		return r.error(path, fmt.Sprintf("%q folds rows, and it may not sit inside another aggregate", fn))
	}
	if arity >= 0 && len(e.Args) != arity {
		return r.error(path, fmt.Sprintf("%q takes %d arguments, not %d", fn, arity, len(e.Args)))
	}
	if fn == "count" && len(e.Args) > 1 {
		return r.error(path, "count takes zero or one argument")
	}
	if fn == "concat" && len(e.Args) == 0 {
		return r.error(path, "concat needs at least one argument")
	}
	if fn == "coalesce" && len(e.Args) < 2 {
		return r.error(path, "coalesce needs at least two arguments")
	}
	values := []expression{}
	args, types := []string{}, []string{}
	for i, arg := range e.Args {
		value, ok := r.analyze(arg, fmt.Sprintf("%s.args[%d]", path, i), inside || sqlAggregate)
		if !ok {
			return expression{}, false
		}
		values, args, types = append(values, value), append(args, value.sql), append(types, value.returns)
	}
	out := combine(values...)
	out.returns = datasource.TypeNumber
	// Release authorization only at this statistical node, never for sibling sources.
	if discharge {
		if message := r.expressionAccess(out.refs, "aggregate"); message != "" {
			return r.error(path, message)
		}
	}
	require := func(i int, kind string) bool { return i < len(types) && types[i] == kind }
	all := func(kind string) bool {
		for _, actual := range types {
			if actual != kind {
				return false
			}
		}
		return true
	}
	valid := true
	switch fn {
	case "sum", "avg", "percentile", "abs", "round", "floor", "ceil":
		valid = all(datasource.TypeNumber)
	case "trunc":
		valid = (len(types) == 1 || len(types) == 2) && all(datasource.TypeNumber)
	case "min", "max":
		out.returns = types[0]
		valid = !isOpaque(types[0]) && types[0] != datasource.TypeArray && types[0] != datasource.TypeJSON && types[0] != datasource.TypeStruct
	case "upper", "lower", "trim", "length", "concat":
		valid = all(datasource.TypeText)
		if fn != "length" {
			out.returns = datasource.TypeText
		}
	case "substr":
		valid = require(0, datasource.TypeText) && require(1, datasource.TypeNumber) && require(2, datasource.TypeNumber)
		out.returns = datasource.TypeText
	case "coalesce":
		out.returns = types[0]
		valid = all(types[0])
	case "nullif":
		// NULL when the two are equal, otherwise the first: the type of the value that comes back,
		// and the two have to be the same kind of thing for "equal" to mean anything. This is how a
		// ratio survives a zero denominator, which is the whole reason it exists.
		out.returns = types[0]
		valid = types[0] == types[1]
	case "bitmap_union", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor":
		valid = all(datasource.TypeBitmap)
		out.returns = datasource.TypeBitmap
	case "hll_union":
		valid = require(0, datasource.TypeHLL)
		out.returns = datasource.TypeHLL
	case "bitmap_count":
		valid = require(0, datasource.TypeBitmap)
	case "hll_cardinality":
		valid = require(0, datasource.TypeHLL)
	case "bitmap_contains":
		valid = require(0, datasource.TypeBitmap) && require(1, datasource.TypeNumber)
		out.returns = datasource.TypeBoolean
	case "bitmap_intersects":
		// Two sets, asked whether they share anybody. A join condition needs a truth value, and the
		// intersection itself is a set — which is why this is not the same function as `bitmap_and`.
		valid = all(datasource.TypeBitmap)
		out.returns = datasource.TypeBoolean
	case "bitmap_intersect_count":
		valid = all(datasource.TypeBitmap)
		out.returns = datasource.TypeNumber
	case "array_contains":
		valid = require(0, datasource.TypeArray) && len(types) == 2 && !isOpaque(types[1]) && types[1] != datasource.TypeArray && types[1] != datasource.TypeJSON && types[1] != datasource.TypeStruct
		if values[0].field != nil && values[0].field.column.Element != nil {
			valid = valid && values[0].field.column.Element.DataType == types[1]
		}
		out.returns = datasource.TypeBoolean
	case "element_at":
		// A lookup releases one value. The key literal must be written in the key's own kind, which
		// is why normalisation kept it; the result carries the value's kind, so every rule below
		// sees a number or a text rather than a map.
		if len(types) != 2 {
			valid = false
			break
		}
		if shape, ok := datasource.MapShapeOf(types[0]); ok && types[1] == shape.Key {
			out.returns = shape.Value
		} else {
			valid = false
		}
	case "map_size":
		_, ok := datasource.MapShapeOf(types[0])
		valid = len(types) == 1 && (ok || types[0] == datasource.TypeMap)
	case "map_keys":
		// The key names are a permission of their own, checked below against the column itself:
		// a reader who may look up one value has not been allowed to learn what the keys are.
		_, ok := datasource.MapShapeOf(types[0])
		valid = len(types) == 1 && (ok || types[0] == datasource.TypeMap)
		if valid {
			out.returns = datasource.TypeArray
		}
	case "now":
		out.returns = datasource.TypeDateTime
	case "count", "count_distinct":
		// Direct fields may count presence; computed inputs require filter access to every source.
		if len(values) != 0 && !values[0].countable {
			if message := r.expressionAccess(out.refs, "filter"); message != "" {
				return r.error(path, message)
			}
		}
	}
	if !valid {
		return r.error(path, fmt.Sprintf("%s has incompatible argument types: %s", fn, strings.Join(types, ", ")))
	}
	if fn == "map_keys" {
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
	if fn == "percentile" && (values[1].aggregate || !groupCompatible(values[1], nil) || len(values[1].refs) != 0) {
		return r.error(path, "percentile probability must be a constant")
	}
	if fn == "array_contains" {
		// PostgreSQL uses value = ANY(array); parenthesize a conditional value as a whole.
		args[1] = operand(values[1], 30, true)
	}
	if fn == "now" && r.momentOn != nil {
		now := time.Now()
		if literal, ok := momentLiteral(now, *r.momentOn); ok {
			out.sql, out.returns = literal, r.momentOn.DataType
			out.at, out.fixed = now, true
			return out, true
		}
	}
	sql, ok := r.dialect.Call(fn, args, types)
	if !ok {
		return r.error(path, fmt.Sprintf("this database cannot write %s", fn))
	}
	out.sql = sql
	// Counting is not aggregating: a number that says how many, never which, discloses no value and
	// so asks the column for nothing. That covers every size in the language — rows, a set's members,
	// an estimate of them, the width of a lookup — because all four are the same statistic: an
	// estimate is still a count, and how many keys a map has is not one of its values.
	if discharge || fn == "count" || fn == "count_distinct" || fn == "bitmap_count" ||
		fn == "bitmap_intersect_count" || fn == "hll_cardinality" || fn == "map_size" {
		out.refs = nil
	}
	if sqlAggregate {
		out.aggregate, out.row, out.children = true, false, nil
	}
	return out, true
}
