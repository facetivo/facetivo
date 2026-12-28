package conversations

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
	"github.com/google/uuid"
)

const MCPPersonalWorkspace = "personal"

type MCPWorkspace struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Tools []MCPTool `json:"tools"`
}

type MCPTool struct {
	Name                 string `json:"name"`
	Description          string `json:"description"`
	RequiresConversation bool   `json:"requiresConversation"`
}

func MCPRequiresConversation(name string) bool {
	switch name {
	case "note_search", "note_put", "note_forget", "preset_install", "preset_drop", "channel_send":
		return true
	default:
		return false
	}
}

func (s *Service) WithMCPExternalTools(resolve func(context.Context, *domain.User, string) ([]tooling.Tool, error)) *Service {
	s.mcpExternalTools = resolve
	return s
}

// MCPWorkspaces supplies OAuth consent choices for the caller's personal and visible workspaces.
func (s *Service) MCPWorkspaces(ctx context.Context, actor *domain.User) ([]MCPWorkspace, error) {
	if actor == nil || actor.ID == "" || actor.Status != domain.StatusActive {
		return nil, httpx.ErrForbidden
	}
	choices := []MCPWorkspace{{ID: MCPPersonalWorkspace, Name: "Personal workspace"}}
	if s.spaces != nil {
		teams, err := s.spaces.VisibleGroupRefs(ctx, actor)
		if err != nil {
			return nil, err
		}
		for _, team := range teams {
			choices = append(choices, MCPWorkspace{ID: team.ID, Name: team.Name})
		}
	}
	out := make([]MCPWorkspace, 0, len(choices))
	for _, choice := range choices {
		tools, err := s.MCPWorkspaceTools(ctx, actor, choice.ID)
		if err == httpx.ErrForbidden {
			// Workspace access can change between listing the teams and reading their tools.
			continue
		}
		if err != nil {
			return nil, err
		}
		choice.Tools = make([]MCPTool, 0, len(tools))
		for name, tool := range tools {
			choice.Tools = append(choice.Tools, MCPTool{
				Name: name, Description: tool.Description(), RequiresConversation: MCPRequiresConversation(name),
			})
		}
		slices.SortFunc(choice.Tools, func(a, b MCPTool) int { return strings.Compare(a.Name, b.Name) })
		out = append(out, choice)
	}
	return out, nil
}

// MCPWorkspaceTools lists current capabilities for a workspace. A conversation tool's
// concrete targets are resolved only when an owned conversation is selected.
func (s *Service) MCPWorkspaceTools(ctx context.Context, actor *domain.User, workspaceID string) (map[string]tooling.Tool, error) {
	groupID, err := s.mcpGroup(ctx, actor, workspaceID)
	if err != nil {
		return nil, err
	}
	ctx = workspace.WithGroup(ctx, groupID)
	var channels []tooling.Tool
	if s.channelTools != nil {
		channels = []tooling.Tool{mcpChannelSend(nil, nil)}
	}
	registry, err := s.mcpWorkspaceRegistry(ctx, actor, groupID, true, channels)
	if err != nil {
		return nil, err
	}
	tools := make(map[string]tooling.Tool)
	for _, entry := range registry.Catalogue() {
		tools[entry.Name], _ = registry.Get(entry.Name)
	}
	return tools, nil
}

func (s *Service) mcpGroup(ctx context.Context, actor *domain.User, workspaceID string) (string, error) {
	if actor == nil || actor.ID == "" || actor.Status != domain.StatusActive {
		return "", httpx.ErrForbidden
	}
	if workspaceID == MCPPersonalWorkspace {
		return "", nil
	}
	id, err := uuid.Parse(workspaceID)
	if err != nil || id.String() != workspaceID || s.spaces == nil {
		return "", httpx.ErrForbidden
	}
	visible, err := s.spaces.CanSee(ctx, workspaceID, actor.ID)
	if err != nil {
		return "", err
	}
	if !visible {
		return "", httpx.ErrForbidden
	}
	return workspaceID, nil
}

