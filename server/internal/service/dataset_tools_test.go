package service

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

	"github.com/facetivo/facetivo/server/internal/agent"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// The dataset tools are the semantic layer's only door from a conversation, so three things have to
// hold: the right three are offered, none of them is offered before its arguments have been read,
// and what the ask tool's schema says a question may contain is the same vocabulary the resolver
// accepts. The last one is the one that would rot silently.

func datasetTools(t *testing.T) []agent.Tool {
	t.Helper()
	return DatasetTools(NewDatasetService(nil, nil)).Tools()
}

func TestDatasetToolsAreTheThreeSteps(t *testing.T) {
	names := make([]string, 0, 3)
	for _, tool := range datasetTools(t) {
		names = append(names, tool.Name())
	}
	if got := strings.Join(names, ","); got != "dataset_list,dataset_describe,dataset_ask" {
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

// TestTheAskSchemaAsksForAStatement pins the one input a statement needs. The vocabulary a tree was
// written against belongs to the parser now, so there is no second list here to drift from.
func TestTheAskSchemaAsksForAStatement(t *testing.T) {
	var ask agent.Tool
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
	if sql["description"] != "One SELECT over a dataset, in the platform's SQL." {
		t.Errorf("SQL instruction missing from the tool schema: %v", sql)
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
				Description: map[string]string{"en": "the order date", "zh": "下单日期"}},
		},
		Measures: []domain.DatasetMeasure{{Name: "revenue",
			Description: map[string]string{"zh": "金额合计"}}},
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
	if shape.Measures[0].Name != "revenue" || shape.Measures[0].Description != "金额合计" {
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
			{Name: "amount", DataType: "number", Labels: map[string]string{"zh": "金额"}},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "revenue", Labels: map[string]string{"en": "Revenue", "zh": "收入"}},
		},
	})

	if shape.DefaultLocale != "zh" {
		t.Errorf("defaultLocale = %q, want the language its labels are written in", shape.DefaultLocale)
	}
	if got := shape.Columns[0].Labels["zh"]; got != "金额" {
		t.Errorf("column labels = %v", shape.Columns[0].Labels)
	}
	if got := shape.Measures[0].Labels["en"]; got != "Revenue" {
		t.Errorf("measure labels = %v", shape.Measures[0].Labels)
	}
}

// enumAt walks a schema by keys and returns the choices a field offers.
func enumAt(t *testing.T, schema map[string]any, path ...string) []string {
	t.Helper()
	var node any = schema
	for _, step := range path {
		object, ok := node.(map[string]any)
		if !ok {
			t.Fatalf("%s: %q is not an object", strings.Join(path, "."), step)
		}
		node, ok = object[step]
		if !ok {
			t.Fatalf("%s: no %q", strings.Join(path, "."), step)
		}
	}
	field, ok := node.(map[string]any)
	if !ok {
		return nil
	}
	values, _ := field["enum"].([]string)
	return values
}

// The schema is derived from the type, so the only thing to check is that the derivation reaches the
// parts a question is written in — a recursively shaped node is written as a plain object, and a
// model that cannot see inside it has to be told by the description instead.
func TestTheNestedQuestionIsAtLeastAnObject(t *testing.T) {
	nested := agent.InputSchema(reflect.TypeOf(domain.Question{}))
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
			t.Fatal("dataset_describe 不得提供函数属性注册表")
		}
	}
	for _, name := range []string{"sum", "avg", "min", "max", "percentile", "count", "count_distinct", "substr", "upper", "lower", "trim", "length", "concat", "coalesce", "abs", "round", "bitmap_union", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor", "bitmap_count", "bitmap_contains", "hll_union", "hll_cardinality", "array_contains"} {
		if !strings.Contains(datasetInstructions, name+"(") {
			t.Errorf("静态签名说明缺少 %s", name)
		}
	}
}

func TestQuestionSchemaDoesNotOfferExpressionSubqueries(t *testing.T) {
	for _, branch := range (domain.Expr{}).SchemaDef()["oneOf"].([]any) {
		properties := branch.(map[string]any)["properties"].(map[string]any)
		kind := properties["kind"].(map[string]any)["const"]
		if kind == domain.ExprExists {
			t.Fatal("schema 不能提供已禁止的 exists")
		}
		if kind == domain.ExprCase && properties["whens"] == nil {
			t.Fatal("CASE schema 必须包含 whens 而非 args")
		}
		if kind == domain.ExprColumn && properties["from"] == nil {
			t.Fatal("字段 schema 必须可指定来源别名")
		}
	}
}

