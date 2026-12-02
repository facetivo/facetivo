package conversations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// segments writes one step's output. A step can speak twice — thinking, then the answer — and
// each is its own row: the reader sees a block per role, and the row keeps what was said after
// the step is over.
//
// Text is batched into chunks so a token does not cost an INSERT, and the row is compacted from
// its chunks once the next role starts or the step ends.
type segments struct {
	repo     *store.Repo
	cid      string
	writeCtx func() (context.Context, context.CancelFunc)

	current       *domain.Message
	seq           int
	lastFlush     time.Time
	lastAssistant *domain.Message
	lastReasoning *domain.Message
	pending       strings.Builder
	reasoning     strings.Builder
	reasoningAt   time.Time
}

func newSegments(st *store.Repo, cid string, writeCtx func() (context.Context, context.CancelFunc)) *segments {
	return &segments{repo: st, cid: cid, writeCtx: writeCtx,
		lastFlush: time.Now(), reasoningAt: time.Now()}
}

// open switches to a row for this role, closing whatever was open first: the previous role's
// text belongs to the previous row.
func (s *segments) open(role domain.MessageRole) error {
	if s.current != nil && s.current.Role == role {
		return nil
	}
	if err := s.flushHeld(); err != nil {
		return err
	}
	if err := s.close(); err != nil {
		return err
	}
	ctx, cancel := s.writeCtx()
	opened, err := s.repo.OpenSegment(ctx, s.cid, role)
	cancel()
	if err != nil {
		return err
	}
	s.current, s.seq = opened, 0
	if role == domain.RoleAssistant {
		s.lastAssistant = opened
	} else if role == domain.RoleReasoning {
		s.lastReasoning = opened
	}
	return nil
}

// close folds the open row's chunks into the row itself.
func (s *segments) close() error {
	if s.current == nil {
		return nil
	}
	ctx, cancel := s.writeCtx()
	defer cancel()
	text, err := s.repo.Chunks(ctx, s.current.ID)
	if err != nil {
		return err
	}
	if _, err := s.repo.CompactMessage(ctx, s.current.ID, store.Compact{
		Content: text,
		Status:  domain.MessageComplete,
	}, s.current.Version); err != nil && !errors.Is(err, platformdb.ErrConflict) {
		return err
	}
	return nil
}

// write appends whatever the buffer holds as the next chunk.
func (s *segments) write(held *strings.Builder) (string, error) {
	if held.Len() == 0 || s.current == nil {
		return "", nil
	}
	text := held.String()
	s.seq++
	ctx, cancel := s.writeCtx()
	defer cancel()
	if err := s.repo.AppendChunk(ctx, s.current.ID, s.seq, text); err != nil {
		return "", err
	}
	held.Reset()
	return text, nil
}

// persist writes the answer buffer and remembers when it last reached the database, which is
// what the flush interval is measured from.
func (s *segments) persist() (string, error) {
	text, err := s.write(&s.pending)
	if err != nil {
		return "", err
	}
	if text != "" {
		s.lastFlush = time.Now()
	}
	return text, nil
}

// flushHeld writes whichever buffer the open row is fed by. It runs when a role changes and
// when the step ends, so the last partial interval is not lost.
func (s *segments) flushHeld() error {
	if s.current == nil {
		return nil
	}
	held := &s.pending
	if s.current.Role == domain.RoleReasoning {
		held = &s.reasoning
	}
	_, err := s.write(held)
	return err
}
