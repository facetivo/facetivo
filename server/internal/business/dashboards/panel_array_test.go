package dashboards

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestPanelExpandsArraysWithinItsSingleDataset(t *testing.T) {
	text := &domain.DatasetColumn{DataType: datasource.TypeText, Dimension: true, Filterable: true}
	decl := &domain.Dataset{ID: "orders", Slug: "orders", Kind: domain.DatasetVirtual, Statement: "SELECT 1",
		Columns: []domain.DatasetColumn{
			{Name: "items", DataType: datasource.TypeArray, Element: &domain.DatasetColumn{DataType: datasource.TypeStruct, Fields: []domain.DatasetColumn{
				{Name: "colors", DataType: datasource.TypeArray, Element: text},
				{Name: "private", DataType: datasource.TypeText},
			}}},
			{Name: "tags", DataType: datasource.TypeArray, Filterable: true, Element: text},
		}}
	panel := structuredPanelQuery{Dataset: decl.Slug, Question: json.RawMessage(`{
		"expandArrays": ["items", "items[].colors", "tags"],
		"select": [{"key":"color","expr":{"kind":"column","name":"items[].colors[]"}},
		           {"key":"n","expr":{"kind":"call","fn":"count","args":[]}}],
		"group": [1]
	}`), Filters: []domain.DashboardPanelFilter{
		{Field: "tags", Op: "has_element", Values: []string{"new"}},
		{Field: "items[].colors[]", Op: "eq", Values: []string{"blue"}},
	}}
	question, err := panelQuestion(panel, nil, decl)
	if err != nil {
		t.Fatal(err)
	}
	if len(question.Joins) != 3 || question.Joins[1].Source.Unnest.Args[0].From != question.Joins[0].As ||
		question.Select[0].Expr.From != question.Joins[1].As || question.Where[0].Fn != "array_contains" ||
		question.Where[1].Args[0].From != question.Joins[1].As {
		t.Fatalf("expected three expansions and distinct predicates for original rows and elements: %+v", question)
	}
	question.From.Dataset = decl.Slug
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.PostgreSQL, datasource.ClickHouse} {
		if sql, fields := testquery.Resolve(t, engine, map[string]*domain.Dataset{decl.Slug: decl}, question); sql == "" || len(fields) != 0 {
			t.Errorf("%s could not compile the panel: %v", engine, fields)
		}
	}
	for _, field := range []string{"items[].private", "items[].missing", "tags[].missing"} {
		panel.Filters = []domain.DashboardPanelFilter{{Field: field, Op: "eq", Values: []string{"x"}}}
		if _, err := panelQuestion(panel, nil, decl); err == nil {
			t.Errorf("accepted filter on %q", field)
		}
	}
	for _, paths := range []string{`"items[].colors"`, `"items", "items"`, `"items", "items[].private"`} {
		panel.Question = json.RawMessage(fmt.Sprintf(`{"expandArrays":[%s],"select":[{"key":"n","expr":{"kind":"call","fn":"count"}}]}`, paths))
		panel.Filters = nil
		if _, err := panelQuestion(panel, nil, decl); err == nil {
			t.Errorf("accepted unavailable or repeated expansions %s", paths)
		}
	}
}

func TestPanelCountsRowsAfterExpandingAnArrayWithoutElementSchema(t *testing.T) {
	decl := &domain.Dataset{ID: "orders", Slug: "orders", Kind: domain.DatasetPhysical, Table: "orders",
		Columns: []domain.DatasetColumn{{Name: "items", DataType: datasource.TypeArray}}}
	panel := structuredPanelQuery{Dataset: decl.Slug, Question: json.RawMessage(`{
		"expandArrays": ["items"],
		"select": [{"key":"n","expr":{"kind":"call","fn":"count","args":[]}}]
	}`)}
	question, err := panelQuestion(panel, nil, decl)
	if err != nil {
		t.Fatal(err)
	}
	question.From.Dataset = decl.Slug
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.Doris, datasource.PostgreSQL, datasource.ClickHouse} {
		if sql, fields := testquery.Resolve(t, engine, map[string]*domain.Dataset{decl.Slug: decl}, question); sql == "" || len(fields) != 0 {
			t.Errorf("%s could not compile the panel: %v", engine, fields)
		}
	}
	panel.Question = json.RawMessage(`{
		"expandArrays": ["items"],
		"select": [{"key":"item","expr":{"kind":"column","name":"items[]"}}]
	}`)
	question, err = panelQuestion(panel, nil, decl)
	if err != nil {
		t.Fatal(err)
	}
	question.From.Dataset = decl.Slug
	if sql, fields := testquery.Resolve(t, datasource.PostgreSQL, map[string]*domain.Dataset{decl.Slug: decl}, question); sql != "" || len(fields) == 0 {
		t.Fatal("accepted a value from an undeclared element")
	}
}
