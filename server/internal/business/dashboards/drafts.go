package dashboards

import (
	"context"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type DashboardDraftInput struct {
	DashboardInput
	ExpectedDraftVersion int64 `json:"expectedDraftVersion"`
	BaseVersion          int64 `json:"baseVersion"`
}

func (s *Service) editableDashboard(ctx context.Context, actor *domain.User, id string) (*domain.Dashboard, error) {
	board, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if !board.CanEdit {
		return nil, httpx.ErrForbidden
	}
	return board, nil
}

func (s *Service) CreateDraft(ctx context.Context, actor *domain.User,
	in DashboardInput) (*domain.Dashboard, *domain.DashboardDraft, error) {
	write, err := s.prepareDashboardCreate(ctx, actor, in)
	if err != nil {
		return nil, nil, err
	}
	return s.repo.CreateDashboardWithDraft(ctx, write)
}

func (s *Service) Draft(ctx context.Context, actor *domain.User, id string) (*domain.DashboardDraft, error) {
	board, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	return s.repo.GetDashboardDraft(ctx, board.ID, actor.ID)
}

func (s *Service) SaveDraft(ctx context.Context, actor *domain.User, id string,
	in DashboardDraftInput) (*domain.DashboardDraft, error) {
	board, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	if in.BaseVersion <= 0 {
		fields["baseVersion"] = "Read the current dashboard before saving its draft."
	}
	if in.ExpectedDraftVersion < 0 {
		fields["expectedDraftVersion"] = "Read the current draft before saving it."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.BaseVersion != board.Version {
		return nil, dashboardFailure(httpx.ErrConflict)
	}
	write, err := s.validateDashboardDraft(ctx, actor, board, in.DashboardInput)
	if err != nil {
		return nil, err
	}
	draft, err := s.repo.SaveDashboardDraft(ctx, board.ID, actor.ID, write, in.BaseVersion, in.ExpectedDraftVersion)
	return draft, dashboardFailure(err)
}

func (s *Service) PublishDraft(ctx context.Context, actor *domain.User, id string,
	expectedDraftVersion int64) (*domain.Dashboard, error) {
	board, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := requireDraftVersion(expectedDraftVersion); err != nil {
		return nil, err
	}
	draft, err := s.repo.GetDashboardDraft(ctx, board.ID, actor.ID)
	if err != nil {
		return nil, err
	}
	if draft == nil || draft.Version != expectedDraftVersion || draft.BaseVersion != board.Version {
		return nil, dashboardFailure(httpx.ErrConflict)
	}
	if _, err := s.validateDashboardDraft(ctx, actor, board, DashboardInput{
		Name: draft.Name, Description: draft.Description, Body: draft.Body,
	}); err != nil {
		return nil, err
	}
	published, err := s.repo.PublishDashboardDraft(ctx, board.ID, actor.ID, expectedDraftVersion)
	return published, dashboardFailure(err)
}

func (s *Service) DiscardDraft(ctx context.Context, actor *domain.User, id string,
	expectedDraftVersion int64) error {
	board, err := s.editableDashboard(ctx, actor, id)
	if err != nil {
		return err
	}
	if err := requireDraftVersion(expectedDraftVersion); err != nil {
		return err
	}
	return dashboardFailure(s.repo.DiscardDashboardDraft(ctx, board.ID, actor.ID, expectedDraftVersion))
}

func requireDraftVersion(version int64) error {
	if version <= 0 {
		return httpx.ValidationError(map[string]string{"expectedDraftVersion": "Read the current draft before changing it."})
	}
	return nil
}

func (s *Service) validateDashboardDraft(ctx context.Context, actor *domain.User, board *domain.Dashboard,
	in DashboardInput) (DashboardWrite, error) {
	if in.GroupID != nil || in.FolderID != nil || in.ExpectedVersion != 0 {
		return DashboardWrite{}, httpx.ValidationError(map[string]string{
			"body": "Save a draft with its name, description, body and draft versions.",
		})
	}
	write := DashboardWrite{
		Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description), Body: in.Body,
	}
	fields := map[string]string{}
	checkDashboard(fields, write.Name, write.Description, &write.Body)
	if len(fields) > 0 {
		return DashboardWrite{}, httpx.ValidationError(fields)
	}
	if board.GroupID != nil {
		write.GroupID = *board.GroupID
	}
	if err := s.checkDashboardSources(ctx, actor, write.GroupID, &write.Body, &board.Body); err != nil {
		return DashboardWrite{}, err
	}
	return write, nil
}
