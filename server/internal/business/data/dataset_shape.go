package data

import (
	"context"
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/business/data/definitions"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
	"github.com/facetivo/facetivo/server/internal/platform/querylang"
)

// datasetShape is what a question author is told about a dataset: the meaning of its columns and the
// numbers it declares.
//
// Not the dataset itself. Where the rows live — a table, a statement — is not something a question
// may name, and handing it over would invite a question to reason about storage instead of meaning.
type datasetShape struct {
	DataDefinitions []dataDefinitionShape    `json:"dataDefinitions,omitempty"`
	DomainID        string                   `json:"domainId,omitempty"`
	DomainName      string                   `json:"domainName,omitempty"`
	ResultMode      domain.DatasetResultMode `json:"resultMode"`
	ShardKeys       []string                 `json:"shardKeys,omitempty"`
	ShardFanout     bool                     `json:"shardFanout,omitempty"`
	Slug            string                   `json:"slug"`
	Name            string                   `json:"name"`
	Description     string                   `json:"description,omitempty"`
	Columns         []columnShape            `json:"columns"`
	Measures        []measureShape           `json:"measures"`
	// DefaultLocale is the language the labels are written in, which is what a reader falls back to
	// when their own language has none. A drawing needs it for the same reason a reader does.
	DefaultLocale string `json:"defaultLocale"`
	Engine        string `json:"engine"`
	MapLookup     bool   `json:"mapLookup,omitempty"`
	// EngineNotes is what that engine does differently, said once, next to the columns it applies to.
	EngineNotes  string                    `json:"engineNotes,omitempty"`
	SQLFunctions []querylang.SQLCapability `json:"sqlFunctions,omitempty"`
	SQLFeatures  []querylang.SQLCapability `json:"sqlFeatures,omitempty"`
}

// dataDefinitionShape describes a current definition in query and panel authoring.
type dataDefinitionShape struct {
	Requires    *domain.MetricRequirements `json:"requires,omitempty"`
	Name        string                     `json:"name"`
	Kind        string                     `json:"kind"`
	Description string                     `json:"description"`
	Expression  string                     `json:"expression"`
	Labels      map[string]string          `json:"labels,omitempty"`
}

// columnShape says what a column may be used for, in the words of the thing a question does with it.
type columnShape struct {
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Expression string          `json:"expression,omitempty"`
	NativeType string          `json:"nativeType,omitempty"`
	Format     json.RawMessage `json:"format,omitempty"`
	// Containers must not grant permissions to child fields.
	Show         bool              `json:"show"`
	Filter       bool              `json:"filter"`
	Aggregate    bool              `json:"aggregate"`
	Time         bool              `json:"time"`
	Fields       []columnShape     `json:"fields,omitempty"`
	Element      *columnShape      `json:"element,omitempty"`
	Key          *columnShape      `json:"key,omitempty"`
	Value        *columnShape      `json:"value,omitempty"`
	Keys         bool              `json:"keys"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	// Labels is the display name per language. A question is written with `name`; a table is read
	// under `labels`, and a panel that wants neither says so with its own label.
	Labels map[string]string `json:"labels,omitempty"`
	Tags   []string          `json:"tags,omitempty"`
}

// measureShape is a number the dataset declares, already aggregated.
type measureShape struct {
	Name         string            `json:"name"`
	Expression   string            `json:"expression,omitempty"`
	Description  string            `json:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	Tags         []string          `json:"tags,omitempty"`
}

// oneDescription provides the legacy single-language description. The UI uses Descriptions
// to select the reader's language and falls back to the dataset's default.
func oneDescription(text map[string]string, defaultLocale string) string {
	if value := domain.LocalizedText(text, defaultLocale, defaultLocale); value != "" {
		return value
	}
	for _, locale := range domain.ContentLocales {
		if value := text[locale]; value != "" {
			return value
		}
	}
	return ""
}

func shapeOf(item *domain.Dataset) datasetShape {
	shape := datasetShape{
		DomainID:      item.DomainID,
		DomainName:    item.DomainName,
		ResultMode:    effectiveResultMode(item.ResultMode),
		ShardKeys:     item.ShardKeys,
		ShardFanout:   item.ShardRoute != nil && item.ShardRoute.AllowFanout,
		Slug:          item.Slug,
		Name:          item.Name,
		Description:   item.Description,
		DefaultLocale: item.DefaultLocale,
		Engine:        item.SourceEngine,
		EngineNotes:   datasource.Notes(datasource.Engine(item.SourceEngine)),
		Columns:       make([]columnShape, 0, len(item.Columns)),
		Measures:      make([]measureShape, 0, len(item.Measures)),
	}
	for _, column := range item.Columns {
		shape.Columns = append(shape.Columns, columnShapeOf(column, item.DefaultLocale))
	}
	for _, measure := range item.Measures {
		shape.Measures = append(shape.Measures, measureShape{
			Name:        measure.Name,
			Description: oneDescription(measure.Description, item.DefaultLocale), Descriptions: measure.Description,
			Labels: measure.Labels,
			Tags:   measure.Tags,
		})
	}
	engine := shape.Engine
	if engine == "" {
		engine = "local"
	}
	if writer, ok := dialect.For(datasource.Engine(engine)); ok && writer.Index != nil {
		_, shape.MapLookup = writer.Index("collection", "key", datasource.TypeMap)
	}
	shape.SQLFunctions = querylang.Functions(engine)
	shape.SQLFeatures = querylang.SyntaxCapabilities(engine)
	return shape
}

