package dialect

import (
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// The helpers here are where a wrong answer hides best: a slice that starts one character late, a
// number that was really a string, a name that closes a statement. Each is checked against the thing
// it reads rather than against a whole statement, so a failure says which one broke.

func TestSliceOf(t *testing.T) {
	cases := []struct {
		layout string
		grain  string
		start  int
		length int
		ok     bool
	}{
		// The ordinary layouts, and the three grains a string can hold.
		{"2006-01-02", domain.GrainYear, 1, 4, true},
		{"2006-01-02", domain.GrainMonth, 1, 7, true},
		{"2006-01-02", domain.GrainDay, 1, 10, true},
		{"2006-01-02 15:04:05", domain.GrainMonth, 1, 7, true},
		{"2006-01-02 15:04:05", domain.GrainDay, 1, 10, true},
		{"2006-01", domain.GrainYear, 1, 4, true},
		{"2006-01", domain.GrainMonth, 1, 7, true},
		// A month with no day in the layout has no day to cut out of it.
		{"2006-01", domain.GrainDay, 0, 0, false},
		// A week and a quarter are not substrings of anything.
		{"2006-01-02", domain.GrainWeek, 0, 0, false},
		{"2006-01-02", domain.GrainQuarter, 0, 0, false},
		{"2006-01-02", domain.GrainHour, 0, 0, false},
		// A layout that puts the month before the year cannot be sliced from the year on.
		{"01/02/2006", domain.GrainMonth, 0, 0, false},
		{"01/02/2006", domain.GrainDay, 0, 0, false},
		{"01/02/2006", domain.GrainYear, 7, 4, true},
		// Nothing to cut.
		{"", domain.GrainYear, 0, 0, false},
		{"15:04:05", domain.GrainYear, 0, 0, false},
	}
	for _, one := range cases {
		start, length, ok := sliceOf(one.layout, one.grain)
		if ok != one.ok || start != one.start || length != one.length {
			t.Errorf("sliceOf(%q, %s) = %d, %d, %v; want %d, %d, %v",
				one.layout, one.grain, start, length, ok, one.start, one.length, one.ok)
		}
	}
}

func TestSliced(t *testing.T) {
	// Offsets are one-based, because every engine's `substr` is.
	got, ok := sliced("day", "2006-01-02", domain.GrainMonth)
	if !ok || got != "substr(day, 1, 7)" {
		t.Errorf("got %q, %v", got, ok)
	}
	if _, ok := sliced("day", "2006-01-02", domain.GrainWeek); ok {
		t.Error("a week was sliced out of a string")
	}
}

func TestDivisorOf(t *testing.T) {
	for unit, want := range map[string]string{"s": "1", "ms": "1000", "us": "1000000", "ns": "1000000000"} {
		if got, ok := divisorOf(unit); !ok || got != want {
			t.Errorf("divisorOf(%q) = %q, %v; want %q", unit, got, ok, want)
		}
	}
	for _, unit := range []string{"", "minute", "micro"} {
		if _, ok := divisorOf(unit); ok {
			t.Errorf("divisorOf(%q) was accepted", unit)
		}
	}
}

func TestNumber(t *testing.T) {
	valid := []string{"0", "1", "-1", "+1", "1.5", "-1.5", ".5", "1.", "1e5", "1E-5", " 42 "}
	for _, value := range valid {
		if got, ok := querylang.NumberLiteral(value); !ok {
			t.Errorf("number(%q) was refused", value)
		} else if got != strings.TrimSpace(value) {
			t.Errorf("number(%q) = %q", value, got)
		}
	}
	// A constant that is not a number is refused rather than quoted into safety, and the two that
	// parse but are not SQL literals are refused too.
	invalid := []string{"", " ", "abc", "1; drop table orders", "1 2", "NaN", "Inf", "-Inf",
		"0x1p-2", "1_000"}
	for _, value := range invalid {
		if got, ok := querylang.NumberLiteral(value); ok {
			t.Errorf("number(%q) = %q, want a refusal", value, got)
		}
	}
}

func TestPlainName(t *testing.T) {
	// Spaces and Chinese are names a person writes in a header; a dot is not, because `a.b` already
	// means a source and a column of it.
	valid := []string{"orders", "_x", "a1", "Order_2", "x", "a b", "订单 ID", "order status", "a  b"}
	for _, name := range valid {
		if !PlainName(name) {
			t.Errorf("%q was refused as a name", name)
		}
	}
	invalid := []string{"", "1orders", "1 状态", "o.", "a.b", "a;b", `a"b`, "a'b", "a ", " a",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	for _, name := range invalid {
		if PlainName(name) {
			t.Errorf("%q was accepted as a name", name)
		}
	}
}

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"":        "''",
		"paid":    "'paid'",
		"O'Brien": "'O''Brien'",
		"'; drop": "'''; drop'",
		"two''s":  "'two''''s'",
		"ünïcode": "'ünïcode'",
		"a\\b":    `'a\b'`,
	}
	for value, want := range cases {
		if got := quote(value); got != want {
			t.Errorf("quote(%q) = %s, want %s", value, got, want)
		}
	}
}

