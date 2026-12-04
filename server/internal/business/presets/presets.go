package presets

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

var presetKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,59}$`)

const (
	presetTitleLimit = 120
	presetBodyLimit  = 20000
)

// Input is what the editor sends on one save. A present-but-empty groupId means the caller's own
// space, which is also what an absent one means: the two are the same answer written twice.
type Input struct {
	Key     string  `json:"key"`
	Kind    string  `json:"kind"`
	Title   string  `json:"title"`
	Body    string  `json:"body"`
	Enabled *bool   `json:"enabled"`
	GroupID *string `json:"groupId"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

// PresetService owns the text a conversation can install: playbooks (a flow) and guidelines (a
// constraint). Neither needs a platform permission: a preset belongs to a person or to a group, and
// who may write there is already answered by membership.
type Service struct {
	repo *Repo
	// groups answers which spaces this person belongs to: a preset lives in one, and the list is
	// what they may read.
	groups GroupSpaces
}

// GroupSpaces is what a preset asks groups: where somebody may write, and which spaces they are in.
type GroupSpaces interface {
	MemberGroups(ctx context.Context, userID string) ([]domain.Group, error)
	CanSee(ctx context.Context, groupID, userID string) (bool, error)
	IsManager(ctx context.Context, groupID, userID string) (bool, error)
	VisibleTo(ctx context.Context, actor *domain.User) ([]string, error)
}

func New(repo *Repo, groups GroupSpaces) *Service {
	return &Service{repo: repo, groups: groups}
}

// List is one page of the library. `home` narrows it to one tree — the person's own, or a group's —
// and nil is every home the reader may install from. `query` is the library's search box.
func (s *Service) List(ctx context.Context, actor *domain.User, home *string, query string, page,
	pageSize int) (PresetListResult, error) {
	return s.ListByKind(ctx, actor, home, "", query, page, pageSize)
}

// ListByKind applies the Handbook category before counting and paginating its entries.
func (s *Service) ListByKind(ctx context.Context, actor *domain.User, home *string, kind domain.PresetKind,
	query string, page, pageSize int) (PresetListResult, error) {
	if kind != "" && !kind.Valid() {
		return PresetListResult{}, httpx.ValidationError(map[string]string{"kind": "Choose a playbook or guideline."})
	}
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return PresetListResult{}, err
	}
	return s.repo.ListPresets(ctx, PresetListParams{
		UserID: actor.ID, VisibleGroups: visible, Home: home,
		Query: strings.TrimSpace(query), Kind: kind, Page: page, PageSize: pageSize,
	})
}

// Get reads a preset independently of catalogue search and pagination.
func (s *Service) Get(ctx context.Context, actor *domain.User, id string) (*domain.Preset, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.GetPreset(ctx, id, actor.ID, visible)
	return item, presetFailure(err)
}

// Named resolves a key within one explicit home.
func (s *Service) Named(ctx context.Context, actor *domain.User, key, home string) (*domain.Preset, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.PresetInHome(ctx, actor.ID, key, home, visible)
	return item, presetFailure(err)
}

// Spaces is where this person may write a preset: their own space, plus every group they are in.
// The console draws the first itself — "personal" is a word, and words are the page's business.
func (s *Service) Spaces(ctx context.Context, actor *domain.User) ([]domain.Group, error) {
	return s.groups.MemberGroups(ctx, actor.ID)
}

