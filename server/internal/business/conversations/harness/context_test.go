package harness

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

func TestTheContextToolReportsTheClockAndTheInterfaceLanguage(t *testing.T) {
	value, err := NewContextTool().Invoke(
		tooling.WithRuntime(context.Background(), tooling.Runtime{Locale: "zh-cn"}),
		json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("context tool: %v", err)
	}
	out, ok := value.(contextOut)
	if !ok {
		t.Fatalf("context tool returned %T", value)
	}
	for name, got := range map[string]string{
		"now": out.Now, "date": out.Date, "weekday": out.Weekday,
		"timeZone": out.TimeZone, "utcOffset": out.UTCOffset, "utc": out.UTC,
	} {
		if got == "" {
			t.Errorf("context tool left %s empty", name)
		}
	}
	if out.TimeZone == "Local" {
		t.Error("the context tool reported the unnamed location instead of a zone or offset")
	}
	if out.InterfaceLanguage != "zh-cn" {
		t.Errorf("interface language = %q, want the request's tag", out.InterfaceLanguage)
	}

	provider := ContextTools()
	if provider.Name() != "context" || len(provider.Tools()) != 1 ||
		provider.Tools()[0].Name() != "context" {
		t.Fatalf("the builtin source offered %s%v", provider.Name(), provider.Tools())
	}
}
