package conversations

import (
	"context"
	"fmt"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type answerDeltaKey struct{}

const beginFinalAnswer = "begin_final_answer"

type finalAnswerStream struct {
	appendText func(string)
	active     bool
}

func (s *finalAnswerStream) tool() tooling.Tool {
	return tooling.Define(beginFinalAnswer,
		"Call once when ready to answer the user. Finish all lookups and actions first. In the next step, write the full user-facing answer as normal assistant text. This tool does not send any text.",
		func(context.Context, struct{}) (any, error) {
			s.active = true
			return "Write the final answer now. It will stream directly to the originating chat.", nil
		})
}

// newRuntime is one run's own state: what it has read the arguments of, and where to read
// them. Disclosure lives for the run rather than the conversation — a turn starts with the
// prompt's catalogue and reads what it needs.
//
// The registry is narrowed here, once, to the conversation's own allowlist and to whether it may
// ask. Everything downstream — the prompt, the request's tools, the two checks a call goes
// through — reads that one registry, so there is no second place for the answer to differ.
func (s *Service) newRuntime(ctx context.Context, conversation *domain.Conversation,
	actor *domain.User, turn *domain.Turn, turnTools []tooling.Tool) (ToolRuntime, error) {
	// What this conversation may still call, and which turn the clock is on. Residency is the
	// trade between two costs: a schema sent every step for a tool nobody calls, and a schema
	// bought again every turn for one that is in use.
	resident, sequence, err := s.repo.ResidentTools(ctx, conversation.ID, toolResidencyTurns)
	if err != nil {
		return ToolRuntime{}, err
	}
	var finalAnswer *finalAnswerStream
	if appendText, ok := ctx.Value(answerDeltaKey{}).(func(string)); ok {
		finalAnswer = &finalAnswerStream{appendText: appendText}
		turnTools = append(turnTools, finalAnswer.tool())
	}
	tools, err := s.turnRegistry(ctx, actor, conversation, turn.Source, turnTools)
	if err != nil {
		return ToolRuntime{}, err
	}
	var instructions []string
	// Reminders re-enter their conversation as new turns and use its existing reply route.
	if source := turn.Source; source != nil && !source.Test &&
		(source.Kind == "wecom" || (source.ReminderID != "" && conversation.ChannelPrivate)) {
		instructions = tools.InstructionsWithoutReplyCharts()
	} else {
		instructions = tools.Instructions()
	}
	return ToolRuntime{
		Runtime: tooling.Runtime{
			ConversationID:   conversation.ID,
			GroupID:          conversation.GroupID,
			DataScopeAgentID: conversation.DataScopeAgentID,
			AgentID:          conversation.AgentID,
			Actor:            actor,
			Unattended:       turn.Source != nil,
			FreshData:        turn.Source != nil && turn.Source.ReminderID != "",
			Disclosed:        resident,
			Turn:             sequence,
			Schemas:          tools.Schemas(),
			Locale:           turn.Locale,
			Touch: func(ctx context.Context, name string) error {
				return s.repo.TouchTool(ctx, conversation.ID, name, sequence, toolResidencyTurns)
			},
		},
		Tools:                   tools,
		toolInstructions:        instructions,
		integrationInstructions: turn.Instructions,
		finalAnswer:             finalAnswer,
	}, nil
}

func (s *Service) turnRegistry(ctx context.Context, actor *domain.User, conversation *domain.Conversation,
	source *domain.TurnSource, turnTools []tooling.Tool) (*tooling.ToolRegistry, error) {
	var external []tooling.Tool
	if s.externalTools != nil && len(conversation.ExternalTools) > 0 {
		var err error
		external, err = s.externalTools(ctx, actor, conversation, source)
		if err != nil {
			return nil, err
		}
	}
	return s.tools.ForTurn(conversation.Tools, conversation.Asks && source == nil, turnTools, external...), nil
}

// runSteps drives the model calls of one turn. It is shared by the paths that start a turn
// and the ones that resume a parked one: from here on they are the same thing.
func (s *Service) runSteps(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, options provider.ChatOptions, rt ToolRuntime) (*domain.Message, error) {
	id := conversation.ID
	_, asks := rt.Tools.Get("ask_user")
	var last *domain.Message
	finalAnswer := false
	for step := store.TurnStep(ctx); step < callBudget || finalAnswer; step++ {
		if err := ctx.Err(); err != nil {
			return last, err
		}
		requested, err := s.repo.CancelConversation(ctx, id)
		if err != nil {
			return last, err
		}
		if requested {
			return last, ErrCancelled
		}
		if err := s.repo.AdvanceTurn(ctx, step+1); err != nil {
			return last, err
		}
		actor, err := s.users.Get(ctx, rt.Actor.ID)
		if err != nil {
			return last, err
		}
		if actor.Status != domain.StatusActive {
			return last, httpx.ErrForbidden
		}
		rt.Actor = actor

		// Before every step, not only the first: a run grows between steps, and a step with
		// three tool results can be the one that no longer fits. What gets summarised is still
		// everything before the last thing the person said, so the work in hand stays whole.
		//
		// Best effort on purpose. A summary that could not be written leaves the conversation
		// as long as it was — the request that follows may fail on its own terms, which is a
		// failure the reader can see and retry. Losing the turn to housekeeping is worse.
		_ = s.compact(ctx, conversation, client)

		history, err := s.repo.MessageHistory(ctx, id)
		if err != nil {
			return last, err
		}

		// Both are rebuilt every step, and only one of them can change: the request's tools follow
		// what this run has read, while the prompt is the same text on every step — which is what
		// makes it a prefix a provider can keep.
		options.Tools = rt.Tools.Specs(rt.Disclosed)
		// Installed presets read as part of what the person configured: the flow says how to work,
		// the constraints say what the answer must look like, and the agent's own instructions come
		// first because they are the reason the conversation exists.
		system := harness.Prompt(joinSections([]string{s.withInstalled(ctx, actor, conversation), rt.integrationInstructions}),
			rt.Tools.Catalogue(), rt.toolInstructions, asks)

		var publish func(string)
		if finalAnswer {
			// A separate answer step guarantees that ordinary tool steps cannot publish
			// any provisional text. Keep a tool schema for providers that require one
			// when the prior messages contain tool results.
			options.Tools = []domain.ToolSpec{rt.Schemas[beginFinalAnswer]}
			system += "\n\nWrite only the final answer for the originating chat. Do not call any tools."
			publish = rt.finalAnswer.appendText
		}
		compacted, result, streamErr := s.streamStep(ctx, client, rt.Actor, conversation, system, history, options, publish)
		if compacted != nil {
			last = compacted
		}
		if streamErr != nil {
			return last, streamErr
		}
		if finalAnswer {
			if len(result.ToolCalls) > 0 {
				return last, fmt.Errorf("an additional tool call interrupted the final answer")
			}
			return last, nil
		}

		// No calls means the model is done talking; its text is already stored.
		if len(result.ToolCalls) == 0 {
			return last, nil
		}

		for _, call := range result.ToolCalls {
			toolErr := s.runTool(ctx, rt, id, step, call)
			contextErr := s.emitContext(ctx, id)
			if toolErr != nil {
				return last, toolErr
			}
			if contextErr != nil {
				return last, contextErr
			}
		}
		finalAnswer = rt.finalAnswer != nil && rt.finalAnswer.active
	}

	// Out of steps with work still on the table. Saying so is the difference between a run that
	// stopped and a run that looks like it vanished: the transcript ends with its tool calls and
	// no answer, which reads as a bug rather than as a limit.
	return last, fmt.Errorf("%w (%d model calls)", ErrBudget, callBudget)
}
