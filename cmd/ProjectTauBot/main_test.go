package main

import (
	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
	"strings"
	"testing"
	"time"
)

func TestCards(t *testing.T) {
	d := deck{mode: "daily", rows: []votes.Entry{{Card: votes.Card{Kind: "phrase", SourceID: 9}, RoundID: 42, Body: "Хонк"}}, details: map[int32]wrapped.RankedPhraseContext{9: {Author: "Joy", Role: "Клоун", DamageType: "Fire", DamageValue: 73, Attacker: "Pat", AttackerRole: "Детектив"}}}
	text := d.render(votes.Score{Score: 7}, "")
	for _, part := range []string{"1/1", "Хонк", "Joy", "Клоун", "Fire · 73", "*Pat* · _Детектив_", "№42", "▲ \\+7", ">*Хонк*"} {
		if !strings.Contains(text, part) {
			t.Error(part)
		}
	}
	if len(d.keys(votes.Score{}).Keyboard[0]) != 3 {
		t.Fatal("missing vote")
	}
	for _, s := range []votes.Score{{Mine: 1}, {Mine: -1}, {Revoked: true}} {
		if len(d.keys(s).Keyboard[0]) != 1 {
			t.Fatal("second vote")
		}
	}
	d.details = nil
	if strings.Contains(d.render(votes.Score{}, ""), "АТАКА") {
		t.Fatal("unknown attacker")
	}
	if menuAction("up") || menuAction("next") {
		t.Fatal("stale callback")
	}
}
func TestMidnight(t *testing.T) {
	now := time.Date(2026, 12, 20, 21, 0, 0, 0, time.UTC)
	if day(now) != "2026-12-21" || day(now.Add(-time.Second)) != "2026-12-20" {
		t.Fatal("daily rollover")
	}
}

func TestKeyboard(t *testing.T) {
	for _, k := range []tg.ReplyKeyboardMarkup{homeKeys(), rankKeys(), (deck{index: 1}).keys(votes.Score{})} {
		for _, row := range k.Keyboard {
			for _, btn := range row {
				if action(btn.Text) == "home" && btn.Text != "Меню" {
					t.Fatal(btn.Text)
				}
			}
		}
	}
	if action("👍") != "up" || action("👎") != "down" || action("/next") != "next" {
		t.Fatal("keyboard")
	}
}

func TestSwipeWithoutDatabase(t *testing.T) {
	b := bot{ballots: make(chan ballot, 1)}
	c := votes.Card{Kind: "phrase", SourceID: 42}
	d := deck{mode: "feed", sent: 10, scores: map[votes.Card]votes.Score{}, rows: []votes.Entry{{Card: c, Body: "один"}, {Body: "два"}}}
	e := event{action: "up", user: 1, message: 11}
	if d.stale(e) {
		t.Fatal("new tap")
	}
	text, _, err := b.handle(nil, e, &d)
	if err != nil || !strings.Contains(text, "два") || len(b.ballots) != 1 {
		t.Fatal(text, err)
	}
	vote := <-b.ballots
	if vote.card != c || vote.value != 1 {
		t.Fatal("wrong target")
	}
	d.sent = 13
	if !d.stale(event{message: 12, action: "up"}) {
		t.Fatal("double tap")
	}
	vote.result <- votes.ErrLimited
	text, _, err = b.handle(nil, event{action: "prev", user: 1, message: 14}, &d)
	if err != nil || !strings.Contains(text, "один") || d.score(c).Mine != 0 {
		t.Fatal(text, err)
	}
}

func TestTelegramMarkdown(t *testing.T) {
	d := deck{mode: "feed", rows: []votes.Entry{{Card: votes.Card{Kind: "phrase", SourceID: 1}, RoundID: 42, Body: "A & B"}}, details: map[int32]wrapped.RankedPhraseContext{1: {Date: "2026-12-21", Time: "16:12", Author: "<b>Pat</b>", Attacker: "A & B"}}}
	text := d.render(votes.Score{}, "")
	for _, part := range []string{"◆ 0", "<b\\>Pat</b\\>", "A & B", `[№42](https://stats.dushess.net/round/42)`} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %s in %s", part, text)
		}
	}
	if !strings.HasPrefix(text, ">*A & B*") || strings.Contains(text, "16:12") || strings.Contains(text, "2026") || strings.Contains(text, "Последние слова") || strings.Contains(text, "Журнал раунда") {
		t.Fatal(text)
	}
	if !strings.Contains(d.render(votes.Score{Score: -3}, ""), "▼ \\-3") {
		t.Fatal("negative rating")
	}
	if strings.Contains(text, "УРОН") {
		t.Fatal("missing damage")
	}
	if field("а&б", 2) != "а&…" {
		t.Fatal("clipping")
	}
	for _, old := range []string{"листать фразы", "10 на сегодня", "топы", "дальше"} {
		if action(old) == "home" {
			t.Fatal(old)
		}
	}
}

func TestMarkdownSpecialChars(t *testing.T) {
	if got := quote("Ой!\n>[a](b) *x*", 80); got != ">Ой\\!\n>\\>\\[a\\]\\(b\\) \\*x\\*" {
		t.Fatal(got)
	}
	if got := code("a`b"); got != "`a\\`b`" {
		t.Fatal(got)
	}
	if md("-15") != "\\-15" {
		t.Fatal("negative score")
	}
}

func TestIncidentLayout(t *testing.T) {
	if got := lastWords("Стоп!\n\n*Хонк*"); got != ">*Стоп\\!*\n>\n>*\\*Хонк\\**" {
		t.Fatal(got)
	}
	q := wrapped.RankedPhraseContext{Attacker: "Pat"}
	if got := incident(q); len(got) != 1 || !strings.Contains(got[0], "─ АТАКА") {
		t.Fatal(got)
	}
	q.DamageType = "Brute"
	q.DamageValue = 75
	if got := incident(q); len(got) != 2 || !strings.Contains(got[0], "┌ УРОН") || !strings.Contains(got[1], "└ АТАКА") {
		t.Fatal(got)
	}
}

func TestNextBatchReady(t *testing.T) {
	ready := make(chan deck, 1)
	c := votes.Card{Kind: "phrase", SourceID: 4}
	ready <- deck{mode: "feed", kind: "phrase", rows: []votes.Entry{{Card: c, Body: "новая"}}, scores: map[votes.Card]votes.Score{c: {Score: 17}}}
	d := deck{mode: "feed", rows: []votes.Entry{{}}, upcoming: ready}
	text, _, err := (bot{}).handle(nil, event{action: "next"}, &d)
	if err != nil || !strings.Contains(text, "новая") || !strings.Contains(text, "17") {
		t.Fatal(text, err)
	}
}
