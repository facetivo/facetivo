package conversations

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// The estimate is a measured base plus what arrived after it. Recounting the whole transcript would
// price text nobody measured — characters converted with a ratio that belongs to other text — and a
// conversation that fits would be compacted for it.
func TestEstimateHangsOnTheLastMeasurement(t *testing.T) {
	history := []domain.Message{
		{Seq: 1, Role: domain.RoleUser, Content: strings.Repeat("a", 300)},
		{Seq: 2, Role: domain.RoleAssistant, Content: strings.Repeat("b", 300)},
		{Seq: 3, Role: domain.RoleUser, Content: strings.Repeat("c", 300)},
		{Seq: 4, Role: domain.RoleToolResult, Content: strings.Repeat("d", 300)},
	}
	measured := store.Calibration{Tokens: 1000, Chars: 600, Seq: 2}
	if got := estimateTokens(history, measured, 3); got != 1000+100+100+1 {
		t.Fatalf("two messages of 300 characters at 3 per token is 200 tokens over the base: got %d", got)
	}

	// Nothing measured yet: everything is the delta, and a conversation one step old is nothing.
	if got := estimateTokens(history, store.Calibration{}, 3); got != 400 {
		t.Fatalf("with no measurement the whole transcript is the estimate: got %d", got)
	}

	// A message written before the measurement is already inside the base, and counting it twice is
	// how a window fills twice as fast as the conversation does.
	onlyOld := history[:2]
	if got := estimateTokens(onlyOld, measured, 3); got != 1001 {
		t.Fatalf("nothing new is one token of rounding: got %d", got)
	}
}

func TestChartRowsCountAgainstTheContextBudget(t *testing.T) {
	content := "```chart\n" + `{"data":{"columns":["region"],"rows":[["华东"]]}}` + "\n```"
	history := []domain.Message{{Seq: 2, Role: domain.RoleAssistant, Content: content}}
	chars := len([]rune(content))
	if got := carried(history); got != chars {
		t.Fatalf("chart contributes %d characters, want %d", got, chars)
	}
	calibration := store.Calibration{Tokens: 100, Seq: 1}
	if got, want := estimateTokens(history, calibration, 3), 101+chars/3; got != want {
		t.Fatalf("estimated %d tokens with the chart, want %d", got, want)
	}
}

// The ratio is this conversation's own, and a number that cannot be one is not used: an endpoint
// charging a flat prompt would otherwise shrink the budget on every turn.
func TestCharsPerTokenRefusesWhatIsNotAMeasurement(t *testing.T) {
	cases := []struct {
		tokens, chars int
		want          float64
	}{
		{1000, 3000, 3},
		{1000, 1500, 1.5},
		{0, 0, 3},
		{1000, 0, 3},
		{0, 1000, 3},
		{1000, 100, 3},   // 0.1: a flat prompt, not this text
		{1000, 90000, 3}, // 90: usage that was estimated, not measured
	}
	for _, one := range cases {
		if got := charsPerToken(one.tokens, one.chars); got != one.want {
			t.Fatalf("%d chars over %d tokens: want %v, got %v", one.chars, one.tokens, one.want, got)
		}
	}
}
