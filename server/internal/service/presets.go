package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

var presetKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,59}$`)

const (
	presetTitleLimit = 120
	presetBodyLimit  = 20000
)

// PresetInput is what the editor sends on one save. A present-but-empty groupId means the caller's own
// space, which is also what an absent one means: the two are the same answer written twice.
type PresetInput struct {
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
type PresetService struct {
	store *store.Store
}

func NewPresetService(s *store.Store) *PresetService {
	return &PresetService{store: s}
}

func (s *PresetService) List(ctx context.Context, actor *domain.User) ([]domain.Preset, error) {
	return s.store.ListPresets(ctx, actor.ID)
}

// Spaces is where this person may write a preset: their own space, plus every group they are in.
// The console draws the first itself — "personal" is a word, and words are the page's business.
func (s *PresetService) Spaces(ctx context.Context, actor *domain.User) ([]domain.Group, error) {
	return s.store.MemberGroups(ctx, actor.ID)
}

func (s *PresetService) Create(ctx context.Context, actor *domain.User,
	in PresetInput) (*domain.Preset, error) {
	fields := map[string]string{}
	kind := domain.PresetKind(strings.TrimSpace(in.Kind))
	key := strings.TrimSpace(in.Key)
	title := strings.TrimSpace(in.Title)
	body := in.Body
	validatePreset(fields, kind, key, title, body)

	home, err := presetHome(ctx, s.store, actor, in.GroupID)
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
	item, err := s.store.CreatePreset(ctx, store.PresetWrite{
		OwnerID: actor.ID, GroupID: home, Key: key, Kind: kind, Title: title, Body: body,
		Enabled: enabled,
	})
	if errors.Is(err, store.ErrPresetKeyTaken) {
		return nil, httpx.ValidationError(map[string]string{
			"key": "This key is already used in this space.",
		})
	}
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *PresetService) Update(ctx context.Context, actor *domain.User, id string,
	in PresetInput) (*domain.Preset, error) {
	current, err := s.store.GetPreset(ctx, id, actor.ID)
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
	item, err := s.store.UpdatePreset(ctx, id, store.PresetWrite{
		OwnerID: current.OwnerID, GroupID: current.GroupID, Key: key, Kind: kind,
		Title: title, Body: in.Body, Enabled: enabled,
	}, version)
	switch {
	case errors.Is(err, store.ErrPresetKeyTaken):
		return nil, httpx.ValidationError(map[string]string{
			"key": "This key is already used in this space.",
		})
	case errors.Is(err, store.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	return item, nil
}

func (s *PresetService) Delete(ctx context.Context, actor *domain.User, id string,
	expectedVersion int64) error {
	current, err := s.store.GetPreset(ctx, id, actor.ID)
	if err != nil {
		return presetFailure(err)
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	switch err := s.store.DeletePreset(ctx, id, expectedVersion); {
	case errors.Is(err, store.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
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
func presetHome(ctx context.Context, s *store.Store, actor *domain.User,
	groupID *string) (string, error) {
	if groupID == nil || strings.TrimSpace(*groupID) == "" {
		return "", nil
	}
	member, err := s.IsGroupMember(ctx, *groupID, actor.ID)
	if err != nil {
		return "", err
	}
	if !member {
		return "", httpx.ErrNotFound
	}
	return *groupID, nil
}

func presetFailure(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}
