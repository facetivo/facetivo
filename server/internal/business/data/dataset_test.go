package data

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// A listing is narrowed three ways, and one of them is a permission: somebody who may not manage
// datasets must only see the ones they may ask. That clause is built here, so this is where it is
// checked — a filter that stopped being applied would return rows that look exactly like rows the
// caller is allowed to have.

func TestDatasetCatalogScopePredicates(t *testing.T) {
	for _, home := range []string{"", "team"} {
		p := DatasetListParams{VisibleTo: "reader", VisibleGroups: []string{"team", "another"}, Home: &home}
		clause, args := datasetListWhere(p)
		if strings.Count(clause, "?") != len(args) || strings.Contains(clause, "d.group_id IS NULL") || strings.Contains(clause, "d.created_by") {
			t.Fatalf("invalid scoped filter: %s, %v", clause, args)
		}
		if strings.Contains(clause, "g.principal_id = ANY") {
			t.Fatalf("other groups' grants must not enter a scoped catalog: %s", clause)
		}
		last := args[len(args)-1]
		if home == "" {
			if last != "reader" || strings.Contains(clause, "g.principal_type = 'group'") || strings.Contains(clause, "group_data_admission") {
				t.Fatalf("personal scope must use only direct grants: %s, %v", clause, args)
			}
		} else {
			if len(args) != 2 || args[0] != home || last != home || strings.Contains(clause, "g.principal_type = 'user'") || !strings.Contains(clause, "group_data_admission") {
				t.Fatalf("group scope must use its Access grants and data admission: %s, %v", clause, args)
			}
			p.IgnoreAdmission = true
			choices, choiceArgs := datasetListWhere(p)
			if len(choiceArgs) != 1 || choiceArgs[0] != home || strings.Contains(choices, "group_data_admission") || !strings.Contains(choices, "dataset_effective_grants") {
				t.Fatalf("group settings must see Access-eligible catalog choices: %s, %v", choices, choiceArgs)
			}
		}
	}
	clause, _ := datasetListWhere(DatasetListParams{VisibleTo: "reader", VisibleGroups: []string{"team", "another"}})
	if !strings.Contains(clause, "g.principal_id = ANY") {
		t.Fatal("omitting home must preserve the cross-group catalog")
	}
}

func TestAgentDatasetScopeKeepsGroupAccessPredicate(t *testing.T) {
	actor := &domain.User{ID: "reader"}
	ctx := tooling.WithRuntime(context.Background(), tooling.Runtime{
		Actor: actor, GroupID: "team", DataScopeAgentID: "agent",
	})
	clause, args := datasetListWhere(datasetExecutionScope(ctx, actor.ID, "team"))
	for _, want := range []string{"dataset_effective_grants", "g.principal_type = 'group'", "scope_agent.group_id",
		"WHEN scope_agent.data_scope IS NULL", "group_data_admission", "'datasetIds'", "'domainIds'"} {
		if !strings.Contains(clause, want) {
			t.Errorf("missing %q from %s", want, clause)
		}
	}
	if len(args) != 3 || args[0] != "team" || args[1] != "agent" || args[2] != "team" {
		t.Fatalf("wrong Access and scope bindings: %v", args)
	}
	if _, err := (&DatasetService{}).AskSQL(ctx, actor, "", "SELECT 1"); err != httpx.ErrForbidden {
		t.Fatalf("an agent context must refuse a different query workspace: %v", err)
	}
}

func TestDatasetHTTPGroupedCatalogKeepsPageAndProjection(t *testing.T) {
	result := DatasetListResult{
		Items: []domain.Dataset{
			{Slug: "orders", DomainID: "commerce", DomainName: "Commerce", DataSourceName: "Warehouse"},
			{Slug: "customers", DomainID: "commerce", DomainName: "Commerce"},
			{Slug: "wide"},
		},
		Total: 15, Page: 2, PageSize: 3,
	}
	items := make([]workbenchDataset, 0, len(result.Items))
	for i := range result.Items {
		items = append(items, workbenchDataset{Dataset: &result.Items[i]})
	}
	view := datasetListView(result, items, true).(datasetCatalogResponse[workbenchDataset])
	if view.Total != 15 || view.Page != 2 || view.PageSize != 3 || len(view.Sections) != 2 {
		t.Fatalf("wrong catalog pagination or groups: %+v", view)
	}
	commerce, standalone := view.Sections[0], view.Sections[1]
	if commerce.DomainID != "commerce" || commerce.DomainName != "Commerce" || len(commerce.Items) != 2 || commerce.Items[0].Slug != "orders" {
		t.Fatalf("wrong domain section: %+v", commerce)
	}
	if standalone.DomainID != "" || standalone.DomainName != "" || len(standalone.Items) != 1 || standalone.Items[0].Slug != "wide" {
		t.Fatalf("wrong standalone section: %+v", standalone)
	}
	body, err := json.Marshal(view)
	if err != nil || strings.Contains(string(body), "Warehouse") {
		t.Fatalf("grouped workspace response exposed a binding: %s, %v", body, err)
	}
	flat := datasetListView(result, result.Items, false).(datasetListResponse[domain.Dataset])
	if len(flat.Items) != 3 || flat.Items[0].DataSourceName != "Warehouse" || flat.Total != view.Total {
		t.Fatalf("ungrouped admin response changed: %+v", flat)
	}
}

