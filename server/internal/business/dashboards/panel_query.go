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
	ExpandArrays      []string                   `json:"expandArrays,omitempty"`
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
		if !sqlparse.ValidDataDefinitionName(ref.Name) {
			return question, fmt.Errorf("select a filter definition")
		}
	}
	for _, expr := range panelExpressions(&question.Question) {
		if expr.Kind == domain.ExprDataDefinition && !sqlparse.ValidDataDefinitionName(expr.Name) {
			return question, fmt.Errorf("select a data definition")
		}
		if walkPanelExpr(expr, func(node *domain.Expr) bool { return node.From != "" || node.Query != nil }) {
			return question, sourcesError
		}
	}
	return question, nil
}

func (q *dashboardQuestion) clearLegacyDefinitionVersions() bool {
	changed := false
	for i := range q.DefinitionFilters {
		if q.DefinitionFilters[i].LegacyVersion != 0 {
			q.DefinitionFilters[i].LegacyVersion = 0
			changed = true
		}
	}
	for _, expr := range panelExpressions(&q.Question) {
		walkPanelExpr(expr, func(node *domain.Expr) bool {
			if node.LegacyDefinitionVersion != 0 {
				node.LegacyDefinitionVersion = 0
				changed = true
			}
			return false
		})
	}
	return changed
}

func panelExpressions(question *domain.Question) []*domain.Expr {
	var expressions []*domain.Expr
	for i := range question.Select {
		expressions = append(expressions, &question.Select[i].Expr)
	}
	for i := range question.Order {
		expressions = append(expressions, &question.Order[i].Expr)
	}
	for _, list := range append([][]domain.Expr{question.Where, question.Having, question.GroupKeys}, question.GroupSets...) {
		for i := range list {
			expressions = append(expressions, &list[i])
		}
	}
	return expressions
}

