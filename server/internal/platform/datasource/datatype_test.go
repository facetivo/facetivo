package datasource

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The classification is the one place an engine's vocabulary becomes the platform's, and every
// rule downstream trusts it. These are the names each engine actually reports, including the ones
// that wrap or pluralise: a table test is cheaper than finding out through a wrong number.
func TestTypeOf(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   string
	}{
		// PostgreSQL: pgx reports typnames, lower-cased here, and an array has three spellings —
		// `_int4` from the catalogue, `int4[]`, and the word `ARRAY` that information_schema
		// answers with, which is the one a dataset's columns are read through.
		{PostgreSQL, "bool", TypeBoolean},
		{PostgreSQL, "integer", TypeNumber},
		{PostgreSQL, "int8", TypeNumber},
		{PostgreSQL, "numeric(18,2)", TypeNumber},
		{PostgreSQL, "date", TypeDate},
		{PostgreSQL, "time without time zone", TypeTime},
		{PostgreSQL, "timetz", TypeTime},
		{PostgreSQL, "timestamptz", TypeInstant},
		{PostgreSQL, "timestamp with time zone", TypeInstant},
		{PostgreSQL, "timestamp without time zone", TypeDateTime},
		{PostgreSQL, "timestamp", TypeDateTime},
		{PostgreSQL, "character varying(32)", TypeText},
		{PostgreSQL, "uuid", TypeText},
		{PostgreSQL, "jsonb", TypeJSON},
		{PostgreSQL, "bytea", TypeOther},
		{PostgreSQL, "_int4", TypeArray},
		{PostgreSQL, "int4[]", TypeArray},
		{PostgreSQL, "ARRAY", TypeArray},
		{PostgreSQL, "array", TypeArray},
		{PostgreSQL, "interval", TypeOther},
		{PostgreSQL, "", TypeOther},

		// MySQL: the driver drops the size, so `tinyint(1)` cannot be told from `tinyint(4)`.
		{MySQL, "bigint", TypeNumber},
		{MySQL, "tinyint", TypeNumber},
		{MySQL, "decimal", TypeNumber},
		{MySQL, "date", TypeDate},
		{MySQL, "time", TypeTime},
		{MySQL, "datetime", TypeDateTime},
		{MySQL, "timestamp", TypeInstant},
		{MySQL, "varchar", TypeText},
		{MySQL, "enum", TypeText},
		{MySQL, "json", TypeJSON},
		{MySQL, "blob", TypeOther},

		// StarRocks and Doris share the MySQL protocol and their own vocabulary.
		{StarRocks, "largeint", TypeNumber},
		{StarRocks, "decimal128(38,10)", TypeNumber},
		{StarRocks, "date", TypeDate},
		{StarRocks, "datetime", TypeDateTime},
		{StarRocks, "varchar", TypeText},
		{StarRocks, "string", TypeText},
		{StarRocks, "array<int>", TypeArray},
		{StarRocks, "ARRAY<STRUCT<UserID INT>>", TypeArray},
		{StarRocks, "STRUCT<UserID INT,Details STRUCT<Amount DECIMAL(18,2)>>", TypeStruct},
		{Doris, "STRUCT<UserID:INT>", TypeStruct},
		{StarRocks, "MAP<VARCHAR,STRUCT<UserID INT>>", "map<text,struct>"},
		{ClickHouse, "map", TypeOther},
		{ClickHouse, "STRUCT<UserID INT>", TypeOther},
		{StarRocks, "bitmap", TypeBitmap},
		{StarRocks, "hll", TypeHLL},
		{StarRocks, "percentile", TypePercentile},
		{Doris, "bitmap", TypeBitmap},

		// ClickHouse: wrappers first, then the aggregate states, which are the only place the
		// three states cannot be told apart by their outer type.
		{ClickHouse, "Nullable(Int32)", TypeNumber},
		{ClickHouse, "LowCardinality(String)", TypeText},
		{ClickHouse, "Nullable(LowCardinality(String))", TypeText},
		{ClickHouse, "DateTime64(3)", TypeInstant},
		{ClickHouse, "DateTime('Asia/Shanghai')", TypeInstant},
		{ClickHouse, "Array(String)", TypeArray},
		{ClickHouse, "Map(String, UInt8)", TypeOther},
		{ClickHouse, "AggregateFunction(groupBitmap, UInt64)", TypeBitmap},
		{ClickHouse, "AggregateFunction(uniq, String)", TypeHLL},
		{ClickHouse, "AggregateFunction(uniqCombined, String)", TypeHLL},
		{ClickHouse, "AggregateFunction(quantiles(0.5, 0.9), Float64)", TypePercentile},
		{ClickHouse, "AggregateFunction(quantileTiming(0.95), Float64)", TypePercentile},
		{ClickHouse, "UUID", TypeText},

		// An engine the build does not know classifies nothing rather than guessing.
		{Engine("sqlite"), "integer", TypeOther},
	}

	for _, one := range cases {
		got := TypeOf(one.engine, one.native)
		if got != one.want {
			t.Errorf("TypeOf(%s, %q) = %q, want %q", one.engine, one.native, got, one.want)
		}
	}
}