func TestDatasetCatalogHomeIsFilteredBeforePagination(t *testing.T) {
	for _, home := range []*string{nil, new(string), new("team")} {
		s, state := newDatasetGroupService(t)
		p := DatasetListParams{Home: home, Page: 2, PageSize: 20}
		expected := p
		expected.VisibleTo = "reader"
		if home == nil {
			expected.VisibleGroups = []string{"team"}
		}
		state.catalogParams = &expected
		item := state.items["orders"]
		item.Kind, item.Rows, item.Restricted = domain.DatasetTable, [][]any{{"protected"}}, false
		result, err := s.List(context.Background(), &domain.User{ID: "reader", Role: domain.RoleMember}, p)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != 21 || result.Page != 2 || result.PageSize != 20 || len(result.Items) != 1 {
			t.Fatalf("invalid paginated answer: %+v", result)
		}
		one := result.Items[0]
		if len(one.Rows) != 0 || len(one.Columns) != 0 || one.ColumnCount != len(item.Columns) {
			t.Fatalf("listing leaked content or dropped counts: %+v", one)
		}
		if home != nil && *home == "team" && (!one.GrantedToGroup || !one.CanQuery) {
			t.Fatalf("current group grant must authorize the current scope: %+v", one)
		}
		if home != nil && *home == "" && (one.GrantedToGroup || !one.CanQuery) {
			t.Fatalf("another group's grant is not a personal grant: %+v", one)
		}

	}
}

func TestDatasetReadAuthorizesActorAndExecutionSpace(t *testing.T) {
	cases := []struct {
		name, group string
		role        domain.Role
		creator     bool
		direct      bool
		allowed     bool
	}{
		{name: "unknown reader", role: domain.RoleMember},
		{name: "direct grant", role: domain.RoleMember, direct: true, allowed: true},
		{name: "group grant in personal space", role: domain.RoleMember},
		{name: "current group grant", group: "team", role: domain.RoleMember, allowed: true},
		{name: "direct grant does not transfer", group: "another", role: domain.RoleMember, direct: true},
		{name: "creator without a grant", role: domain.RoleMember, creator: true},
		{name: "manager without a grant", role: domain.RoleAdmin, creator: true},
		{name: "fake group", group: "fake", role: domain.RoleAdmin},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			s, state := newDatasetGroupService(t)
			state.members["another:reader"] = true
			state.items["orders"].Rows = [][]any{{"protected"}}
			if one.creator {
				state.items["orders"].CreatedBy = "reader"
			}
			if one.direct {
				state.personalGrants["orders-id:reader"] = true
			}
			if one.name == "unknown reader" {
				delete(state.groupGrants, "orders-id:team")
			}
			actor := &domain.User{ID: "reader", Role: one.role}
			item, err := s.Read(context.Background(), actor, "orders-id", one.group, false)
			if one.group == "fake" && state.reads["dataset:orders-id"] != 0 {
				t.Fatal("a fabricated group must be refused before dataset reads")
			}
			_, queryErr := s.Shape(context.Background(), actor, "orders", one.group)
			if !one.allowed {
				requireDatasetGroupForbidden(t, err)
				requireDatasetGroupForbidden(t, queryErr)
				return
			}
			if err != nil || queryErr != nil {
				t.Fatalf("authorized metadata returned %v and shape returned %v", err, queryErr)
			}
			if !item.CanQuery || len(item.Rows) != 0 {
				t.Fatalf("read metadata must retain scope without exposing rows: %+v", item)
			}
		})
	}
}

