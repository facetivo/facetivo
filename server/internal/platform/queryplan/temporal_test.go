package queryplan

import (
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
	clock := &Expr{Op: ClockLiteral, Moment: at, Shifts: []TimeShift{{Unit: domain.GrainDay, Count: -1}}}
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
