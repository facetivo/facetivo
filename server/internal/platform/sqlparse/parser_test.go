package sqlparse

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// The cases are written as statement in, one line out. The line is the tree, flattened: it says
// what was understood in the same order a reader would check it, and a refusal is a case with a
// message instead of a line. Comparing one line rather than a struct keeps the expectation in the
// test where somebody can read it.

func TestPostfixPaths(t *testing.T) {
	for _, sql := range []string{
		`select profile.spending.total from records`,
		`select orders[1].amount from records`,
		`select orders[1][2].amount from records`,
		`select (orders[1]).amount from records`,
		`select coalesce(profile, other).spending[1].amount as total from records`,
		`select (profile).spending.total from records`,
		`select attrs['a''b'][true][1e2].value from records`,
		`select (case when active then profile else other end).amount as amount from records`,
	} {
		t.Run(sql, func(t *testing.T) {
			q := parsed(t, sql)
			e := q.Select[0].Expr
			if e.Kind != domain.ExprField || len(e.Args) != 1 || e.Field == "" {
				t.Fatalf("not a postfix field access tree: %+v", e)
			}
			if e.Name != "" || e.From != "" {
				t.Fatalf("parser prematurely treated a field as a source: %+v", e)
			}
		})
	}
	q := parsed(t, `select "Profile"."Spend.Total"."Amount" from records`)
	e := q.Select[0].Expr
	if e.Field != "Amount" || e.Args[0].Field != "Spend.Total" || e.Args[0].Args[0].Name != "Profile" {
		t.Fatalf("quoted field case or dots were changed: %+v", e)
	}
	q = parsed(t, `select orders[1 + selector * 2].amount from records`)
	index := q.Select[0].Expr.Args[0]
	if index.Kind != domain.ExprIndex || len(index.Args) != 2 || index.Args[1].Op != domain.OpAdd ||
		index.Args[1].Args[1].Op != domain.OpMul {
		t.Fatalf("incorrect selector precedence: %+v", index)
	}
	for _, sql := range []string{
		`select orders[] from records`,
		`select orders[1, 2] from records`,
		`select orders[1 from records`,
		`select orders[1]. from records`,
		`select orders[(select amount from records)] from records`,
		`select (with x as (select amount from records) select amount from x) from records`,
		`select profile from schema.records`,
	} {
		if _, err := Parse(sql); err == nil {
			t.Errorf("malformed access or unsupported syntax must be refused: %s", sql)
		}
	}
}