// Every classification is in the list, and nothing else is: a form offering one the validator
// refuses, or a validator accepting a word no engine maps to, would be two lists drifting apart.
func TestTypesAreClosed(t *testing.T) {
	for _, one := range Types() {
		if !KnownType(one) {
			t.Errorf("Types() offers %q but KnownType refuses it", one)
		}
	}
	for _, one := range []string{"", "text ", "Text", "integer", "sketch"} {
		if KnownType(one) {
			t.Errorf("KnownType(%q) = true, want false", one)
		}
	}
}

// A MAP is normalised once, when the engine's columns are read: the engine's vocabulary for the key
// and the value is replaced by the platform's, so no rule downstream parses `varchar(65533)` again.
func TestMapNormalisation(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		want   string
	}{
		{StarRocks, "map<varchar(65533),bigint(20)>", "map<text,number>"},
		{Doris, "MAP<VARCHAR(32),DOUBLE>", "map<text,number>"},
		{StarRocks, "map<int,string>", "map<number,text>"},
		{StarRocks, "map<date,decimal(18,2)>", "map<date,number>"},
		{StarRocks, "map<varchar,array<int>>", "map<text,array>"},
		{StarRocks, "map<varchar,map<varchar,int>>", "map<text,map<text,number>>"},
		{ClickHouse, "Map(String, Int64)", "other"},
		// A composite key cannot be written as a literal, so the column stays unclassified.
		{StarRocks, "map<array<int>,bigint>", "other"},
		{PostgreSQL, "jsonb", "json"},
	}
	for _, one := range cases {
		got := TypeOf(one.engine, one.native)
		if got != one.want {
			t.Errorf("TypeOf(%s, %q) = %q, want %q", one.engine, one.native, got, one.want)
		}
		if !KnownType(got) {
			t.Errorf("%q is not a known classification", got)
		}
	}

	shape, ok := MapShapeOf("map<text,number>")
	if !ok || shape.Key != TypeText || shape.Value != TypeNumber {
		t.Fatalf("MapShapeOf = %+v, %v", shape, ok)
	}
	if KnownType(TypeMap) {
		t.Error("a bare map without a value kind is not a classification")
	}
	if _, ok := MapShapeOf("map<array,number>"); ok {
		t.Error("a composite key must not come back as a map")
	}
	if !KnownType(TypeStruct) || !KnownType("map<text,struct>") {
		t.Error("struct and legacy maps of structs must be known classifications")
	}
}

