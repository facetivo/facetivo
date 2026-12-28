package dashboards

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type dashboardListIn struct {
	Page  int    `json:"page,omitempty" desc:"Use nextPage from the previous result for more dashboards."`
	Query string `json:"q,omitempty" desc:"Search dashboard names and descriptions in this workspace."`
}

type dashboardBrief struct {
	ID          string  `json:"dashboardId"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	GroupID     *string `json:"groupId"`
	PanelCount  int     `json:"panelCount"`
	FolderID    *string `json:"folderId,omitempty"`
	Published   bool    `json:"published"`
}

type dashboardReadOut struct {
	dashboardToolResult
	Partial      bool                      `json:"partial,omitempty"`
	PanelIndex   []dashboardIndexItem      `json:"panelIndex,omitempty"`
	SectionIndex []dashboardIndexItem      `json:"sectionIndex,omitempty"`
	Description  string                    `json:"description,omitempty"`
	FolderID     *string                   `json:"folderId,omitempty"`
	Grid         domain.DashboardGrid      `json:"grid"`
	Panels       []domain.DashboardPanel   `json:"panels"`
	Sections     []domain.DashboardSection `json:"sections,omitempty"`
	Theme        *domain.DashboardTheme    `json:"theme,omitempty"`
	CanEdit      bool                      `json:"canEdit"`
}

type dashboardCreateIn struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	FolderID    string `json:"folderId,omitempty"`
	DashboardToolContent
}

type dashboardUpdateIn struct {
	DashboardID      string         `json:"dashboardId"`
	ExpectedVersion  *int64         `json:"expectedVersion" desc:"Use dashboard_read.version. Zero means no saved draft existed when read."`
	BaseVersion      *int64         `json:"baseVersion" desc:"Use dashboard_read.baseVersion. This identifies the published version the draft starts from."`
	Name             *string        `json:"name,omitempty"`
	Description      *string        `json:"description,omitempty"`
	PanelPatches     []panelPatch   `json:"panelPatches,omitempty" desc:"Edit existing panels by ID. Supply changed fields only. Nested objects merge, arrays replace, null removes an option."`
	SectionPatches   []sectionPatch `json:"sectionPatches,omitempty" desc:"Edit group titles, positions or collapsed state by ID."`
	RemovePanelIDs   []string       `json:"removePanelIds,omitempty" desc:"Remove the listed panel IDs. Leave absent unless removal was requested."`
	RemoveSectionIDs []string       `json:"removeSectionIds,omitempty" desc:"Remove the listed group IDs. Move or explicitly remove panels in those groups in the same call."`
	DashboardToolContent
}

type DashboardToolContent struct {
	Grid     *domain.DashboardGrid     `json:"grid,omitempty" desc:"Usually omit. The default grid has 12 columns, 32px rows and 12px gaps."`
	Panels   []dashboardToolPanel      `json:"panels,omitempty" desc:"New panels or complete replacements for the listed panel IDs. Keep other panels unchanged."`
	Sections []domain.DashboardSection `json:"sections,omitempty" desc:"New panel groups or complete replacements for the listed group IDs. A group provides one dataset and optional filter controls."`
	Theme    *domain.DashboardTheme    `json:"theme,omitempty" desc:"Palette: default, warm, cool, or mono."`
}

type dashboardToolResult struct {
	DashboardID string             `json:"dashboardId"`
	Name        string             `json:"name"`
	GroupID     *string            `json:"groupId"`
	Version     int64              `json:"version"`
	BaseVersion int64              `json:"baseVersion"`
	Draft       bool               `json:"draft"`
	Artifact    *dashboardArtifact `json:"artifact,omitempty"`
}

type dashboardArtifact struct {
	DashboardID string `json:"dashboardId"`
	Kind        string `json:"kind"`
	Draft       bool   `json:"draft"`
	Version     int64  `json:"version"`
}

func dashboardResult(board *domain.Dashboard, draft *domain.DashboardDraft) dashboardToolResult {
	result := dashboardToolResult{
		DashboardID: board.ID, Name: board.Name, GroupID: board.GroupID, BaseVersion: board.Version,
	}
	if draft != nil {
		result.Name, result.Version, result.BaseVersion, result.Draft = draft.Name, draft.Version, draft.BaseVersion, true
	}
	return result
}

const dashboardToolPage = 100

func NewDashboardListTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_list", "Find dashboards in this conversation's workspace.",
		func(ctx context.Context, in dashboardListIn) (any, error) {
			rt, err := dashboardRuntime(ctx)
			if err != nil {
				return nil, err
			}
			listed, err := service.List(ctx, rt.Actor, &rt.GroupID, in.Query, in.Page, dashboardToolPage)
			if err != nil {
				return nil, err
			}
			items := make([]dashboardBrief, 0, len(listed.Items))
			for _, one := range listed.Items {
				items = append(items, dashboardBrief{
					ID: one.ID, Name: one.Name, Description: one.Description, GroupID: one.GroupID,
					PanelCount: one.PanelCount, FolderID: one.FolderID, Published: one.Published,
				})
			}
			result := map[string]any{"dashboards": items}
			if next := platformdb.NextPage(listed.Page, listed.PageSize, listed.Total); next > 0 {
				result["nextPage"] = next
			}
			return result, nil
		}, tooling.Appearance{Icon: "dashboard", Summary: []string{"q"}})
}

func NewDashboardReadTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_read",
		"Read a panel by panelTitle or panelIds, a group by sectionIds, or the overview of a dashboard. Reads the editable draft when available.",
		func(ctx context.Context, in dashboardReadIn) (any, error) {
			rt, err := dashboardRuntime(ctx)
			if err != nil {
				return nil, err
			}
			board, draft, err := readToolDashboard(ctx, service, rt, in.DashboardID)
			if err != nil {
				return nil, err
			}
			body, description := board.Body, board.Description
			if draft != nil {
				body, description = draft.Body, draft.Description
			}
			return in.selectContent(dashboardReadOut{
				dashboardToolResult: dashboardResult(board, draft),
				Description:         description, FolderID: board.FolderID, CanEdit: board.CanEdit,
				Grid: body.Grid, Panels: body.Panels, Sections: body.Sections, Theme: body.Theme,
			}, rt.ToolCallID != "")
		}, tooling.Appearance{Icon: "dashboard"})
}

func NewDashboardCreateTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_create",
		"Create an unpublished dashboard draft in the current workspace. Include its charts, text, and panel groups with filters when the user asks to build a dashboard.",
		func(ctx context.Context, in dashboardCreateIn) (any, error) {
			rt, err := dashboardRuntime(ctx)
			if err != nil {
				return nil, err
			}
			body, err := in.DashboardToolContent.apply(domain.DashboardBody{}, nil, nil)
			if err != nil {
				return nil, err
			}
			if err := service.validateAgentBoard(ctx, rt, in.Name, in.Description, &body, domain.DashboardBody{}); err != nil {
				return nil, err
			}
			board, draft, err := service.CreateDraft(ctx, rt.Actor, DashboardInput{
				Name: in.Name, Description: in.Description, GroupID: trimID(&rt.GroupID),
				FolderID: trimID(&in.FolderID), Body: body,
			})
			if err != nil {
				return nil, err
			}
			return dashboardWritten(board, draft), nil
		}, tooling.Appearance{Icon: "dashboard", Summary: []string{"name"}})
}

func NewDashboardUpdateTool(service *Service) tooling.Tool {
	return tooling.Define("dashboard_update",
		"Save changes to the shared draft. Prefer panelPatches and sectionPatches for local edits. Supply both versions.",
		func(ctx context.Context, in dashboardUpdateIn) (any, error) {
			rt, err := dashboardRuntime(ctx)
			if err != nil {
				return nil, err
			}
			if in.ExpectedVersion == nil || in.BaseVersion == nil || *in.ExpectedVersion < 0 || *in.BaseVersion < 1 {
				return nil, fmt.Errorf("read the dashboard first, then supply its version as expectedVersion and its baseVersion")
			}
			if in.Name == nil && in.Description == nil && in.Grid == nil && in.Theme == nil &&
				len(in.PanelPatches)+len(in.SectionPatches)+len(in.Panels)+len(in.Sections)+len(in.RemovePanelIDs)+len(in.RemoveSectionIDs) == 0 {
				return nil, fmt.Errorf("supply a name, a layout change, or a panel or group to change")
			}
			board, draft, err := readToolDashboard(ctx, service, rt, in.DashboardID)
			if err != nil {
				return nil, err
			}
			if !board.CanEdit {
				return nil, httpx.ErrForbidden
			}
			current := dashboardResult(board, draft)
			if current.Version != *in.ExpectedVersion || current.BaseVersion != *in.BaseVersion || current.BaseVersion != board.Version {
				return nil, fmt.Errorf("the dashboard or draft changed: %w; read it again before editing", httpx.ErrConflict)
			}
			body, name, description := board.Body, board.Name, board.Description
			if draft != nil {
				body, name, description = draft.Body, draft.Name, draft.Description
			}
			if in.Name != nil {
				name = *in.Name
			}
			if in.Description != nil {
				description = *in.Description
			}
			next, err := in.DashboardToolContent.apply(body, in.RemovePanelIDs, in.RemoveSectionIDs)
			if err != nil {
				return nil, err
			}
			if err := in.patch(&next); err != nil {
				return nil, err
			}
			if err := service.validateAgentBoard(ctx, rt, name, description, &next, body); err != nil {
				return nil, err
			}
			saved, err := service.SaveDraft(ctx, rt.Actor, board.ID, DashboardDraftInput{
				DashboardInput:       DashboardInput{Name: name, Description: description, Body: next},
				ExpectedDraftVersion: current.Version, BaseVersion: current.BaseVersion,
			})
			if err != nil {
				return nil, err
			}
			return dashboardWritten(board, saved), nil
		}, tooling.Appearance{Icon: "dashboard", Summary: []string{"name"}})
}

func dashboardRuntime(ctx context.Context) (tooling.Runtime, error) {
	rt, ok := tooling.RuntimeFrom(ctx)
	if !ok || rt.Actor == nil {
		return rt, httpx.ErrForbidden
	}
	return rt, nil
}

func readToolDashboard(ctx context.Context, service *Service, rt tooling.Runtime, rawID string) (*domain.Dashboard, *domain.DashboardDraft, error) {
	id, err := uuid.Parse(strings.TrimSpace(rawID))
	if err != nil {
		return nil, nil, httpx.ErrNotFound
	}
	board, err := service.Get(ctx, rt.Actor, id.String())
	if err != nil {
		return nil, nil, err
	}
	if !sameHome(board.GroupID, &rt.GroupID) {
		return nil, nil, httpx.ErrNotFound
	}
	if !board.CanEdit {
		return board, nil, nil
	}
	draft, err := service.Draft(ctx, rt.Actor, board.ID)
	return board, draft, err
}

func dashboardWritten(board *domain.Dashboard, draft *domain.DashboardDraft) dashboardToolResult {
	result := dashboardResult(board, draft)
	result.Artifact = &dashboardArtifact{DashboardID: board.ID, Kind: "dashboard", Draft: true, Version: draft.Version}
	return result
}

const dashboardInstructions = `## Dashboards

Build recurring interactive dashboards with the dashboard tools. The user can open the result in Artifacts and edit the same shared draft. Only an editor can publish it. Use the Dashboard tools for these boards and document tools for narrative reports.

- A dashboard reference of the form [[dashboard:<id>]] on the latest user message identifies the dashboard open in Artifacts. Read it when you need its current contents or versions. The reference by itself is context; write only when the user requests a change. Otherwise discover dashboards in the current workspace with dashboard_list.
- Use dashboard_create for a new board. For a local edit, use dashboard_read with panelIds or sectionIds for known IDs, or panelTitle for an exact title. For ambiguous titles, use overview=true to locate IDs. Omit full. Use dashboard_update with panelPatches or sectionPatches for presentation changes. Send only the ID and changed fields. For structural changes supply complete panels or sections by ID. Never use an overview as a replacement.
- Copy version into expectedVersion and keep baseVersion from the latest read or successful save. Reuse them while editing. On conflict, read again and check the other edit. Fields listed in appliedInFull are saved and hidden only in history. Do not resubmit them.
- Use dataset_list and dataset_describe to select published data, then use the dashboard's structured question. Use only fields, measures, and data definitions available for the selected dataset. Each data panel reads one dataset. Groups set their panels' common dataset and share filters; omit dataset on grouped panels. For a recurring joined result, the administrator can publish a prepared dataset. Prometheus graphs are standalone; use a connection and metrics visible in this workspace.
- Query select entries have stable keys. For grouped results use one-based positions in group (for example [1]), and bind chart slots to the select keys. Use section.definitionFilters or question.definitionFilters with {name} references to satisfy required metric conditions. Raw comparisons in panel filters do not count as named conditions. Chart sizes and positions are in grid units. Panels in the same group share a grid and must fit without overlap.
- Confirm a change only after a successful dashboard_create or dashboard_update returns the new draft version for this request. An editor can continue in Artifacts and publish separately.`

func DashboardProvider(service *Service) tooling.Provider {
	return tooling.ProviderOf("dashboards", dashboardInstructions,
		NewDashboardListTool(service), NewDashboardReadTool(service), NewDashboardCreateTool(service), NewDashboardUpdateTool(service))
}
