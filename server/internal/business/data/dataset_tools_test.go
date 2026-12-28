package data

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"

	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/data/sources"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// The dataset tools are the semantic layer's only door from a conversation, so three things have to
// hold: the right ones are offered, none of them is offered before its arguments have been read,
// and what the ask tool's schema says a question may contain is the same vocabulary the resolver
// accepts. The last one is the one that would rot silently.
//
// `dataset_reference` sits beside `dataset_describe`: one says what may be asked, the other what
// the rows are stored as, and neither grants anything.

func datasetTools(t *testing.T) []tooling.Tool {
	t.Helper()
	return DatasetTools(NewDatasets(nil, nil, nil, nil)).Tools()
}

func TestDatasetToolsAreTheThreeSteps(t *testing.T) {
	names := make([]string, 0, 4)
	for _, tool := range datasetTools(t) {
		names = append(names, tool.Name())
	}
	if got := strings.Join(names, ","); got != "dataset_list,dataset_describe,dataset_reference,dataset_ask" {
		t.Errorf("tools = %s", got)
	}
}

func TestDatasetToolsAreNotOfferedBeforeTheyAreRead(t *testing.T) {
	// A domain tool that appeared in the first request would be a domain putting itself in the
	// prompt, which is the privilege the boundary exists to keep.
	registry := testRegistry(t)
	for _, tool := range datasetTools(t) {
		if registry.Visible(tool.Name(), nil) {
			t.Errorf("%s is callable before anything has been read", tool.Name())
		}
	}
	for _, tool := range datasetTools(t) {
		read := map[string]domain.ToolDisclosure{tool.Name(): {First: 1, Last: 1}}
		if !registry.Visible(tool.Name(), read) {
			t.Errorf("%s is still not callable after being read", tool.Name())
		}
	}
}

func TestDatasetQueryInstructionsReachTheAgent(t *testing.T) {
	registry := testRegistry(t).For([]string{"dataset_describe", "dataset_ask"}, false)
	instructions := strings.Join(registry.Instructions(), "\n")
	for _, text := range []string{
		"dataDefinitions", "@name", "o.@name", "o.revenue", "single-source CTE",
		"CROSS JOIN UNNEST(o.tags) AS i(tag)", "2 items and 3 payments produce 6 rows",
		"count(distinct i.item.sku)", "```chart\n",
	} {
		if !strings.Contains(instructions, text) {
			t.Errorf("dataset instructions are missing %q", text)
		}
	}
	descriptions := map[string]string{}
	for _, tool := range registry.Catalogue() {
		descriptions[tool.Name] = tool.Description
	}
	for _, text := range []string{"@name", "o.@name", "o.revenue", "single-source CTE", "CROSS JOIN UNNEST(o.items) AS i(item)"} {
		if !strings.Contains(descriptions["dataset_ask"], text) {
			t.Errorf("dataset_ask description is missing %q", text)
		}
	}
	if strings.Contains(instructions, "@name#") || strings.Contains(descriptions["dataset_ask"], "@name#") {
		t.Error("the agent must reference current data definitions by name")
	}
	for _, text := range []string{"dataDefinitions", "Published array fields support row expansion"} {
		if !strings.Contains(descriptions["dataset_describe"], text) {
			t.Errorf("dataset_describe description is missing %q", text)
		}
	}
}

// TestTheAskSchemaAsksForAStatement pins the one input a statement needs. The vocabulary a tree was
// written against belongs to the parser now, so there is no second list here to drift from.
func TestTheAskSchemaAsksForAStatement(t *testing.T) {
	var ask tooling.Tool
	for _, tool := range datasetTools(t) {
		if tool.Name() == "dataset_ask" {
			ask = tool
		}
	}
	if ask == nil {
		t.Fatal("dataset_ask is not offered")
	}
	required, _ := ask.Schema()["required"].([]string)
	sort.Strings(required)
	if got := strings.Join(required, ","); got != "sql" {
		t.Errorf("required = %s", got)
	}
	properties, _ := ask.Schema()["properties"].(map[string]any)
	sql, _ := properties["sql"].(map[string]any)
	if sql["description"] != "One SELECT over published datasets, in the platform's SQL." {
		t.Errorf("SQL instruction missing from the tool schema: %v", sql)
	}
	domain, _ := properties["domainId"].(map[string]any)
	if domain["type"] != "string" {
		t.Errorf("the tool must accept a preselected domain: %v", domain)
	}
}

// TestADatasetIsDescribedByWhatItIsFor checks the words the describe tool hands a model: they are
// the words a question uses, not the column names a dataset happens to store. A description is
// authored per language and a model reads one, so the shape carries the default language's — or
// the only one written, when the default has nothing.
// TestAListedDatasetSaysNothingAboutWhereItLives keeps the list to what picking one takes. A kind or
// a connection in it is a field a question has no use for, and the one place it can go is `from`,
// where it is refused — so the summary is where it must not be offered.
func TestAListedDatasetSaysNothingAboutWhereItLives(t *testing.T) {
	brief := briefOf(domain.DatasetSummary{
		Slug: "orders", Name: "Orders", Description: "One row per order.",
		Kind: domain.DatasetPhysical, DataSource: "warehouse",
		ColumnCount: 12, MeasureCount: 3,
	})
	shape := reflect.TypeOf(brief)
	for index := 0; index < shape.NumField(); index++ {
		field := shape.Field(index)
		if name := field.Tag.Get("json"); strings.HasPrefix(name, "kind") ||
			strings.HasPrefix(name, "dataSource") {
			t.Fatalf("a brief carries %s", name)
		}
	}
	if brief.Slug != "orders" || brief.ColumnCount != 12 || brief.MeasureCount != 3 {
		t.Errorf("brief = %+v", brief)
	}
}

