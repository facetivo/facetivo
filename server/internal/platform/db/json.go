package db

import (
	"encoding/json"
	"strings"
)

// The values a jsonb column holds in this schema: a tool allowlist, a language map, and a map of
// language to starter prompts. They live here because more than one module stores them, and two
// copies of "how a list is written" is two answers to the same question.

// EncodeList is an allowlist as jsonb. Nil is JSON null — "every tool" — and an empty list is an
// empty array — "no tools". They are different answers, so they are different values.
func EncodeList(values []string) []byte {
	if values == nil {
		return []byte("null")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("null")
	}
	return encoded
}

// DecodeList is the allowlist as it was stored: nil for "every tool", an empty slice for "none".
func DecodeList(raw []byte) []string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	values := []string{}
	_ = json.Unmarshal(raw, &values)
	return values
}

// EncodeTextMap is a language map as jsonb. The empty map is "nothing written in any language",
// and the default locale supplies the fallback at read time.
func EncodeTextMap(values map[string]string) []byte {
	if len(values) == 0 {
		return []byte("{}")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// DecodeTextMap is a language map as it was stored, never nil.
func DecodeTextMap(raw []byte) map[string]string {
	values := map[string]string{}
	if len(raw) == 0 {
		return values
	}
	_ = json.Unmarshal(raw, &values)
	return values
}

// EncodeSets is a map of language to starter prompts as jsonb.
func EncodeSets(values map[string][]string) []byte {
	if len(values) == 0 {
		return []byte("{}")
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return []byte("{}")
	}
	return encoded
}

// DecodeSets is the map as it was stored, without the languages that ended up with nothing in them.
func DecodeSets(raw []byte) map[string][]string {
	sets := map[string][]string{}
	if len(raw) == 0 {
		return sets
	}
	var object map[string][]string
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for locale, items := range object {
			if len(items) > 0 {
				sets[locale] = items
			}
		}
	}
	return sets
}
