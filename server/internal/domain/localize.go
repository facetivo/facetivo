package domain

import (
	"fmt"
	"strings"
)

// LocalizedText is a reader's view of a content map: the exact language, then its base tag, then
// the content's own default. The page uses the same rule for its list, so the two agree about
// which version of a label somebody sees.
func LocalizedText(values map[string]string, defaultLocale, locale string) string {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if value := values[locale]; value != "" {
		return value
	}
	if base := strings.SplitN(locale, "-", 2)[0]; base != locale {
		if value := values[base]; value != "" {
			return value
		}
	}
	return values[defaultLocale]
}

// NormalizeContent is a content map as it will be stored: lower-case locale keys, no empty
// versions, and only languages this build serves. The second answer is the sentence to show when
// the map cannot be stored as written.
func NormalizeContent(input map[string]string, maxRunes int) (map[string]string, string) {
	values := make(map[string]string, len(input))
	for rawLocale, rawText := range input {
		locale := strings.ToLower(strings.TrimSpace(rawLocale))
		text := strings.TrimSpace(rawText)
		if text == "" {
			continue
		}
		if !IsContentLocale(locale) {
			return nil, "Write this in one of the interface languages this build supports."
		}
		if len([]rune(text)) > maxRunes {
			return nil, fmt.Sprintf("Keep each language version under %d characters.", maxRunes)
		}
		values[locale] = text
	}
	return values, ""
}
