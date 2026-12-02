package schema

import (
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/dialect"
)

// MaxLabelRunes is how long a display name may be. A header is a word or two, and the
// sentence explaining a column is the description — the two are different fields because they are
// different lengths and different readers.
const MaxLabelRunes = 80

// MaxDescriptionRunes matches an agent's description: a couple of sentences saying what the
// column means, not a document.
const MaxDescriptionRunes = 500

const (
	maxDatasetColumnDepth = 64
	MaxColumnNodes        = 4096
)

// HasChildren reports whether nested schema metadata is present.
func HasChildren(column domain.DatasetColumn) bool {
	return column.Fields != nil || column.Element != nil || column.Key != nil || column.Value != nil
}

// Normalize validates a publication and assigns field positions.
func Normalize(given []domain.DatasetColumn) ([]domain.DatasetColumn, error) {
	if len(given) > MaxColumnNodes {
		return nil, fmt.Errorf("Column schemas may contain at most %d nodes.", MaxColumnNodes)
	}
	columns := make([]domain.DatasetColumn, 0, len(given))
	seen := make(map[string]bool, len(given))
	nodes := 0
	for position, column := range given {
		name := strings.TrimSpace(column.Name)
		if seen[strings.ToLower(name)] {
			return nil, fmt.Errorf("Two columns are both called %q.", name)
		}
		seen[strings.ToLower(name)] = true
		explicit := HasChildren(column) || column.DataType == "struct" || column.DataType == "map"
		normalized, err := normalizeDatasetColumn(column, "column", name, explicit, 1, &nodes)
		if err != nil {
			return nil, err
		}
		normalized.Position = position
		columns = append(columns, normalized)
	}
	return columns, nil
}

