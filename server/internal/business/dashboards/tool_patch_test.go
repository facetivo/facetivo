package dashboards

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func testToolDashboard() domain.DashboardBody {
	return domain.DashboardBody{
		Panels: []domain.DashboardPanel{
			{ID: "p1", Section: "section", X: 1, Y: 2, W: 4, H: 4,
				Title:    json.RawMessage(`{"zh":"本周","en":"Week"}`),
				Question: json.RawMessage(`{"select":[{"key":"amount","expr":{"kind":"column","name":"amount"}}]}`),
				Viz:      json.RawMessage(`{"kind":"table","style":{"color":"blue","size":12,"icon":"up"},"number":9007199254740993}`),
				Format:   json.RawMessage(`{"unit":"currency","currency":"CNY","decimals":3}`),
				Labels:   json.RawMessage(`{"amount":{"zh":"金额","en":"Amount"}}`),
				Filters:  []domain.DashboardPanelFilter{{Field: "region", Op: "eq", Values: []string{"南区"}}}},
			{ID: "p2", X: 0, Y: 0, W: 4, H: 4, Viz: json.RawMessage(`{"kind":"text","text":"Intro"}`)},
		},
		Sections: []domain.DashboardSection{{ID: "section", Title: "Summary", Dataset: "orders", Collapsed: true}},
	}
}

