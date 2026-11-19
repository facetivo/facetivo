package sqlparse

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// asQuestion is one statement read and lowered, failing the case if either step refuses it.
func asQuestion(t *testing.T, sql string) *domain.Question {
	t.Helper()
	q, err := Parse(sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	out, err := ToQuestion(q, declared())
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

// local is a converted expression in its written form, so one describer serves both trees. The two
// mirror each other field for field; a second describer would be a second place for a tree to be
// read wrongly, and the first thing it would get wrong is the thing nobody looks at.
func local(e domain.Expr) Expr {
	out := Expr{Kind: e.Kind, Name: e.Name, Field: e.Field, From: e.From, Grain: e.Grain, Zone: e.Zone,
		Type: e.Type, Value: e.Value, Fn: e.Fn, Op: e.Op}
	for _, one := range e.Args {
		out.Args = append(out.Args, local(one))
	}
	for _, one := range e.Whens {
		out.Whens = append(out.Whens, When{Cond: local(one.Cond), Then: local(one.Then)})
	}
	if e.Else != nil {
		other := local(*e.Else)
		out.Else = &other
	}
	return out
}

func localAll(list []domain.Expr) []Expr {
	out := make([]Expr, 0, len(list))
	for _, one := range list {
		out = append(out, local(one))
	}
	return out
}

// qshape writes a question the way the statement was written, so an expectation reads like SQL and
// the difference between what was said and what a question can hold is the thing being checked.
func qshape(q *domain.Question) string {
	var b strings.Builder
	b.WriteString("select ")
	for at, one := range q.Select {
		if at > 0 {
			b.WriteString(", ")
		}
		b.WriteString(describe(local(one.Expr)))
		if one.Key != "" {
			b.WriteString(" " + one.Key)
		}
	}
	if q.From.Dataset != "" {
		b.WriteString(" from " + q.From.Dataset)
	} else {
		b.WriteString(" from (" + qshape(q.From.Query) + ")")
	}
	if q.From.As != "" {
		b.WriteString(" " + q.From.As)
	}
	for _, one := range q.Joins {
		right := one.Source.Dataset
		if one.Source.Query != nil {
			right = "(" + qshape(one.Source.Query) + ")"
		}
		b.WriteString(" " + one.Kind + " join " + right)
		if one.As != "" {
			b.WriteString(" " + one.As)
		}
		if one.On.Kind != "" {
			b.WriteString(" on " + describe(local(one.On)))
		}
	}
	if len(q.Where) > 0 {
		b.WriteString(" where " + describeAll(localAll(q.Where)))
	}
	if len(q.Group) > 0 {
		parts := make([]string, 0, len(q.Group))
		for _, at := range q.Group {
			parts = append(parts, itoa(at))
		}
		b.WriteString(" group by " + strings.Join(parts, ", "))
	}
	if len(q.Having) > 0 {
		b.WriteString(" having " + describeAll(localAll(q.Having)))
	}
	for at, one := range q.Order {
		if at == 0 {
			b.WriteString(" order by ")
		} else {
			b.WriteString(", ")
		}
		b.WriteString(describe(local(one.Expr)))
		if one.Desc {
			b.WriteString(" desc")
		}
	}
	if q.Limit > 0 {
		b.WriteString(" limit " + itoa(q.Limit))
	}
	if q.Offset > 0 {
		b.WriteString(" offset " + itoa(q.Offset))
	}
	return b.String()
}

func nestedDeclared() map[string]*domain.Dataset {
	items := declared()
	items["records"] = &domain.Dataset{Slug: "records", Columns: []domain.DatasetColumn{
		{Name: "profile", DataType: "struct", Fields: []domain.DatasetColumn{
			{Name: "spending", DataType: "struct", Fields: []domain.DatasetColumn{{Name: "total", DataType: "number"}}},
		}},
		{Name: "orders", DataType: "array", Element: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
			{Name: "amount", DataType: "number"}, {Name: "created_at", DataType: "datetime"},
		}}},
		{Name: "attrs", DataType: "map", Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "number"}},
		{Name: "Profile", DataType: "struct", Fields: []domain.DatasetColumn{{Name: "Spend.Total", DataType: "number"}}},
		{Name: "a.b", DataType: "text"},
	}}
	return items
}

