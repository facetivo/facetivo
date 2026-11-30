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
	CreatedBy string        `json:"createdBy"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

// DashboardBody is everything a dashboard says that is not its name. It is stored whole, so the only
// thing that has to be true of it is that it is one object with the three parts a page reads.
type DashboardBody struct {
	Grid     DashboardGrid      `json:"grid"`
	Panels   []DashboardPanel   `json:"panels"`
	Sections []DashboardSection `json:"sections,omitempty"`
	// FilterRows are the lines of the filter bar, in order. The lines are the structure, not a
	// property of each condition: a bar somebody arranged is two of these together and that one on
	// its own line, and storing that as "row: 1" on each condition would describe the same layout
	// twice and let the two descriptions disagree.
	FilterRows []DashboardFilterRow `json:"filterRows"`
	Links      []DashboardLink      `json:"links"`
	// Filters is the flat list dashboards were saved with before lines existed. It is read once and
	// folded into one line, then never written.
	Filters []DashboardFilter `json:"filters,omitempty"`
	// Theme is how the board colours its series: a named palette, nothing else. It is a page's
	// decision rather than a panel's, because two cards that disagree about what blue means are two
	// pages pretending to be one. Absent is the platform's own palette.
	Theme *DashboardTheme `json:"theme,omitempty"`
}

// DashboardSection is a named, collapsible row of panels. Membership lives on the panel, so a panel
// moved into a group is still the same panel with the same layout inside it.
type DashboardSection struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Collapsed bool   `json:"collapsed,omitempty"`
	// Y is where the section sits. It is fixed when its first panel arrives, so adding a panel
	// later does not move the whole group around the board.
	Y *int `json:"y,omitempty"`
}

// DashboardTheme is the palette a board draws its series in. Light and dark are not part of it:
// those are the reader's, and a board that overrode them would be unreadable to half its readers.
type DashboardTheme struct {
	Palette string `json:"palette,omitempty"`
}

// DashboardPalettes are the palettes a board may name. Each is defined once, in the workbench's
// stylesheet, for both the light and the dark page.
var DashboardPalettes = map[string]bool{"default": true, "warm": true, "cool": true, "mono": true}

// DashboardLink is one click, wired: a value picked out of a panel sets a filter on the dashboard.
//
// The value travels as the filter's value rather than as a second kind of state, which is what
// keeps a dashboard's state in one place — the address — and a link somebody followed sendable.
type DashboardLink struct {
	From DashboardLinkFrom `json:"from"`
	To   DashboardLinkTo   `json:"to"`
}

// DashboardLinkFrom is the panel and the column a click comes out of.
type DashboardLinkFrom struct {
	Panel string `json:"panel"`
	Field string `json:"field"`
}

// DashboardLinkTo is the filter the click sets.
type DashboardLinkTo struct {
	Filter string `json:"filter"`
}

// DashboardGrid is what the panels were laid out against. It is stored rather than assumed: a dashboard
// keeps its shape only if it says which grid that shape was measured on.
type DashboardGrid struct {
	Columns   int `json:"columns"`
	RowHeight int `json:"rowHeight"`
	Gap       int `json:"gap"`
}

// DashboardPanel is one answer on the dashboard: where it sits, what it asks, and how it is drawn.
//
// A panel asks one of two ways, and the difference is where its meaning comes from:
//
//   - a **dataset**: the semantic layer's own declaration decides which columns exist, what they may
//     be used for and what they are called. `Question` is the tree the panel's fields and measures
//     compile to, and `Dataset`/`As` name its root.
//   - a **statement**: SQL written by whoever is asking, still compiled and checked against every
//     dataset it names. Nothing is declared for it, so nothing but the statement says what it is.
//
// Exactly one of the two is set. A panel that carried both would be two answers in one card, and a
// reader would have no way to tell which one is drawn.
type DashboardPanel struct {
	ID string `json:"id"`
	X  int    `json:"x"`
	Y  int    `json:"y"`
	W  int    `json:"w"`
	H  int    `json:"h"`
	// Dataset is the root the question is asked of. It is separate from the question for the reason
	// a fence is: the root is the panel's identity, and a `from` inside the question would be a
	// second opinion about which dataset this panel is about.
	Dataset  string          `json:"dataset,omitempty"`
	Question json.RawMessage `json:"question,omitempty"`
	// As names the panel's own source when the question joins one — the alias a join's expressions
	// point at. Empty when the panel joins nothing, which is most of them.
	As string `json:"as,omitempty"`
	// SQL is a statement this panel runs instead of a declared dataset's question. Several datasets
	// on one panel is an ordinary statement rather than a special kind of panel.
	SQL      string `json:"sql,omitempty"`
	DomainID string `json:"domainId,omitempty"`
	// Section is the collapsible row this panel belongs to; empty is ungrouped.
	Section string          `json:"section,omitempty"`
	Viz     json.RawMessage `json:"viz"`
	Title   json.RawMessage `json:"title,omitempty"`
	// Labels are the names over the answer's columns, in the reader's language. They are keyed by the
	// name the answer carries the column under.
	Labels json.RawMessage `json:"labels,omitempty"`
	// Format is how this panel writes its numbers down: unit, scale and decimals. It belongs to the
	// panel rather than to the column because the same figure is read at a different size in a
	// summary and in a detail list — unlike a column's time zone, which is a fact about the data.
	Format json.RawMessage `json:"format,omitempty"`
	// Filters are part of what this panel asks — a panel about one country is a panel, not a dashboard
	// with a filter somebody might change. A dashboard filter narrows further; both apply.
	Filters []DashboardPanelFilter `json:"filters,omitempty"`
	// TimeZone is the IANA zone the whole panel is read in. Dimension buckets and the constants
	// of time filters are both interpreted here; a column declares what it stores, and this says
	// what the reader means. Empty keeps every column in its own zone.
	TimeZone string `json:"timezone,omitempty"`
}

// DashboardPanelFilter is one condition a panel carries itself.
//
// Field is a column the statement can see, optionally qualified by the name its source is written
// under (`o.region`) — the same spelling an expression in the statement would use, because a panel
// that reads two sources has two `region`s and only one of them is what this condition means.
type DashboardPanelFilter struct {
	Field  string   `json:"field"`
	Op     string   `json:"op"`
	Values []string `json:"values"`
}

// DashboardFilterRow is one line of the filter bar. A line may be empty: adding one is a layout
// decision the author made, and it has to survive a save rather than disappearing.
type DashboardFilterRow struct {
	Filters []DashboardFilter `json:"filters"`
}

// DashboardFilter is one slot of the dashboard's state: a column it may narrow, and the control that
// does the narrowing. The value is not here — it lives in the address, so a dashboard with its filters
// set is a link somebody can send.
type DashboardFilter struct {
	ID   string          `json:"id"`
	Name json.RawMessage `json:"name"`
	Slot DashboardSlot   `json:"slot"`
	// Kind is `date`, `text` or `enum`: what the control collects, and therefore what a condition made
	// from it compares.
	Kind string `json:"kind"`
	// Op is how it compares. Empty is the kind's own default, so a filter written before this
	// existed still means what it meant.
	Op string `json:"op,omitempty"`
	// Default is the value the dashboard opens with when the address carries none. A rule rather than a
	// value — `last7d` is resolved when it is used, so a dashboard opened next month still means a week.
	Default json.RawMessage `json:"default,omitempty"`
	// Muted is the panels this filter deliberately leaves alone. An exception list rather than a
	// permission list: a panel responds because its statement reads the column, not because it opted
	// in.
	Muted []string `json:"muted,omitempty"`
}

// DashboardSlot is where a filter plugs in: a column of the datasets a panel reads, which is also
// the only thing a filter can narrow by.
//
// It does not name a dataset. A dashboard filter is one question about one column — "which region" —
// and a panel that reads two datasets joined on that region is exactly the panel it should reach.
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
	// Dashboards saved before the bar had lines carry one flat list; it becomes the first line, and the
	// flat field is dropped so the two cannot disagree later.
	if len(b.FilterRows) == 0 && len(b.Filters) > 0 {
		b.FilterRows = []DashboardFilterRow{{Filters: b.Filters}}
	}
	b.Filters = nil
	if b.FilterRows == nil {
		b.FilterRows = []DashboardFilterRow{}
	}
	if b.Links == nil {
		b.Links = []DashboardLink{}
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
