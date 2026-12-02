package schema

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

// A form that ticks a flag the kind refuses used to be saved with the tick silently cleared. The
// reader had no way to tell the save had changed what was asked. It must be refused by name instead.
func TestStateFlagsAreRefusedRatherThanSilentlyCleared(t *testing.T) {
	cases := []struct {
		name   string
		column domain.DatasetColumn
		want   string
	}{
		{
			name:   "an hll asked to be aggregatable",
			column: domain.DatasetColumn{Name: "users", DataType: "hll", Aggregatable: true},
			want:   "aggregatable",
		},
		{
			name:   "a bitmap asked to be a dimension and a time",
			column: domain.DatasetColumn{Name: "user_bitmap", DataType: "bitmap", Dimension: true, Temporal: true},
			want:   "temporal, dimension",
		},
		{
			name:   "an hll asked to be filterable",
			column: domain.DatasetColumn{Name: "users", DataType: "hll", Filterable: true},
			want:   "filterable",
		},
		{
			name:   "a bitmap kept comparable",
			column: domain.DatasetColumn{Name: "user_bitmap", DataType: "bitmap", Filterable: true},
			want:   "",
		},
		{
			// Its size is the one statistic a set has: `bitmap_count` and the intersections need it.
			name:   "a bitmap authorised to be counted",
			column: domain.DatasetColumn{Name: "user_bitmap", DataType: "bitmap", Filterable: true, Aggregatable: true},
			want:   "",
		},

		{
			name:   "an ordinary number is the form's own decision",
			column: domain.DatasetColumn{Name: "amount", DataType: "number", Aggregatable: true},
			want:   "",
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			got := stateFlagConflict(one.column)
			if one.want == "" {
				if got != "" {
					t.Fatalf("refused a valid opinion: %s", got)
				}
				return
			}
			if !strings.Contains(got, one.want) {
				t.Fatalf("refusal = %q, want it to name %q", got, one.want)
			}
			if !strings.Contains(got, one.column.Name) {
				t.Fatalf("refusal = %q, want it to name the column", got)
			}
		})
	}
}

// A map's flags are the flags of what a lookup releases. The map itself is opaque; the value kind
// decides whether that released thing may be added up or shown.
func TestMapFlagsFollowItsValueKind(t *testing.T) {
	cases := []struct {
		dataType     string
		dimension    bool
		filterable   bool
		aggregatable bool
	}{
		{"map<text,number>", false, true, true},
		{"map<text,text>", true, true, false},
		{"map<number,boolean>", true, true, false},
		{"map<text,json>", false, false, false},
		{"map<text,array>", false, false, false},
	}
	for _, one := range cases {
		got := NormalizeLegacyFlags(domain.DatasetColumn{
			Name: "metric_values", DataType: one.dataType,
			Temporal: true, Dimension: true, Filterable: true, Aggregatable: true,
		})
		if got.Temporal || got.Dimension != one.dimension ||
			got.Filterable != one.filterable || got.Aggregatable != one.aggregatable {
			t.Errorf("%s = %+v, want dim=%v filter=%v agg=%v and no temporal",
				one.dataType, got, one.dimension, one.filterable, one.aggregatable)
		}
	}
}

// A reading was written by one clock, and the format has to name it. An offset is not a name: an
// engine given `+08:00` reads it as a POSIX zone and moves the value the other way, which is a wrong
// answer nobody sees, so it is refused here instead.
func TestAZoneIsNamedNotOffset(t *testing.T) {
	column := domain.DatasetColumn{Name: "placed_at", DataType: datasource.TypeDateTime}
	for _, zone := range []string{"Asia/Shanghai", "UTC", "Etc/GMT+8", ""} {
		if message := checkZone(column, map[string]any{"tz": zone}); message != "" {
			t.Errorf("%q was refused: %s", zone, message)
		}
	}
	if message := checkZone(column, map[string]any{"tz": "+08:00"}); !strings.Contains(message, "placed_at") {
		t.Errorf("an offset was accepted as a zone, or the refusal names no column: %q", message)
	}
}

