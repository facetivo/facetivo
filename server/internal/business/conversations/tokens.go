package conversations

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"sync"
	"unicode"

	"github.com/tiktoken-go/tokenizer"

	"github.com/facetivo/facetivo/server/internal/business/conversations/store"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

// The vocabularies are embedded. Never send conversation text to a separate
// tokenizer service or fetch model files on the request path.
var (
	o200k  = sync.OnceValue(func() tokenizer.Codec { c, _ := tokenizer.Get(tokenizer.O200kBase); return c })
	cl100k = sync.OnceValue(func() tokenizer.Codec { c, _ := tokenizer.Get(tokenizer.Cl100kBase); return c })
)

type tokenCounter struct {
	codec tokenizer.Codec
	qwen  bool
	memo  map[string]int
}

func counterFor(model string) *tokenCounter {
	model = strings.ToLower(model)
	c := &tokenCounter{qwen: strings.Contains(model, "qwen"), memo: make(map[string]int)}
	// Qwen uses different merges and a single token per ASCII digit.
	// Use a multilingual vocabulary as a proxy, then correct numeric runs.
	// No provider files or remote tokenization are required.
	if c.qwen {
		c.codec = o200k()
		return c
	}
	for _, prefix := range []string{"gpt-4o", "chatgpt-4o", "gpt-4.1", "gpt-5", "o1", "o3", "o4"} {
		if model == prefix || strings.HasPrefix(model, prefix+"-") {
			c.codec = o200k()
			return c
		}
	}
	if model == "gpt-4" || strings.HasPrefix(model, "gpt-4-") || strings.HasPrefix(model, "gpt-3.5-turbo") {
		c.codec = cl100k()
	}
	return c
}

func (c *tokenCounter) count(text string) int {
	if text == "" {
		return 0
	}
	if n, ok := c.memo[text]; ok {
		return n
	}
	n := 0
	if c.codec != nil && len(text) <= 256<<10 {
		if size, err := c.codec.Count(text); err == nil {
			n = size
			if c.qwen {
				run := 0
				for i := 0; i < len(text); i++ {
					// Unlike o200k, Qwen keeps line breaks separate from
					// punctuation. This matters for long logs and SQL.
					if text[i] == '\n' && i > 0 && strings.ContainsRune(".,;:!?-)}]\"'`", rune(text[i-1])) {
						n++
					}
					if text[i] < '0' || text[i] > '9' {
						run = 0
						continue
					}
					if run%3 != 0 {
						n++
					}
					run++
				}
			}
		}
	}
	if n == 0 {
		n = estimateText(text, c.qwen)
	}
	if len(text) <= 65536 && len(c.memo) < 512 {
		c.memo[text] = n
	}
	return n
}

// A new result can be mostly digits even in an English or Chinese conversation.
// Price each run locally. Qwen's decimal tokens in particular are often single
// digits. Older prose must not determine the price of a new numeric table.
func estimateText(text string, qwen bool) int {
	units, letters, digits := 0, 0, 0
	for _, r := range text {
		if r >= '0' && r <= '9' {
			if qwen || digits%2 == 0 {
				units += 100
			}
			digits++
			letters = 0
			continue
		}
		digits = 0
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			if letters == 0 {
				units += 57
			}
			units += 13
			letters++
			continue
		}
		letters = 0
		switch {
		case r == ' ' || r == '\t':
			units += 5
		case r == '\n' || r == '\r':
			units += 42
		case r < 128:
			units += 61
		case unicode.Is(unicode.Han, r):
			units += 90
		case r > 0xffff:
			units += 250
		default:
			units += 105
		}
	}
	return (units + 99) / 100
}

// A vision model's patch count is an estimate. Base64 bytes are not tokens.
// Unknown image formats keep a reserve too.
func imageCost(img *provider.Image) int {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(img.Bytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 1536
	}
	patches := (uint64(cfg.Width) + 27) / 28 * ((uint64(cfg.Height) + 27) / 28)
	return int(min(patches, 16384)) + 96
}

func (c *tokenCounter) measure(messages []provider.ChatMessage, tools []domain.ToolSpec) domain.ContextUsage {
	var u domain.ContextUsage
	if c.qwen && len(tools) > 0 {
		// Qwen's tool template includes an example, the catalogue and
		// XML-style calls. Tool response IDs are absent from this template.
		u.Tools = 100
	}
	for _, t := range tools {
		overhead := 10
		if c.qwen {
			// The Jinja template prints schema keys and values with spaces.
			overhead = 18 + bytes.Count(t.Parameters, []byte(":")) + bytes.Count(t.Parameters, []byte(","))
		}
		u.Tools += overhead + c.count(t.Name) + c.count(t.Description) + c.count(string(t.Parameters))
	}
	for _, m := range messages {
		if m.Role == "assistant" && m.Content == "" && len(m.ToolCalls) == 0 && m.Reasoning == "" {
			continue
		}
		n := 5
		if len(m.Parts) == 0 {
			n += c.count(m.Content)
		} else {
			for _, p := range m.Parts {
				if p.Image != nil {
					u.Attachments += imageCost(p.Image)
				} else {
					n += c.count(p.Text)
				}
			}
		}
		switch m.Role {
		case "system":
			u.System += n
		case "tool":
			u.ToolResults += n
			if !c.qwen {
				u.ToolResults += c.count(m.ToolCallID)
			}
		default:
			u.Conversation += n
		}
		for _, call := range m.ToolCalls {
			args := call.Arguments
			if !json.Valid([]byte(args)) {
				args = "{}"
			}
			overhead := 20
			if !c.qwen {
				overhead = 8 + c.count(call.ID)
			}
			u.ToolCalls += overhead + c.count(call.Name) + c.count(args)
		}
		u.Reasoning += c.count(m.Reasoning) + c.count(m.ReasoningSignature)
	}
	u.Used = u.System + u.Tools + u.Conversation + u.ToolCalls + u.ToolResults + u.Attachments + u.Reasoning
	return u
}

// Anchor to the last comparable request, including reasoning-only steps.
// Cap correction for invalid/flat-rate reports and scale it down after a cut.
// Only the uncorrected estimate is saved with usage, avoiding feedback loops.
func calibrated(raw domain.ContextUsage, conversation *domain.Conversation, cal store.Calibration) domain.ContextUsage {
	raw.Window = conversation.ContextWindow
	raw.Estimated = true
	if cal.Tokens <= 0 || cal.ModelID != conversation.ModelID || (cal.ProviderID != "" && cal.ProviderID != conversation.Provider) {
		return raw
	}
	raw.Measured = true
	raw.LastPrompt = cal.Tokens
	if cal.Estimated <= 0 || raw.Used == 0 || cal.ProviderID != conversation.Provider {
		return raw
	}
	change := cal.Tokens - cal.Estimated
	if change > cal.Estimated/3 || change < -cal.Estimated/3 {
		return raw
	}
	change = change * min(raw.Used, cal.Estimated) / cal.Estimated
	total, adjusted := raw.Used, raw.Used+change
	// Cumulative rounding keeps the displayed shares additive.
	running := 0
	for _, part := range []*int{&raw.System, &raw.Tools, &raw.Conversation, &raw.ToolCalls, &raw.ToolResults, &raw.Reasoning, &raw.Attachments} {
		running += *part
		*part = running*adjusted/total - (running-*part)*adjusted/total
	}
	raw.Used = adjusted
	return raw
}
