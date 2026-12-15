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

type dashboardReadIn struct {
	DashboardID string `json:"dashboardId"`
}

type dashboardReadOut struct {
	dashboardToolResult
	Description string                    `json:"description,omitempty"`
	FolderID    *string                   `json:"folderId,omitempty"`
	Grid        domain.DashboardGrid      `json:"grid"`
	Panels      []domain.DashboardPanel   `json:"panels"`
	Sections    []domain.DashboardSection `json:"sections,omitempty"`
	Theme       *domain.DashboardTheme    `json:"theme,omitempty"`
	CanEdit     bool                      `json:"canEdit"`
}

type dashboardCreateIn struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	FolderID    string `json:"folderId,omitempty"`
	DashboardToolContent
}

type dashboardUpdateIn struct {
	DashboardID      string   `json:"dashboardId"`
	ExpectedVersion  *int64   `json:"expectedVersion" desc:"Use dashboard_read.version. Zero means no saved draft existed when read."`
	BaseVersion      *int64   `json:"baseVersion" desc:"Use dashboard_read.baseVersion. This identifies the published version the draft starts from."`
	Name             *string  `json:"name,omitempty"`
	Description      *string  `json:"description,omitempty"`
	RemovePanelIDs   []string `json:"removePanelIds,omitempty" desc:"Remove the listed panel IDs. Leave absent unless removal was requested."`
	RemoveSectionIDs []string `json:"removeSectionIds,omitempty" desc:"Remove the listed group IDs. Move or explicitly remove panels in those groups in the same call."`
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
		"Read a dashboard's current editable draft, or its published version if there is no draft you can edit. Returns the panel and group definitions and both version numbers for dashboard_update.",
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
			return dashboardReadOut{
				dashboardToolResult: dashboardResult(board, draft),
				Description:         description, FolderID: board.FolderID, CanEdit: board.CanEdit,
				Grid: body.Grid, Panels: body.Panels, Sections: body.Sections, Theme: body.Theme,
			}, nil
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
		"Save targeted changes to the dashboard's shared draft. Read the dashboard first and send its version and baseVersion. It is published separately by an editor.",
		func(ctx context.Context, in dashboardUpdateIn) (any, error) {
			rt, err := dashboardRuntime(ctx)
			if err != nil {
				return nil, err
			}
			if in.ExpectedVersion == nil || in.BaseVersion == nil || *in.ExpectedVersion < 0 || *in.BaseVersion < 1 {
				return nil, fmt.Errorf("read the dashboard first, then supply its version as expectedVersion and its baseVersion")
			}
			if in.Name == nil && in.Description == nil && in.Grid == nil && in.Theme == nil &&
				len(in.Panels)+len(in.Sections)+len(in.RemovePanelIDs)+len(in.RemoveSectionIDs) == 0 {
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

- A dashboard reference of the form [[dashboard:<id>]] on the latest user message identifies the dashboard open in Artifacts. Use dashboard_read before answering about it or editing it. The reference by itself is context; write only when the user requests a change. Otherwise discover dashboards in the current workspace with dashboard_list.
- Use dashboard_create with sections and panels to build a dashboard. Use dashboard_update to change specific panels and groups by ID, with expectedVersion and baseVersion copied from dashboard_read. For a changed panel or group, copy its definition and change only the requested values. Omitted panels and groups stay as they were. On a conflict, read again and check the other edit before retrying.
- Use dataset_list and dataset_describe to select published data, then use the dashboard's structured question. Use only fields, measures, and data definitions available for the selected dataset. Each data panel reads one dataset. Groups set their panels' common dataset and share filters; omit dataset on grouped panels. For a recurring joined result, the administrator can publish a prepared dataset. Prometheus graphs are standalone; use a connection and metrics visible in this workspace.
- Query select entries have stable keys. For grouped results use one-based positions in group (for example [1]), and bind chart slots to the select keys. Use section.definitionFilters or question.definitionFilters with {name} references to satisfy required metric conditions. Raw comparisons in panel filters do not count as named conditions. Chart sizes and positions are in grid units. Panels in the same group share a grid and must fit without overlap.
- Report that the result is a draft and can be continued in Artifacts. Do not say it was published.`

func DashboardProvider(service *Service) tooling.Provider {
	return tooling.ProviderOf("dashboards", dashboardInstructions,
		NewDashboardListTool(service), NewDashboardReadTool(service), NewDashboardCreateTool(service), NewDashboardUpdateTool(service))
}
