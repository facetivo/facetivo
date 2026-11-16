package documents

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
)

// Which documents run as written without asking, and what was vouched for.
//
// The sandbox is what keeps a document away from the application; this is not a permission the
// server enforces, and a server that refused to draw a document would be answering a question about
// somebody's own browser. What is stored is the answer, so that it is the same on every device they
// sign in from, and so that "I trust what this person sends me" is a setting somebody can find
// again instead of a flag only one machine knows about.
//
// Three principals, because there are three things worth vouching for: one document as it is now,
// the writer of it, and the place it lives in. The narrowest is the only one tied to a text — a
// document keeps its address while its body changes, and the body is the code.

// Trust is one standing answer: this document, this writer's documents, or this place's.
type Trust struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	// BodySha256 is set for a document and empty for a source: what a document trust is anchored to.
	BodySha256 string `json:"bodySha256,omitempty"`
}

const (
	trustWriter   = "user"
	trustSpace    = "group"
	trustDocument = "document"
)

// Trusts is everything this person has vouched for.
func (s *Service) Trusts(ctx context.Context, actor *domain.User) ([]Trust, error) {
	return s.repo.Trusts(ctx, actor.ID)
}

// SetTrust records or withdraws one answer.
//
// For a document the digest is the server's, not the caller's: the whole point of anchoring to a
// text is that the text is the one the server has. A client that sent its own would be asking to
// trust something nobody is looking at.
func (s *Service) SetTrust(ctx context.Context, actor *domain.User, principalType, principalID string, trusted bool) error {
	id, digest, err := s.checkTrust(ctx, actor, principalType, principalID)
	if err != nil {
		return err
	}
	return s.repo.SetTrust(ctx, actor.ID, principalType, id, digest, trusted)
}

func (s *Service) checkTrust(ctx context.Context, actor *domain.User, principalType, principalID string) (string, string, error) {
	switch principalType {
	case trustWriter, trustSpace, trustDocument:
	default:
		return "", "", httpx.ValidationError(map[string]string{
			"type": "A document, a writer or a space.",
		})
	}
	id, err := uuid.Parse(principalID)
	if err != nil {
		return "", "", httpx.ValidationError(map[string]string{"id": "Unknown principal."})
	}

	switch principalType {
	case trustDocument:
		// Readable by this person, or it is not theirs to vouch for. The digest comes off the row
		// this read returns, so the answer is anchored to what the server holds.
		doc, err := s.Get(ctx, actor, id.String())
		if err != nil {
			return "", "", err
		}
		return id.String(), doc.BodySHA256, nil
	case trustSpace:
		// Whoever may read what the space holds may vouch for it, and a space open to everyone is
		// readable by everyone.
		seen, err := s.members.CanSee(ctx, id.String(), actor.ID)
		if err != nil {
			return "", "", fmt.Errorf("check membership: %w", err)
		}
		if !seen {
			return "", "", httpx.ErrNotFound
		}
	default:
		// A writer is trustable whether or not they have written anything yet: the answer is about
		// them, and they may write something tomorrow.
		exists, err := s.repo.AccountExists(ctx, id.String())
		if err != nil {
			return "", "", err
		}
		if !exists {
			return "", "", httpx.ErrNotFound
		}
	}
	return id.String(), "", nil
}

// Trusts reads the answers, dropping the ones whose principal is gone. Nothing cascades their
// deletion — the column points into three tables — so the read is where a deleted document or
// account stops being trusted.
func (r *Repo) Trusts(ctx context.Context, userID string) ([]Trust, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.principal_type, t.principal_id, COALESCE(t.body_sha256, '')
		  FROM document_run_trust t
		 WHERE t.user_id = $1
		   AND ((t.principal_type = 'user'
		         AND EXISTS (SELECT 1 FROM users u WHERE u.id = t.principal_id AND u.deleted_at IS NULL))
		    OR  (t.principal_type = 'group'
		         AND EXISTS (SELECT 1 FROM groups g WHERE g.id = t.principal_id))
		    OR  (t.principal_type = 'document'
		         AND EXISTS (SELECT 1 FROM documents d WHERE d.id = t.principal_id)))
		 ORDER BY t.created_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("read document trust: %w", err)
	}
	defer rows.Close()
	trusts := make([]Trust, 0, 4)
	for rows.Next() {
		var one Trust
		if err := rows.Scan(&one.Type, &one.ID, &one.BodySha256); err != nil {
			return nil, err
		}
		trusts = append(trusts, one)
	}
	return trusts, rows.Err()
}

// SetTrust keeps one row per answer: vouching writes it, withdrawing removes it. Trusting a
// document again after it changed replaces the digest rather than adding a second row — the answer
// is about that document, and a document has one current text.
func (r *Repo) SetTrust(ctx context.Context, userID, principalType, principalID, digest string, trusted bool) error {
	if !trusted {
		if _, err := r.db.ExecContext(ctx, `
			DELETE FROM document_run_trust
			 WHERE user_id = $1 AND principal_type = $2 AND principal_id = $3`,
			userID, principalType, principalID); err != nil {
			return fmt.Errorf("withdraw document trust: %w", err)
		}
		return nil
	}
	if _, err := r.db.ExecContext(ctx, `
		INSERT INTO document_run_trust (user_id, principal_type, principal_id, body_sha256)
		VALUES ($1, $2, $3, NULLIF($4, ''))
		ON CONFLICT (user_id, principal_type, principal_id)
		DO UPDATE SET body_sha256 = EXCLUDED.body_sha256`,
		userID, principalType, principalID, digest); err != nil {
		return fmt.Errorf("record document trust: %w", err)
	}
	return nil
}

func (r *Repo) AccountExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL)`, id).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("read account: %w", err)
	}
	return exists, nil
}
