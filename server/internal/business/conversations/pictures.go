package conversations

import (
	"context"
	"log/slog"
	"regexp"
	"strings"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/provider"
)

// partsFor is the newest message that carried pictures, as the pieces it was written in: the tags in
// its text give the order a model reads.
//
// Only the newest: the pictures in a conversation were looked at once, and the transcript keeps them
// where a person can still find them.
func (s *Service) partsFor(ctx context.Context, actor *domain.User,
	history []domain.Message) map[string][]provider.Part {
	if s.pictures == nil || actor == nil {
		return nil
	}
	for at := len(history) - 1; at >= 0; at-- {
		message := history[at]
		if message.Role != domain.RoleUser {
			continue
		}
		refs := pictureRefs(message.Content)
		if len(refs) == 0 {
			continue
		}
		images := make(map[string]provider.Image, len(refs))
		for _, id := range refs {
			item, err := s.pictures.Get(ctx, actor, id)
			if err != nil {
				// A picture that cannot be read is not a reason to lose the words beside it.
				slog.Warn("could not read a picture for the request", "object", id, "error", err)
				continue
			}
			body, err := s.pictures.Body(ctx, item)
			if err != nil {
				slog.Warn("could not read a picture's bytes", "object", id, "error", err)
				continue
			}
			images[id] = provider.Image{Bytes: body, Type: item.ContentType}
		}
		if len(images) == 0 {
			return nil
		}
		return map[string][]provider.Part{message.ID: interleave(message.Content, images)}
	}
	return nil
}

// A message points at a picture with an inline tag: `[[img:<id>]]`, where the id is the object that
// was put away before the message was written.
//
// There is no list of pictures beside the text. The text is what the message contains, and everything
// that needs the pictures — this file, the transcript, the model — reads them from there.
//
// The bracket pair is what leaves ordinary text alone: `[1]` in a paragraph is not a tag, and nobody
// has to escape anything to write about one.
var pictureRef = regexp.MustCompile(`\[\[img:([0-9a-fA-F-]{36})\]\]`)

// pictureRefs is the ids a message points at, in the order it points at them, each once.
func pictureRefs(content string) []string {
	seen := map[string]bool{}
	refs := make([]string, 0, 4)
	for _, found := range pictureRef.FindAllStringSubmatch(content, -1) {
		if !seen[found[1]] {
			seen[found[1]] = true
			refs = append(refs, found[1])
		}
	}
	return refs
}

// withoutPictures is the text with the references taken out: what a reader sees as words.
func withoutPictures(content string) string {
	return pictureRef.ReplaceAllString(content, "")
}

// interleave places each picture where its reference sits, and anything unreferenced after the words
// rather than dropping it: a picture somebody attached is a picture they meant to send.
func interleave(content string, images map[string]provider.Image) []provider.Part {
	parts := make([]provider.Part, 0, len(images)*2+1)
	used := make(map[string]bool, len(images))
	cursor := 0
	for _, found := range pictureRef.FindAllStringSubmatchIndex(content, -1) {
		image, found2 := images[content[found[2]:found[3]]]
		if !found2 || used[content[found[2]:found[3]]] {
			continue
		}
		if words := content[cursor:found[0]]; strings.TrimSpace(words) != "" {
			parts = append(parts, provider.Part{Text: words})
		}
		parts = append(parts, provider.Part{Image: &image})
		used[content[found[2]:found[3]]] = true
		cursor = found[1]
	}
	if words := content[cursor:]; strings.TrimSpace(words) != "" {
		parts = append(parts, provider.Part{Text: words})
	}
	for id, image := range images {
		if !used[id] {
			image := image
			parts = append(parts, provider.Part{Image: &image})
		}
	}
	return parts
}