// Roles constrain local names and usage; explicit types must not restore disabled permissions.
func normalizeDatasetColumn(column domain.DatasetColumn, role, location string,
	explicit bool, depth int, nodes *int) (domain.DatasetColumn, error) {
	if depth > maxDatasetColumnDepth {
		return column, fmt.Errorf("%s: Column schemas may have at most %d levels.", location, maxDatasetColumnDepth)
	}
	*nodes++
	if *nodes > MaxColumnNodes {
		return column, fmt.Errorf("%s: Column schemas may contain at most %d nodes.", location, MaxColumnNodes)
	}
	column.Name = strings.TrimSpace(column.Name)
	column.NativeType = strings.TrimSpace(column.NativeType)
	column.DataType = strings.TrimSpace(column.DataType)
	column.Expression = strings.TrimSpace(column.Expression)
	// A null round-trips through JSON as `null`, so both shapes mean "nothing was said".
	if MissingFormat(column.Format) {
		column.Format = []byte("{}")
	}
	if role == "column" || role == "field" {
		if !dialect.PlainName(column.Name) {
			return column, fmt.Errorf("%s: %q is not a column name.", location, column.Name)
		}
	} else if column.Name != "" {
		return column, fmt.Errorf("%s: %s nodes must be anonymous.", location, role)
	}
	if role != "column" && column.Expression != "" {
		return column, fmt.Errorf("%s: Child nodes cannot declare Expression.", location)
	}
	if column.DataType != "struct" && column.DataType != "map" && !datasource.KnownType(column.DataType) {
		return column, fmt.Errorf("%s: %q has no kind. One of %s, struct, map.",
			location, column.Name, strings.Join(datasource.Types(), ", "))
	}
	if role == "key" {
		format, err := ReadFormat(column.Format)
		if err != nil {
			return column, fmt.Errorf("%s: Key format is invalid: %w", location, err)
		}
		if format == nil {
			return column, fmt.Errorf("%s: Key format must be a JSON object.", location)
		}
		if column.Temporal || column.Dimension || column.Filterable || column.Aggregatable || column.AllowMapKeys ||
			len(format) > 0 || len(column.Labels) > 0 || len(column.Description) > 0 ||
			len(column.Tags) > 0 || column.Position != 0 || HasChildren(column) {
			return column, fmt.Errorf("%s: Key nodes accept only types, not usage, permission or display declarations.", location)
		}
		switch column.DataType {
		case datasource.TypeText, datasource.TypeNumber, datasource.TypeBoolean,
			datasource.TypeDate, datasource.TypeTime, datasource.TypeDateTime, datasource.TypeInstant:
			column.Format = []byte("{}")
			return column, nil
		default:
			return column, fmt.Errorf("%s: Map Key must be a scalar type.", location)
		}
	}

	structured := HasChildren(column)
	switch column.DataType {
	case "struct":
		if (column.Fields != nil && len(column.Fields) == 0) || column.Element != nil || column.Key != nil || column.Value != nil {
			return column, fmt.Errorf("%s: Struct Fields must be nonempty or entirely unknown; structs cannot declare Element, Key or Value.", location)
		}
	case "array":
		if column.Fields != nil || column.Key != nil || column.Value != nil {
			return column, fmt.Errorf("%s: Array accepts only Element.", location)
		}
	case "map":
		if column.Fields != nil || column.Element != nil || (column.Key == nil) != (column.Value == nil) {
			return column, fmt.Errorf("%s: Map Key and Value must both be declared or both be unknown.", location)
		}
	default:
		if structured {
			return column, fmt.Errorf("%s: %s cannot declare Fields, Element, Key or Value.", location, column.DataType)
		}
	}
	// Missing metadata is opaque, not a license to infer children from NativeType.
	unknown := !structured && (column.DataType == "struct" || column.DataType == "map" ||
		(column.DataType == "array" && (explicit || role != "column")))
	if unknown && (column.Temporal || column.Dimension || column.Filterable || column.Aggregatable || column.AllowMapKeys) {
		return column, fmt.Errorf("%s: Unknown container schemas cannot declare temporal, dimension, filterable, aggregatable or AllowMapKeys.", location)
	}
	if explicit {
		_, legacyMap := datasource.MapShapeOf(column.DataType)
		if column.AllowMapKeys && column.DataType != "map" && !legacyMap {
			return column, fmt.Errorf("%s: AllowMapKeys applies only to maps.", location)
		}
		if column.Temporal && (column.DataType == "struct" || column.DataType == "array" || column.DataType == "map" || legacyMap) {
			return column, fmt.Errorf("%s: Containers cannot be declared temporal.", location)
		}
	} else if message := mapFlagConflict(column); message != "" {
		return column, fmt.Errorf("%s: %s", location, message)
	}
	if message := stateFlagConflict(column); message != "" {
		return column, fmt.Errorf("%s: %s", location, message)
	}
	format, err := ReadFormat(column.Format)
	if err != nil {
		return column, fmt.Errorf("%s: the format is not a JSON object: %w", location, err)
	}
	if explicit && format == nil {
		return column, fmt.Errorf("%s: format must be a JSON object.", location)
	}
	switch {
	case isMoment(column.DataType):
		if !explicit {
			column.Temporal = true
		}
		if message := checkZone(column, format); message != "" {
			return column, fmt.Errorf("%s: %s", location, message)
		}
	case !column.Temporal:
		column.Format = []byte("{}")
	default:
		if message := checkTimeFormat(column, format); message != "" {
			return column, fmt.Errorf("%s: %s", location, message)
		}
	}
	if !explicit {
		column = NormalizeLegacyFlags(column)
	}
	labels, problem := domain.NormalizeContent(column.Labels, MaxLabelRunes)
	if problem != "" {
		return column, fmt.Errorf("%s: %s", location, problem)
	}
	column.Labels = labels
	description, problem := domain.NormalizeContent(column.Description, MaxDescriptionRunes)
	if problem != "" {
		return column, fmt.Errorf("%s: %s", location, problem)
	}
	column.Description = description

	if column.Fields != nil {
		if len(column.Fields) > MaxColumnNodes-*nodes {
			return column, fmt.Errorf("%s: Column schemas may contain at most %d nodes.", location, MaxColumnNodes)
		}
		children := make([]domain.DatasetColumn, 0, len(column.Fields))
		seen := make(map[string]bool, len(column.Fields))
		for position, child := range column.Fields {
			name := strings.TrimSpace(child.Name)
			if seen[strings.ToLower(name)] {
				return column, fmt.Errorf("%s: Two STRUCT fields are both called %q.", location, name)
			}
			seen[strings.ToLower(name)] = true
			normalized, err := normalizeDatasetColumn(child, "field", location+".fields."+name, true, depth+1, nodes)
			if err != nil {
				return column, err
			}
			normalized.Position = position
			children = append(children, normalized)
		}
		column.Fields = children
	}
	for _, child := range []struct {
		role string
		node **domain.DatasetColumn
	}{
		{"element", &column.Element}, {"key", &column.Key}, {"value", &column.Value},
	} {
		if *child.node == nil {
			continue
		}
		normalized, err := normalizeDatasetColumn(**child.node, child.role, location+"."+child.role, true, depth+1, nodes)
		if err != nil {
			return column, err
		}
		*child.node = &normalized
	}
	return column, nil
}

// ValidateStored checks an explicit root using the budget shared by all roots in the same dataset.
func ValidateStored(column domain.DatasetColumn, nodes *int) error {
	_, err := normalizeDatasetColumn(column, "column", column.Name, true, 1, nodes)
	return err
}
