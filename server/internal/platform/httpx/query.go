package httpx

import (
	"net/url"
	"strconv"
)

// IntQuery reads an integer query parameter, falling back when it is absent or unreadable. A page
// number somebody typed is not an error worth refusing a request over.
func IntQuery(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

// PositiveInt64 parses an identifier or cursor that must refer to a saved version.
func PositiveInt64(value, field string) (int64, error) {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 1 {
		return 0, ValidationError(map[string]string{field: "Enter a positive integer."})
	}
	return parsed, nil
}

// OptionalQuery reads a filter that is told apart by being there rather than by what it holds. A
// space is either somebody's own — written as an empty value — or a group's, so "not named" and
// "named as empty" are two different questions and only the presence of the parameter separates
// them.
func OptionalQuery(values url.Values, name string) *string {
	if !values.Has(name) {
		return nil
	}
	value := values.Get(name)
	return &value
}