func datasetNestedFixture() domain.DatasetColumn {
	return domain.DatasetColumn{
		Name: "Profile", NativeType: "STRUCT<name TEXT,items ARRAY<MAP<TEXT,STRUCT<name TEXT,at DATETIME>>>>", DataType: "struct",
		Dimension: true,
		Fields: []domain.DatasetColumn{
			{Name: "name", DataType: "text", Dimension: true, Labels: map[string]string{"zh": " Name "}},
			{Name: "items", DataType: "array", Element: &domain.DatasetColumn{
				DataType: "map", AllowMapKeys: true,
				Key: &domain.DatasetColumn{DataType: "text"},
				Value: &domain.DatasetColumn{DataType: "struct", Fields: []domain.DatasetColumn{
					{Name: "name", DataType: "text", Description: map[string]string{"en": " Item name "}, Tags: []string{"pii"}},
					{Name: "at", DataType: "datetime", Temporal: true, Format: json.RawMessage(`{"tz":"UTC"}`)},
				}},
			}},
		},
	}
}

func TestDatasetColumnSchemaKeepsLocalNamesAndPermissions(t *testing.T) {
	given := datasetNestedFixture()
	got, err := Normalize([]domain.DatasetColumn{given})
	if err != nil {
		t.Fatal(err)
	}
	root := got[0]
	if root.Name != "Profile" || !root.Dimension || root.Filterable || root.Temporal || root.Aggregatable {
		t.Fatalf("root name or independent permissions were changed: %+v", root)
	}
	if root.Fields[0].Name != "name" || root.Fields[0].Filterable || root.Fields[0].Labels["zh"] != "Name" {
		t.Fatalf("local field permissions were expanded or content was not normalized: %+v", root.Fields[0])
	}
	m := root.Fields[1].Element
	if m.Name != "" || m.Key.Name != "" || m.Value.Name != "" || !m.AllowMapKeys || m.Dimension || m.Aggregatable {
		t.Fatalf("anonymous container name or permissions are incorrect: %+v", m)
	}
	at := m.Value.Fields[1]
	if !at.Temporal || at.Dimension || at.Filterable || at.Aggregatable {
		t.Fatalf("temporal association restored permissions disabled by the user: %+v", at)
	}
	if got := m.Value.Fields[0].Description["en"]; got != "Item name" {
		t.Fatalf("description was not normalized: %q", got)
	}
	if given.Fields[0].Labels["zh"] != " Name " || given.Fields[1].Element.Value.Fields[0].Description["en"] != " Item name " {
		t.Fatal("validation modified the input tree")
	}
	if followed := NormalizeLegacyFlags(root); !reflect.DeepEqual(followed, root) {
		t.Fatal("legacy flags changed the explicit schema")
	}
}

func TestDatasetColumnSchemaRejectsInvalidRolesAndShapes(t *testing.T) {
	cases := []struct {
		name   string
		column domain.DatasetColumn
		want   string
	}{
		{"empty fields are not an unknown structure", domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{}}, "Fields"},
		{"missing array element", domain.DatasetColumn{Name: "c", DataType: "array", Fields: []domain.DatasetColumn{}}, "Element"},
		{"missing key", domain.DatasetColumn{Name: "c", DataType: "map", Value: &domain.DatasetColumn{DataType: "number"}}, "Key"},
		{"missing value", domain.DatasetColumn{Name: "c", DataType: "map", Key: &domain.DatasetColumn{DataType: "text"}}, "Value"},
		{"scalar cannot have children", domain.DatasetColumn{Name: "c", DataType: "text", Element: &domain.DatasetColumn{DataType: "text"}}, "cannot declare"},
		{"struct cannot have an element", domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{{Name: "f", DataType: "text"}}, Element: &domain.DatasetColumn{DataType: "text"}}, "cannot declare"},
		{"duplicate sibling names", domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{{Name: "F", DataType: "text"}, {Name: "f", DataType: "number"}}}, "Two STRUCT"},
		{"nonlocal field name", domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{{Name: "a.b", DataType: "text"}}}, "column name"},
		{"element must be anonymous", domain.DatasetColumn{Name: "c", DataType: "array", Element: &domain.DatasetColumn{Name: "x", DataType: "text"}}, "anonymous"},
		{"child expressions are forbidden", domain.DatasetColumn{Name: "c", DataType: "array", Element: &domain.DatasetColumn{DataType: "text", Expression: " secret "}}, "Expression"},
		{"container is not temporal", domain.DatasetColumn{Name: "c", DataType: "array", Temporal: true, Element: &domain.DatasetColumn{DataType: "text"}}, "Containers"},
		{"only maps allow key permissions", domain.DatasetColumn{Name: "c", DataType: "array", AllowMapKeys: true, Element: &domain.DatasetColumn{DataType: "text"}}, "AllowMapKeys"},
		{"nested unknown container cannot grant permissions", domain.DatasetColumn{Name: "c", DataType: "array", Element: &domain.DatasetColumn{DataType: "array", Filterable: true}}, "Unknown container"},
		{"legacy map cannot mix schemas", domain.DatasetColumn{Name: "c", DataType: "map<text,number>", Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "number"}}, "cannot declare"},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := Normalize([]domain.DatasetColumn{one.column})
			if err == nil || !strings.Contains(err.Error(), one.want) {
				t.Fatalf("expected rejection containing %q, got %v", one.want, err)
			}
		})
	}
	for _, role := range []string{"key", "value"} {
		m := domain.DatasetColumn{Name: "c", DataType: "map", Key: &domain.DatasetColumn{DataType: "text"}, Value: &domain.DatasetColumn{DataType: "number"}}
		if role == "key" {
			m.Key.Name = "key"
		} else {
			m.Value.Name = "value"
		}
		if _, err := Normalize([]domain.DatasetColumn{m}); err == nil || !strings.Contains(err.Error(), "anonymous") {
			t.Fatalf("%s name was not rejected: %v", role, err)
		}
	}
}

