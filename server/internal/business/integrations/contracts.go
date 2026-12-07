package integrations

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

type Condition struct {
	Field  string          `json:"field"`
	Equals json.RawMessage `json:"equals"`
}

type eventSchema struct {
	Type        string                  `json:"type"`
	Properties  map[string]*eventSchema `json:"properties,omitempty"`
	Items       *eventSchema            `json:"items,omitempty"`
	Required    []string                `json:"required,omitempty"`
	Additional  *bool                   `json:"additionalProperties,omitempty"`
	Enum        []any                   `json:"enum,omitempty"`
	Title       string                  `json:"title,omitempty"`
	Description string                  `json:"description,omitempty"`
}

var defaultSchemas = map[string]json.RawMessage{
	"schedule": json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"scheduledAt":{"type":"string"}},"required":["scheduledAt"]}`),
	"wecom":    json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"text":{"type":"string"},"chatType":{"type":"string","enum":["single","group"]}},"required":["text","chatType"]}`),
	"webhook":  json.RawMessage(`{"type":"object"}`),
}

func parseSchema(raw json.RawMessage) (*eventSchema, error) {
	if len(raw) > 64*1024 {
		return nil, errors.New("event schema exceeds 64 KiB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	d.UseNumber()
	var s eventSchema
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("invalid event schema: %w", err)
	}
	if s.Type != "object" {
		return nil, errors.New("the event schema root must be an object")
	}
	return &s, s.check(0)
}

func safeKey(key string) bool {
	return key != "__proto__" && key != "prototype" && key != "constructor"
}

func (s *eventSchema) check(depth int) error {
	if s == nil || depth > 32 {
		return errors.New("invalid schema node or it exceeds 32 nesting levels")
	}
	switch s.Type {
	case "object", "array", "string", "integer", "number", "boolean", "null":
	default:
		return errors.New("choose a supported JSON type")
	}
	if s.Type != "object" && (s.Properties != nil || s.Required != nil || s.Additional != nil) ||
		s.Type != "array" && s.Items != nil {
		return errors.New("schema keywords do not apply to this type")
	}
	if s.Enum != nil {
		if len(s.Enum) == 0 {
			return errors.New("enum must contain values")
		}
		seen := map[string]bool{}
		for _, value := range s.Enum {
			if !scalar(value) || !typeMatches(s.Type, value) {
				return errors.New("enum values must be scalars of the declared type")
			}
			key := scalarKey(value)
			if seen[key] {
				return errors.New("enum values must be unique")
			}
			seen[key] = true
		}
	}
	for key, child := range s.Properties {
		if !safeKey(key) {
			return fmt.Errorf("reserved property %q", key)
		}
		if err := child.check(depth + 1); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	required := map[string]bool{}
	for _, key := range s.Required {
		if !safeKey(key) || required[key] {
			return fmt.Errorf("invalid required property %q", key)
		}
		required[key] = true
		if s.Additional != nil && !*s.Additional && s.Properties[key] == nil {
			return fmt.Errorf("undeclared required property %q", key)
		}
	}
	if s.Items != nil {
		return s.Items.check(depth + 1)
	}
	return nil
}

func decodeValue(raw json.RawMessage) (any, error) {
	if !json.Valid(raw) {
		return nil, errors.New("invalid JSON value")
	}
	var value any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

func scalarKey(value any) string {
	if number, ok := value.(json.Number); ok {
		if ratio, ok := jsonNumber(number); ok {
			return ratio.RatString()
		}
	}
	data, _ := json.Marshal(value)
	return string(data)
}

func jsonNumber(number json.Number) (*big.Rat, bool) {
	// A bounded exponent prevents a tiny signed request from creating huge numbers.
	text := string(number)
	_, exponent, scientific := strings.Cut(strings.ToLower(text), "e")
	if scientific {
		i, err := strconv.Atoi(exponent)
		if err != nil || i < -500 || i > 500 {
			return nil, false
		}
	}
	if len(text) > 512 {
		return nil, false
	}
	return new(big.Rat).SetString(text)
}

func scalar(v any) bool {
	switch v.(type) {
	case nil, string, bool, json.Number:
		return true
	}
	return false
}

func typeMatches(kind string, value any) bool {
	switch kind {
	case "string":
		_, ok := value.(string)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number", "integer":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		ratio, ok := jsonNumber(n)
		return ok && (kind == "number" || ratio.IsInt())
	}
	return false
}

func (s *eventSchema) validate(value any, path string) error {
	if !typeMatches(s.Type, value) {
		return fmt.Errorf("%s needs a JSON %s", path, s.Type)
	}
	if s.Enum != nil && !slices.ContainsFunc(s.Enum, func(item any) bool { return scalarKey(item) == scalarKey(value) }) {
		return fmt.Errorf("%s does not match an allowed value", path)
	}
	if fields, ok := value.(map[string]any); ok {
		for _, key := range s.Required {
			if _, ok := fields[key]; !ok {
				return fmt.Errorf("%s is missing %s", path, key)
			}
		}
		for key, child := range fields {
			property := s.Properties[key]
			if property != nil {
				if err := property.validate(child, path+"."+key); err != nil {
					return err
				}
			} else if s.Additional != nil && !*s.Additional {
				return fmt.Errorf("%s contains an undeclared field %s", path, key)
			}
		}
	}
	if items, ok := value.([]any); ok && s.Items != nil {
		for i, item := range items {
			if err := s.Items.validate(item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

var validPart = regexp.MustCompile(`^[\p{L}\p{N}_$-]+$`)
var indexPart = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func pathParts(path string) ([]string, error) {
	parts := strings.Split(path, ".")
	if len(path) > 512 || len(parts) > 32 {
		return nil, errors.New("field path is too long")
	}
	for _, part := range parts {
		if !safeKey(part) || !validPart.MatchString(part) {
			return nil, fmt.Errorf("invalid field path %q", path)
		}
	}
	return parts, nil
}

func (s *eventSchema) at(path string) (*eventSchema, error) {
	parts, err := pathParts(path)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		switch {
		case s == nil:
			return nil, nil
		case s.Type == "array" && indexPart.MatchString(part):
			s = s.Items
		case s.Type == "object" && s.Properties[part] != nil:
			s = s.Properties[part]
		case s.Type == "object" && (s.Additional == nil || *s.Additional):
			return nil, nil
		default:
			return nil, fmt.Errorf("the event has no field %s", path)
		}
	}
	return s, nil
}

func eventValue(payload any, path string) (any, bool) {
	parts, err := pathParts(path)
	if err != nil {
		return nil, false
	}
	for _, part := range parts {
		switch value := payload.(type) {
		case map[string]any:
			one, ok := value[part]
			if !ok {
				return nil, false
			}
			payload = one
		case []any:
			index, err := strconv.Atoi(part)
			if err != nil || !indexPart.MatchString(part) || index >= len(value) {
				return nil, false
			}
			payload = value[index]
		default:
			return nil, false
		}
	}
	return payload, true
}

func interpolate(template string, resolve func(string) (string, error)) (string, error) {
	var out strings.Builder
	for len(template) > 0 {
		open, close := strings.Index(template, "{{"), strings.Index(template, "}}")
		if close >= 0 && (open < 0 || close < open) {
			return "", errors.New("unmatched }} in input template")
		}
		if open < 0 {
			out.WriteString(template)
			break
		}
		out.WriteString(template[:open])
		tail := template[open+2:]
		path, rest, ok := strings.Cut(tail, "}}")
		if !ok {
			return "", errors.New("unclosed {{ in input template")
		}
		value, err := resolve(strings.TrimSpace(path))
		if err != nil {
			return "", err
		}
		out.WriteString(value)
		if out.Len() > 128000 {
			return "", errors.New("rendered input exceeds 128 KB")
		}
		template = rest
	}
	return out.String(), nil
}

func validateContract(b Binding) error {
	s, err := parseSchema(b.Schema)
	if err != nil {
		return err
	}
	if _, err = interpolate(b.Input, func(path string) (string, error) { _, err := s.at(path); return "", err }); err != nil {
		return httpx.ValidationError(map[string]string{"input": err.Error()})
	}
	if b.Condition == nil {
		return nil
	}
	field, err := s.at(b.Condition.Field)
	if err != nil {
		return httpx.ValidationError(map[string]string{"condition": err.Error()})
	}
	value, err := decodeValue(b.Condition.Equals)
	if err != nil || !scalar(value) {
		return httpx.ValidationError(map[string]string{"conditionValue": "Choose a single value to match."})
	}
	if field != nil {
		if err := field.validate(value, "condition value"); err != nil {
			return httpx.ValidationError(map[string]string{"conditionValue": err.Error()})
		}
	}
	return nil
}

func prepareInput(b Binding, raw json.RawMessage) (input string, matched bool, err error) {
	return prepareInputWithPrefix(b, raw, "")
}

func prepareInputWithPrefix(b Binding, raw json.RawMessage, prefix string) (input string, matched bool, err error) {
	schema, err := parseSchema(b.Schema)
	if err != nil {
		return "", false, err
	}
	payload, err := decodeValue(raw)
	if err != nil {
		return "", false, err
	}
	if err = schema.validate(payload, "event"); err != nil {
		return "", false, err
	}
	if b.Condition != nil {
		want, err := decodeValue(b.Condition.Equals)
		if err != nil {
			return "", false, err
		}
		have, found := eventValue(payload, b.Condition.Field)
		if !found || !scalar(have) || scalarKey(have) != scalarKey(want) {
			return "", false, nil
		}
	}
	if b.Input == "" {
		input = string(raw)
	} else {
		input, err = interpolate(b.Input, func(path string) (string, error) {
			one, ok := eventValue(payload, path)
			if !ok {
				return "", fmt.Errorf("event is missing template field %s", path)
			}
			if text, ok := one.(string); ok {
				return text, nil
			}
			value, err := json.Marshal(one)
			return string(value), err
		})
	}
	if err == nil && prefix != "" {
		if strings.TrimSpace(input) == "" {
			return prefix, true, nil
		}
		input = prefix + "\n\n" + input
	}
	if err == nil && strings.TrimSpace(input) == "" {
		err = errors.New("the event produced a blank input")
	}
	return input, true, err
}
