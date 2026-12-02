package dashboards

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

// A panel is a question over one declared dataset: what to select, how to group it, how to order it.
// Writing that as a statement is this side's job — the panel model is ours — and it is written the
// way a person would write it: the dataset by name, its columns by name, the values as constants.
// The dataset side then resolves those names against the declaration and runs it.
//
// Nothing here decides what may be asked. That answer belongs to the declaration, and it is given
// when the statement is checked.
func (s *Service) panelStatement(ctx context.Context, actor *domain.User, groupID string,
	panel domain.DashboardPanel, conditions []panelCondition,
) (string, error) {
	if strings.TrimSpace(panel.Dataset) == "" && len(panel.Question) == 0 {
		return "", fmt.Errorf("this panel asks nothing")
	}
	decl, err := s.declarations.Describe(ctx, actor, panel.Dataset, groupID)
	if err != nil {
		return "", err
	}
	written := dialect.Local()
	if decl.Kind != domain.DatasetTable {
		var ok bool
		written, ok = dialect.For(datasource.Engine(decl.SourceEngine))
		if !ok {
			return "", fmt.Errorf("this build cannot write statements for %s", decl.SourceEngine)
		}
	}
	var question domain.Question
	if len(panel.Question) > 0 {
		if err := json.Unmarshal(panel.Question, &question); err != nil {
			return "", fmt.Errorf("this panel's question could not be read")
		}
	}
	if len(question.Select) == 0 {
		return "", fmt.Errorf("this panel selects nothing")
	}
	// One zone for the whole panel: a bucket and a filter boundary in the same answer have to
	// mean the same midnight.
	for i := range question.Select {
		if question.Select[i].Expr.Grain != "" && question.Select[i].Expr.Zone == "" {
			question.Select[i].Expr.Zone = panel.TimeZone
		}
	}

	selects := make([]string, 0, len(question.Select))
	computed := map[string]bool{}
	for _, one := range question.Select {
		expression, err := exprSQL(one.Expr, decl, written)
		if err != nil {
			return "", err
		}
		selects = append(selects, expression+" AS "+written.Quote(one.Key))
		computed[one.Key] = one.Expr.Kind == domain.ExprCall
	}

	statement := "SELECT " + strings.Join(selects, ", ") + " FROM " + written.Quote(decl.Slug)

	where, having := whereAndHaving(panel, conditions, decl, computed)
	if len(where) > 0 {
		statement += " WHERE " + strings.Join(where, " AND ")
	}
	if len(question.Group) > 0 {
		group := make([]string, 0, len(question.Group))
		for _, at := range question.Group {
			group = append(group, fmt.Sprint(at))
		}
		statement += " GROUP BY " + strings.Join(group, ", ")
	}
	if len(having) > 0 {
		statement += " HAVING " + strings.Join(having, " AND ")
	}
	if len(question.Order) > 0 {
		order := make([]string, 0, len(question.Order))
		for _, one := range question.Order {
			expression, err := exprSQL(one.Expr, decl, written)
			if err != nil {
				return "", err
			}
			if one.Desc {
				expression += " DESC"
			}
			order = append(order, expression)
		}
		statement += " ORDER BY " + strings.Join(order, ", ")
	}
	if question.Limit > 0 {
		statement += fmt.Sprintf(" LIMIT %d", question.Limit)
	}
	return statement, nil
}

// conditions writes the board's values and the panel's own conditions into the statement. A
// condition on a column the panel grouped by belongs in WHERE; one on a number the panel computed
// belongs in HAVING — the difference is what the name refers to, not where the condition came from.
func whereAndHaving(panel domain.DashboardPanel, given []panelCondition,
	decl *domain.Dataset, computed map[string]bool,
) ([]string, []string) {
	var where, having []string
	seen := map[string]bool{}
	// The panel's own conditions come first: a board's filter narrows a panel, it does not overrule it.
	all := make([]panelCondition, 0, len(panel.Filters)+len(given))
	for _, one := range panel.Filters {
		all = append(all, panelCondition{Field: one.Field, Op: one.Op, Values: one.Values})
	}
	all = append(all, given...)
	for _, one := range all {
		field := strings.TrimSpace(one.Field)
		identity, _ := json.Marshal(one)
		if field == "" || len(one.Values) == 0 || seen[string(identity)] {
			continue
		}
		seen[string(identity)] = true
		op := one.Op
		// A span that moves is its own lower bound: "the last seven days" is `created_at >= now-7d`,
		// and the dialect writes the right-hand side as an interval from now.
		if op == "last" {
			op = domain.OpGte
		}
		clause, ok := comparison(field, op, one.Values, decl, panel.TimeZone)
		if !ok {
			continue
		}
		if computed[field] {
			having = append(having, clause)
			continue
		}
		where = append(where, clause)
	}
	return where, having
}

