package presets

import (
	"context"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Resolve turns an assembly into the presets themselves, in the order they are read, so a page can
// draw what the prompt will contain rather than asking again per id. The assembly is a conversation's
// own record and arrives as a value: this module keeps the texts, not the set.
func (s *Service) Resolve(ctx context.Context, assembly domain.Assembly) ([]domain.Preset, error) {
	ids := make([]string, 0, len(assembly.Guidelines)+1)
	if assembly.Playbook != "" {
		ids = append(ids, assembly.Playbook)
	}
	ids = append(ids, assembly.Guidelines...)
	items, err := s.repo.PresetsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Preset, len(items))
	for _, one := range items {
		byID[one.ID] = one
	}
	ordered := make([]domain.Preset, 0, len(ids))
	for _, id := range ids {
		if one, ok := byID[id]; ok {
			ordered = append(ordered, one)
		}
	}
	return ordered, nil
}

// Installed is the text the installed presets contribute to the prompt, in the order they are read:
// the flow first, then the constraints in the order they were installed.
//
// A preset that was deleted, disabled, or moved to a space this conversation cannot see contributes
// nothing — the alternative is a prompt that fails to build because somebody tidied up their space.
func (s *Service) Installed(ctx context.Context, assembly domain.Assembly) (string, error) {
	if assembly.Empty() {
		return "", nil
	}
	ids := make([]string, 0, len(assembly.Guidelines)+1)
	if assembly.Playbook != "" {
		ids = append(ids, assembly.Playbook)
	}
	ids = append(ids, assembly.Guidelines...)

	items, err := s.repo.PresetsByIDs(ctx, ids)
	if err != nil {
		return "", err
	}
	byID := make(map[string]domain.Preset, len(items))
	for _, one := range items {
		byID[one.ID] = one
	}

	var sections []string
	if playbook, ok := byID[assembly.Playbook]; ok && playbook.Enabled {
		sections = append(sections, heading("Playbook", playbook)+body(playbook))
	}
	var guidelines []string
	for _, id := range assembly.Guidelines {
		if one, ok := byID[id]; ok && one.Enabled {
			guidelines = append(guidelines, heading("Guideline", one)+body(one))
		}
	}
	if len(guidelines) > 0 {
		// One section for all of them: they are read as a set of house rules rather than as separate
		// chapters, and the last one in it is the one that wins when two disagree.
		sections = append(sections, "## Guidelines\n\n"+strings.Join(guidelines, "\n\n"))
	}
	return strings.Join(sections, "\n\n"), nil
}

func heading(kind string, item domain.Preset) string {
	return "### " + kind + ": " + item.Title
}

func body(item domain.Preset) string {
	return "\n\n" + strings.TrimSpace(item.Body)
}
