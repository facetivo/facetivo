package datasource

import (
	"testing"
	"time"
)

// Nothing invented: bytes are text, times keep their zone, and the rest is left alone.
func TestPortableOnlyRewritesEncoding(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want any
	}{
		{"bytes", []byte("abc"), "abc"},
		{"nil", nil, nil},
		{"int", int64(3), int64(3)},
	}
	for _, one := range cases {
		if got := portable(one.in); got != one.want {
			t.Fatalf("%s: portable(%v) = %v, want %v", one.name, one.in, got, one.want)
		}
	}
	moment := time.Date(2026, 10, 21, 15, 30, 0, 0, time.FixedZone("CST", 8*3600))
	if got, ok := portable(moment).(string); !ok || got != "2026-10-21T15:30:00+08:00" {
		t.Fatalf("a time came back as %v, want RFC 3339 with its zone", got)
	}
}
