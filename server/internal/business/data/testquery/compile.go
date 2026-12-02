package testquery

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"
	"github.com/facetivo/facetivo/server/internal/platform/queryplan"

	"github.com/facetivo/facetivo/server/internal/business/data/compiler"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

const DomainID = "5ccf15c0-9ca6-4ac8-ae00-ec276d0f4859"

// Fixture is the datasets every case asks. `orders` carries one column of every shape the platform
// distinguishes, so a rule stated about a flag has a column that shows it:
//
//	id        shown and compared, not aggregated     (a key)
//	amount    compared and aggregated, not shown     (a quantity)
//	whisper   compared only                        (a value you may filter on and not print)
//	tally     aggregated only                        (a number with no filter)
//	secret    nothing                              (a column the dataset says nothing about)
//	status    shown and compared
//	created_at, day, epoch, stamp: four ways of holding a moment
//	tags, people, profile: a set, a bitmap, a document
func Fixture() map[string]*domain.Dataset {
	orders := &domain.Dataset{
		Slug: "orders", DomainID: DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "orders",
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "amount", DataType: datasource.TypeNumber, Filterable: true, Aggregatable: true},
			{Name: "whisper", DataType: datasource.TypeText, Filterable: true},
			{Name: "tally", DataType: datasource.TypeNumber, Aggregatable: true},
			{Name: "secret", DataType: datasource.TypeText},
			{Name: "status", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "created_at", DataType: datasource.TypeDateTime, Temporal: true,
				Dimension: true, Filterable: true, Aggregatable: true},
			{Name: "day", DataType: datasource.TypeText, Temporal: true,
				Expression: "to_char(created_at, 'YYYY-MM-DD')",
				Dimension:  true, Filterable: true,
				Format: []byte(`{"kind":"layout","layout":"2006-01-02"}`)},
			{Name: "epoch", DataType: datasource.TypeNumber, Temporal: true,
				Dimension: true, Filterable: true,
				Format: []byte(`{"kind":"epoch","unit":"ms"}`)},
			{Name: "stamp", DataType: datasource.TypeNumber, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "born_on", DataType: datasource.TypeDate, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "at_time", DataType: datasource.TypeTime, Temporal: true,
				Dimension: true, Filterable: true},
			{Name: "tags", DataType: datasource.TypeArray, Dimension: true, Filterable: true},
			{Name: "people", DataType: datasource.TypeBitmap, Dimension: true, Filterable: true},
			{Name: "profile", DataType: datasource.TypeJSON, Dimension: true, Filterable: true},
			{Name: "metrics", DataType: "map<text,number>", Filterable: true, Aggregatable: true},
			{Name: "labels", DataType: "map<text,text>", Filterable: true, Dimension: true, AllowMapKeys: true},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "revenue", Expression: "sum(amount)"},
			{Name: "buyers", Expression: "count(distinct id)"},
		},
	}
	cohorts := &domain.Dataset{
		Slug: "cohorts", DomainID: DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "cohorts",
		Columns: []domain.DatasetColumn{
			{Name: "user_id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "cohort", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	// A virtual dataset, so the FROM clause of a statement is exercised as well as a table's.
	threads := &domain.Dataset{
		Slug: "threads", DomainID: DomainID, Kind: domain.DatasetVirtual,
		Statement: "SELECT id, title FROM conversations",
		Columns: []domain.DatasetColumn{
			{Name: "id", DataType: datasource.TypeText, Dimension: true, Filterable: true},
			{Name: "title", DataType: datasource.TypeText, Dimension: true, Filterable: true},
		},
	}
	return map[string]*domain.Dataset{"orders": orders, "cohorts": cohorts, "threads": threads}
}

// Resolve compiles a query against fixture declarations using their shared test domain.
func Resolve(t *testing.T, engine datasource.Engine, byslug map[string]*domain.Dataset,
	q domain.Question) (string, map[string]string) {
	t.Helper()
	return ResolveInDomain(t, engine, byslug, q, DomainID)
}

func ResolveInDomain(t *testing.T, engine datasource.Engine, byslug map[string]*domain.Dataset,
	q domain.Question, domainID string) (string, map[string]string) {
	t.Helper()

	written, ok := dialect.For(engine)
	if !ok {
		t.Fatalf("no dialect for %s", engine)
	}
	scope, fields := queryscope.Bind(&q, byslug)
	if len(fields) != 0 {
		return "", fields
	}
	if len(scope.Versions()) == 1 && domainID == DomainID {
		domainID = ""
	}
	if _, message := scope.Connection(domainID); message != "" {
		return "", map[string]string{"from.dataset": message}
	}
	asked, fields := Compile(&q, written, scope)
	if len(fields) != 0 {
		return "", fields
	}
	statement, err := dialect.Render(asked, written)
	if err != nil {
		return "", map[string]string{"": err.Error()}
	}
	return statement, nil
}

// Unquoted drops the two ways this build says "this is a name".
func Unquoted(statement string) string {
	return strings.NewReplacer(`"`, "", "`", "").Replace(statement)
}

func Compile(question *domain.Question, written dialect.Dialect, scope *queryscope.Scope) (dialect.Asked, map[string]string) {
	plan, fields := compiler.Bind(question, written.Name, scope.Datasets(), false)
	if len(fields) == 0 {
		fields = queryplan.RewriteTime(plan, time.Now())
	}
	if len(fields) != 0 {
		return dialect.Asked{}, fields
	}
	return dialect.Lower(plan, written)
}
