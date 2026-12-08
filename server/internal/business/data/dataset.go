package data

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/contentlanguage"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var ErrDatasetSlugTaken = errors.New("dataset slug already in use")

const datasetColumns = `d.id, d.slug, d.name, d.datasource_id, d.kind, d.schema_name, d.table_name,
	COALESCE(d.created_by::text, ''),
	d.statement, d.description, d.default_locale, d.enabled, d.restricted, d.version,
	d.query_timeout_seconds, d.answer_ttl_s, d.refresh_seconds,
	d.created_at, d.updated_at,
	COALESCE(s.slug, ''), COALESCE(s.name, ''), COALESCE(s.engine, ''), COALESCE(NULLIF(d.catalog_name, ''), s.catalog, ''),
	(SELECT COUNT(1) FROM dataset_columns c WHERE c.dataset_id = d.id),
	(SELECT COUNT(1) FROM dataset_measures m WHERE m.dataset_id = d.id)`

const datasetDomainColumns = `, COALESCE(d.domain_id::text, ''), COALESCE(dd.name, ''), d.catalog_name, d.result_mode,
	CASE WHEN d.kind = 'physical' THEN COALESCE(dd.sharding->'keys', '[]'::jsonb) ELSE '[]'::jsonb END,
	CASE WHEN d.kind = 'physical' AND dd.sharding IS NOT NULL THEN
		jsonb_build_object('script', dd.sharding->'script', 'engine', dd.sharding->'engine',
			'allowFanout', dd.sharding->'allowFanout', 'tables', dd.sharding->'tables'->d.table_name) END,
	CASE WHEN dd.sharding IS NOT NULL THEN 'sharded' WHEN dd.id IS NOT NULL THEN 'single' ELSE '' END`
const datasetFrom = ` FROM datasets d LEFT JOIN datasources s ON s.id = d.datasource_id
	LEFT JOIN dataset_domains dd ON dd.id = d.domain_id `
const datasetMetadataColumns = datasetColumns + `, '[]'::jsonb AS content` + datasetDomainColumns
const datasetContentColumns = datasetColumns + `, d.content` + datasetDomainColumns

// DatasetWrite is the whole desired state of one dataset, children included. The service resolves
// every optional field first, so the store never has to guess what "absent" meant.
type DatasetWrite struct {
	ResultMode    domain.DatasetResultMode
	DomainID      string
	Slug          string
	Name          string
	DataSourceID  string
	Catalog       string
	Kind          domain.DatasetKind
	Schema        string
	Table         string
	Statement     string
	ShardKeys     []string
	ShardRoute    *domain.DatasetShardRoute
	DomainVersion int64
	Description   string
	// DefaultLocale is the language the columns' labels are written in. The service settles it, so
	// the store only writes what it is given.
	DefaultLocale string
	Enabled       bool
	Restricted    bool
	// Rows is the content of a table dataset: what a form edits and a question inlines. Ignored for
	// the other kinds, whose rows live in the engine.
	Rows [][]any
	// CreatedBy is who made it.
	CreatedBy string

	// QueryTimeoutSeconds, AnswerTTLSeconds and RefreshSeconds are the dataset's own bounds. Nil writes no
	// override — which is also what clears one: this is a whole-state write, and a field left out is
	// a field this dataset no longer sets.
	QueryTimeoutSeconds *int
	AnswerTTLSeconds    *int
	RefreshSeconds      *int

	// Columns and Measures are written only when the request named them: nil is "leave what is
	// there", not "there are none".
	Columns  *[]domain.DatasetColumn
	Measures *[]domain.DatasetMeasure
}

func (r *Repo) GetDataset(ctx context.Context, id string) (*domain.Dataset, error) {
	return r.getDataset(ctx, id, datasetContentColumns)
}

func (r *Repo) GetDatasetMetadata(ctx context.Context, id string) (*domain.Dataset, error) {
	return r.getDataset(ctx, id, datasetMetadataColumns)
}

