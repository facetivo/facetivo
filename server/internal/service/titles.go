package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/httpx"
	"github.com/facetivo/facetivo/server/internal/store"
)

// titleModelKey is where the console keeps which model names a conversation. Absent or empty means
// this deployment does not name them, and a thread keeps the title it was opened with.
const titleModelKey = "title.model"

// titleInstruction is the whole prompt. Short because the answer is one line, and explicit about the
// two things models add on their own — a label and quotation marks.
const titleInstruction = "Give the conversation below a short title in the reader's language, at " +
	"most 12 words. Do not answer it, do not summarise the answer: name the subject. " +
	"Reply with the title alone — no quotes, no trailing punctuation, no 'Title:' prefix."

// TitleModel is which provider and model name a conversation. The provider carries the endpoint and
// the key; this only says which of its models to ask, so changing a key or a base URL is not an edit
// to two places.
type TitleModel struct {
	ProviderID string `json:"providerId"`
	ModelID    string `json:"modelId"`
	Version    int64  `json:"version"`
}

// TitleService reads the setting and asks the model to name a thread.
type TitleService struct {
	store     *store.Store
	providers *ProviderService
}

func NewTitleService(s *store.Store, providers *ProviderService) *TitleService {
	return &TitleService{store: s, providers: providers}
}

// Get answers the configured model, or an empty one when nothing is configured.
func (s *TitleService) Get(ctx context.Context) (TitleModel, error) {
	setting, err := s.store.GetSetting(ctx, titleModelKey)
	if errors.Is(err, store.ErrNotFound) {
		return TitleModel{}, nil
	}
	if err != nil {
		return TitleModel{}, err
	}
	var model TitleModel
	if err := json.Unmarshal(setting.Value, &model); err != nil {
		return TitleModel{}, err
	}
	model.Version = setting.Version
	return model, nil
}

// Set writes the setting. An empty provider or model is how the console turns naming off, and it is
// stored as such rather than inferred from a missing row: "nobody chose" and "chose none" are
// different answers to a later reader.
func (s *TitleService) Set(ctx context.Context, actor *domain.User, in TitleModel) (TitleModel, error) {
	if err := requireCapability(ctx, s.store, actor, domain.PermSettingsUpdate); err != nil {
		return TitleModel{}, err
	}
	in.ProviderID = strings.TrimSpace(in.ProviderID)
	in.ModelID = strings.TrimSpace(in.ModelID)
	if (in.ProviderID == "") != (in.ModelID == "") {
		return TitleModel{}, httpx.ValidationError(map[string]string{
			"providerId": "Pick a provider and a model, or neither.",
		})
	}
	value, err := json.Marshal(map[string]string{"providerId": in.ProviderID, "modelId": in.ModelID})
	if err != nil {
		return TitleModel{}, err
	}
	setting, err := s.store.PutSetting(ctx, titleModelKey, value, in.Version)
	if errors.Is(err, store.ErrConflict) {
		return TitleModel{}, httpx.ErrConflict
	}
	if err != nil {
		return TitleModel{}, err
	}
	in.Version = setting.Version
	return in, nil
}

// Name asks the configured model for a title, and answers "" when there is nothing to say: no model
// configured, a model that has since been deleted, an upstream error, or an answer that trims to
// nothing. Naming a thread is a convenience, so every one of those is a skipped line in the log
// rather than a failed turn.
func (s *TitleService) Name(ctx context.Context, first string, reply string) string {
	if s == nil {
		return ""
	}
	model, err := s.Get(ctx)
	if err != nil || model.ProviderID == "" {
		if err != nil {
			httpx.Logger(ctx).Warn("could not read the title model", "error", err)
		}
		return ""
	}
	providerItem, err := s.providers.Get(ctx, model.ProviderID)
	if err != nil {
		httpx.Logger(ctx).Warn("the configured title provider is gone",
			"provider_id", model.ProviderID, "error", err)
		return ""
	}
	client, err := s.providers.client(ctx, providerItem)
	if err != nil {
		httpx.Logger(ctx).Warn("could not build the title client",
			"provider_id", model.ProviderID, "error", err)
		return ""
	}

	prompt := titleInstruction + "\n\nUser: " + strings.TrimSpace(first)
	if reply = strings.TrimSpace(reply); reply != "" {
		prompt += "\n\nAssistant: " + truncateRunes(reply, 500)
	}
	answer, err := client.Chat(ctx, model.ModelID, prompt, 64)
	if err != nil {
		httpx.Logger(ctx).Warn("the title model did not answer",
			"provider_id", model.ProviderID, "model_id", model.ModelID, "error", err)
		return ""
	}
	return tidyTitle(answer)
}

// tidyTitle keeps the first line and drops what models add around it. What is left is capped by
// runes: a title is read in a list, not in a window.
func tidyTitle(answer string) string {
	title := strings.TrimSpace(answer)
	if index := strings.IndexByte(title, '\n'); index >= 0 {
		title = title[:index]
	}
	title = strings.TrimSpace(title)
	for _, prefix := range []string{"Title:", "title:", "标题：", "标题:"} {
		title = strings.TrimPrefix(title, prefix)
	}
	title = strings.TrimSpace(title)
	title = strings.Trim(title, `"'“”「」`)
	title = strings.TrimRight(title, "。．.，,；;：:")
	title = strings.TrimSpace(title)
	return truncateRunes(title, 60)
}