func TestDatasetManagementRowsRequireExplicitCapability(t *testing.T) {
	for _, role := range []domain.Role{domain.RoleMember, domain.RoleAdmin} {
		for _, management := range []bool{false, true} {
			for _, denied := range []bool{false, true} {
				s, state := newDatasetGroupService(t)
				item := state.items["orders"]
				item.Kind, item.Rows = domain.DatasetTable, [][]any{{"protected"}}
				state.personalGrants[item.ID+":reader"] = true
				if denied {
					state.permissions = map[string]bool{domain.PermDatasetsUpdate: false}
				}
				got, err := s.Read(context.Background(), &domain.User{ID: "reader", Role: role}, item.ID, "", management)
				allowed := role == domain.RoleAdmin && !denied
				if management && !allowed {
					requireDatasetGroupForbidden(t, err)
					if state.reads["dataset:"+item.ID] != 0 {
						t.Fatal("management refusal must precede content reads")
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if management && len(got.Rows) != 1 || !management && len(got.Rows) != 0 {
					t.Fatalf("incorrect content projection: management=%v, role=%s, rows=%v", management, role, got.Rows)
				}
			}
		}
	}
}

func TestDatasetHTTPShapeAndReferenceUseExecutionGroup(t *testing.T) {
	for _, endpoint := range []string{"shape", "reference"} {
		for _, group := range []string{"", "team", "fake"} {
			s, state := newDatasetGroupService(t)
			state.items["orders"].Kind, state.items["orders"].Statement = domain.DatasetVirtual, "SELECT id FROM source"
			r := httptest.NewRequest(http.MethodGet, "/datasets/orders/"+endpoint+"?group="+group, nil)
			r.SetPathValue("slug", "orders")
			r = r.WithContext(httpx.WithActor(r.Context(), &domain.User{ID: "reader", Role: domain.RoleMember}))
			w := httptest.NewRecorder()
			h := &Handler{datasets: s}
			if endpoint == "shape" {
				h.DatasetShape(w, r)
			} else {
				h.DatasetReference(w, r)
			}
			want := http.StatusForbidden
			if group == "team" {
				want = http.StatusOK
			}
			if w.Code != want {
				t.Fatalf("%s in %q: status=%d, body=%s", endpoint, group, w.Code, w.Body.String())
			}
			if group == "fake" && state.reads["dataset:orders-id"] != 0 {
				t.Fatal("unknown scope must not read metadata")
			}
			for _, query := range state.queries {
				if strings.Contains(query, "d.content") {
					t.Fatal("shape and reference must project metadata without reading content")
				}
			}
		}
	}
}

func TestDatasetHTTPGetIsNotAnAuthorizationBypass(t *testing.T) {
	s, state := newDatasetGroupService(t)
	delete(state.groupGrants, "orders-id:team")
	r := httptest.NewRequest(http.MethodGet, "/datasets/orders-id", nil)
	r.SetPathValue("datasetID", "orders-id")
	r = r.WithContext(httpx.WithActor(r.Context(), &domain.User{ID: "reader", Role: domain.RoleMember}))
	w := httptest.NewRecorder()
	(&Handler{datasets: s}).GetDataset(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unauthorized detail read: %d, %s", w.Code, w.Body.String())
	}
	state.personalGrants["orders-id:reader"] = true
	state.items["orders"].Rows = [][]any{{"protected"}}
	w = httptest.NewRecorder()
	(&Handler{datasets: s}).GetDataset(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("authorized detail read: %d, %s", w.Code, w.Body.String())
	}
	var body struct {
		Dataset domain.Dataset `json:"dataset"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Dataset.Rows) != 0 || strings.Contains(w.Body.String(), "protected") {
		t.Fatal("catalog detail leaked table rows")
	}
}

func TestDatasetCatalogEntriesRejectNilActor(t *testing.T) {
	s := &DatasetService{}
	_, err := s.List(context.Background(), nil, DatasetListParams{})
	requireDatasetGroupForbidden(t, err)
	_, err = s.Read(context.Background(), nil, "orders-id", "", false)
	requireDatasetGroupForbidden(t, err)
	_, err = s.Describe(context.Background(), nil, "orders", "")
	requireDatasetGroupForbidden(t, err)
}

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
			"d.enabled", "NOT d.restricted",
			"dataset_effective_grants", "d.id", "g.principal_id = ANY(?::uuid[])",
		} {
			if !strings.Contains(clause, want) {
				t.Errorf("clause does not mention %q: %s", want, clause)
			}
		}
		if strings.Contains(clause, "group_members") || strings.Contains(clause, "d.group_id") || strings.Contains(clause, "d.created_by") {
			t.Errorf("the clause must depend on explicit grants: %s", clause)
		}
		if len(args) != 2 || args[0] != "user-1" || args[1] != "{team-a}" {
			t.Fatalf("want the reader and visible groups, got %v", args)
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
		if len(args) != 6 {
			t.Fatalf("args = %v", args)
		}
		if args[0] != "%shop%" || args[3] != "source-1" || args[4] != "user-1" {
			t.Errorf("args = %v", args)
		}
	})
}
