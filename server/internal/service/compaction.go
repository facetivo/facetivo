package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/provider"
)

// The instruction a compaction runs under. It is a briefing rather than a description, and
// every clause is the other thing that was tried: "what the next turn needs" instead of "what
// was discussed", because a summary of the discussion is a summary of the subject; the
// constraints named explicitly, because they are what a summariser drops first and what
// nothing later can recover; no narration, because "the user asked, then the assistant did"
// costs what facts cost and carries less.
const compactInstruction = `Summarise the conversation above so that it can be continued without it.

Write what the next turn needs and nothing else. In particular:

- What was asked for, and what was decided.
- Every constraint anybody stated: what has to be done, what must not be, what has to be true
  of the answer. These are the first thing a summary loses and the last thing a later turn can
  do without, so keep them close to how the person put them rather than paraphrasing — a
  constraint restated loosely is a constraint broken, and nothing later in the conversation can
  recover it.
- The facts that were established: numbers, names, filters, definitions, where data came from.
- Where the work stands, and what is still open.

Do not describe the conversation or narrate who said what. Do not greet, introduce, or explain
what you are doing. Write it as a briefing for whoever continues this work. Write in the
language the conversation is in.`

// What is written above the summary, and the reason it is not decoration: a summary with
// nothing said about it leaves its reader believing it is a normal message among normal
// messages. Then a person says "about that thing I mentioned earlier", the summary is silent,
// and a model that has just read a paragraph of confident statements answers anyway. Saying
// "these messages are gone, here is where to look for them" costs two lines and turns that
// into a question — which is an answer somebody can act on.
const compactionPreamble = `It is a summary: those messages are no longer part of this request, and nothing here can
recover them. If the person refers to something you cannot find here, do not reconstruct it. Three things reach what
this does not: the notes (note_search), which is where anything they asked to be kept was written down; memory_search,
which looks at what is remembered across conversations; and nothing else — so if it really is gone, say so plainly and
ask them to say it again. A guess that reads as a recollection is worse for them than a question.`

const compactionOpening = "[%d earlier messages were replaced by the summary below. "

// carried is how many characters of conversation one request would carry. Characters rather
// than tokens because this process does not tokenise: the budget below is the conservative
// half of that trade.
// carried is what a request will actually hold, not what the transcript holds: a thought from an
// earlier run is kept for the reader and never sent, so charging the window for it would compact a
// conversation that still fits. What is measured here is the same history requestMessages builds.
func carried(history []domain.Message) int {
	total := 0
	at := turnInHand(history)
	for index, message := range history {
		if message.Role == domain.RoleReasoning && index < at {
			continue
		}
		total += len([]rune(message.Content))
	}
	return total
}

// turnInHand is where the turn being answered begins: everything from the last thing a person
// said onward. With nothing said at all, everything is an earlier turn.
func turnInHand(history []domain.Message) int {
	at := len(history)
	for index, message := range history {
		if message.Role == domain.RoleUser && message.ReplacesThrough == 0 {
			at = index
		}
	}
	return at
}

// historyBudget is how much conversation one request may carry before it is compacted.
//
// The window is in tokens and this file has no tokeniser, so the trigger has to be expressed in
// characters. The conversion is measured, not assumed: the endpoint reports what the last
// request cost, and the characters that produced it give the ratio for this conversation — in
// this language, with these tools. Three is right for English prose and wrong by a factor of
// two for Chinese, and the cost of getting it wrong is a compaction that never fires while the
// window fills.
//
// A quarter of the window is held back for the answer, which is not counted anywhere else.
func historyBudget(contextWindow, measuredTokens, measuredChars int) int {
	if contextWindow <= 0 {
		return 0
	}
	charsPerToken := 3.0
	if measuredTokens > 0 && measuredChars > 0 {
		measured := float64(measuredChars) / float64(measuredTokens)
		// A ratio outside this range is not a measurement of this conversation — an endpoint
		// that charges a flat prompt, a reply whose usage was estimated. Trusting it would make
		// the budget collapse and compact on every turn.
		if measured >= 1 && measured <= 6 {
			charsPerToken = measured
		}
	}
	target := float64(contextWindow) * 0.75
	return int(target * charsPerToken)
}