func columnShapeOf(column domain.DatasetColumn, defaultLocale string) columnShape {
	shape := columnShape{
		Name: column.Name, Type: column.DataType,
		Show: column.Dimension, Filter: column.Filterable, Aggregate: column.Aggregatable,
		Time: column.Temporal, Keys: column.AllowMapKeys,
		Description: oneDescription(column.Description, defaultLocale), Descriptions: column.Description, Labels: column.Labels, Tags: column.Tags,
	}
	if len(column.Format) > 0 && column.Temporal {
		var format map[string]json.RawMessage
		if json.Unmarshal(column.Format, &format) == nil {
			semantic := map[string]json.RawMessage{}
			for _, key := range []string{"kind", "layout", "unit", "tz"} {
				if value, ok := format[key]; ok {
					semantic[key] = value
				}
			}
			if len(semantic) > 0 {
				shape.Format, _ = json.Marshal(semantic)
			}
		}
	}
	if column.Fields != nil {
		shape.Fields = make([]columnShape, 0, len(column.Fields))
		for _, field := range column.Fields {
			shape.Fields = append(shape.Fields, columnShapeOf(field, defaultLocale))
		}
	}
	if column.Element != nil {
		element := columnShapeOf(*column.Element, defaultLocale)
		shape.Element = &element
	}
	if column.Key != nil {
		key := columnShapeOf(*column.Key, defaultLocale)
		shape.Key = &key
	}
	if column.Value != nil {
		value := columnShapeOf(*column.Value, defaultLocale)
		shape.Value = &value
	}
	return shape
}

// Shape is one dataset as a question author sees it — what `dataset_describe` tells a run, and what
// a drawing reads to put a name over a column.
//
// Addressed by slug rather than by id because that is what the caller has: a chart fence names a
// dataset by slug, and the id is a row's address rather than a name. The same two checks apply —
// the capability to ask datasets, and reach — so this cannot become a way of reading the description
// of a dataset the question would refuse.
func (s *DatasetService) Shape(ctx context.Context, actor *domain.User,
	slug, groupID string) (datasetShape, error) {
	return s.describeShape(ctx, actor, slug, groupID, false)
}

func (s *DatasetService) describeShape(ctx context.Context, actor *domain.User,
	slug, groupID string, expressions bool) (datasetShape, error) {
	if err := s.RequireQueryGroup(ctx, actor, groupID); err != nil {
		return datasetShape{}, err
	}
	item, err := s.loadDatasetMetadata(ctx, actor, slug, groupID)
	if err != nil {
		return datasetShape{}, err
	}
	shape := shapeOf(item)
	published, err := s.repo.definitions.List(ctx, definitions.ForWorkspace(actor, groupID), item.ID)
	if err != nil {
		return datasetShape{}, err
	}
	for _, definition := range published {
		shape.DataDefinitions = append(shape.DataDefinitions, dataDefinitionShape{
			Name: definition.Name, Kind: definition.Kind, Description: definition.Description,
			Expression: definition.Expression, Labels: definition.Labels, Requires: definition.Requires,
		})
	}
	if expressions {
		for i, column := range item.Columns {
			fillColumnMetadata(&shape.Columns[i], column)
		}
		for i, measure := range item.Measures {
			shape.Measures[i].Expression = measure.Expression
		}
	}
	return shape, nil
}

// fillColumnMetadata enriches the Workbench inspector with the published field metadata.
func fillColumnMetadata(shape *columnShape, column domain.DatasetColumn) {
	shape.Expression, shape.NativeType, shape.Format = column.Expression, column.NativeType, column.Format
	for i := range column.Fields {
		fillColumnMetadata(&shape.Fields[i], column.Fields[i])
	}
	if column.Element != nil {
		fillColumnMetadata(shape.Element, *column.Element)
	}
	if column.Key != nil {
		fillColumnMetadata(shape.Key, *column.Key)
	}
	if column.Value != nil {
		fillColumnMetadata(shape.Value, *column.Value)
	}
}
