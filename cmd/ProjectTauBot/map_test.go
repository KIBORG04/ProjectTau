package main

import (
	"bytes"
	"errors"
	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
	"strings"
	"testing"
)

type fakeSender struct {
	calls []tg.Chattable
	fail  bool
}

func (f *fakeSender) Send(c tg.Chattable) (tg.Message, error) {
	f.calls = append(f.calls, c)
	if _, ok := c.(tg.PhotoConfig); ok && f.fail {
		return tg.Message{}, errors.New("photo")
	}
	return tg.Message{Photo: []tg.PhotoSize{{FileID: "preview"}, {FileID: "large"}}}, nil
}
func TestStationPhoto(t *testing.T) {
	t.Chdir("../..")
	if tileCenter(128, 128) != image.Pt(509, 515) {
		t.Fatal("tile projection")
	}
	for _, name := range []string{"Box Station", "Prometheus Station", "Gamma Station", "Falcon Station"} {
		key, _, _ := wrapped.StationMapImage(name)
		mask := wrapped.LoadStationMask(key)
		if mask == nil {
			t.Fatal(name)
		}
		q := wrapped.RankedPhraseContext{MapName: name, Z: 2}
		best := 999
		for x := 1; x <= 255; x++ {
			for y := 1; y <= 255; y++ {
				dist := (x-128)*(x-128) + (y-128)*(y-128)
				if mask.MainHull[x][y] && dist < best {
					best = dist
					q.X = x
					q.Y = y
				}
			}
		}
		q.Author = "John Smith"
		q.Role = "Инженер"
		q.DamageType = "Brute"
		q.DamageValue = 147
		q.Attacker = "Jack Brown"
		q.AttackerRole = "Детектив"
		card := votes.Entry{Card: votes.Card{Kind: "phrase", SourceID: 42}, RoundID: 67947, Body: "Я вообще-то инженер, я знаю, что делаю."}
		data := deathPhoto(card, q)
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 960 {
			t.Fatal(name, err)
		}
		r, g, _, _ := img.At(mapLeft+side/2, mapTop+side/2).RGBA()
		if r <= g {
			t.Fatal("marker")
		}
		if name != "Box Station" {
			continue
		}
		d := deck{showMap: true, rows: []votes.Entry{card}, details: map[int32]wrapped.RankedPhraseContext{42: q}}
		msg := tg.NewMessage(1, "test")
		msg.ParseMode = tg.ModeMarkdownV2
		msg.ReplyMarkup = homeKeys()
		for _, fail := range []bool{false, true} {
			rememberFile(42, "")
			api := &fakeSender{fail: fail}
			_, err := sendCard(api, msg, d)
			if err != nil || len(api.calls) == 0 {
				t.Fatal(err)
			}
			photo, ok := api.calls[0].(tg.PhotoConfig)
			if !ok || photo.Caption != msg.Text || photo.ParseMode != msg.ParseMode || photo.ReplyMarkup == nil {
				t.Fatal("caption")
			}
			if fail && len(api.calls) != 2 || !fail && len(api.calls) != 1 {
				t.Fatal("fallback")
			}
		}
		msg.Text = strings.Repeat("я", 1025)
		api := &fakeSender{}
		sendCard(api, msg, d)
		if _, ok := api.calls[0].(tg.MessageConfig); !ok {
			t.Fatal("long text")
		}
		for _, bad := range []wrapped.RankedPhraseContext{{MapName: name, X: q.X, Y: q.Y, Z: 1}, {MapName: name, X: 256, Y: 1, Z: 2}, {MapName: name, X: 1, Y: 1, Z: 2}, {MapName: "unknown", X: q.X, Y: q.Y, Z: 2}} {
			if deathMap(bad) != nil {
				t.Fatal(bad)
			}
		}
	}
}

func TestPreparedPhotoReuse(t *testing.T) {
	const id = 5678
	rememberFile(id, "")
	t.Cleanup(func() { rememberFile(id, ""); rememberFile(id+4096, "") })
	d := deck{showMap: true, rows: []votes.Entry{{}, {Card: votes.Card{Kind: "phrase", SourceID: id}}}}
	d.nextPhoto = d.prepareNextPhoto()
	if d.nextPhoto == nil || d.nextPhoto.id != id || d.nextPhoto.data() != nil {
		t.Fatal("bad fallback")
	}
	d.index++
	count := 0
	d.nextPhoto = &preparedPhoto{id, func() []byte { count++; return []byte("image") }}
	api := &fakeSender{}
	for i := 0; i < 2; i++ {
		if _, err := sendCard(api, tg.NewMessage(1, "test"), d); err != nil {
			t.Fatal(err)
		}
	}
	if count != 1 || len(api.calls) != 2 || api.calls[1].(tg.PhotoConfig).File != tg.FileID("large") {
		t.Fatal("reuploaded")
	}
	rememberFile(id+4096, "other")
	if cachedFile(id) != "" {
		t.Fatal("wrong death")
	}
}