// compact replaces the older part of a conversation with a summary of itself.
//
// It runs before every step, so the summary is written before the request that would have been
// too large rather than after it failed. What it replaces is everything before the turn in
// hand — that is what keeps a compaction from taking away what the model is in the middle of
// reasoning about — unless the turn itself no longer fits, in which case the cut goes inside it
// and only the newest exchanges are kept.
//
// It is the only step here that calls a model, and it cannot be done with a rule: what makes
// a conversation long is not its words but what its words mean, and no filter can decide
// which of a hundred results a later question will need.
func (s *ConversationService) compact(ctx context.Context, conversation *domain.Conversation,
	client provider.Client, emit func(Event) error) error {
	measuredTokens, measuredChars, err := s.store.PromptCalibration(ctx, conversation.ID)
	if err != nil {
		return err
	}
	budget := historyBudget(conversation.ContextWindow, measuredTokens, measuredChars)
	if budget <= 0 {
		return nil
	}
	history, err := s.store.MessageHistory(ctx, conversation.ID)
	if err != nil {
		return err
	}
	if carried(history) <= budget {
		return nil
	}

	// Where the cut goes. Two cases, and the difference is whether the turn in hand can be
	// sent at all:
	//
	//  - the turn fits, so everything before it goes. That is the cheap case: the model keeps
	//    the whole of what it is working on and loses only what it finished;
	//  - the turn itself no longer fits — a long run interleaving tool calls can get there —
	//    and the cut has to go inside the turn. Only the newest exchanges are kept, and the
	//    question being answered survives in the summary rather than verbatim.
	at := turnInHand(history)
	if carried(history[at:]) > budget {
		at = startOfExchange(history, tailCut(history, budget))
		if at <= 0 {
			// One message is bigger than the whole window: there is nothing here to replace it
			// with, and a summary of it would be the same size. Let the request fail on its own.
			return nil
		}
	} else if at < len(history)/2 {
		// A compaction costs a call, so it has to buy something. Replacing a handful of
		// messages with a summary of them spends money to carry the same conversation; half is
		// a guess, and it is the safe direction of one.
		return nil
	}

	calls, err := s.store.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return err
	}
	asked := answeredOnly(requestMessages(compactInstruction, spokenOnly(history[:at]), calls))

	// Said before the call rather than after it: this is a whole model round trip on a
	// conversation that is already slow because it is long, and a reader watching a cursor
	// blink for twenty seconds has no way to tell it apart from a failure.
	if err := emit(Event{Compaction: CompactionStarted}); err != nil {
		return err
	}

	summary, usage, err := s.summarise(ctx, client, conversation, asked)
	if err != nil {
		slog.Warn("compaction failed", "conversation", conversation.ID, "error", err)
		return s.endCompaction(emit, err)
	}
	if summary == "" {
		slog.Warn("compaction produced nothing", "conversation", conversation.ID)
		// A model that answered with nothing has said nothing worth replacing anything with,
		// and a summary that says nothing would leave the conversation smaller and emptier.
		return s.endCompaction(emit, nil)
	}

	through := history[at-1].Seq
	content := fmt.Sprintf(compactionOpening, through) + compactionPreamble + "\n\n" + summary
	item, err := s.store.Summarise(ctx, conversation.ID, through, content,
		conversation.Provider, conversation.ModelID, usage)
	if err != nil {
		slog.Warn("writing the summary failed", "conversation", conversation.ID, "error", err)
		return s.endCompaction(emit, err)
	}
	// The client draws the seam from this row rather than waiting for its own refetch, which
	// only happens at the end of the turn: a compaction in step three would otherwise arrive
	// on screen after the answer it made room for.
	return emit(Event{Compaction: CompactionEnded, Summary: item})
}

// endCompaction closes the half a client was told about. It is separate because the failure
// it is usually called for is the one that most needs saying: an attempt that dies silently
// leaves a label on screen claiming work that is not happening.
func (s *ConversationService) endCompaction(emit func(Event) error, cause error) error {
	if err := emit(Event{Compaction: CompactionEnded}); err != nil && cause == nil {
		return err
	}
	return cause
}

