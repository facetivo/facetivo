package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	datamodule "github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var (
	// A panel id is what a layout, a filter's exception list and a later edit all point at, so it
	// has to survive a round trip through JSON unchanged. Anything readable will do.
	dashboardPanelID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	// A filter id is in the address bar, so it is lower case and short, and it is never reused:
	// a deleted filter's links must stop meaning something rather than mean something else.
	dashboardFilterID = regexp.MustCompile(`^[a-z0-9]{4,16}$`)
)

const (
	dashboardNameLimit        = 120
	dashboardDescriptionLimit = 500
	dashboardPanelsLimit      = 60
	dashboardFiltersLimit     = 12
	dashboardFilterRowsLimit  = 8
	dashboardBodyLimit        = 256 * 1024
	dashboardStatementLimit   = 16 * 1024
	dashboardGridColumns      = 12
	dashboardMaxRows          = 400
	dashboardMaxPanelRows     = 40
)

// DashboardInput is what a page sends on one save. The dashboard's space is decided when it is created
// and never moves: a dashboard that changed owners would lose the readers it had.
type DashboardInput struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	GroupID     *string `json:"groupId"`
	// FolderID is where in the tree the new one lands, or nothing for the top.
	FolderID        *string              `json:"folderId"`
	Body            domain.DashboardBody `json:"body"`
	ExpectedVersion int64                `json:"expectedVersion"`
}

// DashboardService owns the dashboards. It checks the shape of a body and not its meaning: which
// columns exist, whether a panel's statement can be answered and who may ask it are all decided
// where the answer is — running a panel is a permission of its own, and a dashboard is not a way around
// it.
// Service is what a dashboard is: a name, a layout and the conditions it applies. It holds no rows and
// no results — a panel asks its own dataset when it is drawn.
type Service struct {
	repo   *Repo
	spaces GroupSpaces
	// declarations is where a panel's names are turned into a statement: a panel asks by name, and
	// only the side that owns the dataset knows what those names are.
	declarations *datamodule.DatasetService
}

// GroupSpaces is the one question a dashboard asks about a space: is this person in it. A dashboard lives in
// somebody's own list or in a group's, and which one is decided once, when it is created.
type GroupSpaces interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	IsManager(ctx context.Context, groupID, userID string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
}

func New(repo *Repo, spaces GroupSpaces, declarations *datamodule.DatasetService) *Service {
	return &Service{repo: repo, spaces: spaces, declarations: declarations}
}

func (s *Service) List(ctx context.Context, actor *domain.User, page,
	pageSize int, homes ...*string) (DashboardListResult, error) {
	var home *string
	if len(homes) > 0 {
		home = homes[0]
	}
	visible, err := s.spaces.VisibleTo(ctx, actor)
	if err != nil {
		return DashboardListResult{}, err
	}
	return s.repo.ListDashboards(ctx, DashboardListParams{
		UserID: actor.ID, VisibleGroups: visible, GroupID: home, Page: page, PageSize: pageSize,
	})
}

func (s *Service) Get(ctx context.Context, actor *domain.User,
	id string) (*domain.Dashboard, error) {
	visible, err := s.spaces.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.GetDashboard(ctx, id, actor.ID, visible)
	if err != nil {
		return nil, dashboardFailure(err)
	}
	return item, nil
}