func TestDatasetToolsShareRuntimeGroupScope(t *testing.T) {
	for _, groupID := range []string{"", "team"} {
		for _, slug := range []string{"orders", "personal_orders"} {
			t.Run(groupID+"/"+slug, func(t *testing.T) {
				s, state := newDatasetGroupService(t)
				actor := &domain.User{ID: "reader", Role: domain.RoleMember}
				ctx := withRuntime(context.Background(), ToolRuntime{Actor: actor, GroupID: groupID})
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
					t.Fatalf("列表未遵循当前作用域：%+v", briefs)
				}
				allowed := slug == wantSlug
				described, err := NewDatasetDescribeTool(s).Invoke(ctx, json.RawMessage(`{"dataset":"`+slug+`"}`))
				if allowed {
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(described, shapeOf(state.items[slug])) {
						t.Fatalf("describe 应复用 Shape 的字段：%+v", described)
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
						t.Fatalf("授权后应完成绑定并读取模拟缓存：%+v", asked)
					}
				} else {
					requireDatasetGroupForbidden(t, err)
				}
				wantMembers := 0
				if groupID != "" {
					wantMembers = 3
				}
				if state.reads["member:team:reader"] != wantMembers || state.reads["list:"+groupID] != 1 {
					t.Fatalf("每次工具调用应重新验证当前群组：%v", state.reads)
				}
				id := state.items[slug].ID
				if state.reads["dataset:"+id] != 2 || state.reads["grant:"+id+":"+groupID] != 2 {
					t.Fatalf("describe/ask 应各加载并授权一次，绑定不得退回个人模式：%v", state.reads)
				}
				wantCache := 0
				if allowed {
					wantCache = 1
				}
				if state.reads["cache"] != wantCache {
					t.Fatalf("拒绝必须在缓存读取之前：%v", state.reads)
				}
			})
		}
	}
}

func TestDatasetGroupScopeRejectsNonmembersBeforeDatasetAccess(t *testing.T) {
	for _, role := range []domain.Role{domain.RoleMember, domain.RoleAdmin, domain.Role("query-manager")} {
		t.Run(string(role), func(t *testing.T) {
			s, state := newDatasetGroupService(t)
			delete(state.members, "team:reader")
			// 即使是未限制数据集的创建者或管理员，也不能冒用群组上下文。
			state.items["orders"].Origin = "workbench"
			state.items["orders"].CreatedBy = "reader"
			state.items["orders"].Restricted = false
			actor := &domain.User{ID: "reader", Role: role}
			ctx := withRuntime(context.Background(), ToolRuntime{Actor: actor, GroupID: "team"})
			for _, call := range []struct {
				tool agent.Tool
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
			_, err = s.AskSQLInGroup(context.Background(), actor, "team", "select id from orders")
			requireDatasetGroupForbidden(t, err)
			if !reflect.DeepEqual(state.reads, map[string]int{"member:team:reader": 5}) {
				t.Fatalf("非成员必须在读取列表、声明、能力或缓存前被拒绝：%v", state.reads)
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
			if _, err := s.AskSQLInGroup(ctx, actor, "team", "select id from orders"); err != nil {
				t.Fatal(err)
			}
			if revoke == "membership" {
				delete(state.members, "team:reader")
			} else {
				delete(state.groupGrants, "orders-id:team")
			}
			_, err := s.AskSQLInGroup(ctx, actor, "team", "select id from orders")
			requireDatasetGroupForbidden(t, err)
			if state.reads["member:team:reader"] != 2 || state.reads["cache"] != 1 {
				t.Fatalf("已有缓存不能跳过再次授权：%v", state.reads)
			}
		})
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
				_, err := s.AskSQLInGroup(context.Background(), &domain.User{ID: "reader"}, "team", text)
				if denied != "" {
					requireDatasetGroupForbidden(t, err)
					if state.reads["cache"] != 0 {
						t.Fatal("任一 JOIN 来源拒绝后不能读取缓存")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					for _, slug := range []string{"orders", "accounts", "regions"} {
						id := state.items[slug].ID
						if state.reads["dataset:"+id] != 1 || state.reads["grant:"+id+":team"] != 1 || state.reads["grant:"+id+":"] != 0 {
							t.Fatalf("所有 FROM/JOIN 必须在同一群组内各绑定一次：%v", state.reads)
						}
					}
				}
				if state.reads["member:team:reader"] != 1 {
					t.Fatalf("每次群组查询必须验证成员：%v", state.reads)
				}
			})
		}
	}
}