func TestParseTypePreservesFullNestedShape(t *testing.T) {
	native := "STRUCT<UserID INT, Details:STRUCT<Amount DECIMAL(18, 2),Tags ARRAY<MAP<VARCHAR(32),STRUCT<DisplayName STRING,Meta MAP<INT,ARRAY<DOUBLE>>>>>> >"
	want := TypeShape{
		Kind: TypeStruct, NativeType: native,
		Fields: []TypeField{
			{Name: "UserID", Type: TypeShape{Kind: TypeNumber, NativeType: "INT"}},
			{Name: "Details", Type: TypeShape{
				Kind: TypeStruct, NativeType: "STRUCT<Amount DECIMAL(18, 2),Tags ARRAY<MAP<VARCHAR(32),STRUCT<DisplayName STRING,Meta MAP<INT,ARRAY<DOUBLE>>>>>>",
				Fields: []TypeField{
					{Name: "Amount", Type: TypeShape{Kind: TypeNumber, NativeType: "DECIMAL(18, 2)"}},
					{Name: "Tags", Type: TypeShape{
						Kind: TypeArray, NativeType: "ARRAY<MAP<VARCHAR(32),STRUCT<DisplayName STRING,Meta MAP<INT,ARRAY<DOUBLE>>>>>",
						Element: &TypeShape{
							Kind: TypeMap, NativeType: "MAP<VARCHAR(32),STRUCT<DisplayName STRING,Meta MAP<INT,ARRAY<DOUBLE>>>>",
							Key: &TypeShape{Kind: TypeText, NativeType: "VARCHAR(32)"},
							Value: &TypeShape{
								Kind: TypeStruct, NativeType: "STRUCT<DisplayName STRING,Meta MAP<INT,ARRAY<DOUBLE>>>",
								Fields: []TypeField{
									{Name: "DisplayName", Type: TypeShape{Kind: TypeText, NativeType: "STRING"}},
									{Name: "Meta", Type: TypeShape{
										Kind: TypeMap, NativeType: "MAP<INT,ARRAY<DOUBLE>>",
										Key: &TypeShape{Kind: TypeNumber, NativeType: "INT"},
										Value: &TypeShape{
											Kind: TypeArray, NativeType: "ARRAY<DOUBLE>",
											Element: &TypeShape{Kind: TypeNumber, NativeType: "DOUBLE"},
										},
									}},
								},
							},
						},
					}},
				},
			}},
		},
	}
	for _, engine := range []Engine{StarRocks, Doris} {
		got, err := ParseType(engine, " \t"+native+"\n")
		if err != nil {
			t.Fatalf("%s: %v", engine, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: shape differs: got %+v, want %+v", engine, got, want)
		}
	}
}

func TestParseTypeAllContainerCombinations(t *testing.T) {
	containers := []struct {
		kind string
		wrap func(string) string
	}{
		{TypeStruct, func(inner string) string { return "STRUCT<LocalName " + inner + ">" }},
		{TypeArray, func(inner string) string { return "ARRAY<" + inner + ">" }},
		{TypeMap, func(inner string) string { return "MAP<VARCHAR(32)," + inner + ">" }},
	}
	for _, engine := range []Engine{StarRocks, Doris} {
		for _, outer := range containers {
			for _, middle := range containers {
				for _, inner := range containers {
					native := outer.wrap(middle.wrap(inner.wrap("DECIMAL(18,2)")))
					got, err := ParseType(engine, native)
					if err != nil {
						t.Fatalf("%s %s: %v", engine, native, err)
					}
					for _, kind := range []string{outer.kind, middle.kind, inner.kind} {
						if got.Kind != kind {
							t.Fatalf("%s: kind = %q, want %q", native, got.Kind, kind)
						}
						switch kind {
						case TypeStruct:
							if len(got.Fields) != 1 || got.Fields[0].Name != "LocalName" {
								t.Fatalf("local field changed: %+v", got)
							}
							got = got.Fields[0].Type
						case TypeArray:
							got = *got.Element
						case TypeMap:
							if got.Key.Kind != TypeText || got.Key.NativeType != "VARCHAR(32)" {
								t.Fatalf("map key changed: %+v", got.Key)
							}
							got = *got.Value
						}
					}
					if got.Kind != TypeNumber || got.NativeType != "DECIMAL(18,2)" {
						t.Fatalf("leaf = %+v", got)
					}
				}
			}
		}
	}
}

func TestParseTypeLocalIdentifiersAndCompositeKeys(t *testing.T) {
	for _, engine := range []Engine{StarRocks, Doris} {
		got, err := ParseType(engine, "sTrUcT < UserID : INT, `Display.Name` STRING, \"A\"\"B\":VARCHAR(12), `C``D` ARRAY<INT>, \u540d\u79f0 STRING, UserId OpaqueType >")
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, field := range got.Fields {
			names = append(names, field.Name)
		}
		if !reflect.DeepEqual(names, []string{"UserID", "Display.Name", "A\"B", "C`D", "\u540d\u79f0", "UserId"}) {
			t.Fatalf("field names = %v", names)
		}
		if got.Fields[5].Type.Kind != TypeOther || got.Fields[5].Type.NativeType != "OpaqueType" {
			t.Fatalf("unknown nested type = %+v", got.Fields[5])
		}
		for _, native := range []string{
			"MAP<DECIMAL(18,2),DECIMAL(38,10)>",
			"MAP<STRUCT<Key INT>,ARRAY<STRUCT<Value STRING>>>",
			"MAP<MAP<INT,STRING>,ARRAY<INT>>",
			"MAP<ARRAY<INT>,BIGINT>",
		} {
			shape, err := ParseType(engine, native)
			if err != nil || shape.Kind != TypeMap || shape.Key == nil || shape.Value == nil {
				t.Fatalf("%s: shape = %+v, err = %v", native, shape, err)
			}
		}
	}
}

func TestParseTypeRejectsMalformedComplexTypes(t *testing.T) {
	cases := []string{
		"STRUCT<>", "STRUCT<a>", "STRUCT<a:>", "STRUCT<:INT>", "STRUCT<1Bad INT>",
		"STRUCT<a INT,>", "STRUCT<a INT b STRING>", "STRUCT<a INT,,b STRING>",
		"STRUCT<a INT", "STRUCT<a INT>>", "STRUCT<a INT> junk", "STRUCT<a INT> ARRAY<INT>",
		"STRUCT<`a INT>", "STRUCT<\"a INT>", "STRUCT<`` INT>", "STRUCT<`a`INT>",
		"STRUCT(a INT)", "ARRAY(INT)", "MAP(INT,INT)",
		"ARRAY<>", "ARRAY<INT,STRING>", "ARRAY<ARRAY>", "ARRAY<INT", "ARRAY<INT>>", "ARRAY<INT>junk",
		"MAP<>", "MAP<INT>", "MAP<,INT>", "MAP<INT,>", "MAP<INT,INT,STRING>",
		"MAP<INT,STRING", "MAP<INT,STRUCT<a INT>> trailing",
		"ARRAY<DECIMAL(18,2>", "ARRAY<DECIMAL(18,2))>", "ARRAY<DECIMAL(18,)>",
		"ARRAY<DECIMAL(,2)>", "ARRAY<DECIMAL()>", "ARRAY<INT junk>", "ARRAY<123>",
		"ARRAY<MAP<INT,ARRAY<INT>>", "STRUCT<a MAP<INT,STRUCT<b INT>>,c ARRAY<>>",
	}
	for _, engine := range []Engine{StarRocks, Doris} {
		for _, native := range cases {
			if shape, err := ParseType(engine, native); err == nil {
				t.Errorf("%s accepted %q as %+v", engine, native, shape)
			}
			if got := TypeOf(engine, native); got != TypeOther {
				t.Errorf("%s TypeOf(%q) = %q", engine, native, got)
			}
			if _, ok := MapOf(engine, native); ok {
				t.Errorf("%s MapOf accepted %q", engine, native)
			}
		}
	}
}

func TestParseTypeResourceLimits(t *testing.T) {
	for _, engine := range []Engine{StarRocks, Doris} {
		for _, depth := range []int{64, 65} {
			native := "INT"
			for i := 1; i < depth; i++ {
				switch i % 3 {
				case 0:
					native = "ARRAY<" + native + ">"
				case 1:
					native = "STRUCT<Local " + native + ">"
				case 2:
					native = "MAP<INT," + native + ">"
				}
			}
			_, err := ParseType(engine, native)
			if (err != nil) != (depth > 64) {
				t.Fatalf("%s depth %d: %v", engine, depth, err)
			}
			if err != nil && !strings.Contains(err.Error(), "depth exceeds 64") {
				t.Fatalf("unexpected depth error: %v", err)
			}
		}
		for _, nodes := range []int{4096, 4097} {
			fields := make([]string, nodes-1)
			for i := range fields {
				fields[i] = fmt.Sprintf("Field%d INT", i)
			}
			_, err := ParseType(engine, "STRUCT<"+strings.Join(fields, ",")+">")
			if (err != nil) != (nodes > 4096) {
				t.Fatalf("%s nodes %d: %v", engine, nodes, err)
			}
			if err != nil && !strings.Contains(err.Error(), "node count exceeds 4096") {
				t.Fatalf("unexpected node error: %v", err)
			}
		}
	}
}

func TestParseTypeReliableArrays(t *testing.T) {
	cases := []struct {
		engine  Engine
		native  string
		element TypeShape
	}{
		{PostgreSQL, "_INT4", TypeShape{Kind: TypeNumber, NativeType: "INT4"}},
		{PostgreSQL, "_jsonb", TypeShape{Kind: TypeJSON, NativeType: "jsonb"}},
		{PostgreSQL, "VARCHAR(32)[]", TypeShape{Kind: TypeText, NativeType: "VARCHAR(32)"}},
		{PostgreSQL, "timestamp with time zone[]", TypeShape{Kind: TypeInstant, NativeType: "timestamp with time zone"}},
		{PostgreSQL, "DECIMAL(18,2)[][]", TypeShape{
			Kind: TypeArray, NativeType: "DECIMAL(18,2)[]",
			Element: &TypeShape{Kind: TypeNumber, NativeType: "DECIMAL(18,2)"},
		}},
		{ClickHouse, "Array(String)", TypeShape{Kind: TypeText, NativeType: "String"}},
		{ClickHouse, "Array(Nullable(Int64))", TypeShape{Kind: TypeNumber, NativeType: "Nullable(Int64)"}},
		{ClickHouse, "LowCardinality(Nullable(Array(String)))", TypeShape{Kind: TypeText, NativeType: "String"}},
		{ClickHouse, "Array(DateTime64(3, 'Asia/Shanghai'))", TypeShape{Kind: TypeInstant, NativeType: "DateTime64(3, 'Asia/Shanghai')"}},
		{ClickHouse, "Array(DateTime('Zone,Name'))", TypeShape{Kind: TypeInstant, NativeType: "DateTime('Zone,Name')"}},
		{ClickHouse, "Array(Array(Decimal(18,2)))", TypeShape{
			Kind: TypeArray, NativeType: "Array(Decimal(18,2))",
			Element: &TypeShape{Kind: TypeNumber, NativeType: "Decimal(18,2)"},
		}},
	}
	for _, one := range cases {
		got, err := ParseType(one.engine, " "+one.native+" ")
		want := TypeShape{Kind: TypeArray, NativeType: one.native, Element: &one.element}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q: got %+v, err %v, want %+v", one.engine, one.native, got, err, want)
		}
		if TypeOf(one.engine, one.native) != TypeArray {
			t.Errorf("%s %q: legacy array classification changed", one.engine, one.native)
		}
	}
}

