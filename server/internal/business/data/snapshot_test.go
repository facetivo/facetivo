package data

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/audit"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestDatasetSnapshotComplete(t *testing.T) {
	ctx := context.Background()
	loaders := []struct {
		name string
		load func(*Repo) (*domain.Dataset, error)
	}{
		{"GetDataset", func(s *Repo) (*domain.Dataset, error) { return s.GetDataset(ctx, "dataset-1") }},
		{"DatasetBySlug", func(s *Repo) (*domain.Dataset, error) { return s.DatasetBySlug(ctx, " orders ") }},
	}
	for _, loader := range loaders {
		for _, switchAfter := range []string{"record", "columns"} {
			t.Run(loader.name+"/publish-after-"+switchAfter, func(t *testing.T) {
				s, state := newDatasetSnapshotStore(t, switchAfter, false)
				old, err := loader.load(s)
				if err != nil {
					t.Fatalf("read old snapshot: %v", err)
				}
				assertDatasetSnapshot(t, old, datasetSnapshotFixture("dataset-1", 1))
				latest, err := loader.load(s)
				if err != nil {
					t.Fatalf("read new snapshot: %v", err)
				}
				assertDatasetSnapshot(t, latest, datasetSnapshotFixture("dataset-1", 2))

				var want []datasetSnapshotEvent
				if loader.name == "DatasetBySlug" {
					want = append(want, datasetSnapshotEvent{kind: "slug", conn: 1, id: "dataset-1", version: 1})
				}
				want = append(want, datasetSnapshotReadEvents(1, "dataset-1", 1, switchAfter)...)
				if loader.name == "DatasetBySlug" {
					want = append(want, datasetSnapshotEvent{kind: "slug", conn: 1, id: "dataset-1", version: 2})
				}
				want = append(want, datasetSnapshotReadEvents(2, "dataset-1", 2, "")...)
				assertDatasetSnapshotEvents(t, state, want)
			})
		}
	}
}

