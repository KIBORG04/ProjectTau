package main

import (
	"fmt"
	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
	"strconv"
	"strings"
)

const welcome = `*Центральное командование*
_Архив станции «Тау Кита»_

*Последние слова* — записи из журнала погибших\.
*Подборка дня* — десять фраз из архива\. Обновляется в 00:00 по Москве\.
*Рейтинги* — лучшие и худшие оценки экипажа\.

Кнопки 👍 и 👎 оценивают последнюю запись и открывают следующую\. Чтобы пропустить запись, нажмите «Далее»\.`

var categories = []struct{ kind, label string }{
	{"phrase", "Последние слова"}, {"announcement", "Объявления"}, {"flavor", "Персонажи"}, {"achievement", "Достижения"}, {"medal", "Медали"},
}

func row(labels ...string) []tg.KeyboardButton {
	buttons := make([]tg.KeyboardButton, len(labels))
	for i, label := range labels {
		buttons[i] = tg.NewKeyboardButton(label)
	}
	return buttons
}
func homeKeys() tg.ReplyKeyboardMarkup {
	return tg.NewReplyKeyboard(row("Последние слова"), row("Подборка дня", "Рейтинги"))
}
func rankKeys() tg.ReplyKeyboardMarkup {
	k := tg.NewReplyKeyboard(row("Меню"))
	for _, c := range categories {
		k.Keyboard = append(k.Keyboard, row("↑ "+c.label, "↓ "+c.label))
	}
	return k
}
func (d deck) keys(s votes.Score) tg.ReplyKeyboardMarkup {
	k := tg.NewReplyKeyboard(row("Далее"))
	if s.Mine == 0 && !s.Revoked {
		k.Keyboard[0] = row("👍", "Далее", "👎")
	}
	nav := row("Рейтинги", "Меню")
	if d.index > 0 {
		nav = append(row("Назад"), nav...)
	}
	k.Keyboard = append(k.Keyboard, nav)
	return k
}
func action(text string) string {
	text = strings.TrimSpace(text)
	for _, c := range categories {
		if text == "↑ "+c.label {
			return "top/" + c.kind
		}
		if text == "↓ "+c.label {
			return "low/" + c.kind
		}
	}
	switch strings.ToLower(text) {
	case "последние слова", "листать фразы", "/feed":
		return "feed"
	case "подборка дня", "10 на сегодня", "/daily":
		return "daily"
	case "рейтинги", "топы", "/top":
		return "ratings"
	case "👍", "+", "/like":
		return "up"
	case "👎", "-", "/dislike":
		return "down"
	case "далее", "дальше", "/next":
		return "next"
	case "назад", "/prev":
		return "prev"
	}
	return "home"
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// Telegram uses different escaping rules for regular MarkdownV2 and code.
func md(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\_*[]()~`>#+-=|{}.!", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func field(s string, n int) string {
	return md(clip(strings.Join(strings.Fields(s), " "), n))
}

func code(s string) string {
	return "`" + strings.NewReplacer("\\", "\\\\", "`", "\\`").Replace(s) + "`"
}

func quote(body string, n int) string {
	lines := strings.Split(clip(strings.TrimSpace(strings.ReplaceAll(body, "\r", "")), n), "\n")
	for i, line := range lines {
		lines[i] = ">" + md(strings.TrimSpace(line))
	}
	return strings.Join(lines, "\n")
}

// Each non-empty line gets its own bold entity inside the Telegram quote.
func lastWords(body string) string {
	lines := strings.Split(quote(body, 1200), "\n")
	for i, line := range lines {
		if len(line) > 1 {
			lines[i] = ">*" + line[1:] + "*"
		}
	}
	return strings.Join(lines, "\n")
}

func incident(q wrapped.RankedPhraseContext) []string {
	var rows []string
	damage, attack := "─ УРОН", "─ АТАКА"
	if q.DamageType != "" && q.Attacker != "" {
		damage, attack = "┌ УРОН ", "└ АТАКА"
	}
	if q.DamageType != "" {
		rows = append(rows, code(damage)+"  *"+md(fmt.Sprintf("%s · %g", q.DamageType, q.DamageValue))+"*")
	}
	if q.Attacker != "" {
		rows = append(rows, code(attack)+"  "+person(q.Attacker, q.AttackerRole))
	}
	return rows
}

func person(name, role string) string {
	parts := []string{}
	if name = field(name, 100); name != "" {
		parts = append(parts, "*"+name+"*")
	}
	if role = field(role, 70); role != "" {
		parts = append(parts, "_"+role+"_")
	}
	return strings.Join(parts, " · ")
}

func (d deck) heading() string {
	if d.mode == "feed" {
		return ""
	}
	label := "Подборка дня"
	if d.mode != "daily" {
		label = "Топ"
		if d.mode == "low" {
			label = "Антитоп"
		}
		for _, cat := range categories {
			if cat.kind == d.kind && d.kind != "phrase" {
				label += " · " + cat.label
				break
			}
		}
	}
	return "*" + label + "*   " + code(fmt.Sprintf("%d/%d", d.index+1, len(d.rows)))
}

func (d deck) render(s votes.Score, notice string) string {
	c := d.rows[d.index]
	title := wrapped.CleanText(c.Title)
	var lines []string
	if heading := d.heading(); heading != "" {
		lines = append(lines, heading, "")
	}
	if c.Kind == "phrase" {
		q := d.details[c.SourceID]
		if q.Author != "" {
			title = q.Author
		}
		lines = append(lines, lastWords(wrapped.CleanText(c.Body)))
		if author := person(title, q.Role); author != "" {
			lines = append(lines, "— "+author)
		}
		if report := incident(q); len(report) > 0 {
			lines = append(lines, "")
			lines = append(lines, report...)
		}
	} else {
		if title != "" {
			lines = append(lines, "*"+field(title, 180)+"*")
		}
		if body := wrapped.SanitizeMarkupText(c.Body); strings.TrimSpace(body) != "" {
			lines = append(lines, quote(body, 1600))
		}
	}
	rating := "◆ 0"
	if s.Score > 0 {
		rating = "▲ +" + strconv.Itoa(s.Score)
	} else if s.Score < 0 {
		rating = "▼ " + strconv.Itoa(s.Score)
	}
	footer := "*" + md(rating) + "*"
	switch {
	case s.Revoked:
		footer += " · Голос снят"
	case s.Mine == 1:
		footer += " · Ваш голос 👍"
	case s.Mine == -1:
		footer += " · Ваш голос 👎"
	}
	if c.RoundID > 0 {
		footer = fmt.Sprintf("[№%d](https://stats.dushess.net/round/%d)   ━━━   ", c.RoundID, c.RoundID) + footer
	}
	lines = append(lines, "", footer)
	if notice != "" {
		lines = append(lines, field(notice, 100))
	}
	return strings.Join(lines, "\n")
}
