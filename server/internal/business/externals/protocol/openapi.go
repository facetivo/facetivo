package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// Operation contains the fields the server approved during discovery. Model arguments do not
// select an endpoint, method, or credential. Method is empty for a named MCP tool.
type Operation struct {
	ID              string                    `json:"id"`
	Name            string                    `json:"name"`
	Description     string                    `json:"description,omitempty"`
	Method          string                    `json:"method,omitempty"`
	Path            string                    `json:"path,omitempty"`
	InputSchema     json.RawMessage           `json:"inputSchema"`
	Security        []map[string][]string     `json:"security"`
	SecuritySchemes map[string]SecurityScheme `json:"securitySchemes,omitempty"`
	Parameters      []Parameter               `json:"parameters,omitempty"`
	Body            *RequestBody              `json:"body,omitempty"`
	ReadOnly        bool                      `json:"readOnly"`
}

type SecurityScheme struct {
	Type             string               `json:"type"`
	Scheme           string               `json:"scheme,omitempty"`
	Name             string               `json:"name,omitempty"`
	In               string               `json:"in,omitempty"`
	Flows            map[string]OAuthFlow `json:"flows,omitempty"`
	OpenIDConnectURL string               `json:"openIdConnectUrl,omitempty"`
}

type OAuthFlow struct {
	AuthorizationURL string            `json:"authorizationUrl,omitempty"`
	TokenURL         string            `json:"tokenUrl,omitempty"`
	RefreshURL       string            `json:"refreshUrl,omitempty"`
	Scopes           map[string]string `json:"scopes,omitempty"`
}

type Parameter struct {
	Name     string          `json:"name"`
	In       string          `json:"in"`
	Required bool            `json:"required,omitempty"`
	Style    string          `json:"style,omitempty"`
	Explode  *bool           `json:"explode,omitempty"`
	Schema   json.RawMessage `json:"schema"`
}

type RequestBody struct {
	Required bool            `json:"required,omitempty"`
	Schema   json.RawMessage `json:"schema"`
}

