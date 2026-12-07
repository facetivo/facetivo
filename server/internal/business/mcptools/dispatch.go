package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type toolAccess struct {
	tooling.Tool
	workspaces           []string
	workspaceLabels      []string
	requiresConversation bool
}

func (h *Handler) server(ctx context.Context, actor *domain.User, grantID, locale string, approved []conversations.MCPWorkspace) (*mcp.Server, error) {
	server := mcp.NewServer(&mcp.Implementation{Name: "facetivo", Title: "Facetivo", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: "Use the tools listed for your authorization. Specify workspaceId when a tool is available in multiple workspaces. " +
			"For conversation tools, provide the ID of a Workbench conversation you own in that workspace. " +
			"Present any question returned by ask_user in your own conversation. If an external tool asks for OAuth, authorize the connection in Facetivo."})
	// The caller can lose workspace access or a tool can be unpublished between requests. The
	// approved pairs bound the live catalogue and remain unchanged on token refresh.
	tools := make(map[string]toolAccess)
	slices.SortFunc(approved, func(a, b conversations.MCPWorkspace) int { return strings.Compare(a.ID, b.ID) })
	for _, workspace := range approved {
		available, err := h.threads.MCPWorkspaceTools(ctx, actor, workspace.ID)
		if errors.Is(err, httpx.ErrForbidden) || errors.Is(err, httpx.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range workspace.Tools {
			tool, ok := available[entry.Name]
			if !ok {
				continue
			}
			access := tools[entry.Name]
			access.Tool = tool
			access.requiresConversation = conversations.MCPRequiresConversation(entry.Name)
			access.workspaces = append(access.workspaces, workspace.ID)
			access.workspaceLabels = append(access.workspaceLabels, fmt.Sprintf("%s (%s)", workspace.Name, workspace.ID))
			tools[entry.Name] = access
		}
	}
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		access := tools[name]
		description := access.Description()
		switch name {
		case "ask_user":
			description = "Prepare a question and optional choices to present in your own conversation."
		case "tool_schema":
			description = "Read the argument schema of a tool you can use in the selected workspace. Supply conversationId to inspect tools in a specific conversation."
		}
		objectWorkspaces := tools["object_put"].workspaces
		canStore := slices.ContainsFunc(access.workspaces, func(id string) bool { return slices.Contains(objectWorkspaces, id) })
		schema, err := access.schema(canStore)
		if err != nil {
			return nil, err
		}
		description += " Authorized workspaces: " + strings.Join(access.workspaceLabels, ", ") + "."
		server.AddTool(&mcp.Tool{Name: name, Description: description, InputSchema: schema},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				workspaceID, conversationID, args, err := access.arguments(req.Params.Arguments)
				if err != nil {
					return toolError(err), nil
				}
				payload, err := h.invoke(ctx, actor, workspaceID, conversationID, locale, name, args, tools)
				httpx.Logger(ctx).Info("mcp tool call", "tool", name, "actor", actor.ID, "workspace", workspaceID,
					"conversation", conversationID, "grant_id", grantID, "success", err == nil)
				if err != nil {
					return toolError(err), nil
				}
				result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(payload)}}}
				if len(payload) > 0 && payload[0] == '{' {
					result.StructuredContent = payload
				}
				return result, nil
			})
	}
	return server, nil
}

func (h *Handler) invoke(ctx context.Context, actor *domain.User, workspaceID, conversationID, locale, name string,
	args json.RawMessage, granted map[string]toolAccess) (json.RawMessage, error) {
	rt, err := h.threads.MCPRuntime(ctx, actor, workspaceID, conversationID, locale)
	if err != nil {
		return nil, err
	}
	tool, exists := rt.Tools.Get(name)
	if !exists {
		return nil, httpx.ErrForbidden
	}
	_, runtimeCanStore := rt.Schemas["object_put"]
	canStore := runtimeCanStore && slices.Contains(granted["object_put"].workspaces, workspaceID)
	for candidate, spec := range rt.Schemas {
		access, allowed := granted[candidate]
		if !allowed || !slices.Contains(access.workspaces, workspaceID) {
			delete(rt.Schemas, candidate)
			continue
		}
		if name == "tool_schema" {
			access.Tool, _ = rt.Tools.Get(candidate)
			spec.Parameters, err = access.schema(canStore)
			if err != nil {
				return nil, err
			}
			rt.Schemas[candidate] = spec
		}
	}
	return h.threads.InvokeMCPTool(ctx, rt, tool, args)
}

func (access toolAccess) external() bool { return strings.HasPrefix(access.Name(), "external_") }

