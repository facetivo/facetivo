package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// The tool describes the subset of the structured question exposed in the visual editor.
// The stored question still uses the same JSON shape as a panel authored in Workbench.
type dashboardToolQuestion struct {
	Select            []dashboardToolSelect      `json:"select"`
	Group             []int                      `json:"group,omitempty" desc:"One-based positions of the selected dimensions."`
	Order             []dashboardToolOrder       `json:"order,omitempty"`
	Limit             int                        `json:"limit,omitempty"`
	ExpandArrays      []string                   `json:"expandArrays,omitempty" desc:"Dataset paths of arrays to expand before aggregation."`
	DefinitionFilters []domain.DataDefinitionRef `json:"definitionFilters,omitempty" desc:"Named filter definitions exposed on the selected dataset."`
}

type dashboardToolSelect struct {
	Key  string            `json:"key" desc:"Output key used by the chart's slots. For a dimension, use its dataset field path (without a time grain or label)."`
	Expr dashboardToolExpr `json:"expr"`
}

type dashboardToolOrder struct {
	Expr dashboardToolExpr `json:"expr"`
	Desc bool              `json:"desc,omitempty"`
}

type dashboardToolExpr struct {
	Kind     string               `json:"kind" enum:"column,definition,call,field,index,literal"`
	Name     string               `json:"name,omitempty" desc:"Published column, measure, or data definition name."`
	Grain    string               `json:"grain,omitempty" enum:"second,minute,hour,day,week,month,quarter,year"`
	Zone     string               `json:"zone,omitempty" desc:"IANA timezone for a time grain."`
	Fn       string               `json:"fn,omitempty" desc:"Aggregate on a field, e.g. sum, avg, min, max, count, or percentile."`
	Args     *[]dashboardToolExpr `json:"args,omitempty" desc:"Arguments for a call or nested-field access; supply [] for count with no argument."`
	Distinct bool                 `json:"distinct,omitempty" desc:"Use with count and one argument for a distinct count."`
	Field    string               `json:"field,omitempty" desc:"Member name for a field expression; args contains the parent expression."`
	Type     string               `json:"type,omitempty" enum:"text,number,boolean,date,time,datetime,instant"`
	Value    *string              `json:"value,omitempty" desc:"Literal value written as text, including numbers and dates."`
}

type dashboardToolPanel struct {
	ID            string                            `json:"id" desc:"A stable ID of 1–32 letters, digits, hyphens or underscores."`
	X             int                               `json:"x" desc:"Zero-based grid column."`
	Y             int                               `json:"y" desc:"Zero-based grid row."`
	W             int                               `json:"w" desc:"Width in grid columns."`
	H             int                               `json:"h" desc:"Height in grid rows."`
	Dataset       string                            `json:"dataset,omitempty" desc:"Dataset slug. Omit for panels in a group, text or Prometheus charts."`
	Question      *dashboardToolQuestion            `json:"question,omitempty" desc:"The structured query for dataset charts."`
	Prometheus    *domain.DashboardPrometheusSource `json:"prometheus,omitempty" desc:"Authorized connection, PromQL queries and time window for a standalone Prometheus chart."`
	Section       string                            `json:"section,omitempty" desc:"Panel group ID, if grouped."`
	Viz           json.RawMessage                   `json:"viz" desc:"Chart configuration. Set kind (table, number, bar, line, area, pie, sunburst, funnel, radar, heatmap, pivot, waterfall, sankey, boxplot, gauge, scatter, histogram, divergingBar, or text). Slots x, y, split, path and series[].key bind query output keys. Text uses {kind:text,text:...}."`
	Title         json.RawMessage                   `json:"title,omitempty" desc:"Title text or translations by language tag."`
	Labels        json.RawMessage                   `json:"labels,omitempty" desc:"Maps selected output keys to text or translations."`
	DefaultLocale string                            `json:"defaultLocale,omitempty"`
	Format        json.RawMessage                   `json:"format,omitempty" desc:"Number formatting, e.g. {unit:percent,decimals:1}."`
	Filters       []domain.DashboardPanelFilter     `json:"filters,omitempty" desc:"Fixed conditions for this dataset panel."`
	TimeZone      string                            `json:"timezone,omitempty" desc:"IANA timezone for a standalone dataset panel."`
}

