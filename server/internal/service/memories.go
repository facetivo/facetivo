package service

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// A memory is a note, so its size is a note's size: long enough for a paragraph of context,
// short enough that it is still a fact somebody can read at a glance.
const (
	maxMemoryRunes = 2000
	memoryListSize = 200
)

type MemoryService struct {
	store *store.Store
}

func NewMemoryService(s *store.Store) *MemoryService {
	return &MemoryService{store: s}
}

// List reads what this person has told the assistant to remember. Reading is not a
// capability: it is their own notes, and a person who cannot read their own notes has none.
func (s *MemoryService) List(ctx context.Context, actor *domain.User, query string) ([]domain.Memory, error) {
	return s.store.ListMemories(ctx, actor.ID, query, memoryListSize)
}

func (s *MemoryService) Create(ctx context.Context, actor *domain.User, content, conversationID string) (*domain.Memory, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermMemoriesWrite); err != nil {
		return nil, err
	}
	trimmed, err := memoryText(content)
	if err != nil {
		return nil, err
	}
	return s.store.CreateMemory(ctx, actor.ID, trimmed, conversationID)
}

func (s *MemoryService) Update(ctx context.Context, actor *domain.User, id, content string) (*domain.Memory, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermMemoriesWrite); err != nil {
		return nil, err
	}
	trimmed, err := memoryText(content)
	if err != nil {
		return nil, err
	}
	memory, err := s.store.UpdateMemory(ctx, actor.ID, id, trimmed)
	if errors.Is(err, store.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return memory, err
}

func (s *MemoryService) Delete(ctx context.Context, actor *domain.User, id string) error {
	if err := requireCapability(ctx, s.store, actor, domain.PermMemoriesWrite); err != nil {
		return err
	}
	err := s.store.DeleteMemory(ctx, actor.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}

// memoryText is what gets stored: trimmed, non-empty, and not a paragraph.
func memoryText(content string) (string, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return "", httpx.ValidationError(map[string]string{"content": "A memory needs something to remember."})
	}
	if len([]rune(trimmed)) > maxMemoryRunes {
		return "", httpx.ValidationError(map[string]string{"content": "A memory is a note, not a document: keep it under 2000 characters."})
	}
	return trimmed, nil
}
