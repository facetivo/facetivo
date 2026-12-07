package conversations

import (
	"context"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/presets"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/tooling"
)

// Presets are the text a conversation runs under: a playbook says how to work, a guideline says what
// the answer must look like. A person installs one by typing `/key`; these tools are how a run does it
// for them, when they name a method or a house style that is already written down.
//
// They are domain tools: every call goes through the service, so what a run may install is exactly
// what its reader could install, and a key outside that person's space is not found rather than
// forbidden.
type presetListIn struct{}

// presetToolPage is how much of the library a run is shown at once: a list in a tool result is
// read, not scrolled.
const presetToolPage = 200

type presetInstallIn struct {
	Key string `json:"key" desc:"The preset's key as preset_list returned it, without the leading slash."`
}

type presetDropIn struct {
	Key string `json:"key" desc:"The key of the installed preset to take back out."`
}

func NewPresetListTool(p *presets.Service, c *Service) tooling.Tool {
	return tooling.Define("preset_list", presetListPrompt, func(ctx context.Context, _ presetListIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("presets work inside a run")
		}
		// The workspace's own, the same rule pages follow — asked of the read rather than filtered
		// out of an answer about every group the reader can see.
		home := rt.GroupID
		listed, err := p.List(ctx, rt.Actor, &home, "", 1, presetToolPage)
		if err != nil {
			return nil, err
		}
		items := listed.Items
		var assembly domain.Assembly
		if rt.ConversationID != "" {
			assembly, err = c.Assembly(ctx, rt.ConversationID)
			if err != nil {
				return nil, err
			}
		}
		shaped := make([]map[string]any, 0, len(items))
		for _, item := range items {
			// A disabled preset cannot be installed, so offering it by key would only produce a
			// refusal the model cannot act on.
			if !item.Enabled {
				continue
			}
			preset := map[string]any{
				"key": item.Key, "kind": string(item.Kind), "title": item.Title,
			}
			if rt.ConversationID != "" {
				preset["installed"] = assembly.Holds(item.ID)
			}
			shaped = append(shaped, preset)
		}
		if len(shaped) == 0 {
			return map[string]any{"presets": []any{}, "note": "Nothing is written down yet."}, nil
		}
		return map[string]any{"presets": shaped}, nil
	},
		tooling.Appearance{Icon: "preset"})
}

func NewPresetInstallTool(c *Service) tooling.Tool {
	return tooling.Define("preset_install", presetInstallPrompt, func(ctx context.Context, in presetInstallIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("presets work inside a run")
		}
		if _, _, err := c.Install(ctx, rt.Actor, rt.ConversationID, cleanPresetKey(in.Key)); err != nil {
			return nil, err
		}
		return presetContext(ctx, c, rt.Actor, rt.ConversationID)
	},
		tooling.Appearance{Icon: "preset", Summary: []string{"key"}})
}

func NewPresetDropTool(c *Service) tooling.Tool {
	return tooling.Define("preset_drop", presetDropPrompt, func(ctx context.Context, in presetDropIn) (any, error) {
		rt, ok := tooling.RuntimeFrom(ctx)
		if !ok {
			return nil, errors.New("presets work inside a run")
		}
		if _, err := c.Drop(ctx, rt.Actor, rt.ConversationID, cleanPresetKey(in.Key)); err != nil {
			return nil, err
		}
		return presetContext(ctx, c, rt.Actor, rt.ConversationID)
	},
		tooling.Appearance{Icon: "preset", Summary: []string{"key"}})
}

// presetContext is what the prompt now contains, by title and in the order it reads. A model that
// installed something should be able to see the result without asking, because what it changed is a
// text it cannot otherwise read.
func presetContext(ctx context.Context, c *Service, actor *domain.User, conversationID string) (any, error) {
	conversation, err := c.Get(ctx, actor, conversationID)
	if err != nil {
		return nil, err
	}
	assembly, installed, err := c.resolvedPresets(ctx, actor, conversation)
	if err != nil {
		return nil, err
	}
	playbook, guidelines := "", make([]string, 0, len(assembly.Guidelines))
	for _, item := range installed {
		if item.ID == assembly.Playbook {
			playbook = item.Title
			continue
		}
		guidelines = append(guidelines, item.Title)
	}
	out := map[string]any{"guidelines": guidelines}
	if playbook != "" {
		out["playbook"] = playbook
	}
	return out, nil
}

// clean trims what a model sent. A key is what a person types after a slash, and a model that
// copies the slash from the instructions has still named the right preset.
func cleanPresetKey(key string) string {
	return strings.TrimPrefix(strings.TrimSpace(key), "/")
}

const presetListPrompt = `What is written down for this person to run under: a playbook (a flow: what to do, in what
order) and guidelines (a constraint: what the answer must look like). Each carries the key it is installed by and
whether this conversation already has it. Never invent a key — one that is not in this list cannot be installed.`

const presetInstallPrompt = `Install a preset into this conversation's context by key. A playbook replaces the one in effect,
because a context runs one flow; guidelines accumulate, and the last one installed is the one that wins when two
disagree. The change reaches the prompt from the next step, not this one.`

const presetDropPrompt = `Take an installed preset back out by key. A key that is not installed is not an error — the
person wanted it gone and it is gone.`

// presetInstructions is what a model has to be told to use these well: a description says what a tool
// does, and what a model gets wrong here is when — and how much it may decide on its own.
const presetInstructions = `## Presets

A preset is text the person wrote for a conversation to run under. A playbook says how to work; a
guideline says what the answer must look like. ` + "`preset_list`" + ` is what they have written, with the key each
is installed by.

Install one with ` + "`preset_install`" + ` when the person names it, or asks for a way of working that is clearly
one of them — then say which you installed. Do not install on a hunch: what is installed is visible to
them, and adding a rule they did not ask for is a change they did not make. ` + "`preset_drop`" + ` when they say
a rule no longer applies.

A playbook replaces the playbook in effect — there is one slot. Guidelines stack, and the last one
installed outweighs the ones before it. Installing what is already there changes nothing.`

// PresetTools is the presets domain as a provider. Reading the library is the preset service's; a
// thread's own record of what it installed is the conversation's, so installing takes both.
func PresetTools(p *presets.Service, c *Service) tooling.Provider {
	return tooling.ProviderOf("presets", presetInstructions,
		NewPresetListTool(p, c), NewPresetInstallTool(c), NewPresetDropTool(c),
	)
}
