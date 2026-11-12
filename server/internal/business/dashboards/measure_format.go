package dashboards

import (
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// A panel expands measures into SQL before execution. Carry their display metadata separately,
// using the original selection identity, without touching the statement or returned values.
func panelDisplayAnswer(answer *domain.QueryResult, panel domain.DashboardPanel, dataset *domain.Dataset) *domain.QueryResult {
	out := *answer
	out.Formats = make(map[string]json.RawMessage, len(answer.Formats))
	for key, format := range answer.Formats {
		out.Formats[key] = format
	}
	var question domain.Question
	if json.Unmarshal(panel.Question, &question) != nil {
		return &out
	}
	for _, select_ := range question.Select {
		if select_.Expr.Kind != domain.ExprColumn {
			continue
		}
		if _, column := columnOf(dataset, select_.Expr.Name); column {
			continue
		}
		measure, found := measureOf(dataset, select_.Expr.Name)
		if !found || len(measure.Format) == 0 || string(measure.Format) == "{}" {
			continue
		}
		for _, returned := range answer.Columns {
			if returned == select_.Key {
				out.Formats[returned] = measure.Format
				break
			}
		}
	}
	return &out
}
