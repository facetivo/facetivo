package domain

import "testing"

// Behaviour is its own axis: neither role's data grants imply it, and a member gets it only when
// somebody grants it on purpose.
func TestBehaviourIsNotADataGrant(t *testing.T) {
	for _, permission := range []string{PermAnalyticsRead, PermAnalyticsPeople} {
		if !DefaultGrant(RoleOwner, permission) {
			t.Errorf("owner does not hold %s", permission)
		}
		if !DefaultGrant(RoleAdmin, permission) {
			t.Errorf("admin does not hold %s", permission)
		}
		if DefaultGrant(RoleMember, permission) {
			t.Errorf("member holds %s without a grant", permission)
		}
	}
	// and the data axis does not carry it: the two are different questions
	if PermAnalyticsRead == PermDatasetsUpdate || PermAnalyticsRead == PermDataSourcesUpdate {
		t.Fatal("analytics read is the same key as a data grant")
	}
}
