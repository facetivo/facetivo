package messagepush

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
)

const pushInterval = 4 * time.Second

type Service struct {
	store         *Repo
	connectors    *connectors.ConnectorService
	connectorRepo *connectors.Repo
	users         *accounts.UserService
	threads       *conversations.Service
	root          context.Context
}

func New(root context.Context, db *sql.DB, cs *connectors.ConnectorService,
	users *accounts.UserService, threads *conversations.Service) *Service {
	return &Service{store: NewRepo(db), connectors: cs, connectorRepo: connectors.NewRepo(db),
		users: users, threads: threads, root: root}
}

// Push queues a message. A scheduled task (or any other caller) supplies its own
// stable ID; the worker sends it through the connector later.
func (s *Service) Push(ctx context.Context, in PushInput) error {
	if in.ID == "" || in.ConnectorID == "" || in.Content == "" {
		return errors.New("message push needs an id, a connector and content")
	}
	c, err := s.connectorRepo.EnabledConnector(ctx, in.ConnectorID)
	if err != nil {
		return err
	}
	if c.Kind == "wecom" {
		if (in.ChatType != "single" && in.ChatType != "group") || in.ChatID == "" {
			return errors.New("a bot message needs a chat type and a chat id")
		}
	} else {
		in.ChatType, in.ChatID = "webhook", ""
	}
	return s.store.Enqueue(ctx, in)
}

func (s *Service) Start() { go s.run(s.root) }

// One delivery per tick keeps the whole service under WeCom's 20/minute per bot.
// The claim is exclusive, so several API replicas may run this worker at once.
func (s *Service) run(ctx context.Context) {
	ticker := time.NewTicker(pushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		d, err := s.store.Claim(ctx)
		if err != nil {
			slog.Warn("claim message push", "error", err)
			continue
		}
		if d == nil {
			continue
		}
		err = s.connectors.Send(ctx, d.ConnectorID, connectors.Message{
			Title: d.Title, Content: d.Content, ChatType: d.ChatType, ChatID: d.ChatID,
		})
		writeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err == nil {
			err = s.store.Finish(writeCtx, d.ID, d.Attempt)
		} else {
			if recordErr := s.store.Fail(writeCtx, d.ID, d.Attempt, err.Error()); recordErr != nil {
				slog.Error("record message push failure", "id", d.ID, "error", recordErr)
			}
			slog.Warn("message push failed", "id", d.ID, "attempt", d.Attempt, "error", err)
		}
		cancel()
	}
}
