package domain

import (
	"strings"
	"testing"
)

// Who may do what is two functions and one table of overrides, and it is the thing every other check
// is built on: a page that hides a button and an endpoint that refuses a call both ask this. It had
// no test, which is the same as saying nobody knew what an admin could do without reading the code.

func TestDefaultGrant(t *testing.T) {
	cases := []struct {
		role       Role
		permission string
		want       bool
		because    string
	}{
		// Owner is fixed at everything and is not overridable, so the answer never varies.
		{RoleOwner, PermConversationsCreate, true, "an owner may start a conversation"},
		{RoleOwner, PermDataSourcesQuery, true, "an owner may query a connection"},
		{RoleOwner, PermRolesPermissions, true, "an owner may change the permission system"},
		{RoleOwner, "anything:at:all", true, "a permission nobody has written yet"},

		// Admin is everything except the permission system: new domains reach an admin without a
		// migration, which is why this is a deny-list and not an allow-list.
		{RoleAdmin, PermDataSourcesQuery, true, "an admin may query a connection"},
		{RoleAdmin, PermDatasetsQuery, true, "an admin may ask a dataset"},
		{RoleAdmin, PermRolesCreate, false, "an admin may not create roles"},
		{RoleAdmin, PermRolesPermissions, false, "an admin may not grant permissions"},
		{RoleAdmin, "platform:roles:archive", false, "the whole roles namespace is withheld"},
		// Only the permission system is withheld: a domain shipped tomorrow is an admin's by default,
		// which is what keeps a feature from arriving locked until somebody edits a role.
		{RoleAdmin, "platform:settings:write", true, "a platform domain that is not the permission system"},

		// A member and a team's own role hold nothing until somebody says so.
		{RoleMember, PermConversationsCreate, false, "a member holds nothing by default"},
		{RoleMember, PermDatasetsQuery, false, "asking a dataset is granted, not assumed"},
		{Role("analyst"), PermDatasetsQuery, false, "a role the platform did not write holds nothing"},
	}
	for _, one := range cases {
		if got := DefaultGrant(one.role, one.permission); got != one.want {
			t.Errorf("DefaultGrant(%s, %s) = %v, want %v — %s",
				one.role, one.permission, got, one.want, one.because)
		}
	}
}

func TestEffectivePermissions(t *testing.T) {
	all := []string{PermConversationsCreate, PermDatasetsQuery, PermDataSourcesQuery}

	t.Run("nothing overridden is the default", func(t *testing.T) {
		if got := EffectivePermissions(RoleAdmin, all, nil); len(got) != 3 {
			t.Errorf("an admin with no overrides holds %v", got)
		}
		if got := EffectivePermissions(RoleMember, all, nil); len(got) != 0 {
			t.Errorf("a member with no overrides holds %v", got)
		}
	})

	t.Run("a row wins over the default, both ways", func(t *testing.T) {
		// Granting a member one thing is the ordinary case: the role holds nothing, and a person is
		// given what their work needs.
		granted := EffectivePermissions(RoleMember, all,
			map[string]bool{PermDatasetsQuery: true})
		if strings.Join(granted, ",") != PermDatasetsQuery {
			t.Errorf("a member granted datasets holds %v", granted)
		}
		// And an admin can be told no, which is how a deployment narrows a built-in role.
		denied := EffectivePermissions(RoleAdmin, all,
			map[string]bool{PermDataSourcesQuery: false})
		for _, one := range denied {
			if one == PermDataSourcesQuery {
				t.Errorf("an admin denied a connection still holds it: %v", denied)
			}
		}
		if len(denied) != 2 {
			t.Errorf("an admin denied one holds %v", denied)
		}
	})

	t.Run("the order is the caller's list", func(t *testing.T) {
		// A stable order is what lets a page show the same list twice, and what a test can compare.
		got := EffectivePermissions(RoleOwner, all, nil)
		if strings.Join(got, ",") != strings.Join(all, ",") {
			t.Errorf("got %v, want %v", got, all)
		}
	})
}