type openAPIDocument struct {
	OpenAPI    string                                `json:"openapi"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Security   []map[string][]string                 `json:"security"`
	Components struct {
		SecuritySchemes map[string]json.RawMessage `json:"securitySchemes"`
	} `json:"components"`
}

type openAPIOperation struct {
	OperationID string                 `json:"operationId"`
	Summary     string                 `json:"summary"`
	Description string                 `json:"description"`
	Parameters  []json.RawMessage      `json:"parameters"`
	RequestBody json.RawMessage        `json:"requestBody"`
	Security    *[]map[string][]string `json:"security"`
}

var (
	pathPlaceholder = regexp.MustCompile(`\{([^{}]+)\}`)
	fieldName       = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

var operationMethods = []string{"get", "head", "options", "post", "put", "patch", "delete"}

func ParseOpenAPI(raw []byte) ([]Operation, error) {
	if len(raw) == 0 || len(raw) > maxResponse {
		return nil, errors.New("paste an OpenAPI document no larger than 1 MiB")
	}
	if !json.Valid(raw) {
		var value map[string]any
		if err := yaml.Unmarshal(raw, &value); err != nil {
			return nil, errors.New("OpenAPI document is not valid JSON or YAML")
		}
		var err error
		raw, err = json.Marshal(value)
		if err != nil || len(raw) > maxResponse {
			return nil, errors.New("OpenAPI document has unsupported YAML values or is too large")
		}
	}
	var document openAPIDocument
	var tree any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if json.Unmarshal(raw, &document) != nil || decoder.Decode(&tree) != nil ||
		!(strings.HasPrefix(document.OpenAPI, "3.0.") || strings.HasPrefix(document.OpenAPI, "3.1.")) || len(document.Paths) == 0 {
		return nil, errors.New("enter an OpenAPI 3.0 or 3.1 document with paths")
	}
	read := schemaReader{root: tree}
	schemes := make(map[string]SecurityScheme, len(document.Components.SecuritySchemes))
	for name, raw := range document.Components.SecuritySchemes {
		var scheme SecurityScheme
		if err := read.decode(raw, &scheme); err != nil || scheme.Type == "" || !fieldName.MatchString(name) {
			return nil, errors.New("OpenAPI document has an invalid security scheme")
		}
		schemes[name] = scheme
	}
	var operations []Operation
	seen := make(map[string]bool)
	for _, path := range sortedKeys(document.Paths) {
		item := document.Paths[path]
		if _, ok := item["$ref"]; ok {
			return nil, errors.New("OpenAPI path-item references are unsupported")
		}
		if err := checkTemplatePath(path); err != nil {
			return nil, err
		}
		for _, method := range operationMethods {
			operation, ok := item[method]
			if !ok {
				continue
			}
			parsed, err := read.operation(path, method, item["parameters"], operation, document.Security, schemes)
			if err != nil {
				return nil, fmt.Errorf("openapi %s operation: %w", strings.ToUpper(method), err)
			}
			if seen[parsed.ID] {
				return nil, errors.New("OpenAPI operations must have unique IDs")
			}
			seen[parsed.ID] = true
			operations = append(operations, parsed)
			if len(operations) > maxOps {
				return nil, errors.New("OpenAPI document has too many operations")
			}
		}
	}
	if len(operations) == 0 {
		return nil, errors.New("OpenAPI document has no supported operations")
	}
	return operations, nil
}

type schemaReader struct{ root any }

func (s schemaReader) decode(raw json.RawMessage, dst any) error {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return errors.New("invalid OpenAPI object")
	}
	budget := 20_000
	resolved, err := s.resolve(value, 0, &budget)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(resolved)
	if err != nil || len(encoded) > maxResponse {
		return errors.New("resolved OpenAPI object is too large")
	}
	return json.Unmarshal(encoded, dst)
}

func (s schemaReader) resolve(input any, depth int, budget *int) (any, error) {
	*budget--
	if depth > 36 || *budget < 0 {
		return nil, errors.New("OpenAPI object is too deeply nested or recursive")
	}
	switch value := input.(type) {
	case map[string]any:
		if ref, present := value["$ref"]; present {
			pointer, ok := ref.(string)
			if !ok || !strings.HasPrefix(pointer, "#/") {
				return nil, errors.New("OpenAPI references must point into the pasted document")
			}
			target := s.root
			for _, path := range strings.Split(strings.TrimPrefix(pointer, "#/"), "/") {
				object, ok := target.(map[string]any)
				if !ok {
					return nil, errors.New("OpenAPI reference is invalid")
				}
				target, ok = object[strings.ReplaceAll(strings.ReplaceAll(path, "~1", "/"), "~0", "~")]
				if !ok {
					return nil, errors.New("OpenAPI reference is unresolved")
				}
			}
			return s.resolve(target, depth+1, budget)
		}
		out := make(map[string]any, len(value))
		for key, child := range value {
			resolved, err := s.resolve(child, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out[key] = resolved
		}
		return out, nil
	case []any:
		out := make([]any, len(value))
		for index, child := range value {
			resolved, err := s.resolve(child, depth+1, budget)
			if err != nil {
				return nil, err
			}
			out[index] = resolved
		}
		return out, nil
	default:
		return input, nil
	}
}

func sortedKeys[T any](items map[string]T) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func (s schemaReader) operation(path, method string, common, raw json.RawMessage,
	defaults []map[string][]string, schemes map[string]SecurityScheme) (Operation, error) {
	var item openAPIOperation
	if json.Unmarshal(raw, &item) != nil {
		return Operation{}, errors.New("invalid operation")
	}
	op := Operation{Path: path, Method: strings.ToUpper(method), ID: strings.TrimSpace(item.OperationID),
		Name: strings.TrimSpace(item.Summary), Description: strings.TrimSpace(item.Description), Security: defaults}
	if op.ID == "" {
		op.ID = op.Method + " " + path
	}
	if len(op.ID) > 512 || strings.ContainsFunc(op.ID, unicode.IsControl) {
		return Operation{}, errors.New("operation ID is invalid")
	}
	if op.Name == "" {
		op.Name = op.ID
	}
	if item.Security != nil {
		op.Security = *item.Security
	}
	if len(op.Security) > 0 {
		op.SecuritySchemes = make(map[string]SecurityScheme)
		for _, alternative := range op.Security {
			for name := range alternative {
				scheme, found := schemes[name]
				if !found {
					return Operation{}, errors.New("operation references an unknown security scheme")
				}
				op.SecuritySchemes[name] = scheme
			}
		}
	}
	op.ReadOnly = method == "get" || method == "head" || method == "options"
	if err := s.readParameters(&op, common, item.Parameters, schemes); err != nil {
		return Operation{}, err
	}
	if len(item.RequestBody) != 0 {
		var body struct {
			Required bool `json:"required"`
			Content  map[string]struct {
				Schema json.RawMessage `json:"schema"`
			} `json:"content"`
		}
		if err := s.decode(item.RequestBody, &body); err != nil {
			return Operation{}, err
		}
		media, ok := body.Content["application/json"]
		if !ok {
			return Operation{}, errors.New("only application/json request bodies are supported")
		}
		op.Body = &RequestBody{Required: body.Required, Schema: media.Schema}
	}
	op.InputSchema = inputSchema(op)
	return op, nil
}

func (s schemaReader) readParameters(op *Operation, common json.RawMessage, local []json.RawMessage, schemes map[string]SecurityScheme) error {
	var shared []json.RawMessage
	if len(common) > 0 && json.Unmarshal(common, &shared) != nil {
		return errors.New("invalid path parameters")
	}
	params := make(map[string]Parameter)
	for _, raw := range append(shared, local...) {
		var one Parameter
		if err := s.decode(raw, &one); err != nil {
			return err
		}
		if !fieldName.MatchString(one.Name) || len(one.Schema) == 0 {
			return errors.New("parameter needs a supported name and a schema")
		}
		if one.In == "header" || one.In == "query" {
			if one.In == "header" && !allowedHeader(one.Name) {
				return errors.New("operation declares a reserved request header")
			}
			for _, scheme := range schemes {
				if scheme.In == one.In && strings.EqualFold(scheme.Name, one.Name) {
					return errors.New("authentication cannot be supplied as an operation parameter")
				}
			}
		}
		switch one.In {
		case "query":
			if one.Style != "" && one.Style != "form" {
				return errors.New("only form query parameters are supported")
			}
		case "path", "header":
			if one.Style != "" && one.Style != "simple" {
				return errors.New("only simple path and header parameters are supported")
			}
		default:
			return errors.New("only path, query and header parameters are supported")
		}
		if one.In == "path" && (!one.Required || !strings.Contains(op.Path, "{"+one.Name+"}")) {
			return errors.New("path parameters must be required and appear in the path template")
		}
		key := one.Name
		if one.In == "header" {
			key = strings.ToLower(key)
		}
		params[one.In+"\x00"+key] = one
	}
	for _, match := range pathPlaceholder.FindAllStringSubmatch(op.Path, -1) {
		if _, ok := params["path\x00"+match[1]]; !ok {
			return errors.New("every path placeholder needs a declared parameter")
		}
	}
	for _, key := range sortedKeys(params) {
		op.Parameters = append(op.Parameters, params[key])
	}
	return nil
}

func checkTemplatePath(path string) error {
	if len(path) > 1024 || strings.ContainsFunc(path, unicode.IsSpace) || !validOpenAPIPath(path) {
		return errors.New("OpenAPI operation path is invalid")
	}
	if strings.ContainsAny(pathPlaceholder.ReplaceAllString(path, "parameter"), "{}") {
		return errors.New("OpenAPI path template is invalid")
	}
	return nil
}

// A request path cannot contain segments an upstream router may remove or reinterpret.
// Percent is reserved for the encoding performed here. Several routers strip semicolon parameters
// before normalizing the path, so semicolons also cannot come from the template or arguments.
func validOpenAPIPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") || strings.ContainsAny(path, `;?#%\`) ||
		strings.ContainsFunc(path, unicode.IsControl) {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		switch strings.TrimSpace(segment) {
		case ".", "..":
			return false
		case "":
			if segment != "" {
				return false
			}
		}
	}
	return true
}