func TestDatasetColumnSchemaKeyOnlyCarriesType(t *testing.T) {
	changes := []func(*domain.DatasetColumn){
		func(c *domain.DatasetColumn) { c.Filterable = true },
		func(c *domain.DatasetColumn) { c.Dimension = true },
		func(c *domain.DatasetColumn) { c.Aggregatable = true },
		func(c *domain.DatasetColumn) { c.Temporal = true },
		func(c *domain.DatasetColumn) { c.AllowMapKeys = true },
		func(c *domain.DatasetColumn) { c.Labels = map[string]string{"en": "Key"} },
		func(c *domain.DatasetColumn) { c.Description = map[string]string{"en": "Key"} },
		func(c *domain.DatasetColumn) { c.Tags = []string{"pii"} },
		func(c *domain.DatasetColumn) { c.Format = json.RawMessage(`{"tz":"UTC"}`) },
		func(c *domain.DatasetColumn) { c.Position = 1 },
		func(c *domain.DatasetColumn) { c.DataType = "json" },
	}
	for i, change := range changes {
		t.Run(fmt.Sprintf("restriction%d", i), func(t *testing.T) {
			m := domain.DatasetColumn{Name: "c", DataType: "map", Key: &domain.DatasetColumn{DataType: "date"}, Value: &domain.DatasetColumn{DataType: "number"}}
			change(m.Key)
			if _, err := Normalize([]domain.DatasetColumn{m}); err == nil {
				t.Fatalf("Key declaration was not rejected: %+v", m.Key)
			}
		})
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`{}`), json.RawMessage(`null`)} {
		m := domain.DatasetColumn{Name: "c", DataType: "map", Key: &domain.DatasetColumn{DataType: "date", Format: raw}, Value: &domain.DatasetColumn{DataType: "number"}}
		got, err := Normalize([]domain.DatasetColumn{m})
		if err != nil || got[0].Key.Temporal || got[0].Key.Dimension {
			t.Fatalf("type-only temporal Key permissions were expanded or the Key was rejected: %v", err)
		}
	}
}

