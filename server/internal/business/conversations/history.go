package conversations

import (
	"encoding/json"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

// requestMessages is one stored conversation as a request carries it. Shared with compaction,
// because a summary written from a differently-shaped transcript is a summary of something
// else: the calls an earlier step asked for travel on the assistant turn that asked for them,
// and a tool result answering a call that is not there is refused by every provider. Keep the
// assistant's Markdown verbatim so past replies demonstrate the actual format of an answer.
func requestMessages(system string, history []domain.Message,
	calls map[string][]domain.ToolCall, parts map[string][]provider.Part, currentEvidence string) []provider.ChatMessage {
	messages := []provider.ChatMessage{{Role: "system", Content: system}}
	at := turnInHand(history)
	working, signature, asking := "", "", -1
	var askingTurn string
	var askingStep *int
	sameStep := func(m domain.Message) bool {
		if asking < 0 {
			return false
		}
		if m.TurnID == "" {
			return true
		}
		return askingTurn == m.TurnID && askingStep != nil && m.StepIndex != nil && *askingStep == *m.StepIndex
	}
	for index, m := range history {
		switch m.Role {
		case domain.RoleReasoning:
			if index >= at {
				working += m.Content
				if m.ReasoningSignature != "" {
					signature = m.ReasoningSignature
				}
			}
			if !sameStep(m) {
				asking = -1
			}
			continue
		case domain.RoleToolCall:
			made := calls[m.ID]
			if len(made) == 0 {
				var body struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				}
				_ = json.Unmarshal([]byte(m.Content), &body)
				if body.Name != "" {
					made = []domain.ToolCall{{ID: m.ID, Name: body.Name, Arguments: body.Arguments}}
				}
			}
			if len(made) == 0 {
				continue
			}
			if !sameStep(m) {
				asking = len(messages)
				messages = append(messages, provider.ChatMessage{Role: "assistant", Reasoning: working, ReasoningSignature: signature})
				working, signature = "", ""
				askingTurn, askingStep = m.TurnID, m.StepIndex
			}
			messages[asking].ToolCalls = append(messages[asking].ToolCalls, made...)
			continue
		}
		entry := provider.ChatMessage{Role: string(m.Role), Content: m.Content, Parts: parts[m.ID]}
		if m.Role == domain.RoleToolResult {
			entry.Role = "tool"
			entry.ToolCallID = m.ToolCallID
			asking = -1
		}
		if m.Role == domain.RoleUser {
			asking = -1
			references := currentEvidence
			if index != at || references == "" {
				references = historicalBriefText(m.Briefs)
			}
			if references != "" {
				entry.Content = joinSections([]string{entry.Content, references})
				if len(entry.Parts) > 0 {
					entry.Parts = append(entry.Parts, provider.Part{Text: references})
				}
			}
		}
		if m.Role == domain.RoleAssistant {
			entry.ToolCalls = append([]domain.ToolCall(nil), calls[m.ID]...)
			entry.Reasoning, entry.ReasoningSignature = working, signature
			if index >= at && m.Reasoning != "" {
				entry.Reasoning += m.Reasoning
				entry.ReasoningSignature = m.ReasoningSignature
			}
			working, signature = "", ""
			asking = len(messages)
			askingTurn, askingStep = m.TurnID, m.StepIndex
		}
		messages = append(messages, entry)
	}
	return messages
}
