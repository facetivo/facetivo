package conversations

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/objects"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// A share is a published selection of a conversation: the messages somebody ticked, copied at the
// moment they ticked them. It is not a window onto the thread — a link handed to a reader must not
// widen because the author kept typing, and must not break because the author tidied up.
const (
	ShareTitleLimit   = 120
	shareMessageLimit = 200
)

// A link is a loan, not a gift. Two terms, both short: a week for "look at this now", a month for
// "keep it for the review". There is no open-ended option — a link that never ends is a link nobody
// remembers to end.
const (
	ShareWeek  = 7
	ShareMonth = 30
)

func shareTerm(days int) (time.Duration, bool) {
	switch days {
	case ShareWeek:
		return ShareWeek * 24 * time.Hour, true
	case ShareMonth:
		return ShareMonth * 24 * time.Hour, true
	}
	return 0, false
}

// ShareItem is one published message: what it said, and — when the sharer said so — the calls behind
// it, already flattened into what a reader needs.
type ShareItem struct {
	Position int          `json:"position"`
	Role     string       `json:"role"`
	Content  string       `json:"content"`
	Tools    []SharedTool `json:"tools,omitempty"`
}

// SharedTool is a call as a reader sees it: no result message id, no version, no bookkeeping.
type SharedTool struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments,omitempty"`
	Result    string `json:"result,omitempty"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// Share is what a link resolves to.
type Share struct {
	Token     string      `json:"token"`
	Title     string      `json:"title"`
	CreatedAt time.Time   `json:"createdAt"`
	Items     []ShareItem `json:"items"`
	// CreatedBy and RevokedAt are the author's business rather than a reader's: the reader endpoint
	// reads them to answer "is this still shared", and never sends them back out.
	CreatedBy string     `json:"-"`
	RevokedAt *time.Time `json:"-"`
	// ExpiresAt is the other way a link stops working, and it is worth saying out loud on the page.
	ExpiresAt time.Time `json:"expiresAt"`
}

// ShareSummary is one link as its author sees it in a list.
type ShareSummary struct {
	Token        string    `json:"token"`
	Title        string    `json:"title"`
	Items        int       `json:"items"`
	IncludeTools bool      `json:"includeTools"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

type CreateShareInput struct {
	MessageIDs   []string `json:"messageIds"`
	IncludeTools bool     `json:"includeTools"`
	// IncludeImages forks the pictures a shared message points at into the link's own prefix, so a
	// reader holding the link sees them without any right to the original. Off by default: pictures
	// are heavier than text and often the reason somebody is sharing a screenshot rather than words.
	IncludeImages bool   `json:"includeImages"`
	Title         string `json:"title"`
	// ExpiresInDays is 7 or 30. Anything else, including zero, is refused rather than guessed: the
	// term is the sharer's decision and both answers are short.
	ExpiresInDays int `json:"expiresInDays"`
}