func TestReads(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			// A definition names its columns. What a dataset holds is its contract: it is approved by
			// somebody and audited by somebody else, so it cannot be "whatever the source has today".
			name: "a dataset's own statement",
			sql:  `SELECT * FROM "shop-orders-pg" WHERE is_paid`,
			want: "select * from shop-orders-pg where is_paid",
		},
		{
			name: "an answer over one table",
			sql: "select region, sum(amount) as amount from shop_orders " +
				"group by region order by amount desc limit 100",
			want: "select region, sum(amount) amount from shop_orders " +
				"group by region order by amount desc limit 100",
		},
		{
			name: "a join, both sides named",
			sql:  "select o.id, p.cohort from orders o left join paid p on o.id = p.id",
			want: "select o.id, p.cohort from orders o left join paid p on (o.id = p.id)",
		},
		{
			name: "a bare join is an inner one",
			sql:  "select a from t join u on t.id = u.id",
			want: "select a from t inner join u on (t.id = u.id)",
		},
		{
			// `and` binds tighter than `or`, which is the one thing a reader of this grammar has to
			// get right: the other way round answers a different question on the same rows.
			name: "or is looser than and",
			sql:  "select a from t where a or b and c",
			want: "select a from t where (a or (b and c))",
		},
		{
			// `not` is above the comparison, not below it: `not a = 1` is `not (a = 1)`.
			name: "not is looser than a comparison",
			sql:  "select a from t where not a = 1",
			want: "select a from t where not((a = 1))",
		},
		{
			// The same spelling in a statement that also groups and orders, which is where it was
			// met: a filter on a partition column, counting rows per pair, newest first.
			name: "a date keyword in a statement that groups",
			sql: "select a, b, count(*) as n from t " +
				"where at = date '2026-11-10' group by 1,2 order by n desc",
			want: "select a, b, count(*) n from t " +
				"where (at = '2026-11-10') group by 1, 2 order by n desc",
		},
		{
			// A person writes a moment with the keyword in front of it, and so does a model. What the
			// engine does with the string is decided by the column it is compared against, so the
			// keyword is read and the value is the string it quotes.
			name: "a date written with its keyword",
			sql:  "select a from t where d = date '2026-11-10'",
			want: "select a from t where (d = '2026-11-10')",
		},
		{
			name: "a timestamp, and a time, read the same way",
			sql:  "select a from t where at >= timestamp '2026-11-10 09:00:00' and clock < time '18:00'",
			want: "select a from t where (at >= '2026-11-10 09:00:00') and (clock < '18:00')",
		},
		{
			// The keyword is only a keyword in front of a string: a column called `date` is a column.
			name: "a column called date",
			sql:  "select date from t where date = '2026-11-10'",
			want: "select date from t where (date = '2026-11-10')",
		},
		{
			name: "between is two comparisons",
			sql:  "select a from t where x between 1 and 2",
			want: "select a from t where (x >= 1) and (x <= 2)",
		},
		{
			name: "not in",
			sql:  "select a from t where x not in (1, 2)",
			want: "select a from t where (x not in [1, 2])",
		},
		{
			name: "is not null",
			sql:  "select a from t where x is not null",
			want: "select a from t where is_not_null(x)",
		},
		{
			// An aggregate with a second argument: the percentile's share is part of the choice.
			name: "a percentile",
			sql:  "select percentile(x, 0.99) as p from t group by region",
			want: "select percentile(x, 0.99) p from t group by region",
		},
		{
			// `count(distinct …)` is one aggregate in this tree, so it arrives as one call.
			name: "a count of distinct values",
			sql:  "select count(distinct region) as n from t",
			want: "select count_distinct(region) n from t",
		},
		{
			name: "count of rows",
			sql:  "select count(*) as n from t",
			want: "select count(*) n from t",
		},
		{
			name: "a case",
			sql:  "select case when a > 1 then 'big' else 'small' end as size from t",
			want: "select case when (a > 1) then 'big' else 'small' size from t",
		},
		{
			// A comment is not part of the statement, and a quoted name is a name rather than a
			// keyword: a dataset may hold a column called `from`.
			name: "comments and quoted names",
			sql:  "select \"from\", `x` -- trailing\nfrom t",
			want: "select from, x from t",
		},
		{
			// A question in brackets is a relation, and the same query nested — no second grammar.
			name: "a question standing where a table would",
			sql:  "select x.a from (select a, b from u where b > 1) x",
			want: "select x.a from (select a, b from u where (b > 1)) x",
		},
		{
			// A bare identifier is case-insensitive in SQL; a quoted one is spelled as written, which
			// is the only reason to quote it.
			name: "a name written in capitals",
			sql:  `SELECT REGION, Amount FROM "orders" GROUP BY Region`,
			want: "select region, amount from orders group by region",
		},
		{
			name: "a quoted name keeps its case",
			sql:  `select "Region" from "orders"`,
			want: "select Region from orders",
		},
		{
			name: "implicit table aliases and qualifiers normalize consistently",
			sql:  `SELECT O.Region, C.Cohort FROM Orders O JOIN Cohorts C ON O.Order_ID = C.User_ID ORDER BY C.Cohort`,
			want: "select o.region, c.cohort from orders o inner join cohorts c on (o.order_id = c.user_id) order by c.cohort",
		},
		{
			name: "explicit table aliases and star qualifiers normalize consistently",
			sql:  `SELECT O.* FROM Orders AS O`,
			want: "select o.* from orders o",
		},
		{
			name: "quoted implicit aliases and stars preserve case",
			sql:  `select "O".* from "Orders" "O"`,
			want: "select O.* from Orders O",
		},
		{
			name: "derived table implicit aliases normalize",
			sql:  `select X.Region from (select Region from Orders) X`,
			want: "select x.region from (select region from orders) x",
		},
		{
			name: "quoted explicit aliases and column names preserve case",
			sql:  `select "O"."Region" as "Area" from "Orders" as "O" order by "Area"`,
			want: "select O.Region Area from Orders O order by Area",
		},
		{
			name: "a star over a question in brackets",
			sql:  "select x.* from (select a, b from u) x",
			want: "select x.* from (select a, b from u) x",
		},
		{
			// `*` is a name for the columns the dataset declares, so it is read rather than refused:
			// what it expands to is resolution's answer, not the physical table's.
			name: "every column the dataset declares",
			sql:  "select * from t",
			want: "select * from t",
		},
		{
			name: "every column of one source",
			sql:  "select t.* from t",
			want: "select t.* from t",
		},
		{
			name: "limit and offset",
			sql:  "select a from t limit 10 offset 5",
			want: "select a from t limit 10 offset 5",
		},
		{
			name: "positive LIMIT permits zero OFFSET",
			sql:  "select a from t limit 1 offset 0",
			want: "select a from t limit 1",
		},
		{
			name: "a trailing semicolon",
			sql:  "select a from t;",
			want: "select a from t",
		},
		{
			// A statement as somebody would actually write one: two levels, a condition with time in
			// it, a list, a group, a group condition and an order over a number it named.
			name: "the whole shape at once",
			sql: "SELECT region, channel, sum(amount) AS revenue, count(*) AS orders " +
				`FROM "shop-orders-pg" ` +
				"WHERE ordered_at >= '2026-01-01' AND channel IN ('web', 'app') " +
				"GROUP BY region, channel HAVING sum(amount) > 1000 ORDER BY revenue DESC LIMIT 20",
			want: "select region, channel, sum(amount) revenue, count(*) orders " +
				"from shop-orders-pg " +
				"where (ordered_at >= '2026-01-01') and (channel in ['web', 'app']) " +
				"group by region, channel having (sum(amount) > 1000) order by revenue desc limit 20",
		},
		{
			name: "a chain of three",
			sql: "select o.id, u.name, c.cohort from orders o " +
				"join users u on o.user_id = u.id " +
				"left join cohorts c on c.user_id = u.id " +
				"where u.active",
			want: "select o.id, u.name, c.cohort from orders o " +
				"inner join users u on (o.user_id = u.id) " +
				"left join cohorts c on (c.user_id = u.id) " +
				"where u.active",
		},
		{
			name: "a null test and an inequality",
			sql:  "select a from t where a is null or b <> 'x'",
			want: "select a from t where (is_null(a) or (b <> 'x'))",
		},
		{
			name: "arithmetic binds tighter than a comparison",
			sql:  "select a from t where a + b * 2 >= 10",
			want: "select a from t where ((a + (b * 2)) >= 10)",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got, err := Parse(one.sql)
			if err != nil {
				t.Fatalf("%v", err)
			}
			if line := shape(got); line != one.want {
				t.Errorf("got\n  %s\nwant\n  %s", line, one.want)
			}
		})
	}
}