func TestAskSQLKeepsExplicitPersonalScope(t *testing.T) {
	s, state := newDatasetGroupService(t)
	actor := &domain.User{ID: "reader"}
	// 兼容入口不从 context 猜群组，只有显式可信的 scoped 入口使用它。
	ctx := withRuntime(context.Background(), ToolRuntime{Actor: actor, GroupID: "team"})
	if _, err := s.AskSQL(ctx, actor, "select id from personal_orders"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AskSQLInGroup(ctx, actor, "", "select id from personal_orders"); err != nil {
		t.Fatal(err)
	}
	_, err := s.AskSQL(ctx, actor, "select id from orders")
	requireDatasetGroupForbidden(t, err)
	if state.reads["member:team:reader"] != 0 || state.reads["grant:personal-orders-id:"] != 2 || state.reads["grant:orders-id:"] != 1 {
		t.Fatalf("AskSQL 和空群组始终保留个人模式：%v", state.reads)
	}
}

func TestDatasetScopedEntriesRejectNilActor(t *testing.T) {
	s := NewDatasetService(nil, nil)
	_, err := s.Shape(context.Background(), nil, "orders", "team")
	requireDatasetGroupForbidden(t, err)
	_, err = s.AskSQLInGroup(context.Background(), nil, "team", "select id from orders")
	requireDatasetGroupForbidden(t, err)
	_, err = s.AskSQL(context.Background(), nil, "select id from orders")
	requireDatasetGroupForbidden(t, err)
	for _, call := range []struct {
		tool agent.Tool
		args string
	}{
		{NewDatasetListTool(s), `{}`},
		{NewDatasetDescribeTool(s), `{"dataset":"orders"}`},
		{NewDatasetAskTool(s), `{"sql":"select id from orders"}`},
	} {
		ctx := withRuntime(context.Background(), ToolRuntime{GroupID: "team"})
		_, err := call.tool.Invoke(ctx, json.RawMessage(call.args))
		requireDatasetGroupForbidden(t, err)
	}
}

func TestDatasetToolsDoNotAcceptClientGroupScope(t *testing.T) {
	for _, call := range []struct {
		tool agent.Tool
		args string
	}{
		{NewDatasetListTool(NewDatasetService(nil, nil)), `{"groupId":"team"}`},
		{NewDatasetDescribeTool(NewDatasetService(nil, nil)), `{"dataset":"orders","groupId":"team"}`},
		{NewDatasetAskTool(NewDatasetService(nil, nil)), `{"sql":"select id from orders","groupId":"team"}`},
	} {
		if _, err := call.tool.Invoke(context.Background(), json.RawMessage(call.args)); err == nil || !strings.Contains(err.Error(), "unknown field") {
			t.Fatalf("%s 必须拒绝客户端群组参数：%v", call.tool.Name(), err)
		}
	}
}

func requireDatasetGroupForbidden(t *testing.T, err error) {
	t.Helper()
	var refused *httpx.Error
	if !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
		t.Fatalf("预期 403，实际 %v", err)
	}
}

// 使用真实 store 方法和只读内存驱动，按数据集 ID 与作用域记录查询；不连接开发数据库。
type datasetGroupConnector struct {
	items          map[string]*domain.Dataset
	members        map[string]bool
	personalGrants map[string]bool
	groupGrants    map[string]bool
	reads          map[string]int
}

func newDatasetGroupService(t *testing.T) (*DatasetService, *datasetGroupConnector) {
	t.Helper()
	state := &datasetGroupConnector{
		items:          map[string]*domain.Dataset{},
		members:        map[string]bool{"team:reader": true},
		personalGrants: map[string]bool{"personal-orders-id:reader": true},
		groupGrants:    map[string]bool{"orders-id:team": true},
		reads:          map[string]int{},
	}
	for slug, id := range map[string]string{"orders": "orders-id", "personal_orders": "personal-orders-id"} {
		state.items[slug] = &domain.Dataset{
			ID: id, Slug: slug, Name: slug, DataSourceID: "warehouse-id", Kind: domain.DatasetPhysical,
			Table: slug, Origin: "admin", DefaultLocale: "en", Enabled: true, Restricted: true, Version: 1,
			SourceEngine: "postgresql",
			Columns:      []domain.DatasetColumn{{Name: "id", DataType: "number", Dimension: true, Filterable: true, Joinable: true, Tags: []string{}}},
			Measures:     []domain.DatasetMeasure{},
		}
	}
	db := sql.OpenDB(state)
	t.Cleanup(func() { _ = db.Close() })
	st := store.New(db)
	return NewDatasetService(st, nil), state
}

func (c *datasetGroupConnector) Connect(context.Context) (driver.Conn, error) {
	return &datasetGroupConn{state: c}, nil
}
func (*datasetGroupConnector) Driver() driver.Driver { return queryEntryDriver{} }

type datasetGroupConn struct{ state *datasetGroupConnector }

