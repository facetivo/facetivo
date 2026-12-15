package domain

import (
	"encoding/json"
	"time"
)

// Dashboard is an arrangement of answers: the statement each panel runs, how it is drawn, and where
// it sits on a grid. It holds no rows and no results — a panel is a statement, and running it is the
// reader's permission, not the dashboard's.
type Dashboard struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// GroupID is context, not access: null is somebody's own dashboard, and a group's dashboard is the team
	// space — the same idea `documents` and `presets` use rather than a third one invented here.
	GroupID *string `json:"groupId"`
	// FolderID is the folder it sits in, or nothing for one at the top.
	FolderID  *string       `json:"folderId,omitempty"`
	Body      DashboardBody `json:"body"`
	Version   int64         `json:"version"`
	Published bool          `json:"published"`
	CanEdit   bool          `json:"canEdit"`
	CreatedBy string        `json:"createdBy"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

// DashboardDraft is the shared editable copy. BaseVersion identifies the dashboard it was based
// on and Version identifies the exact draft that may be replaced or published.
type DashboardDraft struct {
	DashboardID string        `json:"dashboardId"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Body        DashboardBody `json:"body"`
	Version     int64         `json:"version"`
	BaseVersion int64         `json:"baseVersion"`
	UpdatedAt   time.Time     `json:"updatedAt"`
}

// DashboardBody stores a board's layout and dataset-backed chart definitions.
type DashboardBody struct {
	Grid     DashboardGrid      `json:"grid"`
	Panels   []DashboardPanel   `json:"panels"`
	Sections []DashboardSection `json:"sections,omitempty"`
	Theme    *DashboardTheme    `json:"theme,omitempty"`
}

// DashboardSection is a panel group. Its data panels inherit its dataset and filters.
type DashboardSection struct {
	ID                string              `json:"id"`
	Title             string              `json:"title"`
	Dataset           string              `json:"dataset"`
	Filters           []DashboardFilter   `json:"filters,omitempty"`
	DefinitionFilters []DataDefinitionRef `json:"definitionFilters,omitempty"`
	Collapsed         bool                `json:"collapsed,omitempty"`
	// Y fixes the group's position independently of the panels inside it.
	Y *int `json:"y,omitempty"`
}

// DatasetOf resolves the one published dataset a data panel uses.
func (b DashboardBody) DatasetOf(panel DashboardPanel) string {
	if panel.Section == "" {
		return panel.Dataset
	}
	for _, section := range b.Sections {
		if section.ID == panel.Section {
			return section.Dataset
		}
	}
	return ""
}

// DashboardTheme is the palette a board draws its series in. Light and dark are not part of it:
// those are the reader's, and a board that overrode them would be unreadable to half its readers.
type DashboardTheme struct {
	Palette string `json:"palette,omitempty"`
}

// DashboardPalettes are the palettes a board may name. Each is defined once, in the workbench's
// stylesheet, for both the light and the dark page.
var DashboardPalettes = map[string]bool{"default": true, "warm": true, "cool": true, "mono": true}

// DashboardGrid is what the panels were laid out against. It is stored rather than assumed: a dashboard
// keeps its shape only if it says which grid that shape was measured on.
type DashboardGrid struct {
	Columns   int `json:"columns"`
	RowHeight int `json:"rowHeight"`
	Gap       int `json:"gap"`
}

// DashboardPanel holds a dataset chart, a Prometheus time series, or text.
type DashboardPanel struct {
	ID         string                     `json:"id"`
	X          int                        `json:"x"`
	Y          int                        `json:"y"`
	W          int                        `json:"w"`
	H          int                        `json:"h"`
	Dataset    string                     `json:"dataset,omitempty"`
	Question   json.RawMessage            `json:"question,omitempty"`
	Prometheus *DashboardPrometheusSource `json:"prometheus,omitempty"`
	// Section is the collapsible row this panel belongs to; empty is ungrouped.
	Section string          `json:"section,omitempty"`
	Viz     json.RawMessage `json:"viz"`
	Title   json.RawMessage `json:"title,omitempty"`
	// Labels are the names over the answer's columns, in the reader's language. They are keyed by the
	// name the answer carries the column under.
	Labels        json.RawMessage `json:"labels,omitempty"`
	DefaultLocale string          `json:"defaultLocale,omitempty"`
	// Format is how this panel writes its numbers down: unit, scale and decimals. It belongs to the
	// panel rather than to the column because the same figure is read at a different size in a
	// summary and in a detail list — unlike a column's time zone, which is a fact about the data.
	Format json.RawMessage `json:"format,omitempty"`
	// Filters narrow this panel in addition to any group filters.
	Filters []DashboardPanelFilter `json:"filters,omitempty"`
	// TimeZone is available on standalone panels.
	TimeZone string `json:"timezone,omitempty"`
}

