package service

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// GroupService owns plain member sets. Groups hold no role and no capability;
// they only answer "which accounts belong together", so a later grants layer can
// target a group instead of enumerating accounts.
type GroupService struct {
	store *store.Store
}

func NewGroupService(s *store.Store) *GroupService {
	return &GroupService{store: s}
}

type CreateGroupInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type UpdateGroupInput struct {
	Name            *string `json:"name"`
	Description     *string `json:"description"`
	ExpectedVersion int64   `json:"expectedVersion"`
}

func (s *GroupService) List(ctx context.Context, p store.GroupListParams) (store.GroupListResult, error) {
	return s.store.ListGroups(ctx, p)
}

func (s *GroupService) Get(ctx context.Context, id string) (*domain.Group, error) {
	group, err := s.store.GetGroup(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return group, err
}

// Create is open to anybody signed in: a group is a place to put work, and the person who makes one
// owns it. Requiring a capability here meant the deployment's first group had to wait for an
// administrator — while creating a page or an agent never did.
func (s *GroupService) Create(ctx context.Context, actor *domain.User, in CreateGroupInput) (*domain.Group, error) {
	name, fields := validateGroupName(in.Name)
	description := strings.TrimSpace(in.Description)
	if len([]rune(description)) > 200 {
		fields["description"] = "Keep the description under 200 characters."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	group, err := s.store.CreateGroup(ctx, name, description, actor.ID)
	if errors.Is(err, store.ErrGroupNameTaken) {
		return nil, httpx.ValidationError(map[string]string{"name": "A group with this name already exists."})
	}
	if err != nil {
		return nil, err
	}
	// Whoever makes a group is in it. A group is also a home for pages now, and one its own creator
	// is locked out of is a group that has to be debugged before it can be used.
	if err := s.store.AddGroupMember(ctx, group.ID, actor.ID); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("group created", "actor_id", actor.ID, "group_id", group.ID)
	return group, nil
}

func (s *GroupService) Update(ctx context.Context, actor *domain.User, id string, in UpdateGroupInput) (*domain.Group, error) {
	group, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsUpdate); err != nil {
		return nil, err
	}

	fields := map[string]string{}
	if in.Name != nil {
		name, nameFields := validateGroupName(*in.Name)
		if len(nameFields) > 0 {
			fields["name"] = nameFields["name"]
		} else {
			in.Name = &name
		}
	}
	if in.Description != nil {
		description := strings.TrimSpace(*in.Description)
		if len([]rune(description)) > 200 {
			fields["description"] = "Keep the description under 200 characters."
		}
		in.Description = &description
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.ExpectedVersion == 0 {
		current, err := s.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		in.ExpectedVersion = current.Version
	}

	group, err = s.store.UpdateGroup(ctx, id, in.Name, in.Description, in.ExpectedVersion)
	if errors.Is(err, store.ErrGroupNameTaken) {
		return nil, httpx.ValidationError(map[string]string{"name": "A group with this name already exists."})
	}
	if errors.Is(err, store.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("group updated", "actor_id", actor.ID, "group_id", id)
	return group, nil
}

func (s *GroupService) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	group, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsDelete); err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = group.Version
	}

	err = s.store.DeleteGroup(ctx, id, expectedVersion)
	if errors.Is(err, store.ErrConflict) {
		return httpx.ErrConflict
	}
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	httpx.Logger(ctx).Info("group deleted", "actor_id", actor.ID, "group_id", id)
	return nil
}

func (s *GroupService) Members(ctx context.Context, id string) ([]domain.User, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.store.ListGroupMembers(ctx, id)
}

func (s *GroupService) AddMember(ctx context.Context, actor *domain.User, groupID, userID string) error {
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsMembers); err != nil {
		return err
	}
	if _, err := s.store.GetByID(ctx, userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return httpx.ValidationError(map[string]string{"userId": "This account no longer exists."})
		}
		return err
	}
	if err := s.store.AddGroupMember(ctx, groupID, userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	httpx.Logger(ctx).Info("group member added", "actor_id", actor.ID, "group_id", groupID, "user_id", userID)
	return nil
}

func (s *GroupService) RemoveMember(ctx context.Context, actor *domain.User, groupID, userID string) error {
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsMembers); err != nil {
		return err
	}
	if err := s.store.RemoveGroupMember(ctx, groupID, userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	httpx.Logger(ctx).Info("group member removed", "actor_id", actor.ID, "group_id", groupID, "user_id", userID)
	return nil
}

func (s *GroupService) assertCanManageGroups(ctx context.Context, actor *domain.User, permission string) error {
	return requireCapability(ctx, s.store, actor, permission)
}

// assertCanManageGroup is the same question about one group. Its creator decides who is in it —
// that is the point of ownership here, because membership is what every access rule reads — and an
// administrator decides for every group, including one whose creator has left (empty).
func (s *GroupService) assertCanManageGroup(ctx context.Context, actor *domain.User,
	group *domain.Group, permission string) error {
	if group.CreatedBy != "" && group.CreatedBy == actor.ID {
		return nil
	}
	return s.assertCanManageGroups(ctx, actor, permission)
}

func validateGroupName(raw string) (string, map[string]string) {
	name := strings.TrimSpace(raw)
	switch {
	case name == "":
		return name, map[string]string{"name": "Name is required."}
	case len([]rune(name)) > 60:
		return name, map[string]string{"name": "Keep the name under 60 characters."}
	}
	return name, nil
}