func TestParseTypeReliableArrayLimitsAndInvalidSyntax(t *testing.T) {
	for _, native := range []string{
		"Array()", "Array(String", "Array(String))", "Array(String) trailing",
		"Array(String, Int64)", "Array(Array())", "Array(Nullable())",
		"Array(DateTime('unclosed))", "Nullable(Array(String) trailing)",
	} {
		if got, err := ParseType(ClickHouse, native); err == nil {
			t.Errorf("accepted %q as %+v", native, got)
		}
	}
	for _, engine := range []Engine{PostgreSQL, ClickHouse} {
		for _, depth := range []int{64, 65} {
			native := "int4"
			if engine == ClickHouse {
				native = "Int32"
			}
			for i := 1; i < depth; i++ {
				if engine == PostgreSQL {
					native += "[]"
				} else {
					native = "Array(" + native + ")"
				}
			}
			_, err := ParseType(engine, native)
			if (err != nil) != (depth > 64) {
				t.Errorf("%s depth %d: %v", engine, depth, err)
			}
		}
	}
}

func TestLegacyMapDefinitionValidation(t *testing.T) {
	for _, native := range []string{"struct", "map<text,struct>", "map<number,map<text,array>>"} {
		if !KnownType(native) {
			t.Errorf("refused legacy classification %q", native)
		}
	}
	for _, native := range []string{
		"map", "map<text,map>", "map<text,unknown>", "map<struct,number>",
		"map<text,map<array,number>>", "map<text,number,struct>", "map<text,number)>>",
	} {
		if KnownType(native) {
			t.Errorf("accepted incomplete or invalid map classification %q", native)
		}
	}
	for _, depth := range []int{64, 65} {
		native := "number"
		for i := 1; i < depth; i++ {
			native = "map<text," + native + ">"
		}
		if KnownType(native) != (depth <= 64) {
			t.Errorf("legacy map depth %d was not bounded", depth)
		}
	}
}