func (r *Repo) getDataset(ctx context.Context, id, projection string) (*domain.Dataset, error) {
	// Storage location and field permissions must come from the same committed definition.
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin dataset snapshot: %w", err)
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT `+projection+datasetFrom+`WHERE d.id = $1`, id)
	item, err := scanDataset(row)
	if err != nil {
		return nil, err
	}
	if item.Columns, err = datasetColumnsIn(ctx, tx, id); err != nil {
		return nil, err
	}
	if item.Measures, err = datasetMeasuresIn(ctx, tx, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit dataset snapshot: %w", err)
	}
	return item, nil
}

func (r *Repo) CreateDataset(ctx context.Context, in DatasetWrite) (*domain.Dataset, error) {
	mode := effectiveResultMode(in.ResultMode)
	now := time.Now().UTC().Truncate(time.Second)
	id := platformdb.NewID()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin dataset create: %w", err)
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if platformLocale != "" {
		in.DefaultLocale = platformLocale
	}
	if err := lockDatasetDomain(ctx, tx, in); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO datasets (id, slug, name, datasource_id, kind, schema_name, table_name,
			statement, description, default_locale, enabled, restricted, created_by,
			query_timeout_seconds, answer_ttl_s, refresh_seconds, content,
			version, created_at, updated_at, domain_id, catalog_name, result_mode)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13, '')::uuid,
			$14, $15, $16, $17, 1, $18, $18, NULLIF($19, '')::uuid, $20, $21)`,
		id, strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), in.DataSourceID, string(in.Kind),
		strings.TrimSpace(in.Schema), strings.TrimSpace(in.Table), strings.TrimSpace(in.Statement),
		strings.TrimSpace(in.Description), in.DefaultLocale, in.Enabled, in.Restricted,
		in.CreatedBy, in.QueryTimeoutSeconds, in.AnswerTTLSeconds, in.RefreshSeconds,
		rowsOf(in.Rows), now, in.DomainID, in.Catalog, mode); err != nil {
		if platformdb.IsForeignKeyViolation(err) && in.DomainID != "" {
			return nil, httpx.ValidationError(map[string]string{"domainId": "The dataset domain or its connection changed. Reload and select it again."})
		}
		if platformdb.UniqueConstraint(err) == "datasets_slug_uniq" {
			return nil, ErrDatasetSlugTaken
		}
		return nil, fmt.Errorf("create dataset: %w", err)
	}
	if err := writeDatasetChildren(ctx, tx, id, in); err != nil {
		return nil, err
	}
	if err := contentlanguage.Validate(ctx, tx, platformLocale, "dataset", id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit dataset create: %w", err)
	}
	return r.GetDataset(ctx, id)
}

