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
	// Only an earlier-period read is narrowed to the groups visible now.
	baseline *comparisonRows
	// Inherited is set only for a panel read from a saved board.
	Inherited []domain.DataDefinitionRef    `json:"-"`
	Dataset   string                        `json:"dataset"`
	Question  json.RawMessage               `json:"question"`
	TimeZone  string                        `json:"timezone,omitempty"`
	Filters   []domain.DashboardPanelFilter `json:"filters,omitempty"`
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
		if expr.WalkUntil(func(node *domain.Expr) bool {
			if node.Kind != domain.ExprDataDefinition {
				return false
			}
			return !sqlparse.ValidDataDefinitionName(node.Name) || len(node.Args)+len(node.Whens) > 0 ||
				node.Filter != nil || node.Else != nil || node.Window != nil || node.Op != "" || node.Fn != ""
		}) {
			return question, fmt.Errorf("select a data definition")
		}
		if expr.WalkUntil(func(node *domain.Expr) bool { return node.From != "" || node.Query != nil }) {
			return question, sourcesError
		}
	}
	return question, nil
}

func groupDefinitions(body *domain.DashboardBody, id string) []domain.DataDefinitionRef {
	for _, section := range body.Sections {
		if section.ID == id {
			return section.DefinitionFilters
		}
	}
	return nil
}

// A group's named conditions apply to every data panel. Preserve panel-local
// references so that moving the panel out of a group retains its own conditions.
func addDefinitionFilters(q *domain.Question, lists ...[]domain.DataDefinitionRef) {
	seen := make(map[string]bool)
	for _, list := range lists {
		for _, ref := range list {
			if !seen[ref.Name] {
				seen[ref.Name] = true
				q.Where = append(q.Where, domain.Expr{Kind: domain.ExprDataDefinition, Name: ref.Name})
			}
		}
	}
}

func (q *dashboardQuestion) usesDefinitions() bool {
	if len(q.DefinitionFilters) > 0 {
		return true
	}
	for _, expr := range panelExpressions(&q.Question) {
		if expr.WalkUntil(func(node *domain.Expr) bool { return node.Kind == domain.ExprDataDefinition }) {
			return true
		}
	}
	return false
}

