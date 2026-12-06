package conversations

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// ContextUsage is how full the conversation's window is, and what fills it.
//
// The total is measured: an endpoint reports what the last request actually cost, and that is
// the only number here that is not an estimate. The split is apportioned across the parts by
// their share of the characters — there is no tokenizer in this process, and inventing one
// would make three numbers look as exact as the one they came from.
type ContextUsage = domain.ContextUsage

// ContextUsage reads the state of one conversation's window. It rebuilds the same three parts
// the next request would carry, so the ring answers "how full is this thread" rather than
// "what did the last call cost".
func (s *Service) ContextUsage(ctx context.Context, actor *domain.User,
	id string) (*ContextUsage, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.MessageHistory(ctx, id)
	if err != nil {
		return nil, err
	}

	usage := &ContextUsage{Window: conversation.ContextWindow}
	for index := len(items) - 1; index >= 0; index-- {
		if items[index].Role != domain.RoleAssistant && items[index].Role != domain.RoleReasoning {
			continue
		}
		if items[index].Usage.PromptTokens > 0 {
			usage.Used = items[index].Usage.PromptTokens
			usage.Measured = true
			break
		}
	}
	if !usage.Measured {
		return usage, nil
	}

	// The same two parts the request carries, built the same way a run builds them. The prompt is
	// a constant; the tools are not, and a resident schema is a real share of the window — a ring
	// drawn without it under-reports. The registry is the run's own: an agent that narrowed its
	// tools does not pay for the ones it left out, and the ring must say so.
	var source *domain.TurnSource
	if len(conversation.ExternalTools) > 0 {
		latest, err := s.repo.LatestTurn(ctx, id)
		if err != nil {
			return usage, err
		}
		if latest != nil {
			source = latest.Source
		}
	}
	tools, err := s.turnRegistry(ctx, actor, conversation, source, nil)
	if err != nil {
		return usage, err
	}
	resident, _, err := s.repo.ResidentTools(ctx, id, toolResidencyTurns)
	if err != nil {
		return usage, err
	}
	systemChars := len([]rune(harness.Prompt(s.withInstalled(ctx, actor, conversation), tools.Catalogue(),
		tools.Instructions(), conversation.Asks && source == nil)))
	toolsChars := 0
	for _, spec := range tools.Specs(resident) {
		toolsChars += len([]rune(spec.Name)) + len([]rune(spec.Description)) +
			len([]rune(string(spec.Parameters)))
	}
	calls, err := s.repo.ToolCallsByMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	evidence, err := s.stepBriefContext(ctx, actor, conversation, items)
	if err != nil {
		return nil, err
	}
	conversationChars := 0
	for _, item := range requestMessages("", items, calls, nil, evidence)[1:] {
		conversationChars += len([]rune(item.Content)) + len([]rune(item.Reasoning))
		for _, call := range item.ToolCalls {
			conversationChars += len([]rune(call.Name)) + len([]rune(call.Arguments))
		}
	}

	total := systemChars + toolsChars + conversationChars
	if total == 0 {
		return usage, nil
	}
	usage.System = usage.Used * systemChars / total
	usage.Tools = usage.Used * toolsChars / total
	usage.Conversation = usage.Used - usage.System - usage.Tools
	return usage, nil
}