func TestADatasetIsDescribedByWhatItIsFor(t *testing.T) {
	item := &domain.Dataset{
		Slug: "orders", Name: "Orders", Description: "One row per order.",
		DefaultLocale: "en",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: "number", Filterable: true, Aggregatable: true},
			{Name: "day", DataType: "text", Temporal: true, Dimension: true,
				Description: map[string]string{"en": "the order date", "zh": "\u4e0b\u5355\u65e5\u671f"}},
		},
		Measures: []domain.DatasetMeasure{{Name: "revenue",
			Description: map[string]string{"zh": "\u91d1\u989d\u5408\u8ba1"}}},
	}
	shape := shapeOf(item)

	if len(shape.Columns) != 2 || len(shape.Measures) != 1 {
		t.Fatalf("shape = %+v", shape)
	}
	amount := shape.Columns[0]
	if amount.Show || !amount.Filter || !amount.Aggregate || amount.Time {
		t.Errorf("amount = %+v, want filter+aggregate and nothing else", amount)
	}
	day := shape.Columns[1]
	if !day.Show || day.Filter || !day.Time || day.Description != "the order date" {
		t.Errorf("day = %+v, want shown and timeable, with the default language's description", day)
	}
	// Written in Chinese only: a model still gets the sentence rather than an empty field.
	if shape.Measures[0].Name != "revenue" || shape.Measures[0].Description != "\u91d1\u989d\u5408\u8ba1" {
		t.Errorf("measures = %+v", shape.Measures[0])
	}
}

// TestAColumnIsDescribedWithItsDisplayName checks the half of a description that is not about what
// a column may do: what it is called. A question is written with the name; a table is read under
// the label, and both travel together because a reader needs both.
func TestAColumnIsDescribedWithItsDisplayName(t *testing.T) {
	shape := shapeOf(&domain.Dataset{
		Slug: "orders", Name: "Orders", DefaultLocale: "zh",
		Columns: []domain.DatasetColumn{
			{Name: "amount", DataType: "number", Labels: map[string]string{"zh": "\u91d1\u989d"}},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "revenue", Labels: map[string]string{"en": "Revenue", "zh": "\u6536\u5165"}},
		},
	})

	if shape.DefaultLocale != "zh" {
		t.Errorf("defaultLocale = %q, want the language its labels are written in", shape.DefaultLocale)
	}
	if got := shape.Columns[0].Labels["zh"]; got != "\u91d1\u989d" {
		t.Errorf("column labels = %v", shape.Columns[0].Labels)
	}
	if got := shape.Measures[0].Labels["en"]; got != "Revenue" {
		t.Errorf("measure labels = %v", shape.Measures[0].Labels)
	}
}

// The schema is derived from the type, so the only thing to check is that the derivation reaches the
// parts a question is written in — a recursively shaped node is written as a plain object, and a
// model that cannot see inside it has to be told by the description instead.
func TestTheNestedQuestionIsAtLeastAnObject(t *testing.T) {
	nested := tooling.InputSchema(reflect.TypeOf(domain.Question{}))
	node := nested
	for _, step := range []string{"properties", "joins", "items", "properties", "source", "properties", "query"} {
		object, ok := node[step].(map[string]any)
		if !ok {
			t.Fatalf("%q is missing from the join's source", step)
		}
		node = object
	}
	if node["type"] != "object" {
		t.Errorf("a nested question is described as %v", node["type"])
	}
	if node["description"] == "" || node["description"] == nil {
		t.Error("a nested question carries no description, so nothing says it is the same shape")
	}
}

func TestDatasetDescriptionHasNoFunctionRegistry(t *testing.T) {
	shape := reflect.TypeOf(shapeOf(&domain.Dataset{}))
	for i := 0; i < shape.NumField(); i++ {
		if shape.Field(i).Tag.Get("json") == "functions" {
			t.Fatal("dataset_describe must not expose a function property registry")
		}
	}
	for _, name := range []string{"sum", "avg", "min", "max", "percentile", "count", "substr", "upper", "lower", "trim", "length", "concat", "coalesce", "abs", "round", "bitmap_union", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor", "bitmap_count", "bitmap_contains", "hll_union", "hll_cardinality", "array_contains"} {
		if !strings.Contains(datasetInstructions, name+"(") {
			t.Errorf("signature documentation missing %s", name)
		}
	}
	if !strings.Contains(datasetInstructions, "count(distinct value)") || strings.Contains(datasetInstructions, "count_distinct") {
		t.Error("the instructions must expose COUNT(DISTINCT value) as the distinct count syntax")
	}
}

// The grammar is the only thing a model reads before writing a statement, so what it says is
// refused has to be what the reader refuses. `with` is read now; the instructions have to say so,
// or every model keeps writing the step out three times.
func TestInstructionsSayAWithClauseIsRead(t *testing.T) {
	if strings.Contains(datasetInstructions, "Not read: with") {
		t.Fatal("the instructions still refuse `with`")
	}
	if !strings.Contains(datasetInstructions, "with paid as (") {
		t.Fatal("the instructions do not show a `with` clause being read")
	}
	for _, refused := range []string{"recursive", "materialized"} {
		if !strings.Contains(datasetInstructions, refused) {
			t.Errorf("the instructions do not name %q among what a `with` may not carry", refused)
		}
	}
}

