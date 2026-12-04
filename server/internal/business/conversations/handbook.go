package conversations

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// HandbookDefaultsReader resolves workspace and agent selections at conversation creation and
// checks current publication and access when the saved Brief IDs are used.
type HandbookDefaultsReader interface {
	Effective(context.Context, *domain.User, string, string) (domain.HandbookDefaults, error)
	PublishedBriefMetadata(context.Context, *domain.User, string, []string) ([]domain.Brief, error)
}

func (s *Service) WithHandbookDefaults(handbook HandbookDefaultsReader) *Service {
	s.handbook = handbook
	return s
}

type HandbookBriefChoice struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Version int64  `json:"version"`
}

type ConversationHandbook struct {
	Assembly      domain.Assembly          `json:"assembly"`
	Installed     []domain.Preset          `json:"installed"`
	Defaults      *domain.HandbookDefaults `json:"defaults,omitempty"`
	DefaultBriefs []HandbookBriefChoice    `json:"defaultBriefs,omitempty"`
}

// Handbook returns the active instructions and the readable preferred references for a conversation.
func (s *Service) Handbook(ctx context.Context, actor *domain.User, id string) (ConversationHandbook, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return ConversationHandbook{}, err
	}
	assembly, installed, err := s.resolvedPresets(ctx, actor, conversation)
	if err != nil {
		return ConversationHandbook{}, err
	}
	briefs, err := s.defaultBriefMetadata(ctx, actor, conversation)
	if err != nil {
		return ConversationHandbook{}, err
	}
	result := ConversationHandbook{Assembly: assembly, Installed: installed}
	defaults := domain.HandbookDefaults{GuidelineIDs: []string{}, BriefIDs: []string{}}
	if assembly.Playbook == conversation.HandbookDefaults.PlaybookID {
		defaults.PlaybookID = assembly.Playbook
	}
	for _, id := range assembly.Guidelines {
		if slices.Contains(conversation.HandbookDefaults.GuidelineIDs, id) {
			defaults.GuidelineIDs = append(defaults.GuidelineIDs, id)
		}
	}
	for _, brief := range briefs {
		defaults.BriefIDs = append(defaults.BriefIDs, brief.ID)
		result.DefaultBriefs = append(result.DefaultBriefs, HandbookBriefChoice{ID: brief.ID, Title: brief.Title, Version: brief.Version})
	}
	if defaults.PlaybookID != "" || len(defaults.GuidelineIDs)+len(defaults.BriefIDs) > 0 {
		result.Defaults = &defaults
	}
	return result, nil
}

func (s *Service) defaultBriefMetadata(ctx context.Context, actor *domain.User, conversation *domain.Conversation) ([]domain.Brief, error) {
	if s.handbook == nil || len(conversation.HandbookDefaults.BriefIDs) == 0 {
		return nil, nil
	}
	return s.handbook.PublishedBriefMetadata(ctx, actor, conversation.GroupID, conversation.HandbookDefaults.BriefIDs)
}

func (s *Service) stepBriefContext(ctx context.Context, actor *domain.User, conversation *domain.Conversation, history []domain.Message) (string, error) {
	selected, err := s.currentBriefContext(ctx, actor, conversation, history)
	if err != nil {
		return "", err
	}
	defaults, err := s.defaultBriefContext(ctx, actor, conversation, history)
	if err != nil {
		return "", err
	}
	return joinSections([]string{selected, defaults}), nil
}

func (s *Service) defaultBriefContext(ctx context.Context, actor *domain.User, conversation *domain.Conversation, history []domain.Message) (string, error) {
	at := turnInHand(history)
	if at == len(history) || len(conversation.HandbookDefaults.BriefIDs) == 0 || s.tools == nil {
		return "", nil
	}
	if _, canRead := s.tools.For(conversation.Tools, conversation.Asks).Get(briefReadTool); !canRead {
		return "", nil
	}
	briefs, err := s.defaultBriefMetadata(ctx, actor, conversation)
	if err != nil {
		return "", err
	}
	type briefTitle struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	var preferred []briefTitle
	for _, brief := range briefs {
		if !slices.ContainsFunc(history[at].Briefs, func(ref domain.BriefReference) bool { return ref.ID == brief.ID }) {
			preferred = append(preferred, briefTitle{ID: brief.ID, Title: brief.Title})
		}
	}
	if len(preferred) == 0 {
		return "", nil
	}
	data, err := json.Marshal(preferred)
	if err != nil {
		return "", err
	}
	return "[Preferred published Handbook references for this conversation. Use brief_read to consult relevant entries before relying on them.]\n" + string(data), nil
}
