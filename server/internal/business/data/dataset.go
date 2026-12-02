package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"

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

const datasetDomainColumns = `, COALESCE(d.domain_id::text, ''), COALESCE(dd.name, ''), d.catalog_name, d.result_mode`
const datasetFrom = ` FROM datasets d LEFT JOIN datasources s ON s.id = d.datasource_id
	LEFT JOIN dataset_domains dd ON dd.id = d.domain_id `
const datasetMetadataColumns = datasetColumns + `, '[]'::jsonb AS content` + datasetDomainColumns
const datasetContentColumns = datasetColumns + `, d.content` + datasetDomainColumns

// ReachableDatasets is what this workspace may ask, which is what `dataset_list` hands a run. A
// personal workspace uses the person's own grants; a group workspace uses that group's, and never the
// person's — a permission somebody holds as themselves is not a permission of the group they happen
// to be working in.
//
// Filtered by the rule a question is checked against — enabled, and either unrestricted or granted —
// so the list cannot name a dataset the call it invites would then refuse. Projected rather than
// loaded: a listing is a short answer, and one dataset's columns are `dataset_describe`'s business.
//
// The connection's slug is coalesced for the same reason `datasetColumns` coalesces it: a table
// dataset has no connection, and the column is NULL rather than empty.
func (r *Repo) ReachableDatasets(ctx context.Context, actorID, groupID string) ([]domain.DatasetSummary, error) {
	clause, args := datasetListWhere(datasetExecutionScope(ctx, actorID, groupID))
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(`
		SELECT d.slug, d.name, d.description, d.kind, COALESCE(s.slug, ''),
			(SELECT COUNT(1) FROM dataset_columns c WHERE c.dataset_id = d.id),
			(SELECT COUNT(1) FROM dataset_measures m WHERE m.dataset_id = d.id),
			COALESCE(d.domain_id::text, ''), COALESCE(dd.name, '')
		FROM datasets d
		LEFT JOIN datasources s ON s.id = d.datasource_id
		LEFT JOIN dataset_domains dd ON dd.id = d.domain_id `+clause+`
		ORDER BY lower(d.name), d.slug`), args...)
	if err != nil {
		return nil, fmt.Errorf("list reachable datasets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.DatasetSummary, 0, 8)
	for rows.Next() {
		var item domain.DatasetSummary
		if err := rows.Scan(&item.Slug, &item.Name, &item.Description, &item.Kind,
			&item.DataSource, &item.ColumnCount, &item.MeasureCount, &item.DomainID, &item.DomainName); err != nil {
			return nil, fmt.Errorf("scan reachable dataset: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type DatasetListParams struct {
	DomainID     *string
	Query        string
	DataSourceID string
	Home         *string
	// VisibleTo is who is looking. When it is set, the list holds only what that person may ask —
	// switched on, and either open to everybody or granted to them — because what a reader may see
	// and what a reader may ask should be the same list. Empty lists everything, which is what a page
	// that manages datasets needs: it cannot hide the switched off or the restricted.
	VisibleTo string
	// VisibleGroups is the groups that reader may see, which is what makes a shared dataset visible
	// to somebody who is not in its home. Filled when VisibleTo is.
	VisibleGroups []string
	// IgnoreAdmission is used only to let group editors choose among datasets the group can access.
	IgnoreAdmission bool
	// DataScopeAgentID is resolved from the server's conversation record.
	DataScopeAgentID string
	Page             int
	PageSize         int
}

func datasetExecutionScope(ctx context.Context, actorID, groupID string) DatasetListParams {
	p := DatasetListParams{Home: &groupID, VisibleTo: actorID}
	if run, ok := tooling.RuntimeFrom(ctx); ok && run.Actor != nil && run.Actor.ID == actorID && run.GroupID == groupID {
		p.DataScopeAgentID = run.DataScopeAgentID
	}
	return p
}

type DatasetListResult struct {
	Items    []domain.Dataset
	Total    int
	Page     int
	PageSize int
}

// DatasetWrite is the whole desired state of one dataset, children included. The service resolves
// every optional field first, so the store never has to guess what "absent" meant.
type DatasetWrite struct {
	ResultMode   domain.DatasetResultMode
	DomainID     string
	Slug         string
	Name         string
	DataSourceID string
	Catalog      string
	Kind         domain.DatasetKind
	Schema       string
	Table        string
	Statement    string
	Description  string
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

// DatasetReach reports the user and group grants, including those inherited from the domain.
func (r *Repo) DatasetReach(ctx context.Context, ids []string, actorID string,
	groups []string) (direct, viaGroup map[string]bool, err error) {
	direct, viaGroup = map[string]bool{}, map[string]bool{}
	if len(ids) == 0 {
		return direct, viaGroup, nil
	}
	// The groups arrive resolved: this reads grants, it does not decide who somebody is.
	rows, err := r.db.QueryContext(ctx, `
		SELECT g.dataset_id::text,
		       bool_or(g.principal_type = 'user' AND g.principal_id = $2),
		       bool_or(g.principal_type = 'group' AND g.principal_id = ANY($3::uuid[]))
		FROM dataset_effective_grants g
		WHERE g.dataset_id = ANY($1::uuid[])
		GROUP BY g.dataset_id`, platformdb.UUIDArray(ids), actorID, platformdb.UUIDArray(groups))
	if err != nil {
		return nil, nil, fmt.Errorf("dataset reach: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var asSelf, asGroup bool
		if err := rows.Scan(&id, &asSelf, &asGroup); err != nil {
			return nil, nil, fmt.Errorf("scan dataset reach: %w", err)
		}
		if asSelf {
			direct[id] = true
		}
		if asGroup {
			viaGroup[id] = true
		}
	}
	return direct, viaGroup, rows.Err()
}

func (r *Repo) ListDatasets(ctx context.Context, p DatasetListParams) (DatasetListResult, error) {
	clause, args := datasetListWhere(p)

	var total int
	if err := r.db.QueryRowContext(ctx, platformdb.Parametrize(
		`SELECT COUNT(1) FROM datasets d `+clause), args...).Scan(&total); err != nil {
		return DatasetListResult{}, fmt.Errorf("count datasets: %w", err)
	}

	page, pageSize := platformdb.ClampPage(p.Page, p.PageSize)
	rows, err := r.db.QueryContext(ctx, platformdb.Parametrize(
		`SELECT `+datasetMetadataColumns+` `+datasetFrom+
			clause+` ORDER BY d.domain_id IS NULL, lower(COALESCE(dd.name, '')), d.domain_id, lower(d.name), d.id LIMIT ? OFFSET ?`),
		append(args, pageSize, (page-1)*pageSize)...)
	if err != nil {
		return DatasetListResult{}, fmt.Errorf("list datasets: %w", err)
	}
	defer rows.Close()

	items := make([]domain.Dataset, 0, pageSize)
	for rows.Next() {
		item, err := scanDataset(rows)
		if err != nil {
			return DatasetListResult{}, err
		}
		items = append(items, *item)
	}
	if err := rows.Err(); err != nil {
		return DatasetListResult{}, err
	}
	return DatasetListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

// datasetListWhere is the narrowing a listing searches with, and what it binds in order.
//
// Split out because it is the part that is easy to lose: a list that quietly stopped narrowing to one
// person's grants returns rows that look exactly like rows somebody may ask about, and nothing about
// the answer says which happened. The placeholders are `?` and are numbered by `parametrize`, so the
// order of the arguments here is the order the clauses are written in.
func datasetListWhere(p DatasetListParams) (string, []any) {
	var (
		where []string
		args  []any
	)
	if q := strings.TrimSpace(p.Query); q != "" {
		// The wildcards in what somebody typed are escaped, so a search for "50%" looks for the
		// characters rather than for everything after a 50.
		escaped := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(q)
		like := "%" + strings.ToLower(escaped) + "%"
		where = append(where, `(lower(d.name) LIKE ? ESCAPE '\' OR lower(d.slug) LIKE ? ESCAPE '\'
			OR lower(d.table_name) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	if id := strings.TrimSpace(p.DataSourceID); id != "" {
		where = append(where, `d.datasource_id = ?`)
		args = append(args, id)
	}
	if p.DomainID != nil {
		if *p.DomainID == "" {
			where = append(where, "d.domain_id IS NULL")
		} else {
			where = append(where, "d.domain_id = ?::uuid")
			args = append(args, *p.DomainID)
		}
	}
	if visible := strings.TrimSpace(p.VisibleTo); visible != "" {
		grant := `((g.principal_type = 'user' AND g.principal_id = ?)
			OR (g.principal_type = 'group' AND g.principal_id = ANY(?::uuid[])))`
		grantArgs := []any{visible, platformdb.UUIDArray(p.VisibleGroups)}
		if p.Home != nil {
			if *p.Home == "" {
				grant = `(g.principal_type = 'user' AND g.principal_id = ?)`
				grantArgs = []any{visible}
			} else {
				grant = `(g.principal_type = 'group' AND g.principal_id = ?::uuid)`
				grantArgs = []any{*p.Home}
			}
		}
		where = append(where, `d.enabled AND (NOT d.restricted
			OR EXISTS (SELECT 1 FROM dataset_effective_grants g WHERE g.dataset_id = d.id AND `+grant+`))`)
		args = append(args, grantArgs...)
		if p.Home != nil && !p.IgnoreAdmission {
			groupAdmits := func(group string) string {
				return `NOT EXISTS (
				SELECT 1 FROM group_data_admission ga WHERE ga.group_id = ` + group + ` AND ga.mode = 'selected'
				AND NOT EXISTS (SELECT 1 FROM group_admitted_datasets ad WHERE ad.group_id = ga.group_id AND ad.dataset_id = d.id)
				AND NOT EXISTS (SELECT 1 FROM group_admitted_domains ad WHERE ad.group_id = ga.group_id AND ad.domain_id = d.domain_id)
			)`
			}
			if p.DataScopeAgentID != "" {
				where = append(where, `EXISTS (SELECT 1 FROM agents scope_agent
					WHERE scope_agent.id = ?::uuid AND scope_agent.group_id = NULLIF(?, '')::uuid
					AND CASE WHEN scope_agent.data_scope IS NULL THEN `+groupAdmits("scope_agent.group_id")+`
					ELSE jsonb_exists(scope_agent.data_scope->'datasetIds', d.id::text)
					OR jsonb_exists(scope_agent.data_scope->'domainIds', d.domain_id::text) END)`)
				args = append(args, p.DataScopeAgentID, *p.Home)
			} else if *p.Home != "" {
				where = append(where, groupAdmits("?::uuid"))
				args = append(args, *p.Home)
			}
		}
	}
	if len(where) == 0 {
		return "", args
	}
	return "WHERE " + strings.Join(where, " AND "), args
}

// GetDataset reads one dataset with its columns and measures. The children come from two more
// queries rather than a join because they are two shapes, and a joined cross product would need
// de-duplicating by hand.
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

func datasetColumnsIn(ctx context.Context, tx *sql.Tx, id string) ([]domain.DatasetColumn, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT name, native_type, data_type, expression, is_temporal, is_filterable, is_dimension,
			is_aggregatable, allow_map_keys, format, description, labels, tags, position, column_schema
		FROM dataset_columns WHERE dataset_id = $1 ORDER BY position, name`, id)
	if err != nil {
		return nil, fmt.Errorf("list dataset columns: %w", err)
	}
	defer rows.Close()

	columns := make([]domain.DatasetColumn, 0, 16)
	nodes := 0
	for rows.Next() {
		var (
			column      domain.DatasetColumn
			format      []byte
			description []byte
			labels      []byte
			tags        []byte
			schema      []byte
		)
		if err := rows.Scan(&column.Name, &column.NativeType, &column.DataType,
			&column.Expression, &column.Temporal, &column.Filterable, &column.Dimension,
			&column.Aggregatable, &column.AllowMapKeys, &format, &description,
			&labels, &tags, &column.Position, &schema); err != nil {
			return nil, fmt.Errorf("scan dataset column: %w", err)
		}
		column.Format = format
		if noFormat(column.Format) {
			column.Format = []byte("{}")
		}
		if _, err := readFormat(column.Format); err != nil {
			return nil, fmt.Errorf("decode dataset column %s format: %w", column.Name, err)
		}
		for _, text := range []struct {
			name string
			raw  []byte
			dest any
		}{
			{"description", description, &column.Description},
			{"labels", labels, &column.Labels},
			{"tags", tags, &column.Tags},
		} {
			if err := json.Unmarshal(text.raw, text.dest); err != nil {
				return nil, fmt.Errorf("decode dataset column %s %s: %w", column.Name, text.name, err)
			}
		}
		if len(column.Description) == 0 {
			column.Description = nil
		}
		if len(column.Labels) == 0 {
			column.Labels = nil
		}
		var children datasetColumnSchema
		if trimmed := bytes.TrimSpace(schema); len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, fmt.Errorf("decode dataset column %s schema: must be a JSON object", column.Name)
		}
		schemaFields, err := readFormat(schema)
		if err != nil {
			return nil, fmt.Errorf("decode dataset column %s schema: %w", column.Name, err)
		}
		decoder := json.NewDecoder(bytes.NewReader(schema))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&children); err != nil {
			return nil, fmt.Errorf("decode dataset column %s schema: %w", column.Name, err)
		}
		column.Fields, column.Element, column.Key, column.Value = children.Fields, children.Element, children.Key, children.Value
		// Empty legacy schemas keep their old flags; declared schemas must not acquire inferred permissions on read.
		if len(schemaFields) > 0 || column.DataType == "struct" || column.DataType == "map" {
			if _, err := normalizeDatasetColumn(column, "column", column.Name, true, 1, &nodes); err != nil {
				return nil, fmt.Errorf("decode dataset column %s schema: %w", column.Name, err)
			}
		}
		columns = append(columns, column)
	}
	return columns, rows.Err()
}

func datasetMeasuresIn(ctx context.Context, tx *sql.Tx, id string) ([]domain.DatasetMeasure, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT name, expression, description, labels, tags, position, bound_expression
		FROM dataset_measures WHERE dataset_id = $1 ORDER BY position, name`, id)
	if err != nil {
		return nil, fmt.Errorf("list dataset measures: %w", err)
	}
	defer rows.Close()

	measures := make([]domain.DatasetMeasure, 0, 8)
	for rows.Next() {
		var measure domain.DatasetMeasure
		var description []byte
		var labels []byte
		var tags, bound []byte
		if err := rows.Scan(&measure.Name, &measure.Expression, &description,
			&labels, &tags, &measure.Position, &bound); err != nil {
			return nil, fmt.Errorf("scan dataset measure: %w", err)
		}
		if len(bound) != 0 {
			if err := json.Unmarshal(bound, &measure.Bound); err != nil {
				return nil, fmt.Errorf("read bound dataset measure: %w", err)
			}
		}
		measure.BindExpression = measure.Bound != nil
		measure.Description = decodeContent(description)
		measure.Labels = decodeContent(labels)
		measure.Tags = decodeTags(tags)
		measures = append(measures, measure)
	}
	return measures, rows.Err()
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
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit dataset update: %w", err)
	}
	return r.GetDataset(ctx, id)
}

// formatOf is the bag as jsonb, and an empty bag when a column has none — the column is NOT NULL,
// so "no format" is an empty object rather than a null.
func formatOf(column domain.DatasetColumn) []byte {
	if noFormat(column.Format) {
		return []byte("{}")
	}
	return column.Format
}

// noFormat reads absent and the literal null the same way. A value that said nothing about its
// format comes back from JSON as `null`, and a schema that refuses that would refuse its own output.
func noFormat(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// tagsOf is the list as jsonb, and an empty list when a column carries none.
func tagsOf(tags []string) []byte {
	if len(tags) == 0 {
		return []byte("[]")
	}
	encoded, err := json.Marshal(tags)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}

func decodeTags(raw []byte) []string {
	tags := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &tags)
	}
	return tags
}

// contentOf is an authored text — a display name, a description — as jsonb, and an empty map when
// there is none: the columns are NOT NULL, so "nothing written" is no entries rather than a null.
func contentOf(text map[string]string) []byte {
	if len(text) == 0 {
		return []byte("{}")
	}
	encoded, err := json.Marshal(text)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// decodeContent is nil rather than an empty map when a row carries none, so the JSON stays short:
// a dataset of forty columns would otherwise carry forty `{}`s through every read.
func decodeContent(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	text := map[string]string{}
	if err := json.Unmarshal(raw, &text); err != nil {
		return nil
	}
	if len(text) == 0 {
		return nil
	}
	return text
}

// Keep root properties in SQL only to avoid competing sources of truth within a version.
type datasetColumnSchema struct {
	Fields  []domain.DatasetColumn `json:"fields,omitempty"`
	Element *domain.DatasetColumn  `json:"element,omitempty"`
	Key     *domain.DatasetColumn  `json:"key,omitempty"`
	Value   *domain.DatasetColumn  `json:"value,omitempty"`
}

func columnSchemaOf(column domain.DatasetColumn) ([]byte, error) {
	return json.Marshal(datasetColumnSchema{
		Fields: column.Fields, Element: column.Element, Key: column.Key, Value: column.Value,
	})
}

func writeDatasetChildren(ctx context.Context, tx *sql.Tx, id string, in DatasetWrite) error {
	columns := []domain.DatasetColumn{}
	if in.Columns != nil {
		columns = *in.Columns
	}
	measures := []domain.DatasetMeasure{}
	if in.Measures != nil {
		measures = *in.Measures
	}
	for position, column := range columns {
		schema, err := columnSchemaOf(column)
		if err != nil {
			return fmt.Errorf("encode dataset column %s schema: %w", column.Name, err)
		}
		if _, err := readFormat(column.Format); err != nil {
			return fmt.Errorf("encode dataset column %s format: %w", column.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO dataset_columns (dataset_id, name, native_type, data_type, expression,
				is_temporal, is_filterable, is_dimension, is_aggregatable, allow_map_keys,
				format, description, labels, tags, position, column_schema)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)`,
			id, column.Name, column.NativeType, column.DataType, column.Expression, column.Temporal,
			column.Filterable, column.Dimension, column.Aggregatable,
			column.AllowMapKeys, formatOf(column), contentOf(column.Description),
			contentOf(column.Labels), tagsOf(column.Tags), position, schema); err != nil {
			return fmt.Errorf("write dataset column %s: %w", column.Name, err)
		}
	}
	for position, measure := range measures {
		var bound []byte
		if measure.Bound != nil {
			var err error
			bound, err = json.Marshal(measure.Bound)
			if err != nil {
				return fmt.Errorf("encode bound dataset measure %s: %w", measure.Name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO dataset_measures (dataset_id, name, expression, description, labels, tags,
				position, bound_expression)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			id, measure.Name, measure.Expression, contentOf(measure.Description),
			contentOf(measure.Labels), tagsOf(measure.Tags), position, bound); err != nil {
			return fmt.Errorf("write dataset measure %s: %w", measure.Name, err)
		}
	}
	return nil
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

func scanDataset(row scanner) (*domain.Dataset, error) {
	var item domain.Dataset
	var timeout, ttl, refresh sql.NullInt64
	var content []byte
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
		&item.ResultMode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, platformdb.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan dataset: %w", err)
	}
	item.DataSourceID = datasource.String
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
