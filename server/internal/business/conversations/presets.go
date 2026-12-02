package conversations

import (
	"context"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Presets is what this thread has installed, both as the record and as the texts, so a page can
// draw what the prompt will contain without a second call per id.
func (s *Service) Presets(ctx context.Context,
	conversationID string) (domain.Assembly, []domain.Preset, error) {
	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	installed, err := s.presets.Resolve(ctx, assembly)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	return assembly, installed, nil
}

// Assembly reports what this conversation has installed.
func (s *Service) Assembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	return s.repo.ConversationAssembly(ctx, conversationID)
}

// Install puts one preset into the conversation's context and answers with the assembly as it now
// stands.
//
// Installing what is already installed changes nothing — not even the version — because the assembly
// is the prompt's prefix, and a prefix that moves every turn is a cache that never hits. That is also
// why this is safe for a model to call on a hunch: the worst it can do is name something twice.
func (s *Service) Install(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, *domain.Preset, error) {
	conversation, err := s.Get(ctx, actor, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	preset, err := s.presets.Named(ctx, actor, key, conversation.GroupID)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	if !preset.Enabled {
		return domain.Assembly{}, nil, httpx.NewError(409, "preset_disabled",
			"that preset is turned off")
	}

	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, nil, conversationFailure(err)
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
	if err := s.repo.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, nil, conversationFailure(err)
	}
	return assembly, preset, nil
}

// Drop takes one preset out. A key that is not installed is not an error: the caller wanted it gone
// and it is gone.
func (s *Service) Drop(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, error) {
	conversation, err := s.Get(ctx, actor, conversationID)
	if err != nil {
		return domain.Assembly{}, err
	}
	preset, err := s.presets.Named(ctx, actor, key, conversation.GroupID)
	if errors.Is(err, httpx.ErrNotFound) {
		return s.repo.ConversationAssembly(ctx, conversationID)
	}
	if err != nil {
		return domain.Assembly{}, err
	}

	assembly, err := s.repo.ConversationAssembly(ctx, conversationID)
	if err != nil {
		return domain.Assembly{}, conversationFailure(err)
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
	if err := s.repo.SetConversationAssembly(ctx, conversationID, assembly); err != nil {
		return domain.Assembly{}, err
	}
	return assembly, nil
}

// conversationFailure is the shape the thread's own reads fail in: a missing conversation is a 404,
// everything else is whatever the repository said.
