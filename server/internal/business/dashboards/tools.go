package dashboards

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// A dashboard is where answers are arranged for somebody to read later. The tools here are the two
// halves of that: what exists, and making one. Editing an existing dashboard's panels is a layout
// decision with a person in front of it — the page does that — so there is no tool for it.

type dashboardListIn struct {
	Page int `json:"page,omitempty" desc:"Use nextPage from the previous result for more dashboards."`
}

// dashboardBrief is enough to choose one: the id an address carries, what it is called, and how much
// is on it. Not the body — forty dashboards carrying every panel is a list nobody reads.
type dashboardBrief struct {
	ID          string `json:"dashboardId"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	PanelCount  int    `json:"panelCount"`
	FolderID    string `json:"folderId,omitempty"`
}

// dashboardReadIn names one dashboard.
type dashboardReadIn struct {
	DashboardID string `json:"dashboardId"`
}

// dashboardPanel is one answer on the page, as a reader needs to know it: what it asks, of which
// dataset, and how it is drawn. The question is passed through as it is stored.
type dashboardPanel struct {
	ID         string                            `json:"panelId"`
	Title      string                            `json:"title,omitempty"`
	Dataset    string                            `json:"dataset,omitempty"`
	Section    string                            `json:"section,omitempty"`
	Question   json.RawMessage                   `json:"question,omitempty"`
	Prometheus *domain.DashboardPrometheusSource `json:"prometheus,omitempty"`
	Filters    []domain.DashboardPanelFilter     `json:"filters,omitempty"`
	Viz        json.RawMessage                   `json:"viz,omitempty"`
}

// dashboardReadOut is the dashboard itself.
type dashboardReadOut struct {
	DashboardID string                    `json:"dashboardId"`
	Name        string                    `json:"name"`
	Description string                    `json:"description,omitempty"`
	Panels      []dashboardPanel          `json:"panels"`
	Sections    []domain.DashboardSection `json:"sections,omitempty"`
}

// dashboardCreateIn is a name and, optionally, what it is for. The body is empty: a dashboard is
// made to put answers on, and the answers are added by whoever knows what to ask.
type dashboardCreateIn struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	FolderID    string `json:"folderId,omitempty"`
}

// dashboardCreateOut is the address of what was made.
type dashboardCreateOut struct {
	DashboardID string `json:"dashboardId"`
	Name        string `json:"name"`
	Version     int64  `json:"version"`
}

// dashboardToolPage is how many dashboards a run is shown at once: a list in a tool result is read,
// not scrolled.
const dashboardToolPage = 100

// NewDashboardListTool is where a request about dashboards starts.
func NewDashboardListTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_list",
		"List the dashboards this conversation may read: an id to call each one by, what it is "+
			"called, and how many answers are on it. A dashboard is a page of answers arranged for "+
			"reading, not a dataset and not a question.",
		func(ctx context.Context, in dashboardListIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("dashboards are not reachable from this run")
			}
			listed, err := service.List(ctx, rt.Actor, nil, "", in.Page, dashboardToolPage)
			if err != nil {
				return nil, err
			}
			out := make([]dashboardBrief, 0, len(listed.Items))
			for _, one := range listed.Items {
				brief := dashboardBrief{
					ID:          one.ID,
					Name:        one.Name,
					Description: one.Description,
					PanelCount:  one.PanelCount,
				}
				if one.FolderID != nil {
					brief.FolderID = *one.FolderID
				}
				out = append(out, brief)
			}
			result := map[string]any{"dashboards": out}
			if next := platformdb.NextPage(listed.Page, listed.PageSize, listed.Total); next > 0 {
				result["nextPage"] = next
			}
			return result, nil
		})
}

// NewDashboardReadTool opens one: what it is called and what is on it.
func NewDashboardReadTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_read",
		"Read one dashboard: its name, and each answer on it — the dataset it asks, the question it "+
			"asks, and how it is drawn. Read this before describing what a dashboard shows.",
		func(ctx context.Context, in dashboardReadIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("dashboards are not reachable from this run")
			}
			item, err := service.Get(ctx, rt.Actor, strings.TrimSpace(in.DashboardID))
			if err != nil {
				return nil, err
			}
			out := dashboardReadOut{
				DashboardID: item.ID,
				Name:        item.Name,
				Description: item.Description,
				Sections:    item.Body.Sections,
				Panels:      make([]dashboardPanel, 0, len(item.Body.Panels)),
			}
			for _, one := range item.Body.Panels {
				dataset := ""
				if !isTextPanel(&one) {
					dataset = item.Body.DatasetOf(one)
				}
				out.Panels = append(out.Panels, dashboardPanel{
					ID:         one.ID,
					Title:      titleOf(one.Title),
					Dataset:    dataset,
					Section:    one.Section,
					Question:   one.Question,
					Prometheus: one.Prometheus,
					Filters:    one.Filters,
					Viz:        one.Viz,
				})
			}
			return out, nil
		})
}

// NewDashboardCreateTool makes an empty page.
func NewDashboardCreateTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_create",
		"Create a dashboard to put answers on. It starts empty: a dashboard with a panel nobody chose "+
			"is worse than an empty one, because the empty one is honest about being unfinished.",
		func(ctx context.Context, in dashboardCreateIn) (any, error) {
			rt, ok := tooling.RuntimeFrom(ctx)
			if !ok {
				return nil, fmt.Errorf("dashboards are not reachable from this run")
			}
			name := strings.TrimSpace(in.Name)
			if name == "" {
				return nil, fmt.Errorf("a dashboard needs a name")
			}
			created, err := service.Create(ctx, rt.Actor, DashboardInput{
				Name:        name,
				Description: strings.TrimSpace(in.Description),
				GroupID:     groupOf(rt.GroupID),
				FolderID:    folderOf(in.FolderID),
				Body:        domain.DashboardBody{Grid: domain.DashboardGrid{Columns: 12, RowHeight: 32, Gap: 12}},
			})
			if err != nil {
				return nil, err
			}
			return dashboardCreateOut{DashboardID: created.ID, Name: created.Name, Version: created.Version}, nil
		})
}

// titleOf reads a title that is either a string or a map of language to string.
func titleOf(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var plain string
	if err := json.Unmarshal(raw, &plain); err == nil {
		return plain
	}
	var byLanguage map[string]string
	if err := json.Unmarshal(raw, &byLanguage); err == nil {
		return byLanguage["en"]
	}
	return ""
}

func groupOf(id string) *string {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return &id
}

func folderOf(id string) *string {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return &id
}

const dashboardInstructions = `## Dashboards

A dashboard is a page of answers, arranged to be read together — not a dataset and not a question. A data panel asks a structured question of one published dataset. Panels in a group inherit the group dataset and filters. Fixed conditions apply to their own panel. Multi-dataset queries belong in Dataset SQL.

Use ` + "`dashboard_list`" + ` to see what exists and ` + "`dashboard_read`" + ` before saying what one shows: a dashboard's panels are not in the list, since forty dashboards carrying every panel is a list nobody reads.

Use ` + "`dashboard_create`" + ` when asked for a new one. It starts empty, and that is deliberate: the panels are added by whoever decides what the page should answer, which is a person looking at it. Do not invent panels to fill it.`

// DashboardProvider is what this domain contributes to a run.
func DashboardProvider(service *Service) tooling.Provider {
	return tooling.ProviderOf("dashboards", dashboardInstructions,
		NewDashboardListTool(service),
		NewDashboardReadTool(service),
		NewDashboardCreateTool(service),
	)
}
