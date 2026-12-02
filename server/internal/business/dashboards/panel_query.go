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
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
)

type structuredPanelQuery struct {
	Dataset  string
	DomainID string
	Question json.RawMessage
	TimeZone string
	Filters  []domain.DashboardPanelFilter
}

// A caller may still send the whole saved panel. Only its structured query fields reach execution.
func structuredPanelOf(panel domain.DashboardPanel) (structuredPanelQuery, error) {
	if strings.TrimSpace(panel.SQL) != "" {
		return structuredPanelQuery{}, httpx.ValidationError(map[string]string{"panel.sql": "Use the SQL endpoint for this panel."})
	}
	if strings.TrimSpace(panel.Dataset) == "" {
		return structuredPanelQuery{}, httpx.ValidationError(map[string]string{"panel.dataset": "Select a dataset for this panel."})
	}
	return structuredPanelQuery{
		Dataset: strings.TrimSpace(panel.Dataset), DomainID: strings.TrimSpace(panel.DomainID),
		Question: panel.Question, TimeZone: panel.TimeZone, Filters: panel.Filters,
	}, nil
}

func (s *Service) queryStructuredPanel(ctx context.Context, actor *domain.User, groupID string,
	panel structuredPanelQuery, conditions []panelCondition) (*domain.QueryResult, error) {
	return s.declarations.QueryStructuredDataset(ctx, actor, groupID, panel.DomainID, panel.Dataset,
		func(decl *domain.Dataset) (domain.Question, error) {
			question, err := panelQuestion(panel, conditions, decl)
			if err != nil {
				return domain.Question{}, httpx.ValidationError(map[string]string{"panel": err.Error()})
			}
			return question, nil
		})
}

// panelQuestion adds dashboard inputs to the structured query. It leaves function and field
// semantics to Dataset compilation.
func panelQuestion(panel structuredPanelQuery, conditions []panelCondition, decl *domain.Dataset) (domain.Question, error) {
	var question domain.Question
	if err := json.Unmarshal(panel.Question, &question); err != nil {
		return question, fmt.Errorf("this panel's question could not be read")
	}
	if len(question.Select) == 0 {
		return question, fmt.Errorf("this panel selects nothing")
	}
	zone := strings.TrimSpace(panel.TimeZone)
	if zone != "" {
		if _, err := time.LoadLocation(zone); err != nil {
			return question, fmt.Errorf("%q is not a time zone", zone)
		}
	}
	for i := range question.Select {
		applyPanelZone(&question.Select[i].Expr, zone)
	}
	for i := range question.GroupKeys {
		applyPanelZone(&question.GroupKeys[i], zone)
	}
	for i := range question.GroupSets {
		for j := range question.GroupSets[i] {
			applyPanelZone(&question.GroupSets[i][j], zone)
		}
	}
	for i := range question.Order {
		applyPanelZone(&question.Order[i].Expr, zone)
	}
	computed := make(map[string]bool, len(question.Select))
	for _, item := range question.Select {
		computed[item.Key] = item.Expr.Kind == domain.ExprCall
	}
	where, having := panelPredicates(panel, conditions, decl, computed)
	question.Where = append(question.Where, where...)
	question.Having = append(question.Having, having...)
	return question, nil
}

func applyPanelZone(expr *domain.Expr, zone string) {
	if expr.Grain != "" && expr.Zone == "" {
		expr.Zone = zone
	}
}

// Each distinct condition narrows the panel, including both bounds of a date range.
func panelPredicates(panel structuredPanelQuery, given []panelCondition,
	decl *domain.Dataset, computed map[string]bool) (where, having []domain.Expr) {
	seen := map[string]bool{}
	for _, item := range panelConditions(panel.Filters, given) {
		field := strings.TrimSpace(item.Field)
		identity, _ := json.Marshal(item)
		if field == "" || len(item.Values) == 0 || seen[string(identity)] {
			continue
		}
		seen[string(identity)] = true
		column, ok := columnOf(decl, field)
		if !ok {
			continue
		}
		predicates := panelComparison(column, item.Op, item.Values, panel.TimeZone)
		if computed[field] {
			having = append(having, predicates...)
		} else {
			where = append(where, predicates...)
		}
	}
	return where, having
}

func panelComparison(column domain.DatasetColumn, op string, values []string, zone string) []domain.Expr {
	left := domain.Expr{Kind: domain.ExprColumn, Name: column.Name}
	binary := func(op string, right domain.Expr) domain.Expr {
		return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
	}
	literal := func(value string) domain.Expr {
		if unit, count, ok := movedBy(value); ok {
			return domain.Expr{Kind: domain.ExprCall, Fn: "date_sub", Args: []domain.Expr{
				{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: unit},
				{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: strconv.Itoa(count)},
				{Kind: domain.ExprCall, Fn: "now"},
			}}
		}
		kind := column.DataType
		value = inPanelZone(value, column, zone)
		if column.Temporal && (kind == datasource.TypeText || kind == datasource.TypeNumber) {
			storage := queryplan.MomentOf(column)
			if storage.Layout != "" || storage.EpochUnit != "" {
				if _, err := time.Parse(time.DateOnly, value); err == nil {
					kind = datasource.TypeDate
				} else if _, err := time.Parse(time.DateTime, value); err == nil {
					kind = datasource.TypeDateTime
				} else if _, err := time.Parse(time.RFC3339Nano, value); err == nil {
					kind = datasource.TypeDateTime
				}
			}
		}
		if kind == datasource.TypeDateTime {
			if day, err := time.Parse(time.DateOnly, value); err == nil {
				value = day.Format(time.DateTime)
			}
		}
		return domain.Expr{Kind: domain.ExprLiteral, Type: kind, Value: value}
	}
	switch op {
	case "range":
		if len(values) < 2 {
			return nil
		}
		return []domain.Expr{binary(domain.OpGte, literal(values[0])), binary(domain.OpLte, literal(values[1]))}
	case "contains":
		return []domain.Expr{binary(domain.OpLike, literal("%"+values[0]+"%"))}
	case "not_contains":
		return []domain.Expr{binary(domain.OpNotLike, literal("%"+values[0]+"%"))}
	case "", domain.OpEq, domain.OpIn:
		if len(values) == 1 {
			return []domain.Expr{binary(domain.OpEq, literal(values[0]))}
		}
		op = domain.OpIn
	case domain.OpNotIn:
	case "last":
		op = domain.OpGte
	case domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte, domain.OpLike, domain.OpNotLike:
	default:
		return nil
	}
	if op == domain.OpIn || op == domain.OpNotIn {
		list := domain.Expr{Kind: domain.ExprList}
		for _, value := range values {
			list.Args = append(list.Args, literal(value))
		}
		return []domain.Expr{binary(op, list)}
	}
	return []domain.Expr{binary(op, literal(values[0]))}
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
