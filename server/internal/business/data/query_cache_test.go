package data

import (
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/queryscope"
	"github.com/facetivo/facetivo/server/internal/business/data/testquery"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

// Extend a fresh fixture each time; queries still use testquery.Resolve.
func securityFixture() map[string]*domain.Dataset {
	datasets := testquery.Fixture()
	datasets["orders"].Columns = append(datasets["orders"].Columns,
		domain.DatasetColumn{Name: "uid", DataType: datasource.TypeNumber,
			Dimension: true, Filterable: true},
		domain.DatasetColumn{Name: "join_key", DataType: datasource.TypeNumber},
	)
	datasets["cohorts"].Columns = append(datasets["cohorts"].Columns,
		domain.DatasetColumn{Name: "uid", DataType: datasource.TypeNumber,
			Dimension: true, Filterable: true},
	)
	datasets["security_bits"] = &domain.Dataset{
		Slug: "security_bits", DomainID: testquery.DomainID, Kind: domain.DatasetPhysical, Schema: "public", Table: "security_bits",
		Columns: []domain.DatasetColumn{
			{Name: "allowed", DataType: datasource.TypeBitmap},
			{Name: "blocked", DataType: datasource.TypeBitmap},
			// Other permissions never replace bitmap joinability.
			{Name: "visible_blocked", DataType: datasource.TypeBitmap,
				Dimension: true, Filterable: true, Aggregatable: true},
		},
		Measures: []domain.DatasetMeasure{
			{Name: "approved_people", Expression: "bitmap_count(bitmap_union(allowed))"},
		},
	}
	return datasets
}
func securityCompiled(t *testing.T, datasets map[string]*domain.Dataset, q domain.Question) *askedQuestion {
	t.Helper()
	written, _ := dialect.For(datasource.PostgreSQL)
	scope, fields := queryscope.Bind(&q, datasets)
	if len(fields) != 0 {
		t.Fatalf("binding failed: %v", fields)
	}
	domainID := ""
	if len(scope.Versions()) > 1 {
		domainID = testquery.DomainID
	}
	if _, message := scope.Connection(domainID); message != "" {
		t.Fatalf("scope invalid: %s", message)
	}
	asked, fields := testquery.Compile(&q, written, scope)
	if len(fields) != 0 {
		t.Fatalf("compilation failed: %v", fields)
	}
	return &askedQuestion{query: asked, written: written, read: scope,
		question: q, source: &domain.DataSource{ID: "source-id"}}
}

func TestSecurityCacheUsesBoundIdentityAndNormalizedIR(t *testing.T) {
	datasets := securityFixture()
	for slug, item := range datasets {
		item.ID, item.Version, item.DataSourceID = "id:"+slug, 1, "source-id"
	}
	compileSQL := func(text string) *askedQuestion {
		parsed, err := sqlparse.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		q, err := sqlparse.ToQuestion(parsed, datasets)
		if err != nil {
			t.Fatal(err)
		}
		return securityCompiled(t, datasets, *q)
	}
	a := compileSQL(`select status, SUM(amount) as total from orders group by status order by status, total desc`)
	b := compileSQL(" SELECT \"status\", sum( \"amount\" ) AS \"total\" FROM \"orders\" GROUP BY 1 ORDER BY \"status\", \"total\" DESC ")
	if a.answerKey() != b.answerKey() {
		t.Fatal("whitespace, quoting, function case or group names/positions changed the cache key")
	}
	if a.answerKey() == compileSQL(`select status, sum(amount) as total from orders group by 1 order by total desc, status`).answerKey() {
		t.Fatal("normalization must preserve ORDER column sequence")
	}
	old := a.answerKey()
	a.source.ID = "another-source"
	if old == a.answerKey() {
		t.Fatal("datasource ID missing from cache key")
	}
	a.source.ID = "source-id"
	beforeSourceChange := a.answerKey()
	a.source.Version++
	if beforeSourceChange == a.answerKey() {
		t.Fatal("source version must distinguish changes to the bound connection")
	}
	q := domain.Question{From: domain.Source{Dataset: "orders", As: "o"}, Select: testquery.Select(testquery.Call("count"), "n"), Joins: []domain.Join{{As: "c", Source: domain.Source{Dataset: "cohorts"}, On: testquery.Binary(domain.OpEq, testquery.On("o", "uid"), testquery.On("c", "uid"))}, {As: "d", Source: domain.Source{Dataset: "cohorts"}, On: testquery.Binary(domain.OpEq, testquery.On("c", "uid"), testquery.On("d", "uid"))}}}
	before := securityCompiled(t, datasets, q).answerKey()
	datasets["cohorts"].Version++
	if before == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("JOIN dataset version missing from cache key")
	}
	before = securityCompiled(t, datasets, q).answerKey()
	datasets["cohorts"].ID = "replacement-id"
	if before == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("dataset ID missing from cache key")
	}
	if digestAnswer(&q) == securityCompiled(t, datasets, q).answerKey() {
		t.Fatal("Ask must not reuse a Question-only cache key")
	}
}
