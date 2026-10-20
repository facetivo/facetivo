package service

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/provider"
	"github.com/facetivo/facetivo/server/internal/store"
)

// ConversationService owns workbench threads. Access is by ownership, not by
// capability: a thread belongs to the person who started it.
type ConversationService struct {
	store     *store.Store
	providers *ProviderService
}

func NewConversationService(s *store.Store, providers *ProviderService) *ConversationService {
	return &ConversationService{store: s, providers: providers}
}

type CreateConversationInput struct {
	Title           string                 `json:"title"`
	ProviderID      string                 `json:"providerId"`
	ModelID         string                 `json:"modelId"`
	ContextWindow   int                    `json:"contextWindow"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    string                 `json:"systemPrompt"`
}

type UpdateConversationInput struct {
	Title           *string                 `json:"title"`
	ProviderID      *string                 `json:"providerId"`
	ModelID         *string                 `json:"modelId"`
	ContextWindow   *int                    `json:"contextWindow"`
	ReasoningEffort *domain.ReasoningEffort `json:"reasoningEffort"`
	SystemPrompt    *string                 `json:"systemPrompt"`
	ExpectedVersion int64                   `json:"expectedVersion"`
}

func (s *ConversationService) List(ctx context.Context, actor *domain.User) ([]domain.Conversation, error) {
	return s.store.ListConversations(ctx, actor.ID)
}

func (s *ConversationService) Get(ctx context.Context, actor *domain.User, id string) (*domain.Conversation, error) {
	item, err := s.store.GetConversation(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if item.CreatedBy != actor.ID {
		return nil, httpx.ErrNotFound
	}
	return item, nil
}

func (s *ConversationService) Create(ctx context.Context, actor *domain.User, in CreateConversationInput) (*domain.Conversation, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermConversationsCreate); err != nil {
		return nil, err
	}

	fields := map[string]string{}
	providerID := strings.TrimSpace(in.ProviderID)
	modelID := strings.TrimSpace(in.ModelID)
	title := strings.TrimSpace(in.Title)
	if providerID == "" {
		fields["providerId"] = "Pick a provider."
	}
	if modelID == "" {
		fields["modelId"] = "Pick a model."
	}
	if title == "" {
		title = "New conversation"
	}
	if !in.ReasoningEffort.Valid() {
		fields["reasoningEffort"] = "Unknown reasoning effort."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	item, err := s.store.CreateConversation(ctx, actor.ID, store.ConversationWrite{
		Title: title, ProviderID: providerID, ModelID: modelID,
		ContextWindow: in.ContextWindow, ReasoningEffort: in.ReasoningEffort,
		SystemPrompt: strings.TrimSpace(in.SystemPrompt),
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ValidationError(map[string]string{"providerId": "That provider no longer exists."})
	}
	return item, err
}

func (s *ConversationService) Update(ctx context.Context, actor *domain.User, id string, in UpdateConversationInput) (*domain.Conversation, error) {
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	next := store.ConversationWrite{
		Title: current.Title, ProviderID: current.Provider,
		ModelID: current.ModelID, ContextWindow: current.ContextWindow,
		ReasoningEffort: current.ReasoningEffort, SystemPrompt: current.SystemPrompt,
	}
	if in.Title != nil {
		if title := strings.TrimSpace(*in.Title); title != "" {
			next.Title = title
		}
	}
	if in.ProviderID != nil {
		next.ProviderID = strings.TrimSpace(*in.ProviderID)
	}
	if in.ModelID != nil {
		next.ModelID = strings.TrimSpace(*in.ModelID)
	}
	if in.ContextWindow != nil {
		next.ContextWindow = *in.ContextWindow
	}
	if in.ReasoningEffort != nil {
		if !in.ReasoningEffort.Valid() {
			return nil, httpx.ValidationError(map[string]string{
				"reasoningEffort": "Unknown reasoning effort.",
			})
		}
		next.ReasoningEffort = *in.ReasoningEffort
	}
	if in.SystemPrompt != nil {
		next.SystemPrompt = strings.TrimSpace(*in.SystemPrompt)
	}

	version := in.ExpectedVersion
	if version == 0 {
		version = current.Version
	}
	item, err := s.store.UpdateConversation(ctx, id, next, version)
	switch {
	case errors.Is(err, store.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	return item, nil
}

func (s *ConversationService) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	if err := requireCapability(ctx, s.store, actor, domain.PermConversationsDelete); err != nil {
		return err
	}
	current, err := s.Get(ctx, actor, id)
	if err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}
	err = s.store.DeleteConversation(ctx, id, expectedVersion)
	switch {
	case errors.Is(err, store.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, store.ErrNotFound):
		return httpx.ErrNotFound
	case err != nil:
		return err
	}
	return nil
}

func (s *ConversationService) Messages(ctx context.Context, actor *domain.User, id string) ([]domain.Message, error) {
	if _, err := s.Get(ctx, actor, id); err != nil {
		return nil, err
	}
	return s.store.Messages(ctx, id)
}

// Send appends the user's turn, streams the reply, then stores it. The user's
// message is persisted first: a failed upstream call should still leave what they
// typed in the transcript.
func (s *ConversationService) Send(ctx context.Context, actor *domain.User, id, text string, emit func(string) error) (*domain.Message, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	content := strings.TrimSpace(text)
	if content == "" {
		return nil, httpx.ValidationError(map[string]string{"content": "Say something first."})
	}

	userMessage, err := s.store.AppendMessage(ctx, domain.Message{
		ConversationID: id,
		Role:           domain.RoleUser,
		Content:        content,
		ModelID:        conversation.ModelID,
		ReasoningEffort: conversation.ReasoningEffort,
		ContextWindow:  conversation.ContextWindow,
	})
	if err != nil {
		return nil, err
	}
	_ = s.store.TouchConversation(ctx, id)

	history, err := s.store.Messages(ctx, id)
	if err != nil {
		return nil, err
	}

	messages := make([]provider.ChatMessage, 0, len(history)+1)
	if conversation.SystemPrompt != "" {
		messages = append(messages, provider.ChatMessage{Role: "system", Content: conversation.SystemPrompt})
	}
	for _, message := range history {
		messages = append(messages, provider.ChatMessage{
			Role:    string(message.Role),
			Content: message.Content,
		})
	}

	providerItem, err := s.providers.Get(ctx, conversation.Provider)
	if err != nil {
		return userMessage, err
	}
	client, err := s.providers.client(ctx, providerItem)
	if err != nil {
		return userMessage, err
	}

	reply, streamErr := client.Stream(ctx, conversation.ModelID, messages, provider.ChatOptions{
		MaxTokens:       maxOutputFor(providerItem, conversation.ModelID),
		ReasoningEffort: string(conversation.ReasoningEffort),
	}, emit)
	if streamErr != nil && reply == "" {
		return userMessage, streamErr
	}

	assistant, err := s.store.AppendMessage(ctx, domain.Message{
		ConversationID: id,
		Role:           domain.RoleAssistant,
		Content:        reply,
		ModelID:        conversation.ModelID,
		ReasoningEffort: conversation.ReasoningEffort,
		ContextWindow:  conversation.ContextWindow,
	})
	if err != nil {
		return userMessage, err
	}
	_ = s.store.TouchConversation(ctx, id)
	return assistant, streamErr
}

// maxOutputFor reads the ceiling off the provider's own model entry rather than
// guessing a constant.
func maxOutputFor(item *domain.Provider, modelID string) int {
	for _, model := range item.Models {
		if model.ID == modelID {
			return model.MaxOutputTokens
		}
	}
	return 0
}
