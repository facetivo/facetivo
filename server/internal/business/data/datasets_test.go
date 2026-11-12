package data

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/datasource"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// The rules here are the ones that can be answered without a database, which is why they are tested
// without one: what a display name may say, and which language it may be in. Everything that needs
// a connection is a store test.
//
// The service is empty on purpose: the check reaches the store only when there is a connection to
// look up, and a test that left the dataset's `dataSourceId` empty never asks.

// A display name is content, and content is written in a language this build can show. A tag
// nothing ever selects is a label nobody can edit and nobody will read.
func TestADisplayNameIsInALanguageTheBuildShows(t *testing.T) {
	t.Run("trimmed, and kept per language", func(t *testing.T) {
		labels, problem := domain.NormalizeContent(map[string]string{
			"en": "  Revenue ",
			"zh": "\u6536\u5165",
		}, maxDatasetLabelRunes)
		if problem != "" {
			t.Fatalf("refused: %s", problem)
		}
		if labels["en"] != "Revenue" || labels["zh"] != "\u6536\u5165" {
			t.Errorf("labels = %v", labels)
		}
	})

	t.Run("an empty field is no label", func(t *testing.T) {
		// A form that was cleared means "there is no name in this language", not "the name is the
		// empty string": the second one would print a blank header over a column.
		labels, problem := domain.NormalizeContent(map[string]string{"en": "   ", "zh": ""},
			maxDatasetLabelRunes)
		if problem != "" || len(labels) != 0 {
			t.Errorf("labels = %v, problem = %q, want nothing at all", labels, problem)
		}
	})

	t.Run("a language the build does not show", func(t *testing.T) {
		if _, problem := domain.NormalizeContent(map[string]string{"fr": "Chiffre d'affaires"},
			maxDatasetLabelRunes); problem == "" {
			t.Error("a language with no catalogue was accepted")
		}
	})

	t.Run("a header is a word or two", func(t *testing.T) {
		long := strings.Repeat("a", maxDatasetLabelRunes+1)
		if _, problem := domain.NormalizeContent(map[string]string{"en": long},
			maxDatasetLabelRunes); problem == "" {
			t.Error("a paragraph was accepted as a display name")
		}
	})
}

// The language the display names are written in is a language too, and one the fallback can land on.
func TestTheContentLanguageIsOneTheBuildShows(t *testing.T) {
	service := &DatasetService{}
	_, err := service.resolve(context.Background(), datasetInput("xx"))
	var failure *httpx.Error
	if !errors.As(err, &failure) || failure.Fields["defaultLocale"] == "" {
		t.Fatalf("an unknown content language was accepted: %v", err)
	}
}

// The display names travel with the columns they belong to, because a column's meaning and its name
// are one decision — a form that saved the flags and dropped the names would be saving half of it.
func TestDatasetValidationReportsDisplayNamesWithTheirColumn(t *testing.T) {
	service := &DatasetService{}
	input := datasetInput("en")
	(*input.Columns)[0].Labels = map[string]string{"ja": "\u91d1\u984d"}

	_, err := service.resolve(context.Background(), input)
	var failure *httpx.Error
	if !errors.As(err, &failure) {
		t.Fatalf("a column labelled in a language with no catalogue was accepted: %v", err)
	}
	if message := failure.Fields["columns"]; !strings.Contains(message, "amount") {
		t.Errorf("the column error does not say which column: %q", message)
	}
}

// datasetInput is a dataset that is wrong in no other way. `dataSourceId` is left empty on purpose:
// it is the one field that would reach the store, and a test without one reports it alongside
// whatever else it finds.
func datasetInput(defaultLocale string) DatasetInput {
	return DatasetInput{
		Slug:          "orders",
		Name:          "Orders",
		Kind:          domain.DatasetPhysical,
		Table:         "orders",
		DefaultLocale: defaultLocale,
		Columns: &[]domain.DatasetColumn{
			{Name: "amount", DataType: "number", Filterable: true, Aggregatable: true},
		},
	}
}

// The slug a dataset is called by comes from a table name, so underscores are part of the alphabet
// and the bound in the message is the bound the pattern enforces.
func TestDatasetSlugPattern(t *testing.T) {
	valid := []string{
		"abc",
		"orders_2024",
		"orders-2024",
		"a1b",
		strings.Repeat("a", 40),
	}
	for _, slug := range valid {
		if !datasetSlugPattern.MatchString(slug) {
			t.Errorf("%q should be a slug", slug)
		}
	}

	invalid := []string{
		"ab",
		strings.Repeat("a", 41),
		"_orders",
		"orders_",
		"Orders",
		"orders 2024",
		"",
	}
	for _, slug := range invalid {
		if datasetSlugPattern.MatchString(slug) {
			t.Errorf("%q should not be a slug", slug)
		}
	}
}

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
		got := flagsThatFollow(domain.DatasetColumn{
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