// A grain is how a statement says "by the day", so the instructions have to name the function that
// sets one; nothing else in the grammar can.
func TestInstructionsSayATimeColumnIsReadAtAGrain(t *testing.T) {
	if !strings.Contains(datasetInstructions, "date_trunc('day'") {
		t.Fatal("the instructions do not show a column read at a grain")
	}
	for _, grain := range []string{"second", "minute", "hour", "day", "week", "month", "quarter", "year"} {
		if !strings.Contains(datasetInstructions, grain) {
			t.Errorf("the instructions do not name the %s grain", grain)
		}
	}
}

func TestQuestionSchemaDoesNotOfferExpressionSubqueries(t *testing.T) {
	for _, branch := range (domain.Expr{}).SchemaDef()["oneOf"].([]any) {
		properties := branch.(map[string]any)["properties"].(map[string]any)
		kind := properties["kind"].(map[string]any)["const"]
		if kind == domain.ExprExists {
			t.Fatal("schema must not offer unsupported exists")
		}
		if kind == domain.ExprCase && properties["whens"] == nil {
			t.Fatal("CASE schema must expose whens, not args")
		}
		if kind == domain.ExprColumn && properties["from"] == nil {
			t.Fatal("column schema must allow a source alias")
		}
	}
}

func TestDatasetToolsShareRuntimeGroupScope(t *testing.T) {
	for _, groupID := range []string{"", "team"} {
		for _, slug := range []string{"orders", "personal_orders"} {
			t.Run(groupID+"/"+slug, func(t *testing.T) {
				s, state := newDatasetGroupService(t)
				actor := &domain.User{ID: "reader", Role: domain.RoleMember}
				ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, GroupID: groupID})
				listed, err := NewDatasetListTool(s).Invoke(ctx, json.RawMessage(`{}`))
				if err != nil {
					t.Fatal(err)
				}
				wantSlug := "orders"
				if groupID == "" {
					wantSlug = "personal_orders"
				}
				briefs := listed.(map[string]any)["datasets"].([]datasetBrief)
				if len(briefs) != 1 || briefs[0].Slug != wantSlug {
					t.Fatalf("list did not respect the current scope: %+v", briefs)
				}
				allowed := slug == wantSlug
				described, err := NewDatasetDescribeTool(s).Invoke(ctx, json.RawMessage(`{"dataset":"`+slug+`"}`))
				if allowed {
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(described, shapeOf(state.items[slug])) {
						t.Fatalf("describe must reuse Shape fields: %+v", described)
					}
				} else {
					requireDatasetGroupForbidden(t, err)
				}
				asked, err := NewDatasetAskTool(s).Invoke(ctx, json.RawMessage(`{"sql":"select id from `+slug+`"}`))
				if allowed {
					if err != nil {
						t.Fatal(err)
					}
					if answer, ok := asked.(*domain.QueryResult); !ok || !answer.Cached {
						t.Fatalf("authorized access must bind before reading the test cache: %+v", asked)
					}
				} else {
					requireDatasetGroupForbidden(t, err)
				}
				wantMembers := 0
				if groupID != "" {
					wantMembers = 3
				}
				if state.reads["member:team:reader"] != wantMembers || state.reads["list:"+groupID] != 1 {
					t.Fatalf("each tool call must recheck the current group: %v", state.reads)
				}
				id := state.items[slug].ID
				if state.reads["dataset:"+id] != 2 || state.reads["grant:"+id+":"+groupID] != 2 {
					t.Fatalf("describe/ask must each load and authorize once without reverting to personal scope: %v", state.reads)
				}
				wantCache := 0
				if allowed {
					wantCache = 1
				}
				if state.reads["cache"] != wantCache {
					t.Fatalf("refusal must precede cache reads: %v", state.reads)
				}
			})
		}
	}
}

func TestDatasetToolsApplyDomainAccessAndGroupAdmission(t *testing.T) {
	s, state := newDatasetGroupService(t)
	state.domainGrants[testquery.DomainID+":team"] = true
	state.admission["team"] = map[string]bool{"orders-id": true}
	actor := &domain.User{ID: "reader", Role: domain.RoleMember}
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, GroupID: "team"})
	list := NewDatasetListTool(s)
	ask := NewDatasetAskTool(s)
	statement := json.RawMessage(`{"sql":"select id from personal_orders"}`)
	assertListed := func(want bool) {
		t.Helper()
		result, err := list.Invoke(ctx, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, item := range result.(map[string]any)["datasets"].([]datasetBrief) {
			found = found || item.Slug == "personal_orders"
		}
		if found != want {
			t.Fatalf("domain dataset listed = %v, want %v", found, want)
		}
	}
	assertListed(false)
	_, err := ask.Invoke(ctx, statement)
	requireDatasetGroupForbidden(t, err)

	state.admission["team"][testquery.DomainID] = true
	assertListed(true)
	if _, err := ask.Invoke(ctx, statement); err != nil {
		t.Fatal(err)
	}

	delete(state.domainGrants, testquery.DomainID+":team")
	assertListed(false)
	_, err = ask.Invoke(ctx, statement)
	requireDatasetGroupForbidden(t, err)
	if _, err := s.AskSQL(context.Background(), actor, "", "select id from personal_orders"); err != nil {
		t.Fatalf("personal Access must remain independent: %v", err)
	}
}