// comparison writes one condition: the column by name, the values as constants of its type.
func comparison(field, op string, values []string, decl *domain.Dataset, panelZone string) (string, bool) {
	written, ok := dialect.For(datasource.Engine(decl.SourceEngine))
	if !ok {
		return "", false
	}
	column, ok := columnOf(decl, field)
	if !ok || len(values) == 0 {
		return "", false
	}
	literal := func(value string) (string, bool) {
		// A boundary that moves stays a step back from now: `created_at >= date_sub('day', 7, now())`.
		// Working out the instant and writing that instead is the same question with a different
		// text every minute — and an answer is cached against the statement it was asked with, so
		// the panel would never hit its own cache.
		if unit, count, ok := movedBy(value); ok {
			return "date_sub('" + unit + "', " + strconv.Itoa(count) + ", now())", true
		}
		return written.Literal(column.DataType, inPanelZone(value, column, panelZone))
	}
	left := written.Quote(column.Name)
	switch op {
	case "range":
		// One word for the pair, because that is what was asked for: `between` reads as the span it
		// is, and every engine this build writes spells it the same way.
		low, ok := literal(values[0])
		if !ok || len(values) < 2 {
			return "", false
		}
		high, ok := literal(values[1])
		if !ok {
			return "", false
		}
		return left + " BETWEEN " + low + " AND " + high, true
	case "", domain.OpEq, domain.OpIn:
		if len(values) > 1 {
			constants := make([]string, 0, len(values))
			for _, one := range values {
				constant, ok := literal(one)
				if !ok {
					return "", false
				}
				constants = append(constants, constant)
			}
			return left + " IN (" + strings.Join(constants, ", ") + ")", true
		}
		constant, ok := literal(values[0])
		if !ok {
			return "", false
		}
		return written.Compare(left, domain.OpEq, constant)
	case domain.OpNotIn:
		constants := make([]string, 0, len(values))
		for _, one := range values {
			constant, ok := literal(one)
			if !ok {
				return "", false
			}
			constants = append(constants, constant)
		}
		return left + " NOT IN (" + strings.Join(constants, ", ") + ")", true
	// `contains` is the pattern the reader did not have to write: `%value%`. `like` is the pattern they
	// did write, wildcards and all, and quoting it again would mean nobody could say `a%`.
	case "contains":
		constant, ok := literal("%" + values[0] + "%")
		if !ok {
			return "", false
		}
		return written.Compare(left, domain.OpLike, constant)
	case "not_contains":
		constant, ok := literal("%" + values[0] + "%")
		if !ok {
			return "", false
		}
		return written.Compare(left, domain.OpNotLike, constant)
	case domain.OpLike, domain.OpNotLike:
		constant, ok := literal(values[0])
		if !ok {
			return "", false
		}
		return written.Compare(left, op, constant)
	}
	constant, ok := literal(values[0])
	if !ok {
		return "", false
	}
	return written.Compare(left, op, constant)
}

