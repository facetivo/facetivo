package conversations

import (
	"strings"
	"testing"
)

// The three preset tools are what a run uses to change the text it works under, and the key it names
// is the one a person types after a slash.
func TestPresetToolsAreCallableByName(t *testing.T) {
	registry := testRegistry(t)
	for _, name := range []string{"preset_list", "preset_install", "preset_drop"} {
		tool, ok := registry.Get(name)
		if !ok {
			t.Fatalf("%s is not in the catalogue", name)
		}
		if tool.Description() == "" {
			t.Errorf("%s has no description: a model has nothing to decide with", name)
		}
		if schema := tool.Schema(); schema["type"] != "object" {
			t.Errorf("%s schema type = %v, want an object", name, schema["type"])
		}
	}
}

// A key is written as `/review` in the composer and as `review` in the catalogue. A model that copies
// the slash has still named the right preset, and refusing it would be a spelling lesson.
func TestPresetKeyToleratesTheSlash(t *testing.T) {
	for _, in := range []string{"review", "/review", " /review ", "  review  "} {
		if got := cleanPresetKey(in); got != "review" {
			t.Errorf("cleanPresetKey(%q) = %q, want review", in, got)
		}
	}
}

// The instructions are where "when" lives, which no tool description carries. They have to name the
// tools they are about, or a model reads a paragraph with no verb in it.
func TestPresetInstructionsNameTheirTools(t *testing.T) {
	for _, name := range []string{"preset_list", "preset_install", "preset_drop"} {
		if !strings.Contains(presetInstructions, "`"+name+"`") {
			t.Errorf("presetInstructions does not mention %s", name)
		}
	}
}
