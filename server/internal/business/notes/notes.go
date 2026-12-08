package notes

import (
	"context"
	"errors"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A note is a conversation's scratchpad: it belongs to the thread, goes when the thread goes,
// and is never injected into a request. Finding one is a search — that is the difference
// between a note and a memory, and the reason a long conversation does not carry every note
// it ever wrote.
const (
	// maxNoteRunes is the same ceiling a memory has: a note is a scratchpad line, not a document.
	maxNoteRunes = 2000
)

type Service struct {
	repo *Repo
	// threads answers whose a conversation is. Notes have no capability of their own, so the
	// thread decides who may read what it wrote down.
	threads Threads
}

// Threads is the conversation question a note asks.
type Threads interface {
	GetConversation(ctx context.Context, id string) (*domain.Conversation, error)
}

func New(repo *Repo, threads Threads) *Service {
	return &Service{repo: repo, threads: threads}
}

// owned resolves the thread and checks it is the caller's. Notes have no capability of their
// own: whoever may read a conversation may read what it wrote down.
func (s *Service) owned(ctx context.Context, actor *domain.User, conversationID string) error {
	conversation, err := s.threads.GetConversation(ctx, conversationID)
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	// Agent tools access notes inside a fenced turn. Workbench requests have no turn lease.
	_, running := platformdb.LeaseOf(ctx)
	if conversation.CreatedBy != actor.ID || (conversation.ChannelPrivate && !running) {
		return httpx.ErrNotFound
	}
	return nil
}

func (s *Service) List(ctx context.Context, actor *domain.User, conversationID, query string,
	page, pageSize int) (ListResult, error) {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return ListResult{}, err
	}
	return s.repo.ListNotes(ctx, ListParams{
		ConversationID: conversationID, Query: query, Page: page, PageSize: pageSize,
	})
}

func (s *Service) Create(ctx context.Context, actor *domain.User, conversationID, content string) (*domain.Note, error) {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, httpx.ValidationError(map[string]string{"content": "A note needs something written in it."})
	}
	if len([]rune(trimmed)) > maxNoteRunes {
		return nil, httpx.ValidationError(map[string]string{"content": "A note is a line or two: keep it under 2000 characters."})
	}
	return s.repo.CreateNote(ctx, conversationID, trimmed)
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, conversationID, id string) error {
	if err := s.owned(ctx, actor, conversationID); err != nil {
		return err
	}
	err := s.repo.DeleteNote(ctx, conversationID, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	return err
}