func TestDatasetColumnSchemaValidatesNestedContentAndTimeState(t *testing.T) {
	cases := []domain.DatasetColumn{
		{Name: "f", DataType: "text", Labels: map[string]string{"ja": "Name"}},
		{Name: "f", DataType: "text", Labels: map[string]string{"en": strings.Repeat("x", MaxLabelRunes+1)}},
		{Name: "f", DataType: "text", Description: map[string]string{"en": strings.Repeat("x", MaxDescriptionRunes+1)}},
		{Name: "f", DataType: "text", Format: json.RawMessage(`[]`)},
		{Name: "f", DataType: "text", Temporal: true, Format: json.RawMessage(`{"kind":"epoch","unit":"minute"}`)},
		{Name: "f", DataType: "datetime", Format: json.RawMessage(`{"tz":"+08:00"}`)},
		{Name: "f", DataType: "bitmap", Dimension: true},
		{Name: "f", DataType: "hll", Filterable: true},
		{Name: "f", DataType: "percentile", Aggregatable: true},
		{Name: "f", DataType: "typo"},
	}
	for i, leaf := range cases {
		t.Run(fmt.Sprintf("child_constraint%d", i), func(t *testing.T) {
			c := domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{leaf}}
			_, err := Normalize([]domain.DatasetColumn{c})
			if err == nil || !strings.Contains(err.Error(), "c.fields.f") {
				t.Fatalf("child error lacks a location or was not rejected: %v", err)
			}
		})
	}
	for _, leaf := range []domain.DatasetColumn{
		{Name: "f", DataType: "datetime"},
		{Name: "f", DataType: "text", Format: json.RawMessage(`null`)},
		{Name: "f", DataType: "bitmap", Filterable: true, Aggregatable: true},
		{Name: "f", DataType: "number", Temporal: true, Format: json.RawMessage(`{"kind":"epoch","unit":"s"}`)},
	} {
		c := domain.DatasetColumn{Name: "c", DataType: "struct", Fields: []domain.DatasetColumn{leaf}}
		got, err := Normalize([]domain.DatasetColumn{c})
		if err != nil || got[0].Fields[0].Dimension || got[0].Fields[0].Temporal != leaf.Temporal {
			t.Fatalf("valid declaration was rejected or its permissions were expanded: %+v, %v", got, err)
		}
	}
}

func TestDatasetColumnSchemaBoundsAndLegacyCompatibility(t *testing.T) {
	// Build recursively so chain pointers never reference the loop variable itself.
	var makeChain func(int) domain.DatasetColumn
	makeChain = func(depth int) domain.DatasetColumn {
		if depth == 1 {
			return domain.DatasetColumn{DataType: "text"}
		}
		child := makeChain(depth - 1)
		return domain.DatasetColumn{DataType: "array", Element: &child}
	}
	for _, depth := range []int{64, 65} {
		c := makeChain(depth)
		c.Name = "c"
		_, err := Normalize([]domain.DatasetColumn{c})
		if (err != nil) != (depth == 65) {
			t.Fatalf("depth %d: %v", depth, err)
		}
	}
	for _, count := range []int{4096, 4097} {
		columns := make([]domain.DatasetColumn, count)
		for i := range columns {
			columns[i] = domain.DatasetColumn{Name: fmt.Sprintf("c%d", i), DataType: "text"}
		}
		_, err := Normalize(columns)
		if (err != nil) != (count == 4097) {
			t.Fatalf("node count %d: %v", count, err)
		}
	}
	for _, count := range []int{4095, 4096} {
		root := domain.DatasetColumn{Name: "c", DataType: "struct", Fields: make([]domain.DatasetColumn, count)}
		for i := range root.Fields {
			root.Fields[i] = domain.DatasetColumn{Name: fmt.Sprintf("f%d", i), DataType: "text"}
		}
		_, err := Normalize([]domain.DatasetColumn{root})
		if (err != nil) != (count == 4096) {
			t.Fatalf("nested node count including root %d: %v", count+1, err)
		}
		if count == 4095 {
			_, err = Normalize([]domain.DatasetColumn{root, {Name: "extra", DataType: "text"}})
			if err == nil {
				t.Fatal("multiple root trees did not share the node budget")
			}
		}
	}
	cycle := &domain.DatasetColumn{DataType: "array"}
	cycle.Element = cycle
	root := domain.DatasetColumn{Name: "c", DataType: "array", Element: cycle}
	if _, err := Normalize([]domain.DatasetColumn{root}); err == nil {
		t.Fatal("cyclic tree was not bounded by the depth limit")
	}
	got, err := Normalize([]domain.DatasetColumn{
		{Name: "legacy_map", DataType: "map<text,number>"},
		{Name: "legacy_time", DataType: "datetime"},
		{Name: "legacy_array", DataType: "array", Dimension: true},
	})
	if err != nil || !got[0].Aggregatable || !got[0].Filterable || !got[1].Temporal || !got[1].Dimension ||
		got[2].Element != nil || !got[2].Dimension || !got[2].Filterable {
		t.Fatalf("legacy declarations are incompatible: %+v, %v", got, err)
	}
}

