package agents

import (
	"testing"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

// Nil is "every tool" and an empty list is "no tools". If the column collapsed the two, a page
// could not tell an agent that never narrowed anything from one that turned everything off.
func TestToolListKeepsAllAndNoneApart(t *testing.T) {
	if got := platformdb.DecodeList(platformdb.EncodeList(nil)); got != nil {
		t.Fatalf("nil allowlist came back as %#v, want nil", got)
	}
	if got := platformdb.DecodeList(platformdb.EncodeList([]string{})); got == nil {
		t.Fatal("an empty allowlist came back as nil, which means every tool")
	}
	if got := platformdb.DecodeList(platformdb.EncodeList([]string{"memory_put"})); len(got) != 1 ||
		got[0] != "memory_put" {
		t.Fatalf("a one-tool allowlist decoded as %#v", got)
	}
}

// A content map is keyed by real languages; an empty set is not a language and is dropped. The
// default locale is what a reader gets when their own language has no entry.
func TestStarterSetsReadRealLanguages(t *testing.T) {
	sets := map[string][]string{
		"zh": {"\u672c\u5468\u6709\u4ec0\u4e48\u53d8\u5316？"},
		"en": {"What changed this week?"},
		"fr": {},
	}
	got := platformdb.DecodeSets(starterSets(sets))
	if len(got) != 2 || got["zh"][0] != "\u672c\u5468\u6709\u4ec0\u4e48\u53d8\u5316？" || got["en"][0] != sets["en"][0] {
		t.Fatalf("starter map round trip came back as %#v", got)
	}
	if _, kept := got["fr"]; kept {
		t.Fatal("an empty language set was kept")
	}
	if empty := platformdb.DecodeSets(starterSets(nil)); empty == nil || len(empty) != 0 {
		t.Fatalf("no starters decoded as %#v", empty)
	}
}

func TestTextMapRoundTrip(t *testing.T) {
	want := map[string]string{"en": "Order Analyst", "zh": "\u8ba2\u5355\u5206\u6790\u5e08"}
	got := platformdb.DecodeTextMap(textMap(want))
	if len(got) != 2 || got["en"] != want["en"] || got["zh"] != want["zh"] {
		t.Fatalf("text map round trip came back as %#v", got)
	}
	if empty := platformdb.DecodeTextMap(textMap(nil)); empty == nil || len(empty) != 0 {
		t.Fatalf("no text decoded as %#v", empty)
	}
}

func TestNameKeyIsTheDefaultLanguagesName(t *testing.T) {
	write := Write{
		Name:          map[string]string{"zh": "\u8ba2\u5355\u5206\u6790\u5e08", "en": "Order Analyst"},
		DefaultLocale: "zh",
	}
	if got := nameKey(write); got != "\u8ba2\u5355\u5206\u6790\u5e08" {
		t.Fatalf("name key = %q", got)
	}
}
