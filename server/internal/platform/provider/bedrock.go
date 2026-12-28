package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"

	"gopkg.in/yaml.v3"

	"github.com/facetivo/facetivo/server/internal/domain"
)

// Bedrock talks to one AWS region through the Converse API.
//
// There is no key in this struct on purpose: the SDK's own chain is the credential — an environment
// pair, a shared profile, or the role the workload already runs as — so a workload identity is never
// copied into a column that would outlive it.
type Bedrock struct {
	Region string
	// Endpoint overrides the regional address, for a VPC interface endpoint or a local stand-in.
	Endpoint string
	// Reasoning is how this endpoint wants an effort written. Empty is the OpenAI field, which
	// Bedrock does not read — an endpoint that accepts efforts says which shape it takes.
	Reasoning domain.Reasoning
	// Cache marks the request prefix worth keeping. It is per endpoint because it is per model: a
	// model that does not cache refuses the marker rather than ignoring it.
	Cache   bool
	Timeout time.Duration
}

// effortPlaceholder is where the chosen tier goes. It is a placeholder rather than a template language
// on purpose: the fragment is the endpoint's own, and the only thing this side knows about it is which
// word changes.
const effortPlaceholder = "{{effort}}"

// reasoningFields is the endpoint's own fragment, with the chosen effort where it asked for it.
//
// What the keys mean is the endpoint's business: Nova wants a declared type beside the word, Claude
// wants a token budget instead of one, and this layer knows neither — it knows the fragment has to be
// an object, because that is what gets merged into the request body.
func (b Bedrock) reasoningFields(effort string) map[string]any {
	raw := strings.TrimSpace(string(b.Reasoning))
	if raw == "" {
		return nil
	}
	if strings.Contains(raw, effortPlaceholder) {
		if effort == "" {
			// Nothing was chosen. Sending the fragment anyway would write the placeholder's empty
			// value into an enum field, which the endpoint refuses as malformed rather than reading
			// as "no effort" — so a fragment that needs a tier is not sent without one.
			return nil
		}
		raw = strings.ReplaceAll(raw, effortPlaceholder, effort)
	}
	var fragment map[string]any
	if err := yaml.Unmarshal([]byte(raw), &fragment); err != nil || len(fragment) == 0 {
		return nil
	}
	return fragment
}

// resolved holds one loaded configuration per region and endpoint. What it saves is not the parse —
// the credential inside a configuration is a cache that refreshes itself before it expires — but the
// trip to STS that every message would otherwise pay again.
var resolved sync.Map

// settings resolves the region, the endpoint and the credential chain in one place.
//
// The credential is retrieved here rather than left to the first call: "no AWS credential" is a
// configuration mistake, and it reads better as one sentence than as a validation error returned by
// whichever service happened to be asked first.
func (b Bedrock) settings(ctx context.Context) (aws.Config, error) {
	region := strings.TrimSpace(b.Region)
	if region == "" {
		return aws.Config{}, fmt.Errorf("bedrock needs a region")
	}
	endpoint := strings.TrimSpace(b.Endpoint)
	key := region + "\x00" + endpoint
	if cached, ok := resolved.Load(key); ok {
		return cached.(aws.Config), nil
	}

	options := []func(*config.LoadOptions) error{config.WithRegion(region)}
	if endpoint != "" {
		options = append(options, config.WithBaseEndpoint(endpoint))
	}
	loaded, err := config.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return aws.Config{}, fmt.Errorf("load aws configuration: %w", err)
	}
	if _, err := loaded.Credentials.Retrieve(ctx); err != nil {
		return aws.Config{}, fmt.Errorf("no aws credential: %w", err)
	}
	resolved.Store(key, loaded)
	return loaded, nil
}

func (b Bedrock) deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := b.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

