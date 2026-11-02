package conversations

import (
	"net/http/httptest"
	"testing"
)

func TestEventAfterUsesReconnectCursor(t *testing.T) {
	for _, test := range []struct {
		query, header string
		want          int64
		fail          bool
	}{
		{"", "", 0, false}, {"7", "", 7, false}, {"7", "12", 12, false},
		{"-1", "", 0, true}, {"abc", "", 0, true}, {"1", "invalid", 0, true},
	} {
		r := httptest.NewRequest("GET", "/api/conversations/test/events?after="+test.query, nil)
		r.Header.Set("Last-Event-ID", test.header)
		got, err := eventAfter(r)
		if (err != nil) != test.fail || (!test.fail && got != test.want) {
			t.Fatalf("after=%q header=%q: %d %v", test.query, test.header, got, err)
		}
	}
}
