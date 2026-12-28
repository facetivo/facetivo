package conversations

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

func testStep(window int, history ...domain.Message) *stepContext {
	p := &stepContext{conversation: &domain.Conversation{ContextWindow: window, ModelID: "qwen4", Provider: "a"}, counter: counterFor("qwen4"), system: "system", history: store.RequestHistory{Messages: history}}
	p.assemble(history)
	return p
}

func TestEstimateMeasuresWhatWillBeSent(t *testing.T) {
	p := testStep(32768, domain.Message{Role: domain.RoleUser, Content: "check"}, domain.Message{Role: domain.RoleReasoning, Content: "old"}, domain.Message{Role: domain.RoleUser, Content: "query"})
	if p.usage.Reasoning != 0 || p.usage.System <= 0 || p.usage.Used <= 0 || p.usage.Measured {
		t.Fatalf("initial estimate %+v", p.usage)
	}
	base := p.raw
	p.history.Calibration = store.Calibration{ModelID: "qwen4", ProviderID: "a", Tokens: base + 3, Estimated: base}
	p.history.Messages = append(p.history.Messages,
		domain.Message{Role: domain.RoleReasoning, Content: "current"},
		domain.Message{Role: domain.RoleAssistant, Content: "reply with a chart " + strings.Repeat("123", 500)},
		domain.Message{Role: domain.RoleToolCall, ID: "x"},
		domain.Message{Role: domain.RoleToolResult, ToolCallID: "x", Content: strings.Repeat("1234", 250)})
	p.history.Calls = map[string][]domain.ToolCall{"x": {{ID: "x", Name: "query", Arguments: `{"sql":"` + strings.Repeat("sql ", 550) + `"}`}}}
	p.tools = []domain.ToolSpec{{Name: "test", Description: "some instructions"}}
	p.assemble(p.history.Messages)
	u := p.usage
	if u.Used != p.raw+3 || u.LastPrompt != base+3 || !u.Measured || !u.Estimated || u.Tools <= 0 || u.ToolResults < 1000 || u.Reasoning == 0 || u.ToolCalls < 500 || u.Conversation < 1500 {
		t.Fatalf("projected=%+v raw=%d", u, p.raw)
	}
	if u.System+u.Tools+u.Conversation+u.ToolCalls+u.ToolResults+u.Attachments+u.Reasoning != u.Used {
		t.Fatal("parts do not add up")
	}
	p.conversation.Provider = "b"
	p.measure()
	if p.usage.Measured || p.usage.Used != p.raw {
		t.Fatal("cross-provider calibration")
	}
}

func TestCountersForTextImagesAndDenseNumbers(t *testing.T) {
	c := counterFor("gpt-4o")
	if c.codec == nil || c.count("hello world") != 2 || counterFor("gpt-4").codec == nil {
		t.Fatal("missing local tokenizer")
	}
	if c.count("") != 0 || estimateText("渠道", false) < 2 || estimateText("123456789", false) <= estimateText("abcdefghij", false) {
		t.Fatal("unexpected text weights")
	}
	u := c.measure([]provider.ChatMessage{{Role: "user", Content: strings.Repeat("ignored", 1000), Parts: []provider.Part{{Text: "hello"}, {Image: &provider.Image{Bytes: []byte("unknown")}}}}}, nil)
	if u.Attachments <= 0 || u.Conversation >= 100 {
		t.Fatalf("bad image measurement: %+v", u)
	}
}

func TestAHeavyMessageOutweighsManySmallSteps(t *testing.T) {
	h := []domain.Message{{Seq: 1, Role: domain.RoleUser, Content: strings.Repeat("123", 1000)}, {Seq: 2, Role: domain.RoleAssistant, Content: "ok"}, {Seq: 3, Role: domain.RoleUser, Content: "please continue"}}
	for i := 0; i < 20; i++ {
		h = append(h, domain.Message{Role: domain.RoleAssistant, Content: "ok"})
	}
	p := testStep(4096, h...)
	if p.usage.Used <= softLimit(4096) || p.chooseCut(3400) != 2 {
		t.Fatalf("price=%d cut=%d", p.usage.Used, p.chooseCut(3400))
	}
}