func (s *Service) mcpWorkspaceRegistry(ctx context.Context, actor *domain.User, groupID string,
	discovery bool, channels []tooling.Tool) (*tooling.ToolRegistry, error) {
	var external []tooling.Tool
	if s.mcpExternalTools != nil {
		var err error
		external, err = s.mcpExternalTools(ctx, actor, groupID)
		if err != nil {
			return nil, err
		}
	}
	return s.tools.ForTurn(s.mcpBuiltIns(nil, groupID, discovery), true, channels, external...), nil
}

func (s *Service) mcpBuiltIns(selection []string, groupID string, includeConversation bool) []string {
	names := make([]string, 0)
	for _, entry := range s.tools.Catalogue() {
		name := entry.Name
		if (selection != nil && !slices.Contains(selection, name)) ||
			(!includeConversation && MCPRequiresConversation(name)) ||
			(groupID != "" && strings.HasPrefix(name, "memory_")) {
			continue
		}
		names = append(names, name)
	}
	return names
}

// MCPRuntime applies current workspace access and any explicitly selected conversation's scope.
func (s *Service) MCPRuntime(ctx context.Context, actor *domain.User, workspaceID, conversationID, locale string) (ToolRuntime, error) {
	groupID, err := s.mcpGroup(ctx, actor, workspaceID)
	if err != nil {
		return ToolRuntime{}, err
	}
	ctx = workspace.WithGroup(ctx, groupID)
	runtime := tooling.Runtime{Actor: actor, GroupID: groupID, Locale: locale}
	if conversationID == "" {
		tools, err := s.mcpWorkspaceRegistry(ctx, actor, groupID, false, nil)
		if err != nil {
			return ToolRuntime{}, err
		}
		runtime.Schemas = tools.Schemas()
		return ToolRuntime{Runtime: runtime, Tools: tools}, nil
	}
	id, err := uuid.Parse(conversationID)
	if err != nil {
		return ToolRuntime{}, httpx.ErrNotFound
	}
	conversation, err := s.Get(ctx, actor, id.String())
	if err != nil {
		return ToolRuntime{}, err
	}
	if conversation.GroupID != groupID {
		return ToolRuntime{}, httpx.ErrForbidden
	}
	conversation.Tools = s.mcpBuiltIns(conversation.Tools, groupID, true)
	var channelTools []tooling.Tool
	if s.channelTools != nil {
		configured, err := s.channelTools(ctx, actor, conversation, nil)
		if err != nil {
			return ToolRuntime{}, err
		}
		var send tooling.Tool
		for _, tool := range configured {
			if tool.Name() == "channel_send" {
				send = tool
				break
			}
		}
		channelTools = []tooling.Tool{mcpChannelSend(s, send)}
	}
	// A conversation can narrow an external host's tools, but the host
	// still owns its transcript. Native result locators stay local.
	external, err := s.conversationExternalTools(ctx, actor, conversation, nil)
	if err != nil {
		return ToolRuntime{}, err
	}
	tools := s.tools.ForTurn(conversation.Tools, conversation.Asks, channelTools, external...)
	runtime.ConversationID = conversation.ID
	runtime.DataScopeAgentID = conversation.DataScopeAgentID
	runtime.AgentID = conversation.AgentID
	runtime.Schemas = tools.Schemas()
	return ToolRuntime{Runtime: runtime, Tools: tools}, nil
}

// InvokeMCPTool uses the same tool and asset services as the native loop. The external
// host owns its transcript, so saved objects have no native tool call as their origin.
func (s *Service) InvokeMCPTool(ctx context.Context, rt ToolRuntime, tool tooling.Tool, args json.RawMessage) (json.RawMessage, error) {
	_, builtIn := s.tools.Get(tool.Name())
	if _, allowed := rt.Schemas["object_put"]; builtIn && !allowed && askedToPut(string(args)).Put != nil {
		return nil, httpx.ErrForbidden
	}
	rt.Disclosed = make(map[string]domain.ToolDisclosure)
	ctx = workspace.WithGroup(ctx, rt.GroupID)
	value, err := tool.Invoke(tooling.WithRuntime(ctx, rt.Runtime), args)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if _, waiting := value.(tooling.Await); waiting || !builtIn {
		return payload, nil
	}
	return s.putIfAsked(ctx, rt, tool.Name(), "", string(args), payload), nil
}