func TestRecordWithoutMap(t *testing.T) {
	c := votes.Entry{Card: votes.Card{Kind: "phrase", SourceID: 19}, Body: "Хонк!"}
	q := wrapped.RankedPhraseContext{Author: "Иван", Z: 5}
	data := deathPhoto(c, q)
	small, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || small.Width != 960 || small.Height >= 600 {
		t.Fatalf("compact record: %v %v", small, err)
	}
	c.Body = strings.Repeat("непрерывнаястрока", 35)
	q.Author = strings.Repeat("Александр", 20)
	q.Role = strings.Repeat("Инженер ", 20)
	q.Attacker = q.Author
	q.AttackerRole = q.Role
	q.DamageType = "Fire"
	q.DamageValue = 710.5
	large, err := jpeg.DecodeConfig(bytes.NewReader(deathPhoto(c, q)))
	if err != nil || large.Height <= small.Height || large.Height > 1500 {
		t.Fatal(large, err)
	}
	k := kits.Get().(*typeKit)
	defer kits.Put(k)
	lines := fit(k.quote, c.Body, stripWidth, 6)
	if len(lines) != 6 || !strings.HasSuffix(lines[5], "…") {
		t.Fatal(lines)
	}
	for _, line := range lines {
		if width(k.quote, line) > stripWidth {
			t.Fatal(line)
		}
	}
}

func TestRecordFooter(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"01:42", "01:42 с начала смены"}, {"00:00", "00:00 с начала смены"}, {"00:59", "00:59 с начала смены"}, {"01:00", "01:00 с начала смены"}, {"", ""}, {"00:60", ""},
	} {
		fields := footerFields(67947, wrapped.RankedPhraseContext{Date: "2026-12-20", Time: tc.raw})
		if fields[0] != "№67947" || fields[1] != "20.12.2026" || strings.Join(fields[2:], "") != tc.want {
			t.Fatal(fields)
		}
	}
	if len(footerFields(0, wrapped.RankedPhraseContext{})) != 0 {
		t.Fatal("missing fields")
	}
}

func TestFooterFits(t *testing.T) {
	k := kits.Get().(*typeKit)
	defer kits.Put(k)
	fields := footerFields(67947, wrapped.RankedPhraseContext{Date: "2026-12-20", Time: "01:42"})
	if width(k.mono, fields[0])+64+width(k.mono, fields[1])+32+width(k.mono, fields[2]) > 880 {
		t.Fatal("footer overflow")
	}
}

func TestDamageInk(t *testing.T) {
	lum := func(c color.RGBA) float64 {
		linear := func(v uint8) float64 {
			x := float64(v) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
	}
	seen := map[color.RGBA]bool{navy: true}
	for _, kind := range []string{"Brute", "Fire", "Toxin", "Oxy", "Brain", "Clone"} {
		ink := damageInk(kind)
		if seen[ink] || damageInk(strings.ToUpper(kind)) != ink || (lum(paper)+.05)/(lum(ink)+.05) < 4.5 {
			t.Error(kind, ink)
		}
		seen[ink] = true
	}
	if damageInk("unknown") != navy {
		t.Error("fallback")
	}
}

func TestTranscriptSignature(t *testing.T) {
	k := kits.Get().(*typeKit)
	defer kits.Put(k)
	for _, tc := range []struct{ role, want string }{
		{"Инженер", " инженер"}, {"ИИ", " ИИ"}, {"Глава СБ", " глава СБ"}, {"  ", ""},
	} {
		names, roles, inline := k.signature("Max Turner", tc.role)
		expected := "— Max Turner"
		if tc.want != "" {
			expected += ","
		}
		if len(names) != 1 || names[0] != expected || strings.Join(roles, "") != tc.want || inline != (tc.want != "") {
			t.Errorf("%q: %v %v %t", tc.role, names, roles, inline)
		}
	}
	names, roles, inline := k.signature(strings.Repeat("Я", 70), "Старший научный сотрудник")
	if inline || len(names) != 2 || len(roles) != 1 || strings.HasSuffix(names[1], ",") {
		t.Fatal(names, roles, inline)
	}
	for _, s := range names {
		if width(k.author, s) > stripWidth {
			t.Fatal("name exceeds paper", s)
		}
	}
	for _, s := range roles {
		if width(k.role, s) > stripWidth {
			t.Fatal("role exceeds paper", s)
		}
	}
}

func TestTranscriptWithoutFacts(t *testing.T) {
	c := votes.Entry{Body: "Хонк!", Title: "Bingo"}
	first := deathPhoto(c, wrapped.RankedPhraseContext{})
	second := deathPhoto(c, wrapped.RankedPhraseContext{Author: "Bingo"})
	if len(first) == 0 || !bytes.Equal(first, second) {
		t.Fatal("inconsistent author fallback or rendering")
	}
	img, err := jpeg.Decode(bytes.NewReader(first))
	if err != nil || img.Bounds().Dy() > 300 {
		t.Fatal("unexpected empty area", err)
	}
	c.Body = "   "
	if deathPhoto(c, wrapped.RankedPhraseContext{}) != nil {
		t.Fatal("blank transcript")
	}
}
