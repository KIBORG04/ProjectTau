package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	votes "ssstatistics/internal/service/cardvotes"
	"ssstatistics/internal/service/stats/wrapped"
)

var (
	navy  = color.RGBA{22, 37, 50, 255}
	paper = color.RGBA{241, 223, 186, 255}
	muted = color.RGBA{86, 97, 102, 255}
	stamp = color.RGBA{174, 50, 37, 255}
	slip  = color.RGBA{255, 251, 239, 255}
	rule  = color.RGBA{181, 169, 143, 255}
)

// Dossier chart hues darkened for small text on cream paper.
func damageInk(kind string) color.RGBA {
	switch strings.ToUpper(kind) {
	case "BRUTE":
		return color.RGBA{190, 28, 50, 255}
	case "FIRE":
		return color.RGBA{163, 71, 0, 255}
	case "TOXIN":
		return color.RGBA{14, 114, 54, 255}
	case "OXY":
		return color.RGBA{0, 98, 180, 255}
	case "BRAIN":
		return color.RGBA{135, 44, 185, 255}
	case "CLONE":
		return color.RGBA{0, 109, 103, 255}
	default:
		return navy
	}
}

// Font faces have mutable glyph buffers. Each renderer borrows an exclusive set.
type typeKit struct{ title, quote, mono, role, body, number, author font.Face }

func typeface(data []byte) *opentype.Font {
	f, err := opentype.Parse(data)
	if err != nil {
		panic(err)
	}
	return f
}

var boldFont = typeface(gobold.TTF)
var monoFont = typeface(gomono.TTF)

func face(f *opentype.Font, size float64) font.Face {
	ff, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return ff
}

var kits = sync.Pool{New: func() any {
	return &typeKit{
		title: face(boldFont, 59), quote: face(monoFont, 45), mono: face(monoFont, 28),
		role: face(monoFont, 30), body: face(boldFont, 38), number: face(boldFont, 90), author: face(boldFont, 35),
	}
}}

type record struct {
	*image.RGBA
	*typeKit
}

func (r record) bar(x, y, w, h int, c color.RGBA) {
	draw.Draw(r.RGBA, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
}
func (r record) text(x, y int, face font.Face, c color.RGBA, s string) {
	d := font.Drawer{Dst: r.RGBA, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(s)
}
func width(f font.Face, s string) int { return font.MeasureString(f, s).Ceil() }

// Wrap by measured glyph width, including unbroken names. The original stays in the caption.
func fit(f font.Face, s string, w, limit int) []string {
	s = strings.Join(strings.Fields(s), " ")
	lines := []string{}
	rest := []rune(s)
	for len(rest) > 0 && len(lines) < limit {
		end, space := 0, 0
		var advance fixed.Int26_6
		for end < len(rest) {
			a, _ := f.GlyphAdvance(rest[end])
			if (advance+a).Ceil() > w && end > 0 {
				break
			}
			advance += a
			end++
			if rest[end-1] == ' ' {
				space = end
			}
		}
		if end < len(rest) && space > 0 {
			end = space
		}
		part := strings.TrimSpace(string(rest[:end]))
		rest = rest[end:]
		if len(lines) == limit-1 && len(rest) > 0 {
			runes := []rune(part)
			for len(runes) > 0 && width(f, string(runes)+"…") > w {
				runes = runes[:len(runes)-1]
			}
			part = strings.TrimSpace(string(runes)) + "…"
		}
		if part != "" {
			lines = append(lines, part)
		}
	}
	return lines
}

func footerFields(round int32, q wrapped.RankedPhraseContext) (fields []string) {
	if round > 0 {
		fields = append(fields, fmt.Sprintf("№%d", round))
	}
	if date, err := time.Parse("2006-01-02", q.Date); err == nil {
		fields = append(fields, date.Format("02.01.2006"))
	}
	if minutes, ok := wrapped.ParseElapsedShiftMinute(q.Time); ok {
		fields = append(fields, fmt.Sprintf("%02d:%02d с начала смены", minutes/60, minutes%60))
	}
	return fields
}

const (
	mapLeft    = 40
	mapTop     = 43
	stripWidth = 794
)

func (r record) footer(fields []string) {
	if len(fields) == 0 {
		return
	}
	y := r.Bounds().Dy() - 22
	for x := 30; x < 930; x += 16 {
		r.bar(x, y-42, 9, 2, rule)
	}
	x := 32
	for i, s := range fields {
		ink := navy
		if strings.HasPrefix(s, "№") {
			ink = stamp
		}
		if i == len(fields)-1 && i > 0 {
			x = 928 - width(r.mono, s)
		}
		r.text(x, y, r.mono, ink, s)
		x += width(r.mono, s) + 64
	}
}

// A short name and job share a baseline. Preserve acronyms such as ИИ and СБ.
func (k *typeKit) signature(name, job string) (names, roles []string, inline bool) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = "Неизвестный"
	}
	name = "— " + name
	job = strings.Join(strings.Fields(job), " ")
	if job != "" {
		first, _, _ := strings.Cut(job, " ")
		if strings.ToUpper(first) != first {
			letters := []rune(job)
			letters[0] = unicode.ToLower(letters[0])
			job = string(letters)
		}
		if width(k.author, name+",")+width(k.role, " "+job) <= stripWidth {
			return []string{name + ","}, []string{" " + job}, true
		}
	}
	return fit(k.author, name, stripWidth, 2), fit(k.role, job, stripWidth, 2), false
}

