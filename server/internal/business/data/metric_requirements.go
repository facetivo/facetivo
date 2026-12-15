package data

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

const metricConstraintCode = "metric_constraint_unsatisfied"

type metricViolation struct {
	Metric     string   `json:"metric"`
	Dataset    string   `json:"dataset"`
	Alias      string   `json:"alias,omitempty"`
	Mode       string   `json:"mode"`
	Conditions []string `json:"conditions"`
	Reason     string   `json:"reason"`
	Issue      string   `json:"issue,omitempty"`
	Line       int      `json:"line,omitempty"`
	Column     int      `json:"column,omitempty"`
}

func (v metricViolation) message() string {
	prefix := ""
	if v.Alias != "" {
		prefix = v.Alias + "."
	}
	names := make([]string, len(v.Conditions))
	for i, name := range v.Conditions {
		names[i] = prefix + "@" + name
	}
	join := " AND "
	if v.Mode == "any" {
		join = " OR "
	}
	where := ""
	if v.Line != 0 {
		where = fmt.Sprintf("Line %d, column %d. ", v.Line, v.Column)
	}
	problem := "Use the named condition in WHERE."
	switch v.Issue {
	case "or":
		problem = "This OR can include rows outside the required conditions. Apply them to every branch."
	case "negated":
		problem = "NOT does not apply the required condition. Use a positive reference in WHERE."
	case "predicate":
		problem = "This reference does not filter all input rows. Use it directly in WHERE."
	}
	if v.Line == 0 {
		problem = "Add the required names to definitionFilters on the panel question or its group."
	}
	return fmt.Sprintf("%s%s@%s requires (%s) on %s. %s", where, prefix, v.Metric, strings.Join(names, join), v.Dataset, problem)
}

// Both Ask paths call this after binding the predicates in one SELECT and before
// a result cache lookup. Only row predicates can establish the population.
// HAVING, an aggregate's FILTER, a CASE arm and a LEFT JOIN's ON cannot.
func (s *DatasetService) checkMetricRequirements(ctx context.Context, scope definitions.Scope, uses []sqlparse.DefinitionUse, covers func(alias string, names []string) sqlparse.ConditionCoverage) error {
	var violations []metricViolation
	seen := map[[3]string]bool{}
	for _, use := range uses {
		key := [3]string{use.Dataset.ID, use.Alias, use.Name}
		if seen[key] {
			continue
		}
		seen[key] = true
		metric, err := s.currentDataDefinition(ctx, scope, use.Dataset.ID, use.Name)
		if err != nil {
			return err
		}
		if metric.Requires == nil {
			continue
		}
		rule := metric.Requires
		v := metricViolation{Metric: use.Name, Dataset: use.Dataset.Slug, Alias: use.Alias,
			Mode: rule.Mode, Line: use.At.Line, Column: use.At.Column}
		var failure sqlparse.ConditionCoverage
		if rule.Mode == "any" {
			failure = covers(use.Alias, rule.Conditions)
			if failure.Required {
				continue
			}
			v.Conditions = rule.Conditions
		} else {
			for _, name := range rule.Conditions {
				if coverage := covers(use.Alias, []string{name}); !coverage.Required {
					v.Conditions = append(v.Conditions, name)
					if failure.Issue == "" {
						failure = coverage
					}
				}
			}
			if len(v.Conditions) == 0 {
				continue
			}
		}
		if failure.Issue == "" {
			// A reference inside CASE, HAVING, a projection or a LEFT JOIN
			// mentions the condition without applying it to the input.
			for _, ref := range uses {
				if ref.Dataset.ID == use.Dataset.ID && ref.Alias == use.Alias && slices.Contains(v.Conditions, ref.Name) {
					failure = sqlparse.ConditionCoverage{At: ref.At, Issue: "predicate"}
					break
				}
			}
		}
		v.Reason = "missing"
		if failure.Issue != "" {
			v.Reason, v.Issue = "widened", failure.Issue
			v.Line, v.Column = failure.At.Line, failure.At.Column
		}
		violations = append(violations, v)
	}
	if len(violations) == 0 {
		return nil
	}
	messages := make([]string, len(violations))
	for i, v := range violations {
		messages[i] = v.message()
	}
	return &httpx.Error{Status: http.StatusUnprocessableEntity, Code: metricConstraintCode,
		Message: strings.Join(messages, " "), Details: map[string]any{"violations": violations}}
}