func (s *Service) Create(ctx context.Context, actor *domain.User,
	in Input) (*domain.Preset, error) {
	fields := map[string]string{}
	kind := domain.PresetKind(strings.TrimSpace(in.Kind))
	key := strings.TrimSpace(in.Key)
	title := strings.TrimSpace(in.Title)
	body := in.Body
	validatePreset(fields, kind, key, title, body)

	home, err := presetHome(ctx, s.groups, actor, in.GroupID)
	if err != nil {
		return nil, err
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	item, err := s.repo.CreatePreset(ctx, Write{
		OwnerID: actor.ID, GroupID: home, Key: key, Kind: kind, Title: title, Body: body,
		Enabled: enabled,
	})
	if errors.Is(err, ErrKeyTaken) {
		return nil, httpx.ValidationError(map[string]string{
			"key": "This key is already used in this space.",
		})
	}
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string,
	in Input) (*domain.Preset, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.GetPreset(ctx, id, actor.ID, visible)
	if err != nil {
		return nil, presetFailure(err)
	}
	fields := map[string]string{}
	kind := domain.PresetKind(strings.TrimSpace(in.Kind))
	key := strings.TrimSpace(in.Key)
	title := strings.TrimSpace(in.Title)
	validatePreset(fields, kind, key, title, in.Body)
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	version := in.ExpectedVersion
	if version == 0 {
		version = current.Version
	}
	item, err := s.repo.UpdatePreset(ctx, id, Write{
		OwnerID: current.OwnerID, GroupID: current.GroupID, Key: key, Kind: kind,
		Title: title, Body: in.Body, Enabled: enabled,
	}, version)
	switch {
	case errors.Is(err, ErrKeyTaken):
		return nil, httpx.ValidationError(map[string]string{
			"key": "This key is already used in this space.",
		})
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	return item, nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return err
	}
	current, err := s.repo.GetPreset(ctx, id, actor.ID, visible)
	if err != nil {
		return presetFailure(err)
	}
	// A preset in a space is deleted by the person who made it, or by the person who made the space.
	if current.OwnerID != actor.ID {
		manager := false
		if current.GroupID != "" {
			var err error
			manager, err = s.groups.IsManager(ctx, current.GroupID, actor.ID)
			if err != nil {
				return err
			}
		}
		if !manager {
			return httpx.NewError(http.StatusForbidden, "forbidden",
				"Only the person who made this preset, or the person who made its space, can delete it.")
		}
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	switch err := s.repo.DeletePreset(ctx, id, expectedVersion); {
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case err != nil:
		return err
	}
	return nil
}

func validatePreset(fields map[string]string, kind domain.PresetKind, key, title, body string) {
	if !kind.Valid() {
		fields["kind"] = "A preset is a `playbook` or a `guideline`."
	}
	switch {
	case key == "":
		fields["key"] = "A key is required: it is what a conversation installs this by."
	case !presetKeyPattern.MatchString(key):
		fields["key"] = "Use 1-60 characters: lowercase letters, digits, dots, dashes and underscores."
	}
	switch {
	case title == "":
		fields["title"] = "A title is required."
	case len([]rune(title)) > presetTitleLimit:
		fields["title"] = fmt.Sprintf("Keep the title under %d characters.", presetTitleLimit)
	}
	if len([]rune(body)) > presetBodyLimit {
		fields["body"] = fmt.Sprintf("Keep the text under %d characters.", presetBodyLimit)
	}
}

// presetHome resolves which space a preset is written into. A group the caller is not in is not found
// rather than forbidden: a space you cannot see should not become visible by being named.
func presetHome(ctx context.Context, spaces GroupSpaces, actor *domain.User,
	groupID *string) (string, error) {
	if groupID == nil || strings.TrimSpace(*groupID) == "" {
		return "", nil
	}
	seen, err := spaces.CanSee(ctx, *groupID, actor.ID)
	if err != nil {
		return "", err
	}
	if !seen {
		return "", httpx.ErrNotFound
	}
	return *groupID, nil
}

func presetFailure(err error) error {
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}

// ByKey is one preset by the name a person typed or a model named. Resolving it is this module's
// job; deciding to install it is the conversation's.
func (s *Service) ByKey(ctx context.Context, actor *domain.User,
	key string) (*domain.Preset, error) {
	visible, err := s.groups.VisibleTo(ctx, actor)
	if err != nil {
		return nil, err
	}
	preset, err := s.repo.PresetByKey(ctx, actor.ID, strings.TrimSpace(key), visible)
	if err != nil {
		return nil, presetFailure(err)
	}
	return preset, nil
}
