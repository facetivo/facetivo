package contentlanguage

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

func TestContentLanguageWithoutStoredFunctions(t *testing.T) {
	dsn := os.Getenv("CONTENT_LANGUAGE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set CONTENT_LANGUAGE_TEST_DATABASE_URL to an empty PostgreSQL test database")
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
	service := New(pool, nil)
	owner := &domain.User{ID: "00000000-0000-0000-0000-000000000001", Role: domain.RoleOwner}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}

	var installed int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM pg_proc WHERE proname IN
		('content_missing', 'content_column_gaps', 'content_language_gaps', 'content_dashboard_locale')`).Scan(&installed); err != nil || installed != 0 {
		t.Fatalf("translation functions installed: %d, %v", installed, err)
	}

	const (
		provider  = "00000000-0000-0000-0000-000000000002"
		first     = "00000000-0000-0000-0000-000000000003"
		second    = "00000000-0000-0000-0000-000000000004"
		source    = "00000000-0000-0000-0000-000000000005"
		dataset   = "00000000-0000-0000-0000-000000000006"
		board     = "00000000-0000-0000-0000-000000000007"
		unchanged = "00000000-0000-0000-0000-000000000008"
		group     = "00000000-0000-0000-0000-000000000009"
		draft     = "00000000-0000-0000-0000-000000000010"
	)
	exec(`INSERT INTO users (id, username, name, role_key, status) VALUES ($1, 'locale-owner', 'Owner', 'owner', 'active')`, owner.ID)
	exec(`INSERT INTO groups (id, name, created_by) VALUES ($1, 'Operations', $2)`, group, owner.ID)
	exec(`INSERT INTO providers (id, slug, name, base_url) VALUES ($1, 'locale-provider', 'Provider', 'http://localhost')`, provider)
	exec(`INSERT INTO agents (id, owner_id, provider_id, name, name_key, model_id, default_locale, starters, group_id)
		VALUES ($1,$3,$4,'{"en":"North","zh":"South"}','North','test','en','{"en":["Hello"]}',NULL),
		       ($2,$3,$4,'{"en":"South","zh":"SOUTH"}','South','test','en','{}',$5)`, first, second, owner.ID, provider, group)
	exec(`INSERT INTO datasources (id, slug, name, engine, host, port, username)
		VALUES ($1, 'locale-source', 'Source', 'postgresql', 'localhost', 5432, 'postgres')`, source)
	exec(`INSERT INTO datasets (id, slug, name, datasource_id, kind, schema_name, table_name, default_locale)
		VALUES ($1, 'locale_data', 'Dataset', $2, 'physical', 'public', 'events', 'en')`, dataset, source)
	exec(`INSERT INTO dataset_columns (dataset_id, name, data_type, position, column_schema)
		VALUES ($1, 'events', 'array', 3, '{"element":{"fields":[{"name":"event","labels":{"en":"Event"}}]}}')`, dataset)
	exec(`INSERT INTO dataset_measures (dataset_id, name, expression, position, description)
		VALUES ($1, 'total', 'COUNT(*)', 1, '{"en":"Total"}')`, dataset)
	exec(`INSERT INTO dashboards (id, name, body, created_by, published)
		VALUES ($1, 'Board', '{"panels":[{"id":"first","title":{"en":"Title","zh":"标题"}},{"id":"second"}],"sections":[{"filters":[{"name":{"en":"Filter"}}]}],"extra":{"keep":true}}', $4, true),
		       ($2, 'Unchanged', '{"panels":[{"id":"untouched"}]}', $4, true),
		       ($3, 'Draft', '{"panels":[{"id":"draft","title":{"en":"Draft","zh":"草稿"}}]}', $4, false)`, board, unchanged, draft, owner.ID)
	exec(`INSERT INTO roles (key, rank, builtin) VALUES ('locale-reviewer', 99, false)`)

	current, err := service.Get(ctx)
	if err != nil || current.Locale != "" {
		t.Fatalf("initial setting: %+v, %v", current, err)
	}
	input := Setting{Locale: "zh", Version: current.Version}
	pending, err := service.Set(ctx, owner, input)
	if err != nil {
		t.Fatal(err)
	}
	want := []Gap{
		{Kind: "agent", ID: first, Name: "North", Field: "duplicateName", OwnerName: "Owner"},
		{Kind: "agent", ID: first, Name: "North", Field: "starters", OwnerName: "Owner"},
		{Kind: "agent", ID: second, Name: "South", Field: "duplicateName", OwnerName: "Owner", SpaceName: "Operations"},
		{Kind: "dashboard", ID: board, Name: "Board", Field: "sections[0].filters[0].name"},
		{Kind: "dataset", ID: dataset, Name: "Dataset", Field: "columns[3] (events).element.fields[0] (event).labels"},
		{Kind: "dataset", ID: dataset, Name: "Dataset", Field: "measures[1] (total).description"},
		{Kind: "role", ID: "locale-reviewer", Name: "locale-reviewer", Field: "translations.zh.name"},
	}
	if pending.Setting != current || pending.Total != len(want) || !reflect.DeepEqual(pending.Gaps, want) {
		t.Fatalf("expected the switch to report gaps without applying it: %+v", pending)
	}

	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	err = Validate(ctx, tx, "zh", "dataset", dataset)
	var validation *httpx.Error
	if !errors.As(err, &validation) || len(validation.Fields) != 2 ||
		validation.Fields[want[4].Field] != MissingTranslation || validation.Fields[want[5].Field] != MissingTranslation {
		t.Fatalf("unexpected dataset validation: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	exec(`UPDATE agents SET starters = '{"en":["Hello"],"zh":["你好"]}' WHERE id = $1`, first)
	exec(`UPDATE agents SET name = jsonb_set(name, '{zh}', '"North"') WHERE id = $1`, second)
	exec(`UPDATE dataset_columns SET column_schema = jsonb_set(column_schema, '{element,fields,0,labels,zh}', '"事件"') WHERE dataset_id = $1`, dataset)
	exec(`UPDATE dataset_measures SET description = description || '{"zh":"合计"}' WHERE dataset_id = $1`, dataset)
	exec(`UPDATE dashboards SET body = jsonb_set(body, '{sections,0,filters,0,name,zh}', '"筛选"') WHERE id = $1`, board)
	exec(`INSERT INTO role_translations (role_key, locale, name) VALUES ('locale-reviewer', 'zh', '审阅人')`)

	applied, err := service.Set(ctx, owner, input)
	if err != nil || applied.Total != 0 || applied.Setting != (Setting{Locale: "zh", Version: current.Version + 1}) {
		t.Fatalf("apply after translations and an agent name swap: %+v, %v", applied, err)
	}
	var names string
	if err := pool.QueryRowContext(ctx, `SELECT string_agg(name_key, ',' ORDER BY id) FROM agents`).Scan(&names); err != nil || names != "South,North" {
		t.Fatalf("agent names did not swap: %q, %v", names, err)
	}
	var version int
	var body string
	if err := pool.QueryRowContext(ctx, `SELECT version, body::text FROM dashboards WHERE id = $1`, board).Scan(&version, &body); err != nil ||
		version != 2 || !strings.Contains(body, `"defaultLocale": "zh"`) || !strings.Contains(body, `"extra": {"keep": true}`) {
		t.Fatalf("dashboard locale or data changed unexpectedly: version %d, body %s, %v", version, body, err)
	}
	if err := pool.QueryRowContext(ctx, `SELECT version FROM dashboards WHERE id = $1`, unchanged).Scan(&version); err != nil || version != 1 {
		t.Fatalf("untranslated board version: %d, %v", version, err)
	}
	if err := pool.QueryRowContext(ctx, `SELECT version, body #>> '{panels,0,defaultLocale}' FROM dashboards WHERE id = $1`, draft).
		Scan(&version, &body); err != nil || version != 2 || body != "zh" {
		t.Fatalf("unpublished board locale or version did not follow the switch: %d, %s, %v", version, body, err)
	}
	var captured bool
	if err := pool.QueryRowContext(ctx, `SELECT v.name = d.name AND v.description = d.description
		AND v.body = d.body AND v.created_by IS NULL AND v.restored_from_version IS NULL
		FROM dashboard_versions v JOIN dashboards d ON d.id = v.dashboard_id AND d.version = v.version
		WHERE d.id = $1`, board).Scan(&captured); err != nil || !captured {
		t.Fatalf("published board should have an unattributed snapshot of the locale change: %t, %v", captured, err)
	}
	var skipped int
	if err := pool.QueryRowContext(ctx, `SELECT count(*) FROM dashboard_versions WHERE dashboard_id IN ($1, $2)`, unchanged, draft).
		Scan(&skipped); err != nil || skipped != 0 {
		t.Fatalf("unchanged or unpublished dashboard created snapshots: %d, %v", skipped, err)
	}
}
