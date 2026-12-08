package queryscope

import (
	"strings"
	"testing"
	"time"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestQueryDomainAndTimeoutAreIndependentOfSourceOrder(t *testing.T) {
	first, second := 30, 10
	sets := map[string]*domain.Dataset{
		"orders":    {ID: "orders-id", Slug: "orders", DomainID: "sales", DataSourceID: "warehouse", QueryTimeoutSeconds: &first},
		"customers": {ID: "customers-id", Slug: "customers", DomainID: "sales", DataSourceID: "warehouse", QueryTimeoutSeconds: &second},
	}
	for _, sources := range [][2]string{{"orders", "customers"}, {"customers", "orders"}} {
		question := domain.Question{
			From: domain.Source{Dataset: sources[0]},
			Joins: []domain.Join{{Source: domain.Source{Query: &domain.Question{
				From: domain.Source{Dataset: sources[1]},
			}}}},
		}
		scope, fields := Bind(&question, sets)
		if len(fields) > 0 {
			t.Fatalf("failed to bind %v: %v", sources, fields)
		}
		if connection, message := scope.Connection("sales"); connection != "warehouse" || message != "" {
			t.Fatalf("same domain %v: connection %q, refusal %q", sources, connection, message)
		}
		if _, message := scope.Connection(""); !strings.Contains(message, "Select a data domain") {
			t.Fatalf("expected explicit domain selection for %v, got %q", sources, message)
		}
		if _, message := scope.Connection("growth"); !strings.Contains(message, "selected data domain") {
			t.Fatalf("expected selected domain refusal for %v, got %q", sources, message)
		}
		if got := scope.Timeout(); got != 10*time.Second {
			t.Fatalf("timeout for %v = %v, want 10 seconds", sources, got)
		}
		var record domain.Query
		scope.RecordDatasets(&record)
		if record.DatasetID != "" || strings.Join(record.DatasetSlugs, ",") != "customers,orders" {
			t.Fatalf("log for %v does not list both datasets: %+v", sources, record)
		}
	}
}

func TestShardedDomainRejectsAssociationsAcrossTheQueryTree(t *testing.T) {
	sets := map[string]*domain.Dataset{
		"orders": {ID: "orders-id", Slug: "orders", DomainID: "sales", DomainKind: domain.DatasetDomainSharded},
		"labels": {ID: "labels-id", Slug: "labels", DomainID: "sales", DomainKind: domain.DatasetDomainSharded, Kind: domain.DatasetTable},
	}
	orders := domain.Source{Dataset: "orders"}
	labels := domain.Source{Dataset: "labels"}
	ordersRead := &domain.Question{From: orders}
	ordersJoin := &domain.Question{From: orders, Joins: []domain.Join{{Source: orders}}}
	for _, test := range []struct {
		name     string
		question *domain.Question
		message  string
	}{
		{"one dataset", ordersRead, ""},
		{"single-source CTE", &domain.Question{With: []domain.NamedQuestion{{Name: "o", Query: ordersRead}}, From: domain.Source{CTE: "o"}}, ""},
		{"self-join", ordersJoin, "do not support JOIN"},
		{"local table self-join", &domain.Question{From: labels, Joins: []domain.Join{{Source: labels}}}, "do not support JOIN"},
		{"derived join", &domain.Question{From: domain.Source{Query: ordersJoin}}, "do not support JOIN"},
		{"CTE aliases", &domain.Question{With: []domain.NamedQuestion{{Name: "o", Query: ordersRead}}, From: domain.Source{CTE: "o"},
			Joins: []domain.Join{{Source: domain.Source{CTE: "o"}}}}, "do not support JOIN"},
		{"union of distinct datasets", &domain.Question{UnionAll: []*domain.Question{ordersRead, {From: labels}}}, "one dataset at a time"},
	} {
		t.Run(test.name, func(t *testing.T) {
			scope, fields := Bind(test.question, sets)
			if len(fields) != 0 {
				t.Fatal(fields)
			}
			_, message := scope.Connection("sales")
			if test.message == "" && message != "" || !strings.Contains(message, test.message) {
				t.Fatalf("expected %q, got %q", test.message, message)
			}
		})
	}
}

// The strictest dataset a question read decides the lifetime: a join against a table allowed to be a
// minute stale cannot make the answer outlive the one that may not be stale at all.
func TestScopeTTLIsTheStrictestDataset(t *testing.T) {
	thirty, five, ninety := 30, 5, 90
	scope := newScope()
	if got := scope.AnswerTTL(); got != defaultAnswerTTL {
		t.Errorf("an empty scope = %v, want the platform default", got)
	}
	scope.add(&domain.Dataset{ID: "a", Version: 1, AnswerTTLSeconds: &thirty})
	scope.add(&domain.Dataset{ID: "b", Version: 1, AnswerTTLSeconds: &five})
	scope.add(&domain.Dataset{ID: "c", Version: 1, AnswerTTLSeconds: &ninety})
	if got := scope.AnswerTTL(); got != 5*time.Second {
		t.Errorf("scope = %v, want the shortest of the three", got)
	}
	// A dataset that says nothing does not lower the answer.
	scope.add(&domain.Dataset{ID: "d", Version: 1})
	if got := scope.AnswerTTL(); got != 5*time.Second {
		t.Errorf("scope = %v after a dataset with no bound", got)
	}
}

// The refresh interval is the same rule one step earlier, and a dataset that says nothing does not
// invent one: no interval means the answer is only replaced when it expires.
func TestScopeRefreshIsTheStrictestDataset(t *testing.T) {
	sixty, ten := 60, 10
	scope := newScope()
	if got := scope.Refresh(); got != 0 {
		t.Errorf("an empty scope = %v, want no refresh", got)
	}
	scope.add(&domain.Dataset{ID: "a", Version: 1, RefreshSeconds: &sixty})
	scope.add(&domain.Dataset{ID: "b", Version: 1, RefreshSeconds: &ten})
	scope.add(&domain.Dataset{ID: "c", Version: 1})
	if got := scope.Refresh(); got != 10*time.Second {
		t.Errorf("scope = %v, want the shortest of the two", got)
	}
}

func TestRepeatedBindingRejectsVersionDrift(t *testing.T) {
	scope := newScope()
	if err := scope.add(&domain.Dataset{ID: "id", Slug: "same", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if err := scope.add(&domain.Dataset{ID: "id", Slug: "same", Version: 2}); err == nil {
		t.Fatal("repeated binding did not reject version drift")
	}
	if scope.Versions()["id"] != 1 {
		t.Fatal("taking the maximum version must not hide drift")
	}
}