func (s *Service) Create(ctx context.Context, actor *domain.User,
	in DashboardInput) (*domain.Dashboard, error) {
	name := strings.TrimSpace(in.Name)
	description := strings.TrimSpace(in.Description)
	fields := map[string]string{}
	checkDashboard(fields, name, description, &in.Body)

	home, err := homeOf(ctx, s.spaces, actor, in.GroupID)
	if err != nil {
		return nil, err
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if err := s.pinPanelDefinitions(ctx, actor, home, &in.Body, nil); err != nil {
		return nil, err
	}

	// The id is the address: a dashboard nobody has to name twice, and a name that can change
	// without breaking a link somebody sent.
	// A dashboard made inside a folder goes there: the folder has to be one the reader can see, and in
	// the same space, for the same reason a folder inside a folder does.
	folderID := trimID(in.FolderID)
	if folderID != nil {
		parent, err := s.repo.FolderFor(ctx, *folderID, actor.ID)
		if err != nil {
			return nil, err
		}
		parentHome := ""
		if parent.GroupID != nil {
			parentHome = *parent.GroupID
		}
		if parentHome != home {
			return nil, httpx.ValidationError(map[string]string{
				"folderId": "A dashboard cannot go into a folder from another space.",
			})
		}
	}
	created, err := s.repo.CreateDashboard(ctx, DashboardWrite{
		OwnerID: actor.ID, GroupID: home, FolderID: folderID,
		Name: name, Description: description, Body: in.Body,
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string,
	in DashboardInput) (*domain.Dashboard, error) {
	visible, err := s.spaces.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.GetDashboard(ctx, id, actor.ID, visible)
	if err != nil {
		return nil, dashboardFailure(err)
	}
	name := strings.TrimSpace(in.Name)
	description := strings.TrimSpace(in.Description)
	fields := map[string]string{}
	checkDashboard(fields, name, description, &in.Body)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	version := in.ExpectedVersion
	if version == 0 {
		version = current.Version
	}
	home := ""
	if current.GroupID != nil {
		home = *current.GroupID
	}
	if err := s.pinPanelDefinitions(ctx, actor, home, &in.Body, current.Body.Panels); err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateDashboard(ctx, current.ID, DashboardWrite{
		OwnerID: current.CreatedBy, GroupID: home, Name: name, Description: description,
		Body: in.Body,
	}, version)
	if err != nil {
		return nil, dashboardFailure(err)
	}
	return item, nil
}

func (s *Service) pinPanelDefinitions(ctx context.Context, actor *domain.User, groupID string, body *domain.DashboardBody, previous []domain.DashboardPanel) error {
	byID := make(map[string]domain.DashboardPanel, len(previous))
	for _, panel := range previous {
		byID[panel.ID] = panel
	}
	for i := range body.Panels {
		panel := &body.Panels[i]
		old := byID[panel.ID]
		if !strings.Contains(panel.SQL, "@") || old.SQL == panel.SQL && old.DomainID == panel.DomainID {
			continue
		}
		pinned, err := s.declarations.PinDataDefinitions(ctx, actor, groupID, panel.DomainID, panel.SQL)
		if err != nil {
			return err
		}
		panel.SQL = pinned
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	visible, err := s.spaces.VisibleTo(ctx, actor)
	if err != nil {
		return err
	}
	current, err := s.repo.GetDashboard(ctx, id, actor.ID, visible)
	if err != nil {
		return dashboardFailure(err)
	}
	// Seeing a board is not owning it: the same rule a page has. The person who made the space can
	// tidy it; a reader who only sees it cannot.
	if current.CreatedBy != actor.ID {
		manager := false
		if current.GroupID != nil {
			var err error
			manager, err = s.spaces.IsManager(ctx, *current.GroupID, actor.ID)
			if err != nil {
				return err
			}
		}
		if !manager {
			return httpx.NewError(http.StatusForbidden, "forbidden",
				"Only the person who made this dashboard, or the person who made its space, can delete it.")
		}
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	return dashboardFailure(s.repo.DeleteDashboard(ctx, current.ID, expectedVersion))
}

// isTextPanel reports whether a panel is the author's own words: it has no dataset to ask and no
// statement to run.
func isTextPanel(panel *domain.DashboardPanel) bool {
	var viz struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(panel.Viz, &viz) == nil && viz.Kind == "text"
}

// checkDashboard is the shape of a body, which is the only part of it this layer can be sure about.
// A layout that says it has two panels in the same place is a page nobody can use; a statement that
// names a dataset that was renamed is a page that says so in the panel, one panel at a time.
func checkDashboard(fields map[string]string, name, description string, body *domain.DashboardBody) {
	// Fold whatever shape the caller sent — a flat list from an old dashboard, or lines — before reading
	// either, so there is one list to check.
	body.Normalize()

	switch {
	case name == "":
		fields["name"] = "A name is required: it is what the dashboard is filed under."
	case len([]rune(name)) > dashboardNameLimit:
		fields["name"] = fmt.Sprintf("Keep the name under %d characters.", dashboardNameLimit)
	}
	if len([]rune(description)) > dashboardDescriptionLimit {
		fields["description"] = fmt.Sprintf("Keep the description under %d characters.",
			dashboardDescriptionLimit)
	}
	if len(body.Panels) > dashboardPanelsLimit {
		fields["body.panels"] = fmt.Sprintf("A dashboard holds at most %d panels.", dashboardPanelsLimit)
	}

	seenSections := map[string]bool{}
	for at := range body.Sections {
		section := &body.Sections[at]
		path := fmt.Sprintf("body.sections[%d]", at)
		if !dashboardPanelID.MatchString(section.ID) {
			fields[path+".id"] = "A section id is 1-32 letters, digits, dashes or underscores."
		} else if seenSections[section.ID] {
			fields[path+".id"] = "Two sections cannot share an id."
		}
		seenSections[section.ID] = true
		if strings.TrimSpace(section.Title) == "" || utf8.RuneCountInString(section.Title) > 120 {
			fields[path+".title"] = "A section needs a name under 120 characters."
		}
		if section.Y != nil && (*section.Y < 0 || *section.Y > dashboardMaxRows) {
			fields[path+".y"] = "A section sits inside the dashboard."
		}
	}
	if len(body.Sections) > 20 {
		fields["body.sections"] = "A dashboard keeps at most 20 sections."
	}

	seenPanels := map[string]bool{}
	for at := range body.Panels {
		panel := &body.Panels[at]
		path := fmt.Sprintf("body.panels[%d]", at)
		if !dashboardPanelID.MatchString(panel.ID) {
			fields[path+".id"] = "A panel id is 1-32 letters, digits, dashes or underscores."
		} else if seenPanels[panel.ID] {
			fields[path+".id"] = "Two panels cannot share an id."
		}
		seenPanels[panel.ID] = true
		if panel.Section != "" && !seenSections[panel.Section] {
			fields[path+".section"] = "A panel belongs to a section that exists."
		}

		switch {
		case panel.W < 1 || panel.W > body.Grid.Columns:
			fields[path+".w"] = fmt.Sprintf("A panel is 1 to %d columns wide.", body.Grid.Columns)
		case panel.X < 0 || panel.X+panel.W > body.Grid.Columns:
			fields[path+".x"] = "A panel sits inside the dashboard."
		}
		switch {
		case panel.H < 1 || panel.H > dashboardMaxPanelRows:
			fields[path+".h"] = fmt.Sprintf("A panel is 1 to %d rows tall.", dashboardMaxPanelRows)
		case panel.Y < 0 || panel.Y > dashboardMaxRows:
			fields[path+".y"] = "A panel sits inside the dashboard."
		}

		// One way or the other: a statement says everything, a dataset needs the question that names
		// what to take from it. Both is two answers in one card, and nothing would say which is drawn.
		// A text panel is neither: it says what its author wrote and asks nothing.
		statement := strings.TrimSpace(panel.SQL)
		if isTextPanel(panel) {
			if statement != "" || panel.Dataset != "" || len(panel.Question) > 0 {
				fields[path] = "A text panel has no dataset and no statement."
			}
			continue
		}
		switch {
		case statement != "" && (panel.Dataset != "" || len(panel.Question) > 0):
			fields[path+".sql"] = "A panel asks one way: a statement, or a dataset with a question."
		case statement == "" && panel.Dataset == "":
			fields[path+".dataset"] = "A panel over a dataset names it."
		case statement == "" && panel.Dataset != "" &&
			(len(panel.Question) == 0 || string(panel.Question) == "null"):
			fields[path+".question"] = "A panel over a dataset asks it a question."
		case statement != "" && len(panel.SQL) > dashboardStatementLimit:
			fields[path+".sql"] = fmt.Sprintf("Keep the statement under %d KB.",
				dashboardStatementLimit/1024)
		}
	}
	// A bar of more than a few lines is a page rather than a bar.
	if len(body.FilterRows) > dashboardFilterRowsLimit {
		fields["body.filterRows"] = fmt.Sprintf("A dashboard keeps its filters on at most %d lines.",
			dashboardFilterRowsLimit)
	}
	flat := make([]domain.DashboardFilter, 0, dashboardFiltersLimit)
	for at, row := range body.FilterRows {
		flat = append(flat, row.Filters...)
		if len(row.Filters) > dashboardFiltersLimit {
			fields[fmt.Sprintf("body.filterRows[%d]", at)] = fmt.Sprintf(
				"A line holds at most %d conditions.", dashboardFiltersLimit)
		}
	}
	if len(flat) > dashboardFiltersLimit {
		fields["body.filters"] = fmt.Sprintf("A dashboard holds at most %d filters.",
			dashboardFiltersLimit)
	}

	seenFilters := map[string]bool{}
	for at := range flat {
		filter := &flat[at]
		path := fmt.Sprintf("body.filters[%d]", at)
		if !dashboardFilterID.MatchString(filter.ID) {
			fields[path+".id"] = "A filter id is 4-16 lower case letters or digits."
		} else if seenFilters[filter.ID] {
			fields[path+".id"] = "Two filters cannot share an id."
		}
		seenFilters[filter.ID] = true
		if strings.TrimSpace(filter.Slot.Field) == "" {
			fields[path+".slot"] = "A filter names the column it narrows."
		}
		if filter.Kind != "date" && filter.Kind != "text" && filter.Kind != "enum" && filter.Kind != "number" {
			fields[path+".kind"] = "A filter collects an `enum`, a `text`, a `number` or a `date`."
		}
		if filter.Kind == "number" {
			switch filter.Op {
			case "", "eq", "ne", "gt", "gte", "lt", "lte", "in", "not_in":
			default:
				fields[path+".op"] = "A number compares with eq, ne, gt, gte, lt, lte, in or not_in."
			}
		}
		switch filter.Op {
		// `range` is what a date filter calls its two ends; the condition itself is written as two
		// comparisons, so the operator here only says which control collected it.
		case "", "in", "not_in", "eq", "ne", "gt", "gte", "lt", "lte", "contains", "not_contains", "like", "not_like", "range":
		default:
			fields[path+".op"] = "A filter compares with `in`, `not_in`, `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `contains`, `not_contains`, `like`, `not_like` or `range`."
		}
	}

	seen := make(map[string]bool, len(body.Panels))
	for _, panel := range body.Panels {
		seen[panel.ID] = true
	}

	// A link that points at a panel or a filter this dashboard does not have is a click that does
	// nothing — worse than no link, because the dashboard looks wired.
	for at := range body.Links {
		link := &body.Links[at]
		path := fmt.Sprintf("body.links[%d]", at)
		if !seen[link.From.Panel] {
			fields[path+".from.panel"] = "A link comes out of a panel on this dashboard."
		}
		if !seenFilters[link.To.Filter] {
			fields[path+".to.filter"] = "A link sets a filter on this dashboard."
		}
		if strings.TrimSpace(link.From.Field) == "" {
			fields[path+".from.field"] = "A link names the column a click was made in."
		}
	}

	// A palette is named, not described: an unknown name would draw in colours nobody defined.
	if body.Theme != nil && body.Theme.Palette != "" && !domain.DashboardPalettes[body.Theme.Palette] {
		fields["body.theme.palette"] = "A board's palette is `default`, `warm`, `cool` or `mono`."
	}

	body.Normalize()
	if payload, err := json.Marshal(body); err != nil {
		fields["body"] = "The layout could not be written."
	} else if len(payload) > dashboardBodyLimit {
		fields["body"] = fmt.Sprintf("Keep the layout under %d KB.", dashboardBodyLimit/1024)
	}
}

func dashboardFailure(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, httpx.ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, httpx.ErrConflict):
		return httpx.ErrConflict
	default:
		return err
	}
}

// homeOf resolves the space a new dashboard goes into: the group's, if one was named and the author is
// in it; otherwise the author's own. A group somebody is not in is not found rather than forbidden —
// whether it exists is not theirs to know.
func homeOf(ctx context.Context, spaces GroupSpaces, actor *domain.User,
	groupID *string) (string, error) {
	if groupID == nil || strings.TrimSpace(*groupID) == "" {
		return "", nil
	}
	home := strings.TrimSpace(*groupID)
	seen, err := spaces.CanSee(ctx, home, actor.ID)
	if err != nil {
		return "", err
	}
	if !seen {
		return "", httpx.ErrNotFound
	}
	return home, nil
}

// FolderInput is a folder as a caller describes it: a name, where it goes, and which space it is in.
type FolderInput struct {
	Name     string  `json:"name"`
	ParentID *string `json:"parentId,omitempty"`
	GroupID  *string `json:"groupId,omitempty"`
}

// Folders is every folder the reader may see, and how many there are. The tree is not built here: the
// page has the dashboards too, and a tree built in two places is a tree that disagrees with itself.
func (s *Service) Folders(ctx context.Context, actor *domain.User, home *string) (FolderListResult, error) {
	return s.repo.ListFolders(ctx, actor.ID, home)
}

func (s *Service) CreateFolder(ctx context.Context, actor *domain.User,
	in FolderInput) (*domain.DashboardFolder, error) {
	name, fields := cleanName(in.Name, "name", 120)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	home, err := homeOf(ctx, s.spaces, actor, in.GroupID)
	if err != nil {
		return nil, err
	}
	// A folder can only go inside a folder the reader can see, and inside the same space: a personal
	// folder holding a group's folder would be a door between two access rules.
	if in.ParentID != nil && *in.ParentID != "" {
		parent, err := s.repo.FolderFor(ctx, *in.ParentID, actor.ID)
		if err != nil {
			return nil, err
		}
		parentHome := ""
		if parent.GroupID != nil {
			parentHome = *parent.GroupID
		}
		if parentHome != home {
			return nil, httpx.ValidationError(map[string]string{
				"parentId": "A folder cannot hold one from another space.",
			})
		}
	}
	return s.repo.CreateFolder(ctx, FolderWrite{
		Name: name, ParentID: trimID(in.ParentID), GroupID: home, OwnerID: actor.ID,
	})
}

func (s *Service) RenameFolder(ctx context.Context, actor *domain.User, id string,
	in FolderInput) (*domain.DashboardFolder, error) {
	name, fields := cleanName(in.Name, "name", 120)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if _, err := s.repo.FolderFor(ctx, id, actor.ID); err != nil {
		return nil, err
	}
	return s.repo.RenameFolder(ctx, id, name)
}

// DeleteFolder drops the folder. What was in it comes back to the top rather than going with it: the
// cascade in the schema removes nested folders, and `dashboards.folder_id` is set to null.
func (s *Service) DeleteFolder(ctx context.Context, actor *domain.User, id string) error {
	if _, err := s.repo.FolderFor(ctx, id, actor.ID); err != nil {
		return err
	}
	return s.repo.DeleteFolder(ctx, id)
}

// Move puts a dashboard in a folder, or at the top when there is none. The dashboard's body is
// untouched: where a thing sits is not part of what it is.
func (s *Service) Move(ctx context.Context, actor *domain.User, id string,
	folderID *string) (*domain.Dashboard, error) {
	visible, err := s.spaces.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.GetDashboard(ctx, id, actor.ID, visible)
	if err != nil {
		return nil, err
	}
	folderID = trimID(folderID)
	if folderID != nil {
		folder, err := s.repo.FolderFor(ctx, *folderID, actor.ID)
		if err != nil {
			return nil, err
		}
		if !sameHome(current.GroupID, folder.GroupID) {
			return nil, httpx.ValidationError(map[string]string{
				"folderId": "A dashboard cannot go into a folder from another space.",
			})
		}
	}
	if err := s.repo.MoveDashboard(ctx, id, trimID(folderID)); err != nil {
		return nil, err
	}
	return s.repo.GetDashboard(ctx, id, actor.ID, visible)
}

func sameHome(a, b *string) bool {
	left, right := "", ""
	if a != nil {
		left = strings.TrimSpace(*a)
	}
	if b != nil {
		right = strings.TrimSpace(*b)
	}
	return left == right
}

func trimID(id *string) *string {
	if id == nil {
		return nil
	}
	clean := strings.TrimSpace(*id)
	if clean == "" {
		return nil
	}
	return &clean
}

func cleanName(raw, field string, limit int) (string, map[string]string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", map[string]string{field: "A name is required."}
	}
	if utf8.RuneCountInString(name) > limit {
		return "", map[string]string{field: fmt.Sprintf("Keep it under %d characters.", limit)}
	}
	return name, nil
}
