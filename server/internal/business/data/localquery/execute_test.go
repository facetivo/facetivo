package localquery

import (
	"fmt"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"
	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// The frame tests name their own helpers: this package already has `column`, `number` and `text`
// for the compiler's fixtures, and a second meaning for the same word is how a test starts lying.

func frameFixture() *domain.Dataset {
	return &domain.Dataset{Slug: "code-map", Kind: domain.DatasetTable,
		Columns: []domain.DatasetColumn{
			{Name: "code", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "label", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "priority", DataType: datasource.TypeNumber, Dimension: true, Filterable: true, Aggregatable: true},
		},
		Rows: [][]any{
			{"a", "Active", 1.0},
			{"b", "Blocked", 2.0},
			{"c", "Pending", 3.0},
			{"d", "Blocked", nil},
		},
	}
}

func answerFrameQuestion(dataset *domain.Dataset, question domain.Question) ([]string, [][]any, error) {
	scope, fields := queryscope.Bind(&question, map[string]*domain.Dataset{dataset.Slug: dataset})
	if len(fields) != 0 {
		return nil, nil, fmt.Errorf("%v", fields)
	}
	plan, fields := compiler.Bind(&question, "local", scope.Datasets(), false)
	if len(fields) == 0 {
		fields = queryplan.RewriteTime(plan, time.Now())
	}
	if len(fields) != 0 {
		return nil, nil, fmt.Errorf("%v", fields)
	}
	if err := Validate(plan, dataset.ResultMode == domain.DatasetResultAggregate); err != nil {
		return nil, nil, err
	}
	return Execute(plan)
}

func frameColumnRef(name string) domain.Expr {
	return domain.Expr{Kind: domain.ExprColumn, Name: name}
}

func frameNumber(value string) domain.Expr {
	return domain.Expr{Kind: domain.ExprLiteral, Type: datasource.TypeNumber, Value: value}
}

// A question about rows the platform keeps is answered here: no statement, no engine.
func TestAFrameFiltersSortsAndLimits(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{
			{Expr: frameColumnRef("code"), Key: "code"},
			{Expr: frameColumnRef("label"), Key: "label"},
		},
		From:  domain.Source{Dataset: "code-map"},
		Where: []domain.Expr{{Kind: domain.ExprBinary, Op: domain.OpGte, Args: []domain.Expr{frameColumnRef("priority"), frameNumber("2")}}},
		Order: []domain.Sort{{Expr: frameColumnRef("code"), Desc: true}},
		Limit: 1,
	}
	columns, rows, err := answerFrameQuestion(frameFixture(), question)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(columns) != 2 || columns[0] != "code" {
		t.Fatalf("columns = %v", columns)
	}
	// c (3) and b (2) pass the filter; descending and one row keeps c.
	if len(rows) != 1 || rows[0][0] != "c" {
		t.Fatalf("rows = %v", rows)
	}
}

// An absent value is not a number: `d` has none, so a filter on priority drops it rather than
// treating the gap as zero.
func TestAFrameDropsRowsWithNoValue(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{{Expr: frameColumnRef("code"), Key: "code"}},
		From:   domain.Source{Dataset: "code-map"},
		Where:  []domain.Expr{{Kind: domain.ExprBinary, Op: domain.OpLte, Args: []domain.Expr{frameColumnRef("priority"), frameNumber("10")}}},
	}
	_, rows, err := answerFrameQuestion(frameFixture(), question)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	for _, row := range rows {
		if row[0] == "d" {
			t.Fatalf("a row with no value passed a comparison: %v", rows)
		}
	}
}

// `count(*)` is allowed: it counts rows and reads none of them, which every engine counts the same
// way. It is the one collapse that cannot disagree.
func TestAFrameCountsRows(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{{Expr: domain.Expr{Kind: domain.ExprCall, Fn: "count"}, Key: "n"}},
		From:   domain.Source{Dataset: "code-map"},
	}
	names, rows, err := answerFrameQuestion(frameFixture(), question)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(names) != 1 || names[0] != "n" || len(rows) != 1 || rows[0][0] != 4.0 {
		t.Fatalf("count = %v %v", names, rows)
	}
}