func TestDatasetGroupScopeRejectsNonmembersBeforeDatasetAccess(t *testing.T) {
	for _, role := range []domain.Role{domain.RoleMember, domain.RoleAdmin, domain.Role("query-manager")} {
		t.Run(string(role), func(t *testing.T) {
			s, state := newDatasetGroupService(t)
			delete(state.members, "team:reader")
			// Ownership, admin status or unrestricted datasets do not grant group membership.
			state.items["orders"].CreatedBy = "reader"
			state.items["orders"].Restricted = false
			actor := &domain.User{ID: "reader", Role: role}
			ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, GroupID: "team"})
			for _, call := range []struct {
				tool tooling.Tool
				args string
			}{
				{NewDatasetListTool(s), `{}`},
				{NewDatasetDescribeTool(s), `{"dataset":"orders"}`},
				{NewDatasetAskTool(s), `{"sql":"select id from orders"}`},
			} {
				_, err := call.tool.Invoke(ctx, json.RawMessage(call.args))
				requireDatasetGroupForbidden(t, err)
			}
			_, err := s.Shape(context.Background(), actor, "orders", "team")
			requireDatasetGroupForbidden(t, err)
			_, err = s.AskSQL(context.Background(), actor, "team", "select id from orders")
			requireDatasetGroupForbidden(t, err)
			if !reflect.DeepEqual(state.reads, map[string]int{"member:team:reader": 5}) {
				t.Fatalf("nonmembers must be refused before list, declaration, capability or cache reads: %v", state.reads)
			}
		})
	}
}

func TestDatasetGroupScopeRechecksMembershipAndGrantsBeforeCache(t *testing.T) {
	for _, revoke := range []string{"membership", "grant"} {
		t.Run(revoke, func(t *testing.T) {
			s, state := newDatasetGroupService(t)
			actor := &domain.User{ID: "reader", Role: domain.RoleMember}
			ctx := context.Background()
			if _, err := s.AskSQL(ctx, actor, "team", "select id from orders"); err != nil {
				t.Fatal(err)
			}
			if revoke == "membership" {
				delete(state.members, "team:reader")
			} else {
				delete(state.groupGrants, "orders-id:team")
			}
			_, err := s.AskSQL(ctx, actor, "team", "select id from orders")
			requireDatasetGroupForbidden(t, err)
			if state.reads["member:team:reader"] != 2 || state.reads["cache"] != 1 {
				t.Fatalf("existing cache must not skip reauthorization: %v", state.reads)
			}
		})
	}
}

func TestDatasetAskChecksShardKeysBeforeReadingCache(t *testing.T) {
	s, state := newDatasetGroupService(t)
	item := state.items["orders"]
	item.ShardKeys = []string{"id", "order_month"}
	item.ShardRoute = &domain.DatasetShardRoute{Engine: "postgresql"}
	item.Columns = append(item.Columns, domain.DatasetColumn{Name: "order_month", DataType: "text", Filterable: true})
	actor := &domain.User{ID: "reader", Role: domain.RoleMember}
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, GroupID: "team"})
	shape, err := s.Shape(ctx, actor, "orders", "team")
	if err != nil || !reflect.DeepEqual(shape.ShardKeys, item.ShardKeys) {
		t.Fatalf("shard keys missing from description: %v, %v", shape.ShardKeys, err)
	}
	tool := NewDatasetAskTool(s)
	_, err = tool.Invoke(ctx, json.RawMessage(`{"sql":"SELECT id FROM orders WHERE id = 1"}`))
	var validation *httpx.Error
	if !errors.As(err, &validation) || !strings.Contains(validation.Fields["where"], "order_month") || state.reads["cache"] != 0 {
		t.Fatalf("missing shard key must be reported before cache or execution: %v, %v", err, state.reads)
	}
}

func TestAskSQLGroupScopeCoversEveryJoinAndNestedSource(t *testing.T) {
	statements := []string{
		`select a.id from orders a join accounts b on a.id = b.id join regions c on b.id = c.id`,
		`select a.id from (select * from orders) a join (select * from accounts) b on a.id = b.id join regions c on b.id = c.id`,
		`select a.id from orders a join accounts b on a.id = b.id join orders c on b.id = c.id join regions d on c.id = d.id`,
	}
	for _, text := range statements {
		for _, denied := range []string{"", "orders", "accounts", "regions"} {
			t.Run(text+"/deny="+denied, func(t *testing.T) {
				s, state := newDatasetGroupService(t)
				for _, slug := range []string{"accounts", "regions"} {
					item := *state.items["orders"]
					item.ID, item.Slug = slug+"-id", slug
					state.items[slug] = &item
					state.groupGrants[item.ID+":team"] = true
				}
				if denied != "" {
					id := state.items[denied].ID
					delete(state.groupGrants, id+":team")
					state.personalGrants[id+":reader"] = true
				}
				_, err := s.AskSQLInDomain(context.Background(), &domain.User{ID: "reader"}, "team", testquery.DomainID, text)
				if denied != "" {
					requireDatasetGroupForbidden(t, err)
					if state.reads["cache"] != 0 {
						t.Fatal("refusing any JOIN source must prevent cache reads")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					for _, slug := range []string{"orders", "accounts", "regions"} {
						id := state.items[slug].ID
						if state.reads["dataset:"+id] != 1 || state.reads["grant:"+id+":team"] != 1 || state.reads["grant:"+id+":"] != 0 {
							t.Fatalf("all FROM/JOIN sources must bind once in the same group: %v", state.reads)
						}
					}
				}
				if state.reads["member:team:reader"] != 1 {
					t.Fatalf("each group query must check membership: %v", state.reads)
				}
			})
		}
	}
}

func TestDatasetAskToolRequiresExplicitDomainForMultipleDatasets(t *testing.T) {
	s, state := newDatasetGroupService(t)
	accounts := *state.items["orders"]
	accounts.ID, accounts.Slug = "accounts-id", "accounts"
	state.items[accounts.Slug] = &accounts
	state.groupGrants[accounts.ID+":team"] = true
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: &domain.User{ID: "reader"}, GroupID: "team"})
	tool := NewDatasetAskTool(s)
	input := askInput{SQL: "SELECT o.id FROM orders o JOIN accounts a ON o.id = a.id"}
	withoutDomain, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Invoke(ctx, withoutDomain); !strings.Contains(fmt.Sprint(err), "Select a data domain") {
		t.Fatalf("wanted domain selection error, got %v", err)
	}
	if state.reads["cache"] != 0 {
		t.Fatal("a missing domain must be refused before cache lookup")
	}
	input.DomainID = testquery.DomainID
	withDomain, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Invoke(ctx, withDomain); err != nil {
		t.Fatal(err)
	}
}