// A refusal is a result, and the two things that make it usable are which part of the statement
// failed and where. Both are asserted here: a message nobody can act on is the same as no message.
func TestRefuses(t *testing.T) {
	cases := []struct {
		name   string
		sql    string
		clause string
		want   string
	}{
		{"a union", "select a from a union select a from b", "", "a set operation is not read here"},
		{"distinct", "select distinct a from t", "", "`distinct` is not read here"},
		// A question in brackets is a source now, so the only thing in brackets that is still
		// refused is a join, which has no projection to stand on.
		// The other thing that arrives in brackets is a join written as a tree, and it is refused for
		// the same reason — `from` here is a chain — so the message is about that and not about a
		// subquery nobody wrote.
		{"a join in brackets", "select a from t join (u left join v on u.id = v.id) on t.id = u.id",
			"from", "a join in brackets is not read here"},
		{"a question with no name", "select * from (select a from u)", "from", "needs a name"},

		// `from a, b` is standard SQL for a cross product, and a second way to write `cross join`.
		{"a comma in from", "select a from t, u where t.id = u.id", "from", "a comma in `from` is a cross product"},
		{"a subquery as a value", "select a from t where a = (select 1)", "where", "a subquery is not read here yet"},
		{"a subquery after in", "select a from t where a in (select b from u)", "where", "a subquery after `in`"},
		{"an existence test", "select a from t where exists (select b from u)", "where", "`exists` is not read here"},
		{"negated EXISTS is refused", "select a from t where not exists (select b from u)", "where", "`exists` is not read here"},
		{"negated IN subquery is refused", "select a from t where a not in (select b from u)", "where", "a subquery after `in`"},
		{"EXISTS in JOIN ON is refused", "select a from t join u on exists (select b from v)", "from", "`exists` is not read here"},
		{"condition subquery in a derived table is refused", "select x.a from (select a from t where a in (select b from u)) x", "where", "a subquery after `in`"},
		{"explicit LIMIT 0", "select a from t limit 0", "limit", "`limit 0` cannot be represented"},
		{"explicit LIMIT 00", "select a from t limit 00 offset 2", "limit", "`limit 0` cannot be represented"},
		{"aggregate LIMIT 0", "select count(*) as n from t limit 0", "limit", "`limit 0` cannot be represented"},
		{"derived table LIMIT 0", "select x.a from (select a from t limit 0) x", "limit", "`limit 0` cannot be represented"},
		{"a window function", "select sum(a) over () from t", "select", "a window function (`over`)"},
		{"a distinct sum", "select sum(distinct amount) from t", "select", "the tree has no such aggregate"},
		// The standard's grouping sets are the one `group by` shape this tree has no room for.
		{"a grouping set", "select a from t group by rollup(a)", "group", "a grouping set is several answers"},
		{"group by all", "select a from t group by all", "group", "say which columns group the answer"},
		{"cast", "select cast(a as int) from t", "select", "`cast` is not read here"},
		{"a null value", "select a from t where a = null", "where", "`null` is not a value here"},
		// The coordinate lives on the dataset row; a statement that named one would be a second way
		// to reach a table, and the ungranted one is the one that would matter.
		{"a table instead of a dataset", "SELECT a FROM analytics.shop_orders WHERE is_paid", "from",
			"a relation is a dataset, not `schema.table`"},
		{"a relation that is not there", "select a from where", "from", "expected a dataset"},
		// Nothing is implied: a statement that named no source is complete only next to the row it
		// is stored in, and then the same text means two things in two datasets.
		{"no source at all", "select a where is_paid", "from", "says where its rows come from"},
		{"a right join", "select a from t right join u on t.id = u.id", "from", "a `right` join is not read here"},
		{"nulls last", "select a from t order by a nulls last", "order", "`nulls first` / `nulls last`"},
		{"a second statement", "select a from t; select a from u", "", "one statement is read at a time"},
		{"string concatenation", "select a from t where a || b = 'x'", "where", "`||` is not read here"},
		{"a join without on", "select a from t join u", "from", "this join needs `on`"},
		{"a join on a shared name", "select a from t join u using (id)", "from", "`using` is not read here"},
		{"a natural join", "select a from t natural join u", "from", "`natural join` is not read here"},
		// The standard spellings this tree has no node for are refused by name, so the message is
		// about the construct rather than about where the reader happened to stop.
		{"fetch first", "select a from t fetch first 10 rows only", "limit", "`fetch first … rows only` is not read here"},
		{"like with an escape", `select a from t where b like 'x%' escape '\'`, "where", "`like … escape` is not read here"},
		{"an aggregate filter", "select sum(a) filter (where b) from t", "select", "`filter (where …)` is not read here"},
		{"is distinct from", "select a from t where a is distinct from b", "where", "`is distinct from` is not read here"},
		{"an empty list", "select a from t where b in ()", "where", "`in ()` has no values in it"},
		{"a negated column", "select a from t where -a = 1", "where", "a negated value is not read here"},
		{"a string never closed", "select 'x from t", "", "a string is never closed"},
		// The reader refuses this before the parser runs, so there is no clause to name.
		{"a character that is not SQL", "select a from t where a = !x", "", "is not part of a statement"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := Parse(one.sql)
			if err == nil {
				t.Fatalf("read, want a refusal: %s", one.sql)
			}
			refusal, ok := err.(*Error)
			if !ok {
				t.Fatalf("want a *sqlparse.Error, got %T", err)
			}
			if !strings.Contains(refusal.Message, one.want) {
				t.Errorf("got %q, want it to mention %q", refusal.Message, one.want)
			}
			if refusal.Clause != one.clause {
				t.Errorf("clause: got %q, want %q", refusal.Clause, one.clause)
			}
			if refusal.Line < 1 || refusal.Column < 1 {
				t.Errorf("no position: line %d, column %d", refusal.Line, refusal.Column)
			}
		})
	}
}