func (in DashboardToolContent) apply(body domain.DashboardBody, removePanels, removeSections []string) (domain.DashboardBody, error) {
	if in.Grid != nil {
		body.Grid = *in.Grid
	}
	if in.Theme != nil {
		body.Theme = in.Theme
	}
	panels := make([]domain.DashboardPanel, 0, len(in.Panels))
	for _, input := range in.Panels {
		panel := domain.DashboardPanel{
			ID: input.ID, X: input.X, Y: input.Y, W: input.W, H: input.H,
			Dataset: input.Dataset, Prometheus: input.Prometheus, Section: input.Section, Viz: input.Viz,
			Title: input.Title, Labels: input.Labels, DefaultLocale: input.DefaultLocale, Format: input.Format,
			Filters: input.Filters, TimeZone: input.TimeZone,
		}
		if input.Question != nil {
			for i := range input.Question.Select {
				input.Question.Select[i].Expr.normalize()
			}
			for i := range input.Question.Order {
				input.Question.Order[i].Expr.normalize()
			}
			encoded, err := json.Marshal(input.Question)
			if err != nil {
				return body, err
			}
			panel.Question = encoded
		}
		panels = append(panels, panel)
	}
	var err error
	body.Panels, err = applyDashboardChanges(body.Panels, panels, removePanels, "panels", func(item domain.DashboardPanel) string { return item.ID })
	if err != nil {
		return body, err
	}
	body.Sections, err = applyDashboardChanges(body.Sections, in.Sections, removeSections, "sections", func(item domain.DashboardSection) string { return item.ID })
	return body, err
}

func (expression *dashboardToolExpr) normalize() {
	if expression.Args != nil {
		for i := range *expression.Args {
			(*expression.Args)[i].normalize()
		}
	} else if expression.Kind == domain.ExprCall && expression.Fn == "count" {
		// The chart editor expects the empty argument list on count(*).
		expression.Args = &[]dashboardToolExpr{}
	}
}

// Keep existing order and untouched records. Appending a section or panel must not require
// sending every other record back to the server.
func applyDashboardChanges[T any](current, replacements []T, removals []string, field string, idOf func(T) string) ([]T, error) {
	patches := make(map[string]T, len(replacements))
	removed := make(map[string]bool, len(removals))
	seen := make(map[string]bool, len(current))
	for _, item := range current {
		seen[idOf(item)] = true
	}
	invalid := func(message string) ([]T, error) {
		return nil, httpx.ValidationError(map[string]string{field: message})
	}
	for _, id := range removals {
		if !seen[id] || removed[id] {
			return invalid(fmt.Sprintf("Cannot remove %q: each ID to remove must exist and occur once.", id))
		}
		removed[id] = true
	}
	for _, item := range replacements {
		id := idOf(item)
		if _, duplicate := patches[id]; duplicate || removed[id] {
			return invalid(fmt.Sprintf("Specify one change for %q.", id))
		}
		patches[id] = item
	}
	next := make([]T, 0, len(current)+len(replacements))
	for _, item := range current {
		id := idOf(item)
		if removed[id] {
			continue
		}
		if replacement, present := patches[id]; present {
			item = replacement
		}
		next = append(next, item)
	}
	for _, item := range replacements {
		if !seen[idOf(item)] {
			next = append(next, item)
		}
	}
	return next, nil
}

func (s *Service) validateAgentBoard(ctx context.Context, rt tooling.Runtime, name, description string, body *domain.DashboardBody, previous domain.DashboardBody) error {
	fields := map[string]string{}
	checkDashboard(fields, strings.TrimSpace(name), strings.TrimSpace(description), body)
	if len(fields) != 0 {
		return httpx.ValidationError(fields)
	}
	for i, section := range body.Sections {
		for j, filter := range section.Filters {
			if string(filter.Name) != "null" && !agentLocalizedText(filter.Name) {
				fields[fmt.Sprintf("body.sections[%d].filters[%d].name", i, j)] = "Use text or a language-to-text map."
			}
		}
	}
	if len(fields) != 0 {
		return httpx.ValidationError(fields)
	}

	old := make(map[string]domain.DashboardPanel, len(previous.Panels))
	for _, panel := range previous.Panels {
		old[panel.ID] = panel
	}
	for index, panel := range body.Panels {
		before, existed := old[panel.ID]
		dataset := body.DatasetOf(panel)
		inherited := groupDefinitions(body, panel.Section)
		if existed && reflect.DeepEqual(before, panel) && dataset == previous.DatasetOf(before) &&
			slices.Equal(inherited, groupDefinitions(&previous, before.Section)) {
			continue
		}
		path := fmt.Sprintf("body.panels[%d]", index)
		if err := checkAgentPanelRendering(panel); err != nil {
			return httpx.ValidationError(map[string]string{path: err.Error()})
		}
		if isTextPanel(&panel) || panel.Prometheus != nil {
			continue
		}
		query := structuredPanelQuery{Inherited: inherited, Dataset: dataset, Question: panel.Question, TimeZone: panel.TimeZone, Filters: panel.Filters}
		if err := s.declarations.ValidateStructuredDataset(ctx, rt.Actor, rt.GroupID, dataset, func(decl *domain.Dataset) (domain.Question, error) {
			question, err := panelQuestion(query, nil, decl)
			if err != nil {
				return domain.Question{}, httpx.ValidationError(map[string]string{"question": err.Error()})
			}
			return question, nil
		}); err != nil {
			var validation *httpx.Error
			if errors.As(err, &validation) && len(validation.Fields) != 0 {
				fields := make(map[string]string, len(validation.Fields))
				for key, message := range validation.Fields {
					fields[path+"."+key] = message
				}
				return httpx.ValidationError(fields)
			}
			return err
		}
	}
	return nil
}

