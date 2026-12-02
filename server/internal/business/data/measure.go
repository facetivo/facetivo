package data

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Legacy text was engine SQL. These simple forms have the same meaning in both languages.
var legacyMeasurePattern = regexp.MustCompile(`(?i)^\s*(sum|avg|min|max|count)\s*\(\s*([a-z_][a-z_0-9]*|\*)\s*\)\s*$`)

func measureValue(engine string, names map[string]name, alias string, body domain.Expr) (expression, error) {
	check := &resolver{
		engine: engine, fields: map[string]string{}, own: alias,
		sources: map[string]map[string]name{alias: names}, publishingMeasure: true,
	}
	value, ok := check.analyze(sqlparse.BindDatasetExpression(body, alias), "expression", false)
	if !ok {
		for _, message := range check.fields {
			return expression{}, fmt.Errorf("%s", message)
		}
		return expression{}, fmt.Errorf("invalid measure expression")
	}
	if !value.aggregate || value.window || value.returns != datasource.TypeNumber || !groupCompatible(value, nil) {
		return expression{}, fmt.Errorf("a measure needs a numeric aggregate without ungrouped fields")
	}
	// A published statistic is a release of this result. Reader-written expressions still carry
	// their own lineage and must pass all of the ordinary permissions.
	return expression{plan: value.plan, returns: datasource.TypeNumber, aggregate: true, statisticResult: value.statisticResult, precedence: value.precedence}, nil
}

func resolveMeasure(engine string, item *domain.Dataset, columns map[string]name, alias string, joined bool, measure domain.DatasetMeasure) name {
	if measure.Bound == nil && !joined && item.ResultMode != domain.DatasetResultAggregate {
		return name{value: expression{plan: &queryplan.Expr{Op: queryplan.Native, Value: measure.Expression}, returns: datasource.TypeNumber, aggregate: true}}
	}
	body := measure.Bound
	if body == nil {
		pieces := legacyMeasurePattern.FindStringSubmatch(measure.Expression)
		if len(pieces) == 0 {
			if item.ResultMode == domain.DatasetResultAggregate {
				return name{measureError: fmt.Sprintf("Republish legacy measure %q as a dataset expression to use it with Aggregate only.", measure.Name)}
			}
			return name{measureError: legacyMeasureMessage(measure.Name)}
		}
		field := pieces[2]
		if engine == "postgresql" {
			field = strings.ToLower(field)
		} else if field != strings.ToLower(field) {
			return name{measureError: legacyMeasureMessage(measure.Name)}
		}
		column := columns[field].column
		if field != "*" && (column == nil || column.Expression != "") {
			return name{measureError: legacyMeasureMessage(measure.Name)}
		}
		legacy, err := sqlparse.ParseDatasetExpression(measure.Expression, item)
		if err != nil || field == "*" && legacy.Fn != "count" {
			return name{measureError: legacyMeasureMessage(measure.Name)}
		}
		body = &legacy
	}
	value, err := measureValue(engine, columns, alias, *body)
	if err != nil {
		if measure.Bound == nil {
			return name{measureError: legacyMeasureMessage(measure.Name)}
		}
		return name{measureError: fmt.Sprintf("Published measure %q is invalid: %s", measure.Name, err)}
	}
	return name{value: value}
}

func legacyMeasureMessage(name string) string {
	return fmt.Sprintf("An administrator must republish legacy measure %q with a dataset expression before it can be used with JOIN.", name)
}

// bindPublishedMeasures runs only on administrator writes. Unchanged legacy definitions remain
// available to the queries they already served, even if an administrator edits other metadata.
func (s *DatasetService) bindPublishedMeasures(ctx context.Context, write DatasetWrite, existing *domain.Dataset) error {
	item := &domain.Dataset{Slug: write.Slug, Kind: write.Kind, DataSourceID: write.DataSourceID}
	previous := map[string]domain.DatasetMeasure{}
	if existing != nil {
		item.Columns, item.Measures = existing.Columns, append([]domain.DatasetMeasure(nil), existing.Measures...)
		for _, measure := range existing.Measures {
			previous[measure.Name] = measure
		}
	}
	if write.Columns != nil {
		item.Columns = *write.Columns
	}
	if write.Measures != nil {
		item.Measures = *write.Measures
	}
	if len(item.Measures) == 0 {
		return nil
	}
	written, err := s.datasetDialect(ctx, item)
	if err != nil {
		return err
	}
	compiled := &resolver{engine: written.Name, scope: &scopeSet{bound: map[string]*domain.Dataset{item.Slug: item}}}
	columnOnly := *item
	columnOnly.Measures = nil
	compiled.scope.bound[item.Slug] = &columnOnly
	_, _, columns, _, fields := compiled.source(domain.Source{Dataset: item.Slug}, "", false)
	if len(fields) != 0 {
		return httpx.ValidationError(fields)
	}
	for i := range item.Measures {
		measure := &item.Measures[i]
		old, known := previous[measure.Name]
		if known && old.Expression == measure.Expression && (!measure.BindExpression || old.Bound != nil) {
			measure.Bound = old.Bound
			if measure.Bound == nil {
				continue
			}
		} else {
			if _, duplicate := columns[measure.Name]; duplicate {
				return invalidMeasure(measure.Name, fmt.Errorf("a dataset field already has this name"))
			}
			if len(measure.Expression) > 16*1024 {
				return invalidMeasure(measure.Name, fmt.Errorf("use an expression up to 16 KB"))
			}
			body, err := sqlparse.ParseDatasetExpression(measure.Expression, item)
			if err != nil {
				return invalidMeasure(measure.Name, err)
			}
			measure.Bound = &body
		}
		value, err := measureValue(written.Name, columns, "", *measure.Bound)
		if err != nil {
			return invalidMeasure(measure.Name, err)
		}
		if fields := queryplan.RewriteTimeExpression(value.plan, time.Now()); len(fields) != 0 {
			for _, message := range fields {
				return invalidMeasure(measure.Name, fmt.Errorf("%s", message))
			}
		}
		if _, fields := dialect.LowerExpression(value.plan, written); len(fields) != 0 {
			for _, message := range fields {
				return invalidMeasure(measure.Name, fmt.Errorf("%s", message))
			}
		}
		measure.BindExpression = true
	}
	return nil
}

func invalidMeasure(name string, err error) error {
	return httpx.ValidationError(map[string]string{"measures": fmt.Sprintf("%s: %s", name, err)})
}

func (s *DatasetService) datasetDialect(ctx context.Context, item *domain.Dataset) (dialect.Dialect, error) {
	if item.DataSourceID == "" {
		return dialect.Local(), nil
	}
	source, err := s.repo.GetDataSource(ctx, item.DataSourceID)
	if err != nil {
		return dialect.Dialect{}, err
	}
	written, ok := dialect.For(datasource.Engine(source.Engine))
	if !ok {
		return dialect.Dialect{}, httpx.NewError(422, "dialect_unknown", fmt.Sprintf("this build cannot write %s", source.Engine))
	}
	return written, nil
}