func parseOpenAPIEndpoint(raw string) (*url.URL, error) {
	endpoint, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || endpoint.RawQuery != "" || endpoint.ForceQuery || strings.Contains(raw, "#") {
		return nil, errors.New("external OpenAPI base URL must use HTTPS without a query or fragment")
	}
	if _, _, err := endpointParts(endpoint); err != nil {
		return nil, errors.New("external OpenAPI base URL must use HTTPS without a query or fragment")
	}
	canonical := (&url.URL{Path: endpoint.Path}).EscapedPath()
	if endpoint.EscapedPath() != canonical || endpoint.Path != "" && (!validOpenAPIPath(endpoint.Path) || strings.ContainsAny(endpoint.Path, "{}")) {
		return nil, errors.New("external OpenAPI base URL must have a canonical path")
	}
	return endpoint, nil
}

// ValidateOpenAPIEndpoint rejects a base URL that cannot safely be joined to imported paths.
func (c *Client) ValidateOpenAPIEndpoint(raw string) error {
	endpoint, err := parseOpenAPIEndpoint(raw)
	if err != nil {
		return err
	}
	return c.checkURL(endpoint)
}

func inputSchema(op Operation) json.RawMessage {
	type group struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required,omitempty"`
		Additional bool                       `json:"additionalProperties"`
	}
	groups := make(map[string]*group)
	for _, parameter := range op.Parameters {
		key := argumentGroup(parameter.In)
		if groups[key] == nil {
			groups[key] = &group{Type: "object", Properties: make(map[string]json.RawMessage)}
		}
		collection := groups[key]
		collection.Properties[parameter.Name] = parameter.Schema
		if parameter.Required {
			collection.Required = append(collection.Required, parameter.Name)
		}
	}
	root := group{Type: "object", Properties: make(map[string]json.RawMessage)}
	for _, key := range sortedKeys(groups) {
		collection := groups[key]
		root.Properties[key], _ = json.Marshal(collection)
		if len(collection.Required) > 0 {
			root.Required = append(root.Required, key)
		}
	}
	if op.Body != nil {
		root.Properties["body"] = op.Body.Schema
		if len(op.Body.Schema) == 0 {
			root.Properties["body"] = json.RawMessage(`{}`)
		}
		if op.Body.Required {
			root.Required = append(root.Required, "body")
		}
	}
	encoded, _ := json.Marshal(root)
	return encoded
}

