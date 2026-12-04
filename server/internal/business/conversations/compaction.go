package conversations

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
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
- The facts that were established: numbers, names, filters, definitions, where data came from — and
  what a tool tried that did not work, so nobody has to try it again.
- For charts, record the subject, query filters or metric definitions, and the findings needed to
  continue. Describe them in prose and omit chart markup and bulk data rows.
- What is being worked on right now: the question in hand, what has been tried for it, and which of
  those tries answered it.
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

// What the summariser is told it is, at the top. Short on purpose: the instruction that matters is
// the one after the transcript, and two long instructions would compete.
const compactRole = "You write the briefing that replaces a work transcript."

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

// charsPerToken is how many characters of this conversation one token has cost, as measured by the
// endpoint itself on the last request. Three is the fallback for English prose and wrong by a factor
// of two for Chinese; a measurement outside the range below is not a measurement of this conversation
// — an endpoint that charges a flat prompt, a reply whose usage was estimated — and trusting it would
// collapse the budget and compact on every turn.
func charsPerToken(tokens, chars int) float64 {
	if tokens <= 0 || chars <= 0 {
		return 3
	}
	measured := float64(chars) / float64(tokens)
	if measured < 1 || measured > 6 {
		return 3
	}
	return measured
}

// estimateTokens is what the next request is expected to cost: the last request the endpoint
// measured, plus what has been written after the message it was measured on.
//
// The base is exact and already includes the system prompt and the tool schemas, which is why
// nothing here adds them: charging the window for a second copy of them would compact early for no
// reason. The delta is a few messages by construction — one step's worth — so the ratio it is
// converted with is the conversation's own, measured a moment ago.
func estimateTokens(history []domain.Message, calibration store.Calibration, ratio float64) int {
	if calibration.Tokens <= 0 {
		// Nothing measured yet: the first request of a conversation. There is no base to add to,
		// so the whole of what would be sent is estimated — and a conversation one step old is
		// nowhere near a window.
		return int(float64(carried(history)) / ratio)
	}
	delta := 0
	for _, message := range history {
		if message.Seq > calibration.Seq {
			delta += len([]rune(message.Content))
		}
	}
	return calibration.Tokens + int(float64(delta)/ratio) + 1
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
func (s *Service) compact(ctx context.Context, conversation *domain.Conversation,
	client provider.Client) error {
	calibration, err := s.repo.PromptCalibration(ctx, conversation.ID)
	if err != nil {
		return err
	}
	if conversation.ContextWindow <= 0 {
		return nil
	}
	history, err := s.repo.MessageHistory(ctx, conversation.ID)
	if err != nil {
		return err
	}
	// The window is in tokens, so the question "does this fit" is asked in tokens. The last request
	// the endpoint measured is the base — it counts the system prompt, the tool schemas and every
	// message, which is what the next request will also cost — and only what has been written since
	// that message is estimated. Estimating the whole transcript instead means converting characters
	// to tokens for text whose ratio nobody measured, which is how a conversation that fits gets
	// compacted.
	ratio := charsPerToken(calibration.Tokens, calibration.Chars)
	windowTokens := int(float64(conversation.ContextWindow) * 0.75)
	estimated := estimateTokens(history, calibration, ratio)
	if estimated <= windowTokens {
		return nil
	}
	// What the cut may keep, in the same characters `carried` counts.
	budget := int(float64(windowTokens) * ratio)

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

	// Said out loud because "why did this compact after ten tool calls" is answered by these numbers
	// and by nothing else: the window the conversation was made with, what the last request cost,
	// what has arrived since, and the ratio both of those hang on.
	slog.Info("compacting", "conversation", conversation.ID, "window", conversation.ContextWindow,
		"measured", calibration.Tokens, "estimated", estimated, "ratio", ratio,
		"carried", carried(history), "keeping", len(history)-at)

	calls, err := s.repo.ToolCallsByMessage(ctx, conversation.ID)
	if err != nil {
		return err
	}
	// What it reads is the whole of that stretch, tool calls and their results included. A
	// summariser shown only what the people said is a summariser that cannot report what the work
	// established: in a conversation that is mostly tools, the prose is a handful of "let me look"
	// lines, and a summary of those lines is those lines again.
	//
	// And it is asked at the end, as the last thing in the request, not in the system slot at the
	// top. A transcript that ends on an assistant note is a transcript a model continues: told
	// "summarise the above" before reading it, it answers with the next step of the work — which is
	// how a summary came back as one line of first person planning. Put after the transcript, the
	// same words are a question being answered, and there is nothing left to continue.
	// The summary describes the text of the transcript. Images stay in the original messages.
	asked := requestMessages(compactRole, history[:at], calls, nil, "")
	asked = append(asked, provider.ChatMessage{Role: "user", Content: compactInstruction})

	summary, usage, err := s.summarise(ctx, client, conversation, asked)
	if err != nil {
		slog.Warn("compaction failed", "conversation", conversation.ID, "error", err)
		return err
	}
	if summary == "" {
		slog.Warn("compaction produced nothing", "conversation", conversation.ID)
		// A model that answered with nothing has said nothing worth replacing anything with,
		// and a summary that says nothing would leave the conversation smaller and emptier.
		return nil
	}

	through := history[at-1].Seq
	content := fmt.Sprintf(compactionOpening, through) + compactionPreamble + "\n\n" + summary
	_, err = s.repo.Summarise(ctx, conversation.ID, through, content,
		conversation.Provider, conversation.ModelID, usage)
	if err != nil {
		slog.Warn("writing the summary failed", "conversation", conversation.ID, "error", err)
		return err
	}
	return err
}

// summarise is one call that returns what was said and what it cost, with no tools and no
// streaming to anybody: the answer is the whole of what is wanted from it.
func (s *Service) summarise(ctx context.Context, client provider.Client,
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
