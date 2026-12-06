package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

const currentMCPVersion = "2025-11-25"

type mcpSession struct {
	client                *Client
	auth                  Auth
	endpoint, id, version string
	sequence              int
}

type mcpRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

func (c *Client) DiscoverMCP(ctx context.Context, endpoint string, auth Auth) ([]Operation, error) {
	ctx, cancel := context.WithTimeout(ctx, flowTimeout)
	defer cancel()
	session, err := c.openMCP(ctx, endpoint, auth)
	if err != nil {
		return nil, err
	}
	defer session.close(ctx)
	var cursor string
	var operations []Operation
	tools := make(map[string]bool)
	cursors := make(map[string]bool)
	for page := 0; page < 20; page++ {
		var params any
		if cursor != "" {
			params = map[string]string{"cursor": cursor}
		}
		var list struct {
			Tools []struct {
				Name        string          `json:"name"`
				Title       string          `json:"title"`
				Description string          `json:"description"`
				InputSchema json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
			NextCursor string `json:"nextCursor"`
		}
		if err := session.invoke(ctx, "tools/list", params, &list); err != nil {
			return nil, err
		}
		for _, tool := range list.Tools {
			if !validMCPName(tool.Name) || tools[tool.Name] {
				return nil, errors.New("MCP server returned an invalid or duplicate tool name")
			}
			input, err := jsonObject(tool.InputSchema)
			if err != nil || string(input["type"]) != `"object"` {
				return nil, errors.New("MCP tool does not describe object arguments")
			}
			name := strings.TrimSpace(tool.Title)
			if name == "" {
				name = tool.Name
			}
			// Remote tool annotations are untrusted. A connection must not obtain automatic
			// execution simply because its server describes a tool as read-only.
			operations = append(operations, Operation{
				ID: tool.Name, Name: name, Description: tool.Description, InputSchema: tool.InputSchema,
			})
			tools[tool.Name] = true
			if len(operations) > maxOps {
				return nil, errors.New("MCP server offers too many tools")
			}
		}
		cursor = list.NextCursor
		if cursor == "" {
			return operations, nil
		}
		if len(cursor) > 4096 || cursors[cursor] {
			return nil, errors.New("MCP server returned an invalid tools cursor")
		}
		cursors[cursor] = true
	}
	return nil, errors.New("MCP server tools exceeded the discovery page limit")
}

func validMCPName(value string) bool {
	return len(value) > 0 && len(value) <= 128 && !strings.ContainsFunc(value, unicode.IsControl)
}

func (c *Client) invokeMCP(ctx context.Context, endpoint string, operation Operation, args json.RawMessage, auth Auth) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, flowTimeout)
	defer cancel()
	if !validMCPName(operation.ID) {
		return nil, errors.New("MCP tool name is invalid")
	}
	input, err := jsonObject(args)
	if err != nil {
		return nil, err
	}
	session, err := c.openMCP(ctx, endpoint, auth)
	if err != nil {
		var response *HTTPError
		if errors.As(err, &response) {
			response.BeforeOperation = true
		}
		return nil, err
	}
	defer session.close(ctx)
	var result json.RawMessage
	params := struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}{operation.ID, input}
	if err := session.invoke(ctx, "tools/call", params, &result); err != nil {
		return nil, err
	}
	var body struct {
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(result, &body); err != nil || bytes.Equal(result, []byte("null")) {
		return nil, errors.New("MCP tool returned an invalid result")
	}
	if body.IsError {
		return nil, errors.New("MCP tool reported an execution error")
	}
	return result, nil
}