// Models lists what Bedrock offers in this region — the base models and the cross-region profiles.
//
// Both, because they are not interchangeable: a base model id is often refused for on-demand
// throughput ("retry with an inference profile"), and the profile is what a conversation is actually
// pointed at.
func (b Bedrock) Models(ctx context.Context) ([]domain.RemoteModel, error) {
	loaded, err := b.settings(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := b.deadline(ctx)
	defer cancel()

	control := bedrock.NewFromConfig(loaded)
	found, err := control.ListFoundationModels(ctx, &bedrock.ListFoundationModelsInput{})
	if err != nil {
		return nil, bedrockFailure(err)
	}
	models := make([]domain.RemoteModel, 0, len(found.ModelSummaries))
	for _, one := range found.ModelSummaries {
		if one.ModelId == nil {
			continue
		}
		item := domain.RemoteModel{ID: *one.ModelId}
		if one.ProviderName != nil {
			item.OwnedBy = *one.ProviderName
		}
		models = append(models, item)
	}

	// A profile is a bonus: an account without the permission to list them still has models.
	if profiles, err := control.ListInferenceProfiles(ctx, &bedrock.ListInferenceProfilesInput{}); err == nil {
		for _, one := range profiles.InferenceProfileSummaries {
			if one.InferenceProfileId == nil {
				continue
			}
			models = append(models, domain.RemoteModel{ID: *one.InferenceProfileId, OwnedBy: "inference profile"})
		}
	}
	return models, nil
}

// Chat sends the smallest possible completion, which is what proves the region, the credential and
// the model id together.
func (b Bedrock) Chat(ctx context.Context, model, prompt string, maxTokens int) (string, error) {
	loaded, err := b.settings(ctx)
	if err != nil {
		return "", err
	}
	ctx, cancel := b.deadline(ctx)
	defer cancel()

	if maxTokens <= 0 {
		maxTokens = 16
	}
	answer, err := bedrockruntime.NewFromConfig(loaded).Converse(ctx, &bedrockruntime.ConverseInput{
		ModelId:         aws.String(model),
		Messages:        []bedrocktypes.Message{userSaid(prompt)},
		InferenceConfig: &bedrocktypes.InferenceConfiguration{MaxTokens: aws.Int32(int32(maxTokens))},
	})
	if err != nil {
		return "", bedrockFailure(err)
	}
	message, ok := answer.Output.(*bedrocktypes.ConverseOutputMemberMessage)
	if !ok {
		return "", &UpstreamError{Status: 200, Body: "no message in the response"}
	}
	var said strings.Builder
	for _, block := range message.Value.Content {
		if text, ok := block.(*bedrocktypes.ContentBlockMemberText); ok {
			said.WriteString(text.Value)
		}
	}
	return said.String(), nil
}

// Stream sends a conversation and reports each piece as it arrives.
//
// What is not carried back is the reasoning a thinking model produced: Converse wants it returned on
// the assistant turn together with a signature, and a transcript kept after the fact holds the words
// without the signature. The words are still reported and still stored — they are the model's working
// out, not what it said — they are simply not replayed upstream.
func (b Bedrock) Stream(ctx context.Context, model string, messages []ChatMessage, opts ChatOptions,
	emit func(Delta) error) (StreamResult, error) {

	loaded, err := b.settings(ctx)
	if err != nil {
		return StreamResult{}, err
	}

	input := &bedrockruntime.ConverseStreamInput{
		ModelId:  aws.String(model),
		System:   systemSaid(messages, b.Cache),
		Messages: conversation(messages, b.Cache),
	}
	if opts.MaxTokens > 0 {
		input.InferenceConfig = &bedrocktypes.InferenceConfiguration{
			MaxTokens: aws.Int32(int32(opts.MaxTokens)),
		}
	}
	if fields := b.reasoningFields(strings.TrimSpace(opts.ReasoningEffort)); fields != nil {
		input.AdditionalModelRequestFields = document.NewLazyDocument(fields)
	}
	if tools := toolConfiguration(opts.Tools); tools != nil {
		input.ToolConfig = tools
	}

	answer, err := bedrockruntime.NewFromConfig(loaded).ConverseStream(ctx, input)
	if err != nil {
		return StreamResult{}, bedrockFailure(err)
	}

	stream := answer.GetStream()
	var (
		said      strings.Builder
		reasoning strings.Builder
		signature strings.Builder
		calls     = map[int32]*domain.ToolCall{}
		order     []int32
		usage     domain.Usage
		limited   bool
	)
	// Closing the stream is what unblocks a read of an endpoint that went quiet without ending. The
	// flag is what tells that apart from an endpoint that ended properly: the read that follows a
	// close reports a cancelled context, which says nothing about who cancelled it.
	var stalled atomic.Bool
	idle := time.AfterFunc(streamIdle, func() {
		stalled.Store(true)
		_ = stream.Close()
	})
	defer idle.Stop()

	for event := range stream.Events() {
		idle.Reset(streamIdle)
		switch one := event.(type) {
		case *bedrocktypes.ConverseStreamOutputMemberContentBlockStart:
			start, ok := one.Value.Start.(*bedrocktypes.ContentBlockStartMemberToolUse)
			if !ok || one.Value.ContentBlockIndex == nil {
				continue
			}
			call := &domain.ToolCall{
				ID:   aws.ToString(start.Value.ToolUseId),
				Name: aws.ToString(start.Value.Name),
			}
			calls[*one.Value.ContentBlockIndex] = call
			order = append(order, *one.Value.ContentBlockIndex)

		case *bedrocktypes.ConverseStreamOutputMemberContentBlockDelta:
			switch delta := one.Value.Delta.(type) {
			case *bedrocktypes.ContentBlockDeltaMemberText:
				said.WriteString(delta.Value)
				if err := emit(Delta{Text: delta.Value}); err != nil {
					return collected(said.String(), reasoning.String(), signature.String(), calls,
						order, usage), err
				}
			case *bedrocktypes.ContentBlockDeltaMemberReasoningContent:
				switch piece := delta.Value.(type) {
				case *bedrocktypes.ReasoningContentBlockDeltaMemberText:
					if piece.Value == "" {
						continue
					}
					reasoning.WriteString(piece.Value)
					if err := emit(Delta{Reasoning: piece.Value}); err != nil {
						return collected(said.String(), reasoning.String(), signature.String(), calls,
							order, usage), err
					}
				case *bedrocktypes.ReasoningContentBlockDeltaMemberSignature:
					// Arrives in pieces like the text does, and is worth exactly as much as the
					// working-out it signs: a turn handed back without it is refused.
					signature.WriteString(piece.Value)
				}
			case *bedrocktypes.ContentBlockDeltaMemberToolUse:
				// The arguments of a call stream in pieces that only mean anything concatenated.
				if one.Value.ContentBlockIndex == nil || delta.Value.Input == nil {
					continue
				}
				if call, ok := calls[*one.Value.ContentBlockIndex]; ok {
					call.Arguments += *delta.Value.Input
				}
			}

		case *bedrocktypes.ConverseStreamOutputMemberMessageStop:
			limited = one.Value.StopReason != bedrocktypes.StopReasonEndTurn && one.Value.StopReason != bedrocktypes.StopReasonToolUse
		case *bedrocktypes.ConverseStreamOutputMemberMetadata:
			if one.Value.Usage == nil {
				continue
			}
			// Bedrock counts what the cache served apart from what was tokenized fresh, and reports
			// the prompt as the fresh part alone. A budget computed from that one number would
			// believe a cached thread is nearly empty, so the three are added back together.
			fresh := int(aws.ToInt32(one.Value.Usage.InputTokens))
			read := int(aws.ToInt32(one.Value.Usage.CacheReadInputTokens))
			written := int(aws.ToInt32(one.Value.Usage.CacheWriteInputTokens))
			usage = domain.Usage{
				PromptTokens:     fresh + read + written,
				CompletionTokens: int(aws.ToInt32(one.Value.Usage.OutputTokens)),
				CachedTokens:     read,
				CacheWriteTokens: written,
			}
		}
	}
	result := collected(said.String(), reasoning.String(), signature.String(), calls, order, usage)
	result.Limited = limited
	if stalled.Load() {
		return result, ErrUpstreamIdle
	}
	if err := stream.Err(); err != nil {
		return result, bedrockFailure(err)
	}
	return result, nil
}

func collected(text, reasoning, signature string, calls map[int32]*domain.ToolCall, order []int32,
	usage domain.Usage) StreamResult {

	result := StreamResult{
		Text:               text,
		Reasoning:          reasoning,
		ReasoningSignature: signature,
		Usage:              usage,
	}
	for _, index := range order {
		result.ToolCalls = append(result.ToolCalls, *calls[index])
	}
	return result
}

func userSaid(prompt string) bedrocktypes.Message {
	return bedrocktypes.Message{
		Role:    bedrocktypes.ConversationRoleUser,
		Content: []bedrocktypes.ContentBlock{&bedrocktypes.ContentBlockMemberText{Value: prompt}},
	}
}

// systemSaid collects every system turn into the one place Converse reads them from. A system turn is
// not a message there, and writing it as one is refused.
// bedrockFormat is the media type as Converse spells it, and whether it is one it accepts at all.
// An unknown type is dropped rather than guessed at: an endpoint told `png` about a PDF refuses the
// whole request, and the sentence around it is worth keeping.
func bedrockFormat(mediaType string) (bedrocktypes.ImageFormat, bool) {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "image/png":
		return bedrocktypes.ImageFormatPng, true
	case "image/jpeg", "image/jpg":
		return bedrocktypes.ImageFormatJpeg, true
	case "image/gif":
		return bedrocktypes.ImageFormatGif, true
	case "image/webp":
		return bedrocktypes.ImageFormatWebp, true
	}
	return "", false
}

