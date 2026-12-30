package providers

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/authorization"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
)

var providerSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]+[a-z0-9]$`)

// Service owns model endpoints, and is the only layer that ever sees a
// plaintext key: the store holds ciphertext, the API returns a hint.
type Service struct {
	repo   *Repo
	authz  authorization.Overrides
	cipher *secret.Cipher
}

func NewService(repo *Repo, authz authorization.Overrides, c *secret.Cipher) *Service {
	return &Service{repo: repo, authz: authz, cipher: c}
}

type CreateProviderInput struct {
	Slug      string                 `json:"slug"`
	Name      string                 `json:"name"`
	Kind      string                 `json:"kind"`
	Reasoning string                 `json:"reasoning"`
	Cache     bool                   `json:"cache"`
	BaseURL   string                 `json:"baseUrl"`
	Region    string                 `json:"region"`
	APIKey    string                 `json:"apiKey"`
	Models    []domain.ProviderModel `json:"models"`
	Enabled   *bool                  `json:"enabled"`
}

// UpdateProviderInput keeps "absent" and "set to empty" apart. apiKey is
// three-state: absent keeps the stored credential, "" clears it, a value replaces.
type UpdateProviderInput struct {
	Slug      *string                 `json:"slug"`
	Name      *string                 `json:"name"`
	Kind      *string                 `json:"kind"`
	Reasoning *string                 `json:"reasoning"`
	Cache     *bool                   `json:"cache"`
	BaseURL   *string                 `json:"baseUrl"`
	Region    *string                 `json:"region"`
	APIKey    *string                 `json:"apiKey"`
	Models    *[]domain.ProviderModel `json:"models"`
	Enabled   *bool                   `json:"enabled"`

	ExpectedVersion int64 `json:"expectedVersion"`
}

func (s *Service) List(ctx context.Context, p ListParams) (ListResult, error) {
	return s.repo.ListProviders(ctx, p)
}

func (s *Service) Get(ctx context.Context, id string) (*domain.Provider, error) {
	item, err := s.repo.GetProvider(ctx, id)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	return item, err
}

func (s *Service) Create(ctx context.Context, actor *domain.User, in CreateProviderInput) (*domain.Provider, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersCreate); err != nil {
		return nil, err
	}

	slug := strings.TrimSpace(in.Slug)
	name := strings.TrimSpace(in.Name)
	kind := kindOf(in.Kind)
	reasoning := domain.Reasoning(strings.TrimSpace(in.Reasoning))
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	region := strings.TrimSpace(in.Region)
	apiKey := strings.TrimSpace(in.APIKey)

	fields := map[string]string{}
	validateProvider(fields, slug, name, kind, reasoning, baseURL, region)
	models := normalizeModels(fields, in.Models)
	if kind == domain.ProviderOpenAI && apiKey == "" {
		fields["apiKey"] = "An API key is required."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	var sealed []byte
	var hint string
	if apiKey != "" {
		written, mask, err := s.seal(apiKey)
		if err != nil {
			return nil, err
		}
		sealed, hint = written, mask
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	item, err := s.repo.CreateProvider(ctx, Write{
		Slug: slug, Name: name, Kind: kind, Reasoning: reasoning, Cache: in.Cache,
		BaseURL: baseURL, Region: region,
		SetCredential: apiKey != "", Credential: sealed, Hint: hint,
		Models: models, Enabled: enabled,
	})
	if errors.Is(err, ErrSlugTaken) {
		return nil, httpx.ValidationError(map[string]string{"slug": "This slug is already in use."})
	}
	if err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("provider created", "actor_id", actor.ID, "provider_id", item.ID)
	return item, nil
}

func (s *Service) Update(ctx context.Context, actor *domain.User, id string, in UpdateProviderInput) (*domain.Provider, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersUpdate); err != nil {
		return nil, err
	}
	current, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	next := Write{
		Slug: current.Slug, Name: current.Name, Kind: current.Kind, Reasoning: current.Reasoning,
		Cache: current.Cache, BaseURL: current.BaseURL, Region: current.Region,
		Models: current.Models, Enabled: current.Enabled,
	}
	if in.Slug != nil {
		next.Slug = strings.TrimSpace(*in.Slug)
	}
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
	}
	if in.Kind != nil {
		next.Kind = kindOf(*in.Kind)
	}
	if in.Reasoning != nil {
		next.Reasoning = domain.Reasoning(strings.TrimSpace(*in.Reasoning))
	}
	if in.Cache != nil {
		next.Cache = *in.Cache
	}
	if in.BaseURL != nil {
		next.BaseURL = strings.TrimRight(strings.TrimSpace(*in.BaseURL), "/")
	}
	if in.Region != nil {
		next.Region = strings.TrimSpace(*in.Region)
	}
	if in.Models != nil {
		next.Models = *in.Models
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}

	fields := map[string]string{}
	validateProvider(fields, next.Slug, next.Name, next.Kind, next.Reasoning, next.BaseURL, next.Region)
	next.Models = normalizeModels(fields, next.Models)

	if in.APIKey != nil {
		key := strings.TrimSpace(*in.APIKey)
		if key == "" {
			next.SetCredential = true
			next.Credential = nil
			next.Hint = ""
		} else {
			sealed, hint, err := s.seal(key)
			if err != nil {
				return nil, err
			}
			next.SetCredential = true
			next.Credential = sealed
			next.Hint = hint
		}
	}

	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}
	if in.ExpectedVersion == 0 {
		in.ExpectedVersion = current.Version
	}

	item, err := s.repo.UpdateProvider(ctx, id, next, in.ExpectedVersion)
	switch {
	case errors.Is(err, ErrSlugTaken):
		return nil, httpx.ValidationError(map[string]string{"slug": "This slug is already in use."})
	case errors.Is(err, platformdb.ErrConflict):
		return nil, httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return nil, httpx.ErrNotFound
	case err != nil:
		return nil, err
	}
	httpx.Logger(ctx).Info("provider updated", "actor_id", actor.ID, "provider_id", id)
	return item, nil
}

func (s *Service) Delete(ctx context.Context, actor *domain.User, id string, expectedVersion int64) error {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersDelete); err != nil {
		return err
	}
	current, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if expectedVersion == 0 {
		expectedVersion = current.Version
	}

	err = s.repo.DeleteProvider(ctx, id, expectedVersion)
	switch {
	case errors.Is(err, platformdb.ErrConflict):
		return httpx.ErrConflict
	case errors.Is(err, platformdb.ErrNotFound):
		return httpx.ErrNotFound
	case err != nil:
		return err
	}
	httpx.Logger(ctx).Info("provider deleted", "actor_id", actor.ID, "provider_id", id)
	return nil
}

// Discover calls the endpoint with the stored key. It is the only place that
// turns a row into a live request, and it never proxies inference.
func (s *Service) Discover(ctx context.Context, actor *domain.User, id string) ([]domain.RemoteModel, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersUpdate); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	client, err := s.client(ctx, item)
	if err != nil {
		return nil, err
	}
	models, err := client.Models(ctx)
	if err != nil {
		return nil, upstreamFailure(err)
	}
	return models, nil
}

// Client is how a conversation reaches a model: the provider's wire protocol with its credential
// already in it. Unsealed here rather than by the caller, because this is the only layer that ever
// holds the key.
func (s *Service) Client(ctx context.Context, item *domain.Provider) (provider.Client, error) {
	return s.client(ctx, item)
}

func (s *Service) client(ctx context.Context, item *domain.Provider) (provider.Client, error) {
	if item.Kind == domain.ProviderBedrock {
		// The credential is the process's own: an environment pair, a profile, or the role the pod
		// runs as. Nothing is read from, or written to, the credential column.
		return provider.Bedrock{
			Region:    item.Region,
			Endpoint:  item.BaseURL,
			Reasoning: item.Reasoning,
			Cache:     item.Cache,
		}, nil
	}
	sealed, err := s.repo.ProviderCredential(ctx, item.ID)
	if err != nil && !errors.Is(err, platformdb.ErrNotFound) {
		return nil, err
	}
	var apiKey string
	if len(sealed) > 0 {
		plaintext, err := s.cipher.Open(sealed)
		if err != nil {
			return nil, httpx.NewError(http.StatusInternalServerError,
				"credential_unreadable",
				"Stored credential cannot be decrypted with the current APP_ENCRYPTION_KEY.")
		}
		apiKey = string(plaintext)
	}
	return provider.OpenAI{BaseURL: item.BaseURL, APIKey: apiKey}, nil
}

func (s *Service) seal(key string) ([]byte, string, error) {
	sealed, err := s.cipher.Seal([]byte(key))
	if err != nil {
		return nil, "", err
	}
	return sealed, secret.Hint(key), nil
}

// kindOf reads the wire an endpoint speaks, defaulting to the one every existing row is: an empty
// field is a caller that predates the distinction, not a third kind.
func kindOf(raw string) domain.ProviderKind {
	switch kind := domain.ProviderKind(strings.TrimSpace(raw)); kind {
	case "":
		return domain.ProviderOpenAI
	default:
		return kind
	}
}

// validateReasoning checks the fragment parses and has something in it. What the keys mean is the
// endpoint's business: this layer only knows it has to be an object, because that is what gets merged
// into a request body.
func validateReasoning(fields map[string]string, reasoning domain.Reasoning) {
	if reasoning.Empty() {
		return
	}
	var fragment map[string]any
	if err := yaml.Unmarshal([]byte(reasoning), &fragment); err != nil {
		fields["reasoning"] = "This has to be a YAML object: " + err.Error()
		return
	}
	if len(fragment) == 0 {
		fields["reasoning"] = "An empty fragment adds nothing; leave the field blank instead."
	}
}

func validateProvider(fields map[string]string, slug, name string, kind domain.ProviderKind,
	reasoning domain.Reasoning, baseURL, region string) {
	switch {
	case slug == "":
		fields["slug"] = "A slug is required."
	case !providerSlugPattern.MatchString(slug):
		fields["slug"] = "Use at least three characters: lowercase letters, digits, dots, dashes and underscores."
	}
	switch {
	case name == "":
		fields["name"] = "A name is required."
	case len([]rune(name)) > 80:
		fields["name"] = "Keep the name under 80 characters."
	}
	if !kind.Valid() {
		fields["kind"] = "Say what this endpoint speaks: `openai` or `bedrock`."
		return
	}
	validateReasoning(fields, reasoning)
	if kind == domain.ProviderBedrock {
		// A region is what a Bedrock endpoint is; the URL is only an override — a VPC interface
		// endpoint, or a local stand-in for one.
		if region == "" {
			fields["region"] = "A Bedrock endpoint needs the region it runs in, such as us-east-1."
		}
		if baseURL != "" && !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
			fields["baseUrl"] = "The base URL must start with http:// or https://."
		}
		return
	}
	switch {
	case baseURL == "":
		fields["baseUrl"] = "A base URL is required."
	case !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://"):
		fields["baseUrl"] = "The base URL must start with http:// or https://."
	}
}

func normalizeModels(fields map[string]string, models []domain.ProviderModel) []domain.ProviderModel {
	normalized := make([]domain.ProviderModel, 0, len(models))
	seen := make(map[string]struct{}, len(models))
	for _, model := range models {
		id := strings.TrimSpace(model.ID)
		if id == "" {
			continue
		}
		if len(id) > 200 {
			fields["models"] = "Keep model ids under 200 characters."
			return normalized
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}

		model.ID = id
		model.Purpose = strings.TrimSpace(model.Purpose)
		if model.Purpose != "" && model.Purpose != domain.ModelPurposeChat &&
			model.Purpose != domain.ModelPurposeUtility {
			fields["models"] = `"` + model.ID + `": say whether it is a chat model or a utility one.`
			return normalized
		}
		model.DisplayName = strings.TrimSpace(model.DisplayName)
		if model.MaxOutputTokens < 0 {
			model.MaxOutputTokens = 0
		}
		model.ContextWindows = normalizeWindows(model.ContextWindows)

		efforts := make([]domain.ReasoningEffort, 0, len(model.ReasoningEfforts))
		seenEffort := map[domain.ReasoningEffort]struct{}{}
		for _, effort := range model.ReasoningEfforts {
			if !effort.Valid() || effort == "" {
				fields["models"] = "Unknown reasoning effort."
				return normalized
			}
			if _, duplicate := seenEffort[effort]; duplicate {
				continue
			}
			seenEffort[effort] = struct{}{}
			efforts = append(efforts, effort)
		}
		model.ReasoningEfforts = efforts

		normalized = append(normalized, model)
	}
	return normalized
}

func upstreamFailure(err error) error {
	if provider.IsAuthFailure(err) {
		return httpx.ValidationError(map[string]string{"apiKey": "The endpoint rejected this key."})
	}
	return httpx.NewError(http.StatusFailedDependency, "upstream_error", err.Error())
}

// normalizeWindows drops empty and duplicate tiers and sorts them ascending, so
// "which one is the ceiling" is answerable by looking at the end of the list.
func normalizeWindows(windows []domain.PresetOption) []domain.PresetOption {
	cleaned := make([]domain.PresetOption, 0, len(windows))
	seen := map[int]struct{}{}
	for _, window := range windows {
		if window.Value <= 0 {
			continue
		}
		if _, duplicate := seen[window.Value]; duplicate {
			continue
		}
		seen[window.Value] = struct{}{}
		cleaned = append(cleaned, domain.PresetOption{
			Label: strings.TrimSpace(window.Label),
			Value: window.Value,
		})
	}
	sort.Slice(cleaned, func(i, j int) bool { return cleaned[i].Value < cleaned[j].Value })
	return cleaned
}

// Test sends one minimal completion through the stored credential. A reachable
// endpoint and a listed model are not proof: the key, the base path and the model
// id only all hold when a completion comes back.
//
// A failed probe is still a 200 — the caller asked "is it working", and "no,
// because …" is an answer, not a server error.
func (s *Service) Test(ctx context.Context, actor *domain.User, id string) (*domain.ProbeResult, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersUpdate); err != nil {
		return nil, err
	}
	item, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	var target *domain.ProviderModel
	for index := range item.Models {
		if item.Models[index].Enabled && len(item.Models[index].ContextWindows) > 0 {
			target = &item.Models[index]
			break
		}
	}
	if target == nil {
		return nil, httpx.ValidationError(map[string]string{
			"models": "Enable a model with at least one context window before testing.",
		})
	}

	client, err := s.client(ctx, item)
	if err != nil {
		return nil, err
	}

	started := time.Now()
	reply, chatErr := client.Chat(ctx, target.ID, "Reply with the single word: ok", 16)
	result := &domain.ProbeResult{
		Model:     target.ID,
		LatencyMS: time.Since(started).Milliseconds(),
	}
	if chatErr != nil {
		result.Error = probeMessage(chatErr)
		return result, nil
	}

	result.OK = true
	result.Reply = truncateText(strings.TrimSpace(reply), 120)
	return result, nil
}

// probeMessage turns an upstream failure into the one sentence an operator can act
// on, because the raw body is usually a nested JSON blob.
func probeMessage(err error) string {
	authFailure := provider.IsAuthFailure(err)
	var upstream *provider.UpstreamError
	if errors.As(err, &upstream) {
		switch {
		case authFailure:
			return "The endpoint rejected the credential. Check the API key."
		case upstream.Status == http.StatusNotFound:
			return "Nothing answered at that path. Check the base URL — it usually ends in /v1."
		case upstream.Status == http.StatusBadRequest:
			return "The endpoint rejected the request: " + truncateText(upstream.Body, 200)
		case upstream.Status >= 500:
			return "The endpoint failed on its side (" + strconv.Itoa(upstream.Status) + ")."
		default:
			return "The endpoint returned " + strconv.Itoa(upstream.Status) + ": " + truncateText(upstream.Body, 200)
		}
	}
	return err.Error()
}

func truncateText(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// DiscoverDraft lists models without a saved provider, so a new endpoint can be
// configured before it is created: fill the URL and key, look at what is there,
// pick a model, save once. The key is used for this request only and never stored.
type DiscoverDraftInput struct {
	Kind       string `json:"kind"`
	BaseURL    string `json:"baseUrl"`
	Region     string `json:"region"`
	APIKey     string `json:"apiKey"`
	ProviderID string `json:"providerId"`
}

func (s *Service) DiscoverDraft(ctx context.Context, actor *domain.User, in DiscoverDraftInput) ([]domain.RemoteModel, error) {
	if err := authorization.Require(ctx, s.authz, actor, domain.PermProvidersUpdate); err != nil {
		return nil, err
	}

	kind := kindOf(in.Kind)
	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	region := strings.TrimSpace(in.Region)
	apiKey := strings.TrimSpace(in.APIKey)

	fields := map[string]string{}
	validateProvider(fields, "draft", "draft", kind, "", baseURL, region)
	delete(fields, "slug")
	delete(fields, "name")

	if kind == domain.ProviderBedrock {
		if len(fields) > 0 {
			return nil, httpx.ValidationError(fields)
		}
		models, err := provider.Bedrock{Region: region, Endpoint: baseURL}.Models(ctx)
		if err != nil {
			return nil, upstreamFailure(err)
		}
		return models, nil
	}

	// Editing an endpoint whose key is already stored: reuse it, because the form
	// deliberately does not echo it back.
	if apiKey == "" && in.ProviderID != "" {
		stored, err := s.repo.ProviderCredential(ctx, in.ProviderID)
		if err != nil && !errors.Is(err, platformdb.ErrNotFound) {
			return nil, err
		}
		if len(stored) > 0 {
			plaintext, err := s.cipher.Open(stored)
			if err != nil {
				return nil, httpx.NewError(http.StatusInternalServerError, "credential_unreadable",
					"Stored credential cannot be decrypted with the current APP_ENCRYPTION_KEY.")
			}
			apiKey = string(plaintext)
		}
	}
	if apiKey == "" {
		fields["apiKey"] = "An API key is required."
	}
	if len(fields) > 0 {
		return nil, httpx.ValidationError(fields)
	}

	client := provider.OpenAI{BaseURL: baseURL, APIKey: apiKey}
	models, err := client.Models(ctx)
	if err != nil {
		return nil, upstreamFailure(err)
	}
	return models, nil
}