func TestAccessOutputNamesAndSources(t *testing.T) {
	for _, one := range []struct {
		sql  string
		key  string
		from string
		root string
	}{
		{`select profile.spending.total from records`, "profile.spending.total", "", "profile"},
		{`select r.profile.spending.total from records r`, "profile.spending.total", "r", "profile"},
		{`select records.profile.spending.total from records`, "profile.spending.total", "records", "profile"},
		{`select orders[1].amount from records`, "orders[1].amount", "", "orders"},
		{`select r.orders[1].amount from records r`, "orders[1].amount", "r", "orders"},
		{`select (orders[1]).amount from records`, "orders[1].amount", "", "orders"},
		{`select attrs['amount'] from records`, "attrs['amount']", "", "attrs"},
		{`select attrs['a''b\\c'] from records`, `attrs['a''b\\c']`, "", "attrs"},
		{`select orders[-1].amount from records`, "orders[-1].amount", "", "orders"},
		{`select orders[1e2].amount from records`, "orders[1e2].amount", "", "orders"},
		{`select attrs[true] from records`, "attrs[true]", "", "attrs"},
		{`select "R"."Profile"."Spend.Total" from records "R"`, "Profile.Spend.Total", "R", "Profile"},
		{`select "a.b" from records`, "a.b", "", "a.b"},
		{`select o.amount from orders o`, "amount", "o", "amount"},
		{`select orders.amount from orders`, "amount", "orders", "amount"},
		{`with c as (select profile from records) select c.profile.spending.total from c`, "profile.spending.total", "c", "profile"},
	} {
		t.Run(one.sql, func(t *testing.T) {
			q := parsed(t, one.sql)
			before, err := json.Marshal(q)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ToQuestion(q, nestedDeclared())
			if err != nil {
				t.Fatal(err)
			}
			selected := got.Select[0]
			if selected.Key != one.key || selected.Expr.OutputName() != one.key {
				t.Fatalf("default key: %+v, want %q", selected, one.key)
			}
			root := selected.Expr
			for root.Kind == domain.ExprField || root.Kind == domain.ExprIndex {
				root = root.Args[0]
			}
			if root.Kind != domain.ExprColumn || root.From != one.from || root.Name != one.root {
				t.Fatalf("incorrect source disambiguation: %+v", root)
			}
			after, _ := json.Marshal(q)
			if string(after) != string(before) {
				t.Fatal("conversion changed the input tree")
			}
		})
	}
	for _, sql := range []string{
		`select orders[1 + 1].amount from records`,
		`select orders[selector].amount from records`,
		`select coalesce(profile, profile).total from records`,
	} {
		q := parsed(t, sql)
		if _, err := ToQuestion(q, nestedDeclared()); err == nil || !strings.Contains(err.Error(), "needs a name") {
			t.Errorf("complex expressions must require AS: %s: %v", sql, err)
		}
		q.Select[0].As = "explicit"
		if _, err := ToQuestion(q, nestedDeclared()); err != nil {
			t.Errorf("explicit AS must be accepted: %s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`select unknown.amount from records r`,
		`select unknown.amount as amount from records r`,
		`select records.profile from records r`,
		`select r.profile from records "R"`,
		`select r.profile from (select r.profile from records i) r`,
		`select r.profile from (select profile from records r where outer.profile = 1) i`,
	} {
		if _, err := ToQuestion(parsed(t, sql), nestedDeclared()); err == nil {
			t.Errorf("unknown qualifiers or outer scopes must be refused: %s", sql)
		}
	}
	// Without declarations, an unknown qualifier remains a root column for the compiler to check, not a valid From.
	q, err := ToQuestion(parsed(t, `select unknown.amount from records r`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if e := q.Select[0].Expr; e.Kind != domain.ExprField || e.Args[0].Name != "unknown" || e.Args[0].From != "" {
		t.Fatalf("unknown qualifier was assigned a source: %+v", e)
	}
}

func TestAccessGroupsCompareExactly(t *testing.T) {
	for _, sql := range []string{
		`select r.orders[1].amount from records r group by orders[1].amount`,
		`select orders[1].amount from records r group by r.orders[1].amount`,
		`select profile.spending.total from records r group by r.profile.spending.total`,
		`select r.orders[1].amount from records r join records s on true group by r.orders[1].amount`,
		`select r.orders[1].amount, r.orders[2].amount from records r group by r.orders[2].amount, orders[1].amount`,
		`select orders[1 + 1].amount as amount from records r group by r.orders[1 + 1].amount`,
		`select case when r.orders[1].amount > 0 then r.profile.spending.total else r.orders[2].amount end as value from records r group by case when orders[1].amount > 0 then profile.spending.total else orders[2].amount end`,
	} {
		got, err := ToQuestion(parsed(t, sql), nestedDeclared())
		if err != nil {
			t.Fatalf("identical accesses must be groupable: %s: %v", sql, err)
		}
		if len(got.Group) == 0 || got.Group[0] != len(got.Select) {
			t.Errorf("incorrect group position: %s: %v", sql, got.Group)
		}
	}
	for _, sql := range []string{
		`select orders[1].amount from records group by orders[2].amount`,
		`select attrs['a'].amount from records group by attrs['b'].amount`,
		`select profile.spending.total from records group by profile.other.total`,
		`select profile.spending.total from records group by "Profile".spending.total`,
		`select r.orders[1].amount from records r join records s on true group by s.orders[1].amount`,
		`select r.orders[1].amount from records r join records s on true group by orders[1].amount`,
		`select o.region from orders o group by unknown.region`,
		`select orders[1 + 1].amount as amount from records group by orders[1 + 2].amount`,
		`select case when orders[1].amount > 0 then profile.spending.total else orders[2].amount end as value from records group by case when orders[2].amount > 0 then profile.spending.total else orders[2].amount end`,
	} {
		if _, err := ToQuestion(parsed(t, sql), nestedDeclared()); err == nil {
			t.Errorf("different accesses must not be treated as the same group: %s", sql)
		}
	}
	q := parsed(t, `select region from orders o group by region`)
	q.Group[0].From = "unknown"
	if _, err := ToQuestion(q, declared()); err == nil {
		t.Error("a single source must not ignore an unknown From in manually constructed IR")
	}
}

func TestDerivedAccessKeysStaySingleNames(t *testing.T) {
	for _, sql := range []string{
		`select x.* from (select profile.spending.total, orders[1].amount from records) x`,
		`with c as (select profile.spending.total, orders[1].amount from records) select c.* from c`,
		`select x."profile.spending.total", x."orders[1].amount" from (select profile.spending.total, orders[1].amount from records) x`,
	} {
		got, err := ToQuestion(parsed(t, sql), nestedDeclared())
		if err != nil {
			t.Fatal(err)
		}
		for at, key := range []string{"profile.spending.total", "orders[1].amount"} {
			e := got.Select[at].Expr
			if e.Kind != domain.ExprColumn || e.Name != key || got.Select[at].Key != key || len(e.Args) != 0 {
				t.Fatalf("derived key was split again: %+v", got.Select[at])
			}
		}
	}
	got, err := ToQuestion(parsed(t, `select * from records`), nestedDeclared())
	if err != nil || len(got.Select) != len(nestedDeclared()["records"].Columns) {
		t.Fatalf("star must expand only top-level declarations: %+v: %v", got, err)
	}
	got, err = ToQuestion(parsed(t, `select profile.spending.total from (select * from records) x`), nestedDeclared())
	if err != nil || got.Select[0].Key != "profile.spending.total" {
		t.Fatalf("derived star must preserve declared root columns: %+v: %v", got, err)
	}
	got, err = ToQuestion(parsed(t, `select profile.spending.total, profile.tax.total from records`), nestedDeclared())
	if err != nil || got.Select[0].Key != "profile.spending.total" || got.Select[1].Key != "profile.tax.total" {
		t.Fatalf("different full paths with the same final segment must not conflict: %+v: %v", got, err)
	}
}

func TestAccessIRSchemaAndMalformedNodes(t *testing.T) {
	branches := (domain.Expr{}).SchemaDef()["oneOf"].([]any)
	seen := map[string]bool{}
	for _, raw := range branches {
		branch := raw.(map[string]any)
		properties := branch["properties"].(map[string]any)
		kind := properties["kind"].(map[string]any)["const"].(string)
		seen[kind] = true
		if kind != domain.ExprField && kind != domain.ExprIndex {
			continue
		}
		n := 2
		if kind == domain.ExprField {
			n = 1
			if _, ok := properties["field"]; !ok {
				t.Fatal("field schema is missing the field name")
			}
		}
		args := properties["args"].(map[string]any)
		if args["minItems"] != n || args["maxItems"] != n || branch["additionalProperties"] != false {
			t.Fatalf("access node schema is not strict: %+v", branch)
		}
		for _, foreign := range []string{"name", "from", "grain", "zone", "query", "fn", "op", "whens", "else", "type", "value"} {
			if _, ok := properties[foreign]; ok {
				t.Fatalf("%s exposes field %s from another kind", kind, foreign)
			}
		}
	}
	for _, kind := range domain.ExprKinds() {
		if !seen[kind] {
			t.Errorf("schema is missing %s", kind)
		}
	}
	base := Expr{Kind: domain.ExprColumn, Name: "profile"}
	literal := Expr{Kind: domain.ExprLiteral, Type: "number", Value: "1"}
	for _, e := range []Expr{
		{Kind: domain.ExprField, Field: "x"},
		{Kind: domain.ExprField, Field: "x", Args: []Expr{base, base}},
		{Kind: domain.ExprField, Args: []Expr{base}},
		{Kind: domain.ExprField, Field: "x", From: "r", Args: []Expr{base}},
		{Kind: domain.ExprIndex, Args: []Expr{base}},
		{Kind: domain.ExprIndex, Field: "x", Args: []Expr{base, literal}},
		{Kind: domain.ExprIndex, Args: []Expr{base, {}}},
		{Kind: domain.ExprColumn, Name: "profile", Args: []Expr{base}},
		{Kind: domain.ExprCall, Fn: "sum", Name: "profile", Args: []Expr{base}},
		{Kind: "unknown"},
	} {
		q := parsed(t, `select profile from records`)
		q.Select[0] = Projection{Expr: e, As: "explicit"}
		if _, err := ToQuestion(q, nestedDeclared()); err == nil {
			t.Errorf("malformed nodes must be refused: %+v", e)
		}
	}
	q := parsed(t, `select profile from records`)
	q.Where = []Expr{{Kind: domain.ExprIndex, Args: []Expr{base, {Query: q}}}}
	if _, err := ToQuestion(q, nestedDeclared()); err == nil || !strings.Contains(err.Error(), "expression subqueries") {
		t.Fatalf("subqueries inside an index must be refused: %v", err)
	}
	if _, err := ToQuestion(nil, nil); err == nil {
		t.Fatal("nil question must be refused")
	}
}

func TestAccessCopyEqualityAndOutputName(t *testing.T) {
	column := domain.Expr{Kind: domain.ExprColumn, Name: "orders", From: "r", Zone: "UTC"}
	e := domain.Expr{Kind: domain.ExprField, Field: "Amount.Total", Args: []domain.Expr{{
		Kind: domain.ExprIndex, Args: []domain.Expr{column, {Kind: domain.ExprLiteral, Type: "number", Value: "1"}},
	}}}
	if want := "orders[1].Amount.Total"; e.OutputName() != want {
		t.Fatalf("OutputName: %q, want %q", e.OutputName(), want)
	}
	if !sameExpr(e, e) || !reflect.DeepEqual(local(e).Args[0].Args[0], local(column)) {
		t.Fatal("IR copying or equality is out of sync")
	}
	copy := groupExpr(e, []Relation{{Dataset: "records", As: "r"}})
	if e.Args[0].Args[0].From != "r" || copy.Args[0].Args[0].From != "" {
		t.Fatal("GROUP normalization changed the original tree")
	}
	if sameExpr(e, copy) {
		t.Fatal("equality ignores the source")
	}
	copy = groupExpr(e, nil)
	copy.Field = "Other"
	if sameExpr(e, copy) {
		t.Fatal("equality ignores the field")
	}
	copy = groupExpr(e, nil)
	copy.Args[0].Args[1].Value = "2"
	if sameExpr(e, copy) {
		t.Fatal("equality ignores the index selector")
	}
	copy = groupExpr(e, nil)
	copy.Args[0].Args[0].Zone = "Asia/Shanghai"
	if sameExpr(e, copy) {
		t.Fatal("equality ignores the zone")
	}
	encoded, err := json.Marshal(e)
	if err != nil || !strings.Contains(string(encoded), `"field":"Amount.Total"`) {
		t.Fatalf("field JSON is out of sync: %s: %v", encoded, err)
	}
	for _, malformed := range []domain.Expr{
		{Kind: domain.ExprField, Field: "x"},
		{Kind: domain.ExprIndex, Args: []domain.Expr{column}},
		{Kind: domain.ExprIndex, Args: []domain.Expr{column, {Kind: domain.ExprColumn, Name: "selector"}}},
		{Kind: domain.ExprCall, Fn: "sum", Args: []domain.Expr{column}},
		{Kind: domain.ExprColumn, Name: "orders", Query: &domain.Question{}},
	} {
		if key := malformed.OutputName(); key != "" {
			t.Errorf("expression without a default name was named: %+v: %s", malformed, key)
		}
	}
}

func TestToQuestion(t *testing.T) {
	t.Run("an answer over one dataset", func(t *testing.T) {
		got := asQuestion(t, `select region, sum(amount) as total from "orders" `+
			`where region = 'x' group by region order by total desc limit 10`)
		want := "select region region, sum(amount) total from orders " +
			"where (region = 'x') group by 1 order by total desc limit 10"
		if line := qshape(got); line != want {
			t.Errorf("got\n  %s\nwant\n  %s", line, want)
		}
		// The group is a position because that is what a question groups by, and the select list is
		// what everything else points into.
		if len(got.Group) != 1 || got.Group[0] != 1 {
			t.Errorf("group: got %v", got.Group)
		}
	})

	t.Run("a join stays a join", func(t *testing.T) {
		got := asQuestion(t, `select o.order_id from "orders" o `+
			`left join "cohorts" c on o.order_id = c.user_id`)
		want := "select o.order_id order_id from orders o " +
			"left join cohorts c on (o.order_id = c.user_id)"
		if line := qshape(got); line != want {
			t.Errorf("got\n  %s\nwant\n  %s", line, want)
		}
	})

	t.Run("a question in brackets becomes a source", func(t *testing.T) {
		got := asQuestion(t, `select x.order_id from (select order_id from "orders" where region = 'x') x`)
		if got.From.Query == nil {
			t.Fatalf("the derived table was flattened: %s", qshape(got))
		}
		if want := "select order_id order_id from orders where (region = 'x')"; qshape(got.From.Query) != want {
			t.Errorf("inner: got %s, want %s", qshape(got.From.Query), want)
		}
	})

	// A group is a position in the answer, so a column that is grouped and not selected has nowhere
	// to be written down. Refusing says that; quietly dropping it would drop the grouping.
	t.Run("a group the answer does not carry", func(t *testing.T) {
		q := parsed(t, `select sum(amount) as total from "orders" group by region`)
		_, err := ToQuestion(q, declared())
		if err == nil || !strings.Contains(err.Error(), "names something the answer does not carry") {
			t.Errorf("got %v", err)
		}
	})

	// `group by 1` is SQL for "the first entry", and it is how every generator writes it.
	t.Run("a group by position", func(t *testing.T) {
		got := asQuestion(t, `select region, sum(amount) as total from "orders" group by 1`)
		if len(got.Group) != 1 || got.Group[0] != 1 {
			t.Errorf("group: got %v, want [1]", got.Group)
		}
	})

	t.Run("a position the answer does not have", func(t *testing.T) {
		q := parsed(t, `select region from "orders" group by 5`)
		_, err := ToQuestion(q, declared())
		if err == nil || !strings.Contains(err.Error(), "is not a position in this answer") {
			t.Errorf("got %v", err)
		}
	})

	// One source needs no name, so the two spellings of the same column are the same group.
	t.Run("the same column, written two ways", func(t *testing.T) {
		got := asQuestion(t, `select t.region, sum(t.amount) as total from "orders" t group by region`)
		if len(got.Group) != 1 || got.Group[0] != 1 {
			t.Errorf("group: got %v, want [1]", got.Group)
		}
	})

	t.Run("two entries under one name", func(t *testing.T) {
		q := parsed(t, `select region as x, channel as x from "orders"`)
		_, err := ToQuestion(q, declared())
		if err == nil || !strings.Contains(err.Error(), "two entries are carried under `x`") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("an entry with no name", func(t *testing.T) {
		q := parsed(t, `select amount + 1 from "orders"`)
		_, err := ToQuestion(q, declared())
		if err == nil || !strings.Contains(err.Error(), "needs a name") {
			t.Errorf("got %v", err)
		}
	})

	// A cross join is every pair, written down rather than inferred: it lowers to a join with no
	// condition, which is what a date spine times a list of channels is.
	t.Run("a cross join", func(t *testing.T) {
		got := asQuestion(t, `select a.order_id from "orders" a cross join "cohorts" c`)
		if len(got.Joins) != 1 || got.Joins[0].Kind != domain.JoinCross || len(got.Joins[0].On.Args) != 0 {
			t.Errorf("got %+v", got.Joins)
		}
		if want := "select a.order_id order_id from orders a cross join cohorts c"; qshape(got) != want {
			t.Errorf("got %s, want %s", qshape(got), want)
		}
	})
}

func TestToQuestionBareJoins(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "SELECT reads a right-side column outside ON",
			sql:  `select o.order_id, c.cohort from orders o left join cohorts c on o.order_id = c.user_id`,
			want: "select o.order_id order_id, c.cohort cohort from orders o left join cohorts c on (o.order_id = c.user_id)",
		},
		{
			name: "WHERE reads a right-side column outside ON",
			sql:  `select o.order_id from orders o join cohorts c on o.order_id = c.user_id where c.cohort = 'paid'`,
			want: "select o.order_id order_id from orders o inner join cohorts c on (o.order_id = c.user_id) where (c.cohort = 'paid')",
		},
		{
			name: "ORDER reads an unselected right-side column outside ON",
			sql:  `select o.order_id from orders o join cohorts c on o.order_id = c.user_id order by c.cohort desc`,
			want: "select o.order_id order_id from orders o inner join cohorts c on (o.order_id = c.user_id) order by c.cohort desc",
		},
		{
			name: "later ON reads an earlier right-side column outside its ON",
			sql: `select c.cohort, r.region from orders o join cohorts c on o.order_id = c.user_id ` +
				`left join orders r on c.cohort = r.region where r.amount > 1 order by c.cohort, r.order_id desc`,
			want: "select c.cohort cohort, r.region region from orders o inner join cohorts c on (o.order_id = c.user_id) " +
				"left join orders r on (c.cohort = r.region) where (r.amount > 1) order by c.cohort, r.order_id desc",
		},
		{
			name: "CROSS JOIN preserves right-side columns and later references",
			sql: `select c.cohort from orders o cross join cohorts c ` +
				`join orders r on c.user_id = r.order_id where c.cohort = 'paid' order by c.user_id desc`,
			want: "select c.cohort cohort from orders o cross join cohorts c " +
				"inner join orders r on (c.user_id = r.order_id) where (c.cohort = 'paid') order by c.user_id desc",
		},
		{
			name: "CROSS JOIN right-side star does not become a constant projection",
			sql:  `select c.* from orders o cross join cohorts c`,
			want: "select c.user_id user_id, c.cohort cohort from orders o cross join cohorts c",
		},
		{
			name: "preserve duplicate rows without right-side column references",
			sql:  `select count(*) as n from orders o join cohorts c on o.order_id = c.user_id`,
			want: "select count(*) n from orders o inner join cohorts c on (o.order_id = c.user_id)",
		},
		{
			name: "ON TRUE neither expands declarations nor deduplicates",
			sql:  `select o.order_id from orders o join cohorts c on true`,
			want: "select o.order_id order_id from orders o inner join cohorts c on true",
		},
		{
			name: "JOIN without aliases preserves source names",
			sql:  `select cohorts.cohort from orders join cohorts on orders.order_id = cohorts.user_id`,
			want: "select cohorts.cohort cohort from orders inner join cohorts on (orders.order_id = cohorts.user_id)",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			q := parsed(t, one.sql)
			got, err := ToQuestion(q, declared())
			if err != nil {
				t.Fatal(err)
			}
			if line := qshape(got); line != one.want {
				t.Errorf("got\n  %s\nwant\n  %s", line, one.want)
			}
			if got.From != (domain.Source{Dataset: q.From[0].Dataset, As: q.From[0].As}) {
				t.Errorf("base source: %+v", got.From)
			}
			if len(got.Group) != 0 {
				t.Errorf("unexpected grouping changes duplicate rows: %v", got.Group)
			}
			if len(got.Joins) != len(q.From)-1 {
				t.Fatalf("joins: got %d, want %d", len(got.Joins), len(q.From)-1)
			}
			for at, join := range got.Joins {
				rel := q.From[at+1]
				if join.Source != (domain.Source{Dataset: rel.Dataset, As: rel.As}) || join.As != rel.As {
					t.Errorf("join %d introduced a projection or grouping, or changed its alias: %+v", at, join)
				}
			}
		})
	}

	t.Run("bare JOIN needs no declaration lookup for implicit projections", func(t *testing.T) {
		q := parsed(t, `select o.order_id from orders o join cohorts c on true cross join other x`)
		got, err := ToQuestion(q, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Joins) != 2 || got.Joins[0].Source.Dataset != "cohorts" || got.Joins[1].Source.Dataset != "other" {
			t.Errorf("got %+v", got.Joins)
		}
	})
}

func TestToQuestionDerivedJoin(t *testing.T) {
	for _, one := range []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "preserve only explicit SQL grouping",
			sql: `select o.order_id, c.cohort from orders o left join ` +
				`(select user_id, cohort from cohorts group by 1, 2) c on o.order_id = c.user_id`,
			want: "select user_id user_id, cohort cohort from cohorts group by 1, 2",
		},
		{
			name: "ungrouped derived tables gain no synthetic grouping",
			sql: `select o.order_id, c.cohort from orders o join ` +
				`(select user_id, cohort from cohorts) c on o.order_id = c.user_id`,
			want: "select user_id user_id, cohort cohort from cohorts",
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			got := asQuestion(t, one.sql)
			if len(got.Joins) != 1 || got.Joins[0].Source.Query == nil {
				t.Fatalf("derived join lost: %+v", got.Joins)
			}
			if got.Joins[0].Source.Dataset != "" || got.Joins[0].Source.As != "c" || got.Joins[0].As != "c" {
				t.Errorf("source: %+v", got.Joins[0])
			}
			if inner := qshape(got.Joins[0].Source.Query); inner != one.want {
				t.Errorf("got %s, want %s", inner, one.want)
			}
			if len(got.Group) != 0 {
				t.Errorf("unexpected outer group: %v", got.Group)
			}
		})
	}
}