func systemSaid(messages []ChatMessage, cache bool) []bedrocktypes.SystemContentBlock {
	var blocks []bedrocktypes.SystemContentBlock
	for _, message := range messages {
		if message.Role != systemRole || strings.TrimSpace(message.Content) == "" {
			continue
		}
		blocks = append(blocks, &bedrocktypes.SystemContentBlockMemberText{Value: message.Content})
	}
	if cache && len(blocks) > 0 {
		blocks = append(blocks, &bedrocktypes.SystemContentBlockMemberCachePoint{Value: cachePoint()})
	}
	return blocks
}

// cachePoint marks everything before it as worth keeping. Two are used per request — one after the
// system turn, one after the last message — which is what makes a conversation that only appends read
// the thread back from cache and pay for the new turn alone.
func cachePoint() bedrocktypes.CachePointBlock {
	return bedrocktypes.CachePointBlock{Type: bedrocktypes.CachePointTypeDefault}
}

const systemRole = "system"

// conversation turns our transcript into the turns Converse reads: a tool result is a block of the
// user turn that answers the call, and the calls a model made are blocks of its own turn.
func conversation(messages []ChatMessage, cache bool) []bedrocktypes.Message {
	turns := make([]bedrocktypes.Message, 0, len(messages))
	// Where the user turns ended up, so the breakpoints can be put back on them below.
	asked := make([]int, 0, len(messages))
	// A name the wire refuses poisons every turn it stays in the history, so the call is left out
	// of the request together with its result. Both or neither: Converse refuses a result whose
	// call is missing, exactly as it refuses the call whose name it cannot read.
	usable := make(map[string]bool, len(messages))
	for _, message := range messages {
		for _, call := range message.ToolCalls {
			if wireName(call.Name) != "" {
				usable[call.ID] = true
			}
		}
	}
	// Converse reads one turn's answers together: an assistant message that asked four tools is
	// followed by a single user message carrying four results, not by four messages. Splitting them
	// is refused with "Expected toolResult blocks", because the second answer is not an answer to
	// anything the turn before it asked.
	answering := false
	for _, message := range messages {
		if message.Role == systemRole {
			continue
		}
		role := bedrocktypes.ConversationRoleUser
		if message.Role == string(domain.RoleAssistant) {
			role = bedrocktypes.ConversationRoleAssistant
		}
		blocks := make([]bedrocktypes.ContentBlock, 0, len(message.ToolCalls)+2)
		// A thinking model wants its own working-out handed back, unmodified, before the turn it
		// produced. The signature is what makes it verifiable, so the two go back together or not
		// at all.
		if role == bedrocktypes.ConversationRoleAssistant && message.Reasoning != "" {
			words, signature := message.Reasoning, message.ReasoningSignature
			reasoned := bedrocktypes.ReasoningTextBlock{Text: &words}
			if signature != "" {
				reasoned.Signature = &signature
			}
			blocks = append(blocks, &bedrocktypes.ContentBlockMemberReasoningContent{
				Value: &bedrocktypes.ReasoningContentBlockMemberReasoningText{Value: reasoned},
			})
		}
		switch {
		case message.ToolCallID != "" && !usable[message.ToolCallID]:
			continue
		case message.ToolCallID != "":
			blocks = append(blocks, &bedrocktypes.ContentBlockMemberToolResult{
				Value: bedrocktypes.ToolResultBlock{
					ToolUseId: aws.String(message.ToolCallID),
					Content: []bedrocktypes.ToolResultContentBlock{
						&bedrocktypes.ToolResultContentBlockMemberText{Value: message.Content},
					},
				},
			})
		case message.Content != "" && len(message.Parts) == 0:
			// Parts, when there are any, are the whole content: sending this too would hand the
			// model the sentence twice, once with its tag still in it.
			blocks = append(blocks, &bedrocktypes.ContentBlockMemberText{Value: message.Content})
		}
		// The turn as it was written, in order: a sentence, the picture it is about, the next
		// sentence. That is what makes "this one" mean the one just above it.
		for _, part := range message.Parts {
			if part.Image == nil {
				if text := strings.TrimSpace(part.Text); text != "" {
					blocks = append(blocks, &bedrocktypes.ContentBlockMemberText{Value: part.Text})
				}
				continue
			}
			if format, ok := bedrockFormat(part.Image.Type); ok {
				blocks = append(blocks, &bedrocktypes.ContentBlockMemberImage{Value: bedrocktypes.ImageBlock{
					Format: format,
					Source: &bedrocktypes.ImageSourceMemberBytes{Value: part.Image.Bytes},
				}})
			}
		}
		for _, call := range message.ToolCalls {
			if !usable[call.ID] {
				continue
			}
			blocks = append(blocks, &bedrocktypes.ContentBlockMemberToolUse{
				Value: bedrocktypes.ToolUseBlock{
					ToolUseId: aws.String(call.ID),
					Name:      aws.String(wireName(call.Name)),
					Input:     documentOf(call.Arguments),
				},
			})
		}
		if len(blocks) == 0 {
			continue
		}
		if answering && message.ToolCallID != "" && len(turns) > 0 {
			turns[len(turns)-1].Content = append(turns[len(turns)-1].Content, blocks...)
			continue
		}
		turns = append(turns, bedrocktypes.Message{Role: role, Content: blocks})
		answering = message.ToolCallID != ""
		if role == bedrocktypes.ConversationRoleUser {
			asked = append(asked, len(turns)-1)
		}
	}
	// A breakpoint is a position, not a distance: what this turn writes is what the next turn reads
	// back, so the last few turns keep theirs and the older ones fall away. Four is the ceiling for a
	// request and the system turn takes one, which is why three are marked here.
	if cache {
		from := len(asked) - 3
		if from < 0 {
			from = 0
		}
		for _, at := range asked[from:] {
			turns[at].Content = append(turns[at].Content,
				&bedrocktypes.ContentBlockMemberCachePoint{Value: cachePoint()})
		}
	}
	return turns
}

