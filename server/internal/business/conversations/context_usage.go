package conversations

import (
	"context"

	"github.com/facetivo/facetivo/server/internal/business/conversations/harness"
	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

type ContextUsage = domain.ContextUsage

// A snapshot uses the same projection and accounting as the executor. The
// executor uses its actual per-step tool list (including channel overrides).
func (s *Service) ContextUsage(ctx context.Context, actor *domain.User, id string) (*ContextUsage, error) {
	conversation, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	turn, err := s.repo.LatestTurn(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.contextFor(ctx, actor, conversation, turn)
}

func (s *Service) contextFor(ctx context.Context, actor *domain.User, c *domain.Conversation, turn *domain.Turn) (*ContextUsage, error) {
	var source *domain.TurnSource
	var extra string
	if turn != nil {
		source = turn.Source
		extra = turn.Instructions
	}
	tools, err := s.turnRegistry(ctx, actor, c, source, nil)
	if err != nil {
		return nil, err
	}
	resident, _, err := s.repo.ResidentTools(ctx, c.ID, toolResidencyTurns)
	if err != nil {
		return nil, err
	}
	specs := tools.Specs(resident)
	catalogue := tools.Catalogue()
	if turn != nil {
		for _, t := range turn.ChannelTools {
			specs = append(specs, t)
			catalogue = append(catalogue, tooling.Catalogue{Name: t.Name, Description: t.Description})
		}
	}
	instructions := tools.Instructions()
	if withoutCharts(c, source) {
		instructions = tools.InstructionsWithoutReplyCharts()
	}
	system := harness.Prompt(joinSections([]string{s.withInstalled(ctx, actor, c), extra}), catalogue, instructions, c.Asks && source == nil)
	req, err := s.prepareContext(ctx, actor, c, system, specs)
	if err != nil {
		return nil, err
	}
	return &req.usage, nil
}

// A step is assembled once. Its history is already scoped to the newest
// summary. Replanning a cut operates on these same inputs and never rebuilds
// tool registrations, reads images twice, or rewrites transcript messages.
type stepContext struct {
	conversation *domain.Conversation
	system       string
	tools        []domain.ToolSpec
	history      store.RequestHistory
	parts        map[string][]provider.Part
	evidence     string
	counter      *tokenCounter
	messages     []provider.ChatMessage
	raw          int
	usage        domain.ContextUsage
}

func (s *Service) prepareContext(ctx context.Context, actor *domain.User, c *domain.Conversation, system string, specs []domain.ToolSpec) (*stepContext, error) {
	history, err := s.repo.RequestHistory(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.stepBriefContext(ctx, actor, c, history.Messages)
	if err != nil {
		return nil, err
	}
	req := &stepContext{conversation: c, system: system, tools: specs, history: history, counter: counterFor(c.ModelID),
		parts: s.partsFor(ctx, actor, history.Messages), evidence: evidence}
	req.assemble(history.Messages)
	req.keepJustSavedPage()
	return req, nil
}

func (p *stepContext) assemble(history []domain.Message) {
	p.messages = requestMessages(p.system, history, p.history.Calls, p.parts, p.evidence)
	projectResults(p.messages, p.tools)
	p.measure()
	if w := p.conversation.ContextWindow; w > 0 && p.usage.Used > softLimit(w) {
		p.reduceResults(softLimit(w))
	}
}

func (p *stepContext) measure() {
	raw := p.counter.measure(p.messages, p.tools)
	p.raw = raw.Used
	p.usage = calibrated(raw, p.conversation, p.history.Calibration)
}
