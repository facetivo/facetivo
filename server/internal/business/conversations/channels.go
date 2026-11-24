package conversations

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

const channelConditionLimit = 2000

// Channels is every way this conversation may send, in the order they were bound.
func (s *Service) Channels(ctx context.Context, actor *domain.User,
	conversationID string) ([]domain.ConversationChannel, error) {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	return s.repo.Channels(ctx, conversationID)
}

// BindChannel adds a channel to the conversation, or updates the condition of the same destination.
// A conversation may have many; the condition is what tells the run which one fits.
func (s *Service) BindChannel(ctx context.Context, actor *domain.User, conversationID string,
	in domain.ConversationChannelInput) (*domain.ConversationChannel, error) {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	normalized, err := s.normalizeChannel(ctx, actor, in)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.BindChannel(ctx, conversationID, normalized)
	if err != nil {
		return nil, conversationFailure(err)
	}
	if err := s.ensureChannelTool(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Service) UpdateChannel(ctx context.Context, actor *domain.User, conversationID, id string,
	in domain.ConversationChannelInput) (*domain.ConversationChannel, error) {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	normalized, err := s.normalizeChannel(ctx, actor, in)
	if err != nil {
		return nil, err
	}
	item, err := s.repo.UpdateChannel(ctx, conversationID, id, normalized)
	if err != nil {
		return nil, conversationFailure(err)
	}
	return item, nil
}

func (s *Service) DeleteChannel(ctx context.Context, actor *domain.User, conversationID, id string) error {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return err
	}
	if err := s.repo.DeleteChannel(ctx, conversationID, id); err != nil {
		return conversationFailure(err)
	}
	return nil
}

func (s *Service) normalizeChannel(ctx context.Context, actor *domain.User,
	in domain.ConversationChannelInput) (domain.ConversationChannelInput, error) {
	fields := map[string]string{}
	condition := strings.TrimSpace(in.Condition)
	if condition == "" {
		fields["condition"] = "Say when this channel should be used."
	} else if utf8.RuneCountInString(condition) > channelConditionLimit {
		fields["condition"] = "Keep the condition under 2000 characters."
	}
	if s.connectors == nil {
		return domain.ConversationChannelInput{}, httpx.ValidationError(map[string]string{
			"channelId": "Channels are not available in this build.",
		})
	}
	channelID := strings.TrimSpace(in.ChannelID)
	if channelID == "" {
		fields["channelId"] = "Choose a channel."
	} else if connector, err := s.connectors.Connector(ctx, channelID, actor.ID); err != nil {
		fields["channelId"] = "Choose a channel you own."
	} else if !connector.Enabled {
		fields["channelId"] = "That channel is disabled."
	} else {
		chatType, chatID := strings.TrimSpace(in.ChatType), strings.TrimSpace(in.ChatID)
		if connector.Kind != "wecom" {
			chatType, chatID = "webhook", ""
		} else if (chatType != "single" && chatType != "group") || chatID == "" {
			fields["chatId"] = "Choose a chat to send to."
		} else {
			known, err := s.connectors.KnownDestination(ctx, connector.ID, chatType, chatID)
			if err != nil {
				fields["chatId"] = "Could not read this channel's destinations."
			} else if !known || !channelAllows(connector, chatType, chatID) {
				fields["chatId"] = "Choose a chat this channel is allowed to use."
			}
		}
		if len(fields) == 0 {
			return domain.ConversationChannelInput{
				ChannelID: connector.ID, ChatType: chatType, ChatID: chatID, Condition: condition,
			}, nil
		}
	}
	if len(fields) > 0 {
		return domain.ConversationChannelInput{}, httpx.ValidationError(fields)
	}
	return domain.ConversationChannelInput{}, httpx.ValidationError(fields)
}

func channelAllows(c *domain.Connector, chatType, chatID string) bool {
	if c.IM == nil {
		return false
	}
	allowed := c.IM.AllowedUsers
	if chatType == "group" {
		allowed = c.IM.AllowedChats
	}
	if len(allowed) == 0 {
		return true
	}
	for _, item := range allowed {
		if item == chatID {
			return true
		}
	}
	return false
}

// ensureChannelTool grants the send tool to a conversation whose allowlist was copied before the
// channel existed. A nil list already means every tool.
func (s *Service) ensureChannelTool(ctx context.Context, actor *domain.User, conversationID string) error {
	conversation, err := s.Get(ctx, actor, conversationID)
	if err != nil {
		return err
	}
	if conversation.Tools == nil {
		return nil
	}
	tools := make([]string, 0, len(conversation.Tools)+1)
	tools = append(tools, conversation.Tools...)
	for _, name := range tools {
		if name == "channel_send" {
			return nil
		}
	}
	tools = append(tools, "channel_send")
	if err := s.repo.SetConversationTools(ctx, conversationID, tools); err != nil {
		if errors.Is(err, platformdb.ErrNotFound) {
			return httpx.ErrNotFound
		}
		return err
	}
	return nil
}