// documentOf is a tool's arguments as the document Converse wants. Broken JSON becomes an empty
// object: a model that wrote nonsense asked for a call it cannot have, and losing the arguments is
// smaller than losing the turn.
// wireName is the name a call may be sent under, at either end of its life: read from the stream,
// where a model may leak its own formatting into it, and written back into a history Converse will
// validate before it reads a word of it. A model that leaks its own formatting into the
// name ("dataset_list<|channel|>commentary") still gets its call run: the marker is dropped, and a
// name that is nothing but marker is left unusable rather than sent as a broken one.
func wireName(raw string) string {
	name := raw
	if at := strings.Index(name, "<|"); at >= 0 {
		name = name[:at]
	}
	if at := strings.LastIndex(name, "to=functions."); at >= 0 {
		name = name[at+len("to=functions."):]
	}
	name = strings.TrimSpace(name)
	// What is left of a harmony header is the protocol's own vocabulary, not a tool.
	switch name {
	case "assistant", "user", "system", "tool", "commentary", "analysis":
		return ""
	}
	for _, one := range name {
		switch {
		case one >= 'a' && one <= 'z', one >= 'A' && one <= 'Z',
			one >= '0' && one <= '9', one == '_', one == '-':
		default:
			return ""
		}
	}
	return name
}