func TestDatasetColumnSchemaSuggestConvertsTypeShape(t *testing.T) {
	native := "STRUCT<User STRING,events ARRAY<MAP<VARCHAR,STRUCT<at DATETIME,amount DECIMAL(18,2)>>>>"
	shape, err := datasource.ParseType(datasource.StarRocks, native)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Suggest([]datasource.Column{{Name: "Profile", Type: native, Shape: &shape}})
	if err != nil {
		t.Fatal(err)
	}
	root := got[0]
	if root.Name != "Profile" || root.NativeType != native || root.DataType != "struct" || root.Fields[0].Name != "User" {
		t.Fatalf("root or local name is incorrect: %+v", root)
	}
	m := root.Fields[1].Element
	if m.Name != "" || m.DataType != "map" || m.Key.Name != "" || m.Key.Dimension || m.Key.Filterable || m.Value.Name != "" {
		t.Fatalf("map or Key suggestion is incorrect: %+v", m)
	}
	at := &m.Value.Fields[0]
	if !at.Temporal || !at.Dimension || !at.Filterable || !at.Aggregatable {
		t.Fatalf("temporal suggestion is incorrect: %+v", at)
	}
	at.Dimension, at.Filterable, at.Aggregatable = false, false, false
	m.Value.Fields[1].Aggregatable = false
	saved, err := Normalize(got)
	if err != nil || saved[0].Fields[1].Element.Value.Fields[0].Dimension || saved[0].Fields[1].Element.Value.Fields[1].Aggregatable {
		t.Fatalf("saving restored suggested permissions disabled by the user: %+v, %v", saved, err)
	}
}

func TestNormalizeDatasetOpaqueUnknownContainers(t *testing.T) {
	flags := []struct {
		name string
		set  func(*domain.DatasetColumn)
	}{
		{"temporal", func(c *domain.DatasetColumn) { c.Temporal = true }},
		{"dimension", func(c *domain.DatasetColumn) { c.Dimension = true }},
		{"filterable", func(c *domain.DatasetColumn) { c.Filterable = true }},
		{"aggregatable", func(c *domain.DatasetColumn) { c.Aggregatable = true }},
		{"AllowMapKeys", func(c *domain.DatasetColumn) { c.AllowMapKeys = true }},
	}
	for _, kind := range []string{"struct", "map", "array"} {
		t.Run(kind, func(t *testing.T) {
			unknown := domain.DatasetColumn{Name: "c", DataType: kind, NativeType: "ARRAY<STRUCT<guessed TEXT>>"}
			nodes := 0
			got, err := normalizeDatasetColumn(unknown, "column", "c", true, 1, &nodes)
			if err != nil || HasChildren(got) || got.NativeType != unknown.NativeType ||
				got.Temporal || got.Dimension || got.Filterable || got.Aggregatable || got.AllowMapKeys {
				t.Fatalf("unknown schema was guessed, granted permissions or rejected: %+v, %v", got, err)
			}
			for _, flag := range flags {
				t.Run(flag.name, func(t *testing.T) {
					column := unknown
					flag.set(&column)
					nodes := 0
					if _, err := normalizeDatasetColumn(column, "column", "c", true, 1, &nodes); err == nil || !strings.Contains(err.Error(), "Unknown container") {
						t.Fatalf("%s on an explicit unknown schema was not rejected: %v", flag.name, err)
					}
					if kind != "array" {
						if _, err := Normalize([]domain.DatasetColumn{column}); err == nil {
							t.Fatal("permissions on a root unknown struct/map were not rejected")
						}
					}
					column.Name = ""
					root := domain.DatasetColumn{Name: "c", DataType: "array", Element: &column}
					if _, err := Normalize([]domain.DatasetColumn{root}); err == nil || !strings.Contains(err.Error(), "c.element") {
						t.Fatalf("permissions on a nested unknown schema were not rejected: %v", err)
					}
				})
			}
			for _, role := range []string{"field", "element", "value"} {
				child := unknown
				child.Name = ""
				root := domain.DatasetColumn{Name: "c"}
				switch role {
				case "field":
					child.Name = "f"
					root.DataType, root.Fields = "struct", []domain.DatasetColumn{child}
				case "element":
					root.DataType, root.Element = "array", &child
				case "value":
					root.DataType, root.Key, root.Value = "map", &domain.DatasetColumn{DataType: "text"}, &child
				}
				got, err := Normalize([]domain.DatasetColumn{root})
				if err != nil || len(got) != 1 {
					t.Fatalf("valid unknown %s/%s could not be saved: %+v, %v", kind, role, got, err)
				}
			}
		})
	}
}