// Share publishes the messages this person chose. Only the conversation's author may share it, and
// only messages that are actually in it: a share is a selection of what exists, not a new message.
func (s *Service) Share(ctx context.Context, actor *domain.User, conversationID string,
	in CreateShareInput) (*Share, error) {
	conversation, err := s.Get(ctx, actor, conversationID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(in.MessageIDs))
	seen := make(map[string]bool, len(in.MessageIDs))
	for _, id := range in.MessageIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, httpx.ValidationError(map[string]string{"messageIds": "Choose at least one message."})
	}
	if len(ids) > shareMessageLimit {
		return nil, httpx.ValidationError(map[string]string{
			"messageIds": fmt.Sprintf("Share at most %d messages at a time.", shareMessageLimit),
		})
	}
	term, ok := shareTerm(in.ExpiresInDays)
	if !ok {
		return nil, httpx.ValidationError(map[string]string{
			"expiresInDays": "A link lasts a week (7) or a month (30).",
		})
	}
	title := strings.TrimSpace(in.Title)
	if len([]rune(title)) > ShareTitleLimit {
		title = string([]rune(title)[:ShareTitleLimit])
	}
	if title == "" {
		title = conversation.Title
	}

	token, err := newShareToken()
	if err != nil {
		return nil, err
	}

	messages, err := s.repo.MessagesByID(ctx, conversationID, ids)
	if err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, httpx.ErrNotFound
	}
	items, err := s.publishItems(ctx, conversationID, messages, in.IncludeTools)
	if err != nil {
		return nil, err
	}
	if in.IncludeImages {
		if items, err = s.forkImages(ctx, actor, token, items); err != nil {
			return nil, err
		}
	}
	expiresAt := time.Now().UTC().Add(term)
	if err := s.repo.CreateShare(ctx, token, conversationID, actor.ID, title,
		in.IncludeTools, expiresAt, items); err != nil {
		return nil, err
	}
	httpx.Logger(ctx).Info("conversation shared", "actor_id", actor.ID,
		"conversation_id", conversationID, "items", len(items), "tools", in.IncludeTools)
	return &Share{Token: token, Title: title, CreatedAt: time.Now().UTC(),
		ExpiresAt: expiresAt, Items: items}, nil
}

// publishItems flattens the chosen messages into what a reader gets. The order is the transcript's,
// not the order they were ticked in: a reader reads a conversation the way it happened.
//
// Three roles are not what a reader came for. A reasoning trace is the model thinking aloud, and it
// stays in the conversation that produced it. A tool call carries no text at all. A tool result is
// the data that was queried — it travels only when the sharer said the SQL goes with the answer,
// because otherwise a page that looks like a chat is quietly publishing a table.
func (s *Service) publishItems(ctx context.Context, conversationID string,
	messages []domain.Message, includeTools bool) ([]ShareItem, error) {
	sortMessagesBySeq(messages)
	items := make([]ShareItem, 0, len(messages))
	for _, message := range messages {
		if message.Role == domain.RoleReasoning || message.Role == domain.RoleToolCall {
			continue
		}
		if message.Role == domain.RoleToolResult && !includeTools {
			continue
		}
		position := len(items)
		item := ShareItem{Position: position, Role: string(message.Role), Content: message.Content}
		if includeTools && message.Role == domain.RoleToolResult && message.ToolCallID != "" {
			calls, err := s.repo.ToolCallsByIDs(ctx, conversationID, []string{message.ToolCallID})
			if err != nil {
				return nil, err
			}
			for _, call := range calls {
				item.Tools = append(item.Tools, SharedTool{
					Name: call.Name, Arguments: call.Arguments, Result: call.Result,
					Status: string(call.Status), ErrorCode: call.ErrorCode,
				})
			}
		}
		items = append(items, item)
	}
	return items, nil
}

// forkImages copies the pictures a published message points at into the link's own prefix and
// rewrites the references to the copies. A reader of a share has no right to the conversation's
// objects, and giving them one would mean the link outlived its own expiry: the bytes go with it.
func (s *Service) forkImages(ctx context.Context, actor *domain.User, token string,
	items []ShareItem) ([]ShareItem, error) {
	if s.objects == nil {
		return items, nil
	}
	prefix := ShareObjectPrefix(token)
	copied := make(map[string]string, 4)
	for index, item := range items {
		content := item.Content
		for _, id := range pictureRefs(content) {
			replacement, seen := copied[id]
			if !seen {
				source, err := s.objects.Get(ctx, actor, id)
				if err != nil {
					// A picture that is gone, or that the sharer may no longer read, is left as it is:
					// the message is still worth publishing without it.
					continue
				}
				body, err := s.objects.Body(ctx, source)
				if err != nil {
					continue
				}
				// No origin: an origin is `kind:uuid`, a link is not a row anything sweeps against,
				// and tying the copy to the conversation would delete it with a thread whose share
				// is still out there.
				forked, err := s.objects.Put(ctx, actor, objects.PutInput{
					Kind: "share", ContentType: source.ContentType, Body: body, Prefix: prefix,
				})
				if err != nil {
					return nil, err
				}
				replacement = forked.ID
				copied[id] = replacement
			}
			content = strings.ReplaceAll(content, pictureTag(id), pictureTag(replacement))
		}
		items[index].Content = content
	}
	return items, nil
}