func (r record) transcript(y, h int, lines, names, roles []string, inline bool) {
	r.bar(35, y+6, 900, h, color.RGBA{201, 181, 145, 255})
	r.bar(30, y, 900, h, slip)
	for cy := y + 16; cy < y+h-6; cy += 22 {
		for j := -5; j <= 5; j++ {
			d := int(math.Sqrt(float64(25 - j*j)))
			for _, x := range []int{46, 914} {
				r.bar(x-d, cy+j, 2*d+1, 1, color.RGBA{200, 184, 149, 255})
			}
		}
	}
	r.bar(73, y, 2, h, color.RGBA{207, 130, 118, 255})
	y += 72
	for _, line := range lines {
		r.text(94, y, r.quote, navy, line)
		y += 55
	}
	y += 5
	end := 888
	if inline {
		end -= width(r.role, roles[0])
	}
	for _, s := range names {
		r.text(end-width(r.author, s), y, r.author, stamp, s)
		y += 41
	}
	if inline {
		y -= 41
	}
	for _, s := range roles {
		r.text(888-width(r.role, s), y, r.role, muted, s)
		y += 41
	}
}

func (r record) label(x, y, w int, s string) {
	r.text(x, y, r.mono, stamp, s)
	r.bar(x, y+15, w, 2, rule)
}

func (r record) damage(x, y, w int, q wrapped.RankedPhraseContext) {
	r.label(x, y, w, "ОСНОВНОЙ УРОН")
	amount := fmt.Sprintf("%g", q.DamageValue)
	kind := strings.ToUpper(q.DamageType)
	ink := damageInk(kind)
	for _, f := range []font.Face{r.number, r.title, r.body, r.mono} {
		if width(f, amount)+13+width(r.body, kind) <= w {
			r.text(x, y+115, f, ink, amount)
			r.text(x+width(f, amount)+13, y+114, r.body, ink, kind)
			return
		}
	}
	for i, s := range fit(r.mono, amount+" "+kind, w, 2) {
		r.text(x, y+62+i*36, r.mono, ink, s)
	}
}