func (*datasetGroupConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("群组测试不应预编译 SQL")
}
func (*datasetGroupConn) Close() error { return nil }
func (*datasetGroupConn) Begin() (driver.Tx, error) {
	return nil, errors.New("群组测试只允许显式只读快照")
}
func (*datasetGroupConn) BeginTx(_ context.Context, options driver.TxOptions) (driver.Tx, error) {
	if options.Isolation != driver.IsolationLevel(sql.LevelRepeatableRead) || !options.ReadOnly {
		return nil, errors.New("数据集应通过可重复读的只读快照加载")
	}
	return queryEntryTx{}, nil
}

func (c *datasetGroupConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	state := c.state
	arg := func(index int) string {
		if index >= len(args) {
			return ""
		}
		value, _ := args[index].Value.(string)
		return value
	}
	switch {
	case strings.Contains(query, "FROM group_members WHERE group_id = $1 AND user_id = $2"):
		key := arg(0) + ":" + arg(1)
		state.reads["member:"+key]++
		return datasetGroupRow(state.members[key]), nil
	case strings.Contains(query, "SELECT d.slug, d.name, d.description"):
		state.reads["list:"+arg(1)]++
		rows := &datasetGroupRows{count: 7}
		for _, item := range state.items {
			allowed := state.personalGrants[item.ID+":"+arg(0)]
			if arg(1) != "" {
				allowed = state.groupGrants[item.ID+":"+arg(1)]
			}
			if item.Enabled && (!item.Restricted || allowed) {
				rows.values = append(rows.values, []driver.Value{item.Slug, item.Name, item.Description, string(item.Kind), "warehouse", int64(len(item.Columns)), int64(len(item.Measures))})
			}
		}
		return rows, nil
	case strings.Contains(query, "SELECT id FROM datasets WHERE lower(slug)"):
		if item := state.items[arg(0)]; item != nil {
			return datasetGroupRow(item.ID), nil
		}
		return &datasetGroupRows{count: 1}, nil
	case strings.Contains(query, "FROM datasets d JOIN datasources s") && strings.Contains(query, "WHERE d.id = $1"):
		state.reads["dataset:"+arg(0)]++
		for _, item := range state.items {
			if item.ID == arg(0) {
				groupID := ""
				if item.GroupID != nil {
					groupID = *item.GroupID
				}
				return datasetGroupRow(item.ID, item.Slug, item.Name, item.DataSourceID, string(item.Kind), item.Schema, item.Table,
					item.Origin, item.CreatedBy, groupID, item.Statement, item.Description, item.DefaultLocale,
					item.Enabled, item.Restricted, item.Version, nil, nil, nil, time.Time{}, time.Time{},
					"warehouse", "Warehouse", item.SourceEngine, int64(len(item.Columns)), int64(len(item.Measures))), nil
			}
		}
		return &datasetGroupRows{count: 26}, nil
	case strings.Contains(query, "FROM dataset_columns WHERE dataset_id = $1"):
		rows := &datasetGroupRows{count: 14}
		for _, item := range state.items {
			if item.ID == arg(0) {
				for _, column := range item.Columns {
					rows.values = append(rows.values, []driver.Value{column.Name, column.NativeType, column.DataType, column.Expression,
						column.Temporal, column.Filterable, column.Dimension, column.Aggregatable, column.Joinable,
						[]byte(`{}`), []byte(`{}`), []byte(`{}`), []byte(`[]`), int64(column.Position)})
				}
			}
		}
		return rows, nil
	case strings.Contains(query, "FROM dataset_measures WHERE dataset_id = $1"):
		return &datasetGroupRows{count: 6}, nil
	case strings.Contains(query, "FROM dataset_grants g"):
		state.reads["grant:"+arg(0)+":"+arg(2)]++
		allowed := state.personalGrants[arg(0)+":"+arg(1)]
		if arg(2) != "" {
			allowed = state.groupGrants[arg(0)+":"+arg(2)]
		}
		return datasetGroupRow(allowed), nil
	case strings.Contains(query, "FROM datasources d WHERE d.id = $1"):
		state.reads["source:"+arg(0)]++
		if arg(0) != "warehouse-id" {
			return nil, fmt.Errorf("数据源 ID 不匹配：%v", args)
		}
		return datasetGroupRow("warehouse-id", "warehouse", "Warehouse", "postgresql", "", int64(5432), "", "",
			false, "", []byte(`{}`), true, false, int64(1), time.Time{}, time.Time{}), nil
	case strings.Contains(query, "SELECT answer, computed_at FROM dataset_answers"):
		state.reads["cache"]++
		return datasetGroupRow([]byte(`{"columns":["id"],"rows":[[1]]}`), time.Time{}), nil
	default:
		return nil, fmt.Errorf("群组测试出现未预期的查询：%s，参数：%v", query, args)
	}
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
