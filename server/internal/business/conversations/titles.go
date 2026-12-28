package conversations

import (
	"context"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/titles"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// nameInBackground puts the thread's own words in the title straight away, then lets a model
// replace them. A list of threads all called "New conversation" is worth nothing while the model
// thinks, and a model that never answers must not leave the thread nameless: the first line is
// already better than the placeholder, and it is what the reader wrote.
func (s *Service) nameInBackground(ctx context.Context, conversation *domain.Conversation, said string) {
	if !titles.Untitled(conversation) {
		return
	}
	// The turn's context ends when the turn does, and both writes outlive it. The lease goes with
	// it: by the time a title lands the turn may have released the very lease it would prove.
	detached := platformdb.WithoutLease(context.WithoutCancel(ctx))
	provisional := titles.Provisional(said)
	named := ""
	if provisional != "" {
		if err := s.repo.SetConversationTitle(detached, conversation.ID, provisional); err != nil {
			httpx.Logger(ctx).Warn("could not set the provisional title",
				"conversation_id", conversation.ID, "error", err)
			return
		}
		named = provisional
	}
	if s.titles == nil {
		return
	}
	go s.replaceTitle(detached, conversation.ID, conversation.CreatedBy, named, said)
}

// replaceTitle asks the model for a summary and swaps it in only if the title still reads as what
// was written before it — a person renaming the thread while the model thinks keeps their own.
func (s *Service) replaceTitle(ctx context.Context, conversationID, actorID, provisional, said string) {
	naming, done := context.WithTimeout(ctx, namingTimeout)
	defer done()
	generated := s.titles.Name(naming, said)
	s.repo.RecordUnstoredUsage(naming, actorID, generated.ModelID, "title", "", generated.Usage)
	title := generated.Text
	if title == "" {
		httpx.Logger(ctx).Warn("conversation keeps its own words: no title model, or it said nothing",
			"conversation_id", conversationID)
		return
	}
	if title == provisional {
		return
	}
	if _, err := s.repo.SetConversationTitleIf(naming, conversationID, provisional, title); err != nil {
		httpx.Logger(ctx).Warn("could not name the conversation",
			"conversation_id", conversationID, "error", err)
	}
}