func deathPhoto(c votes.Entry, q wrapped.RankedPhraseContext) []byte {
	phrase := strings.Join(strings.Fields(wrapped.CleanText(c.Body)), " ")
	if phrase == "" {
		return nil
	}
	k := kits.Get().(*typeKit)
	defer kits.Put(k)
	for _, ch := range phrase {
		if _, ok := k.quote.GlyphAdvance(ch); !ok {
			return nil
		}
	}
	lines := fit(k.quote, phrase, stripWidth, 6)
	name := strings.TrimSpace(q.Author)
	if name == "" {
		name = wrapped.CleanText(c.Title)
	}
	names, roles, inline := k.signature(name, q.Role)
	stripH := 164 + (len(lines)-1)*55 + (len(names)+len(roles)-1)*41
	if inline {
		stripH -= 41
	}

	tile := deathMap(q)
	hasDamage := q.DamageType != ""
	x, w := 32, 896
	if tile != nil {
		x, w = 608, 319
	} else if hasDamage {
		x, w = 492, 436
	}
	attackerFont, jobFont := k.title, k.body
	if width(attackerFont, q.Attacker) > w {
		attackerFont = k.body
	}
	if width(jobFont, q.AttackerRole) > w {
		jobFont = k.mono
	}
	attackers := fit(attackerFont, q.Attacker, w, 2)
	jobs := fit(jobFont, q.AttackerRole, w, 2)
	// With no map, put the available facts side by side above the transcript.
	top := 32
	damageY, attackY := 62, 62
	if tile != nil {
		top = mapTop + side + 42
		damageY, attackY = 109, 357
		if len(attackers) == 0 {
			damageY = 235
		} else if !hasDamage {
			attackY = 224
		}
	} else if hasDamage {
		top = 222
	}
	if len(attackers) > 0 {
		top = max(top, attackY+95+(len(attackers)-1)*56+len(jobs)*56+45)
	}
	fields := footerFields(c.RoundID, q)
	bottom := 34
	if len(fields) > 0 {
		bottom = 89
	}
	r := record{image.NewRGBA(image.Rect(0, 0, 960, top+stripH+bottom)), k}
	r.bar(0, 0, 960, r.Bounds().Dy(), paper)
	if tile != nil {
		r.photo(tile)
	}
	if hasDamage {
		dx, dw := 32, 436
		if tile != nil {
			dx, dw = x, w
		}
		r.damage(dx, damageY, dw, q)
	}
	if len(attackers) > 0 {
		r.label(x, attackY, w, "ПОСЛЕДНЯЯ АТАКА")
		y := attackY + 95
		for _, s := range attackers {
			r.text(x, y, attackerFont, navy, s)
			y += 56
		}
		for _, s := range jobs {
			r.text(x, y, jobFont, muted, s)
			y += 56
		}
	}
	r.transcript(top, stripH, lines, names, roles, inline)
	r.footer(fields)
	r.grain()
	var buf bytes.Buffer
	if jpeg.Encode(&buf, r.RGBA, &jpeg.Options{Quality: 88}) != nil {
		return nil
	}
	return buf.Bytes()
}

// Keep tape clear of the station label and coordinates.
func (r record) photo(tile *image.RGBA) {
	r.bar(mapLeft-6, mapTop-5, side+24, side+24, color.RGBA{197, 179, 145, 255})
	r.bar(mapLeft-12, mapTop-12, side+24, side+24, slip)
	draw.Draw(r.RGBA, image.Rect(mapLeft, mapTop, mapLeft+side, mapTop+side), tile, image.Point{}, draw.Src)
	r.tape(mapLeft+side-26, mapTop+25)
	r.tape(mapLeft+26, mapTop+side-29)
}

func (r record) tape(cx, cy int) {
	// Project each scan line of a translucent strip at 45 degrees.
	for i := -64; i <= 64; i++ {
		a, b := max(-100-i, i-25), min(100-i, i+25)
		if b <= a {
			continue
		}
		rect := image.Rect(cx+a, cy+i, cx+b, cy+i+1)
		draw.Draw(r.RGBA, rect, image.NewUniform(color.NRGBA{213, 181, 113, 76}), image.Point{}, draw.Over)
	}
}

func (r record) grain() {
	// Local fixed seed keeps repeated renders identical.
	rng := rand.New(rand.NewPCG(27, 78))
	for i := 0; i < len(r.Pix); i += 4 {
		delta := int(rng.Uint32()>>28) - 8
		for j := i; j < i+3; j++ {
			r.Pix[j] = uint8(max(0, min(255, int(r.Pix[j])+delta)))
		}
	}
}
