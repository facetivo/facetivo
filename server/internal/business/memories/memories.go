package memories

import (
	"context"
	"errors"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A memory is a note, so its size is a note's size: long enough for a paragraph of context,
// short enough that it is still a fact somebody can read at a glance.
const (
	maxMemoryRunes = 2000
)

type Service struct {
	repo *Repo
}

func New(repo *Repo) *Service {
	return &Service{repo: repo}
}

// List reads what this person has told the assistant to remember, one page at a time. Reading is not
// a capability: it is their own notes, and a person who cannot read their own notes has none.
func (s *Service) List(ctx context.Context, actor *domain.User, query string, page,
	pageSize int) (ListResult, error) {
	return s.repo.ListMemories(ctx, ListParams{
		OwnerID: actor.ID, Query: query, Page: page, PageSize: pageSize,
	})
}

func (s *Service) Create(ctx context.Context, actor *domain.User, content, conversationID string) (*domain.Memory, error) {
	trimmed, err := memoryText(content)
	if err != nil {
		return nil, err
	}
	return s.repo.CreateMemory(ctx, actor.ID, trimmed, conversationID)
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id, content string) (*domain.Memory, error) {
	trimmed, err := memoryText(content)
	if err != nil {
		return nil, err
	}
	memory, err := s.repo.UpdateMemory(ctx, actor.ID, id, trimmed)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return memory, err
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string) error {
	err := s.repo.DeleteMemory(ctx, actor.ID, id)
	if errors.Is(err, platformdb.ErrNotFound) {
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
