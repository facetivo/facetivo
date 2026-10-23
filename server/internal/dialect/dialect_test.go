package dialect

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/datasource"
	"github.com/facetivo/facetivo/server/internal/domain"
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
		if got, ok := number(value); !ok {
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
		if got, ok := number(value); ok {
			t.Errorf("number(%q) = %q, want a refusal", value, got)
		}
	}
}

func TestPlainName(t *testing.T) {
	valid := []string{"orders", "_x", "a1", "Order_2", "x"}
	for _, name := range valid {
		if !PlainName(name) {
			t.Errorf("%q was refused as a name", name)
		}
	}
	invalid := []string{"", "1orders", "o.", "a b", "a-b", "a;b", `a"b`, "a'b", "a.b.",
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
			Join:      &Join{Right: &right, Alias: "c", Kind: domain.JoinInner, On: "o.id = c.id"},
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
			Join: &Join{Right: &right, Alias: "c"}}, postgres); err == nil {
			t.Error("a join onto nothing was written")
		}
	})
}

// TestFunctionTable pins the invariants the resolver relies on rather than the list itself: every
// name is classified with a type the platform knows, and a fold says whether it needs a quantity.
func TestFunctionTable(t *testing.T) {
	if len(Functions()) == 0 {
		t.Fatal("no functions at all")
	}
	for _, name := range Functions() {
		declared, ok := Lookup(name)
		if !ok {
			t.Fatalf("%q is listed but not known", name)
		}
		if !datasource.KnownType(declared.Returns) {
			t.Errorf("%s returns %q, which is not a classification", name, declared.Returns)
		}
		if declared.Counts && !declared.Aggregates {
			t.Errorf("%s counts but does not fold", name)
		}
		if (name == "count" || name == "count_distinct") != declared.Counts {
			t.Errorf("%s: Counting is %v; the two that count are `count` and `count_distinct`",
				name, declared.Counts)
		}
	}
}

// TestDialectTable is the same for the engines: each one answers every slot, so a question never
// reaches a nil function.
func TestDialectTable(t *testing.T) {
	for _, engine := range []datasource.Engine{
		datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks,
		datasource.Doris, datasource.ClickHouse,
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
		datasource.Doris, datasource.ClickHouse,
	} {
		one, ok := For(engine)
		if !ok {
			t.Fatalf("no dialect for %s", engine)
		}
		found[engine] = one
	}
	return found
}

// TestEveryEngineReadsEveryGrain is the whole matrix: five engines times eight grains. Rounding is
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

// TestEveryEngineWritesEveryFunction is the other half: a name on the function table either gets
// written or is declined, and neither is a panic.
func TestEveryEngineWritesEveryFunction(t *testing.T) {
	for engine, one := range engines(t) {
		for _, name := range Functions() {
			declared, ok := Lookup(name)
			if !ok {
				t.Fatalf("%q is listed but not known", name)
			}
			count := declared.Arity
			if count < 0 {
				count = 2
			}
			args := make([]string, count)
			types := make([]string, count)
			for at := range args {
				args[at] = "x" + string(rune('a'+at))
				types[at] = datasource.TypeText
			}
			written, ok := one.Call(name, args, types)
			if ok && written == "" {
				t.Errorf("%s: %s wrote nothing at all", engine, name)
			}
			if !ok && written != "" {
				t.Errorf("%s: %s declined and wrote %q anyway", engine, name, written)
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
		if got, ok := one.Call("count_distinct", []string{"x"}, []string{datasource.TypeText}); !ok ||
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
