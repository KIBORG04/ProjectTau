package wrapped

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeServerAnnounceKind(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"", "all", true},
		{"   ", "all", true},
		{"all", "all", true},
		{"FAX", "fax", true},
		{"centcomm", "centcomm", true},
		{" station ", "station", true},
		{"fax-station", "", false},
		{"other", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeServerAnnounceKind(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("NormalizeServerAnnounceKind(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestClampServerFeedPage(t *testing.T) {
	cases := []struct {
		offset, limit         int
		wantOffset, wantLimit int
	}{
		{-5, 0, 0, defaultServerFeedLimit},
		{0, -1, 0, defaultServerFeedLimit},
		{12, 16, 12, 16},
		{24, maxServerFeedLimit, 24, maxServerFeedLimit},
		{24, 999, 24, maxServerFeedLimit},
	}
	for _, tc := range cases {
		gotOffset, gotLimit := clampServerFeedPage(tc.offset, tc.limit)
		if gotOffset != tc.wantOffset || gotLimit != tc.wantLimit {
			t.Errorf("clampServerFeedPage(%d, %d) = (%d, %d), want (%d, %d)",
				tc.offset, tc.limit, gotOffset, gotLimit, tc.wantOffset, tc.wantLimit)
		}
	}
}

func TestNormalizeFeedSeed(t *testing.T) {
	if got := normalizeFeedSeed("   "); got != "0" {
		t.Fatalf("empty seed = %q, want %q", got, "0")
	}
	if got := normalizeFeedSeed(" abc-123 "); got != "abc-123" {
		t.Fatalf("trimmed seed = %q, want %q", got, "abc-123")
	}
	long := strings.Repeat("я", maxFeedSeedRunes+10)
	got := normalizeFeedSeed(long)
	if utf8.RuneCountInString(got) != maxFeedSeedRunes {
		t.Fatalf("long seed rune count = %d, want %d", utf8.RuneCountInString(got), maxFeedSeedRunes)
	}
}