// summarise is one call that returns what was said and what it cost, with no tools and no
// streaming to anybody: the answer is the whole of what is wanted from it.
func (s *ConversationService) summarise(ctx context.Context, client provider.Client,
	conversation *domain.Conversation, messages []provider.ChatMessage) (string, domain.Usage, error) {
	var said strings.Builder
	result, err := client.Stream(ctx, conversation.ModelID, messages, provider.ChatOptions{
		ReasoningEffort: string(conversation.ReasoningEffort),
		EchoReasoning:   true,
	}, func(delta provider.Delta) error {
		said.WriteString(delta.Text)
		return nil
	})
	if err != nil {
		return "", domain.Usage{}, fmt.Errorf("summarise: %w", err)
	}
	return strings.TrimSpace(said.String()), result.Usage, nil
}

// answeredOnly drops a result whose call is not in the request. A cut anywhere near a tool
// exchange can leave one behind — the call was in the part that got summarised — and every
// provider refuses a transcript that answers a call nobody made.
func answeredOnly(messages []provider.ChatMessage) []provider.ChatMessage {
	made := map[string]bool{}
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			made[call.ID] = true
		}
	}
	kept := make([]provider.ChatMessage, 0, len(messages))
	for _, message := range messages {
		if message.Role == "tool" && !made[message.ToolCallID] {
			continue
		}
		kept = append(kept, message)
	}
	return kept
}

// thoughtless is the same stretch of conversation with every turn's working-out taken out.
//
// A summary is a handover of what was said and decided, and how it was arrived at is not part of
// a handover: a summary that keeps the reasoning hands on the wrong half. It is also the one call
// where nothing in the transcript is being continued, so there is no turn in hand to protect —
// which is exactly the case `requestMessages` leaves alone for the runs that do continue.
//
// The copy is not decoration: the slice shares its array with the history the run is still using.
func thoughtless(history []domain.Message) []domain.Message {
	out := make([]domain.Message, len(history))
	copy(out, history)
	for index := range out {
		out[index].Reasoning = ""
	}
	return out
}

// tailCut is where a turn that does not fit has to be cut: the smallest prefix that leaves the
// rest under the budget.
//
// It never starts the kept part on a tool result — that answers a call which is now inside the
// summary, and every provider refuses a transcript that answers a call nobody made. Walking
// forward past such a message is also the right direction: the tail gets smaller, not larger.
func tailCut(history []domain.Message, budget int) int {
	at := len(history)
	tail := 0
	for index := len(history) - 1; index >= 0; index-- {
		tail += len([]rune(history[index].Content))
		if tail > budget {
			at = index + 1
			break
		}
		at = index
	}
	for at < len(history) && (history[at].Role == domain.RoleToolResult || history[at].Role == domain.RoleReasoning) {
		at++
	}
	if at >= len(history) {
		return 0
	}
	return at
}

// startOfExchange moves a cut to a place a request can begin: not at a tool's answer (a result
// with no call), not at a call (a call with no turn that asked), and not past the thought the turn
// it keeps was thinking with. A cut inside one of those is a request an endpoint refuses, and
// in-turn compaction is exactly the case that lands on them.
func startOfExchange(history []domain.Message, at int) int {
	if at <= 0 {
		return at
	}
	if at > len(history) {
		at = len(history)
	}
	// Keep the whole exchange that begins at or after the cut.
	for at < len(history) {
		switch history[at].Role {
		case domain.RoleToolResult, domain.RoleToolCall:
			at++
			continue
		}
		break
	}
	// And take back the thought the first kept turn was thinking with.
	for at > 0 && history[at-1].Role == domain.RoleReasoning {
		at--
	}
	return at
}

// spokenOnly is the conversation as a person took part in it.
func spokenOnly(history []domain.Message) []domain.Message {
	kept := make([]domain.Message, 0, len(history))
	for _, message := range history {
		switch message.Role {
		case domain.RoleReasoning, domain.RoleToolCall, domain.RoleToolResult:
			continue
		}
		kept = append(kept, message)
	}
	return kept
}
