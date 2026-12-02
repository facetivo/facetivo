package accounts

import (
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/domain"
)

func TestRoleTranslationsResolveEachField(t *testing.T) {
	role := &domain.RoleInfo{Key: "reviewer", Translations: map[string]domain.RoleTranslation{
		"en": {Name: "Reviewer", Description: "Reviews reports"},
		"zh": {Name: "审阅员"},
	}}
	localizeRole(role, "zh-CN")
	if role.Name != "审阅员" || role.Description != "Reviews reports" {
		t.Fatalf("fields did not resolve independently: %+v", role)
	}
	role.Translations = map[string]domain.RoleTranslation{"en": {}, "zh": {Name: "审阅员"}}
	localizeRole(role, "en")
	if role.Name != "审阅员" || role.Description != "" {
		t.Fatalf("empty locale hid the available translation: %+v", role)
	}
}

func TestNormalizeRoleTranslationsValidatesEachLocale(t *testing.T) {
	fields := map[string]string{}
	translations := normalizeRoleTranslations(map[string]domain.RoleTranslation{
		"en": {Name: " Reviewer "},
		"zh": {Name: strings.Repeat("审", 41)},
		"xx": {Name: "Unsupported"},
	}, fields)
	if translations["en"].Name != "Reviewer" || fields["translations.zh.name"] == "" || fields["translations"] == "" {
		t.Fatalf("expected trimmed text and language-specific errors: %+v, %+v", translations, fields)
	}
}