func TestCutPreservesQuestionAndWholeExchanges(t *testing.T) {
	one, two := 1, 2
	h := []domain.Message{{Role: domain.RoleUser, Seq: 1, Content: "never change the date"},
		{Role: domain.RoleReasoning, Seq: 2, StepIndex: &one, Content: strings.Repeat("123", 1200)},
		{Role: domain.RoleToolCall, Seq: 3, StepIndex: &one, ID: "x"},
		{Role: domain.RoleToolResult, Seq: 4, StepIndex: &one, ToolCallID: "x"},
		{Role: domain.RoleToolCall, Seq: 5, StepIndex: &one, ID: "y"},
		{Role: domain.RoleToolResult, Seq: 6, StepIndex: &one, ToolCallID: "y"},
		{Role: domain.RoleReasoning, Seq: 7, StepIndex: &two, Content: "latest"},
		{Role: domain.RoleToolCall, Seq: 8, StepIndex: &two, ID: "z"},
		{Role: domain.RoleToolResult, Seq: 9, StepIndex: &two, ToolCallID: "z"}}
	p := testStep(4096, h...)
	p.history.Calls = map[string][]domain.ToolCall{"x": {{ID: "x", Name: "x"}}, "y": {{ID: "y", Name: "y"}}, "z": {{ID: "z", Name: "z"}}}
	p.assemble(h)
	if at := p.chooseCut(3400); at != 6 {
		t.Fatalf("cut=%d", at)
	}
	kept := keptHistory(h, 6, &domain.Message{Role: domain.RoleUser, ReplacesThrough: 6, Content: "summary"})
	if len(kept) != 5 || turnInHand(kept) != 1 || kept[1].Content != h[0].Content || kept[2].Content != "latest" {
		t.Fatalf("kept=%+v", kept)
	}
	if len(thoughtless(h)) != 7 {
		t.Fatal("reasoning rows reached summary")
	}
}

func TestWindowGuardAndOversizedLastTool(t *testing.T) {
	p := testStep(4096, domain.Message{Role: domain.RoleUser, Content: "test"}, domain.Message{Role: domain.RoleToolResult, Content: strings.Repeat("渠道", 10000)})
	opts := provider.ChatOptions{MaxTokens: 10000}
	s := &Service{}
	if err := s.fitContext(t.Context(), nil, p, &opts); err != nil || !strings.Contains(p.messages[2].Content, "modelOmitted") || opts.MaxTokens+p.usage.Used > 4096 {
		t.Fatalf("usage=%+v max=%d err=%v", p.usage, opts.MaxTokens, err)
	}
	huge := testStep(4096, domain.Message{Role: domain.RoleUser, Content: strings.Repeat("1234", 2000)})
	if err := s.fitContext(t.Context(), nil, huge, &opts); err == nil {
		t.Fatal("sent oversized protected question")
	}
}

type summaryClient struct {
	provider.Client
	t *testing.T
}

func (s summaryClient) Stream(_ context.Context, _ string, m []provider.ChatMessage, opts provider.ChatOptions, _ func(provider.Delta) error) (provider.StreamResult, error) {
	for _, one := range m {
		if one.Reasoning != "" || one.ReasoningSignature != "" {
			s.t.Fatal("thought in summary")
		}
	}
	if opts.MaxTokens <= 0 || len(opts.Tools) > 0 || opts.ReasoningEffort != "" {
		s.t.Fatalf("unbounded summary: %+v", opts)
	}
	return provider.StreamResult{}, errors.New("summary failed")
}
func TestFailedSummaryDoesNotSubmitKnownOverflow(t *testing.T) {
	for _, size := range []int{3090, 3430} {
		p := testStep(4096, domain.Message{Role: domain.RoleUser, Content: strings.Repeat("1", size)}, domain.Message{Role: domain.RoleReasoning, Content: "discard this"}, domain.Message{Role: domain.RoleAssistant, Content: "reply"}, domain.Message{Role: domain.RoleUser, Content: "next"})
		err := (&Service{}).fitContext(t.Context(), summaryClient{t: t}, p, &provider.ChatOptions{})
		if (err == nil) != (p.usage.Used <= inputLimit(4096, 0)) {
			t.Fatalf("size=%d err=%v", size, err)
		}
	}
}

func TestSummaryMustBeUsableBeforeReplacingAnything(t *testing.T) {
	for _, kind := range []string{"empty", "ack", "punctuation", "length", "at-cap", "calls", "longer"} {
		t.Run(kind, func(t *testing.T) {
			p := testStep(4096, domain.Message{Role: domain.RoleUser, Seq: 1, Content: strings.Repeat("9", 3080)}, domain.Message{Role: domain.RoleAssistant, Seq: 2, Content: "ok"}, domain.Message{Role: domain.RoleUser, Seq: 3, Content: "continue"})
			before := p.usage
			called := false
			client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
				called = true
				value := "handoff"
				result := provider.StreamResult{}
				switch kind {
				case "empty":
					value = " "
				case "ack":
					value = "好的。"
				case "punctuation":
					value = "**...**"
				case "length":
					result.Limited = true
				case "at-cap":
					result.Usage.CompletionTokens = 409
				case "calls":
					result.ToolCalls = []domain.ToolCall{{Name: "unexpected"}}
				case "longer":
					value = strings.Repeat("9", 3100)
				}
				return result, emit(provider.Delta{Text: value})
			}}
			if err := (&Service{}).fitContext(t.Context(), client, p, &provider.ChatOptions{}); err != nil || !called || before != p.usage {
				t.Fatalf("summary handling called=%t err=%v usage=%+v", called, err, p.usage)
			}
		})
	}
}