func TestAskSQLKeepsExplicitPersonalScope(t *testing.T) {
	s, state := newDatasetGroupService(t)
	actor := &domain.User{ID: "reader"}
	// One entry: what it is scoped to is the argument, and empty keeps personal scope.
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{Actor: actor, GroupID: "team"})
	if _, err := s.AskSQL(ctx, actor, "", "select id from personal_orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AskSQL(ctx, actor, "", "select id from personal_orders"); err != nil {
		t.Fatal(err)
	}
	_, err := s.AskSQL(ctx, actor, "", "select id from orders")
	requireDatasetGroupForbidden(t, err)
	if state.reads["member:team:reader"] != 0 || state.reads["grant:personal-orders-id:"] != 2 || state.reads["grant:orders-id:"] != 1 {
		t.Fatalf("AskSQL and empty groups must retain personal scope: %v", state.reads)
	}
}

func TestDatasetScopedEntriesRejectNilActor(t *testing.T) {
	s := NewDatasets(nil, nil, nil, nil)
	_, err := s.Shape(context.Background(), nil, "orders", "team")
	requireDatasetGroupForbidden(t, err)
	_, err = s.AskSQL(context.Background(), nil, "team", "select id from orders")
	requireDatasetGroupForbidden(t, err)
	_, err = s.AskSQL(context.Background(), nil, "", "select id from orders")
	requireDatasetGroupForbidden(t, err)
	for _, call := range []struct {
		tool tooling.Tool
		args string
	}{
		{NewDatasetListTool(s), `{}`},
		{NewDatasetDescribeTool(s), `{"dataset":"orders"}`},
		{NewDatasetAskTool(s), `{"sql":"select id from orders"}`},
	} {
		ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{GroupID: "team"})
		_, err := call.tool.Invoke(ctx, json.RawMessage(call.args))
		requireDatasetGroupForbidden(t, err)
	}
}

func TestDatasetToolsDoNotAcceptClientGroupScope(t *testing.T) {
	for _, call := range []struct {
		tool tooling.Tool
		args string
	}{
		{NewDatasetListTool(NewDatasets(nil, nil, nil, nil)), `{"groupId":"team"}`},
		{NewDatasetDescribeTool(NewDatasets(nil, nil, nil, nil)), `{"dataset":"orders","groupId":"team"}`},
		{NewDatasetAskTool(NewDatasets(nil, nil, nil, nil)), `{"sql":"select id from orders","groupId":"team"}`},
	} {
		if _, err := call.tool.Invoke(context.Background(), json.RawMessage(call.args)); err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("%s must reject client group parameters: %v", call.tool.Name(), err)
		}
	}
}

func requireDatasetGroupForbidden(t *testing.T, err error) {
	t.Helper()
	var refused *httpx.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
		t.Fatalf("expected 403, got %v", err)
	}
}

// Real store methods use a read-only memory driver that records dataset IDs and scopes.
type datasetGroupConnector struct {
	items          map[string]*domain.Dataset
	members        map[string]bool
	personalGrants map[string]bool
	groupGrants    map[string]bool
	domainGrants   map[string]bool
	definitions    map[definitions.Scope]map[string]domain.DataDefinition
	admission      map[string]map[string]bool
	reads          map[string]int
	permissions    map[string]bool
	catalogParams  *DatasetListParams
	queries        []string
}

func newDatasetGroupService(t *testing.T) (*DatasetService, *datasetGroupConnector) {
	t.Helper()
	state := &datasetGroupConnector{
		items:          map[string]*domain.Dataset{},
		members:        map[string]bool{"team:reader": true},
		personalGrants: map[string]bool{"personal-orders-id:reader": true},
		groupGrants:    map[string]bool{"orders-id:team": true},
		domainGrants:   map[string]bool{},
		admission:      map[string]map[string]bool{},
		reads:          map[string]int{},
	}
	for slug, id := range map[string]string{"orders": "orders-id", "personal_orders": "personal-orders-id"} {
		state.items[slug] = &domain.Dataset{
			ID: id, Slug: slug, Name: slug, DataSourceID: "warehouse-id", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical,
			Table: slug, DefaultLocale: "en", Enabled: true, Restricted: true, Version: 1,
			SourceEngine: "postgresql",
			Columns:      []domain.DatasetColumn{{Name: "id", DataType: "number", Dimension: true, Filterable: true, Tags: []string{}}},
			Measures:     []domain.DatasetMeasure{},
		}
	}
	db := sql.OpenDB(state)
	t.Cleanup(func() { _ = db.Close() })
	repo, authz, scopes := testData(db)
	sourceService := sources.NewSources(sources.NewRepo(db, audit.NewRepo(db)), authz, scopes, nil, nil)
	service := NewDatasets(repo, authz, scopes, sourceService)
	// This harness is about which datasets a group may read, not about who may join what: every
	// dataset in it stands in for the same table.

	return service, state
}

func (c *datasetGroupConnector) Connect(context.Context) (driver.Conn, error) {
	return &datasetGroupConn{state: c}, nil
}
func (*datasetGroupConnector) Driver() driver.Driver { return queryEntryDriver{} }

type datasetGroupConn struct{ state *datasetGroupConnector }