func TestParseTypeConservativeAndIncompleteNativeTypes(t *testing.T) {
	cases := []struct {
		engine Engine
		native string
		kind   string
	}{
		{StarRocks, "STRUCT", TypeStruct}, {Doris, "ARRAY", TypeArray}, {StarRocks, "MAP", TypeMap},
		{PostgreSQL, "ARRAY", TypeArray}, {PostgreSQL, "_OpaqueType", TypeArray}, {PostgreSQL, "OpaqueType[]", TypeArray},
		{PostgreSQL, "_timestampUnknown", TypeArray}, {PostgreSQL, "_int4(32)", TypeArray},
		{PostgreSQL, "INT4", TypeNumber}, {PostgreSQL, "OpaqueType", TypeOther},
		{MySQL, "OpaqueType", TypeOther}, {StarRocks, "OpaqueType", TypeOther}, {Doris, "", TypeOther},
		{ClickHouse, "map", TypeOther}, {ClickHouse, "Map(String, UInt8)", TypeOther},
		{ClickHouse, "Array(OpaqueType)", TypeArray}, {ClickHouse, "Nullable(Map(String, UInt8))", TypeOther},
		{ClickHouse, "Array(Map(String, UInt8))", TypeArray}, {ClickHouse, "Array(Tuple(UserID Int64))", TypeArray},
		{ClickHouse, "STRUCT<UserID INT>", TypeOther}, {MySQL, "STRUCT<UserID INT>", TypeOther},
		{PostgreSQL, "MAP<INT,STRING>", TypeOther}, {Engine("sqlite"), "ARRAY<INT>", TypeOther},
	}
	for _, one := range cases {
		got, err := ParseType(one.engine, one.native)
		want := TypeShape{Kind: one.kind, NativeType: one.native}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s %q: got %+v, err %v, want %+v", one.engine, one.native, got, err, want)
		}
	}
}
