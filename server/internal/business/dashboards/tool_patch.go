package dashboards

import (
	"encoding/json"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/domain"
)

type panelPatch struct {
	ID     string                     `json:"id"`
	Title  json.RawMessage            `json:"title,omitempty" desc:"Text or translations by locale."`
	X      *int                       `json:"x,omitempty"`
	Y      *int                       `json:"y,omitempty"`
	W      *int                       `json:"w,omitempty"`
	H      *int                       `json:"h,omitempty"`
	Viz    map[string]json.RawMessage `json:"viz,omitempty" desc:"Only changed options, e.g. {text:...} for a text panel."`
	Format map[string]json.RawMessage `json:"format,omitempty"`
	Labels map[string]json.RawMessage `json:"labels,omitempty"`
}

type sectionPatch struct {
	ID        string  `json:"id"`
	Title     *string `json:"title,omitempty"`
	Collapsed *bool   `json:"collapsed,omitempty"`
	Y         *int    `json:"y,omitempty"`
}

// Apply presentation edits to the copy built by DashboardToolContent.apply.
// New entries and full replacements already have a complete definition.
// Removing an ID from the index makes a second edit in one call an error.
func (in dashboardUpdateIn) patch(body *domain.DashboardBody) error {
	if len(in.PanelPatches) > 0 {
		byID := make(map[string]*domain.DashboardPanel, len(body.Panels))
		for i := range body.Panels {
			p := &body.Panels[i]
			byID[p.ID] = p
		}
		for _, p := range in.Panels {
			delete(byID, p.ID)
		}
		for _, change := range in.PanelPatches {
			p := byID[change.ID]
			if p == nil {
				return fmt.Errorf("panelPatches: choose an existing panel once and do not replace or remove it in the same call (%q)", change.ID)
			}
			delete(byID, change.ID)
			if change.X == nil && change.Y == nil && change.W == nil && change.H == nil && len(change.Title)+len(change.Viz)+len(change.Format)+len(change.Labels) == 0 {
				return fmt.Errorf("panelPatches: no changes for %q", change.ID)
			}
			if change.X != nil {
				p.X = *change.X
			}
			if change.Y != nil {
				p.Y = *change.Y
			}
			if change.W != nil {
				p.W = *change.W
			}
			if change.H != nil {
				p.H = *change.H
			}
			if len(change.Title) > 0 {
				if string(change.Title) == "null" {
					p.Title = nil
				} else {
					var err error
					p.Title, err = mergeOption(p.Title, change.Title)
					if err != nil {
						return err
					}
				}
			}
			for _, pair := range []struct {
				field *json.RawMessage
				delta map[string]json.RawMessage
			}{{&p.Viz, change.Viz}, {&p.Format, change.Format}, {&p.Labels, change.Labels}} {
				if len(pair.delta) > 0 {
					next, err := mergeOptions(*pair.field, pair.delta)
					if err != nil {
						return err
					}
					*pair.field = next
				}
			}
		}
	}
	if len(in.SectionPatches) > 0 {
		byID := make(map[string]*domain.DashboardSection, len(body.Sections))
		for i := range body.Sections {
			s := &body.Sections[i]
			byID[s.ID] = s
		}
		for _, s := range in.Sections {
			delete(byID, s.ID)
		}
		for _, change := range in.SectionPatches {
			s := byID[change.ID]
			if s == nil {
				return fmt.Errorf("sectionPatches: choose an existing group once and do not replace or remove it in the same call (%q)", change.ID)
			}
			delete(byID, change.ID)
			if change.Title == nil && change.Y == nil && change.Collapsed == nil {
				return fmt.Errorf("sectionPatches: no changes for %q", change.ID)
			}
			if change.Title != nil {
				s.Title = *change.Title
			}
			if change.Collapsed != nil {
				s.Collapsed = *change.Collapsed
			}
			if change.Y != nil {
				s.Y = change.Y
			}
		}
	}
	return nil
}

// Merge objects recursively. Scalars and arrays replace a whole value and
// null deletes a key. RawMessage preserves unmodified numbers exactly.
func mergeOption(previous, delta json.RawMessage) (json.RawMessage, error) {
	if len(delta) == 0 || delta[0] != '{' {
		return delta, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(delta, &fields); err != nil {
		return nil, err
	}
	return mergeOptions(previous, fields)
}

func mergeOptions(previous json.RawMessage, delta map[string]json.RawMessage) (json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	if len(previous) > 0 && previous[0] == '{' {
		if err := json.Unmarshal(previous, &out); err != nil {
			return nil, err
		}
	}
	for name, value := range delta {
		if string(value) == "null" {
			delete(out, name)
			continue
		}
		next, err := mergeOption(out[name], value)
		if err != nil {
			return nil, err
		}
		out[name] = next
	}
	return json.Marshal(out)
}
