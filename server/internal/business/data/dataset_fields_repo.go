package data

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"

	"github.com/facetivo/facetivo/server/internal/domain"
)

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
			schemaJSON  []byte
		)
		if err := rows.Scan(&column.Name, &column.NativeType, &column.DataType,
			&column.Expression, &column.Temporal, &column.Filterable, &column.Dimension,
			&column.Aggregatable, &column.AllowMapKeys, &format, &description,
			&labels, &tags, &column.Position, &schemaJSON); err != nil {
			return nil, fmt.Errorf("scan dataset column: %w", err)
		}
		column.Format = format
		if schema.MissingFormat(column.Format) {
			column.Format = []byte("{}")
		}
		if _, err := schema.ReadFormat(column.Format); err != nil {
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
		if trimmed := bytes.TrimSpace(schemaJSON); len(trimmed) == 0 || trimmed[0] != '{' {
			return nil, fmt.Errorf("decode dataset column %s schema: must be a JSON object", column.Name)
		}
		schemaFields, err := schema.ReadFormat(schemaJSON)
		if err != nil {
			return nil, fmt.Errorf("decode dataset column %s schema: %w", column.Name, err)
		}
		decoder := json.NewDecoder(bytes.NewReader(schemaJSON))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&children); err != nil {
			return nil, fmt.Errorf("decode dataset column %s schema: %w", column.Name, err)
		}
		column.Fields, column.Element, column.Key, column.Value = children.Fields, children.Element, children.Key, children.Value
		// Empty legacy schemas keep their old flags; declared schemas must not acquire inferred permissions on read.
		if len(schemaFields) > 0 || column.DataType == "struct" || column.DataType == "map" {
			if err := schema.ValidateStored(column, &nodes); err != nil {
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

// formatOf is the bag as jsonb, and an empty bag when a column has none — the column is NOT NULL,
// so "no format" is an empty object rather than a null.
func formatOf(column domain.DatasetColumn) []byte {
	if schema.MissingFormat(column.Format) {
		return []byte("{}")
	}
	return column.Format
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
		schemaJSON, err := columnSchemaOf(column)
		if err != nil {
			return fmt.Errorf("encode dataset column %s schema: %w", column.Name, err)
		}
		if _, err := schema.ReadFormat(column.Format); err != nil {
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
			contentOf(column.Labels), tagsOf(column.Tags), position, schemaJSON); err != nil {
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
