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
		Kind: domain.DatasetPhysical, Schema: marker + "-schema", Table: marker + "-table",
		Description: marker, DefaultLocale: "zh", Enabled: true, Version: version,
		QueryTimeoutSeconds: &bound, AnswerTTLSeconds: &bound, RefreshSeconds: &bound,
		DataSourceSlug: marker + "-source", DataSourceName: marker + "-source", SourceEngine: "postgres",
		ColumnCount: 1, MeasureCount: 1,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, int(version), 0, 0, 0, 0, time.UTC),
		Columns: []domain.DatasetColumn{{
			Name: "D", NativeType: "text", DataType: "text", Expression: marker,
			Filterable: true, Dimension: version == 2, Joinable: version == 2,
			Format:      []byte(fmt.Sprintf(`{"version":%d}`, version)),
			Description: map[string]string{"zh": marker}, Labels: map[string]string{"zh": marker},
			Tags: []string{marker}, Position: int(version),
		}},
		Measures: []domain.DatasetMeasure{{
			Name: "measure-" + marker, Expression: "COUNT(" + marker + ")",
			Format:      []byte(fmt.Sprintf(`{"decimals":%d}`, version)),
			Description: map[string]string{"zh": marker}, Labels: map[string]string{"zh": marker},
			Tags: []string{marker}, Position: int(version),
		}},
	}
}

// Queries use database/sql; transactions pin a version on their first read.
// Only RepeatableRead preserves it; other reads see the current version.
type datasetSnapshotConnector struct {
	mu           sync.Mutex
	version      int64
	slugID       string
	rebindSlug   bool
	switchAfter  string
	connections  int
	transactions int
	events       []datasetSnapshotEvent
	publish      chan struct{}
	committed    chan struct{}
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
	return NewRepo(db), state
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
	case strings.Contains(query, "FROM datasets d JOIN datasources s ON s.id = d.datasource_id WHERE d.id = $1"):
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
	rows := datasetSnapshotRowsFor(kind, fixture)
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
			d.CreatedBy, "", d.Statement, d.Description, d.DefaultLocale,
			d.Enabled, d.Restricted, d.Version, int64(*d.QueryTimeoutSeconds), int64(*d.AnswerTTLSeconds), int64(*d.RefreshSeconds),
			d.CreatedAt, d.UpdatedAt, d.DataSourceSlug, d.DataSourceName, d.SourceEngine,
			int64(d.ColumnCount), int64(d.MeasureCount),
		}
	case "columns":
		column := d.Columns[0]
		values = []driver.Value{
			column.Name, column.NativeType, column.DataType, column.Expression, column.Temporal,
			column.Filterable, column.Dimension, column.Aggregatable, column.Joinable, column.AllowMapKeys,
			[]byte(column.Format), contentOf(column.Description), contentOf(column.Labels),
			tagsOf(column.Tags), int64(column.Position),
		}
	case "measures":
		measure := d.Measures[0]
		values = []driver.Value{
			measure.Name, measure.Expression, contentOf(measure.Description), contentOf(measure.Labels),
			tagsOf(measure.Tags), int64(measure.Position), []byte(measure.Format),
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
