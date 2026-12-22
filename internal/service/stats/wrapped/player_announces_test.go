package wrapped

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeAnnounceKind(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"", "all", true},
		{"   ", "all", true},
		{"all", "all", true},
		{"ALL", "all", true},
		{"fax", "fax", true},
		{" Fax ", "fax", true},
		{"station", "station", true},
		{"STATION", "station", true},
		{"fax-station", "", false},
		{"other", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeAnnounceKind(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("NormalizeAnnounceKind(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestClampAnnouncesPage(t *testing.T) {
	cases := []struct {
		offset, limit         int
		wantOffset, wantLimit int
	}{
		{-10, 0, 0, 50},
		{0, -5, 0, 50},
		{25, 20, 25, 20},
		{10, 100, 10, 100},
		{10, 500, 10, 100},
	}
	for _, tc := range cases {
		gotOffset, gotLimit := clampAnnouncesPage(tc.offset, tc.limit)
		if gotOffset != tc.wantOffset || gotLimit != tc.wantLimit {
			t.Errorf("clampAnnouncesPage(%d, %d) = (%d, %d), want (%d, %d)",
				tc.offset, tc.limit, gotOffset, gotLimit, tc.wantOffset, tc.wantLimit)
		}
	}
}

func TestFormatCommunicationQuote(t *testing.T) {
	// Empty or markup-only content is skipped.
	if _, ok := formatCommunicationQuote(commLogRow{ID: 1, Content: "   <b></b>   "}); ok {
		t.Fatal("expected empty/markup-only content to be skipped")
	}

	// Short single-line text has no FullText.
	shortItem, ok := formatCommunicationQuote(commLogRow{
		ID:      7,
		RoundID: 1234,
		Date:    "2026-05-01T10:00:00Z",
		Author:  "Иван Петров",
		Title:   "<b>Приказ</b>",
		Content: "Всем пройти в холл.",
		Type:    "fax-station",
	})
	if !ok {
		t.Fatal("expected short quote to be formatted")
	}
	if shortItem.SourceID != 7 || shortItem.RoundID != 1234 || shortItem.Date != "2026-05-01" {
		t.Errorf("unexpected metadata: %+v", shortItem)
	}
	if shortItem.Role != "Приказ" || shortItem.ExtraInfo != "fax-station" {
		t.Errorf("unexpected role/type: %+v", shortItem)
	}
	if shortItem.Text != "Всем пройти в холл." || shortItem.FullText != "" {
		t.Errorf("unexpected short text/fullText: text=%q full=%q", shortItem.Text, shortItem.FullText)
	}

	// Long text is truncated to 180 runes and keeps FullText.
	longText := strings.Repeat("А", 200)
	longItem, ok := formatCommunicationQuote(commLogRow{
		ID:      8,
		RoundID: 5678,
		Date:    "2026-06-02",
		Author:  "Петр Иванов",
		Title:   "Указ",
		Content: longText,
		Type:    "station",
	})
	if !ok {
		t.Fatal("expected long quote to be formatted")
	}
	wantPreview := strings.Repeat("А", 180) + "…"
	if longItem.Text != wantPreview || utf8.RuneCountInString(longItem.Text) != 181 {
		t.Errorf("expected preview to be 180 runes + ellipsis, got %d runes (%q)", utf8.RuneCountInString(longItem.Text), longItem.Text)
	}
	if longItem.FullText != longText {
		t.Errorf("expected FullText to preserve full content")
	}
}