// Check chart slots against the returned keys before saving. ECharts gets structured data
// and options, so an Agent-generated chart can be opened in the same visual editor.
func checkAgentPanelRendering(panel domain.DashboardPanel) error {
	if err := checkAgentPanelLabels(panel); err != nil {
		return err
	}
	var viz struct {
		Kind   string   `json:"kind"`
		X      *string  `json:"x"`
		Y      *string  `json:"y"`
		Split  *string  `json:"split"`
		Path   []string `json:"path"`
		Stack  *string  `json:"stack"`
		Text   *string  `json:"text"`
		Series *[]struct {
			Key  string          `json:"key"`
			Type string          `json:"type"`
			Axis json.RawMessage `json:"axis"`
		} `json:"series"`
	}
	if err := json.Unmarshal(panel.Viz, &viz); err != nil {
		return fmt.Errorf("use a visualization object")
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(panel.Viz, &properties); err != nil || properties == nil {
		return fmt.Errorf("use a visualization object")
	}
	for _, name := range []string{"x", "y", "split", "path", "stack", "series", "text", "textStyle", "style", "fields", "conditional", "reference", "totals", "compare", "header"} {
		if string(properties[name]) == "null" {
			return fmt.Errorf("omit viz.%s when unused", name)
		}
	}
	for _, name := range []string{"textStyle", "style", "fields", "totals", "compare", "header"} {
		if value := properties[name]; len(value) > 0 && value[0] != '{' {
			return fmt.Errorf("viz.%s must be an object", name)
		}
	}
	if err := checkAgentChartOptions(properties); err != nil {
		return err
	}
	plain := []string{"table", "number", "gauge", "boxplot", "histogram", "text"}
	single := []string{"pie", "sunburst", "funnel", "waterfall", "heatmap", "sankey"}
	switch viz.Kind {
	case "table", "number", "gauge", "boxplot", "histogram", "text", "scatter", "line", "bar", "area",
		"pie", "sunburst", "funnel", "waterfall", "heatmap", "sankey", "pivot", "radar", "divergingBar":
	default:
		return fmt.Errorf("choose a supported viz.kind")
	}
	if viz.Kind == "text" {
		return nil
	}
	keys := map[string]bool{"time": true, "value": true}
	if panel.Prometheus == nil {
		question, err := readPanelQuestion(panel.Question)
		if err != nil {
			return err
		}
		if question.Limit < 0 || question.Limit > 1_000_000 {
			return fmt.Errorf("question.limit must be between 1 and 1000000 when supplied")
		}
		keys = make(map[string]bool, len(question.Select))
		for _, item := range question.Select {
			if strings.TrimSpace(item.Key) == "" || keys[item.Key] {
				return fmt.Errorf("give every selected value a unique key")
			}
			keys[item.Key] = true
		}
	}
	for _, value := range []*string{viz.X, viz.Y, viz.Split} {
		if value != nil && !keys[*value] {
			return fmt.Errorf("chart slot %q must name a selected output key", *value)
		}
	}
	pathKeys := make(map[string]bool, len(viz.Path))
	for _, key := range viz.Path {
		if !keys[key] || pathKeys[key] {
			return fmt.Errorf("each chart path entry must name a different selected output key")
		}
		pathKeys[key] = true
	}
	if viz.Stack != nil && !slices.Contains([]string{"grouped", "stacked", "percent"}, *viz.Stack) {
		return fmt.Errorf("viz.stack is grouped, stacked or percent")
	}
	series := 0
	if viz.Series != nil {
		series = len(*viz.Series)
		if series == 0 {
			return fmt.Errorf("omit series or include at least one definition")
		}
		for _, item := range *viz.Series {
			if !keys[item.Key] || !slices.Contains([]string{"bar", "line"}, item.Type) ||
				!slices.Contains([]string{"", `"left"`, `"right"`}, string(item.Axis)) {
				return fmt.Errorf("each series needs a selected output key, bar or line type, and an optional left or right axis")
			}
		}
	}
	if slices.Contains(plain, viz.Kind) {
		return nil
	}
	if viz.Kind == "scatter" {
		if series < 2 && (viz.X == nil || viz.Y == nil || *viz.X == *viz.Y) {
			return fmt.Errorf("a scatter plot needs two different output keys")
		}
		return nil
	}
	if viz.X == nil || (viz.Y == nil && series == 0) {
		return fmt.Errorf("this chart needs an x key and either a y key or series")
	}
	if viz.Split != nil && *viz.Split == *viz.X {
		return fmt.Errorf("the split and x slots must refer to different keys")
	}
	if viz.Split == nil && slices.Contains([]string{"pivot", "heatmap", "sankey"}, viz.Kind) {
		return fmt.Errorf("this chart requires a split key")
	}
	if series > 1 && slices.Contains(single, viz.Kind) {
		return fmt.Errorf("this chart draws one series")
	}
	return nil
}

func checkAgentChartOptions(properties map[string]json.RawMessage) error {
	for _, name := range []string{"conditional", "reference"} {
		if value := properties[name]; len(value) > 0 {
			var rules []map[string]json.RawMessage
			if json.Unmarshal(value, &rules) != nil || slices.ContainsFunc(rules, func(rule map[string]json.RawMessage) bool { return rule == nil }) {
				return fmt.Errorf("viz.%s must be an array of objects", name)
			}
			for _, rule := range rules {
				var icons []map[string]json.RawMessage
				if raw := rule["rules"]; len(raw) > 0 && (json.Unmarshal(raw, &icons) != nil ||
					slices.ContainsFunc(icons, func(icon map[string]json.RawMessage) bool { return icon == nil })) {
					return fmt.Errorf("conditional icon rules must be an array of objects")
				}
			}
		}
	}
	if value := properties["compare"]; len(value) > 0 {
		var compare struct {
			TimeField string                       `json:"timeField"`
			Kinds     []string                     `json:"kinds"`
			Metrics   []map[string]json.RawMessage `json:"metrics"`
		}
		if json.Unmarshal(value, &compare) != nil || strings.TrimSpace(compare.TimeField) == "" || len(compare.Kinds) == 0 || compare.Metrics == nil ||
			slices.ContainsFunc(compare.Metrics, func(metric map[string]json.RawMessage) bool { return metric == nil }) {
			return fmt.Errorf("viz.compare requires a time field, comparison kinds and metric settings")
		}
	}
	if value := properties["totals"]; len(value) > 0 {
		var totals struct {
			Fn      string   `json:"fn"`
			Columns []string `json:"columns"`
			Shares  []string `json:"shares"`
		}
		if json.Unmarshal(value, &totals) != nil || !slices.Contains([]string{"sum", "avg", "count"}, totals.Fn) {
			return fmt.Errorf("viz.totals needs sum, avg or count and optional lists of keys for columns and shares")
		}
	}
	return nil
}

var chartLanguageTag = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)
var chartCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func checkAgentPanelLabels(panel domain.DashboardPanel) error {
	if !agentLocalizedText(panel.Title) {
		return fmt.Errorf("title must be text or a language-to-text map")
	}
	if len(panel.Labels) > 0 {
		var labels map[string]json.RawMessage
		if json.Unmarshal(panel.Labels, &labels) != nil || labels == nil {
			return fmt.Errorf("labels must map select keys to text or translations")
		}
		for _, label := range labels {
			if !agentLocalizedText(label) {
				return fmt.Errorf("each label must be text or a language-to-text map")
			}
		}
	}
	if panel.DefaultLocale != "" && !chartLanguageTag.MatchString(strings.TrimSpace(panel.DefaultLocale)) {
		return fmt.Errorf("defaultLocale must be a language tag")
	}
	if len(panel.Format) > 0 {
		var format *struct {
			Unit      *string `json:"unit"`
			Decimals  int     `json:"decimals"`
			Currency  *string `json:"currency"`
			BytesMode *string `json:"bytesMode"`
		}
		if json.Unmarshal(panel.Format, &format) != nil || format == nil ||
			(format.Unit != nil && !slices.Contains([]string{"none", "short", "currency", "percent", "bytes", "duration", "scientific"}, *format.Unit)) ||
			format.Decimals < 0 || format.Decimals > 6 || (format.Currency != nil && !chartCurrency.MatchString(*format.Currency)) ||
			(format.BytesMode != nil && !slices.Contains([]string{"binary", "decimal"}, *format.BytesMode)) {
			return fmt.Errorf("choose valid number formatting options")
		}
	}
	return nil
}

func agentLocalizedText(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var text *string
	if json.Unmarshal(raw, &text) == nil && text != nil {
		return true
	}
	var byLocale map[string]*string
	if json.Unmarshal(raw, &byLocale) != nil || byLocale == nil {
		return false
	}
	for tag, value := range byLocale {
		if value == nil || !chartLanguageTag.MatchString(tag) {
			return false
		}
	}
	return true
}