func TestRender(t *testing.T) {
	selection := func(expression, alias string) Selection {
		return Selection{Expression: expression, Alias: alias}
	}
	base := Base{Schema: "public", Table: "orders"}

	t.Run("nothing selected", func(t *testing.T) {
		if _, err := Render(Asked{From: base}, postgres); err == nil {
			t.Error("a statement with nothing selected was written")
		}
	})

	t.Run("the smallest statement", func(t *testing.T) {
		got, err := Render(Asked{Select: []Selection{selection("status", "status")}, From: base, Limit: 10}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := "SELECT status AS \"status\" FROM \"public\".\"orders\" LIMIT 10"; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("no window is no limit", func(t *testing.T) {
		// A nested question has none, and writing `LIMIT 0` would answer nothing at all.
		got, err := Render(Asked{Select: []Selection{selection("status", "status")}, From: base}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := "SELECT status AS \"status\" FROM \"public\".\"orders\""; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("an offset without a limit", func(t *testing.T) {
		got, err := Render(Asked{Select: []Selection{selection("status", "status")}, From: base, Offset: 5}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := "SELECT status AS \"status\" FROM \"public\".\"orders\" OFFSET 5"; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("everything in order", func(t *testing.T) {
		got, err := Render(Asked{
			Select: []Selection{selection("status", "status"), selection("sum(amount)", "revenue")},
			From:   base,
			Where:  []string{"status = 'paid'"},
			Group:  []int{1},
			Having: []string{"sum(amount) > 10"},
			Order:  []Sort{{Expression: "revenue", Desc: true}},
			Limit:  100,
			Offset: 10,
		}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		want := "SELECT status AS \"status\", sum(amount) AS \"revenue\" FROM \"public\".\"orders\" " +
			"WHERE status = 'paid' GROUP BY 1 HAVING sum(amount) > 10 ORDER BY revenue DESC " +
			"LIMIT 100 OFFSET 10"
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("several conditions and groups", func(t *testing.T) {
		got, err := Render(Asked{
			Select: []Selection{selection("a", "a"), selection("b", "b"), selection("c", "c")},
			From:   base,
			Where:  []string{"a = 1", "b = 2"},
			Group:  []int{1, 2},
		}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		want := "SELECT a AS \"a\", b AS \"b\", c AS \"c\" FROM \"public\".\"orders\" WHERE a = 1 AND b = 2 GROUP BY 1, 2"
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a table with no schema", func(t *testing.T) {
		got, err := Render(Asked{Select: []Selection{selection("x", "x")},
			From: Base{Table: "orders"}}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := `SELECT x AS "x" FROM "orders"`; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a table that is not a name", func(t *testing.T) {
		// A name goes into a statement as it stands, so a name that could close one is refused.
		if _, err := Render(Asked{Select: []Selection{selection("x", "x")},
			From: Base{Table: "orders; drop table users"}}, postgres); err == nil {
			t.Error("a table that is not a name was written")
		}
	})

	t.Run("a derived table is always named", func(t *testing.T) {
		// The engine requires one, so the platform supplies one when the question did not.
		got, err := Render(Asked{Select: []Selection{selection("x", "x")},
			From: Base{SQL: "SELECT x FROM orders"}}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := `SELECT x AS "x" FROM (SELECT x FROM orders) AS "data"`; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a derived table under a name", func(t *testing.T) {
		got, err := Render(Asked{Select: []Selection{selection("o.x", "x")},
			From: Base{SQL: "SELECT x FROM orders"}, FromAlias: "o"}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		if want := `SELECT o.x AS "x" FROM (SELECT x FROM orders) AS "o"`; got != want {
			t.Errorf("got %s", got)
		}
	})

	t.Run("a joined answer", func(t *testing.T) {
		right := Asked{Select: []Selection{selection("id", "id")}, From: base, Group: []int{1}}
		got, err := Render(Asked{
			Select:    []Selection{selection("o.x", "x")},
			From:      base,
			FromAlias: "o",
			Joins:     []Join{{Right: &right, Alias: "c", Kind: domain.JoinInner, On: "o.id = c.id"}},
		}, postgres)
		if err != nil {
			t.Fatal(err)
		}
		want := `SELECT o.x AS "x" FROM "public"."orders" AS "o" ` +
			`INNER JOIN (SELECT id AS "id" FROM "public"."orders" GROUP BY 1) AS "c" ON o.id = c.id`
		if got != want {
			t.Errorf("got\n  %s\nwant\n  %s", got, want)
		}
	})

	t.Run("a joined answer that cannot be written", func(t *testing.T) {
		right := Asked{From: base}
		if _, err := Render(Asked{Select: []Selection{selection("x", "x")}, From: base,
			Joins: []Join{{Right: &right, Alias: "c"}}}, postgres); err == nil {
			t.Error("a join onto nothing was written")
		}
	})
}

func TestRenderJoinSources(t *testing.T) {
	for engine, one := range engines(t) {
		t.Run(string(engine), func(t *testing.T) {
			q := one.Quote
			bare := Base{Schema: "public", Table: "customers"}
			sqlBase := Base{SQL: " SELECT id FROM customers; "}
			derived := Asked{
				Select: []Selection{{Expression: "id", Alias: "id"}},
				From:   Base{Table: "customers"},
				Where:  []string{"active = true"},
			}
			last := Base{Table: "profiles"}
			prefix := "SELECT o.id AS " + q("id") + " FROM " + q("orders") + " AS " + q("o")
			bareSQL := q("public") + "." + q("customers") + " AS " + q("c")
			settings := ""
			if one.Name == "clickhouse" {
				settings = " SETTINGS prefer_column_name_to_alias = 1"
			}
			derivedSQL := "(SELECT id AS " + q("id") + " FROM " + q("customers") +
				" WHERE active = true) AS " + q("r")
			cases := []struct {
				name  string
				joins []Join
				want  string
			}{
				{
					name:  "bare table JOIN adds no SELECT or grouping",
					joins: []Join{{Base: &bare, Alias: "c", Kind: domain.JoinInner, On: "o.id = c.id"}},
					want:  prefix + " INNER JOIN " + bareSQL + " ON o.id = c.id",
				},
				{
					name:  "bare SQL dataset uses baseOf and defaults to LEFT",
					joins: []Join{{Base: &sqlBase, Alias: "c", On: "o.id = c.id"}},
					want:  prefix + " LEFT JOIN (SELECT id FROM customers) AS " + q("c") + " ON o.id = c.id",
				},
				{
					name:  "derived query preserves WHERE without automatic grouping",
					joins: []Join{{Right: &derived, Alias: "r", Kind: domain.JoinInner, On: "o.id = r.id"}},
					want:  prefix + " INNER JOIN " + derivedSQL + " ON o.id = r.id",
				},
				{
					name:  "bare CROSS JOIN has no ON",
					joins: []Join{{Base: &bare, Alias: "c", Kind: domain.JoinCross}},
					want:  prefix + " CROSS JOIN " + bareSQL,
				},
				{
					name:  "derived CROSS JOIN has no ON",
					joins: []Join{{Right: &derived, Alias: "r", Kind: domain.JoinCross}},
					want:  prefix + " CROSS JOIN " + derivedSQL,
				},
				{
					name: "multiple bare and derived JOINs preserve order and earlier references",
					joins: []Join{
						{Base: &bare, Alias: "c", Kind: domain.JoinInner, On: "o.id = c.id"},
						{Right: &derived, Alias: "r", Kind: domain.JoinLeft, On: "c.id = r.id"},
						{Base: &last, Alias: "p", Kind: domain.JoinInner, On: "r.id = p.id"},
					},
					want: prefix + " INNER JOIN " + bareSQL + " ON o.id = c.id LEFT JOIN " + derivedSQL +
						" ON c.id = r.id INNER JOIN " + q("profiles") + " AS " + q("p") + " ON r.id = p.id",
				},
			}
			for _, test := range cases {
				t.Run(test.name, func(t *testing.T) {
					got, err := Render(Asked{
						Select:    []Selection{{Expression: "o.id", Alias: "id"}},
						From:      Base{Table: "orders"},
						FromAlias: "o",
						Joins:     test.joins,
					}, one)
					if err != nil {
						t.Fatal(err)
					}
					want := test.want + settings
					if one.Name == "clickhouse" && strings.Contains(test.want, "LEFT JOIN") {
						want += ", join_use_nulls = 1"
					}
					if got != want {
						t.Errorf("got\n  %s\nwant\n  %s", got, want)
					}
				})
			}
		})
	}
}

func TestRenderRejectsInvalidJoinSources(t *testing.T) {
	base := Base{Table: "customers"}
	right := Asked{Select: []Selection{{Expression: "id", Alias: "id"}}, From: base}
	cases := []struct {
		name string
		join Join
	}{
		{"neither Base nor Right", Join{Alias: "c"}},
		{"both Base and Right", Join{Base: &base, Right: &right, Alias: "c"}},
		{"invalid bare table", Join{Base: &Base{Table: "customers; SELECT 1"}, Alias: "c"}},
		{"invalid bare schema", Join{Base: &Base{Schema: "a.b", Table: "customers"}, Alias: "c"}},
		{"bare source without table or SQL", Join{Base: &Base{}, Alias: "c"}},
		{"derived query without selections", Join{Right: &Asked{From: base}, Alias: "c"}},
	}
	for engine, one := range engines(t) {
		for _, test := range cases {
			t.Run(string(engine)+"/"+test.name, func(t *testing.T) {
				got, err := Render(Asked{
					Select: []Selection{{Expression: "id", Alias: "id"}},
					From:   Base{Table: "orders"},
					Joins:  []Join{test.join},
				}, one)
				if err == nil || got != "" {
					t.Errorf("Render = %q, %v, expected refusal", got, err)
				}
			})
		}
	}
}

func TestCommonFunctionTranslations(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"count", nil, "count(*)"},
		{"count", []string{"x"}, "count(x)"},
		{"sum", []string{"x"}, "sum(x)"},
		{"avg", []string{"x"}, "avg(x)"},
		{"min", []string{"x"}, "min(x)"},
		{"max", []string{"x"}, "max(x)"},
		{"upper", []string{"x"}, "upper(x)"},
		{"lower", []string{"x"}, "lower(x)"},
		{"trim", []string{"x"}, "trim(x)"},
		{"length", []string{"x"}, "length(x)"},
		{"abs", []string{"x"}, "abs(x)"},
		{"round", []string{"x", "2"}, "round(x, 2)"},
		{"substr", []string{"x", "1", "3"}, "substr(x, 1, 3)"},
		{"concat", []string{"x"}, "concat(x)"},
		{"concat", []string{"x", "y", "z"}, "concat(x, y, z)"},
		{"coalesce", []string{"x", "y"}, "coalesce(x, y)"},
		{"coalesce", []string{"x", "y", "z"}, "coalesce(x, y, z)"},
	}
	for _, test := range cases {
		if got, ok := standardCall(test.name, test.args); !ok || got != test.want {
			t.Errorf("standardCall(%s, %v) = %q, %v; want %q", test.name, test.args, got, ok, test.want)
		}
		for engine, one := range engines(t) {
			want := test.want
			if engine == datasource.ClickHouse {
				switch test.name {
				case "substr":
					want = "substring(x, 1, 3)"
				case "sum", "avg", "min", "max":
					want = test.name + "OrNull(x)"
				case "length":
					want = "lengthUTF8(x)"
				}
			}
			if test.name == "length" && (engine == datasource.MySQL || engine == datasource.StarRocks) {
				want = "char_length(x)"
			}
			if test.name == "round" && engine == datasource.PostgreSQL {
				want = "round(CAST(x AS numeric), CAST(2 AS integer))"
			}
			if got, ok := one.Call(test.name, test.args, nil); !ok || got != want {
				t.Errorf("%s: Call(%s, %v) = %q, %v; want %q", engine, test.name, test.args, got, ok, want)
			}
		}
	}
}

// TestDialectTable is the same for the engines: each one answers every slot, so a question never
// reaches a nil function.
func TestDialectTable(t *testing.T) {
	for _, engine := range []datasource.Engine{
		datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks,
		datasource.ClickHouse,
	} {
		one, ok := For(engine)
		if !ok {
			t.Errorf("no dialect for %s", engine)
			continue
		}
		if one.Name == "" {
			t.Errorf("%s has no name", engine)
		}
		if one.Round == nil || one.Literal == nil || one.Compare == nil || one.Call == nil {
			t.Errorf("%s leaves a slot empty", engine)
		}
		// Every engine writes a text moment the same way, because a slice is a slice.
		if got, ok := one.Round("day", Moment{DataType: datasource.TypeText, Layout: "2006-01-02"},
			domain.GrainMonth); !ok || got != "substr(day, 1, 7)" {
			t.Errorf("%s: text month = %q, %v", engine, got, ok)
		}
		// And none of them guesses at a unit it does not know.
		if _, ok := one.Round("ts", Moment{DataType: datasource.TypeNumber}, domain.GrainDay); ok {
			t.Errorf("%s: rounded an instant with no unit", engine)
		}
		if _, ok := one.Literal(datasource.TypeNumber, "not a number"); ok {
			t.Errorf("%s: wrote a number that is not one", engine)
		}
	}
}

// engines is every dialect this build has, in one place so a matrix can walk them.
func engines(t *testing.T) map[datasource.Engine]Dialect {
	t.Helper()
	found := make(map[datasource.Engine]Dialect, len(dialects))
	for _, engine := range []datasource.Engine{
		datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks,
		datasource.ClickHouse,
	} {
		one, ok := For(engine)
		if !ok {
			t.Fatalf("no dialect for %s", engine)
		}
		found[engine] = one
	}
	return found
}

// TestEveryEngineReadsEveryGrain covers four engines and eight grains. Rounding is
// the one slot where each engine composes its own answer, so an unwritten branch here is a grain a
// form offers and the database cannot read.
func TestEveryEngineReadsEveryGrain(t *testing.T) {
	for engine, one := range engines(t) {
		for _, grain := range domain.Grains() {
			at := Moment{DataType: datasource.TypeDateTime}
			written, ok := one.Round("created_at", at, grain)
			switch {
			case engine == datasource.MySQL && grain == domain.GrainQuarter:
				// The one engine that declines, and declining is the answer: a quarter assembled out
				// of a year and a padded month is a bucket nobody notices is wrong.
				if ok {
					t.Errorf("%s wrote a quarter as %q", engine, written)
				}
			case !ok || written == "":
				t.Errorf("%s cannot read a datetime by the %s", engine, grain)
			}
		}
	}
}

func TestPackedCalendarNumbersUseCompleteDates(t *testing.T) {
	for _, sample := range []struct {
		layout string
		suffix string
	}{
		{"2006", "0101000000"},
		{"200601", "01000000"},
		{"20060102", "000000"},
		{"2006010215", "0000"},
		{"200601021504", "00"},
		{"20060102150405", ""},
	} {
		t.Run(sample.layout, func(t *testing.T) {
			for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.ClickHouse} {
				written, _ := For(engine)
				sql, ok := written.Round("partition_time", Moment{DataType: datasource.TypeNumber, Layout: sample.layout}, domain.GrainHour)
				suffix := sample.suffix
				if engine == datasource.PostgreSQL {
					suffix += "+00:00"
				}
				if !ok || !strings.Contains(sql, quote(suffix)) {
					t.Fatalf("%s failed to complete %s: %s", engine, sample.layout, sql)
				}
				numerical := Moment{DataType: datasource.TypeNumber, Layout: "2006-01-02"}
				if sql, ok := written.Round("partition_time", numerical, domain.GrainHour); ok {
					t.Fatalf("%s accepted a numeric layout with separators: %s", engine, sql)
				}
			}
		})
	}
}

func TestCollectionFunctionTranslations(t *testing.T) {
	cases := []struct {
		name string
		args []string
		ch   string
	}{
		{"bitmap_union", []string{"state"}, "groupBitmapMergeState(state)"},
		{"bitmap_and", []string{"a", "b"}, "bitmapAnd(a, b)"},
		{"bitmap_or", []string{"a", "b"}, "bitmapOr(a, b)"},
		{"bitmap_andnot", []string{"a", "b"}, "bitmapAndnot(a, b)"},
		{"bitmap_xor", []string{"a", "b"}, "bitmapXor(a, b)"},
		{"bitmap_count", []string{"state"}, "bitmapCardinality(state)"},
		{"bitmap_contains", []string{"state", "42"}, "bitmapContains(state, 42)"},
		{"hll_union", []string{"state"}, ""},
		{"hll_cardinality", []string{"state"}, ""},
		{"array_contains", []string{"members", "42"}, "has(members, 42)"},
	}
	for _, test := range cases {
		if got, ok := standardCall(test.name, test.args); ok || got != "" {
			t.Errorf("standardCall accepted collection function %s: %q, %v", test.name, got, ok)
		}
		for engine, one := range engines(t) {
			var want string
			switch engine {
			case datasource.StarRocks:
				want = test.name + "(" + strings.Join(test.args, ", ") + ")"
			case datasource.ClickHouse:
				want = test.ch
			case datasource.PostgreSQL:
				if test.name == "array_contains" {
					want = "42 = ANY(members)"
				}
			}
			if got, ok := one.Call(test.name, test.args, nil); ok != (want != "") || got != want {
				t.Errorf("%s: %s = %q, %v; want %q", engine, test.name, got, ok, want)
			}
		}
	}
}

func TestClickHouseBitmapUnionKeepsState(t *testing.T) {
	union, ok := clickHouse.Call("bitmap_union", []string{"stored_bitmap"}, []string{datasource.TypeBitmap})
	if !ok || union != "groupBitmapMergeState(stored_bitmap)" {
		t.Fatalf("bitmap_union = %q, %v", union, ok)
	}
	got, ok := clickHouse.Call("bitmap_count", []string{union}, []string{datasource.TypeBitmap})
	if !ok || got != "bitmapCardinality(groupBitmapMergeState(stored_bitmap))" {
		t.Errorf("merged state cardinality = %q, %v", got, ok)
	}
}

func TestCallsRejectUnknownAndNativeFunctions(t *testing.T) {
	for _, name := range []string{
		"", "nonesuch", "contains", "SUM", "date_trunc", "approx_percentile", "percentile_cont",
		"quantileExact", "uniqExact", "groupBitmap", "groupBitmapMergeState", "bitmapAnd",
		"bitmap_build", "hll_hash", "uniqState", "has", "sleep", "sum); SELECT 1 --",
	} {
		args := []string{"a", "b"}
		if got, ok := standardCall(name, args); ok || got != "" {
			t.Errorf("standardCall(%q) = %q, %v, expected refusal", name, got, ok)
		}
		for engine, one := range engines(t) {
			if got, ok := one.Call(name, args, nil); ok || got != "" {
				t.Errorf("%s: Call(%q) = %q, %v, expected refusal", engine, name, got, ok)
			}
		}
	}
	for engine, one := range engines(t) {
		if got, ok := one.Call("count_distinct", []string{"x"}, nil); ok || got != "" {
			t.Errorf("%s accepted the old distinct count function: %q", engine, got)
		}
	}
	if got, ok := standardCall("percentile", []string{"x", "0.9"}); ok || got != "" {
		t.Errorf("standard translation accepted percentile: %q, %v", got, ok)
	}
}

func TestCallsRejectInvalidArgumentCounts(t *testing.T) {
	cases := []struct {
		names  []string
		counts []int
	}{
		{[]string{"upper", "lower", "trim", "length", "abs", "sum", "avg", "min", "max",
			"bitmap_union", "bitmap_count", "hll_union", "hll_cardinality"}, []int{0, 2, 3}},
		{[]string{"round", "percentile", "bitmap_and", "bitmap_or", "bitmap_andnot", "bitmap_xor",
			"bitmap_contains", "array_contains"}, []int{0, 1, 3}},
		{[]string{"substr"}, []int{0, 1, 2, 4}},
		{[]string{"count"}, []int{2, 3}},
		{[]string{"concat"}, []int{0}},
		{[]string{"coalesce"}, []int{0, 1}},
	}
	for _, test := range cases {
		for _, name := range test.names {
			for _, count := range test.counts {
				args := make([]string, count)
				for i := range args {
					args[i] = "x"
				}
				if got, ok := standardCall(name, args); ok || got != "" {
					t.Errorf("standardCall(%s, %v) = %q, %v, expected refusal", name, args, got, ok)
				}
				for engine, one := range engines(t) {
					if got, ok := one.Call(name, args, nil); ok || got != "" {
						t.Errorf("%s: Call(%s, %v) = %q, %v, expected refusal", engine, name, args, got, ok)
					}
				}
			}
		}
	}
}

// TestEveryEngineReadsEveryInstant covers the unit an instant is counted in, including none.
func TestEveryEngineReadsEveryInstant(t *testing.T) {
	for engine, one := range engines(t) {
		for _, unit := range []string{"s", "ms", "us", "ns"} {
			at := Moment{DataType: datasource.TypeNumber, EpochUnit: unit}
			if got, ok := one.Round("ts", at, domain.GrainDay); !ok || got == "" {
				t.Errorf("%s cannot read an instant counted in %s", engine, unit)
			}
		}
		if _, ok := one.Round("ts", Moment{DataType: datasource.TypeNumber}, domain.GrainDay); ok {
			t.Errorf("%s guessed a unit for an instant that named none", engine)
		}
	}
}

// TestDecliningIsAnAnswer is the other half of every slot: what an engine does with something it
// cannot write. An approximation that is silently wrong is worse than a refusal, because a sum that
// is wrong looks exactly like a sum that is right.
func TestDecliningIsAnAnswer(t *testing.T) {
	for engine, one := range engines(t) {
		if got, ok := one.Round("x", Moment{DataType: datasource.TypeDateTime}, "fortnight"); ok {
			t.Errorf("%s invented a bucket: %q", engine, got)
		}
		if got, ok := one.Round("x", Moment{DataType: datasource.TypeText, Layout: "nothing"},
			domain.GrainDay); ok {
			t.Errorf("%s sliced a layout with no date in it: %q", engine, got)
		}
		if got, ok := one.Compare("a", "between", "b"); ok {
			t.Errorf("%s wrote an operator it does not know: %q", engine, got)
		}
		if got, ok := one.Call("nonesuch", []string{"a"}, []string{datasource.TypeText}); ok {
			t.Errorf("%s wrote a function it does not know: %q", engine, got)
		}
		// A membership the dialect cannot decide: what holds the set is the argument's type, and
		// without one there is nothing to choose between a bitmap, an array and a table.
		if got, ok := one.Call("contains", []string{"a", "b"}, nil); ok {
			t.Errorf("%s wrote a membership without knowing the set: %q", engine, got)
		}
	}
}

// A percentile is the clearest case of one name and four answers: PostgreSQL wants the share inside
// `WITHIN GROUP`, StarRocks takes it as a second argument, ClickHouse as a parametric aggregate, and
// MySQL has no answer and says so rather than approximating. Pinning all four here is the point —
// "percentile(x, 0.99)" is what a statement says, and none of these is what a statement says.
func TestPercentile(t *testing.T) {
	want := map[datasource.Engine]string{
		datasource.PostgreSQL: "percentile_cont(0.99) WITHIN GROUP (ORDER BY x)",
		datasource.StarRocks:  "percentile_approx(x, 0.99)",

		datasource.ClickHouse: "quantileExactInclusiveOrNull(0.99)(x)",
	}
	for engine, one := range engines(t) {
		got, ok := one.Call("percentile", []string{"x", "0.99"},
			[]string{datasource.TypeNumber, datasource.TypeNumber})
		if expected, known := want[engine]; known {
			if !ok || got != expected {
				t.Errorf("%s: percentile = %q, %v; want %q", engine, got, ok, expected)
			}
			continue
		}
		if ok {
			t.Errorf("%s wrote a percentile it has no answer for: %q", engine, got)
		}
	}
}

// TestStandardSlotsAreTheStandard is what keeps the shared slots shared: an engine that has no reason
// to spell something its own way has to write exactly the standard statement, character for
// character. Without this, one dialect quietly becoming the base for another looks the same as two
// dialects that agree.
func TestStandardSlotsAreTheStandard(t *testing.T) {
	// MySQL composes every bucket out of `date_format`; ClickHouse rounds with a family of functions
	// and turns an instant into a time with `toDateTime`. Both are decisions, not inheritance.
	composed := map[datasource.Engine]bool{datasource.MySQL: true, datasource.ClickHouse: true}
	for engine, one := range engines(t) {
		if composed[engine] {
			continue
		}
		if got, ok := one.Round("x", Moment{DataType: datasource.TypeDateTime},
			domain.GrainMonth); !ok || got != "date_trunc('month', x)" {
			t.Errorf("%s: month = %q, %v; want the standard date_trunc", engine, got, ok)
		}
		if got, ok := one.Literal(datasource.TypeBoolean, "false"); !ok || got != "false" {
			t.Errorf("%s: boolean = %q, %v", engine, got, ok)
		}
		if got, ok := one.Literal(datasource.TypeText, "a'b"); !ok || got != "'a''b'" {
			t.Errorf("%s: text = %q, %v", engine, got, ok)
		}
		if got, ok := one.Compare("a", domain.OpNotIn, "b"); !ok || got != "a NOT IN (b)" {
			t.Errorf("%s: membership = %q, %v", engine, got, ok)
		}
		if got, ok := one.Call("count", nil, nil); !ok || got != "count(*)" {
			t.Errorf("%s: count = %q, %v", engine, got, ok)
		}
		if got, ok := one.CountDistinctSQL("x"); !ok ||
			got != "count(distinct x)" {
			t.Errorf("%s: distinct count = %q, %v", engine, got, ok)
		}
	}
}

// A window bound is written the way the column holds a moment, so the comparison is between two of
// the same kind of thing. Every case here is a column that would be read wrongly by a timestamp.
func TestInstant(t *testing.T) {
	when := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		at    Moment
		want  string
		known bool
	}{
		{Moment{DataType: datasource.TypeDate}, "'2026-09-01'", true},
		{Moment{DataType: datasource.TypeDateTime}, "'2026-09-01 00:00:00'", true},
		// A text column compares as text, so the bound is the text that column writes.
		{Moment{DataType: datasource.TypeText, Layout: "2006-01-02"}, "'2026-09-01'", true},
		{Moment{DataType: datasource.TypeText, Layout: "2006-01"}, "'2026-09'", true},
		{Moment{DataType: datasource.TypeNumber, EpochUnit: "s"}, "1788220800", true},
		{Moment{DataType: datasource.TypeNumber, EpochUnit: "ms"}, "1788220800000", true},
		// Not a moment: a text column with no layout cannot say which day it means, and a time of day
		// has no date to be inside a window.
		{Moment{DataType: datasource.TypeText}, "", false},
		{Moment{DataType: datasource.TypeTime}, "", false},
	}
	for _, one := range cases {
		got, ok := Instant(when, one.at, time.UTC)
		if ok != one.known || got != one.want {
			t.Errorf("Instant(%s, %+v) = %q, %v; want %q, %v",
				when.Format(time.RFC3339), one.at, got, ok, one.want, one.known)
		}
	}
	// The same instant in a window cut in +08:00: a column that stores wall clock time says eight
	// hours later there, and a column that counts says the number it always did — the zone moves the
	// wall clock, not the instant.
	shanghai := time.FixedZone("+08:00", 8*3600)
	if got, _ := Instant(when, Moment{DataType: datasource.TypeDateTime}, shanghai); got != "'2026-09-01 08:00:00'" {
		t.Errorf("a datetime in +08:00 was written as %q", got)
	}
	if got, _ := Instant(when, Moment{DataType: datasource.TypeNumber, EpochUnit: "s"}, shanghai); got != "1788220800" {
		t.Errorf("an epoch in +08:00 was written as %q", got)
	}
}

// Only the engines that spell a map with angle brackets can write a lookup or its size. A question
// on PostgreSQL or ClickHouse must be told "cannot be written here", not sent as a native function.
func TestMapLookupAndSizeAreStarRocksOnly(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"element_at", []string{"metric_values", "'impressions'"}, "element_at(metric_values, 'impressions')"},
		{"map_size", []string{"metric_values"}, "map_size(metric_values)"},
	}
	for _, test := range cases {
		for engine, one := range engines(t) {
			want := ""
			if engine == datasource.StarRocks {
				want = test.want
			}
			got, ok := one.Call(test.name, test.args, nil)
			if got != want || ok != (want != "") {
				t.Errorf("%s: Call(%s, %v) = %q, %v; want %q", engine, test.name, test.args, got, ok, want)
			}
		}
	}
}

// Every engine rounds toward zero with its own spelling: `trunc` on PostgreSQL, `truncate` on the
// MySQL family and ClickHouse, whose second argument is optional there.
func TestTruncIsSpelledPerEngine(t *testing.T) {
	expect := map[datasource.Engine]struct{ one, two string }{
		datasource.PostgreSQL: {"trunc(x)", "trunc(x, 1)"},
		datasource.MySQL:      {"truncate(x, 0)", "truncate(x, 1)"},
		datasource.StarRocks:  {"truncate(x, 0)", "truncate(x, 1)"},

		datasource.ClickHouse: {"truncate(x)", "truncate(x, 1)"},
	}
	for engine, one := range engines(t) {
		want, ok := expect[engine]
		if !ok {
			t.Fatalf("no expectation for %s", engine)
		}
		if got, ok := one.Call("trunc", []string{"x"}, nil); !ok || got != want.one {
			t.Errorf("%s: trunc(x) = %q, %v; want %q", engine, got, ok, want.one)
		}
		if got, ok := one.Call("trunc", []string{"x", "1"}, nil); !ok || got != want.two {
			t.Errorf("%s: trunc(x, 1) = %q, %v; want %q", engine, got, ok, want.two)
		}
	}
}

// A cohort join asks two sets whether they share anybody: the intersection is a set, so the engines
// that have one are asked its size, and the size is what `bitmap_intersect_count` returns.
func TestTheSizeOfAnIntersection(t *testing.T) {
	types := []string{datasource.TypeBitmap, datasource.TypeBitmap}
	for _, one := range []struct {
		engine  datasource.Engine
		written func(string, []string, []string) (string, bool)
		has     string
		count   string
	}{
		{datasource.ClickHouse, clickHouseCall,
			"bitmapCardinality(bitmapAnd(a, b)) > 0", "bitmapCardinality(bitmapAnd(a, b))"},
		{datasource.StarRocks, starRocksCall,
			"bitmap_count(bitmap_and(a, b)) > 0", "bitmap_count(bitmap_and(a, b))"},
	} {
		if got, ok := one.written("bitmap_intersects", []string{"a", "b"}, types); !ok || got != one.has {
			t.Errorf("%s bitmap_intersects = %q, want %q", one.engine, got, one.has)
		}
		if got, ok := one.written("bitmap_intersect_count", []string{"a", "b"}, types); !ok || got != one.count {
			t.Errorf("%s bitmap_intersect_count = %q, want %q", one.engine, got, one.count)
		}
	}
	for _, written := range []func(string, []string, []string) (string, bool){mysqlCall, pgCall} {
		if got, ok := written("bitmap_intersects", []string{"a", "b"}, types); ok {
			t.Errorf("a database without sets wrote %q", got)
		}
	}
}

// A ratio over a denominator that may be zero is the ordinary case, not the exotic one: every
// engine here has to be able to write nullif, and the spelling is the same in all four.
func TestEveryEngineWritesNullif(t *testing.T) {
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL,
		datasource.StarRocks, datasource.ClickHouse} {
		one, known := For(engine)
		if !known {
			t.Errorf("%s has no dialect", engine)
			continue
		}
		written, ok := one.Call("nullif", []string{"sum(b)", "0"}, []string{"number", "number"})
		if !ok {
			t.Errorf("%s refuses nullif", engine)
			continue
		}
		if !strings.Contains(strings.ToLower(written), "nullif(") {
			t.Errorf("%s writes %q", engine, written)
		}
	}
}

func TestLiteralTextContains(t *testing.T) {
	for engine, d := range engines(t) {
		fn := map[datasource.Engine]string{datasource.PostgreSQL: "strpos", datasource.ClickHouse: "position",
			datasource.StarRocks: "instr", datasource.MySQL: "instr"}[engine]
		sql, ok := d.Call("text_contains", []string{"sku", "'10%_off'"}, nil)
		if !ok || sql != "("+fn+"(sku, '10%_off') > 0)" {
			t.Errorf("%s: unexpected literal substring expression %s", engine, sql)
		}
		if _, ok := d.Call("text_contains", []string{"sku"}, nil); ok {
			t.Errorf("%s: accepted missing substring", engine)
		}
	}
}