// pictureTag is how a message points at a picture: the tag the composer writes.
func pictureTag(id string) string { return "[[img:" + id + "]]" }

// ShareObjectPrefix is where a link's own copies live. The token is in it, so an object answers to
// exactly one link and nothing else.
func ShareObjectPrefix(token string) string { return "share/" + token + "/" }

// Shared is what a link resolves to, and it needs no account: the token is the whole authorization,
// which is why it is long, random, and revocable.
func (s *Service) Shared(ctx context.Context, token string) (*Share, error) {
	share, err := s.repo.ShareByToken(ctx, token)
	if errors.Is(err, platformdb.ErrNotFound) {
		return nil, httpx.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if share.RevokedAt != nil {
		return nil, httpx.NewError(http.StatusGone, "share_revoked", "This link is no longer shared.")
	}
	if !share.ExpiresAt.IsZero() && time.Now().UTC().After(share.ExpiresAt) {
		return nil, httpx.NewError(http.StatusGone, "share_expired", "This link has expired.")
	}
	return share, nil
}

// dropSharedObjects deletes what a link copied. Best effort: a picture that will not delete is not a
// reason to refuse the revocation, which is the part that has to happen.
func (s *Service) dropSharedObjects(ctx context.Context, actor *domain.User, token string) {
	if s.objects == nil {
		return
	}
	page, err := s.objects.List(ctx, actor, ShareObjectPrefix(token), nil, time.Now().UTC(), 200)
	if err != nil {
		return
	}
	for _, item := range page.Items {
		if err := s.objects.Delete(ctx, actor, item.ID); err != nil {
			httpx.Logger(ctx).Warn("could not delete a shared picture", "object", item.ID, "error", err)
		}
	}
}

// SharedObject is one picture a link copied, read through the link rather than through any account.
func (s *Service) SharedObject(ctx context.Context, token, objectID string) (*domain.Object, []byte, error) {
	if s.objects == nil {
		return nil, nil, httpx.ErrNotFound
	}
	return s.objects.BodyForPrefix(ctx, ShareObjectPrefix(token), objectID)
}

// Shares is the links this conversation has, newest first, for the page that manages them.
func (s *Service) Shares(ctx context.Context, actor *domain.User, conversationID string) ([]ShareSummary, error) {
	if _, err := s.Get(ctx, actor, conversationID); err != nil {
		return nil, err
	}
	return s.repo.SharesOf(ctx, conversationID)
}

// Revoke ends a link. The rows stay: who shared what, and when it stopped, is worth knowing.
func (s *Service) Revoke(ctx context.Context, actor *domain.User, token string) error {
	share, err := s.repo.ShareByToken(ctx, token)
	if errors.Is(err, platformdb.ErrNotFound) {
		return httpx.ErrNotFound
	}
	if err != nil {
		return err
	}
	if share.CreatedBy != actor.ID {
		return httpx.ErrNotFound
	}
	if err := s.repo.RevokeShare(ctx, token); err != nil {
		return err
	}
	// The copies the link took with it go too. Otherwise a revoked link leaves its pictures in the
	// store for ever, which is the one thing revocation is supposed to prevent.
	s.dropSharedObjects(ctx, actor, token)
	httpx.Logger(ctx).Info("share revoked", "actor_id", actor.ID, "token_prefix", token[:8])
	return nil
}

func newShareToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("share token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func sortMessagesBySeq(messages []domain.Message) {
	for i := 1; i < len(messages); i++ {
		for j := i; j > 0 && messages[j-1].Seq > messages[j].Seq; j-- {
			messages[j-1], messages[j] = messages[j], messages[j-1]
		}
	}
}