func walkPanelExpr(expr *domain.Expr, visit func(*domain.Expr) bool) bool {
	if visit(expr) {
		return true
	}
	for i := range expr.Args {
		if walkPanelExpr(&expr.Args[i], visit) {
			return true
		}
	}
	for i := range expr.Whens {
		if walkPanelExpr(&expr.Whens[i].Cond, visit) || walkPanelExpr(&expr.Whens[i].Then, visit) {
			return true
		}
	}
	for _, child := range []*domain.Expr{expr.Else, expr.Filter} {
		if child != nil && walkPanelExpr(child, visit) {
			return true
		}
	}
	if expr.Window != nil {
		for i := range expr.Window.Partition {
			if walkPanelExpr(&expr.Window.Partition[i], visit) {
				return true
			}
		}
		for i := range expr.Window.Order {
			if walkPanelExpr(&expr.Window.Order[i].Expr, visit) {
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
	arrays, joins, err := panelArraySources(decl, input.ExpandArrays)
	if err != nil {
		return question, err
	}
	if len(joins) != 0 {
		question.From.As = "panel_source"
		question.Joins = joins
	}
	for _, ref := range input.DefinitionFilters {
		question.Where = append(question.Where, domain.Expr{
			Kind: domain.ExprDataDefinition, Name: ref.Name,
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
	if err := bindPanelElements(&question, decl, arrays); err != nil {
		return question, err
	}
	where, err := panelPredicates(panel, panelConditions(panel.Filters, conditions), decl, arrays)
	if err != nil {
		return question, err
	}
	question.Where = append(question.Where, where...)
	return question, nil
}

func bindPanelElements(question *domain.Question, decl *domain.Dataset, arrays map[string]domain.Expr) error {
	bind := func(expr *domain.Expr) bool {
		path, element := strings.CutSuffix(expr.Name, "[]")
		if expr.Kind != domain.ExprColumn || !element {
			return false
		}
		binding, ok := arrays[path]
		if ok {
			expr.From, expr.Name = binding.From, binding.Name
		}
		return !ok
	}
	for _, expr := range panelExpressions(question) {
		if walkPanelExpr(expr, bind) {
			return fmt.Errorf("expand the array before querying one of its elements")
		}
	}
	if len(arrays) == 0 {
		return nil
	}
	measures := make(map[string]bool, len(decl.Measures))
	for _, measure := range decl.Measures {
		measures[measure.Name] = true
	}
	usesOriginalMeasure := func(expr *domain.Expr) bool {
		if expr.Kind == domain.ExprColumn {
			return expr.From == "" && measures[expr.Name]
		}
		if expr.Kind == domain.ExprDataDefinition {
			return true
		}
		name := strings.ToLower(strings.TrimSpace(expr.Fn))
		fn, ok := querylang.Function(name)
		if expr.Kind != domain.ExprCall || !ok || !fn.Aggregate || name == "count" && expr.Distinct {
			return false
		}
		for i := range expr.Args {
			if walkPanelExpr(&expr.Args[i], func(arg *domain.Expr) bool { return arg.Kind == domain.ExprColumn && arg.From == "" }) {
				return true
			}
		}
		return false
	}
	for _, selectItem := range question.Select {
		if walkPanelExpr(&selectItem.Expr, usesOriginalMeasure) {
			return fmt.Errorf("use an element-grain measure or count distinct original rows in a panel with expanded arrays")
		}
	}
	for _, sort := range question.Order {
		if walkPanelExpr(&sort.Expr, usesOriginalMeasure) {
			return fmt.Errorf("sort by an element-grain measure or a count of distinct original rows")
		}
	}
	return nil
}

func panelArraySources(decl *domain.Dataset, paths []string) (map[string]domain.Expr, []domain.Join, error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	arrays := make(map[string]domain.Expr, len(paths))
	joins := make([]domain.Join, 0, len(paths))
	for _, path := range paths {
		if _, exists := arrays[path]; exists {
			return nil, nil, fmt.Errorf("array %q is already expanded", path)
		}
		column, expr, ok := querylang.ResolveDatasetFieldWithArrays(decl, path, arrays)
		if !ok || column.DataType != datasource.TypeArray || column.Element == nil {
			return nil, nil, fmt.Errorf("array %q is unavailable for expansion", path)
		}
		alias := fmt.Sprintf("panel_array_%d", len(joins)+1)
		const element = "array_element"
		joins = append(joins, domain.Join{Kind: domain.JoinCross, As: alias, Source: domain.Source{Unnest: &expr, Element: element}})
		arrays[path] = domain.Expr{Kind: domain.ExprColumn, From: alias, Name: element}
	}
	return arrays, joins, nil
}

func applyPanelZone(expr *domain.Expr, zone string) {
	if expr.Zone == "" && (expr.Grain != "" || expr.Kind == domain.ExprCall && expr.Fn == "date_trunc") {
		expr.Zone = zone
	}
}

// Each distinct condition narrows the panel, including both bounds of a date range.
func panelPredicates(panel structuredPanelQuery, conditions []panelCondition, decl *domain.Dataset, arrays map[string]domain.Expr) ([]domain.Expr, error) {
	var where []domain.Expr
	seen := map[string]bool{}
	for _, item := range conditions {
		identity, _ := json.Marshal(item)
		if len(item.Values) == 0 || seen[string(identity)] {
			continue
		}
		seen[string(identity)] = true
		column, expr, ok := panelFilterField(decl, strings.TrimSpace(item.Field), item.Op, arrays)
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
	if op == "has_element" {
		value := domain.Expr{Kind: domain.ExprLiteral, Type: column.DataType, Value: inPanelZone(values[0], column, zone)}
		return []domain.Expr{{Kind: domain.ExprCall, Fn: "array_contains", Args: []domain.Expr{left, value}}}
	}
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
	return panelFilterField(decl, path, "", nil)
}

func panelFilterField(decl *domain.Dataset, path, op string, arrays map[string]domain.Expr) (domain.DatasetColumn, domain.Expr, bool) {
	column, expr, ok := querylang.ResolveDatasetFieldWithArrays(decl, path, arrays)
	if op == "has_element" {
		if ok && column.Filterable && column.DataType == datasource.TypeArray && column.Element != nil && querylang.IsScalar(column.Element.DataType) {
			return *column.Element, expr, true
		}
		return domain.DatasetColumn{}, domain.Expr{}, false
	}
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
