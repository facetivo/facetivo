package conversations

import (
	"context"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// withInstalled is the system message: sections, appended in the order that decides which one wins.
//
//  1. the space — how this team works, said once for the space
//  2. the agent — who is answering, and how
//  3. the installed presets — what this thread is doing
//
// They are appended, not alternatives: an empty section contributes nothing and the rest still
// stands. A later section is the more specific one and is expected to refine what came before, but
// it cannot revoke anything the platform grants — the tool contract is not in this text at all.
//
// A section that fails to read contributes nothing rather than failing the turn: a prompt is not
// the place to discover that somebody tidied up their space.
func (s *Service) withInstalled(ctx context.Context,
	conversation *domain.Conversation) string {
	space := ""
	if conversation.GroupID != "" && s.spaces != nil {
		if text, err := s.spaces.InstructionsOf(ctx, conversation.GroupID); err == nil {
			space = text
		}
	}
	installed := ""
	if s.presets != nil {
		if assembly, err := s.repo.ConversationAssembly(ctx, conversation.ID); err == nil {
			if text, err := s.presets.Installed(ctx, assembly); err == nil {
				installed = text
			}
		}
	}
	return assembleInstructions(space, conversation.SystemPrompt, installed)
}

// assembleInstructions is the order itself, in one place: the space, then the agent, then what this
// thread installed. It takes the three texts rather than the services so that the order can be read
// — and tested — without a database.
func assembleInstructions(space, agent, installed string) string {
	return joinSections([]string{space, agent, installed})
}

// joinSections is the whole assembly rule: drop what is empty, keep the order, separate with a blank
// line. One function so that the order is stated once rather than remembered at each call.
func joinSections(sections []string) string {
	kept := make([]string, 0, len(sections))
	for _, section := range sections {
		if trimmed := strings.TrimSpace(section); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.Join(kept, "\n\n")
}
