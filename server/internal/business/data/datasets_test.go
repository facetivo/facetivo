package data

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/data/schema"

	"github.com/facetivo/facetivo/server/internal/domain"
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
		}, schema.MaxLabelRunes)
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
			schema.MaxLabelRunes)
		if problem != "" || len(labels) != 0 {
			t.Errorf("labels = %v, problem = %q, want nothing at all", labels, problem)
		}
	})

	t.Run("a language the build does not show", func(t *testing.T) {
		if _, problem := domain.NormalizeContent(map[string]string{"fr": "Chiffre d'affaires"},
			schema.MaxLabelRunes); problem == "" {
			t.Error("a language with no catalogue was accepted")
		}
	})

	t.Run("a header is a word or two", func(t *testing.T) {
		long := strings.Repeat("a", schema.MaxLabelRunes+1)
		if _, problem := domain.NormalizeContent(map[string]string{"en": long},
			schema.MaxLabelRunes); problem == "" {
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
// and a name longer than any URL segment is still a name: the slug is a unique key, not an address.
func TestDatasetSlugPattern(t *testing.T) {
	valid := []string{
		"abc",
		"orders_2024",
		"orders-2024",
		"a1b",
		strings.Repeat("a", 40),
		"dws_odc_inner_user_retention_utc0_stats_report_sync_df",
	}
	for _, slug := range valid {
		if !datasetSlugPattern.MatchString(slug) {
			t.Errorf("%q should be a slug", slug)
		}
	}

	invalid := []string{
		"ab",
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
