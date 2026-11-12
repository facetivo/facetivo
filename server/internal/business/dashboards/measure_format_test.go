package dashboards

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestPanelFormatsFollowOriginalMeasureWithoutChangingAnswer(t *testing.T) {
	format := json.RawMessage(`{"unit":"currency","currency":"USD","decimals":2}`)
	dataset := &domain.Dataset{Columns: []domain.DatasetColumn{{Name: "day"}}, Measures: []domain.DatasetMeasure{{Name: "cpi", Expression: "sum(spend)/sum(installs)", Format: format}}}
	question, _ := json.Marshal(domain.Question{Select: []domain.Select{
		{Expr: domain.Expr{Kind: domain.ExprColumn, Name: "day"}, Key: "date"},
		{Expr: domain.Expr{Kind: domain.ExprColumn, Name: "cpi"}, Key: "cost"},
		{Expr: domain.Expr{Kind: domain.ExprCall, Fn: "count", Args: []domain.Expr{{Kind: domain.ExprColumn, Name: "day"}}}, Key: "rows"},
	}})
	answer := &domain.QueryResult{SQL: "SELECT unchanged", Columns: []string{"date", "cost", "rows"}, Rows: [][]any{{"W1", "1.090909090909", 7}}, RowCount: 1}
	before, _ := json.Marshal(answer)
	result := panelDisplayAnswer(answer, domain.DashboardPanel{Question: question}, dataset)
	after, _ := json.Marshal(answer)
	if string(before) != string(after) || result.SQL != answer.SQL || !reflect.DeepEqual(result.Rows, answer.Rows) || result.RowCount != answer.RowCount {
		t.Fatal("display metadata changed original answer")
	}
	if len(result.Formats) != 1 || string(result.Formats["cost"]) != string(format) {
		t.Fatalf("measure alias format missing or leaked: %+v", result.Formats)
	}
}
