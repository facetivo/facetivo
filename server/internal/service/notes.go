package service

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// A note is a conversation's scratchpad: it belongs to the thread, goes when the thread goes,
// and is never injected into a request. Finding one is a search — that is the difference
// between a note and a memory, and the reason a long conversation does not carry every note
// it ever wrote.
const noteListSize = 200

type NoteService struct {
	store *store.Store
}

func NewNoteService(s *store.Store) *NoteService {
	return &NoteService{store: s}
}

// owned resolves the thread and checks it is the caller's. Notes have no capability of their
// own: whoever may read a conversation may read what it wrote down.
func (s *NoteService) owned(ctx context.Context, actor *domain.User, conversationID string) error {
	conversation, err := s.store.GetConversation(ctx, conversationID)
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if conversation.CreatedBy != actor.ID {
		return httpx.ErrNotFound
	}
	return nil
}

func (s *NoteService) List(ctx context.Context, actor *domain.User, conversationID, query string) ([]domain.Note, error) {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	return s.store.ListNotes(ctx, conversationID, query, noteListSize)
}

func (s *NoteService) Create(ctx context.Context, actor *domain.User, conversationID, content string) (*domain.Note, error) {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, httpx.ValidationError(map[string]string{"content": "A note needs something written in it."})
	}
	if len([]rune(trimmed)) > maxMemoryRunes {
		return nil, httpx.ValidationError(map[string]string{"content": "A note is a line or two: keep it under 2000 characters."})
	}
	return s.store.CreateNote(ctx, conversationID, trimmed)
}

func (s *NoteService) Delete(ctx context.Context, actor *domain.User, conversationID, id string) error {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return err
	}
	err := s.store.DeleteNote(ctx, conversationID, id)
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}
