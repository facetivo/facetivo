package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"
	"github.com/facetivo/facetivo/server/internal/business/data/sources"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/jackc/pgx/v5"
)

func TestBuiltInShardRoutingAcrossPostgresDatabases(t *testing.T) {
	dsn := os.Getenv("DATASET_SHARD_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATASET_SHARD_TEST_DATABASE_URL to a disposable PostgreSQL server with CREATE DATABASE access")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := platformdb.Open(ctx, dsn, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connection, err := pgx.ParseConfig(dsn)
	if err != nil || connection.Password != "" || strings.HasPrefix(connection.Host, "/") {
		t.Fatalf("use a TCP test PostgreSQL connection without a password: %v", err)
	}
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	owner := &domain.User{ID: platformdb.NewID(), Role: domain.RoleOwner}
	suffix := strings.ReplaceAll(owner.ID, "-", "")[:10]
	exec(`INSERT INTO users (id, username, name, role_key) VALUES ($1, $2, 'Shard owner', 'owner')`, owner.ID, "shard-"+suffix)
	defer db.ExecContext(context.Background(), `DELETE FROM users WHERE id = $1`, owner.ID)
	reader := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	exec(`INSERT INTO users (id, username, name, role_key) VALUES ($1, $2, 'Shard reader', 'member')`, reader.ID, "reader-"+suffix)
	defer db.ExecContext(context.Background(), `DELETE FROM users WHERE id = $1`, reader.ID)
	base := "shard_" + suffix
	routePrefix := "shard-" + suffix + "-"
	route := domain.DatasetShardRoute{Script: fmt.Sprintf(`def route(table, keys):
    bucket = str(keys["tenant_id"] %% 2)
    return {"datasource": %q + bucket, "database": %q + bucket,
            "schema": "public", "table": table + "_" + keys["order_month"].replace("-", "")}
`, routePrefix, base)}
	var returns []domain.ShardTable
	for bucket := range 2 {
		id, slug, database := platformdb.NewID(), fmt.Sprintf("%s%d", routePrefix, bucket), fmt.Sprintf("%s%d", base, bucket)
		exec(`CREATE DATABASE ` + database)
		defer db.ExecContext(context.Background(), `DROP DATABASE `+database)
		shardConfig := connection.Copy()
		shardConfig.Database = database
		shard, err := pgx.ConnectConfig(ctx, shardConfig)
		if err != nil {
			t.Fatal(err)
		}
		for _, month := range []string{"202611", "202612"} {
			name := "orders_" + month
			if _, err := shard.Exec(ctx, `CREATE TABLE `+name+` (tenant_id BIGINT, order_month TEXT, amount BIGINT)`); err != nil {
				t.Fatal(err)
			}
			if _, err := shard.Exec(ctx, `INSERT INTO `+name+` VALUES ($1, $2, $3), ($4, $2, 999), ($5, $2, 777)`,
				40+bucket, month[:4]+"-"+month[4:], (bucket+1)*10+int(month[5]-'1'), 41-bucket, 42+bucket); err != nil {
				t.Fatal(err)
			}
			route.Tables = append(route.Tables, domain.ShardTable{DataSourceID: id, ShardCoordinate: domain.ShardCoordinate{
				DataSource: slug, Database: database, Schema: "public", Table: name,
			}})
			name = "returns_" + month
			if _, err := shard.Exec(ctx, `CREATE TABLE `+name+` (tenant_id BIGINT, order_month TEXT, amount BIGINT)`); err != nil {
				t.Fatal(err)
			}
			if _, err := shard.Exec(ctx, `INSERT INTO `+name+` VALUES ($1, $2, 7)`, 40+bucket, month[:4]+"-"+month[4:]); err != nil {
				t.Fatal(err)
			}
			returns = append(returns, domain.ShardTable{DataSourceID: id, ShardCoordinate: domain.ShardCoordinate{
				DataSource: slug, Database: database, Schema: "public", Table: name,
			}})
		}
		if err := shard.Close(ctx); err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO datasources(id, slug, name, engine, host, port, database_name, username)
			VALUES ($1, $2, 'Shard fixture', 'postgresql', $3, $4, $5, $6)`, id, slug, connection.Host, connection.Port, database, connection.User)
		defer db.ExecContext(context.Background(), `DELETE FROM datasources WHERE id = $1`, id)
	}
	pool := datasource.NewPool(time.Minute, 4)
	defer pool.Close()
	repo, authz, scopes := testData(db)
	src := sources.NewSources(sources.NewRepo(db, audit.NewRepo(db)), authz, scopes, nil, pool)
	service := NewDatasets(repo, authz, scopes, src)
	keys := []string{"tenant_id", "order_month"}
	columns := []domain.DatasetColumn{
		{Name: "tenant_id", DataType: "number", Filterable: true},
		{Name: "order_month", DataType: "text", Filterable: true},
		{Name: "amount", DataType: "number", Filterable: true, Aggregatable: true},
	}
	cfg := domain.DomainSharding{Keys: keys, Script: route.Script,
		Tables: map[string][]domain.ShardTable{"orders": route.Tables, "returns": returns}}
	sharding, _ := json.Marshal(cfg)
	domainInput := datasetDomainInput{Name: "Shard domain " + suffix, Kind: domain.DatasetDomainSharded, Sharding: sharding}
	var validation *httpx.Error
	if _, err := service.saveDatasetDomain(ctx, owner, "", datasetDomainInput{
		Name: domainInput.Name, DataSourceID: route.Tables[0].DataSourceID,
		Sharding: json.RawMessage(`{"mode":"external","keys":["tenant_id"]}`),
	}); !errors.As(err, &validation) || validation.Fields["sharding"] == "" {
		t.Fatalf("removed middleware configuration was accepted: %v", err)
	}
	sales, err := service.saveDatasetDomain(ctx, owner, "", domainInput)
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM dataset_domains WHERE id = $1`, sales.ID)
	input := DatasetInput{Slug: "orders-" + suffix, Name: "Orders", Kind: domain.DatasetPhysical,
		DomainID: &sales.ID, Table: "orders", Columns: &columns}
	wrongColumns := append([]domain.DatasetColumn(nil), columns...)
	wrongColumns[1].DataType = "number"
	wrong := input
	wrong.Columns = &wrongColumns
	if _, err := service.Create(ctx, owner, wrong); !errors.As(err, &validation) || !strings.Contains(validation.Fields["shardRoute.tables"], "order_month") {
		t.Fatalf("expected publication to reject an incompatible table schema: %v", err)
	}
	item, err := service.Create(ctx, owner, input)
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM datasets WHERE id = $1`, item.ID)
	if item.DomainID != sales.ID || item.DomainKind != domain.DatasetDomainSharded || item.DataSourceID != "" ||
		item.SourceEngine != "postgresql" || item.ShardRoute == nil || len(item.ShardRoute.Tables) != 4 {
		t.Fatalf("routed dataset lost its binding: %+v", item)
	}
	single, err := service.saveDatasetDomain(ctx, owner, "", datasetDomainInput{
		Name: "Single connection " + suffix, DataSourceID: route.Tables[0].DataSourceID,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM dataset_domains WHERE id = $1`, single.ID)
	existing, err := service.Create(ctx, owner, DatasetInput{
		Slug: "existing-orders-" + suffix, Name: "Existing orders", DomainID: &single.ID,
		Kind: domain.DatasetPhysical, Schema: "public", Table: "orders_202611", Columns: &columns,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM datasets WHERE id = $1`, existing.ID)
	converted := cfg
	converted.Script = strings.Replace(route.Script, `table + "_" + keys["order_month"].replace("-", "")`, "table", 1)
	converted.Tables = map[string][]domain.ShardTable{"orders_202611": {route.Tables[0], route.Tables[2]}}
	convertedConfig, _ := json.Marshal(converted)
	if _, err := service.saveDatasetDomain(ctx, owner, single.ID, datasetDomainInput{
		Name: single.Name, ExpectedVersion: single.Version, Sharding: convertedConfig,
	}); err != nil {
		t.Fatal(err)
	}
	afterConversion, err := repo.GetDataset(ctx, existing.ID)
	if err != nil || afterConversion.DomainID != single.ID || afterConversion.Version != existing.Version+1 ||
		afterConversion.DataSourceID != "" || afterConversion.Schema != "" || afterConversion.ShardRoute == nil {
		t.Fatalf("enabling sharding changed the existing domain membership or failed to resolve its table: %+v, %v", afterConversion, err)
	}

	returnInput := input
	returnInput.Slug, returnInput.Name, returnInput.Table = "returns-"+suffix, "Returns", "returns"
	returnInput.Restricted = true
	returnItem, err := service.Create(ctx, owner, returnInput)
	if err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DELETE FROM datasets WHERE id = $1`, returnItem.ID)
	returnQuery := fmt.Sprintf(`SELECT SUM(amount) AS total FROM "%s" WHERE tenant_id = 41 AND order_month = '2026-12'`, returnItem.Slug)
	if result, err := service.AskSQLInDomain(ctx, reader, "", sales.ID, returnQuery); result != nil || err == nil {
		t.Fatalf("the routed dataset ignored its restriction: %+v, %v", result, err)
	}
	exec(`INSERT INTO dataset_domain_grants (domain_id, principal_type, principal_id) VALUES ($1, 'user', $2)`, sales.ID, reader.ID)
	answer, err := service.AskSQLInDomain(ctx, reader, "", sales.ID, returnQuery)
	if err != nil || fmt.Sprint(answer.Rows) != "[[7]]" {
		t.Fatalf("shared route did not resolve the second logical table: %+v, %v", answer, err)
	}
	for _, right := range []string{item.Slug, returnItem.Slug} {
		join := fmt.Sprintf(`SELECT a.tenant_id FROM "%s" a JOIN "%s" b ON a.tenant_id = b.tenant_id
			WHERE a.tenant_id = 41 AND a.order_month = '2026-12' AND b.tenant_id = 41 AND b.order_month = '2026-12'`, item.Slug, right)
		if _, err := service.PrepareDatasetSQL(ctx, reader, "", sales.ID, join); !errors.As(err, &validation) ||
			!strings.Contains(validation.Fields["from.dataset"], "do not support JOIN") {
			t.Fatalf("SQL accepted a JOIN in a sharded domain: %v", err)
		}
	}
	removedTable := cfg
	removedTable.Tables = map[string][]domain.ShardTable{"orders": route.Tables}
	removed, _ := json.Marshal(removedTable)
	if _, err := service.saveDatasetDomain(ctx, owner, sales.ID, datasetDomainInput{
		Name: sales.Name, ExpectedVersion: sales.Version, Sharding: removed,
	}); !errors.As(err, &validation) || !strings.Contains(validation.Fields["shardRoute.tables"], "returns") {
		t.Fatalf("the domain removed a logical table still in use: %v", err)
	}
	query := func(tenant int, month string) string {
		return fmt.Sprintf(`SELECT SUM(amount) AS total FROM "%s" WHERE tenant_id = %d AND order_month = '%s'`, item.Slug, tenant, month)
	}
	for _, sample := range []struct {
		tenant int
		month  string
		total  string
	}{{40, "2026-11", "10"}, {40, "2026-12", "11"}, {41, "2026-12", "21"}} {
		answer, err := service.AskSQL(ctx, reader, "", query(sample.tenant, sample.month))
		if err != nil {
			t.Fatal(err)
		}
		if len(answer.Rows) != 1 || fmt.Sprint(answer.Rows[0][0]) != sample.total || answer.Source != routePrefix+fmt.Sprint(sample.tenant%2) {
			t.Fatalf("wrong shard result for %+v: %+v", sample, answer)
		}
	}
	prepared, err := service.PrepareDatasetSQL(ctx, reader, "", "", query(41, "2026-12"))
	if err != nil || prepared.SourceID != route.Tables[2].DataSourceID {
		t.Fatalf("async SQL did not bind the physical connection: %+v, %v", prepared, err)
	}
	async, err := service.RunDatasetSQL(ctx, reader, prepared, 25, time.Second)
	if err != nil || len(async.Rows) != 1 || fmt.Sprint(async.Rows[0][0]) != "21" {
		t.Fatalf("async SQL read the wrong shard: %+v, %v", async, err)
	}
	if _, err := service.AskSQL(ctx, reader, "", query(40, "2026-10")); !errors.As(err, &validation) || validation.Code != "shard_route_failed" {
		t.Fatalf("expected refusal outside the allowlist: %v", err)
	}
	if _, err := service.AskSQL(ctx, reader, "", fmt.Sprintf(`SELECT COUNT(*) AS n FROM "%s" WHERE tenant_id = 40`, item.Slug)); !errors.As(err, &validation) || !strings.Contains(validation.Fields["where"], "order_month") {
		t.Fatalf("expected a missing key refusal: %v", err)
	}
	sample, err := service.PreviewShardRoute(ctx, owner, ShardRoutePreviewInput{Route: route, Table: "orders", ShardKeys: keys,
		KeysJSON: `{"tenant_id":41,"order_month":"2026-12"}`})
	if err != nil || sample != route.Tables[3].ShardCoordinate {
		t.Fatalf("incorrect route preview: %+v, %v", sample, err)
	}
	if _, err := service.PreviewShardRoute(ctx, reader, ShardRoutePreviewInput{}); !errors.As(err, &validation) || validation.Status != http.StatusForbidden {
		t.Fatalf("a reader may not test route scripts: %v", err)
	}
	encoded, err := json.Marshal(workbenchDataset{Dataset: item})
	if err != nil || strings.Contains(string(encoded), "shardRoute") || !strings.Contains(string(encoded), "shardKeys") {
		t.Fatalf("workbench exposed the routing configuration: %s, %v", encoded, err)
	}
	oldBinding := prepared.Binding
	updated, err := service.Update(ctx, owner, item.ID, UpdateDatasetInput{DatasetInput: input, ExpectedVersion: item.Version})
	if err != nil || updated.ShardRoute == nil || updated.Version != item.Version+1 {
		t.Fatalf("update lost the routing configuration: %+v, %v", updated, err)
	}
	prepared, err = service.PrepareDatasetSQL(ctx, reader, "", "", query(41, "2026-12"))
	if err != nil || prepared.MatchesBinding(oldBinding) {
		t.Fatalf("async SQL accepted a stale dataset revision: %+v, %v", prepared, err)
	}

	// The single-route fixture above includes deliberately misplaced rows to verify its WHERE is
	// preserved. Fan-out is published only once the tables contain disjoint shard-key tuples.
	for bucket := range 2 {
		config := connection.Copy()
		config.Database = fmt.Sprintf("%s%d", base, bucket)
		shard, err := pgx.ConnectConfig(ctx, config)
		if err != nil {
			t.Fatal(err)
		}
		_, err = shard.Exec(ctx, fmt.Sprintf(`DELETE FROM orders_202611 WHERE tenant_id %% 2 <> %d;
			DELETE FROM orders_202612 WHERE tenant_id %% 2 <> %d`, bucket, bucket))
		if err == nil && bucket == 0 {
			_, err = shard.Exec(ctx, `INSERT INTO orders_202611 VALUES (40, '2026-11', 30), (40, '2026-11', 30)`)
		}
		shard.Close(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}
	global := func(selectSQL string) string { return strings.ReplaceAll(selectSQL, "{orders}", `"`+item.Slug+`"`) }
	countSQL := global(`SELECT COUNT(DISTINCT tenant_id, order_month) AS n FROM {orders}`)
	if _, err := service.AskSQL(ctx, reader, "", countSQL); err == nil {
		t.Fatal("fan-out worked before it was enabled")
	}
	for i := range columns {
		if columns[i].Name != "amount" {
			columns[i].Dimension = true
		}
	}
	cfg.AllowFanout = true
	domainInput.Sharding, _ = json.Marshal(cfg)
	domainInput.ExpectedVersion = sales.Version
	sales, err = service.saveDatasetDomain(ctx, owner, sales.ID, domainInput)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := repo.GetDataset(ctx, item.ID)
	if err != nil || latest.Version != updated.Version+1 {
		t.Fatalf("domain change did not invalidate dataset bindings: %+v, %v", latest, err)
	}
	input.AnswerTTLSeconds = new(30)
	updated, err = service.Update(ctx, owner, item.ID, UpdateDatasetInput{DatasetInput: input, ExpectedVersion: latest.Version})
	if err != nil || !shapeOf(updated).ShardFanout {
		t.Fatalf("fan-out was not published: %v", err)
	}
	for _, sample := range []struct{ sql, want string }{
		{countSQL, "[[8]]"},
		{global(`SELECT COUNT(DISTINCT (tenant_id, order_month)) AS n FROM {orders}`), "[[8]]"},
		{global(`SELECT COUNT(DISTINCT tenant_id) AS n FROM {orders} WHERE order_month = '2026-12'`), "[[4]]"},
		{global(`SELECT COUNT(DISTINCT tenant_id, order_month) FILTER (WHERE amount < 100) AS n FROM {orders}`), "[[4]]"},
		{global(`SELECT DISTINCT tenant_id, order_month FROM {orders} ORDER BY tenant_id DESC, order_month LIMIT 3 OFFSET 1`),
			"[[43 2026-12] [42 2026-11] [42 2026-12]]"},
		{global(`SELECT DISTINCT tenant_id FROM {orders} WHERE order_month = '2026-12' ORDER BY tenant_id`), "[[40] [41] [42] [43]]"},
		{global(`SELECT tenant_id, order_month, SUM(amount) AS total, COUNT(DISTINCT amount) AS n, percentile(amount, 0.5) AS midpoint
			FROM {orders} GROUP BY tenant_id, order_month HAVING SUM(amount) < 100 ORDER BY AVG(amount) DESC, tenant_id LIMIT 3 OFFSET 1`),
			"[[41 2026-12 21 1 21] [41 2026-11 20 1 20] [40 2026-12 11 1 11]]"},
		{global(`SELECT tenant_id, SUM(amount) AS total FROM {orders} WHERE order_month = '2026-12' GROUP BY tenant_id ORDER BY tenant_id`),
			"[[40 11] [41 21] [42 777] [43 777]]"},
		{global(`SELECT COUNT(DISTINCT tenant_id, order_month) AS n FROM {orders} WHERE amount < 0`), "[[0]]"},
		{global(`SELECT DISTINCT tenant_id, order_month FROM {orders} LIMIT 0`), "[]"},
	} {
		answer, err := service.AskSQL(ctx, reader, "", sample.sql)
		if err != nil || fmt.Sprint(answer.Rows) != sample.want {
			t.Fatalf("%s\nwant %s, got %+v, %v", sample.sql, sample.want, answer, err)
		}
	}
	for _, sql := range []string{
		`SELECT DISTINCT tenant_id FROM {orders}`,
		`SELECT COUNT(DISTINCT tenant_id) AS n FROM {orders}`,
		`SELECT DISTINCT tenant_id, order_month FROM {orders} WHERE tenant_id = 40 AND tenant_id = 41`,
		`SELECT tenant_id, SUM(amount) AS total FROM {orders} GROUP BY tenant_id`,
		`SELECT tenant_id, order_month, SUM(amount) AS total FROM {orders} GROUP BY ROLLUP(tenant_id, order_month)`,
		`SELECT tenant_id, order_month, SUM(amount) AS total FROM {orders} GROUP BY GROUPING SETS ((tenant_id, order_month), (tenant_id))`,
		`SELECT tenant_id, order_month, rank() OVER (ORDER BY SUM(amount)) AS r FROM {orders} GROUP BY tenant_id, order_month`,
	} {
		if _, err := service.AskSQL(ctx, reader, "", global(sql)); !errors.As(err, &validation) || validation.Fields["where"] == "" {
			t.Fatalf("unsafe query was not rejected by the shard proof: %s, %v", sql, err)
		}
	}
	prepared, err = service.PrepareDatasetSQL(ctx, reader, "", "", global(`SELECT DISTINCT tenant_id, order_month FROM {orders} ORDER BY tenant_id DESC, order_month LIMIT 3 OFFSET 1`))
	if err != nil || prepared.SourceID != "" || prepared.plan.shards == nil {
		t.Fatalf("workbench SQL did not prepare a multi-shard query: %+v, %v", prepared, err)
	}
	async, err = service.RunDatasetSQL(ctx, reader, prepared, 1, time.Second)
	if err != nil || !async.Truncated || fmt.Sprint(async.Rows) != "[[43 2026-12]]" {
		t.Fatalf("workbench SQL did not apply its preview cap globally: %+v, %v", async, err)
	}
	// A successful cached count cannot hide an unavailable shard.
	if answer, err := service.AskSQL(ctx, reader, "", countSQL); err != nil || !answer.Cached || fmt.Sprint(answer.Rows) != "[[8]]" {
		t.Fatalf("the exact count was not available in the cache: %+v, %v", answer, err)
	}
	exec(`UPDATE datasources SET enabled = false, version = version + 1 WHERE id = $1`, route.Tables[2].DataSourceID)
	if answer, err := service.AskSQL(ctx, reader, "", countSQL); answer != nil || !errors.As(err, &validation) || validation.Code != "shard_unavailable" {
		t.Fatalf("an unavailable shard should fail the entire query: %+v, %v", answer, err)
	}
	exec(`UPDATE datasources SET enabled = true, version = version + 1 WHERE id = $1`, route.Tables[2].DataSourceID)
	newBinding, err := service.PrepareDatasetSQL(ctx, reader, "", "", countSQL)
	if err != nil {
		t.Fatal(err)
	}
	config := connection.Copy()
	config.Database = base + "1"
	shard, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	_, err = shard.Exec(ctx, `DROP TABLE orders_202612`)
	shard.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if answer, err := service.RunDatasetSQL(ctx, reader, newBinding, 5, time.Second); err == nil || len(answer.Rows) != 0 {
		t.Fatalf("a physical query failure should return no partial rows: %+v, %v", answer, err)
	}
}

func shardRouteJSON(route *domain.DatasetShardRoute) []byte {
	if route == nil {
		return nil
	}
	data, _ := json.Marshal(route)
	return data
}

func shardKeysJSON(keys []string) []byte {
	if len(keys) == 0 {
		return []byte("[]")
	}
	data, _ := json.Marshal(keys)
	return data
}
