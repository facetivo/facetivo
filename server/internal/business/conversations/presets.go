package conversations

import (
	"context"
	"errors"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// resolvedPresets returns the active material in assembly order for both the prompt and picker.
func (s *Service) resolvedPresets(ctx context.Context, actor *domain.User, conversation *domain.Conversation) (domain.Assembly, []domain.Preset, error) {
	installed := []domain.Preset{}
	if s.presets == nil {
		return domain.Assembly{}, installed, nil
	}
	assembly, err := s.repo.ConversationAssembly(ctx, conversation.ID)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	if assembly.Empty() {
		return assembly, installed, nil
	}
	if conversation.GroupID != "" {
		if s.spaces == nil {
			return domain.Assembly{}, installed, nil
		}
		allowed, err := s.spaces.CanSee(ctx, conversation.GroupID, actor.ID)
		if err != nil || !allowed {
			return domain.Assembly{}, installed, err
		}
	}
	items, err := s.presets.Resolve(ctx, assembly)
	if err != nil {
		return domain.Assembly{}, nil, err
	}
	var active domain.Assembly
	for _, item := range items {
		if !item.Enabled || item.GroupID != conversation.GroupID || (item.GroupID == "" && item.OwnerID != actor.ID) {
			continue
		}
		if item.ID == assembly.Playbook {
			if item.Kind != domain.PresetPlaybook {
				continue
			}
			active.Playbook = item.ID
		} else {
			if item.Kind != domain.PresetGuideline {
				continue
			}
			active.Guidelines = append(active.Guidelines, item.ID)
		}
		installed = append(installed, item)
	}
	return active, installed, nil
}

// Assembly reports what this conversation has installed.
func (s *Service) Assembly(ctx context.Context, conversationID string) (domain.Assembly, error) {
	return s.repo.ConversationAssembly(ctx, conversationID)
}

func (s *Service) conversationForPreset(ctx context.Context, actor *domain.User, conversationID string) (*domain.Conversation, error) {
	if _, running := platformdb.LeaseOf(ctx); running {
		return s.ownedConversation(ctx, actor, conversationID)
	}
	return s.Get(ctx, actor, conversationID)
}

// Install puts one preset into the conversation's context and answers with the assembly as it now
// stands.
//
// Installing what is already installed changes nothing — not even the version — because the assembly
// is the prompt's prefix, and a prefix that moves every turn is a cache that never hits. That is also
// why this is safe for a model to call on a hunch: the worst it can do is name something twice.
func (s *Service) Install(ctx context.Context, actor *domain.User, conversationID,
	key string) (domain.Assembly, *domain.Preset, error) {
	conversation, err := s.conversationForPreset(ctx, actor, conversationID)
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
	conversation, err := s.conversationForPreset(ctx, actor, conversationID)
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
