package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	datamodule "github.com/facetivo/facetivo/server/internal/business/data"
	"github.com/facetivo/facetivo/server/internal/business/promquery"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/sqlparse"
)

var (
	// Panel and group IDs remain stable across layout edits.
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
	dashboardBodyLimit        = 256 * 1024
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

// Service manages dashboard layout, groups and chart definitions. Data queries use the
// dataset service and the reader's workspace access.
type Service struct {
	repo   *Repo
	spaces GroupSpaces
	// declarations is where a panel's names are turned into a statement: a panel asks by name, and
	// only the side that owns the dataset knows what those names are.
	declarations *datamodule.DatasetService
	prometheus   *promquery.Service
}

type GroupSpaces interface {
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	IsManager(ctx context.Context, groupID, userID string) (bool, error)
}

func New(repo *Repo, spaces GroupSpaces, declarations *datamodule.DatasetService, prometheus *promquery.Service) *Service {
	return &Service{repo: repo, spaces: spaces, declarations: declarations, prometheus: prometheus}
}

func (s *Service) List(ctx context.Context, actor *domain.User, home *string, query string, page, pageSize int) (DashboardListResult, error) {
	if actor == nil {
		return DashboardListResult{}, httpx.ErrForbidden
	}
	return s.repo.ListDashboards(ctx, DashboardListParams{
		UserID: actor.ID, GroupID: home, Query: strings.TrimSpace(query), Page: page, PageSize: pageSize,
	})
}

func (s *Service) Get(ctx context.Context, actor *domain.User,
	id string) (*domain.Dashboard, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	item, err := s.repo.GetDashboard(ctx, id, actor.ID)
	if err != nil {
		return nil, dashboardFailure(err)
	}
	return item, nil
}

func (s *Service) Create(ctx context.Context, actor *domain.User,
	in DashboardInput) (*domain.Dashboard, error) {
	write, err := s.prepareDashboardCreate(ctx, actor, in)
	if err != nil {
		return nil, err
	}
	return s.repo.CreateDashboard(ctx, write)
}

func (s *Service) prepareDashboardCreate(ctx context.Context, actor *domain.User,
	in DashboardInput) (DashboardWrite, error) {
	name := strings.TrimSpace(in.Name)
	description := strings.TrimSpace(in.Description)
	fields := map[string]string{}
	checkDashboard(fields, name, description, &in.Body)

	home, err := homeOf(ctx, s.spaces, actor, in.GroupID)
	if err != nil {
		return DashboardWrite{}, err
	}
	if len(fields) > 0 {
		return DashboardWrite{}, httpx.ValidationError(fields)
	}
	if err := s.checkDashboardSources(ctx, actor, home, &in.Body, &domain.DashboardBody{}); err != nil {
		return DashboardWrite{}, err
	}

	// The id is the address: a dashboard nobody has to name twice, and a name that can change
	// without breaking a link somebody sent.
	// A dashboard made inside a folder goes there: the folder has to be one the reader can see, and in
	// the same space, for the same reason a folder inside a folder does.
	folderID := trimID(in.FolderID)
	if folderID != nil {
		parent, err := s.repo.FolderFor(ctx, *folderID, actor.ID)
		if err != nil {
			return DashboardWrite{}, err
		}
		parentHome := ""
		if parent.GroupID != nil {
			parentHome = *parent.GroupID
		}
		if parentHome != home {
			return DashboardWrite{}, httpx.ValidationError(map[string]string{
				"folderId": "A dashboard cannot go into a folder from another space.",
			})
		}
	}
	return DashboardWrite{
		OwnerID: actor.ID, GroupID: home, FolderID: folderID,
		Name: name, Description: description, Body: in.Body,
	}, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string,
	in DashboardInput) (*domain.Dashboard, error) {
	current, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !current.Published {
		return nil, httpx.NewError(http.StatusConflict, "dashboard_unpublished", "Publish this dashboard from its draft.")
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
	if err := s.checkDashboardSources(ctx, actor, home, &in.Body, &current.Body); err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateDashboard(ctx, current.ID, actor.ID, DashboardWrite{
		OwnerID: current.CreatedBy, GroupID: home, Name: name, Description: description,
		Body: in.Body,
	}, version)
	if err != nil {
		return nil, dashboardFailure(err)
	}
	return item, nil
}

// checkDashboardSources checks newly selected datasets and changed filter definitions using the
// dashboard's workspace grants. Named definitions follow the current revision,
// including when an unchanged draft is published after the metric changed.
func (s *Service) checkDashboardSources(ctx context.Context, actor *domain.User, groupID string, body, previous *domain.DashboardBody) error {
	ctx = datamodule.WithDataDefinitionSnapshot(ctx)
	loaded := make(map[string]*domain.Dataset)
	datasetOf := func(slug string) (*domain.Dataset, error) {
		if decl, ok := loaded[slug]; ok {
			return decl, nil
		}
		decl, err := s.declarations.Describe(ctx, actor, slug, groupID)
		if err != nil {
			return nil, err
		}
		loaded[slug] = decl
		return decl, nil
	}
	oldSections := make(map[string]domain.DashboardSection)
	for _, section := range previous.Sections {
		oldSections[section.ID] = section
	}
	fields := map[string]string{}
	for i, section := range body.Sections {
		old := oldSections[section.ID]
		if len(section.DefinitionFilters) == 0 && old.Dataset == section.Dataset && reflect.DeepEqual(old.Filters, section.Filters) {
			continue
		}
		decl, err := datasetOf(section.Dataset)
		if err != nil {
			return err
		}
		if len(section.DefinitionFilters) != 0 {
			var question domain.Question
			addDefinitionFilters(&question, section.DefinitionFilters)
			if err := s.declarations.ValidateDashboardDefinitions(ctx, actor, groupID, decl, question); err != nil {
				return err
			}
		}
		for j, filter := range section.Filters {
			col, expr, ok := filterableField(decl, filter.Slot.Field)
			path := fmt.Sprintf("body.sections[%d].filters[%d]", i, j)
			if !ok || expr.Kind != domain.ExprColumn {
				fields[path+".slot"] = "Select a filterable field from the group's dataset."
				continue
			}
			switch filter.Kind {
			case "date":
				ok = col.DataType == "time" || panelCalendarField(col)
				if len(filter.Weekdays) > 0 {
					ok = supportsWeekdays(decl, col)
				}
			case "number":
				ok = col.DataType == "number" && !col.Temporal
			case "enum":
				ok = col.Dimension && (col.DataType == "text" || col.DataType == "boolean") && !col.Temporal
			case "text":
				ok = col.DataType == "text" && !col.Temporal
			}
			if !ok {
				fields[path+".kind"] = "Choose a filter control compatible with this field."
			}
		}
	}
	oldPanels := make(map[string]domain.DashboardPanel)
	for _, panel := range previous.Panels {
		oldPanels[panel.ID] = panel
	}
	for i, panel := range body.Panels {
		if source := panel.Prometheus; source != nil {
			old := oldPanels[panel.ID].Prometheus
			if old == nil || !reflect.DeepEqual(source.Normalized(), old.Normalized()) {
				if err := s.prometheus.RequireConnection(ctx, actor, groupID, source.ConnectionID); err != nil {
					if !errors.Is(err, httpx.ErrNotFound) && !errors.Is(err, httpx.ErrForbidden) {
						return err
					}
					fieldsKey := fmt.Sprintf("body.panels[%d].prometheus.connectionId", i)
					fields[fieldsKey] = "Select a Prometheus connection available in this workspace."
				}
			}
			continue
		}
		if isTextPanel(&panel) {
			continue
		}
		dataset := body.DatasetOf(panel)
		old := oldPanels[panel.ID]
		question, _ := readPanelQuestion(panel.Question)
		if question.usesDefinitions() {
			decl, err := datasetOf(dataset)
			if err != nil {
				return err
			}
			addDefinitionFilters(&question.Question, groupDefinitions(body, panel.Section), question.DefinitionFilters)
			if err := s.declarations.ValidateDashboardDefinitions(ctx, actor, groupID, decl, question.Question); err != nil {
				var failure *httpx.Error
				if errors.As(err, &failure) && failure.Details != nil {
					annotated := *failure
					annotated.Message = fmt.Sprintf("Panel %q. %s", panel.ID, failure.Message)
					if details, ok := failure.Details.(map[string]any); ok {
						annotated.Details = map[string]any{"panelId": panel.ID, "violations": details["violations"]}
					}
					return &annotated
				}
				return err
			}
		}
		oldQuestion, _ := readPanelQuestion(old.Question)
		if dataset == previous.DatasetOf(old) && reflect.DeepEqual(old.Filters, panel.Filters) &&
			slices.Equal(oldQuestion.ExpandArrays, question.ExpandArrays) {
			continue
		}
		decl, err := datasetOf(dataset)
		if err != nil {
			return err
		}
		arrays, _, err := panelArraySources(decl, question.ExpandArrays)
		if err != nil {
			fields[fmt.Sprintf("body.panels[%d].question.expandArrays", i)] = err.Error()
			continue
		}
		for j, filter := range panel.Filters {
			if _, _, ok := panelFilterField(decl, filter.Field, filter.Op, arrays); !ok {
				fields[fmt.Sprintf("body.panels[%d].filters[%d].field", i, j)] = "Select a filterable field from the panel's dataset."
			}
		}
	}
	if len(fields) != 0 {
		return httpx.ValidationError(fields)
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	// Deletion belongs to the creator of the board or its workspace.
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

// checkDashboard validates layout and query definitions before writing a board.
func checkDashboard(fields map[string]string, name, description string, body *domain.DashboardBody) {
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

	if body.Grid.Columns < 1 || body.Grid.Columns > 12 || body.Grid.RowHeight < 16 || body.Grid.RowHeight > 120 ||
		body.Grid.Gap < 0 || body.Grid.Gap > 48 {
		fields["body.grid"] = "Choose valid dashboard grid dimensions."
	}

	seenSections := map[string]bool{}
	seenFilters := map[string]bool{}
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
		section.Dataset = strings.TrimSpace(section.Dataset)
		if section.Dataset == "" {
			fields[path+".dataset"] = "Select a dataset for this panel group."
		}
		seenConditions := map[string]bool{}
		for i := range section.DefinitionFilters {
			ref := &section.DefinitionFilters[i]
			if !sqlparse.ValidDataDefinitionName(ref.Name) || seenConditions[ref.Name] {
				fields[fmt.Sprintf("%s.definitionFilters[%d]", path, i)] = "Choose a distinct condition from the group's dataset."
			}
			seenConditions[ref.Name] = true
			ref.LegacyVersion = 0
		}
		if len(section.Filters) > dashboardFiltersLimit {
			fields[path+".filters"] = fmt.Sprintf("A panel group holds at most %d filters.", dashboardFiltersLimit)
		}
		for i, filter := range section.Filters {
			checkGroupFilter(fields, fmt.Sprintf("%s.filters[%d]", path, i), filter, seenFilters)
		}
		if section.Y != nil && (*section.Y < 0 || *section.Y > dashboardMaxRows) {
			fields[path+".y"] = "A section sits inside the dashboard."
		}
	}
	if len(body.Sections) > 20 {
		fields["body.sections"] = "A dashboard keeps at most 20 sections."
	}

	seenPanels := map[string]bool{}
	placed := make(map[string][]domain.DashboardPanel)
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

		for _, other := range placed[panel.Section] {
			if panel.X < other.X+other.W && other.X < panel.X+panel.W &&
				panel.Y < other.Y+other.H && other.Y < panel.Y+panel.H {
				fields[path+".placement"] = "Panels in the same grid must fit without overlap."
				break
			}
		}
		placed[panel.Section] = append(placed[panel.Section], *panel)

		panel.Dataset = strings.TrimSpace(panel.Dataset)
		if source := panel.Prometheus; source != nil {
			var viz struct {
				Kind string `json:"kind"`
			}
			if panel.Section != "" || panel.Dataset != "" || len(panel.Question) != 0 || len(panel.Filters) != 0 ||
				panel.TimeZone != "" || json.Unmarshal(panel.Viz, &viz) != nil ||
				!slices.Contains([]string{"line", "bar", "area", "table"}, viz.Kind) {
				fields[path] = "A Prometheus panel is a standalone line, area, bar, or table chart."
			}
			if parsed, err := uuid.Parse(source.ConnectionID); err != nil {
				fields[path+".prometheus.connectionId"] = "Select a Prometheus connection."
			} else {
				source.ConnectionID = parsed.String()
			}
			// Canonicalize the beta format when the board is saved.
			if source.Expression != "" && source.Queries != nil {
				fields[path+".prometheus.queries"] = "Use one query representation."
			}
			*source = source.Normalized()
			if source.RangeSeconds < 60 || source.RangeSeconds > 31*86400 ||
				source.StepSeconds < 0 || source.StepSeconds > 31*86400 ||
				(source.Mode != "range" && source.Mode != "instant") || (source.Mode == "instant" && viz.Kind != "table") {
				fields[path+".prometheus"] = "Select a valid query type, time range and step."
			}
			if len(source.Queries) == 0 || len(source.Queries) > 16 {
				fields[path+".prometheus.queries"] = "Add between one and sixteen queries."
			}
			seen := map[string]bool{}
			for i := range source.Queries {
				query := &source.Queries[i]
				query.Expression = strings.TrimSpace(query.Expression)
				query.Legend = strings.TrimSpace(query.Legend)
				if len(query.ID) != 1 || query.ID[0] < 'A' || query.ID[0] > 'Z' || seen[query.ID] ||
					!promquery.ValidExpression(query.Expression) || len(query.Legend) > 256 {
					fields[fmt.Sprintf("%s.prometheus.queries[%d]", path, i)] = "Enter a valid query ID, PromQL expression and legend."
				}
				seen[query.ID] = true
			}
			continue
		}
		if isTextPanel(panel) {
			if panel.Dataset != "" || len(panel.Question) != 0 || len(panel.Filters) != 0 || panel.TimeZone != "" {
				fields[path] = "A text panel does not have query settings."
			}
			continue
		}
		if panel.Section != "" {
			if panel.Dataset != "" || panel.TimeZone != "" {
				fields[path] = "A grouped panel inherits its dataset and time settings."
			}
		} else if panel.Dataset == "" {
			fields[path+".dataset"] = "Select a dataset for this panel."
		}
		if question, err := readPanelQuestion(panel.Question); err != nil {
			fields[path+".question"] = err.Error()
		} else if len(question.Where) != 0 || len(question.Having) != 0 {
			fields[path+".question"] = "Use group filters or fixed panel filters."
		} else if question.hasNestedDefinition() {
			fields[path+".question"] = "Use a named metric as a complete measure in the saved chart."
		} else if question.clearLegacyDefinitionVersions() {
			// The panel stores its dataset separately. Keep the source out of the question.
			panel.Question, err = json.Marshal(struct {
				dashboardQuestion
				From *domain.Source `json:"from,omitempty"`
			}{dashboardQuestion: question})
			if err != nil {
				fields[path+".question"] = "The panel question could not be written."
			}
		}
		checkPanelFilters(fields, path+".filters", panel.Filters)
	}

	// A palette is named, not described: an unknown name would draw in colours nobody defined.
	if body.Theme != nil && body.Theme.Palette != "" && !domain.DashboardPalettes[body.Theme.Palette] {
		fields["body.theme.palette"] = "A board's palette is `default`, `warm`, `cool` or `mono`."
	}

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

// homeOf accepts a workspace the author can enter, including one open to everyone.
func homeOf(ctx context.Context, spaces GroupSpaces, actor *domain.User,
	groupID *string) (string, error) {
	if actor == nil {
		return "", httpx.ErrForbidden
	}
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
	current, err := s.editableDashboard(ctx, actor, id)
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
	return s.Get(ctx, actor, id)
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

func checkGroupFilter(fields map[string]string, path string, filter domain.DashboardFilter, seen map[string]bool) {
	if !dashboardFilterID.MatchString(filter.ID) {
		fields[path+".id"] = "A filter id is 4-16 lower case letters or digits."
	} else if seen[filter.ID] {
		fields[path+".id"] = "Two filters cannot share an id."
	}
	seen[filter.ID] = true
	if strings.TrimSpace(filter.Slot.Field) == "" {
		fields[path+".slot"] = "Select a field for this filter."
	}
	var allowed []string
	switch filter.Kind {
	case "date":
		allowed = []string{"range"}
	case "enum":
		allowed = []string{"eq", "in", "not_in"}
	case "text":
		allowed = []string{"eq", "ne", "contains", "in", "not_in"}
	case "number":
		allowed = []string{"eq", "ne", "gt", "gte", "lt", "lte"}
	default:
		fields[path+".kind"] = "Select a valid filter control."
		return
	}
	if filter.Op != "" && !slices.Contains(allowed, filter.Op) {
		fields[path+".op"] = "Select a comparison supported by this filter."
	}
	if len(filter.Weekdays) > 0 && (filter.Kind != "date" || !validWeekdays(filter.Weekdays)) {
		fields[path+".weekdays"] = "Select distinct weekdays from 1 (Monday) to 7 (Sunday)."
	}
	if len(filter.Default) > 0 {
		var text string
		var list []string
		if json.Unmarshal(filter.Default, &text) != nil && json.Unmarshal(filter.Default, &list) != nil {
			fields[path+".default"] = "A filter default is a value or a list of values."
		}
	}
}

func checkPanelFilters(fields map[string]string, path string, filters []domain.DashboardPanelFilter) {
	for at, filter := range filters {
		item := fmt.Sprintf("%s[%d]", path, at)
		if strings.TrimSpace(filter.Field) == "" {
			fields[item+".field"] = "Select a field to filter."
		}
		switch filter.Op {
		case "weekday":
			if !validWeekdays(filter.Values) {
				fields[item+".values"] = "Select distinct weekdays from 1 (Monday) to 7 (Sunday)."
			}
		case "range":
			if len(filter.Values) == 0 || len(filter.Values) > 2 || !slices.ContainsFunc(filter.Values, nonemptyFilterValue) {
				fields[item+".values"] = "Enter a start or an end for the range."
			}
		case "last":
			if len(filter.Values) != 1 {
				fields[item+".values"] = "Choose a relative time window."
			} else if _, _, ok := movedBy(filter.Values[0]); !ok {
				fields[item+".values"] = "Choose a relative time window."
			}
		case domain.OpIn, domain.OpNotIn:
			if len(filter.Values) == 0 || slices.Contains(filter.Values, "") {
				fields[item+".values"] = "Enter one or more filter values."
			}
		case domain.OpEq, domain.OpNe, domain.OpGt, domain.OpGte, domain.OpLt, domain.OpLte, "contains", "not_contains", "has_element":
			if len(filter.Values) != 1 || !nonemptyFilterValue(filter.Values[0]) {
				fields[item+".values"] = "Enter a filter value."
			}
		default:
			fields[item+".op"] = "Choose a supported comparison."
		}
	}
}

func nonemptyFilterValue(value string) bool {
	return value != ""
}