// The count is of the rows the question kept, not of the table.
func TestAFrameCountsTheRowsItKept(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{{Expr: domain.Expr{Kind: domain.ExprCall, Fn: "count"}, Key: "n"}},
		From:   domain.Source{Dataset: "code-map"},
		Where:  []domain.Expr{{Kind: domain.ExprBinary, Op: domain.OpGte, Args: []domain.Expr{frameColumnRef("priority"), frameNumber("2")}}},
	}
	_, rows, err := answerFrameQuestion(frameFixture(), question)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if len(rows) != 1 || rows[0][0] != 2.0 {
		t.Fatalf("count = %v", rows)
	}
}

// Anything that looks inside a value is refused: a sum depends on how NULL and type are read, and a
// second reading of that is a second answer to the same question.
func TestAFrameRefusesAggregation(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{
			{Expr: frameColumnRef("label"), Key: "label"},
			{Expr: domain.Expr{Kind: domain.ExprCall, Fn: "sum", Args: []domain.Expr{frameColumnRef("priority")}}, Key: "total"},
		},
		From:  domain.Source{Dataset: "code-map"},
		Group: []int{1},
	}
	if _, _, err := answerFrameQuestion(frameFixture(), question); err == nil {
		t.Fatal("an aggregate was computed over rows the platform keeps")
	}
}

// A join is not answered here. Two tables put together are a plan an engine runs, and a question that
// reads only rows the platform keeps has no engine to run it: that is refused in as many words rather
// than answered by a second mechanism.
func TestAFrameRefusesAJoin(t *testing.T) {
	question := domain.Question{
		Select: []domain.Select{{Expr: frameColumnRef("code"), Key: "code"}},
		From:   domain.Source{Dataset: "code-map", As: "m"},
		Joins: []domain.Join{{
			Source: domain.Source{Dataset: "code-owner"},
			As:     "o",
			On: domain.Expr{Kind: domain.ExprBinary, Op: domain.OpEq, Args: []domain.Expr{
				frameColumnRef("code"),
				frameColumnRef("code"),
			}},
		}},
	}
	if _, _, err := answerFrameQuestion(frameFixture(), question); err == nil {
		t.Fatal("a join was answered over rows the platform keeps")
	}
}

// A nested question is its own question: it is not read inside this one.
func TestAFrameRefusesANestedQuestion(t *testing.T) {
	nested := &domain.Question{
		Select: []domain.Select{{Expr: frameColumnRef("code"), Key: "code"}},
		From:   domain.Source{Dataset: "code-map"},
	}
	question := domain.Question{
		Select: []domain.Select{{Expr: frameColumnRef("code"), Key: "code"}},
		From:   domain.Source{Query: nested},
	}
	if _, _, err := answerFrameQuestion(frameFixture(), question); err == nil {
		t.Fatal("a nested question was answered here")
	}
}

func TestFrameExecutesBoundAliasesAndRewrittenTimeFilters(t *testing.T) {
	dataset := &domain.Dataset{
		Slug: "dates", Kind: domain.DatasetTable,
		Columns: []domain.DatasetColumn{{
			Name: "part", DataType: datasource.TypeText, Dimension: true, Filterable: true, Temporal: true,
			Format: []byte(`{"layout":"20060102","tz":"UTC"}`),
		}},
		Rows: [][]any{{"20261201"}, {"20261202"}, {nil}},
	}
	part := domain.Expr{Kind: domain.ExprColumn, From: "d", Name: "part"}
	boundaries := domain.Expr{Kind: domain.ExprList, Args: []domain.Expr{
		{Kind: domain.ExprLiteral, Type: datasource.TypeDate, Value: "2026-12-02"},
	}}
	q := domain.Question{
		From:   domain.Source{Dataset: "dates", As: "d"},
		Select: []domain.Select{{Key: "day", Expr: part}},
		Where:  []domain.Expr{{Kind: domain.ExprBinary, Op: domain.OpIn, Args: []domain.Expr{part, boundaries}}},
	}
	names, rows, err := answerFrameQuestion(dataset, q)
	if err != nil || len(names) != 1 || names[0] != "day" || len(rows) != 1 || rows[0][0] != "20261202" {
		t.Fatalf("bound local result = %v %v %v", names, rows, err)
	}
}