// The editor stores a named measure as one complete slot. An ad hoc Ask can
// contain calculations that the saved board could not reopen in the editor.
func (q *dashboardQuestion) hasNestedDefinition() bool {
	for _, expr := range panelExpressions(&q.Question) {
		if expr.WalkUntil(func(node *domain.Expr) bool {
			return node != expr && node.Kind == domain.ExprDataDefinition
		}) {
			return true
		}
	}
	return false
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
		expr.WalkUntil(func(node *domain.Expr) bool {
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
	addDefinitionFilters(&question, panel.Inherited, input.DefinitionFilters)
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
	if panel.baseline != nil {
		panel.baseline.matchGroups(&question, decl)
	}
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
		if expr.WalkUntil(bind) {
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
			if expr.Args[i].WalkUntil(func(arg *domain.Expr) bool { return arg.Kind == domain.ExprColumn && arg.From == "" }) {
				return true
			}
		}
		return false
	}
	for _, selectItem := range question.Select {
		if selectItem.Expr.WalkUntil(usesOriginalMeasure) {
			return fmt.Errorf("use an element-grain measure or count distinct original rows in a panel with expanded arrays")
		}
	}
	for _, sort := range question.Order {
		if sort.Expr.WalkUntil(usesOriginalMeasure) {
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
		if !ok || column.DataType != datasource.TypeArray {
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
		if item.Op == "weekday" && !validWeekdays(item.Values) {
			return nil, fmt.Errorf("select distinct weekdays from Monday to Sunday")
		}
		identity, _ := json.Marshal(item)
		if len(item.Values) == 0 || seen[string(identity)] {
			continue
		}
		seen[string(identity)] = true
		column, expr, ok := panelFilterField(decl, strings.TrimSpace(item.Field), item.Op, arrays)
		if !ok {
			return nil, fmt.Errorf("filter field %q is unavailable on this dataset", item.Field)
		}
		if item.clock != nil {
			value := panelClockLiteral(column, *item.clock, panel.TimeZone)
			where = append(where, domain.Expr{Kind: domain.ExprBinary, Op: item.Op, Args: []domain.Expr{expr, value}})
			continue
		}
		predicates := panelComparison(expr, column, item.Op, item.Values, panel.TimeZone)
		if len(predicates) == 0 {
			return nil, fmt.Errorf("invalid filter comparison on %q", item.Field)
		}
		where = append(where, predicates...)
	}
	return where, nil
}

func supportsWeekdays(decl *domain.Dataset, column domain.DatasetColumn) bool {
	return decl.SourceEngine != "local" && column.Temporal && column.DataType != datasource.TypeText && panelCalendarField(column)
}

func validWeekdays(values []string) bool {
	if len(values) == 0 || len(values) > 7 {
		return false
	}
	var seen [8]bool
	for _, value := range values {
		if len(value) != 1 || value[0] < '1' || value[0] > '7' || seen[value[0]-'0'] {
			return false
		}
		seen[value[0]-'0'] = true
	}
	return true
}

// A rolling calendar filter includes today. Count from tomorrow's boundary so
// "last 7 days" on a DATE field covers exactly seven distinct dates.
func calendarWindow(at queryplan.Moment, unit string) bool {
	if unit == "hour" {
		return false
	}
	return at.DataType == datasource.TypeDate || at.Layout != "" &&
		!strings.Contains(at.Layout, "15") && !strings.Contains(at.Layout, "03")
}

func panelComparison(left domain.Expr, column domain.DatasetColumn, op string, values []string, zone string) []domain.Expr {
	if op == "weekday" {
		// Use the same calendar as weekly charts, including the panel timezone and
		// declared storage encoding. Each dialect starts its week on Monday.
		if !validWeekdays(values) {
			return nil
		}
		grain := func(unit string) domain.Expr {
			return domain.Expr{Kind: domain.ExprCall, Fn: "date_trunc", Zone: zone, Args: []domain.Expr{
				{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: unit}, left,
			}}
		}
		weekday := domain.Expr{Kind: domain.ExprCall, Fn: "date_diff", Args: []domain.Expr{
			{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: "day"}, grain("week"), grain("day"),
		}}
		list := domain.Expr{Kind: domain.ExprList}
		for _, day := range values {
			list.Args = append(list.Args, domain.Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: strconv.Itoa(int(day[0] - '1'))})
		}
		return []domain.Expr{{Kind: domain.ExprBinary, Op: domain.OpIn, Args: []domain.Expr{weekday, list}}}
	}
	if op == "has_element" {
		value := domain.Expr{Kind: domain.ExprLiteral, Type: column.DataType, Value: inPanelZone(values[0], column, zone)}
		return []domain.Expr{{Kind: domain.ExprCall, Fn: "array_contains", Args: []domain.Expr{left, value}}}
	}
	binary := func(op string, right domain.Expr) domain.Expr {
		return domain.Expr{Kind: domain.ExprBinary, Op: op, Args: []domain.Expr{left, right}}
	}
	literal := func(value string) domain.Expr {
		if unit, count, ok := movedBy(value); ok && (op == "last" || op == domain.OpGte && column.Temporal) {
			end := domain.Expr{Kind: domain.ExprCall, Fn: "now"}
			if op == "last" && calendarWindow(queryplan.MomentOf(column), unit) {
				end = domain.Expr{Kind: domain.ExprCall, Fn: "date_add", Args: []domain.Expr{
					{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: "day"},
					{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: "1"}, end,
				}}
			}
			return domain.Expr{Kind: domain.ExprCall, Fn: "date_sub", Args: []domain.Expr{
				{Kind: domain.ExprLiteral, Type: datasource.TypeText, Value: unit},
				{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: strconv.Itoa(count)}, end,
			}}
		}
		return panelLiteral(column, value, zone)
	}
	switch op {
	case "range":
		var bounds []domain.Expr
		if values[0] != "" {
			bounds = append(bounds, binary(domain.OpGte, literal(values[0])))
		}
		if len(values) > 1 && values[1] != "" {
			end := values[1]
			if day, err := time.Parse(time.DateOnly, end); err == nil && panelCalendarField(column) {
				bounds = append(bounds, binary(domain.OpLt, literal(day.AddDate(0, 0, 1).Format(time.DateOnly))))
			} else {
				bounds = append(bounds, binary(domain.OpLte, literal(end)))
			}
		}
		return bounds
	case "contains", "not_contains":
		match := domain.Expr{Kind: domain.ExprCall, Fn: "text_contains", Args: []domain.Expr{left, literal(values[0])}}
		if op == "not_contains" {
			match = domain.Expr{Kind: domain.ExprUnary, Op: domain.OpNot, Args: []domain.Expr{match}}
		}
		return []domain.Expr{match}
	case "", domain.OpEq, domain.OpIn:
		if len(values) == 1 {
			return []domain.Expr{binary(domain.OpEq, literal(values[0]))}
		}
		op = domain.OpIn
	case domain.OpNotIn:
	case "last":
		return []domain.Expr{
			binary(domain.OpGte, literal(values[0])),
			binary(domain.OpLte, domain.Expr{Kind: domain.ExprCall, Fn: "now"}),
		}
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

func panelCalendarField(column domain.DatasetColumn) bool {
	switch column.DataType {
	case datasource.TypeDate, datasource.TypeDateTime, datasource.TypeInstant:
		return true
	case datasource.TypeNumber, datasource.TypeText:
		return column.Temporal
	}
	return false
}

// panelLiteral distinguishes calendar input from a stored value. Encoded columns receive a typed
// boundary and the compiler writes it in the declared layout or epoch unit.
func panelLiteral(column domain.DatasetColumn, value, zone string) domain.Expr {
	out := domain.Expr{Kind: domain.ExprLiteral, Type: column.DataType, Value: value}
	switch column.DataType {
	case datasource.TypeDateTime, datasource.TypeInstant:
		out.Value = inPanelZone(value, column, zone)
	case datasource.TypeText, datasource.TypeNumber:
		storage := queryplan.MomentOf(column)
		if !column.Temporal || (storage.Layout == "" && storage.EpochUnit == "") {
			break
		}
		location := panelLocation(zone, column.TimeZone())
		moment, dateOnly, ok := readMoment(value, location)
		if !ok {
			break
		}
		if dateOnly && location.String() == panelLocation(column.TimeZone(), "").String() {
			out.Type, out.Value = datasource.TypeDate, moment.Format(time.DateOnly)
		} else {
			out.Type, out.Value = datasource.TypeDateTime, moment.Format(time.RFC3339Nano)
		}
	}
	return out
}

// A moving bound is compared at storage precision, like the same bound written as now() in
// an ordinary panel query. A fixed date or timestamp still has to match the declared format.
func panelClockLiteral(column domain.DatasetColumn, moment time.Time, panelZone string) domain.Expr {
	at := queryplan.MomentOf(column)
	if at.Layout != "" || at.EpochUnit != "" || at.DataType == datasource.TypeDate {
		location := panelLocation(column.TimeZone(), "")
		if kind, value, ok := queryplan.ClockValue(moment.In(location), at); ok {
			return domain.Expr{Kind: domain.ExprLiteral, Type: kind, Value: value}
		}
	}
	if at.DataType == datasource.TypeDateTime && at.Zone == "" && panelZone == "" {
		return panelLiteral(column, moment.Format(panelDateTimeLayout), panelZone)
	}
	return panelLiteral(column, moment.Format(time.RFC3339Nano), panelZone)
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
	if op == "weekday" && !supportsWeekdays(decl, column) {
		return domain.DatasetColumn{}, domain.Expr{}, false
	}
	switch column.DataType {
	case datasource.TypeArray, datasource.TypeStruct, datasource.TypeMap:
		return domain.DatasetColumn{}, domain.Expr{}, false
	}
	return column, expr, true
}

// inPanelZone normalizes browser date inputs and moves the constant into the column's clock.
func inPanelZone(value string, column domain.DatasetColumn, panelZone string) string {
	if column.DataType != datasource.TypeDateTime && column.DataType != datasource.TypeInstant {
		return value
	}
	zone := column.TimeZone()
	from := panelLocation(panelZone, zone)
	moment, _, ok := readMoment(value, from)
	if !ok {
		return value
	}
	if column.DataType == datasource.TypeInstant {
		// An instant input already specifies its offset independently of the display zone.
		if _, err := time.Parse(time.RFC3339Nano, value); err == nil || panelZone != "" {
			return moment.Format(time.RFC3339Nano)
		}
		// With no display zone, keep the connection's own clock for local inputs.
		return moment.Format(panelDateTimeLayout)
	}
	if zone != "" {
		moment = moment.In(panelLocation(zone, ""))
	}
	return moment.Format(panelDateTimeLayout)
}

const panelDateTimeLayout = "2006-01-02 15:04:05.999999999"

func panelLocation(zone, fallback string) *time.Location {
	if zone == "" {
		zone = fallback
	}
	if loc, err := time.LoadLocation(zone); err == nil {
		return loc
	}
	return time.UTC
}

// movedBy reads `now-7d` — the spans a condition offers — as a step back from now: a unit the
// compiler knows, and how many of it. Anything else is a date somebody typed and not a step at all.
func movedBy(value string) (string, int, bool) {
	spec, found := strings.CutPrefix(strings.TrimSpace(value), "now-")
	if !found || len(spec) < 2 {
		return "", 0, false
	}
	units := map[byte]string{'h': "hour", 'd': "day", 'w': "week", 'm': "month", 'q': "quarter", 'y': "year"}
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