func (*datasetGroupConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("group test must not prepare SQL")
}
func (*datasetGroupConn) Close() error { return nil }
func (*datasetGroupConn) Begin() (driver.Tx, error) {
	return nil, errors.New("group test requires an explicit read-only snapshot")
}
func (*datasetGroupConn) BeginTx(_ context.Context, options driver.TxOptions) (driver.Tx, error) {
	if options.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) || !options.ReadOnly {
		return nil, errors.New("dataset reads require a repeatable-read, read-only snapshot")
	}
	return queryEntryTx{}, nil
}

func (c *datasetGroupConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	state := c.state
	state.queries = append(state.queries, query)
	arg := func(index int) string {
		if index >= len(args) {
			return ""
		}
		value, _ := args[index].Value.(string)
		return value
	}
	switch {
	case strings.Contains(query, "FROM role_permissions WHERE role_key = $1"):
		rows := &datasetGroupRows{count: 2}
		for permission, granted := range state.permissions {
			rows.values = append(rows.values, []driver.Value{permission, granted})
		}
		return rows, nil
	case strings.Contains(query, "SELECT g.dataset_id::text"):
		rows := &datasetGroupRows{count: 3}
		for _, item := range state.items {
			if !strings.Contains(arg(0), item.ID) {
				continue
			}
			direct := state.personalGrants[item.ID+":"+arg(1)]
			viaGroup := false
			for key, granted := range state.groupGrants {
				id, group, found := strings.Cut(key, ":")
				if found && id == item.ID && strings.Contains(arg(2), group) && granted {
					viaGroup = true
				}
			}
			rows.values = append(rows.values, []driver.Value{item.ID, direct, viaGroup})
		}
		return rows, nil
	case strings.Contains(query, "SELECT COUNT(1) FROM datasets d") || strings.Contains(query, "LIMIT") && strings.Contains(query, "FROM datasets d LEFT JOIN datasources s"):
		if state.catalogParams == nil {
			return nil, errors.New("catalog query requires expected parameters")
		}
		clause, _ := datasetListWhere(*state.catalogParams)
		clause = platformdb.Parametrize(clause)
		if !strings.Contains(query, clause) {
			return nil, fmt.Errorf("catalog filters must precede counting and pagination: %s", query)
		}
		if strings.HasPrefix(query, "SELECT COUNT(1)") {
			return datasetGroupRow(int64(21)), nil
		}
		if !strings.Contains(query, "'[]'::jsonb AS content") || strings.Contains(query, "d.content") {
			return nil, errors.New("catalog listing must not select table content")
		}
		if args[len(args)-2].Value != int64(20) || args[len(args)-1].Value != int64(20) {
			return nil, fmt.Errorf("second catalog page must bind limit 20 and offset 20: %v", args)
		}
		item := state.items["orders"]
		return datasetCatalogRecord(item, false), nil
	case strings.Contains(query, "FROM group_members WHERE group_id = $1 AND user_id = $2"):
		key := arg(0) + ":" + arg(1)
		state.reads["member:"+key]++
		return datasetGroupRow(state.members[key]), nil
	case strings.Contains(query, "SELECT d.slug, d.name, d.description"):
		group := ""
		if strings.Contains(query, "group_data_admission") {
			group = arg(0)
		}
		state.reads["list:"+group]++
		rows := &datasetGroupRows{count: 9}
		for _, item := range state.items {
			granted := state.personalGrants[item.ID+":"+arg(0)] || state.domainGrants[item.DomainID+":"+arg(0)]
			if group != "" {
				granted = state.groupGrants[item.ID+":"+group] || state.domainGrants[item.DomainID+":"+group]
			}
			selection, restricted := state.admission[group]
			admitted := !restricted || selection[item.ID] || selection[item.DomainID]
			if item.Enabled && (!item.Restricted || granted) && admitted {
				rows.values = append(rows.values, []driver.Value{item.Slug, item.Name, item.Description, string(item.Kind), "warehouse", int64(len(item.Columns)), int64(len(item.Measures)), item.DomainID, item.DomainName})
			}
		}
		return rows, nil
	case strings.Contains(query, "SELECT id FROM datasets WHERE lower(slug)"):
		if item := state.items[arg(0)]; item != nil {
			return datasetGroupRow(item.ID), nil
		}
		return &datasetGroupRows{count: 1}, nil
	case strings.Contains(query, "FROM datasets d LEFT JOIN datasources s") && strings.Contains(query, "WHERE d.id = $1"):
		state.reads["dataset:"+arg(0)]++
		for _, item := range state.items {
			if item.ID == arg(0) {
				return datasetCatalogRecord(item, strings.Contains(query, "d.content")), nil
			}
		}
		return &datasetGroupRows{count: 28}, nil
	case strings.Contains(query, "FROM group_members m WHERE m.user_id = $1"):
		rows := &datasetGroupRows{count: 1}
		for key, member := range state.members {
			group, user, found := strings.Cut(key, ":")
			if found && user == arg(0) && member {
				rows.values = append(rows.values, []driver.Value{group})
			}
		}
		return rows, nil
	case strings.Contains(query, "FROM dataset_columns WHERE dataset_id = $1"):
		rows := &datasetGroupRows{count: 15}
		for _, item := range state.items {
			if item.ID == arg(0) {
				for _, column := range item.Columns {
					schema, err := columnSchemaOf(column)
					if err != nil {
						return nil, err
					}
					rows.values = append(rows.values, []driver.Value{column.Name, column.NativeType, column.DataType, column.Expression,
						column.Temporal, column.Filterable, column.Dimension, column.Aggregatable,
						column.AllowMapKeys,
						[]byte(`{}`), []byte(`{}`), []byte(`{}`), []byte(`[]`), int64(column.Position), schema})
				}
			}
		}
		return rows, nil
	case strings.Contains(query, "FROM dataset_measures WHERE dataset_id = $1"):
		return &datasetGroupRows{count: 7}, nil
	case strings.Contains(query, "FROM dataset_definitions d JOIN"):
		items := state.definitions[definitions.Scope{Kind: domain.PrincipalType(arg(0)), ID: arg(1)}]
		item, ok := items[arg(2)]
		if arg(3) != "" && (!ok || item.Name != arg(3)) {
			item, ok = items[arg(2)+":"+arg(3)]
		}
		if ok {
			if arg(3) == "" || arg(3) == item.Name {
				if len(args) < 5 || args[4].Value == int64(0) || args[4].Value == item.Version {
					var rule []byte
					if item.Requires != nil {
						rule, _ = json.Marshal(item.Requires)
					}
					return datasetGroupRow(item.Name, item.Kind, item.Description, item.Expression, platformdb.EncodeTextMap(item.Labels), item.Version, rule), nil
				}
			}
		}
		return &datasetGroupRows{count: 7}, nil
	case strings.Contains(query, "SELECT EXISTS (SELECT 1 FROM datasets d WHERE d.enabled"):
		id := arg(len(args) - 2)
		group := ""
		if strings.Contains(query, "group_data_admission") {
			group = arg(0)
		}
		state.reads["grant:"+id+":"+group]++
		for _, item := range state.items {
			if item.ID == id {
				granted := state.personalGrants[id+":"+arg(0)] || state.domainGrants[item.DomainID+":"+arg(0)]
				if group != "" {
					granted = state.groupGrants[id+":"+group] || state.domainGrants[item.DomainID+":"+group]
				}
				selection, restricted := state.admission[group]
				admitted := !restricted || selection[id] || selection[item.DomainID]
				return datasetGroupRow(item.Enabled && (!item.Restricted || granted) && admitted), nil
			}
		}
		return datasetGroupRow(false), nil
	case strings.Contains(query, "FROM datasources d WHERE d.id = $1"):
		state.reads["source:"+arg(0)]++
		if arg(0) != "warehouse-id" {
			return nil, fmt.Errorf("datasource ID mismatch: %v", args)
		}
		return datasetGroupRow("warehouse-id", "warehouse", "Warehouse", "postgresql", "", int64(5432), "", "", "",
			false, "", []byte(`{}`), true, false, int64(1), time.Time{}, time.Time{}), nil
	case strings.Contains(query, "SELECT answer, computed_at FROM dataset_answers"):
		state.reads["cache"]++
		return datasetGroupRow([]byte(`{"columns":["id"],"rows":[[1]]}`), time.Time{}), nil
	default:
		return nil, fmt.Errorf("unexpected group test query: %s, args: %v", query, args)
	}
}