func TestUserExcerptsPreserveCompleteCorrectionsWithinBudget(t *testing.T) {
	counter := counterFor("qwen4")
	h := []domain.Message{
		{Role: domain.RoleUser, ReplacesThrough: 1, Content: "model summary"},
		{Role: domain.RoleUser, Content: "only January"},
		{Role: domain.RoleToolResult, Content: "tool response"},
		{Role: domain.RoleUser, Content: "从2月开始\n" + strings.Repeat("record 1234\n", 500) + "更正为 21789"},
		{Role: domain.RoleAssistant, Content: "assistant response"},
		{Role: domain.RoleUser, Content: strings.Repeat("unprocessable", 1000)},
	}
	quotes := userExcerpts(h, counter, 96)
	for _, excluded := range []string{"model summary", "tool response", "record 1234", "assistant response", "unprocessable"} {
		if strings.Contains(quotes, excluded) {
			t.Fatal(quotes)
		}
	}
	if !strings.Contains(quotes, "only January") || !strings.Contains(quotes, "从2月开始") || strings.Index(quotes, "更正为 21789") <= strings.Index(quotes, "only January") || counter.count(quotes) > 96 {
		t.Fatal(quotes)
	}
	if userExcerpts(h, counter, 10) != "" {
		t.Fatal("quotes exceeded budget")
	}
}

func TestTurnPostgresCompactWithinTurnMatchesReload(t *testing.T) {
	ctx := t.Context()
	service, _, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	c.ContextWindow = 4096
	c.ModelID = "qwen4"
	const question = "Keep the January comparison. Never change the filter."
	if _, err := service.SubmitTurn(ctx, user, c.ID, SubmitTurnInput{ClientMessageID: "loop", Content: question}, "en"); err != nil {
		t.Fatal(err)
	}
	turn, err := service.repo.ClaimTurn(ctx)
	if err != nil || turn == nil {
		t.Fatal(err)
	}
	writer := store.WithTurnLease(ctx, turn)
	for step := 1; step <= 2; step++ {
		if err := service.repo.AdvanceTurn(writer, step); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"first", "second"} {
			call, err := service.repo.RecordToolCall(writer, c.ID, name, "{}")
			if err != nil {
				t.Fatal(err)
			}
			result := "latest"
			if step == 1 {
				result = strings.Repeat("4", 1590)
			}
			if err := service.repo.FinishToolCall(writer, call.ID, result, domain.ToolOK, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	p, err := service.prepareContext(writer, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
		return provider.StreamResult{Usage: domain.Usage{PromptTokens: 3350, CompletionTokens: 10}}, emit(provider.Delta{Text: "Initial check finished."})
	}}
	if err := service.fitContext(writer, client, p, &provider.ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := service.prepareContext(writer, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.messages, p.messages) || loaded.usage != p.usage || loaded.usage.Measured || loaded.history.Messages[0].ReplacesThrough == 0 || loaded.history.Messages[1].Content != question || len(loaded.history.Calls) != 2 {
		t.Fatalf("first=%+v reloaded=%+v", p.usage, loaded.usage)
	}
	if err := service.repo.FinishTurn(writer, turn, domain.TurnCompleted, "", ""); err != nil {
		t.Fatal(err)
	}
}

func TestTurnPostgresCompactKeepsCorrectionOmittedByModel(t *testing.T) {
	ctx := t.Context()
	s, _, user, c := serviceTurnFixture(t, "http://127.0.0.1:1")
	c.ContextWindow, c.ModelID = 4096, "qwen4"
	const latest = "Which threshold applies?"
	const edit = "更正，本周阈值为 21789。"
	first := "上周阈值为 12000。\n" + strings.Repeat("9", 3120) + "\n" + edit
	for _, text := range []string{first, latest} {
		if _, _, err := s.repo.BeginTurn(ctx, domain.Message{ConversationID: c.ID, Role: domain.RoleUser, Content: text}); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.prepareContext(ctx, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	client := stepClient{run: func(emit func(provider.Delta) error) (provider.StreamResult, error) {
		return provider.StreamResult{}, emit(provider.Delta{Text: "Historical records were received."})
	}}
	if err := s.fitContext(ctx, client, p, &provider.ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.prepareContext(ctx, user, c, "system", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := loaded.history.Messages
	if !reflect.DeepEqual(p.messages, loaded.messages) || len(h) != 2 || h[0].ReplacesThrough != 1 ||
		!strings.Contains(h[0].Content, edit) || strings.Contains(h[0].Content, latest) ||
		strings.Contains(h[0].Content, "99999") || h[1].Content != latest {
		t.Fatal("user correction or active question lost after compaction")
	}
}