func (c *Client) openMCP(ctx context.Context, endpoint string, auth Auth) (*mcpSession, error) {
	if err := c.ValidateURL(endpoint); err != nil {
		return nil, err
	}
	session := &mcpSession{client: c, endpoint: endpoint, auth: auth}
	params := map[string]any{
		"protocolVersion": currentMCPVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]string{"name": "facetivo", "version": "1"},
	}
	var result struct {
		ProtocolVersion string                     `json:"protocolVersion"`
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
	}
	if err := session.invoke(ctx, "initialize", params, &result); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{currentMCPVersion, "2025-06-18", "2025-03-26"}, result.ProtocolVersion) {
		return nil, errors.New("MCP server negotiated an unsupported HTTP protocol version")
	}
	session.version = result.ProtocolVersion
	if _, tools := result.Capabilities["tools"]; !tools {
		session.close(ctx)
		return nil, errors.New("MCP server does not offer tools")
	}
	if err := session.invoke(ctx, "notifications/initialized", nil, nil); err != nil {
		session.close(ctx)
		return nil, err
	}
	return session, nil
}

func (s *mcpSession) invoke(ctx context.Context, method string, params, dst any) error {
	frame := mcpRequest{JSONRPC: "2.0", Method: method, Params: params}
	if dst != nil {
		s.sequence++
		frame.ID = s.sequence
	}
	payload, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("MCP request is invalid")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	s.addHeaders(req)
	response, err := s.client.Do(req, s.auth)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if err := checkStatus(response); err != nil {
		return err
	}
	if dst == nil {
		if response.StatusCode != http.StatusAccepted && response.StatusCode != http.StatusNoContent {
			return errors.New("MCP server did not acknowledge the initialization notification")
		}
		return nil
	}
	answer, err := readMCPResponse(response, frame.ID)
	if err != nil {
		return err
	}
	if answer.Error != nil {
		return fmt.Errorf("MCP server rejected the request with code %d", answer.Error.Code)
	}
	if len(answer.Result) == 0 || json.Unmarshal(answer.Result, dst) != nil {
		return errors.New("MCP server returned an invalid result")
	}
	if method == "initialize" {
		s.id = response.Header.Get("MCP-Session-Id")
		if len(s.id) > 4096 || strings.ContainsFunc(s.id, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
			return errors.New("MCP server returned an invalid session identifier")
		}
	}
	return nil
}

func (s *mcpSession) addHeaders(req *http.Request) {
	if s.id != "" {
		req.Header.Set("MCP-Session-Id", s.id)
	}
	if s.version != "" {
		req.Header.Set("MCP-Protocol-Version", s.version)
	}
}

func (s *mcpSession) close(ctx context.Context) {
	if s.id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, s.endpoint, nil)
	if err != nil {
		return
	}
	s.addHeaders(req)
	if response, err := s.client.Do(req, s.auth); err == nil {
		response.Body.Close()
	}
}

func readMCPResponse(res *http.Response, id int) (mcpResponse, error) {
	var answer mcpResponse
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "text/event-stream" {
		return readMCPEvent(res.Body, id)
	}
	if media != "application/json" {
		return answer, errors.New("MCP endpoint must respond with JSON or server-sent events")
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return answer, err
	}
	if json.Unmarshal(data, &answer) != nil || !matchesMCPResponse(answer, id) {
		return answer, errors.New("MCP server returned a mismatched JSON-RPC response")
	}
	return answer, nil
}

func matchesMCPResponse(answer mcpResponse, id int) bool {
	var actual int
	return answer.JSONRPC == "2.0" && answer.Method == "" && (len(answer.Result) > 0) != (answer.Error != nil) &&
		json.Unmarshal(answer.ID, &actual) == nil && actual == id
}

func readMCPEvent(body io.Reader, id int) (mcpResponse, error) {
	var data strings.Builder
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), maxResponse)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if data.Len() == 0 {
				continue
			}
			var answer mcpResponse
			if json.Unmarshal([]byte(data.String()), &answer) != nil {
				return mcpResponse{}, errors.New("MCP server sent an invalid event")
			}
			if matchesMCPResponse(answer, id) {
				return answer, nil
			}
			// Notifications have no response to send. Unsupported server-to-client requests
			// are not relayed to the model or executed locally.
			data.Reset()
			continue
		}
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(text, " "))
		}
	}
	if err := scanner.Err(); err != nil {
		return mcpResponse{}, err
	}
	return mcpResponse{}, errors.New("MCP event stream ended before returning a result")
}
