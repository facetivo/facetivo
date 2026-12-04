package integrations

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/connectors"
	"github.com/facetivo/facetivo/server/internal/domain"
	"github.com/facetivo/facetivo/server/internal/platform/db"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/facetivo/facetivo/server/internal/platform/secret"
	"github.com/facetivo/facetivo/server/internal/platform/workspace"
)

func TestInboundConnectionReservation(t *testing.T) {
	ctx := context.Background()
	pool, _ := integrationTestPool(t)
	users := accounts.NewRepo(pool)
	person := func(name string) string {
		t.Helper()
		u, err := users.Create(ctx, accountsParams(name))
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	alex, jo := person("alex"), person("jo-manager")
	team := db.NewID()
	if _, err := pool.ExecContext(ctx, `INSERT INTO groups(id,name) VALUES($1,'Team')`, team); err != nil {
		t.Fatal(err)
	}
	scope := workspace.WithAccess(ctx, team, true)
	key, err := secret.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := secret.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	repo := connectors.NewRepo(pool)
	svc := New(pool, &integrationRunner{}, func(ctx context.Context, actor, id string) (*domain.Connector, error) {
		return repo.Connector(ctx, id, actor)
	}, cipher)
	for _, kind := range []string{"webhook", "wecom"} {
		t.Run(kind, func(t *testing.T) {
			source := func() string {
				t.Helper()
				if kind == "webhook" {
					e, _, err := svc.CreateEndpoint(scope, alex, "Inbound")
					if err != nil {
						t.Fatal(err)
					}
					return e.ID
				}
				id := db.NewID()
				err := repo.SaveConnector(scope, domain.Connector{ID: id, GroupID: team, Name: "Bot", Category: "im", Kind: "wecom", IM: &domain.IMConnector{BotID: "bot-" + id}}, []byte("fixture"), true)
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			original, other := source(), source()
			rule := Binding{OwnerType: "agent", OwnerID: db.NewID(), Name: "Agent trigger", Kind: kind, ConnectionID: original, Enabled: false, Input: "{{text}}"}
			created, err := svc.SaveBinding(scope, alex, "", rule)
			if err != nil {
				t.Fatal(err)
			}
			index, err := svc.Index(scope, jo)
			if err != nil || !slices.Equal(index.OccupiedInboundConnectionIDs, []string{original}) {
				t.Fatalf("missing reservation: %+v %v", index, err)
			}
			if len(index.Bindings) != 1 || index.Bindings[0].ID != created.ID || created.Context != "fresh" {
				t.Fatalf("shared Agent trigger or fresh default missing: %+v", index.Bindings)
			}
			if kind == "wecom" {
				if (Binding{Kind: "wecom", OutboundEnabled: true}).WeComReplyMode() != WeComReplyTool {
					t.Fatal("legacy reply config lost the reply tool")
				}
				created.ReplyMode = WeComReplyAssistant
				if _, err := svc.SaveBinding(scope, alex, created.ID, created); err != nil {
					t.Fatal(err)
				}
				saved, err := svc.binding(scope, pool, alex, created.ID)
				if err != nil || saved.WeComReplyMode() != WeComReplyAssistant || !saved.OutboundEnabled {
					t.Fatalf("assistant reply mode did not persist: %+v %v", saved, err)
				}
				invalid := saved
				invalid.ReplyMode = "unsupported"
				if _, err := svc.SaveBinding(scope, alex, saved.ID, invalid); err == nil {
					t.Fatal("invalid WeCom reply mode accepted")
				}
			}
			personal, err := svc.Index(ctx, alex)
			if err != nil || len(personal.OccupiedInboundConnectionIDs) != 0 {
				t.Fatalf("personal space includes team sources: %+v %v", personal, err)
			}
			assertConflict := func(err error) {
				t.Helper()
				var api *httpx.Error
				if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Code != "inbound_connection_already_bound" || api.Fields["connectionId"] == "" {
					t.Fatalf("expected field conflict: %v", err)
				}
			}
			rule.OwnerID = db.NewID()
			_, err = svc.SaveBinding(scope, jo, "", rule)
			assertConflict(err)
			rule.Enabled = true
			rule.ConnectionID = other
			second, err := svc.SaveBinding(scope, jo, "", rule)
			if err != nil {
				t.Fatal(err)
			}
			second.ConnectionID = original
			_, err = svc.SaveBinding(scope, jo, second.ID, second)
			assertConflict(err)
			if err := svc.DeleteBinding(scope, jo, second.ID); err != nil {
				t.Fatal(err)
			}
			created.ConnectionID = other
			if _, err = svc.SaveBinding(scope, alex, created.ID, created); err != nil {
				t.Fatalf("move paused trigger: %v", err)
			}
			rule.ConnectionID = original
			start, results := make(chan struct{}), make(chan error, 2)
			for _, owner := range []string{alex, jo} {
				go func() { <-start; _, err := svc.SaveBinding(scope, owner, "", rule); results <- err }()
			}
			close(start)
			first, last := <-results, <-results
			if first != nil {
				first, last = last, first
			}
			if first != nil {
				t.Fatalf("neither writer succeeded: %v %v", first, last)
			}
			assertConflict(last)
			queued, err := svc.TestBinding(scope, alex, created.ID, []byte(`{"text":"before removal","chatType":"single"}`))
			if err != nil {
				t.Fatal(err)
			}
			if kind == "webhook" {
				err = svc.DeleteEndpoint(scope, jo, other)
			} else {
				err = repo.DeleteConnector(scope, other, jo)
			}
			if err != nil {
				t.Fatal(err)
			}
			detached, err := svc.binding(scope, pool, alex, created.ID)
			if err != nil || detached.ConnectionID != "" || detached.Enabled || detached.Input != created.Input {
				t.Fatalf("deleted inbound source: %+v %v", detached, err)
			}
			if _, err := svc.TestBinding(scope, alex, created.ID, []byte(`{"text":"after removal"}`)); err == nil {
				t.Fatal("ran detached trigger")
			}
			history, err := svc.GetRun(scope, alex, queued.ID)
			if err != nil || history.Status != "skipped" || history.Name != created.Name {
				t.Fatalf("deleted source history: %+v %v", history, err)
			}
			// Remove the two claims so each source type is checked against an empty team index.
			if _, err = pool.ExecContext(ctx, `DELETE FROM integration_bindings WHERE group_id=$1 AND kind=$2`, team, kind); err != nil {
				t.Fatal(err)
			}
		})
	}
}
