package dashboards

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type dashboardReadIn struct {
	DashboardID string   `json:"dashboardId"`
	Full        bool     `json:"full,omitempty" desc:"Only for whole-board tasks. Omit for local edits."`
	Overview    bool     `json:"overview,omitempty" desc:"List panel and group IDs, titles and chart kinds without definitions."`
	PanelTitle  *string  `json:"panelTitle,omitempty" desc:"Exact panel title in any locale. Returns one matching definition with its ID."`
	PanelIDs    []string `json:"panelIds,omitempty" desc:"Return only these panel definitions."`
	SectionIDs  []string `json:"sectionIds,omitempty" desc:"Return only these group definitions, excluding member panels unless also requested."`
}

type dashboardIndexItem struct {
	ID      string          `json:"id"`
	Title   json.RawMessage `json:"title,omitempty"`
	Kind    string          `json:"kind,omitempty"`
	Section string          `json:"section,omitempty"`
	Dataset string          `json:"dataset,omitempty"`
	Preview string          `json:"preview,omitempty"`
}

func (in dashboardReadIn) selectContent(out dashboardReadOut, native bool) (dashboardReadOut, error) {
	if in.PanelTitle != nil {
		if in.PanelIDs != nil || in.Overview || in.Full || strings.TrimSpace(*in.PanelTitle) == "" {
			return out, fmt.Errorf("use a nonempty panelTitle without panelIds, overview or full")
		}
		for _, p := range out.Panels {
			if matchesPanelTitle(p.Title, *in.PanelTitle) {
				in.PanelIDs = append(in.PanelIDs, p.ID)
			}
		}
		if len(in.PanelIDs) != 1 {
			return out, fmt.Errorf("panelTitle matched %d panels. Read the overview and select by ID", len(in.PanelIDs))
		}
	}
	selected := in.PanelIDs != nil || in.SectionIDs != nil
	if in.Full && (selected || in.Overview) {
		return out, fmt.Errorf("choose either full, overview, or specific IDs")
	}
	if native && !selected && !in.Full && (len(out.Panels) > 8 || len(out.Sections) > 8) {
		in.Overview = true
	}
	if !selected && !in.Overview {
		return out, nil
	}
	out.Partial = true
	if in.Overview {
		if selected {
			return out, fmt.Errorf("use overview alone or select definitions by ID")
		}
		for _, p := range out.Panels {
			var viz struct{ Kind, Text string }
			if err := json.Unmarshal(p.Viz, &viz); err != nil {
				return out, err
			}
			entry := dashboardIndexItem{ID: p.ID, Title: p.Title, Kind: viz.Kind, Section: p.Section, Dataset: p.Dataset}
			if len(p.Title) == 0 && viz.Kind == "text" {
				entry.Preview = tooling.Truncate(viz.Text, 64)
			}
			out.PanelIndex = append(out.PanelIndex, entry)
		}
		for _, s := range out.Sections {
			title, _ := json.Marshal(s.Title)
			out.SectionIndex = append(out.SectionIndex, dashboardIndexItem{ID: s.ID, Title: title, Dataset: s.Dataset})
		}
		out.Panels, out.Sections = nil, nil
		return out, nil
	}
	if len(in.PanelIDs)+len(in.SectionIDs) == 0 {
		return out, fmt.Errorf("select at least one panel or group ID")
	}
	var err error
	out.Panels, err = selectItems(out.Panels, in.PanelIDs, "panel", func(p domain.DashboardPanel) string { return p.ID })
	if err != nil {
		return out, err
	}
	out.Sections, err = selectItems(out.Sections, in.SectionIDs, "section", func(s domain.DashboardSection) string { return s.ID })
	return out, err
}

// Localized titles can repeat within a panel or across panels. Only the
// latter is ambiguous. Never resolve a title by guessing the user's locale.
func matchesPanelTitle(raw json.RawMessage, title string) bool {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text == title
	}
	var translated map[string]string
	if json.Unmarshal(raw, &translated) == nil {
		for _, text := range translated {
			if text == title {
				return true
			}
		}
	}
	return false
}

// Resolve the whole selection or report an error. An unknown ID must not
// silently return a partial set, especially after another editor's changes.
func selectItems[T any](items []T, ids []string, kind string, idOf func(T) string) ([]T, error) {
	byID := make(map[string]T, len(items))
	for _, item := range items {
		byID[idOf(item)] = item
	}
	result := make([]T, 0, len(ids))
	for _, id := range ids {
		item, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("unknown or repeated %s ID %q. Read the overview for current IDs", kind, id)
		}
		result = append(result, item)
		delete(byID, id)
	}
	return result, nil
}