func argumentGroup(location string) string {
	if location == "header" {
		return "headers"
	}
	return location
}

func allowedHeader(name string) bool {
	name = strings.ToLower(name)
	if strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "x-forwarded-") || strings.HasPrefix(name, "sec-") || strings.HasPrefix(name, "mcp-") {
		return false
	}
	switch name {
	case "authorization", "www-authenticate", "cookie", "set-cookie", "host", "origin", "referer", "connection", "content-type",
		"content-length", "transfer-encoding", "forwarded", "keep-alive", "upgrade", "te", "trailer", "accept-encoding", "idempotency-key",
		"x-api-key", "x-auth-token", "x-http-method", "x-http-method-override", "x-method-override", "x-original-url", "x-rewrite-url":
		return false
	default:
		return true
	}
}

func (c *Client) Invoke(ctx context.Context, endpoint string, op Operation, args json.RawMessage, auth Auth) (json.RawMessage, error) {
	if op.Method == "" {
		return c.invokeMCP(ctx, endpoint, op, args, auth)
	}
	request, err := openAPIRequest(ctx, endpoint, op, args)
	if err != nil {
		return nil, err
	}
	response, err := c.Do(request, auth)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := checkStatus(response); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return json.RawMessage("null"), nil
	}
	if json.Valid(body) {
		return body, nil
	}
	return json.Marshal(string(body))
}

