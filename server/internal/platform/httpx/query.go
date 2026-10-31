package httpx

import "strconv"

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