func datasetCatalogRecord(item *domain.Dataset, content bool) *datasetGroupRows {
	rows := []byte("[]")
	if content {
		rows = rowsOf(item.Rows)
	}
	mode := effectiveResultMode(item.ResultMode)
	return datasetGroupRow(item.ID, item.Slug, item.Name, item.DataSourceID, string(item.Kind), item.Schema, item.Table,
		item.CreatedBy, item.Statement, item.Description, item.DefaultLocale,
		item.Enabled, item.Restricted, item.Version, nil, nil, nil, time.Time{}, time.Time{},
		"warehouse", "Warehouse", item.SourceEngine, item.SourceCatalog, int64(len(item.Columns)), int64(len(item.Measures)),
		rows, item.DomainID, item.DomainName, item.Catalog, string(mode), shardKeysJSON(item.ShardKeys), shardRouteJSON(item.ShardRoute), string(item.DomainKind))
}

type datasetGroupRows struct {
	count  int
	values [][]driver.Value
}

func datasetGroupRow(values ...driver.Value) *datasetGroupRows {
	return &datasetGroupRows{count: len(values), values: [][]driver.Value{values}}
}
func (r *datasetGroupRows) Columns() []string {
	columns := make([]string, r.count)
	for i := range columns {
		columns[i] = fmt.Sprintf("column%d", i)
	}
	return columns
}
func (*datasetGroupRows) Close() error { return nil }
func (r *datasetGroupRows) Next(dest []driver.Value) error {
	if len(r.values) == 0 {
		return io.EOF
	}
	copy(dest, r.values[0])
	r.values = r.values[1:]
	return nil
}

// A map has to reach the question author: the tool that writes statements says what may be asked of
// one, and the shape says whether its keys may be listed, because that permission is separate.
func TestMapsReachTheQuestionAuthor(t *testing.T) {
	tool := NewDatasetAskTool(&DatasetService{})
	described := tool.Description()
	if !strings.Contains(described, "element_at") || !strings.Contains(described, "map_keys") {
		t.Errorf("dataset_ask does not describe a map: %s", described)
	}

	shape := shapeOf(&domain.Dataset{
		Slug: "tags",
		Columns: []domain.DatasetColumn{
			{Name: "metrics", DataType: "map<text,number>", AllowMapKeys: true, Aggregatable: true},
			{Name: "labels", DataType: "map<text,text>"},
		},
	})
	if !shape.Columns[0].Keys {
		t.Error("a map that allows its keys does not say so in the shape")
	}
	if shape.Columns[1].Keys {
		t.Error("a map without the permission must not claim it")
	}
	if shape.Columns[0].Type != "map<text,number>" {
		t.Errorf("type = %q, want the whole shape", shape.Columns[0].Type)
	}
}