func TestLocalTimeRangeUsesTheSameBoundariesForLiteralsAndCasts(t *testing.T) {
	dataset := &domain.Dataset{
		Slug: "events", Kind: domain.DatasetTable,
		Columns: []domain.DatasetColumn{{
			Name: "part", DataType: datasource.TypeText, Dimension: true, Filterable: true, Temporal: true,
			Format: []byte(`{"kind":"layout","layout":"2006010215","tz":"Asia/Shanghai"}`),
		}},
		Rows: [][]any{{"2026063023"}, {"2026070100"}, {"2026070101"}, {nil}},
	}
	for _, predicate := range []string{
		"part >= DATE '2026-07-01' AND part < TIMESTAMP '2026-06-30 17:00:00+00:00'",
		"part >= CAST('2026-07-01' AS DATE) AND part < CAST('2026-07-01 01:00:00' AS TIMESTAMP)",
	} {
		ast, err := sqlparse.Parse("SELECT part FROM events WHERE " + predicate)
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestion(ast, map[string]*domain.Dataset{dataset.Slug: dataset})
		if err != nil {
			t.Fatal(err)
		}
		_, rows, err := answerFrameQuestion(dataset, *q)
		if err != nil || len(rows) != 1 || rows[0][0] != "2026070100" {
			t.Fatalf("%s: got %v, %v", predicate, rows, err)
		}
	}
}

func TestLocalTemporalComparisonsKeepOffsetsAndPrecision(t *testing.T) {
	dataset := &domain.Dataset{
		Slug: "events", Kind: domain.DatasetTable,
		Columns: []domain.DatasetColumn{
			{Name: "recorded", DataType: datasource.TypeInstant, Dimension: true, Filterable: true, Temporal: true},
			{Name: "clock", DataType: datasource.TypeTime, Dimension: true, Filterable: true, Temporal: true},
			{Name: "label", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
		Rows: [][]any{
			{"2026-06-30T16:00:00.001Z", "00:00:00.001", "b"},
			{"2026-07-01T00:00:00+08:00", "00:00:00.000", "a"},
			{nil, nil, "c"},
		},
	}
	// Structured panel filters can carry a connection-local timestamp.
	condition := domain.Expr{Kind: domain.ExprBinary, Op: domain.OpEq, Args: []domain.Expr{
		frameColumnRef("recorded"),
		{Kind: domain.ExprLiteral, Type: datasource.TypeInstant, Value: "2026-06-30 16:00:00"},
	}}
	_, matches, err := answerFrameQuestion(dataset, domain.Question{
		From: domain.Source{Dataset: dataset.Slug}, Where: []domain.Expr{condition},
		Select: []domain.Select{{Expr: frameColumnRef("label"), Key: "label"}},
	})
	if err != nil || len(matches) != 1 || matches[0][0] != "a" {
		t.Fatalf("panel timestamp: got %v, %v", matches, err)
	}
	for _, c := range []struct {
		predicate, want string
	}{
		{"recorded = TIMESTAMP '2026-06-30 16:00:00+00:00'", "a"},
		{"recorded IN (CAST('2026-06-30 16:00:00+00:00' AS TIMESTAMP))", "a"},
		{"recorded > TIMESTAMP '2026-07-01 00:00:00+08:00'", "b"},
		{"clock = CAST(TIMESTAMP '2026-07-01 00:00:00' AS TIME)", "a"},
		{"TIME '00:00:00.000' = TIME '00:00:00'", "abc"},
		{"TIMESTAMP '2026-07-01 00:00:00.001+08:00' > TIMESTAMP '2026-06-30 16:00:00+00:00'", "abc"},
		{"TIMESTAMP '2026-07-01 00:00:00' = TIMESTAMP '2026-07-01 00:00:00.000'", "abc"},
		{"'00:00:00.000' = '00:00:00'", ""},
	} {
		ast, err := sqlparse.Parse("SELECT label, recorded FROM events WHERE " + c.predicate + " ORDER BY recorded NULLS LAST")
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestion(ast, map[string]*domain.Dataset{dataset.Slug: dataset})
		if err != nil {
			t.Fatal(err)
		}
		_, rows, err := answerFrameQuestion(dataset, *q)
		var got string
		for _, row := range rows {
			got += row[0].(string)
		}
		if err != nil || got != c.want {
			t.Fatalf("%s: got %v, %v, want %q", c.predicate, rows, err, c.want)
		}
	}
}