// exprSQL writes one expression of a panel's question.
func exprSQL(e domain.Expr, decl *domain.Dataset, written dialect.Dialect) (string, error) {
	switch e.Kind {
	case domain.ExprColumn:
		column, ok := columnOf(decl, e.Name)
		if !ok {
			// Preserve the reference so the compiler can bind the administrator-approved Measure.
			if measure, ok := measureOf(decl, e.Name); ok {
				return written.Quote(measure.Name), nil
			}
			return "", fmt.Errorf("%q is not a column or a measure of %s", e.Name, decl.Slug)
		}
		quoted := written.Quote(column.Name)
		if e.Grain == "" {
			return quoted, nil
		}
		// A panel writes the platform's statement, not the engine's: AskPanel hands this text back
		// to the dataset side, which parses it and only then chooses the engine's words. Writing
		// `date_format` or `AT TIME ZONE` here would be a second grammar nobody can read back.
		if !domain.IsGrain(e.Grain) {
			return "", fmt.Errorf("%q cannot be read at %s here", e.Name, e.Grain)
		}
		moment := quoted
		if e.Zone != "" {
			if _, err := time.LoadLocation(e.Zone); err != nil {
				return "", fmt.Errorf("%q is not a zone", e.Zone)
			}
			moment = "at_time_zone('" + e.Zone + "', " + quoted + ")"
		}
		return "date_trunc('" + e.Grain + "', " + moment + ")", nil
	case domain.ExprCall:
		fn := strings.ToLower(strings.TrimSpace(e.Fn))
		if !dialect.PlainName(fn) {
			return "", fmt.Errorf("invalid platform function name")
		}
		args := make([]string, 0, len(e.Args))
		for _, one := range e.Args {
			inner, err := exprSQL(one, decl, written)
			if err != nil {
				return "", err
			}
			args = append(args, inner)
		}
		if e.Distinct {
			if fn != "count" || len(args) != 1 {
				return "", fmt.Errorf("COUNT(DISTINCT ...) requires one argument")
			}
			return "COUNT(DISTINCT " + args[0] + ")", nil
		}
		if fn == "count" && len(args) == 0 {
			return "COUNT(*)", nil
		}
		return strings.ToUpper(fn) + "(" + strings.Join(args, ", ") + ")", nil
	case domain.ExprLiteral:
		constant, ok := written.Literal(e.Type, e.Value)
		if !ok {
			return "", fmt.Errorf("%q cannot be written as a constant", e.Value)
		}
		return constant, nil
	}
	return "", fmt.Errorf("a panel cannot use this kind of expression yet")
}

// measureOf finds a measure the dataset declares, by the name a panel would use for it.
func measureOf(decl *domain.Dataset, name string) (domain.DatasetMeasure, bool) {
	for _, one := range decl.Measures {
		if one.Name == name {
			return one, true
		}
	}
	return domain.DatasetMeasure{}, false
}

func columnOf(decl *domain.Dataset, name string) (domain.DatasetColumn, bool) {
	for _, one := range decl.Columns {
		if one.Name == name {
			return one, true
		}
	}
	return domain.DatasetColumn{}, false
}

// inPanelZone moves a filter's constant into the clock the column was written in. The column itself
// is never cast in a predicate — a cast there is an index nobody can use — so the constant is the
// side that moves. Only a reading has a clock to be moved into: an instant carries its own zone in
// the value, a day has no hours to shift, and a column nobody declared anything for keeps the
// statement it always had.
func inPanelZone(value string, column domain.DatasetColumn, panelZone string) string {
	if column.DataType != datasource.TypeDateTime {
		return value
	}
	zone := column.TimeZone()
	if zone == "" || panelZone == "" || panelZone == zone {
		return value
	}
	from, err := time.LoadLocation(panelZone)
	if err != nil {
		return value
	}
	to, err := time.LoadLocation(zone)
	if err != nil {
		return value
	}
	var moment time.Time
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, from); err == nil {
			moment = parsed
			break
		}
	}
	if moment.IsZero() {
		return value
	}
	return moment.In(to).Format("2006-01-02 15:04:05")
}

// movedBy reads `now-7d` — the spans a condition offers — as a step back from now: a unit the
// compiler knows, and how many of it. Anything else is a date somebody typed and not a step at all.
func movedBy(value string) (string, int, bool) {
	spec, found := strings.CutPrefix(strings.TrimSpace(value), "now-")
	if !found || len(spec) < 2 {
		return "", 0, false
	}
	units := map[byte]string{'h': "hour", 'd': "day", 'w': "week", 'm': "month"}
	unit, ok := units[spec[len(spec)-1]]
	if !ok {
		return "", 0, false
	}
	count, err := strconv.Atoi(spec[:len(spec)-1])
	if err != nil || count <= 0 || count > 10000 {
		return "", 0, false
	}
	return unit, count, true
}
