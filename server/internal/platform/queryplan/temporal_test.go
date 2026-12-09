package queryplan

import (
	"strconv"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestTemporalRewriteKeepsThePartitionFieldAndUsesTheColumnClock(t *testing.T) {
	column := Ref("sales", "partition")
	at := Moment{DataType: datasource.TypeText, Layout: "20060102", Zone: "Asia/Shanghai"}
	boundary, err := EncodeTimeBoundary(Expr{Op: TemporalLiteral, Type: datasource.TypeDate, Value: "2026-12-02"}, at)
	if err != nil {
		t.Fatal(err)
	}
	clock := &Expr{Op: ClockLiteral, Moment: at, ClockSteps: []ClockStep{{Unit: domain.GrainDay, Count: -1}}}
	from := Node(Compare, domain.OpGte, column, &boundary)
	to := Node(Compare, domain.OpLt, column, clock)
	plan := Bound{Where: []*Expr{from, to}}
	now := time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC)
	if fields := RewriteTime(plan, now); len(fields) != 0 {
		t.Fatal(fields)
	}
	for _, condition := range plan.Where {
		if left := condition.Args[0]; left != column || left.Op != Column {
			t.Fatalf("the partition field changed: %+v", left)
		}
		if right := condition.Args[1]; right.Op != Literal || right.Type != datasource.TypeText || right.Value != "20261202" {
			t.Fatalf("want a stored date at Shanghai midnight, got %+v", right)
		}
	}
}

func TestClockBoundariesUseTheDeclaredPrecision(t *testing.T) {
	now := time.Date(2026, 12, 9, 16, 35, 26, 250_000_000, time.UTC)
	for _, one := range []struct {
		name string
		at   Moment
		want string
	}{
		{"date", Moment{DataType: datasource.TypeDate}, "2026-12-09"},
		{"daily integer", Moment{DataType: datasource.TypeNumber, Layout: "20060102"}, "20261209"},
		{"hourly integer in Beijing", Moment{DataType: datasource.TypeNumber, Layout: "2006010215", Zone: "Asia/Shanghai"}, "2026121000"},
		{"text layout", Moment{DataType: datasource.TypeText, Layout: "2006-01-02 15:04:05"}, "2026-12-09 16:35:26"},
		{"epoch", Moment{DataType: datasource.TypeNumber, EpochUnit: "ms"}, strconv.FormatInt(now.UnixMilli(), 10)},
		{"native wall time", Moment{DataType: datasource.TypeDateTime}, ""},
		{"native instant", Moment{DataType: datasource.TypeInstant, Zone: "UTC"}, ""},
	} {
		t.Run(one.name, func(t *testing.T) {
			if CanEncodeClock(one.at) != (one.want != "") {
				t.Fatalf("unexpected clock compatibility for %+v", one.at)
			}
			if one.want == "" {
				return
			}
			value := &Expr{Op: ClockLiteral, Moment: one.at}
			if fields := RewriteTimeExpression(value, now); len(fields) != 0 {
				t.Fatal(fields)
			}
			if value.Op != Literal || value.Value != one.want || value.Type != one.at.DataType {
				t.Fatalf("want %q as %q, got %+v", one.want, one.at.DataType, value)
			}
		})
	}
}

func TestClockCalendarShiftKeepsTheTargetMonth(t *testing.T) {
	end := time.Date(2024, 3, 31, 10, 30, 0, 0, time.UTC)
	previous := (ClockStep{Unit: domain.GrainMonth, Count: -1}).Apply(end)
	if want := time.Date(2024, 2, 29, 10, 30, 0, 0, time.UTC); !previous.Equal(want) {
		t.Fatalf("one month before %s = %s, want %s", end, previous, want)
	}
	if got := (ClockStep{Unit: domain.GrainYear, Count: -1}).Apply(previous); got.Day() != 28 || got.Month() != time.February {
		t.Fatalf("one year before leap day = %s", got)
	}
}
