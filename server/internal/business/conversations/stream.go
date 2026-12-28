package conversations

import (
	"context"
	"errors"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

// streamStep persists and compacts model output using the execution context.
func (s *Service) streamStep(ctx context.Context, client provider.Client, actor *domain.User,
	conversation *domain.Conversation, system string,
	options provider.ChatOptions, publish func(string)) (*domain.Message, provider.StreamResult, error) {
	req, err := s.prepareContext(ctx, actor, conversation, system, options.Tools)
	if err != nil {
		return nil, provider.StreamResult{}, err
	}
	if err = s.fitContext(ctx, client, req, &options); err != nil {
		return nil, provider.StreamResult{}, err
	}
	if conversation.ContextWindow > 0 && !conversation.ChannelPrivate {
		if err = s.repo.EmitContext(ctx, conversation.ID, &req.usage); err != nil {
			return nil, provider.StreamResult{}, err
		}
	}
	var chunkErr error
	// Each write has its own timeout to preserve received content after cancellation.
	writeCtx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	}

	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	watchStop := make(chan struct{})
	defer close(watchStop)
	go func() {
		ticker := time.NewTicker(cancelPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-watchStop:
				return
			case <-streamCtx.Done():
				return
			case <-ticker.C:
				pollCtx, cancelPoll := writeCtx()
				requested, err := s.repo.CancelConversation(pollCtx, conversation.ID)
				cancelPoll()
				if err == nil && requested {
					stopStream()
					return
				}
			}
		}
	}()

	rows := newSegments(s.repo, conversation.ID, writeCtx)
	result, streamErr := client.Stream(streamCtx, conversation.ModelID, req.messages, options,
		func(delta provider.Delta) error {
			// The working-out follows the answer's rule exactly: buffered, written down, and only
			// then sent. A reader who watched it arrive must not be the only one who has it —
			// before this, a step that died kept its answer and lost its thinking.
			if delta.Reasoning != "" {
				if err := rows.open(domain.RoleReasoning); err != nil {
					return err
				}
				rows.reasoning.WriteString(delta.Reasoning)
				if rows.reasoning.Len() >= chunkFlushBytes || time.Since(rows.reasoningAt) >= chunkFlushInterval {
					if _, err := rows.write(&rows.reasoning); err != nil {
						return err
					}
					rows.reasoningAt = time.Now()
				}
			}
			if delta.Text == "" {
				return nil
			}
			if err := rows.open(domain.RoleAssistant); err != nil {
				return err
			}
			rows.pending.WriteString(delta.Text)
			if publish != nil {
				publish(delta.Text)
			}
			if rows.pending.Len() < chunkFlushBytes && time.Since(rows.lastFlush) < chunkFlushInterval {
				return nil
			}
			_, err := rows.persist()
			return err
		})

	// Most steps record usage in the same transaction as the final segment.
	// Preserve a reported count even when there is no text or persistence
	// fails. Reusing the segment ID also covers an ambiguous commit.
	stored := false
	defer func() {
		if !stored {
			id := ""
			if rows.current != nil {
				id = rows.current.ID
			}
			s.repo.RecordUnstoredUsage(ctx, conversation.CreatedBy, conversation.ModelID, "reply", id, result.Usage)
		}
	}()

	// Whatever was still held when the stream ended goes out before the row does, or the last
	// quarter-second of thinking would simply be missing from what the reader saw.
	if err := rows.flushHeld(); err != nil {
		chunkErr = err
	}
	if result.ReasoningSignature != "" && rows.lastReasoning != nil {
		signing, cancel := writeCtx()
		err := s.repo.SetReasoningSignature(signing, rows.lastReasoning.ID, result.ReasoningSignature)
		cancel()
		if err != nil {
			chunkErr = err
		}
	}

	// The tail is stored before the compaction that needs it; telling the client is best
	// effort, because the stream is already over.
	if _, err := rows.persist(); err != nil {
		chunkErr = err
	}

	stopCtx, cancelStop := writeCtx()
	stopped, _ := s.repo.CancelConversation(stopCtx, conversation.ID)
	cancelStop()
	status := domain.MessageComplete
	errorCode := ""
	switch {
	case stopped:
		status, errorCode = domain.MessagePartial, "user_cancelled"
	case streamErr != nil:
		status, errorCode = domain.MessagePartial, upstreamCode(streamErr)
	}

	// Keep an empty assistant row for step usage when only tool calls were emitted.
	if rows.current == nil && len(result.ToolCalls) > 0 && !stopped && streamErr == nil {
		if err := rows.open(domain.RoleAssistant); err != nil {
			return nil, result, err
		}
	}

	if chunkErr != nil {
		return rows.lastAssistant, result, chunkErr
	}

	compactCtx, cancelCompact := writeCtx()
	defer cancelCompact()
	if rows.current != nil {
		text, err := s.repo.Chunks(compactCtx, rows.current.ID)
		if err != nil {
			return nil, result, err
		}
		compacted, err := s.repo.CompactMessage(compactCtx, rows.current.ID, store.Compact{
			Content:        text,
			Usage:          result.Usage,
			PromptEstimate: req.raw,
			ProviderID:     conversation.Provider,
			ErrorCode:      errorCode,
			Status:         status,
		}, rows.current.Version)
		if errors.Is(err, platformdb.ErrConflict) {
			compacted, err = s.repo.GetMessage(compactCtx, rows.current.ID)
		}
		if err != nil {
			return nil, result, err
		}
		stored = compacted.Usage == result.Usage
		if compacted.Role == domain.RoleAssistant {
			rows.lastAssistant = compacted
		}
	}
	if err := s.repo.TouchConversation(compactCtx, conversation.ID); err != nil {
		return rows.lastAssistant, result, err
	}
	// The next iteration publishes the complete tool batch once, after projection.
	if len(result.ToolCalls) == 0 && !conversation.ChannelPrivate {
		turn, err := s.repo.LatestTurn(compactCtx, conversation.ID)
		if err != nil {
			return rows.lastAssistant, result, err
		}
		usage, err := s.contextFor(compactCtx, actor, conversation, turn)
		if err != nil {
			return rows.lastAssistant, result, err
		}
		if err := s.repo.EmitContext(compactCtx, conversation.ID, usage); err != nil {
			return rows.lastAssistant, result, err
		}
	}
	if stopped {
		return rows.lastAssistant, result, ErrCancelled
	}
	return rows.lastAssistant, result, streamErr
}
