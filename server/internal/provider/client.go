package provider

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Client is one endpoint a conversation can talk to.
//
// Two wire shapes exist — the OpenAI-compatible one and Bedrock's own Converse — and everything above
// this interface is written against neither: a turn is deltas, tool calls and a usage count, and how
// a vendor spells them is this package's problem rather than the conversation's.
type Client interface {
	// Models lists what the endpoint serves, and doubles as the connectivity check.
	Models(ctx context.Context) ([]domain.RemoteModel, error)
	// Chat sends the smallest possible completion.
	Chat(ctx context.Context, model, prompt string, maxTokens int) (string, error)
	// Stream sends a completion and reports each delta as it arrives.
	Stream(ctx context.Context, model string, messages []ChatMessage, opts ChatOptions,
		emit func(Delta) error) (StreamResult, error)
}
