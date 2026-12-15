package definitions

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestDefinitionLabelsFollowRevisions(t *testing.T) {
	dsn := os.Getenv("DEFINITION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set DEFINITION_TEST_DATABASE_URL to an empty PostgreSQL test database")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	const datasetID = "00000000-0000-0000-0000-000000000042"
	scope := Scope{Kind: domain.PrincipalUser, ID: "00000000-0000-0000-0000-000000000041"}
	exec := func(statement string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, statement, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, name, role_key, status) VALUES ($1, 'definition-editor', 'Editor', 'owner', 'active')`, scope.ID)
	exec(`INSERT INTO datasets (id, slug, name, kind) VALUES ($1, 'definition_dataset', 'Test dataset', 'table')`, datasetID)
	exec(`UPDATE settings SET value = '{"locale":"zh"}' WHERE key = 'content.language'`)

	repo := NewRepo(pool)
	legacy := domain.DataDefinition{Name: "net_revenue", Kind: "metric", Expression: "sum(amount)"}
	created, err := repo.Save(ctx, scope, datasetID, legacy, 0)
	if err != nil || created.Version != 1 || len(created.Labels) != 0 {
		t.Fatalf("save without labels: %+v, %v", created, err)
	}
	localized := legacy
	localized.Labels = map[string]string{"en": "Net revenue"}
	var validation *httpx.Error
	if _, err := repo.Save(ctx, scope, datasetID, localized, created.Version); !errors.As(err, &validation) || validation.Fields["labels"] == "" {
		t.Fatalf("expected a translation in the platform language: %v", err)
	}
	localized.Labels["zh"] = "净收入"
	saved, err := repo.Save(ctx, scope, datasetID, localized, created.Version)
	if err != nil || saved.Version != 2 || !reflect.DeepEqual(saved.Labels, localized.Labels) {
		t.Fatalf("save with labels: %+v, %v", saved, err)
	}
	updated, err := repo.Save(ctx, scope, datasetID, legacy, saved.Version)
	if err != nil || updated.Version != 3 || !reflect.DeepEqual(updated.Labels, localized.Labels) {
		t.Fatalf("old client update must preserve labels: %+v, %v", updated, err)
	}
	listed, err := repo.List(ctx, scope, datasetID)
	if err != nil || len(listed) != 1 || !reflect.DeepEqual(listed[0], updated) {
		t.Fatalf("list must expose current display names: %+v, %v", listed, err)
	}
	historical, err := repo.Get(ctx, scope, datasetID, legacy.Name, created.Version)
	if err != nil || !reflect.DeepEqual(historical, created) {
		t.Fatalf("historical labels changed: %+v, %v", historical, err)
	}

	condition := domain.DataDefinition{Name: "paid", Kind: "filter", Expression: "paid = true"}
	paid, err := repo.Save(ctx, scope, datasetID, condition, 0)
	if err != nil {
		t.Fatal(err)
	}
	metric := updated
	for _, bad := range [][]string{{"missing"}, {"paid", "paid"}, {metric.Name}} {
		metric.Requires = &domain.MetricRequirements{Mode: "all", Conditions: bad}
		if _, err := repo.Save(ctx, scope, datasetID, metric, updated.Version); !errors.As(err, &validation) || validation.Fields["requires"] == "" {
			t.Fatalf("accepted invalid references %v: %v", bad, err)
		}
	}
	metric.Requires = &domain.MetricRequirements{Mode: "all", Conditions: []string{"paid"}}
	saved, err = repo.Save(ctx, scope, datasetID, metric, updated.Version)
	if err != nil {
		t.Fatal(err)
	}
	preserved, err := repo.Save(ctx, scope, datasetID, legacy, saved.Version)
	if err != nil || !reflect.DeepEqual(preserved.Requires, metric.Requires) {
		t.Fatalf("lost condition: %+v %v", preserved, err)
	}
	if err := repo.Retire(ctx, scope, datasetID, paid.Name, paid.Version); !errors.As(err, &validation) || validation.Fields["requires"] == "" {
		t.Fatalf("retired a referenced condition: %v", err)
	}
	change := paid
	change.Kind = "metric"
	if _, err := repo.Save(ctx, scope, datasetID, change, paid.Version); !errors.As(err, &validation) || validation.Fields["requires"] == "" {
		t.Fatalf("changed a referenced condition into a metric: %v", err)
	}
	remove := preserved
	remove.Requires = &domain.MetricRequirements{Mode: "all", Conditions: []string{}}
	cleared, err := repo.Save(ctx, scope, datasetID, remove, preserved.Version)
	if err != nil || cleared.Requires != nil {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
	if err := repo.Retire(ctx, scope, datasetID, paid.Name, paid.Version); err != nil {
		t.Fatal(err)
	}
	historical, err = repo.Get(ctx, scope, datasetID, metric.Name, saved.Version)
	if err != nil || !reflect.DeepEqual(historical.Requires, metric.Requires) {
		t.Fatalf("historical constraints: %+v %v", historical, err)
	}
}
