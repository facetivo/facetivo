package sources

import (
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestTableColumnsOfPreservesNestedMetadata(t *testing.T) {
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.Doris} {
		rows := [][]any{
			{"Profile", "STRUCT<UserID INT,Details:STRUCT<DisplayName STRING>>", "YES"},
			{"Tags", "ARRAY<STRUCT<Amount DECIMAL(18,2)>>", "YES"},
			{"Lookup", "MAP<VARCHAR(32),ARRAY<STRUCT<LocalName STRING>>>", "NO"},
			{"Opaque", "OpaqueDriverType", "YES"},
			{"BareArray", "ARRAY", "YES"},
			{"BareMap", "MAP", "YES"},
			{"BareStruct", "STRUCT", "YES"},
		}
		columns, err := DecodeTableColumns(engine, rows)
		if err != nil || len(columns) != len(rows) {
			t.Fatalf("%s: columns %+v, err %v", engine, columns, err)
		}
		for i, column := range columns {
			if column.Name != rows[i][0] || column.Type != rows[i][1] || column.Shape == nil ||
				column.Shape.NativeType != rows[i][1] {
				t.Errorf("%s column %d: metadata changed: %+v", engine, i, column)
			}
		}
		if columns[0].DataType != "struct" || columns[0].Shape.Fields[0].Name != "UserID" ||
			columns[0].Shape.Fields[1].Type.Fields[0].Name != "DisplayName" {
			t.Fatalf("%s: struct fields were lost: %+v", engine, columns[0].Shape)
		}
		if columns[1].DataType != "array" || columns[1].Shape.Element.Fields[0].Name != "Amount" ||
			columns[1].Shape.Element.Fields[0].Type.NativeType != "DECIMAL(18,2)" {
			t.Fatalf("%s: array element was lost: %+v", engine, columns[1].Shape)
		}
		lookup := columns[2]
		if lookup.DataType != "map<text,array>" || lookup.Shape.Kind != "map" ||
			lookup.Shape.Key.Kind != "text" || lookup.Shape.Value.Element.Fields[0].Name != "LocalName" {
			t.Fatalf("%s: map structure or legacy classification changed: %+v", engine, lookup)
		}
		for i, kind := range []string{"other", "array", "map", "struct"} {
			shape := columns[i+3].Shape
			want := &datasource.TypeShape{Kind: kind, NativeType: rows[i+3][1].(string)}
			if !reflect.DeepEqual(shape, want) {
				t.Errorf("%s: fabricated incomplete type children: %+v", engine, shape)
			}
		}
	}
}

func TestTableColumnsOfRejectsInvalidComplexTypes(t *testing.T) {
	for _, engine := range []datasource.Engine{datasource.StarRocks, datasource.Doris} {
		for _, native := range []string{"STRUCT<UserID INT> trailing", "ARRAY<>", "MAP<INT,STRUCT<Name STRING>"} {
			columns, err := DecodeTableColumns(engine, [][]any{{"Valid", "INT"}, {"BadCase", native}})
			if err == nil || columns != nil || !strings.Contains(err.Error(), `column "BadCase"`) ||
				!strings.Contains(err.Error(), "invalid native type") {
				t.Errorf("%s %q: columns %+v, err %v", engine, native, columns, err)
			}
		}
	}
}

func TestTableColumnsOfKeepsOtherEnginesConservative(t *testing.T) {
	cases := []struct {
		engine datasource.Engine
		native string
		kind   string
	}{
		{datasource.ClickHouse, "Map(String, UInt8)", "other"},
		{datasource.ClickHouse, "Tuple(UserID Int64)", "other"},
		{datasource.ClickHouse, "Array(OpaqueDriverType)", "array"},
		{datasource.MySQL, "STRUCT<UserID INT>", "other"},
		{datasource.PostgreSQL, "_OpaqueDriverType", "array"},
	}
	for _, one := range cases {
		columns, err := DecodeTableColumns(one.engine, [][]any{{"OriginalCase", one.native}})
		if err != nil || len(columns) != 1 {
			t.Fatalf("%s: columns %+v, err %v", one.engine, columns, err)
		}
		want := datasource.Column{
			Name: "OriginalCase", Type: one.native, DataType: one.kind,
			Shape: &datasource.TypeShape{Kind: one.kind, NativeType: one.native},
		}
		if !reflect.DeepEqual(columns[0], want) {
			t.Errorf("%s %q: metadata = %+v", one.engine, one.native, columns[0])
		}
	}
	columns, err := DecodeTableColumns(datasource.PostgreSQL, [][]any{{"Numbers", "_int4"}})
	want := &datasource.TypeShape{
		Kind: "array", NativeType: "_int4",
		Element: &datasource.TypeShape{Kind: "number", NativeType: "int4"},
	}
	if err != nil || len(columns) != 1 || !reflect.DeepEqual(columns[0].Shape, want) {
		t.Errorf("reliable PostgreSQL array metadata = %+v, err %v", columns, err)
	}
}