// The position is a point in the reader's own text, so it has to survive a second line and a
// column name that is not ASCII — which is the ordinary case for a question written in Chinese.
func TestPosition(t *testing.T) {
	_, err := Parse("select 1 from t\nwhere \u91d1\u989d = 'x' and")
	refusal, ok := err.(*Error)
	if !ok {
		t.Fatalf("want a *sqlparse.Error, got %T: %v", err, err)
	}
	if refusal.Line != 2 {
		t.Errorf("line: got %d, want 2", refusal.Line)
	}
	if refusal.Column != 19 {
		t.Errorf("column: got %d, want 19 (%s)", refusal.Column, refusal.Error())
	}
}

// shape is the tree flattened into one line: what the statement said, in the order a reader checks
// it. It is not a renderer — `percentile(x, 0.99)` is what somebody wrote, not what any engine will
// be given, and the four spellings that become are pinned in the dialect's own tests. A helper that
// tried to write SQL here would be a second renderer, and the first thing it would get wrong is the
// last thing anybody would notice.
func shape(q *Query) string {
	var b strings.Builder
	b.WriteString("select ")
	for at, one := range q.Select {
		if at > 0 {
			b.WriteString(", ")
		}
		if one.Star {
			if one.From != "" {
				b.WriteString(one.From + ".")
			}
			b.WriteString("*")
			continue
		}
		b.WriteString(describe(one.Expr))
		if one.As != "" {
			b.WriteString(" " + one.As)
		}
	}
	if len(q.From) > 0 {
		b.WriteString(" from ")
	}
	for at, one := range q.From {
		if at > 0 {
			b.WriteString(" ")
		}
		if one.Join != "" {
			b.WriteString(one.Join + " join ")
		}
		if one.Query != nil {
			b.WriteString("(" + shape(one.Query) + ") " + one.As)
			if one.On.Kind != "" {
				b.WriteString(" on " + describe(one.On))
			}
			continue
		}
		b.WriteString(one.Dataset)
		if one.As != "" {
			b.WriteString(" " + one.As)
		}
		if one.On.Kind != "" {
			b.WriteString(" on " + describe(one.On))
		}
	}
	if len(q.Where) > 0 {
		b.WriteString(" where " + describeAll(q.Where))
	}
	if len(q.Group) > 0 {
		b.WriteString(" group by " + describeWith(q.Group, ", "))
	}
	if len(q.Having) > 0 {
		b.WriteString(" having " + describeAll(q.Having))
	}
	for at, one := range q.Order {
		if at == 0 {
			b.WriteString(" order by ")
		} else {
			b.WriteString(", ")
		}
		b.WriteString(describe(one.Expr))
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

func describeAll(exprs []Expr) string { return describeWith(exprs, " and ") }

func describeWith(exprs []Expr, sep string) string {
	parts := make([]string, 0, len(exprs))
	for _, one := range exprs {
		parts = append(parts, describe(one))
	}
	return strings.Join(parts, sep)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// symbol writes an operator the way the statement did, so an expectation reads like SQL.
func symbol(op string) string {
	switch op {
	case domain.OpEq:
		return "="
	case domain.OpNe:
		return "<>"
	case domain.OpGt:
		return ">"
	case domain.OpGte:
		return ">="
	case domain.OpLt:
		return "<"
	case domain.OpLte:
		return "<="
	case domain.OpAdd:
		return "+"
	case domain.OpSub:
		return "-"
	case domain.OpMul:
		return "*"
	case domain.OpDiv:
		return "/"
	case domain.OpMod:
		return "%"
	case domain.OpNotIn:
		return "not in"
	}
	return op
}

func describe(e Expr) string {
	switch e.Kind {
	case domain.ExprColumn:
		if e.From != "" {
			return e.From + "." + e.Name
		}
		return e.Name
	case domain.ExprField:
		return describe(e.Args[0]) + "." + e.Field
	case domain.ExprIndex:
		return describe(e.Args[0]) + "[" + describe(e.Args[1]) + "]"
	case domain.ExprLiteral:
		if e.Type == datasource.TypeText {
			return "'" + e.Value + "'"
		}
		return e.Value
	case domain.ExprCall:
		if len(e.Args) == 0 {
			return e.Fn + "(*)"
		}
		return e.Fn + "(" + describeWith(e.Args, ", ") + ")"
	case domain.ExprBinary:
		parts := make([]string, 0, len(e.Args))
		for _, one := range e.Args {
			parts = append(parts, describe(one))
		}
		return "(" + strings.Join(parts, " "+symbol(e.Op)+" ") + ")"
	case domain.ExprUnary:
		return e.Op + "(" + describe(e.Args[0]) + ")"
	case domain.ExprList:
		parts := make([]string, 0, len(e.Args))
		for _, one := range e.Args {
			parts = append(parts, describe(one))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case domain.ExprCase:
		var b strings.Builder
		b.WriteString("case")
		for _, one := range e.Whens {
			b.WriteString(" when " + describe(one.Cond) + " then " + describe(one.Then))
		}
		if e.Else != nil {
			b.WriteString(" else " + describe(*e.Else))
		}
		return b.String()
	}
	return "?" + e.Kind
}

// The two virtual datasets in the development database are the first real input this reader has.
// Both are the old spelling: one names a physical table, one names a table that is not a dataset.
// They are pinned as they are — a migration has to rewrite both before this layer can take over,
// and a test that quietly accepted them would hide that. The third entry is what the first one
// becomes once it says the same thing in this layer's words.
func TestRealDatasetStatements(t *testing.T) {
	for _, one := range []struct {
		statement string
		want      string
	}{
		{"SELECT * FROM analytics.shop_orders WHERE is_paid", "a relation is a dataset"},
		{`SELECT * FROM "shop-orders-pg" WHERE is_paid`, "select * from shop-orders-pg where is_paid"},
		{"SELECT id, title, created_at FROM conversations", "select id, title, created_at from conversations"},
	} {
		got, err := Parse(one.statement)
		if err == nil {
			// The third one is read, and that is worth pinning: `conversations` is taken as a
			// dataset name, and it is resolution that refuses it when no dataset has that slug.
			if line := shape(got); line != one.want {
				t.Errorf("got\n  %s\nwant\n  %s", line, one.want)
			}
			continue
		}
		if !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: got %q, want it to mention %q", one.statement, err, one.want)
		}
	}
}