func (access toolAccess) schema(canStore bool) (json.RawMessage, error) {
	encoded, err := json.Marshal(access.Schema())
	if err != nil {
		return nil, err
	}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(bodyOnlySchema(encoded), &schema); err != nil {
		return nil, err
	}
	properties := make(map[string]json.RawMessage)
	var required []string
	if access.external() {
		// Keep the upstream argument names independent from Facetivo's routing fields.
		properties["input"], err = externalInputSchema(schema)
		if err != nil {
			return nil, err
		}
		var upstreamRequired []string
		if json.Unmarshal(schema["required"], &upstreamRequired) == nil && len(upstreamRequired) > 0 {
			required = append(required, "input")
		}
		schema = map[string]json.RawMessage{"type": json.RawMessage(`"object"`), "additionalProperties": json.RawMessage(`false`)}
	} else {
		if schema["properties"] != nil {
			if err := json.Unmarshal(schema["properties"], &properties); err != nil {
				return nil, err
			}
			if properties == nil {
				properties = make(map[string]json.RawMessage)
			}
		}
		if schema["required"] != nil {
			if err := json.Unmarshal(schema["required"], &required); err != nil {
				return nil, err
			}
		}
		if !canStore {
			delete(properties, "put")
		}
	}
	properties["workspaceId"], _ = json.Marshal(map[string]any{"type": "string", "enum": access.workspaces,
		"description": "The authorized Facetivo workspace for this call."})
	properties["conversationId"] = json.RawMessage(`{"type":"string","description":"The ID of a Workbench conversation you own in the selected workspace."}`)
	if len(access.workspaces) > 1 {
		required = append(required, "workspaceId")
	}
	if access.requiresConversation {
		required = append(required, "conversationId")
	}
	schema["properties"], _ = json.Marshal(properties)
	if len(required) > 0 {
		schema["required"], _ = json.Marshal(required)
	}
	return json.Marshal(schema)
}

func (access toolAccess) arguments(raw json.RawMessage) (workspaceID, conversationID string, args json.RawMessage, err error) {
	fields := make(map[string]json.RawMessage)
	if len(raw) > 0 && (json.Unmarshal(raw, &fields) != nil || fields == nil) {
		return "", "", nil, httpx.NewError(http.StatusBadRequest, "invalid_arguments", "Tool arguments must be a JSON object.")
	}
	for _, field := range []struct {
		name  string
		value *string
	}{{"workspaceId", &workspaceID}, {"conversationId", &conversationID}} {
		if encoded, exists := fields[field.name]; exists {
			if json.Unmarshal(encoded, field.value) != nil || *field.value == "" {
				return "", "", nil, httpx.ValidationError(map[string]string{field.name: "Specify a non-empty ID."})
			}
			delete(fields, field.name)
		}
	}
	if workspaceID == "" {
		if len(access.workspaces) != 1 {
			return "", "", nil, httpx.ValidationError(map[string]string{"workspaceId": "Choose the authorized workspace for this tool."})
		}
		workspaceID = access.workspaces[0]
	}
	if !slices.Contains(access.workspaces, workspaceID) {
		return "", "", nil, httpx.ErrForbidden
	}
	if conversationID != "" || access.requiresConversation {
		id, parseErr := uuid.Parse(conversationID)
		if parseErr != nil || id.String() != conversationID {
			return "", "", nil, httpx.ValidationError(map[string]string{"conversationId": "Specify a Workbench conversation ID."})
		}
	}
	if access.external() {
		input := fields["input"]
		delete(fields, "input")
		if len(fields) > 0 || (len(input) > 0 && input[0] != '{') {
			return "", "", nil, httpx.ValidationError(map[string]string{"input": "Put the external tool arguments in the input object."})
		}
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		return workspaceID, conversationID, input, nil
	}
	args, err = json.Marshal(fields)
	return workspaceID, conversationID, args, err
}

func externalInputSchema(raw map[string]json.RawMessage) (json.RawMessage, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	var schema map[string]any
	if err := decoder.Decode(&schema); err != nil {
		return nil, err
	}
	rebaseExternalPointers(schema)
	return json.Marshal(schema)
}

// External argument schemas are nested under input. References into their original document
// root need the same prefix, while nested schema resources with an ID keep their own base.
func rebaseExternalPointers(schema any) {
	switch node := schema.(type) {
	case map[string]any:
		if _, separate := node["$id"]; separate {
			return
		}
		for _, keyword := range []string{"$ref", "$dynamicRef", "$recursiveRef"} {
			if ref, ok := node[keyword].(string); ok && (ref == "#" || strings.HasPrefix(ref, "#/")) {
				node[keyword] = "#/properties/input" + ref[1:]
			}
		}
		for key, child := range node {
			switch key {
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
				if named, ok := child.(map[string]any); ok {
					for _, sub := range named {
						rebaseExternalPointers(sub)
					}
				}
			case "additionalProperties", "additionalItems", "unevaluatedProperties", "unevaluatedItems", "propertyNames",
				"items", "prefixItems", "contains", "allOf", "anyOf", "oneOf", "not", "if", "then", "else", "contentSchema":
				rebaseExternalPointers(child)
			}
		}
	case []any:
		for _, item := range node {
			rebaseExternalPointers(item)
		}
	}
}