// The guidance a model reads before writing a statement is where a function has to appear: a
// function the build knows and the prompt does not mention is a function nobody uses.
func TestTheDatasetGuidanceNamesSamplingAndMaps(t *testing.T) {
	for _, needle := range []string{"floor(number)", "ceil(number)", "trunc(number", "element_at(collection"} {
		if !strings.Contains(datasetInstructions, needle) {
			t.Errorf("the dataset guidance never mentions %q", needle)
		}
	}
}

func TestDatasetColumnSchemaDescribeIsRecursiveAndPrivate(t *testing.T) {
	column := datasetNestedFixture()
	column.Expression = "secret_expression"
	shape := shapeOf(&domain.Dataset{
		Slug: "orders", Name: "foobarbaz", DefaultLocale: "en",
		Schema: "secret_schema", Table: "secret_table", Statement: "secret_statement",
		DataSourceID: "secret_source", Columns: []domain.DatasetColumn{column},
	})
	encoded, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret_", "nativeType", "expression", `"join":`, `"binding":`, `"path":`} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("description leaked physical declarations or additional addressing: %s", encoded)
		}
	}
	var raw map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		t.Fatal(err)
	}
	var inspect func(map[string]any)
	inspect = func(node map[string]any) {
		for _, flag := range []string{"show", "filter", "aggregate", "time", "keys"} {
			if _, ok := node[flag].(bool); !ok {
				t.Fatalf("node lacks usage flag %s: %v", flag, node)
			}
		}
		if fields, ok := node["fields"].([]any); ok {
			for _, field := range fields {
				inspect(field.(map[string]any))
			}
		}
		for _, role := range []string{"element", "key", "value"} {
			if child, ok := node[role].(map[string]any); ok {
				if child["name"] != "" {
					t.Fatalf("anonymous node has a name: %v", child)
				}
				inspect(child)
			}
		}
	}
	inspect(raw["columns"].([]any)[0].(map[string]any))
	m := shape.Columns[0].Fields[1].Element
	if !m.Keys || m.Value.Fields[0].Description != " Item name " || !m.Value.Fields[1].Time || m.Value.Fields[1].Show {
		t.Fatalf("recursive description changed semantics: %+v", m)
	}
}

func TestStructuredDatasetQuestionUsesTheAuthorizedSnapshotBeforeCache(t *testing.T) {
	s, state := newDatasetGroupService(t)
	actor := &domain.User{ID: "reader", Role: domain.RoleMember}
	buildCalls := 0
	build := func(declaration *domain.Dataset) (domain.Question, error) {
		buildCalls++
		if declaration.Slug != "orders" || len(declaration.Columns) == 0 {
			t.Fatalf("unexpected dataset snapshot: %+v", declaration)
		}
		return domain.Question{Select: []domain.Select{{Key: "id", Expr: domain.Expr{Kind: domain.ExprColumn, Name: "id"}}}}, nil
	}
	result, err := s.QueryStructuredDataset(context.Background(), actor, "team", testquery.DomainID, "orders", build)
	if err != nil || !result.Cached {
		t.Fatalf("bound panel did not use the answer cache: %v, %v", result, err)
	}
	delete(state.groupGrants, "orders-id:team")
	_, err = s.QueryStructuredDataset(context.Background(), actor, "team", testquery.DomainID, "orders", build)
	requireDatasetGroupForbidden(t, err)
	if buildCalls != 1 || state.reads["cache"] != 1 {
		t.Fatalf("a revoked grant reached the builder or cache: %d, %v", buildCalls, state.reads)
	}
}

func TestFieldInspectorMetadataPreservesNestedFormatAndTranslations(t *testing.T) {
	leaf := domain.DatasetColumn{
		Name: "tick", NativeType: "BIGINT", DataType: "number", Temporal: true,
		Format:      json.RawMessage(`{"kind":"epoch","unit":"ms","note":"storage metadata"}`),
		Description: map[string]string{"en": "Clock tick", "zh": "时间戳"},
	}
	column := domain.DatasetColumn{Name: "payload", DataType: "struct", Fields: []domain.DatasetColumn{leaf}}
	projected := columnShapeOf(column, "en")
	got := projected.Fields[0]
	if got.Description != "Clock tick" || got.Descriptions["zh"] != "时间戳" || got.NativeType != "" ||
		!strings.Contains(string(got.Format), `"unit":"ms"`) || strings.Contains(string(got.Format), "storage metadata") {
		t.Fatalf("unexpected agent field description: %+v", got)
	}
	fillColumnMetadata(&projected, column)
	got = projected.Fields[0]
	if got.NativeType != leaf.NativeType || string(got.Format) != string(leaf.Format) {
		t.Fatalf("Workbench lost published metadata: %+v", got)
	}
}

func TestPromptAggregateExamplesBind(t *testing.T) {
	orders := map[string]*domain.Dataset{"orders": {Slug: "orders", Columns: []domain.DatasetColumn{
		{Name: "order_id", DataType: "number", Dimension: true},
		{Name: "is_paid", DataType: "boolean", Filterable: true},
		{Name: "amount", DataType: "number", Aggregatable: true},
	}}}
	for _, prefix := range []string{"SELECT sum(amount)", "with paid as ("} {
		start := strings.Index(datasetInstructions, prefix)
		if start < 0 {
			t.Fatalf("missing SQL example %q", prefix)
		}
		sql, _, _ := strings.Cut(datasetInstructions[start:], "\n")
		q, err := sqlparse.Parse(strings.TrimSuffix(sql, "."))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sqlparse.ToQuestion(q, orders); err != nil {
			t.Fatalf("example %q: %v", sql, err)
		}
	}
}