func TestDatasetSnapshotSchemaJSONErrorsAreNotIgnored(t *testing.T) {
	for _, raw := range []string{
		`{`, `null`, `[]`, `{"fields":"wrong"}`, `{"fields":[{"name":"f","dimension":"true"}]}`,
		`{"fields":[{"name":"f","labels":{"en":4}}]}`, `{"name":"duplicate-root"}`,
		`{"fields":[{"name":"f","binding":"secret"}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			repo, state := newDatasetSnapshotStore(t, "", false)
			state.schemaOverride = []byte(raw)
			_, err := repo.GetDataset(context.Background(), "dataset-1")
			if err == nil || !strings.Contains(err.Error(), "decode dataset column D schema") {
				t.Fatalf("invalid JSON did not produce an error: %v", err)
			}
			if last := state.events[len(state.events)-1]; last.kind != "rollback" {
				t.Fatalf("failed snapshot was not rolled back: %v", state.events)
			}
		})
	}
}

func TestDatasetSnapshotSchemaValidationRejectsDecodedDeclarations(t *testing.T) {
	cases := []struct {
		name   string
		kind   string
		schema string
	}{
		{"null field", "struct", `{"fields":[null]}`},
		{"field missing name", "struct", `{"fields":[{"dataType":"text"}]}`},
		{"duplicate sibling names", "struct", `{"fields":[{"name":"F","dataType":"text"},{"name":"f","dataType":"number"}]}`},
		{"invalid local name", "struct", `{"fields":[{"name":"a.b","dataType":"text"}]}`},
		{"child field expression", "struct", `{"fields":[{"name":"f","dataType":"text","expression":"secret"}]}`},
		{"element name", "array", `{"element":{"name":"f","dataType":"text"}}`},
		{"element expression", "array", `{"element":{"dataType":"text","expression":"secret"}}`},
		{"key name", "map", `{"key":{"name":"k","dataType":"text"},"value":{"dataType":"number"}}`},
		{"value name", "map", `{"key":{"dataType":"text"},"value":{"name":"v","dataType":"number"}}`},
		{"key expression", "map", `{"key":{"dataType":"text","expression":"secret"},"value":{"dataType":"number"}}`},
		{"value expression", "map", `{"key":{"dataType":"text"},"value":{"dataType":"number","expression":"secret"}}`},
		{"key permissions", "map", `{"key":{"dataType":"text","dimension":true},"value":{"dataType":"number"}}`},
		{"key is not scalar", "map", `{"key":{"dataType":"struct"},"value":{"dataType":"number"}}`},
		{"empty fields", "struct", `{"fields":[]}`},
		{"missing key", "map", `{"value":{"dataType":"number"}}`},
		{"missing value", "map", `{"key":{"dataType":"text"}}`},
		{"scalar child schema", "text", `{"element":{"dataType":"text"}}`},
		{"array misuses fields", "array", `{"fields":[{"name":"f","dataType":"text"}]}`},
		{"map misuses element", "map", `{"element":{"dataType":"text"}}`},
		{"field unknown type", "struct", `{"fields":[{"name":"f","dataType":"typo"}]}`},
		{"field array format", "struct", `{"fields":[{"name":"f","dataType":"text","format":[]}]}`},
		{"field invalid timezone", "struct", `{"fields":[{"name":"f","dataType":"datetime","format":{"tz":"+08:00"}}]}`},
		{"state usage", "struct", `{"fields":[{"name":"f","dataType":"hll","dimension":true}]}`},
		{"nested unknown array permissions", "array", `{"element":{"dataType":"array","filterable":true}}`},
		{"nested unknown map permissions", "array", `{"element":{"dataType":"map","allowMapKeys":true}}`},
		{"nested unknown struct permissions", "array", `{"element":{"dataType":"struct","aggregatable":true}}`},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			repo, state := newDatasetSnapshotStore(t, "", false)
			column := domain.DatasetColumn{Name: "D", DataType: one.kind, Format: []byte(`{}`)}
			state.columnOverride, state.schemaOverride = &column, []byte(one.schema)
			_, err := repo.GetDataset(context.Background(), "dataset-1")
			if err == nil || !strings.Contains(err.Error(), "decode dataset column D schema") {
				t.Fatalf("decoded invalid schema did not produce an error: %v", err)
			}
			if last := state.events[len(state.events)-1]; last.kind != "rollback" {
				t.Fatalf("validation failure did not roll back the read snapshot: %v", state.events)
			}
		})
	}
}

func TestDatasetSnapshotSchemaValidationPreservesAuthoredContent(t *testing.T) {
	repo, state := newDatasetSnapshotStore(t, "", false)
	column := datasetSnapshotFixture("dataset-1", 1).Columns[0]
	column.NativeType, column.Expression = " STRUCT ", " untouched_expression "
	column.Description, column.Labels = map[string]string{"zh": " Original description "}, map[string]string{"zh": " Original name "}
	column.Fields = []domain.DatasetColumn{
		{Name: "legacy_time", DataType: "datetime", Format: []byte(`{"tz":"UTC"}`), Position: 17},
		{Name: "legacy_map", DataType: "map<text,number>", Format: []byte(`{"custom":true}`)},
		{Name: "text", DataType: "text", Dimension: true, Format: []byte(`{"custom":true}`),
			Labels: map[string]string{"zh": " Field name "}, Description: map[string]string{"en": " original description "}},
		{Name: "opaque_array", DataType: "array", Format: []byte(`{}`)},
		{Name: "opaque_struct", DataType: "struct", Format: []byte(`{}`)},
		{Name: "opaque_map", DataType: "map", Format: []byte(`{}`)},
		{Name: "map", DataType: "map", Format: []byte(`{}`), Key: &domain.DatasetColumn{DataType: "date", Format: []byte(`{}`)},
			Value: &domain.DatasetColumn{DataType: "number", Format: []byte(`{}`)}},
	}
	state.columnOverride = &column
	got, err := repo.GetDataset(context.Background(), "dataset-1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Columns[0], column) {
		t.Fatalf("read validation changed content or added permissions:\ngot: %+v\nwant: %+v", got.Columns[0], column)
	}
}

func TestDatasetSnapshotSchemaUnknownAndLegacyContracts(t *testing.T) {
	for _, kind := range []string{"struct", "map", "array"} {
		for _, flag := range []string{"none", "temporal", "dimension", "filterable", "aggregatable", "AllowMapKeys"} {
			t.Run(kind+"/"+flag, func(t *testing.T) {
				repo, state := newDatasetSnapshotStore(t, "", false)
				column := domain.DatasetColumn{Name: "D", DataType: kind, Format: []byte(`{}`)}
				switch flag {
				case "temporal":
					column.Temporal = true
				case "dimension":
					column.Dimension = true
				case "filterable":
					column.Filterable = true
				case "aggregatable":
					column.Aggregatable = true
				case "AllowMapKeys":
					column.AllowMapKeys = true
				}
				state.columnOverride = &column
				if kind == "array" {
					state.schemaOverride = []byte(`{"element":null}`)
				}
				_, err := repo.GetDataset(context.Background(), "dataset-1")
				if (err != nil) != (flag != "none") {
					t.Fatalf("permission validation for an explicit unknown schema is incorrect: %v", err)
				}
			})
		}
	}
	for _, kind := range []string{"array", "datetime", "map<text,number>"} {
		t.Run("legacy/"+kind, func(t *testing.T) {
			repo, state := newDatasetSnapshotStore(t, "", false)
			column := datasetSnapshotFixture("dataset-1", 1).Columns[0]
			column.DataType, column.Fields = kind, nil
			column.Dimension, column.Filterable = true, false
			state.columnOverride = &column
			got, err := repo.GetDataset(context.Background(), "dataset-1")
			if err != nil || !reflect.DeepEqual(got.Columns[0], column) {
				t.Fatalf("legacy content with an empty schema was rejected or granted permissions: %+v, %v", got, err)
			}
		})
	}
	t.Run("explicit_root_format/null", func(t *testing.T) {
		repo, state := newDatasetSnapshotStore(t, "", false)
		column := datasetSnapshotFixture("dataset-1", 1).Columns[0]
		column.Format = []byte(`null`)
		state.columnOverride = &column
		got, err := repo.GetDataset(context.Background(), "dataset-1")
		if err != nil {
			t.Fatalf("a null format was refused: %v", err)
		}
		if string(got.Columns[0].Format) != "{}" {
			t.Fatalf("a null format was not read as an empty bag: %s", got.Columns[0].Format)
		}
	})
	for _, raw := range []string{`[]`, `42`, `"text"`} {
		t.Run("explicit_root_format/"+raw, func(t *testing.T) {
			repo, state := newDatasetSnapshotStore(t, "", false)
			column := datasetSnapshotFixture("dataset-1", 1).Columns[0]
			column.Format = []byte(raw)
			state.columnOverride = &column
			if _, err := repo.GetDataset(context.Background(), "dataset-1"); err == nil {
				t.Fatal("explicit root with nonobject format was read successfully")
			}
		})
	}
}

func TestDatasetSnapshotSchemaValidationBounds(t *testing.T) {
	for _, depth := range []int{64, 65} {
		t.Run(fmt.Sprintf("depth%d", depth), func(t *testing.T) {
			column := domain.DatasetColumn{DataType: "text", Format: []byte(`{}`)}
			for i := 1; i < depth; i++ {
				child := column
				column = domain.DatasetColumn{DataType: "array", Element: &child, Format: []byte(`{}`)}
			}
			column.Name, column.Format = "D", []byte(`{}`)
			repo, state := newDatasetSnapshotStore(t, "", false)
			state.columnOverride = &column
			_, err := repo.GetDataset(context.Background(), "dataset-1")
			if (err != nil) != (depth > 64) {
				t.Fatalf("read depth %d validation is incorrect: %v", depth, err)
			}
		})
	}
	for _, count := range []int{4096, 4097} {
		t.Run(fmt.Sprintf("nodes%d", count), func(t *testing.T) {
			column := domain.DatasetColumn{Name: "D", DataType: "struct", Format: []byte(`{}`), Fields: make([]domain.DatasetColumn, count-1)}
			for i := range column.Fields {
				column.Fields[i] = domain.DatasetColumn{Name: fmt.Sprintf("f%d", i), DataType: "text", Format: []byte(`{}`)}
			}
			repo, state := newDatasetSnapshotStore(t, "", false)
			state.columnOverride = &column
			_, err := repo.GetDataset(context.Background(), "dataset-1")
			if (err != nil) != (count > 4096) {
				t.Fatalf("read node count %d validation is incorrect: %v", count, err)
			}
		})
	}
}

func TestDatasetSnapshotBySlugResolvedID(t *testing.T) {
	// ID lookup precedes the snapshot; the ID may update and its slug may be rebound.
	// Read the resolved ID's complete version without mixing in the new slug target.
	s, state := newDatasetSnapshotStore(t, "slug", true)
	got, err := s.DatasetBySlug(context.Background(), " orders ")
	if err != nil {
		t.Fatalf("read resolved ID snapshot: %v", err)
	}
	wantDataset := datasetSnapshotFixture("dataset-1", 2)
	wantDataset.Slug = "orders-previous"
	assertDatasetSnapshot(t, got, wantDataset)

	got, err = s.DatasetBySlug(context.Background(), "orders")
	if err != nil {
		t.Fatalf("read rebound slug: %v", err)
	}
	assertDatasetSnapshot(t, got, datasetSnapshotFixture("dataset-2", 2))
	want := []datasetSnapshotEvent{
		{kind: "slug", conn: 1, id: "dataset-1", version: 1},
		{kind: "publish", version: 2},
	}
	want = append(want, datasetSnapshotReadEvents(1, "dataset-1", 2, "")...)
	want = append(want, datasetSnapshotEvent{kind: "slug", conn: 1, id: "dataset-2", version: 2})
	want = append(want, datasetSnapshotReadEvents(2, "dataset-2", 2, "")...)
	assertDatasetSnapshotEvents(t, state, want)
}

func assertDatasetSnapshot(t *testing.T, got, want *domain.Dataset) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot mixed locations, versions or child records:\ngot: %+v\nwant: %+v", got, want)
	}
	if len(got.Columns) != 1 || got.Columns[0].Name != "D" || got.Columns[0].Dimension != (got.Version == 2) {
		t.Fatalf("location and D permission disagree: version=%d location=%s/%s/%s columns=%+v",
			got.Version, got.DataSourceID, got.Schema, got.Table, got.Columns)
	}
}

func datasetSnapshotReadEvents(tx int, id string, version int64, switchAfter string) []datasetSnapshotEvent {
	events := []datasetSnapshotEvent{{kind: "begin", conn: 1, tx: tx,
		opts: driver.TxOptions{Isolation: driver.IsolationLevel(sql.LevelRepeatableRead), ReadOnly: true}}}
	for _, kind := range []string{"record", "columns", "measures"} {
		events = append(events, datasetSnapshotEvent{kind: kind, conn: 1, tx: tx, id: id, version: version})
		if kind == switchAfter {
			events = append(events, datasetSnapshotEvent{kind: "publish", version: 2})
		}
	}
	return append(events, datasetSnapshotEvent{kind: "commit", conn: 1, tx: tx})
}

func assertDatasetSnapshotEvents(t *testing.T, state *datasetSnapshotConnector, want []datasetSnapshotEvent) {
	t.Helper()
	state.mu.Lock()
	defer state.mu.Unlock()
	if !reflect.DeepEqual(state.events, want) {
		t.Fatalf("BeginTx options, connection/transaction, ID, version or read order mismatch:\ngot: %+v\nwant: %+v", state.events, want)
	}
	if state.version != 2 || state.switchAfter != "" {
		t.Fatalf("concurrent version publication did not occur: version=%d switchAfter=%q", state.version, state.switchAfter)
	}
}

func datasetSnapshotFixture(id string, version int64) *domain.Dataset {
	location := "oldlocation"
	if version == 2 {
		location = "newlocation"
	}
	marker := fmt.Sprintf("%s-%s", id, location)
	bound := int(version * 10)
	return &domain.Dataset{
		ID: id, Slug: "orders", Name: marker, DataSourceID: marker + "-source",
		Kind: domain.DatasetPhysical, Schema: marker + "-schema", Table: marker + "-table", ResultMode: domain.DatasetResultDetail,
		Description: marker, DefaultLocale: "zh", Enabled: true, Version: version,
		QueryTimeoutSeconds: &bound, AnswerTTLSeconds: &bound, RefreshSeconds: &bound,
		DataSourceSlug: marker + "-source", DataSourceName: marker + "-source", SourceEngine: "postgres",
		ColumnCount: 1, MeasureCount: 1,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, int(version), 0, 0, 0, 0, time.UTC),
		Columns: []domain.DatasetColumn{{
			Name: "D", NativeType: "STRUCT<released TEXT>", DataType: "struct", Expression: marker,
			Fields: []domain.DatasetColumn{{
				Name: "released", NativeType: "TEXT", DataType: "text", Dimension: version == 2,
				Format: []byte(`{}`), Labels: map[string]string{"zh": marker},
			}},
			Filterable: true, Dimension: version == 2,
			Format:      []byte(fmt.Sprintf(`{"version":%d}`, version)),
			Description: map[string]string{"zh": marker}, Labels: map[string]string{"zh": marker},
			Tags: []string{marker}, Position: int(version),
		}},
		Measures: []domain.DatasetMeasure{{
			Name: "measure-" + marker, Expression: "COUNT(" + marker + ")",
			Description: map[string]string{"zh": marker}, Labels: map[string]string{"zh": marker},
			Tags: []string{marker}, Position: int(version),
		}},
	}
}

// Queries use database/sql; transactions pin a version on their first read.
// Only RepeatableRead preserves it; other reads see the current version.
type datasetSnapshotConnector struct {
	mu             sync.Mutex
	version        int64
	slugID         string
	rebindSlug     bool
	switchAfter    string
	connections    int
	transactions   int
	events         []datasetSnapshotEvent
	publish        chan struct{}
	committed      chan struct{}
	schemaOverride []byte
	columnOverride *domain.DatasetColumn
}

type datasetSnapshotEvent struct {
	kind    string
	conn    int
	tx      int
	id      string
	version int64
	opts    driver.TxOptions
}

func newDatasetSnapshotStore(t *testing.T, switchAfter string, rebindSlug bool) (*Repo, *datasetSnapshotConnector) {
	t.Helper()
	state := &datasetSnapshotConnector{
		version: 1, slugID: "dataset-1", rebindSlug: rebindSlug, switchAfter: switchAfter,
		publish: make(chan struct{}), committed: make(chan struct{}),
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-stop:
			return
		case <-state.publish:
		}
		state.mu.Lock()
		state.version = 2
		if state.rebindSlug {
			state.slugID = "dataset-2"
		}
		state.events = append(state.events, datasetSnapshotEvent{kind: "publish", version: 2})
		state.mu.Unlock()
		close(state.committed)
	}()
	t.Cleanup(func() { close(stop); <-done })
	db := sql.OpenDB(state)
	t.Cleanup(func() { _ = db.Close() })
	return NewRepo(db, audit.NewRepo(db)), state
}

func (s *datasetSnapshotConnector) Connect(context.Context) (driver.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connections++
	return &datasetSnapshotConn{state: s, id: s.connections}, nil
}
func (*datasetSnapshotConnector) Driver() driver.Driver { return datasetSnapshotDriver{} }

type datasetSnapshotDriver struct{}

func (datasetSnapshotDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("snapshot test supports only Connector, never a real database")
}

type datasetSnapshotConn struct {
	state *datasetSnapshotConnector
	id    int
	tx    *datasetSnapshotTx
}

func (*datasetSnapshotConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("snapshot test must not prepare or write SQL")
}
func (*datasetSnapshotConn) Close() error { return nil }
func (*datasetSnapshotConn) Begin() (driver.Tx, error) {
	return nil, errors.New("snapshot options must be passed explicitly through BeginTx")
}
func (c *datasetSnapshotConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if c.tx != nil {
		return nil, errors.New("connection already has a transaction")
	}
	c.state.transactions++
	c.tx = &datasetSnapshotTx{conn: c, id: c.state.transactions, opts: opts}
	c.state.events = append(c.state.events, datasetSnapshotEvent{kind: "begin", conn: c.id, tx: c.tx.id, opts: opts})
	return c.tx, nil
}

func (c *datasetSnapshotConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	query = strings.Join(strings.Fields(query), " ")
	var kind string
	switch {
	case strings.HasPrefix(query, "SELECT id FROM datasets WHERE lower(slug) = lower($1)"):
		kind = "slug"
	case strings.Contains(query, "LEFT JOIN dataset_domains dd ON dd.id = d.domain_id WHERE d.id = $1"):
		kind = "record"
	case strings.Contains(query, "FROM dataset_columns WHERE dataset_id = $1"):
		kind = "columns"
	case strings.Contains(query, "FROM dataset_measures WHERE dataset_id = $1"):
		kind = "measures"
	default:
		return nil, fmt.Errorf("unexpected SQL in snapshot test: %s", query)
	}
	if len(args) != 1 || args[0].Ordinal != 1 {
		return nil, fmt.Errorf("snapshot query argument mismatch: %v", args)
	}
	id, ok := args[0].Value.(string)
	if !ok || (kind == "slug" && id != "orders") || (kind != "slug" && id != "dataset-1" && id != "dataset-2") {
		return nil, fmt.Errorf("snapshot query ID/slug mismatch: %v", args)
	}

	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	version, txID := c.state.version, 0
	if c.tx != nil {
		txID = c.tx.id
		if c.tx.opts.Isolation == driver.IsolationLevel(sql.LevelRepeatableRead) {
			if c.tx.version == 0 {
				c.tx.version = version
			}
			version = c.tx.version
		}
	}
	if kind == "slug" {
		id = c.state.slugID
	}
	c.state.events = append(c.state.events, datasetSnapshotEvent{kind: kind, conn: c.id, tx: txID, id: id, version: version})
	fixture := datasetSnapshotFixture(id, version)
	if c.state.rebindSlug && id == "dataset-1" && version == 2 {
		fixture.Slug = "orders-previous"
	}
	if kind == "columns" && c.state.columnOverride != nil {
		fixture.Columns = []domain.DatasetColumn{*c.state.columnOverride}
	}
	rows := datasetSnapshotRowsFor(kind, fixture)
	if kind == "columns" {
		if !strings.Contains(query, "column_schema") {
			return nil, errors.New("column query did not read column_schema")
		}
		if c.state.schemaOverride != nil {
			rows.values[len(rows.values)-1] = c.state.schemaOverride
		}
	}
	if c.state.switchAfter == kind {
		c.state.switchAfter = ""
		// Rows.Close is the read barrier; the next SQL waits for publication to commit.
		rows.onClose = func() { close(c.state.publish); <-c.state.committed }
	}
	return rows, nil
}

type datasetSnapshotTx struct {
	conn    *datasetSnapshotConn
	id      int
	opts    driver.TxOptions
	version int64
}

func (tx *datasetSnapshotTx) Commit() error   { return tx.finish("commit") }
func (tx *datasetSnapshotTx) Rollback() error { return tx.finish("rollback") }
func (tx *datasetSnapshotTx) finish(kind string) error {
	tx.conn.state.mu.Lock()
	defer tx.conn.state.mu.Unlock()
	if tx.conn.tx != tx {
		return errors.New("finishing transaction is not the connection's current transaction")
	}
	tx.conn.state.events = append(tx.conn.state.events, datasetSnapshotEvent{kind: kind, conn: tx.conn.id, tx: tx.id})
	tx.conn.tx = nil
	return nil
}

func datasetSnapshotRowsFor(kind string, d *domain.Dataset) *datasetSnapshotRows {
	var values []driver.Value
	switch kind {
	case "slug":
		values = []driver.Value{d.ID}
	case "record":
		values = []driver.Value{
			d.ID, d.Slug, d.Name, d.DataSourceID, string(d.Kind), d.Schema, d.Table,
			d.CreatedBy, d.Statement, d.Description, d.DefaultLocale,
			d.Enabled, d.Restricted, d.Version, int64(*d.QueryTimeoutSeconds), int64(*d.AnswerTTLSeconds), int64(*d.RefreshSeconds),
			d.CreatedAt, d.UpdatedAt, d.DataSourceSlug, d.DataSourceName, d.SourceEngine, d.SourceCatalog,
			int64(d.ColumnCount), int64(d.MeasureCount), []byte("[]"), d.DomainID, d.DomainName, d.Catalog,
			string(d.ResultMode), shardKeysJSON(d.ShardKeys), shardRouteJSON(d.ShardRoute), string(d.DomainKind),
		}
	case "columns":
		column := d.Columns[0]
		schema, err := columnSchemaOf(column)
		if err != nil {
			panic(err)
		}
		values = []driver.Value{
			column.Name, column.NativeType, column.DataType, column.Expression, column.Temporal,
			column.Filterable, column.Dimension, column.Aggregatable, column.AllowMapKeys,
			[]byte(column.Format), contentOf(column.Description), contentOf(column.Labels),
			tagsOf(column.Tags), int64(column.Position), schema,
		}
	case "measures":
		measure := d.Measures[0]
		values = []driver.Value{
			measure.Name, measure.Expression, contentOf(measure.Description), contentOf(measure.Labels),
			tagsOf(measure.Tags), int64(measure.Position), nil,
		}
	}
	columns := make([]string, len(values))
	for i := range columns {
		columns[i] = fmt.Sprintf("field_%d", i)
	}
	return &datasetSnapshotRows{columns: columns, values: values}
}

type datasetSnapshotRows struct {
	columns []string
	values  []driver.Value
	onClose func()
}

func (r *datasetSnapshotRows) Columns() []string { return r.columns }
func (r *datasetSnapshotRows) Close() error {
	if r.onClose != nil {
		afterRead := r.onClose
		r.onClose = nil
		afterRead()
	}
	return nil
}
func (r *datasetSnapshotRows) Next(dest []driver.Value) error {
	if r.values == nil {
		return io.EOF
	}
	copy(dest, r.values)
	r.values = nil
	return nil
}