func TestOverviewAndTargetedDashboardReads(t *testing.T) {
	body := testToolDashboard()
	view := dashboardReadOut{dashboardToolResult: dashboardToolResult{Version: 10, BaseVersion: 2}, Panels: body.Panels, Sections: body.Sections}
	overview, err := (dashboardReadIn{Overview: true}).selectContent(view, true)
	if err != nil || !overview.Partial || overview.Version != 10 || overview.BaseVersion != 2 || len(overview.PanelIndex) != 2 || overview.SectionIndex[0].Dataset != "orders" || overview.PanelIndex[1].Preview != "Intro" {
		t.Fatal(overview, err)
	}
	raw, _ := json.Marshal(overview)
	if strings.Contains(string(raw), "question") || strings.Contains(string(raw), "filters") || strings.Contains(string(raw), "900719925") {
		t.Error("index included definitions")
	}
	part, err := (dashboardReadIn{PanelIDs: []string{"p1"}, SectionIDs: []string{"section"}}).selectContent(view, true)
	if err != nil || !part.Partial || !reflect.DeepEqual(part.Panels, body.Panels[:1]) || !reflect.DeepEqual(part.Sections, body.Sections) {
		t.Fatal(part, err)
	}
	one, err := (dashboardReadIn{SectionIDs: []string{"section"}}).selectContent(view, true)
	if err != nil || len(one.Panels) != 0 || len(one.Sections) != 1 {
		t.Error(one, err)
	}
	for _, in := range []dashboardReadIn{{PanelIDs: []string{"p1", "p1"}}, {SectionIDs: []string{"p1"}}, {PanelIDs: []string{}}, {Full: true, Overview: true}, {PanelIDs: []string{"p1"}, Overview: true}} {
		if _, err := in.selectContent(view, true); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
	for i := 0; i < 8; i++ {
		view.Panels = append(view.Panels, domain.DashboardPanel{ID: string(rune('a' + i)), Viz: json.RawMessage(`{"kind":"table"}`)})
	}
	index, err := (dashboardReadIn{}).selectContent(view, true)
	if err != nil || !index.Partial || len(index.PanelIndex) != 10 {
		t.Fatal(err, index)
	}
	for _, native := range []bool{true, false} {
		all, err := (dashboardReadIn{Full: native}).selectContent(view, native)
		if err != nil || !reflect.DeepEqual(view, all) {
			t.Fatal("lost full read", err)
		}
	}
}

func TestPanelTitleReadRequiresOneExactPanel(t *testing.T) {
	body := testToolDashboard()
	body.Panels[0].Title = json.RawMessage(`{"zh":"本周","en":"Week","en-US":"Week"}`)
	body.Panels[1].Title = json.RawMessage(`"Next Week"`)
	view := dashboardReadOut{Panels: body.Panels, Sections: body.Sections}
	for name, want := range map[string]string{"本周": "p1", "Week": "p1", "Next Week": "p2"} {
		in := dashboardReadIn{PanelTitle: &name, SectionIDs: []string{"section"}}
		got, err := in.selectContent(view, true)
		if err != nil || !got.Partial || len(got.Panels) != 1 || got.Panels[0].ID != want || len(got.Sections) != 1 {
			t.Fatal(name, got, err)
		}
	}
	body.Panels[1].Title = json.RawMessage(`"Week"`)
	name, other, empty := "Week", "week", " "
	for _, in := range []dashboardReadIn{
		{PanelTitle: &name}, {PanelTitle: &other}, {PanelTitle: &empty},
		{PanelTitle: &name, PanelIDs: []string{"p1"}}, {PanelTitle: &name, Overview: true}, {PanelTitle: &name, Full: true},
	} {
		if _, err := in.selectContent(view, true); err == nil {
			t.Fatalf("accepted ambiguous, missing or conflicting title selector %+v", in)
		}
	}
}

func TestPatchesKeepQueriesUnknownOptionsLocalesAndOtherPanels(t *testing.T) {
	body := testToolDashboard()
	before := testToolDashboard()
	var in dashboardUpdateIn
	err := json.Unmarshal([]byte(`{"panelPatches":[{"id":"p1","x":0,"y":0,"title":{"zh":"下周"},"viz":{"style":{"color":"red","icon":null}},"format":{"decimals":0},"labels":{"amount":{"zh":"实付"}}}],"sectionPatches":[{"id":"section","collapsed":false,"y":0}]}`), &in)
	if err != nil {
		t.Fatal(err)
	}
	next, err := in.DashboardToolContent.apply(body, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := in.patch(&next); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(body, before) {
		t.Fatal("patch changed the object used for validation")
	}
	expected := testToolDashboard()
	p := &expected.Panels[0]
	p.X, p.Y = 0, 0
	p.Title = json.RawMessage(`{"en":"Week","zh":"下周"}`)
	p.Viz = json.RawMessage(`{"kind":"table","number":9007199254740993,"style":{"color":"red","size":12}}`)
	p.Format = json.RawMessage(`{"currency":"CNY","decimals":0,"unit":"currency"}`)
	p.Labels = json.RawMessage(`{"amount":{"en":"Amount","zh":"实付"}}`)
	y := 0
	expected.Sections[0].Collapsed = false
	expected.Sections[0].Y = &y
	if !reflect.DeepEqual(next, expected) {
		got, _ := json.Marshal(next)
		t.Fatalf("unrequested change: %s", got)
	}
}

func TestPatchConflictsAndValidation(t *testing.T) {
	for _, raw := range []string{
		`{"panelPatches":[{"id":"missing","x":1}]}`,
		`{"panelPatches":[{"id":"p1"}]}`,
		`{"panelPatches":[{"id":"p1","x":1},{"id":"p1","w":2}]}`,
		`{"panels":[{"id":"p1","viz":{"kind":"text"}}],"panelPatches":[{"id":"p1","x":1}]}`,
		`{"removePanelIds":["p1"],"panelPatches":[{"id":"p1","x":1}]}`,
		`{"sectionPatches":[{"id":"section"}]}`,
		`{"sectionPatches":[{"id":"section","collapsed":true},{"id":"section","collapsed":false}]}`,
		`{"removeSectionIds":["section"],"sectionPatches":[{"id":"section","title":"dup"}]}`,
	} {
		var in dashboardUpdateIn
		if err := json.Unmarshal([]byte(raw), &in); err != nil {
			t.Fatal(err)
		}
		next, err := in.DashboardToolContent.apply(testToolDashboard(), in.RemovePanelIDs, in.RemoveSectionIDs)
		if err != nil {
			t.Fatal(err)
		}
		if err := in.patch(&next); err == nil {
			t.Errorf("accepted conflicting change %s", raw)
		}
	}
}
