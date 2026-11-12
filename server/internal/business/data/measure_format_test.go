package data

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

func TestMeasureFormatValidation(t *testing.T) {
	for _, raw := range []string{`{}`, `{"unit":"currency","currency":"USD","decimals":2,"fixedDecimals":true}`, `{"unit":"percent","scale":"ratio","sign":"always","direction":"increaseGood"}`} {
		if problem := checkMeasureFormat(json.RawMessage(raw)); problem != "" {
			t.Fatalf("valid format %s: %s", raw, problem)
		}
	}
	for _, raw := range []string{`null`, `[]`, `{"decimals":-1}`, `{"unit":"nope"}`, `{"unit":"number","numerator":"revenue"}`, `{"current":"now","baseline":"before"}`, `{"totals":"sum"}`, `{"scale":"ratio"}`, `{"fixedDecimals":1}`} {
		if checkMeasureFormat(json.RawMessage(raw)) == "" {
			t.Fatalf("accepted invalid display format %s", raw)
		}
	}
}

func TestMeasureFormatsTravelThroughSQLAndAliasesWithoutChangingSQL(t *testing.T) {
	datasets := fixture()
	format := json.RawMessage(`{"unit":"currency","currency":"USD","decimals":0}`)
	measure := &datasets["orders"].Measures[0]
	measure.Format = format
	text := "SELECT " + measure.Name + " AS shown FROM orders"
	parsed, err := sqlparse.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	question, err := sqlparse.ToQuestion(parsed, datasets)
	if err != nil {
		t.Fatal(err)
	}
	written, _ := dialect.For(datasource.PostgreSQL)
	s := &DatasetService{reach: func(_ context.Context, _ *domain.User, slug string) (*domain.Dataset, error) {
		return datasets[slug], nil
	}}
	compile := func(q *domain.Question) compiledQuestion {
		out, fields := s.compileQuestion(context.Background(), &domain.User{}, q, written, 1, newScope())
		if len(fields) != 0 {
			t.Fatalf("compile: %v", fields)
		}
		return out
	}
	withFormat := compile(question)
	if string(withFormat.outputs["shown"].format) != string(format) {
		t.Fatal("SQL alias lost measure format")
	}
	inner := *question
	outer := domain.Question{From: domain.Source{Query: &inner}, Select: []domain.Select{{Expr: column("shown"), Key: "renamed"}}}
	if string(compile(&outer).outputs["renamed"].format) != string(format) {
		t.Fatal("nested alias lost format")
	}
	derived := domain.Question{From: domain.Source{Query: &inner}, Select: []domain.Select{{Expr: binary(domain.OpMul, column("shown"), literal("number", "2")), Key: "changed"}}}
	if len(compile(&derived).outputs["changed"].format) != 0 {
		t.Fatal("arithmetic inherited source format")
	}
	measure.Format = nil
	withoutFormat := compile(question)
	if !reflect.DeepEqual(withFormat.asked, withoutFormat.asked) {
		t.Fatal("display metadata changed compiled SQL")
	}
}

func TestFormatsLeaveReturnedValuesAndCachedAnswerUntouched(t *testing.T) {
	answer := &domain.QueryResult{Columns: []string{"shown", "count"}, Rows: [][]any{{"0.125", int64(1100)}}, RowCount: 1}
	before, _ := json.Marshal(answer)
	out := answerFormats(answer, map[string]json.RawMessage{"shown": json.RawMessage(`{"unit":"percent","scale":"ratio"}`), "not_selected": json.RawMessage(`{"unit":"currency"}`)})
	after, _ := json.Marshal(answer)
	if string(before) != string(after) || !reflect.DeepEqual(out.Rows, answer.Rows) || !reflect.DeepEqual(out.Columns, answer.Columns) || out.RowCount != answer.RowCount {
		t.Fatal("formatting changed backend answer")
	}
	if len(out.Formats) != 1 || out.Formats["shown"] == nil {
		t.Fatal("returned format keys not bound to answer")
	}
}
