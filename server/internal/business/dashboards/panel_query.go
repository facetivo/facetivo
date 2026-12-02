package dashboards

import (
	"bytes"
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
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

type structuredPanelQuery struct {
	Dataset  string                        `json:"dataset"`
	Question json.RawMessage               `json:"question"`
	TimeZone string                        `json:"timezone,omitempty"`
	Filters  []domain.DashboardPanelFilter `json:"filters,omitempty"`
}

func structuredPanelOf(panel structuredPanelQuery) (structuredPanelQuery, error) {
	panel.Dataset = strings.TrimSpace(panel.Dataset)
	if panel.Dataset == "" {
		return structuredPanelQuery{}, httpx.ValidationError(map[string]string{"panel.dataset": "Select a dataset for this panel."})
	}
	if _, err := readPanelQuestion(panel.Question); err != nil {
		return structuredPanelQuery{}, httpx.ValidationError(map[string]string{"panel.question": err.Error()})
	}
	fields := map[string]string{}
	checkPanelFilters(fields, "panel.filters", panel.Filters)
	if len(fields) != 0 {
		return structuredPanelQuery{}, httpx.ValidationError(fields)
	}
	return panel, nil
}

type dashboardQuestion struct {
	domain.Question
	DefinitionFilters []domain.DataDefinitionRef `json:"definitionFilters,omitempty"`
}

func readPanelQuestion(raw json.RawMessage) (dashboardQuestion, error) {
	var question dashboardQuestion
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&question); err != nil {
		return question, fmt.Errorf("the panel question could not be read: %w", err)
	}
	if len(question.Select) == 0 {
		return question, fmt.Errorf("select at least one field or measure")
	}
	sourcesError := fmt.Errorf("a panel reads one published dataset. Use Dataset SQL for joins, derived queries and CTEs")
	if question.From != (domain.Source{}) || len(question.Joins)+len(question.With)+len(question.UnionAll) != 0 {
		return question, sourcesError
	}
	for _, ref := range question.DefinitionFilters {
		if !sqlparse.ValidDataDefinitionName(ref.Name) || ref.Version <= 0 {
			return question, fmt.Errorf("select a versioned filter definition")
		}
	}
	expressions := append([][]domain.Expr{question.Where, question.Having, question.GroupKeys}, question.GroupSets...)
	for _, selection := range question.Select {
		expressions = append(expressions, []domain.Expr{selection.Expr})
	}
	for _, sort := range question.Order {
		expressions = append(expressions, []domain.Expr{sort.Expr})
	}
	for _, list := range expressions {
		for _, expr := range list {
			if expr.Kind == domain.ExprDataDefinition && (!sqlparse.ValidDataDefinitionName(expr.Name) || expr.DefinitionVersion <= 0) {
				return question, fmt.Errorf("select a versioned data definition")
			}
			if panelExprHasSource(expr) {
				return question, sourcesError
			}
		}
	}
	return question, nil
}

func panelExprHasSource(expr domain.Expr) bool {
	if expr.From != "" || expr.Query != nil {
		return true
	}
	for _, arg := range expr.Args {
		if panelExprHasSource(arg) {
			return true
		}
	}
	for _, arm := range expr.Whens {
		if panelExprHasSource(arm.Cond) || panelExprHasSource(arm.Then) {
			return true
		}
	}
	for _, child := range []*domain.Expr{expr.Else, expr.Filter} {
		if child != nil && panelExprHasSource(*child) {
			return true
		}
	}
	if expr.Window != nil {
		for _, arg := range expr.Window.Partition {
			if panelExprHasSource(arg) {
				return true
			}
		}
		for _, sort := range expr.Window.Order {
			if panelExprHasSource(sort.Expr) {
				return true
			}
		}
	}
	return false
}

func (s *Service) queryStructuredPanel(ctx context.Context, actor *domain.User, groupID string,
	panel structuredPanelQuery, conditions []panelCondition) (*domain.QueryResult, error) {
	return s.declarations.QueryStructuredDataset(ctx, actor, groupID, "", panel.Dataset,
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
	input, err := readPanelQuestion(panel.Question)
	if err != nil {
		return domain.Question{}, err
	}
	question := input.Question
	for _, ref := range input.DefinitionFilters {
		question.Where = append(question.Where, domain.Expr{
			Kind: domain.ExprDataDefinition, Name: ref.Name, DefinitionVersion: ref.Version,
		})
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
	where, err := panelPredicates(panel, panelConditions(panel.Filters, conditions), decl)
	if err != nil {
		return question, err
	}
	question.Where = append(question.Where, where...)
	return question, nil
}

func applyPanelZone(expr *domain.Expr, zone string) {
	if expr.Zone == "" && (expr.Grain != "" || expr.Kind == domain.ExprCall && expr.Fn == "date_trunc") {
		expr.Zone = zone
	}
}

// Each distinct condition narrows the panel, including both bounds of a date range.
func panelPredicates(panel structuredPanelQuery, conditions []panelCondition, decl *domain.Dataset) ([]domain.Expr, error) {
	var where []domain.Expr
	seen := map[string]bool{}
	for _, item := range conditions {
		identity, _ := json.Marshal(item)
		if len(item.Values) == 0 || seen[string(identity)] {
			continue
		}
		seen[string(identity)] = true
		column, expr, ok := filterableField(decl, strings.TrimSpace(item.Field))
		if !ok {
			return nil, fmt.Errorf("filter field %q is unavailable on this dataset", item.Field)
		}
		predicates := panelComparison(expr, column, item.Op, item.Values, panel.TimeZone)
		if len(predicates) == 0 {
			return nil, fmt.Errorf("invalid filter comparison on %q", item.Field)
		}
		where = append(where, predicates...)
	}
	return where, nil
}

func panelComparison(left domain.Expr, column domain.DatasetColumn, op string, values []string, zone string) []domain.Expr {
	binary := func(op string, right domain.Expr) domain.Expr {
		return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
	}
	literal := func(value string) domain.Expr {
		if unit, count, ok := movedBy(value); ok && (op == "last" || op == domain.OpGte && column.Temporal) {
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
		var bounds []domain.Expr
		if values[0] != "" {
			bounds = append(bounds, binary(domain.OpGte, literal(values[0])))
		}
		if len(values) > 1 && values[1] != "" {
			bounds = append(bounds, binary(domain.OpLte, literal(values[1])))
		}
		return bounds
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

func filterableField(decl *domain.Dataset, path string) (domain.DatasetColumn, domain.Expr, bool) {
	column, expr, ok := querylang.ResolveDatasetField(decl, path)
	if !ok || !column.Filterable || expr.Kind != domain.ExprColumn && !querylang.IsScalar(column.DataType) {
		return domain.DatasetColumn{}, domain.Expr{}, false
	}
	switch column.DataType {
	case datasource.TypeArray, datasource.TypeStruct, datasource.TypeMap:
		return domain.DatasetColumn{}, domain.Expr{}, false
	}
	return column, expr, true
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