func documentOf(arguments string) document.Interface {
	var value any
	if strings.TrimSpace(arguments) == "" || json.Unmarshal([]byte(arguments), &value) != nil {
		return document.NewLazyDocument(map[string]any{})
	}
	return document.NewLazyDocument(value)
}

func toolConfiguration(specs []domain.ToolSpec) *bedrocktypes.ToolConfiguration {
	if len(specs) == 0 {
		return nil
	}
	tools := make([]bedrocktypes.Tool, 0, len(specs))
	for _, spec := range specs {
		var schema any
		if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		name, description := spec.Name, spec.Description
		tools = append(tools, &bedrocktypes.ToolMemberToolSpec{Value: bedrocktypes.ToolSpecification{
			Name:        &name,
			Description: &description,
			InputSchema: &bedrocktypes.ToolInputSchemaMemberJson{
				Value: document.NewLazyDocument(schema),
			},
		}})
	}
	return &bedrocktypes.ToolConfiguration{Tools: tools}
}

// bedrockFailure keeps the status and the sentence, so a rejected credential reads as one instead of
// as "the request failed".
func bedrockFailure(err error) error {
	if err == nil {
		return nil
	}
	var response *awshttp.ResponseError
	if errors.As(err, &response) {
		return &UpstreamError{Status: response.HTTPStatusCode(), Body: truncate([]byte(err.Error()), 400)}
	}
	return err
}