func TestToQuestionOrder(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "normalize positions and aliases while preserving direction and duplicates",
			sql: `select o.region as Area, sum(o.amount) as Total from orders o group by 1 ` +
				`order by 2 desc, AREA asc, 1 desc, Total`,
			want: "select o.region area, sum(o.amount) total from orders o group by 1 order by total desc, area, area desc, total",
		},
		{
			name: "positions after star expansion",
			sql:  `select C.* from orders O cross join cohorts C order by 2 desc, 1`,
			want: "select c.user_id user_id, c.cohort cohort from orders o cross join cohorts c order by cohort desc, user_id",
		},
		{
			name: "aliases take precedence while qualified and unselected columns retain sources",
			sql:  `select o.region as amount from orders o order by amount, o.amount desc, o.order_id`,
			want: "select o.region amount from orders o order by amount, o.amount desc, o.order_id",
		},
		{
			name: "computed selection positions resolve to keys, not constants",
			sql:  `select amount + 1 as Next from orders order by 1 desc, Next`,
			want: "select (amount + 1) next from orders order by next desc, next",
		},
		{
			name: "quoted aliases preserve case",
			sql:  `select region as "Area" from orders order by 1, "Area" desc`,
			want: "select region Area from orders order by Area, Area desc",
		},
		{
			name: "nested questions normalize order positions independently",
			sql:  `select x.region from (select region from orders order by 1 desc) x order by 1`,
			want: "select x.region region from (select region region from orders order by region desc) x order by region",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			q := parsed(t, one.sql)
			before := shape(q)
			got, err := ToQuestion(q, declared())
			if err != nil {
				t.Fatal(err)
			}
			if line := qshape(got); line != one.want {
				t.Errorf("got\n  %s\nwant\n  %s", line, one.want)
			}
			if shape(q) != before {
				t.Error("conversion changed the parsed input")
			}
		})
	}
	for _, n := range []string{"0", "-1", "3"} {
		t.Run("refuse out-of-range order position "+n, func(t *testing.T) {
			q := parsed(t, `select region, amount from orders order by `+n)
			_, err := ToQuestion(q, declared())
			refusal, ok := err.(*Error)
			if !ok || refusal.Clause != "order" || !strings.Contains(refusal.Message, "is not a position in this answer") {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestToQuestionIdentifiers(t *testing.T) {
	for _, one := range []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "quoted source aliases and columns preserve case",
			sql: `select "O"."Order_ID", "C"."Cohort" from "Orders" "O" ` +
				`join "Cohorts" "C" on "O"."Order_ID" = "C"."User_ID" order by "C"."Cohort"`,
			want: "select O.Order_ID Order_ID, C.Cohort Cohort from Orders O " +
				"inner join Cohorts C on (O.Order_ID = C.User_ID) order by C.Cohort",
		},
		{
			name: "quoted and bare aliases remain distinct",
			sql:  `select region as "X", amount as x from orders order by "X", X desc`,
			want: "select region X, amount x from orders order by X, x desc",
		},
		{
			name: "case normalization preserves explicit grouping without grouping JOINs",
			sql: `SELECT C.Cohort, COUNT(*) AS N FROM Orders O JOIN Cohorts C ` +
				`ON O.Order_ID = C.User_ID GROUP BY c.COHORT ORDER BY N DESC`,
			want: "select c.cohort cohort, count(*) n from orders o inner join cohorts c " +
				"on (o.order_id = c.user_id) group by 1 order by n desc",
		},
	} {
		t.Run(one.name, func(t *testing.T) {
			got := asQuestion(t, one.sql)
			if line := qshape(got); line != one.want {
				t.Errorf("got\n  %s\nwant\n  %s", line, one.want)
			}
		})
	}
	t.Run("bare aliases still reject duplicates after case normalization", func(t *testing.T) {
		q := parsed(t, `select region as X, amount as x from orders`)
		_, err := ToQuestion(q, declared())
		if err == nil || !strings.Contains(err.Error(), "two entries are carried under `x`") {
			t.Errorf("got %v", err)
		}
	})
}

func TestToQuestionExpressionSubqueriesRefused(t *testing.T) {
	inner := parsed(t, `select user_id from cohorts`)
	for _, one := range []struct {
		name string
		expr Expr
	}{
		{"EXISTS", Expr{Kind: domain.ExprExists, Query: inner}},
		{"EXISTS without a subtree", Expr{Kind: domain.ExprExists}},
		{"IN subquery", binary(domain.OpIn, Expr{Kind: domain.ExprColumn, Name: "order_id"}, Expr{Query: inner})},
		{"another expression carrying a subquery", Expr{Kind: domain.ExprColumn, Name: "order_id", Query: inner}},
		{"subquery in a CASE condition", Expr{Kind: domain.ExprCase, Whens: []When{{Cond: Expr{Kind: domain.ExprExists, Query: inner}, Then: Expr{Kind: domain.ExprLiteral, Type: "number", Value: "1"}}}}},
		{"subquery in a CASE result", Expr{Kind: domain.ExprCase, Whens: []When{{Cond: Expr{Kind: domain.ExprLiteral, Type: "boolean", Value: "true"}, Then: Expr{Query: inner}}}}},
		{"subquery in CASE ELSE", Expr{Kind: domain.ExprCase, Whens: []When{{Cond: Expr{Kind: domain.ExprLiteral, Type: "boolean", Value: "true"}, Then: Expr{Kind: domain.ExprLiteral, Type: "number", Value: "1"}}}, Else: &Expr{Query: inner}}},
	} {
		t.Run(one.name, func(t *testing.T) {
			q := parsed(t, `select order_id from orders`)
			q.Where = []Expr{one.expr}
			_, err := ToQuestion(q, declared())
			if err == nil || !strings.Contains(err.Error(), "expression subqueries") {
				t.Errorf("got %v", err)
			}
		})
	}
}
