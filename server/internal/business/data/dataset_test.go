package data

import (
	"strings"
	"testing"
)

// A listing is narrowed three ways, and one of them is a permission: somebody who may not manage
// datasets must only see the ones they may ask. That clause is built here, so this is where it is
// checked — a filter that stopped being applied would return rows that look exactly like rows the
// caller is allowed to have.

func TestDatasetListWhere(t *testing.T) {
	t.Run("nobody in particular is no narrowing", func(t *testing.T) {
		clause, args := datasetListWhere(DatasetListParams{})
		if clause != "" || len(args) != 0 {
			t.Errorf("got %q with %v, want no where clause", clause, args)
		}
	})

	t.Run("a search narrows by what was typed", func(t *testing.T) {
		clause, args := datasetListWhere(DatasetListParams{Query: "Shop"})
		if !strings.Contains(clause, "lower(d.name) LIKE") {
			t.Errorf("clause = %q", clause)
		}
		// Three columns, three copies of the one pattern, lowercased because the column is.
		if len(args) != 3 || args[0] != "%shop%" || args[2] != "%shop%" {
			t.Errorf("args = %v", args)
		}
	})

	t.Run("a search is matched literally", func(t *testing.T) {
		// A wildcard somebody typed is a character they are looking for, not a pattern.
		_, args := datasetListWhere(DatasetListParams{Query: "50%"})
		if args[0] != `%50\%%` {
			t.Errorf("args = %v", args)
		}
	})

	t.Run("one connection narrows to it", func(t *testing.T) {
		clause, args := datasetListWhere(DatasetListParams{DataSourceID: "source-1"})
		if !strings.Contains(clause, "d.datasource_id = ?") || len(args) != 1 || args[0] != "source-1" {
			t.Errorf("got %q with %v", clause, args)
		}
	})

	t.Run("a reader is narrowed to what they may ask", func(t *testing.T) {
		clause, args := datasetListWhere(DatasetListParams{
			VisibleTo: "user-1", VisibleGroups: []string{"team-a"},
		})
		for _, want := range []string{
			"d.enabled", "NOT d.restricted", "d.created_by = ?", "d.group_id = ANY(?::uuid[])",
			"dataset_grants", "d.id", "g.principal_id = ANY(?::uuid[])",
		} {
			if !strings.Contains(clause, want) {
				t.Errorf("clause does not mention %q: %s", want, clause)
			}
		}
		// Membership is not this clause's question: who the reader is arrives already resolved, twice
		// — the spaces that own datasets they may see, and the spaces a grant names.
		if strings.Contains(clause, "group_members") {
			t.Errorf("the clause looks up membership itself: %s", clause)
		}
		if len(args) != 4 {
			t.Fatalf("args = %v", args)
		}
		if args[0] != "user-1" || args[2] != "user-1" {
			t.Errorf("args = %v, want the reader bound as a person twice", args)
		}
		for _, index := range []int{1, 3} {
			if _, ok := args[index].(string); !ok {
				t.Errorf("arg %d = %v, want the visible groups as an array literal", index, args[index])
			}
		}
	})

	t.Run("the arguments are in the order the clauses are written", func(t *testing.T) {
		// The placeholders are numbered by position, so a clause added without its arguments — or
		// arguments added out of order — binds the wrong values to the wrong columns.
		clause, args := datasetListWhere(DatasetListParams{
			Query: "shop", DataSourceID: "source-1", VisibleTo: "user-1",
		})
		if got := strings.Count(clause, "?"); got != len(args) {
			t.Fatalf("%d placeholders, %d arguments: %s", got, len(args), clause)
		}
		if len(args) != 8 {
			t.Fatalf("args = %v", args)
		}
		if args[0] != "%shop%" || args[3] != "source-1" || args[4] != "user-1" {
			t.Errorf("args = %v", args)
		}
	})
}
