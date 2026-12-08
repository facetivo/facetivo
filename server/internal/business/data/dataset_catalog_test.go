package data

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestDatasetCatalogRequiresAnExplicitDatabaseAndCompatibleEngine(t *testing.T) {
	starrocks := &domain.DataSource{Engine: string(datasource.StarRocks), Database: "default_db"}
	if message := catalogProblem(starrocks, "iceberg", "lake_db"); message != "" {
		t.Fatal(message)
	}
	for _, schema := range []string{"", "db.table"} {
		if message := catalogProblem(starrocks, "iceberg", schema); message == "" {
			t.Fatalf("accepted a catalog override with schema %q", schema)
		}
	}
	if message := catalogProblem(&domain.DataSource{Engine: string(datasource.PostgreSQL)}, "iceberg", "lake_db"); message == "" {
		t.Fatal("accepted a catalog on PostgreSQL")
	}
}

func TestDatasetCatalogPostgresPublicationRoundTrip(t *testing.T) {
	dsn := os.Getenv("DATASET_CATALOG_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATASET_CATALOG_TEST_DATABASE_URL to test publication against PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source, datasetDomain := platformdb.NewID(), platformdb.NewID()
	suffix := strings.ReplaceAll(source, "-", "")[:12]
	if _, err := db.ExecContext(ctx, `INSERT INTO datasources(id,slug,name,engine,host,port,database_name,username,catalog)
		VALUES ($1,$2,'Fixture','starrocks','localhost',9030,'warehouse','root','connection_catalog')`, source, "catalog-"+suffix); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM datasources WHERE id=$1`, source)
	if _, err := db.ExecContext(ctx, `INSERT INTO dataset_domains(id,name,datasource_id) VALUES ($1,$2,$3)`, datasetDomain, suffix, source); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM dataset_domains WHERE id=$1`, datasetDomain)

	repo := NewRepo(db, audit.NewRepo(db))
	write := DatasetWrite{DomainID: datasetDomain, DataSourceID: source, Kind: domain.DatasetPhysical,
		Slug: "catalog-test-" + suffix, Name: "Catalog fixture", Schema: "warehouse", Table: "events",
		DefaultLocale: "en", Enabled: true}
	row, err := repo.CreateDataset(ctx, write)
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(ctx, `DELETE FROM datasets WHERE id=$1`, row.ID)
	if row.Catalog != "" || row.SourceCatalog != "connection_catalog" || len(row.ShardKeys) != 0 {
		t.Fatalf("catalog after creation = %q, %q", row.Catalog, row.SourceCatalog)
	}
	write.Catalog = "lake_catalog"
	override, err := repo.UpdateDataset(ctx, row.ID, write, row.Version)
	if err != nil {
		t.Fatal(err)
	}
	if override.Catalog != "lake_catalog" || override.SourceCatalog != "lake_catalog" ||
		override.DataSourceID != source || override.DomainID != datasetDomain {
		t.Fatalf("dataset override changed its connection or domain: %+v", override)
	}
	write.Catalog = ""
	inherited, err := repo.UpdateDataset(ctx, row.ID, write, override.Version)
	if err != nil || inherited.Catalog != "" || inherited.SourceCatalog != "connection_catalog" || len(inherited.ShardKeys) != 0 {
		t.Fatalf("clearing the override did not restore inheritance: %+v, %v", inherited, err)
	}
}
