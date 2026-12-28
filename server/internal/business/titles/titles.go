package titles

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"

	"github.com/facetivo/facetivo/server/internal/business/providers"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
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
type Service struct {
	repo      *Repo
	authz     authorization.Overrides
	providers *providers.Service
}

func New(repo *Repo, authz authorization.Overrides, providers *providers.Service) *Service {
	return &Service{repo: repo, authz: authz, providers: providers}
}

// Get answers the configured model, or an empty one when nothing is configured.
func (s *Service) Get(ctx context.Context) (TitleModel, error) {
	setting, err := s.repo.GetSetting(ctx, titleModelKey)
	if errors.Is(err, platformdb.ErrNotFound) {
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
func (s *Service) Set(ctx context.Context, actor *domain.User, in TitleModel) (TitleModel, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermSettingsUpdate); err != nil {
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
	setting, err := s.repo.PutSetting(ctx, titleModelKey, value, in.Version)
	if errors.Is(err, platformdb.ErrConflict) {
		return TitleModel{}, httpx.ErrConflict
	}
	if err != nil {
		return TitleModel{}, err
	}
	in.Version = setting.Version
	return in, nil
}

type GeneratedTitle struct {
	Text    string
	ModelID string
	Usage   domain.Usage
}

// Name asks the configured model what to call a thread, from what the person typed. It runs beside
// the turn rather than after it: a thread is named while its first answer is being written, not
// once that answer is done, so the list is right by the time anybody looks at it. Every failure is
// a skipped line in the log — a thread with no name is still a thread.
func (s *Service) Name(ctx context.Context, said string) GeneratedTitle {
	if s == nil || strings.TrimSpace(said) == "" {
		return GeneratedTitle{}
	}
	model, err := s.Get(ctx)
	if err != nil || model.ProviderID == "" {
		if err != nil {
			httpx.Logger(ctx).Warn("could not read the title model", "error", err)
		}
		return GeneratedTitle{}
	}
	providerItem, err := s.providers.Get(ctx, model.ProviderID)
	if err != nil {
		httpx.Logger(ctx).Warn("the configured title provider is gone",
			"provider_id", model.ProviderID, "error", err)
		return GeneratedTitle{}
	}
	client, err := s.providers.Client(ctx, providerItem)
	if err != nil {
		httpx.Logger(ctx).Warn("could not reach the title provider",
			"provider_id", model.ProviderID, "error", err)
		return GeneratedTitle{}
	}
	var answer strings.Builder
	result, err := client.Stream(ctx, model.ModelID, []provider.ChatMessage{
		{Role: "system", Content: titleInstruction},
		{Role: "user", Content: said},
	}, provider.ChatOptions{MaxTokens: titleTokenBudget}, func(delta provider.Delta) error {
		answer.WriteString(delta.Text)
		return nil
	})
	title := GeneratedTitle{ModelID: model.ModelID, Usage: result.Usage}
	if err != nil {
		httpx.Logger(ctx).Warn("the title model did not answer", "provider_id", model.ProviderID, "error", err)
		return title
	}
	title.Text = tidyTitle(answer.String())
	return title
}

// tidyTitle keeps the first line and drops what models add around it. What is left is capped by
// runes: a title is read in a list, not in a window.
// titleTokenBudget is what one naming call may spend. A reasoning model thinks before it answers,
// and its thinking is charged to the same budget: a title-sized 64 would be spent entirely on the
// working-out, leaving nothing to name the thread with.
const titleTokenBudget = 512

func tidyTitle(answer string) string {
	title := strings.TrimSpace(answer)
	// A reasoning model answers with its working-out first. The visible line is what comes after
	// it, and a reply that never got past its thinking has no title to give.
	for strings.HasPrefix(strings.ToLower(title), "<think") {
		end := strings.Index(strings.ToLower(title), "</think>")
		if end < 0 {
			return ""
		}
		title = strings.TrimSpace(title[end+len("</think>"):])
	}
	if title == "" {
		return ""
	}
	if index := strings.IndexByte(title, '\n'); index >= 0 {
		title = title[:index]
	}
	// A title is one line a list can hold: runs of spaces inside it are not part of what anybody
	// said, they are how they typed it.
	title = strings.Join(strings.Fields(title), " ")
	for _, prefix := range []string{"Title:", "title:", "\u6807\u9898：", "\u6807\u9898:"} {
		title = strings.TrimPrefix(title, prefix)
	}
	title = strings.TrimSpace(title)
	title = strings.Trim(title, `"'“”「」`)
	title = strings.TrimRight(title, "。．.，,；;：:")
	title = strings.TrimSpace(title)
	return truncateRunes(title, 60)
}

// truncateRunes keeps a title to the length a list can hold, without splitting a character.
func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// DefaultConversationTitle is what a thread with no agent and no title is called until somebody
// names it. It lives here because this is the module that decides what a thread is called.
const DefaultConversationTitle = "New conversation"

// Provisional is what a thread is called until a model names it: the first line of what somebody
// typed, in the same shape a model's answer would be tidied into. Empty when there is nothing to
// take, which leaves the thread on the name it was opened with.
func Provisional(said string) string {
	// A tag is not a word: it is where a thing sits, and a thread named after one is named after an
	// address nobody typed.
	said = pictureReference.ReplaceAllString(said, " ")
	said = strings.TrimSpace(said)
	if said == "" {
		return ""
	}
	return tidyTitle(said)
}

// Any inline tag comes out of a title, not only the picture one: a thread is named by the words
// somebody typed around the thing, whatever the thing is.
var pictureReference = regexp.MustCompile(`\[\[[a-z]+:[^\]]+\]\]`)

// Untitled reports whether the title is still the one the thread was created with: the placeholder,
// or the agent's own name for a thread that came from an agent. Naming a thread is this module's
// business, because it is the module that can name one.
func Untitled(conversation *domain.Conversation) bool {
	switch conversation.Title {
	case "", DefaultConversationTitle:
		return true
	}
	return conversation.AgentName != "" && conversation.Title == conversation.AgentName
}
