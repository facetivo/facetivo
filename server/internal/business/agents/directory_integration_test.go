package agents

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/groups"
	"github.com/facetivo/facetivo/server/internal/domain"
	platformdb "github.com/facetivo/facetivo/server/internal/platform/db"
)

func TestAgentDirectorySearchAndShareTargetPages(t *testing.T) {
	dsn := os.Getenv("AGENTS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("Set AGENTS_TEST_DATABASE_URL to an empty PostgreSQL test database")
	}
	ctx := context.Background()
	if err := platformdb.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := platformdb.Open(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}

	owner := &domain.User{ID: platformdb.NewID(), Role: domain.RoleOwner}
	member := &domain.User{ID: platformdb.NewID(), Role: domain.RoleMember}
	exec(`INSERT INTO users (id, username, name, role_key, status) VALUES
		($1,'share-owner','Share owner','owner','active'), ($2,'share-member','Share member','member','active')`, owner.ID, member.ID)
	prefix := "directory-fixture"
	for index := range 21 {
		groupID := platformdb.NewID()
		exec(`INSERT INTO groups (id, name, created_by) VALUES ($1,$2,$3)`,
			groupID, fmt.Sprintf("%s team %02d", prefix, index), owner.ID)
		exec(`INSERT INTO group_members (group_id, user_id) VALUES ($1,$2)`, groupID, member.ID)
	}
	exec(`INSERT INTO groups (id, name, created_by) VALUES ($1,$2,$3)`,
		platformdb.NewID(), prefix+" outside membership", owner.ID)
	for index := range 11 {
		username := fmt.Sprintf("%s-user-%02d", prefix, index)
		exec(`INSERT INTO users (id, username, name, role_key, status) VALUES ($1,$2,$2,'member','active')`,
			platformdb.NewID(), username)
	}

	authz := accounts.NewRepo(pool)
	users := accounts.NewUserService(authz, "", true)
	repo := NewRepo(pool)
	service := New(repo, nil, nil, users, groups.New(groups.NewRepo(pool), users, authz), authz)
	for _, check := range []struct {
		actor        *domain.User
		secondGroups int
	}{{owner, 2}, {member, 1}} {
		first, err := service.ShareTargets(ctx, check.actor, prefix, 1)
		if err != nil || len(first.Users) != 10 || len(first.Groups) != 20 || first.NextPage != 2 {
			t.Fatalf("%s first share page = %+v, %v", check.actor.Role, first, err)
		}
		second, err := service.ShareTargets(ctx, check.actor, prefix, 2)
		if err != nil || len(second.Users) != 1 || len(second.Groups) != check.secondGroups || second.NextPage != 0 {
			t.Fatalf("%s last share page = %+v, %v", check.actor.Role, second, err)
		}
	}
	onlyGroups, err := service.ShareTargets(ctx, member, prefix+" team", 2)
	if err != nil || len(onlyGroups.Users) != 0 || len(onlyGroups.Groups) != 1 {
		t.Fatalf("non-member group or a repeated user page: %+v, %v", onlyGroups, err)
	}

	provider := platformdb.NewID()
	exec(`INSERT INTO providers (id, slug, name, base_url) VALUES ($1, 'directory-model', 'Provider', 'http://localhost')`, provider)
	exec(`INSERT INTO agents (id, owner_id, provider_id, name, description, name_key, model_id, default_locale)
		VALUES ($1,$2,$3,'{"en":"Order analyst","zh":"订单分析"}','{"zh":"月度汇总"}','Order analyst','model','en')`,
		platformdb.NewID(), owner.ID, provider)
	for query, want := range map[string]int{"zh": 0, "订单": 1, "汇总": 1, "ORDER": 1, "%": 0} {
		result, err := service.List(ctx, owner, nil, query, 1, 20)
		if err != nil || result.Total != want || len(result.Items) != want {
			t.Errorf("search %q: matched %d (%d rows), want %d: %v", query, result.Total, len(result.Items), want, err)
		}
	}
}