func TestDatasetColumnSchemaSuggestUnknownMetadataCanBeSaved(t *testing.T) {
	for _, native := range []string{"STRUCT", "MAP", "ARRAY"} {
		shape, err := datasource.ParseType(datasource.StarRocks, native)
		if err != nil {
			t.Fatal(err)
		}
		for _, source := range []datasource.Column{
			{Name: "c", Type: native, DataType: shape.Kind, Shape: &shape},
			{Name: "c", Type: "STRUCT<guessed TEXT>", DataType: shape.Kind},
		} {
			columns, err := Suggest([]datasource.Column{source})
			if err != nil {
				t.Fatal(err)
			}
			got, err := Normalize(columns)
			if err != nil || len(got) != 1 || HasChildren(got[0]) || got[0].DataType != shape.Kind ||
				got[0].Temporal || got[0].Dimension || got[0].Filterable || got[0].Aggregatable || got[0].AllowMapKeys {
				t.Fatalf("unknown metadata suggestion for %s could not be saved unchanged: %+v, %v", native, got, err)
			}
		}
	}
}

// --- the flags a type decides ----------------------------------------------------------------
//
// A form sends an opinion about a column; two kinds of type overrule it. These are the rules that
// make a saved dataset readable rather than merely storable — and the one that a bitmap keeps,
// because a set that may not be asked whether it holds a value is a set nobody can query.

func TestFlagsThatFollow(t *testing.T) {
	all := domain.DatasetColumn{
		DataType: "datetime", Temporal: true, Dimension: true, Filterable: true, Aggregatable: true,
	}
	if got := NormalizeLegacyFlags(all); !got.Dimension || !got.Filterable || !got.Aggregatable {
		t.Errorf("a time = %+v, want all three", got)
	}

	t.Run("a time overrules what the form said", func(t *testing.T) {
		sent := domain.DatasetColumn{DataType: "datetime", Temporal: true}
		got := NormalizeLegacyFlags(sent)
		if !got.Filterable || !got.Dimension || !got.Aggregatable {
			t.Errorf("got %+v, want a time to carry the other three", got)
		}
	})

	// A set is not a value: it may be compared (membership is the question it answers) and its size
	// is the statistic it declares. It is never a dimension, and never a time.
	t.Run("a bitmap may be compared and counted, and nothing else", func(t *testing.T) {
		sent := domain.DatasetColumn{
			DataType: "bitmap", Temporal: false, Dimension: true, Filterable: true,
			Aggregatable: true, Format: []byte(`{"kind":"layout"}`),
		}
		got := NormalizeLegacyFlags(sent)
		if got.Dimension || got.Temporal {
			t.Errorf("got %+v, want no value and no time", got)
		}
		if !got.Aggregatable {
			t.Error("a set declared countable kept no count")
		}
		if !got.Filterable {
			t.Error("a bitmap that may not be compared is a set nobody can ask about")
		}
		if string(got.Format) != "{}" {
			t.Errorf("format = %s, want it cleared", got.Format)
		}
	})

	t.Run("an HLL and a percentile are neither", func(t *testing.T) {
		for _, one := range []string{"hll", "percentile"} {
			got := NormalizeLegacyFlags(domain.DatasetColumn{
				DataType: one, Temporal: true, Dimension: true, Filterable: true, Aggregatable: true,
			})
			if got.Dimension || got.Filterable || got.Aggregatable || got.Temporal {
				t.Errorf("%s = %+v, want every flag off", one, got)
			}
		}
	})

	// Showing a column reveals every value in it, which is more than any predicate on it: so a
	// dimension brings comparison with it. Whether it may be joined is not this column's to say.
	t.Run("a dimension brings comparison", func(t *testing.T) {
		got := NormalizeLegacyFlags(domain.DatasetColumn{DataType: "text", Dimension: true})
		if !got.Dimension || !got.Filterable {
			t.Errorf("got %+v, want a shown column to be comparable", got)
		}
		if got.Aggregatable || got.Temporal {
			t.Errorf("got %+v, want no fold and no time", got)
		}
	})

	// A number that may be summed is not therefore a value that may be shown or grouped.
	t.Run("a value keeps what the form said", func(t *testing.T) {
		got := NormalizeLegacyFlags(domain.DatasetColumn{DataType: "number", Filterable: true, Aggregatable: true})
		if !got.Filterable || !got.Aggregatable || got.Dimension || got.Temporal {
			t.Errorf("got %+v, want the form's own answer", got)
		}
	})
}