// DashboardPrometheusSource queries one connection with a shared time window.
type DashboardPrometheusSource struct {
	ConnectionID string `json:"connectionId"`
	// Expression reads the single-query beta format. New saves use Queries.
	Expression   string                     `json:"expression,omitempty"`
	Queries      []DashboardPrometheusQuery `json:"queries,omitempty"`
	RangeSeconds int                        `json:"rangeSeconds"`
	StepSeconds  int                        `json:"stepSeconds,omitempty"`
	Mode         string                     `json:"mode,omitempty"`
}

type DashboardPrometheusQuery struct {
	ID         string `json:"id"`
	Expression string `json:"expression"`
	Legend     string `json:"legend,omitempty"`
}

func (source DashboardPrometheusSource) Normalized() DashboardPrometheusSource {
	if len(source.Queries) == 0 && source.Expression != "" {
		source.Queries = []DashboardPrometheusQuery{{ID: "A", Expression: source.Expression}}
		source.Expression = ""
	}
	if source.Mode == "" {
		source.Mode = "range"
	}
	return source
}

// DashboardPanelFilter narrows a query on a column of its selected dataset.
type DashboardPanelFilter struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// DashboardFilter defines a condition on a field of the group's dataset.
// Current values live in the dashboard URL.
type DashboardFilter struct {
	ID   string          `json:"id"`
	Name json.RawMessage `json:"name,omitempty"`
	Slot DashboardSlot   `json:"slot"`
	// Kind selects a date, text, number or enum control. Date inputs follow the field's precision.
	Kind string `json:"kind"`
	// Op is how it compares. Empty is the kind's own default, so a filter written before this
	// existed still means what it meant.
	Op string `json:"op,omitempty"`
	// Weekdays restricts a date control to ISO weekdays, Monday (1) through Sunday (7).
	Weekdays []string `json:"weekdays,omitempty"`
	// Default is the value the dashboard opens with when the address carries none. A rule rather than a
	// value — `last7d` is resolved when it is used, so a dashboard opened next month still means a week.
	Default json.RawMessage `json:"default,omitempty"`
}

// DashboardSlot identifies the dataset field the filter narrows.
type DashboardSlot struct {
	Field string `json:"field"`
}

// DashboardSummary is what a list says about a dashboard: enough to choose one, and nothing that only
// opening it can answer. The body is absent because forty dashboards carrying every panel of each is a
// list nobody reads.
type DashboardSummary struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	GroupID     *string   `json:"groupId"`
	PanelCount  int       `json:"panelCount"`
	Version     int64     `json:"version"`
	Published   bool      `json:"published"`
	CreatedBy   string    `json:"createdBy"`
	UpdatedAt   time.Time `json:"updatedAt"`
	// FolderID is where in the tree it sits, or nothing for one at the top.
	FolderID *string `json:"folderId,omitempty"`
}

// Normalize fills the grid a body that predates one would not have, and makes the two lists real
// slices so a reader never has to ask whether nil means "none" or "not read". It is idempotent.
func (b *DashboardBody) Normalize() {
	if b.Grid.Columns == 0 {
		b.Grid.Columns = 12
	}
	if b.Grid.RowHeight == 0 {
		b.Grid.RowHeight = 32
	}
	if b.Grid.Gap == 0 {
		b.Grid.Gap = 12
	}
	if b.Panels == nil {
		b.Panels = []DashboardPanel{}
	}

}

// DashboardFolder is a place to put dashboards, and other folders. It holds nothing else: a dashboard
// points at a folder, a folder never contains a dashboard's body.
type DashboardFolder struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ParentID  *string   `json:"parentId,omitempty"`
	GroupID   *string   `json:"groupId,omitempty"`
	CreatedBy string    `json:"createdBy"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
