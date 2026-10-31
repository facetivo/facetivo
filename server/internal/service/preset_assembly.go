package service

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// Assembly reports what this conversation has installed.
func (s *PresetService) Assembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	return s.store.ConversationAssembly(ctx, conversationID)
}

// Install puts one preset into the conversation's context and answers with the assembly as it now
// stands.
//
// Installing what is already installed changes nothing — not even the version — because the assembly
// is the prompt's prefix, and a prefix that moves every turn is a cache that never hits. That is also
// why this is safe for a model to call on a hunch: the worst it can do is name something twice.
func (s *PresetService) Install(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, *domain.Preset, error) {
	preset, err := s.store.PresetByKey(ctx, actor.ID, strings.TrimSpace(key))
	if err != nil {
		return domain.Assembly{}, nil, presetFailure(err)
	}
	if !preset.Enabled {
		return domain.Assembly{}, nil, httpx.NewError(409, "preset_disabled",
			"that preset is turned off")
	}

	assembly, err := s.store.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, presetFailure(err)
	}
	if assembly.Holds(preset.ID) {
		return assembly, preset, nil
	}

	switch preset.Kind {
	case domain.PresetPlaybook:
		// Replacing, not stacking: a context runs one flow. The old one is not "removed" first — it
		// is simply what was in the slot.
		assembly.Playbook = preset.ID
	case domain.PresetGuideline:
		assembly.Guidelines = append(assembly.Guidelines, preset.ID)
	}
	if err := s.store.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, nil, presetFailure(err)
	}
	return assembly, preset, nil
}

// Drop takes one preset out. A key that is not installed is not an error: the caller wanted it gone
// and it is gone.
func (s *PresetService) Drop(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, error) {
	preset, err := s.store.PresetByKey(ctx, actor.ID, strings.TrimSpace(key))
	if errors.Is(err, store.ErrNotFound) {
		return s.store.ConversationAssembly(ctx, conversationID)
	}
	if err != nil {
		return domain.Assembly{}, err
	}

	assembly, err := s.store.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, presetFailure(err)
	}
	if !assembly.Holds(preset.ID) {
		return assembly, nil
	}
	if assembly.Playbook == preset.ID {
		assembly.Playbook = ""
	}
	kept := make([]string, 0, len(assembly.Guidelines))
	for _, one := range assembly.Guidelines {
		if one != preset.ID {
			kept = append(kept, one)
		}
	}
	assembly.Guidelines = kept
	if err := s.store.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, err
	}
	return assembly, nil
}

// Snapshot is what this conversation has installed, both as ids and as the presets themselves, so a
// page can draw what the prompt will actually contain rather than asking again per id.
func (s *PresetService) Snapshot(ctx context.Context,
	conversationID string) (domain.Assembly, []domain.Preset, error) {
	assembly, err := s.store.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, presetFailure(err)
	}
	ids := make([]string, 0, len(assembly.Guidelines)+1)
	if assembly.Playbook != "" {
		ids = append(ids, assembly.Playbook)
	}
	ids = append(ids, assembly.Guidelines...)
	items, err := s.store.PresetsByIDs(ctx, ids)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	byID := make(map[string]domain.Preset, len(items))
	for _, one := range items {
		byID[one.ID] = one
	}
	ordered := make([]domain.Preset, 0, len(ids))
	for _, id := range ids {
		if one, ok := byID[id]; ok {
			ordered = append(ordered, one)
		}
	}
	return assembly, ordered, nil
}

// Installed is the text the installed presets contribute to the prompt, in the order they are read:
// the flow first, then the constraints in the order they were installed.
//
// A preset that was deleted, disabled, or moved to a space this conversation cannot see contributes
// nothing — the alternative is a prompt that fails to build because somebody tidied up their space.
func (s *PresetService) Installed(ctx context.Context, conversationID string) (string, error) {
	assembly, err := s.store.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return "", nil
	}
	if assembly.Empty() {
		return "", nil
	}
	ids := make([]string, 0, len(assembly.Guidelines)+1)
	if assembly.Playbook != "" {
		ids = append(ids, assembly.Playbook)
	}
	ids = append(ids, assembly.Guidelines...)

	items, err := s.store.PresetsByIDs(ctx, ids)
	if err != nil {
		return "", err
	}
	byID := make(map[string]domain.Preset, len(items))
	for _, one := range items {
		byID[one.ID] = one
	}

	var sections []string
	if playbook, ok := byID[assembly.Playbook]; ok && playbook.Enabled {
		sections = append(sections, heading("Playbook", playbook)+body(playbook))
	}
	var guidelines []string
	for _, id := range assembly.Guidelines {
		if one, ok := byID[id]; ok && one.Enabled {
			guidelines = append(guidelines, heading("Guideline", one)+body(one))
		}
	}
	if len(guidelines) > 0 {
		// One section for all of them: they are read as a set of house rules rather than as separate
		// chapters, and the last one in it is the one that wins when two disagree.
		sections = append(sections, "## Guidelines\n\n"+strings.Join(guidelines, "\n\n"))
	}
	return strings.Join(sections, "\n\n"), nil
}

func heading(kind string, item domain.Preset) string {
	return "### " + kind + ": " + item.Title
}

func body(item domain.Preset) string {
	return "\n\n" + strings.TrimSpace(item.Body)
}
