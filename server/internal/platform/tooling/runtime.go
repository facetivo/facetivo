package tooling

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Runtime is what a tool is allowed to touch while it runs: the conversation it is answering in,
// the scope that conversation works in, whose authority it acts under, and the run's own state.
//
// It travels in the context because a tool's signature is only (ctx, input): what it needs to know
// about this run is not part of its argument contract. Nothing here belongs to a particular domain,
// which is why a domain can read it without knowing about the others.
type Runtime struct {
	ConversationID string
	// GroupID is the scope this thread works in: a domain tool answers within it, so a run started
	// in a group is not handed another group's pages or datasets. Empty is the person's own.
	GroupID          string
	DataScopeAgentID string
	// AgentID is the source Agent, including those in personal workspaces.
	AgentID string
	// Turn is the seq of the message this run is answering: the clock residency is measured against.
	Turn int64
	// Actor is who is running: a domain tool answers for itself — permissions, ownership — and that
	// is the difference between a domain tool and a harness one.
	Actor      *domain.User
	Unattended bool
	// FreshData bypasses cached answers for a scheduled data check.
	FreshData bool
	// ToolCallID identifies the persisted invocation for tools that save a durable side effect.
	ToolCallID string
	// BindResult records the authorized query identity for later snapshot reads.
	// Only the conversation executor supplies it.
	BindResult           func(string)
	ResumedAuthorization bool
	// Locale is the interface language the request asked for, empty when it did not say.
	Locale string
	// Disclosed is each callable tool and its two turns: when it was first disclosed, and when it
	// was last touched. The second is the residency clock; the first is the order a request puts
	// the tools in, because that order is a cache prefix.
	Disclosed map[string]domain.ToolDisclosure
	// Schemas is where the arguments of a tool are read from, by name.
	Schemas map[string]domain.ToolSpec
	// Touch records that a tool was used on this turn. It is a function rather than a repository
	// because the run knows how residency is written and this package does not.
	Touch func(ctx context.Context, name string) error
}

type runtimeKey struct{}

// WithRuntime marks the context as one run: the values are read by every tool the run can call.
func WithRuntime(ctx context.Context, runtime Runtime) context.Context {
	return context.WithValue(ctx, runtimeKey{}, runtime)
}

// RuntimeFrom reads the run a tool is executing in.
func RuntimeFrom(ctx context.Context) (Runtime, bool) {
	runtime, ok := ctx.Value(runtimeKey{}).(Runtime)
	return runtime, ok
}
