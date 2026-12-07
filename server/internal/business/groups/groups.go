package groups

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// GroupService owns plain member sets. Groups hold no role and no capability;
// they only answer "which accounts belong together", so a later grants layer can
// target a group instead of enumerating accounts.
// ErrGroupNameTaken is a group whose name is already in use. Names are how people name a place,
// so they are unique rather than disambiguated by id.
var ErrGroupNameTaken = errors.New("group name already in use")

type Service struct {
	repo  *Repo
	users *accounts.UserService
	// access answers the capability question for managing a group. It is the authorization source
	// this deployment wired, not something groups decides for itself.
	access authorization.Overrides
}

func New(repo *Repo, users *accounts.UserService, access authorization.Overrides) *Service {
	return &Service{repo: repo, users: users, access: access}
}

type CreateInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Everyone    bool   `json:"everyone"`
}

type UpdateInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	// Instructions is the space's section of the prompt: what this team works by, said once for the
	// space instead of in every thread.
	Instructions    *string `json:"instructions"`
	Everyone        *bool   `json:"everyone"`
	ExpectedVersion int64   `json:"expectedVersion"`
}

func (s *Service) List(ctx context.Context, p ListParams) (ListResult, error) {
	return s.repo.ListGroups(ctx, p)
}

func (s *Service) Get(ctx context.Context, id string) (*domain.Group, error) {
	group, err := s.repo.GetGroup(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return group, err
}

type Access struct {
	Group     *domain.Group `json:"group"`
	CanEnter  bool          `json:"canEnter"`
	CanEdit   bool          `json:"canEdit"`
	CanManage bool          `json:"canManage"`
}

// Access resolves the current reader independently of roster pagination.
func (s *Service) Access(ctx context.Context, actor *domain.User, id string) (*Access, error) {
	group, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	enter, err := s.repo.CanSee(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	role, err := s.repo.GroupRole(ctx, id, actor.ID)
	if err != nil {
		return nil, err
	}
	manages := group.CreatedBy == actor.ID || role == RoleManager
	edit, err := authorization.Allow(ctx, s.access, actor, domain.PermGroupsUpdate)
	if err != nil {
		return nil, err
	}
	members, err := authorization.Allow(ctx, s.access, actor, domain.PermGroupsMembers)
	if err != nil {
		return nil, err
	}
	if !enter && !edit && !members {
		return nil, httpx.ErrNotFound
	}
	return &Access{Group: group, CanEnter: enter, CanEdit: manages || edit, CanManage: manages || members}, nil
}

// Count is how many groups exist, for the overview page that joins it with the account counts.
func (s *Service) Count(ctx context.Context) (int, error) {
	return s.repo.CountGroups(ctx)
}

// Create is open to anybody signed in: a group is a place to put work, and the person who makes one
// owns it. Requiring a capability here meant the deployment's first group had to wait for an
// administrator — while creating a page or an agent never did.
func (s *Service) Create(ctx context.Context, actor *domain.User, in CreateInput) (*domain.Group, error) {
	name, fields := validateGroupName(in.Name)
	description := strings.TrimSpace(in.Description)
	if len([]rune(description)) > 200 {
		fields["description"] = "Keep the description under 200 characters."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	group, err := s.repo.CreateGroup(ctx, name, description, in.Everyone, actor.ID)
	if errors.Is(err, ErrGroupNameTaken) {
		return nil, httpx.ValidationError(map[string]string{"name": "A group with this name already exists."})
	}
	if err != nil {
		return nil, err
	}
	// Whoever makes a group is in it. A group is also a home for pages now, and one its own creator
	// is locked out of is a group that has to be debugged before it can be used.
	if err := s.repo.AddGroupMember(ctx, group.ID, actor.ID); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("group created", "actor_id", actor.ID, "group_id", group.ID)
	return group, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string, in UpdateInput) (*domain.Group, error) {
	group, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsUpdate); err != nil {
		return nil, err
	}
	if in.Everyone != nil && *in.Everyone != group.Everyone {
		// Opening a space to every account changes what everybody sees, so it is not the owner's
		// decision: owning a space is about who is in it, not about who may read it.
		if err := s.assertCanManageGroups(ctx, actor, domain.PermGroupsUpdate); err != nil {
			return nil, htpxGroupEveryone()
		}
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

	group, err = s.repo.UpdateGroup(ctx, id, in.Name, in.Description, in.Instructions, in.Everyone, in.ExpectedVersion)
	if errors.Is(err, ErrGroupNameTaken) {
		return nil, httpx.ValidationError(map[string]string{"name": "A group with this name already exists."})
	}
	if errors.Is(err, platformdb.ErrConflict) {
		return nil, httpx.ErrConflict
	}
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("group updated", "actor_id", actor.ID, "group_id", id)
	return group, nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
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

	err = s.repo.DeleteGroup(ctx, id, expectedVersion)
	if errors.Is(err, platformdb.ErrConflict) {
		return httpx.ErrConflict
	}
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	httpx.Logger(ctx).Info("group deleted", "actor_id", actor.ID, "group_id", id)
	return nil
}

// MemberListResult is one page of a roster, and how many people are on it.
// MemberRole is the membership row's other half: who, and what they may do in this space. A manager
// adds the others and keeps the space's own description straight; a member is everybody else.
const (
	RoleManager = "manager"
	RoleMember  = "member"
)

type MemberRole struct {
	UserID string `json:"userId"`
	Role   string `json:"role"`
}

// Member is a person and their standing in the space, in one row for the page that draws it.
type Member struct {
	domain.User
	Role string `json:"role"`
}

type MemberListResult struct {
	Items    []Member `json:"items"`
	Total    int      `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
}

func (s *Service) Members(ctx context.Context, id, query string, page,
	pageSize int) (MemberListResult, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return MemberListResult{}, err
	}
	page, pageSize = platformdb.ClampPage(page, pageSize)
	query = strings.TrimSpace(query)
	total, err := s.repo.CountGroupMembers(ctx, id, query)
	if err != nil {
		return MemberListResult{}, err
	}
	roles, err := s.repo.GroupMembersPage(ctx, id, query, page, pageSize)
	if err != nil {
		return MemberListResult{}, err
	}
	ids := make([]string, 0, len(roles))
	for _, one := range roles {
		ids = append(ids, one.UserID)
	}
	users, err := s.users.Users(ctx, ids)
	if err != nil {
		return MemberListResult{}, err
	}
	standing := make(map[string]string, len(roles))
	for _, one := range roles {
		standing[one.UserID] = one.Role
	}
	items := make([]Member, 0, len(users))
	for _, user := range users {
		items = append(items, Member{User: user, Role: standing[user.ID]})
	}
	return MemberListResult{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) AddMember(ctx context.Context, actor *domain.User, groupID, userID string) error {
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsMembers); err != nil {
		return err
	}
	if _, err := s.users.Get(ctx, userID); err != nil {
		if errors.Is(err, httpx.ErrNotFound) {
			return httpx.ValidationError(map[string]string{"userId": "This account no longer exists."})
		}
		return err
	}
	if err := s.repo.AddGroupMember(ctx, groupID, userID); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	httpx.Logger(ctx).Info("group member added", "actor_id", actor.ID, "group_id", groupID, "user_id", userID)
	return nil
}

// SetMemberRole is the space's own promotion: a manager makes another manager, or takes it back. It
// is the only way a role other than "member" comes into being, and it never leaves the space's
// administrators out of it — an owner who was made a manager still runs the space through what they
// made.
func (s *Service) SetMemberRole(ctx context.Context, actor *domain.User,
	groupID, userID, role string) error {
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsMembers); err != nil {
		return err
	}
	if role != RoleManager && role != RoleMember {
		return httpx.ValidationError(map[string]string{"role": "A member is a manager or a member."})
	}
	if err := s.repo.SetGroupMemberRole(ctx, groupID, userID, role); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	httpx.Logger(ctx).Info("group member role set", "actor_id", actor.ID,
		"group_id", groupID, "user_id", userID, "role", role)
	return nil
}

func (s *Service) RemoveMember(ctx context.Context, actor *domain.User, groupID, userID string) error {
	group, err := s.Get(ctx, groupID)
	if err != nil {
		return err
	}
	if err := s.assertCanManageGroup(ctx, actor, group, domain.PermGroupsMembers); err != nil {
		return err
	}
	if err := s.repo.RemoveGroupMember(ctx, groupID, userID); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	httpx.Logger(ctx).Info("group member removed", "actor_id", actor.ID, "group_id", groupID, "user_id", userID)
	return nil
}

func (s *Service) assertCanManageGroups(ctx context.Context, actor *domain.User, permission string) error {
	return authorization.Require(ctx, s.access, actor, permission)
}

// assertCanManageGroup is the same question about one group. Its creator decides who is in it —
// that is the point of ownership here, because membership is what every access rule reads — and an
// administrator decides for every group, including one whose creator has left (empty).
func (s *Service) assertCanManageGroup(ctx context.Context, actor *domain.User,
	group *domain.Group, permission string) error {
	if group.CreatedBy != "" && group.CreatedBy == actor.ID {
		return nil
	}
	// A space can have more than one person running it: the row says so, and that row is the answer.
	role, err := s.repo.GroupRole(ctx, group.ID, actor.ID)
	if err != nil {
		return err
	}
	if role == RoleManager {
		return nil
	}
	return s.assertCanManageGroups(ctx, actor, permission)
}

// htpxGroupEveryone is the refusal a non-administrator gets for the one field they may not touch.
func htpxGroupEveryone() error {
	return httpx.NewError(http.StatusForbidden, "forbidden",
		"Only an administrator decides whether a space is open to every account.")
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

// InstructionsOf is the section of the prompt this space contributes: what the team works by. Empty
// is the normal answer, and a space that cannot be read contributes nothing rather than failing a
// turn.
func (s *Service) InstructionsOf(ctx context.Context, groupID string) (string, error) {
	group, err := s.repo.GetGroup(ctx, groupID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return group.Instructions, nil
}

// GroupsOf is the one question every grant check asks first: which spaces does this account act as.
// A membership row says yes; so does a space open to everyone, which is what that flag means. It is
// answered here rather than inside each grant query so that there is one answer to disagree with.
func (s *Service) GroupsOf(ctx context.Context, userID string) ([]string, error) {
	if userID == "" {
		return nil, nil
	}
	return s.repo.VisibleGroupsFor(ctx, userID)
}

// VisibleTo is the group question every list asks before it asks its own: which groups this reader
// may see. Entity rules come after, on the entity's own terms.
func (s *Service) VisibleTo(ctx context.Context, actor *domain.User) ([]string, error) {
	if actor == nil {
		return nil, httpx.ErrForbidden
	}
	return s.repo.VisibleGroupsFor(ctx, actor.ID)
}

// VisibleGroupRefs names the workspaces the caller may enter.
func (s *Service) VisibleGroupRefs(ctx context.Context, actor *domain.User) ([]domain.GroupRef, error) {
	ids, err := s.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.repo.groupRefs(ctx, ids)
}

// IsManager is whether this person made the group, which is what lets them tidy it.
func (s *Service) IsManager(ctx context.Context, groupID, userID string) (bool, error) {
	return s.repo.IsManager(ctx, groupID, userID)
}

// CanSee reports workspace access for roster members and users of workspaces open to everyone.
func (s *Service) CanSee(ctx context.Context, groupID, userID string) (bool, error) {
	return s.repo.CanSee(ctx, groupID, userID)
}

// IsMember reports explicit membership in the roster.
func (s *Service) IsMember(ctx context.Context, groupID, userID string) (bool, error) {
	return s.repo.IsMember(ctx, groupID, userID)
}

// MemberGroups is every group this account is in, newest activity first.
func (s *Service) MemberGroups(ctx context.Context, userID string) ([]domain.Group, error) {
	return s.repo.MemberGroups(ctx, userID)
}

// ListForUser is the group picker for somebody who is not a group administrator: the groups they
// are already in.
func (s *Service) ListForUser(ctx context.Context, userID, query string, page, pageSize int) ([]domain.GroupRef, bool, error) {
	return s.repo.ListForUser(ctx, userID, query, page, pageSize)
}

// PrincipalsExist says whether every user and group a grant names is real. The users are the
// accounts module's to answer; the groups are this one's.
func (s *Service) PrincipalsExist(ctx context.Context, users, groups []string) (bool, error) {
	haveUsers, err := s.users.CountExisting(ctx, users)
	if err != nil {
		return false, err
	}
	haveGroups, err := s.repo.CountExisting(ctx, groups)
	if err != nil {
		return false, err
	}
	return haveUsers == len(users) && haveGroups == len(groups), nil
}