func (r *Repo) UpdateDataset(ctx context.Context, id string, in DatasetWrite,
	expectedVersion int64) (*domain.Dataset, error) {
	mode := effectiveResultMode(in.ResultMode)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin dataset update: %w", err)
	}
	defer tx.Rollback()
	platformLocale, err := contentlanguage.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if platformLocale != "" {
		in.DefaultLocale = platformLocale
	}
	if err := lockDatasetDomain(ctx, tx, in); err != nil {
		return nil, err
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE datasets SET
			slug         = $1,
			name         = $2,
			datasource_id = NULLIF($3, '')::uuid,
			kind         = $4,
			schema_name  = $5,
			table_name   = $6,
			statement    = $7,
			description  = $8,
			default_locale = $9,
			enabled      = $10,
			restricted   = $11,
			query_timeout_seconds = $12,
			answer_ttl_s     = $13,
			refresh_seconds     = $14,
			content      = $15,
			version      = version + 1,
			updated_at   = $16,
			domain_id = NULLIF($17, '')::uuid,
			catalog_name = $20,
			result_mode = $21
		WHERE id = $18 AND version = $19`,
		strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), in.DataSourceID, string(in.Kind),
		strings.TrimSpace(in.Schema), strings.TrimSpace(in.Table), strings.TrimSpace(in.Statement),
		strings.TrimSpace(in.Description), in.DefaultLocale, in.Enabled, in.Restricted,
		in.QueryTimeoutSeconds, in.AnswerTTLSeconds, in.RefreshSeconds,
		rowsOf(in.Rows), time.Now().UTC(), in.DomainID, id, expectedVersion, in.Catalog, mode)
	if err != nil {
		if platformdb.IsForeignKeyViolation(err) && in.DomainID != "" {
			return nil, httpx.ValidationError(map[string]string{"domainId": "The dataset domain or its connection changed. Reload and select it again."})
		}
		if platformdb.UniqueConstraint(err) == "datasets_slug_uniq" {
			return nil, ErrDatasetSlugTaken
		}
		return nil, fmt.Errorf("update dataset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		current, err := r.GetDataset(ctx, id)
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: current version is %d", platformdb.ErrConflict, current.Version)
	}

	// The children are replaced rather than diffed: a column is identified by its name, and a name
	// that changed is a different column — diffing would quietly carry the old meaning across.
	// Only the list the write named is cleared; a body that says nothing about measures leaves them
	// alone, which is what makes an update of one field safe.
	if in.Columns != nil {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM dataset_columns WHERE dataset_id = $1`, id); err != nil {
			return nil, fmt.Errorf("clear dataset columns: %w", err)
		}
	}
	if in.Measures != nil {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM dataset_measures WHERE dataset_id = $1`, id); err != nil {
			return nil, fmt.Errorf("clear dataset measures: %w", err)
		}
	}
	if err := writeDatasetChildren(ctx, tx, id, in); err != nil {
		return nil, err
	}
	if err := contentlanguage.Validate(ctx, tx, platformLocale, "dataset", id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit dataset update: %w", err)
	}
	return r.GetDataset(ctx, id)
}

func (r *Repo) DeleteDataset(ctx context.Context, id string, expectedVersion int64) error {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM datasets WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete dataset: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := r.GetDataset(ctx, id); err != nil {
			return err
		}
		return platformdb.ErrConflict
	}
	return nil
}

// rowsOf is the content column of a write. A dataset that keeps no rows of its own writes an empty
// array rather than NULL, so a reader never has to tell the two apart.
func rowsOf(rows [][]any) []byte {
	if rows == nil {
		rows = [][]any{}
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}

// DatasetsBySlug is how a run finds a dataset by the name it was told about.
func (r *Repo) DatasetBySlug(ctx context.Context, slug string) (*domain.Dataset, error) {
	return r.datasetBySlug(ctx, slug, true)
}

func (r *Repo) DatasetMetadataBySlug(ctx context.Context, slug string) (*domain.Dataset, error) {
	return r.datasetBySlug(ctx, slug, false)
}

func (r *Repo) datasetBySlug(ctx context.Context, slug string, content bool) (*domain.Dataset, error) {
	var id string
	err := r.db.QueryRowContext(ctx,
		`SELECT id FROM datasets WHERE lower(slug) = lower($1)`, strings.TrimSpace(slug)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find dataset: %w", err)
	}
	if content {
		return r.GetDataset(ctx, id)
	}
	return r.GetDatasetMetadata(ctx, id)
}

func scanDataset(row interface{ Scan(...any) error }) (*domain.Dataset, error) {
	var item domain.Dataset
	var timeout, ttl, refresh sql.NullInt64
	var content, shardKeys, shardRoute []byte
	// A table dataset keeps its own rows, so there is no connection: the column is NULL rather than
	// an empty id, and reading it into a string would fail on the one kind that has none.
	var datasource sql.NullString
	err := row.Scan(&item.ID, &item.Slug, &item.Name, &datasource, &item.Kind,
		&item.Schema, &item.Table, &item.CreatedBy,
		&item.Statement, &item.Description, &item.DefaultLocale,
		&item.Enabled, &item.Restricted, &item.Version, &timeout, &ttl, &refresh,
		&item.CreatedAt, &item.UpdatedAt,
		&item.DataSourceSlug, &item.DataSourceName, &item.SourceEngine, &item.SourceCatalog,
		&item.ColumnCount, &item.MeasureCount, &content, &item.DomainID, &item.DomainName, &item.Catalog,
		&item.ResultMode, &shardKeys, &shardRoute, &item.DomainKind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan dataset: %w", err)
	}
	item.DataSourceID = datasource.String
	var keys []string
	if err := json.Unmarshal(shardKeys, &keys); err != nil {
		return nil, fmt.Errorf("decode dataset shard keys: %w", err)
	}
	if len(keys) > 0 {
		item.ShardKeys = keys
	}
	if len(shardRoute) > 0 {
		if err := json.Unmarshal(shardRoute, &item.ShardRoute); err != nil {
			return nil, fmt.Errorf("decode dataset shard route: %w", err)
		}
		if item.ShardRoute != nil {
			item.SourceEngine = item.ShardRoute.Engine
			item.Routed = true
		}
	}
	if len(content) > 0 {
		var rows [][]any
		if err := json.Unmarshal(content, &rows); err != nil {
			return nil, fmt.Errorf("decode dataset rows: %w", err)
		}
		// An empty array is "this dataset keeps no rows", which is what every kind but a table says:
		// leaving the field nil avoids telling a caller the table is empty when it has none at all.
		if len(rows) > 0 {
			item.Rows = rows
		}
	}
	if timeout.Valid {
		ms := int(timeout.Int64)
		item.QueryTimeoutSeconds = &ms
	}
	if ttl.Valid {
		seconds := int(ttl.Int64)
		item.AnswerTTLSeconds = &seconds
	}
	if refresh.Valid {
		seconds := int(refresh.Int64)
		item.RefreshSeconds = &seconds
	}
	item.CreatedAt = item.CreatedAt.UTC()
	item.UpdatedAt = item.UpdatedAt.UTC()
	item.Columns = []domain.DatasetColumn{}
	item.Measures = []domain.DatasetMeasure{}
	return &item, nil
}