func openAPIRequest(ctx context.Context, endpoint string, op Operation, args json.RawMessage) (*http.Request, error) {
	u, err := parseOpenAPIEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(operationMethods, strings.ToLower(op.Method)) || checkTemplatePath(op.Path) != nil {
		return nil, errors.New("operation configuration is invalid")
	}
	values, err := jsonObject(args)
	if err != nil {
		return nil, err
	}
	body := values["body"]
	if (op.Body == nil && len(body) > 0) || (op.Body != nil && op.Body.Required && len(body) == 0) {
		return nil, errors.New("operation body does not match its definition")
	}
	delete(values, "body")
	path := op.Path
	query := make(url.Values)
	headers := make(http.Header)
	for _, key := range []string{"path", "query", "headers"} {
		group, err := jsonObject(values[key])
		if err != nil {
			return nil, err
		}
		delete(values, key)
		for _, parameter := range op.Parameters {
			if argumentGroup(parameter.In) != key {
				continue
			}
			parts, err := parameterValues(parameter, group[parameter.Name])
			if err != nil {
				return nil, fmt.Errorf("parameter %q: %w", parameter.Name, err)
			}
			delete(group, parameter.Name)
			if len(parts) == 0 {
				continue
			}
			switch key {
			case "path":
				path = strings.ReplaceAll(path, "{"+parameter.Name+"}", strings.Join(parts, ","))
			case "query":
				if parameter.Explode != nil && !*parameter.Explode {
					parts = []string{strings.Join(parts, ",")}
				}
				query[parameter.Name] = parts
			case "headers":
				if !allowedHeader(parameter.Name) {
					return nil, errors.New("operation declares a reserved request header")
				}
				headers.Set(parameter.Name, strings.Join(parts, ","))
			}
		}
		if len(group) > 0 {
			return nil, errors.New("operation arguments contain an undeclared parameter")
		}
	}
	if len(values) > 0 || strings.ContainsAny(path, "{}") {
		return nil, errors.New("operation arguments do not match the definition")
	}
	if !validOpenAPIPath(path) {
		return nil, errors.New("operation arguments do not produce a canonical path")
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + path
	u.RawPath = ""
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, op.Method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("external request is invalid")
	}
	if len(body) > 0 {
		headers.Set("Content-Type", "application/json")
	}
	headers.Set("Accept", "application/json")
	req.Header = headers
	return req, nil
}

func parameterValues(parameter Parameter, raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		if parameter.Required {
			return nil, errors.New("a value is required")
		}
		return nil, nil
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return nil, errors.New("invalid value")
	}
	values, ok := value.([]any)
	if !ok {
		values = []any{value}
	}
	if len(values) == 0 && parameter.Required {
		return nil, errors.New("a value is required")
	}
	parts := make([]string, 0, len(values))
	for _, item := range values {
		var part string
		switch typed := item.(type) {
		case string:
			part = typed
		case bool:
			part = fmt.Sprint(typed)
		case json.Number:
			part = typed.String()
		default:
			return nil, errors.New("only scalar values or scalar lists are supported")
		}
		if strings.ContainsFunc(part, unicode.IsControl) || parameter.In == "path" &&
			(part == "" || strings.ContainsAny(part, "/{}") || !validOpenAPIPath("/"+part)) {
			return nil, errors.New("value contains unsupported characters")
		}
		parts = append(parts, part)
	}
	return parts, nil
}
