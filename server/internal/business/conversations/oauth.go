package conversations

import (
	"context"
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func oauthAwait(call *domain.ToolCall) (tooling.Await, bool) {
	var await tooling.Await
	err := json.Unmarshal([]byte(call.Result), &await)
	return await, err == nil && await.Kind == "oauth" && await.ConnectionID != "" && await.ConnectionVersion > 0
}

func (s *Service) oauthInteraction(ctx context.Context, actor *domain.User, id string, version int64) (*domain.ToolCall, tooling.Await, error) {
	call, err := s.repo.GetToolCall(ctx, id)
	if err != nil {
		return nil, tooling.Await{}, turnError(err)
	}
	conversation, err := s.Get(ctx, actor, call.ConversationID)
	if err != nil {
		return nil, tooling.Await{}, err
	}
	await, ok := oauthAwait(call)
	if !ok || call.Status != domain.ToolAwaiting || call.Version != version || call.TurnID == "" {
		return nil, tooling.Await{}, httpx.ErrConflict
	}
	turn, err := s.repo.GetTurn(ctx, call.TurnID)
	if err != nil {
		return nil, tooling.Await{}, turnError(err)
	}
	if turn.ActorID != actor.ID || turn.Source != nil || turn.Status != domain.TurnWaiting {
		return nil, tooling.Await{}, httpx.ErrConflict
	}
	await.GroupID = conversation.GroupID
	return call, await, nil
}

func (s *Service) OAuthInteraction(ctx context.Context, actor *domain.User, id string, version int64) (tooling.Await, error) {
	_, await, err := s.oauthInteraction(ctx, actor, id, version)
	return await, err
}

func (s *Service) ResumeOAuth(ctx context.Context, actor *domain.User, id string, version int64) error {
	call, _, err := s.oauthInteraction(ctx, actor, id, version)
	if err != nil {
		return err
	}
	return turnError(s.repo.QueueOAuth(ctx, call, actor.ID, version))
}

func (s *Service) resumeOAuthCall(ctx context.Context, turn *domain.Turn, rt ToolRuntime) error {
	call, err := s.repo.TakeOAuth(ctx, turn)
	if err != nil || call == nil {
		return err
	}
	await, valid := oauthAwait(call)
	tool, found := rt.Tools.Get(call.Name)
	target, authorized := tool.(interface{ AuthorizationTarget() (string, int64) })
	if valid && !rt.Unattended && found && authorized {
		id, version := target.AuthorizationTarget()
		if id == await.ConnectionID && version == await.ConnectionVersion {
			if err := ctx.Err(); err != nil {
				return err
			}
			cancelled, err := s.repo.CancelConversation(ctx, turn.ConversationID)
			if err != nil {
				return err
			}
			if cancelled {
				return ErrCancelled
			}
			rt.ResumedAuthorization = true
			return s.invokeRecordedTool(ctx, rt, call, tool)
		}
	}
	return s.finishTool(ctx, turn.ConversationID, call.ID, `{"error":"The tool selection or connection changed during authorization. This operation was not sent."}`,
		domain.ToolFailed, "external_tool_changed")
}
