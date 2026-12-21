package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"sync"
	"unicode/utf16"

	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"ssstatistics/internal/service/stats/wrapped"
)

type sender interface {
	Send(tg.Chattable) (tg.Message, error)
}

// Public snapshots only. Each slot stores the exact death ID to guard collisions.
type photoRef struct {
	id   int32
	file string
}

var sentPhotos struct {
	sync.RWMutex
	refs [4096]photoRef
}

func cachedFile(id int32) string {
	sentPhotos.RLock()
	defer sentPhotos.RUnlock()
	ref := sentPhotos.refs[uint32(id)%4096]
	if ref.id == id {
		return ref.file
	}
	return ""
}
func rememberFile(id int32, file string) {
	sentPhotos.Lock()
	sentPhotos.refs[uint32(id)%4096] = photoRef{id, file}
	sentPhotos.Unlock()
}

type preparedPhoto struct {
	id   int32
	data func() []byte
}

var photoRenderSem = make(chan struct{}, 4)

func (d deck) prepareNextPhoto() *preparedPhoto {
	if d.index+1 >= len(d.rows) {
		return nil
	}
	card := d.rows[d.index+1]
	id := card.SourceID
	if cachedFile(id) != "" {
		return nil
	}
	select {
	case photoRenderSem <- struct{}{}:
	default:
		return nil
	}
	location := d.details[id]
	p := &preparedPhoto{id, sync.OnceValue(func() []byte { return deathPhoto(card, location) })}
	go func() {
		defer func() { <-photoRenderSem }()
		p.data()
	}()
	return p
}

func sendCard(api sender, msg tg.MessageConfig, d deck) (tg.Message, error) {
	if d.showMap && len(utf16.Encode([]rune(msg.Text))) <= 1024 {
		id := d.rows[d.index].SourceID
		send := func(file tg.RequestFileData) (tg.Message, error) {
			photo := tg.NewPhoto(msg.ChatID, file)
			photo.Caption, photo.ParseMode, photo.ReplyMarkup = msg.Text, msg.ParseMode, msg.ReplyMarkup
			return api.Send(photo)
		}
		if file := cachedFile(id); file != "" {
			sent, err := send(tg.FileID(file))
			if err == nil {
				return sent, nil
			}
			rememberFile(id, "")
			if problem, ok := err.(*tg.Error); !ok || problem.Code != 400 {
				return api.Send(msg)
			}
		}
		var data []byte
		if d.nextPhoto != nil && d.nextPhoto.id == id {
			data = d.nextPhoto.data()
		} else {
			data = deathPhoto(d.rows[d.index], d.details[id])
		}
		if len(data) > 0 {
			if sent, err := send(tg.FileBytes{Name: "incident.jpg", Bytes: data}); err == nil {
				if n := len(sent.Photo); n > 0 {
					rememberFile(id, sent.Photo[n-1].FileID)
				}
				return sent, nil
			}
		}
	}
	return api.Send(msg)
}

const side = 33 * 16

var maps sync.Map // only the four validated station keys, immutable after decode

func station(key, path string) *image.RGBA {
	load, _ := maps.LoadOrStore(key, sync.OnceValue(func() *image.RGBA {
		f, err := os.Open(strings.TrimPrefix(path, "/"))
		if err != nil {
			return nil
		}
		defer f.Close()
		img, err := png.Decode(f)
		if err != nil || img.Bounds() != image.Rect(0, 0, 1024, 1024) {
			return nil
		}
		dst := image.NewRGBA(img.Bounds())
		draw.Draw(dst, dst.Bounds(), img, image.Point{}, draw.Src)
		return dst
	}))
	return load.(func() *image.RGBA)()
}

func deathMap(q wrapped.RankedPhraseContext) *image.RGBA {
	if q.Z != 2 || q.X < 1 || q.X > 255 || q.Y < 1 || q.Y > 255 {
		return nil
	}
	key, _, path := wrapped.StationMapImage(wrapped.NormalizeMapName(q.MapName))
	if key == "" {
		return nil
	}
	mask := wrapped.LoadStationMask(key)
	if mask == nil || !mask.MainHull[q.X][q.Y] {
		return nil
	}
	src := station(key, path)
	if src == nil {
		return nil
	}
	return renderMap(src, key, q.X, q.Y)

}

// Match the site's heatmap: the Y axis points north and a tile spans 4 pixels.
func tileCenter(x, y int) image.Point { return image.Pt(4*x-3, 1027-4*y) }

func renderMap(src *image.RGBA, key string, x, y int) *image.RGBA {
	const mid = side / 2
	origin := tileCenter(x, y).Sub(image.Pt(mid/4, mid/4))
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	for j := 0; j < side; j++ {
		for i := 0; i < side; i++ {
			c := src.RGBAAt(origin.X+i/4, origin.Y+j/4)
			dx, dy := i-mid, j-mid
			r := dx*dx + dy*dy
			brightness := 278 - r/740
			if j%4 == 0 {
				brightness -= 16
			}
			channel := func(v uint8) uint8 { return uint8(min(255, int(v)*brightness/256)) }
			dst.SetRGBA(i, j, color.RGBA{channel(c.R), channel(c.G), channel(c.B), 255})
		}
	}
	ink := color.RGBA{10, 18, 25, 255}
	white := color.RGBA{238, 242, 218, 255}
	red := color.RGBA{255, 52, 53, 255}
	rect := func(x, y, w, h int, c color.RGBA) {
		draw.Draw(dst, image.Rect(x, y, x+w, y+h), &image.Uniform{c}, image.Point{}, draw.Src)
	}
	// Dark backing and white keyline keep the reticle visible on red floors.
	for y := -36; y <= 36; y++ {
		for x := -36; x <= 36; x++ {
			r := x*x + y*y
			cross := func(w int) bool { return (x*x <= w*w && y*y >= 100) || (y*y <= w*w && x*x >= 100) }
			var c color.RGBA
			switch {
			case r <= 9 || cross(1) || r >= 16*16 && r <= 19*19:
				c = red
			case r <= 16 || cross(2) || r >= 15*15 && r <= 20*20:
				c = white
			case r <= 25 || cross(3) || r >= 14*14 && r <= 21*21:
				c = ink
			default:
				continue
			}
			dst.SetRGBA(mid+x, mid+y, c)
		}
	}
	for _, a := range []int{12, side - 15} {
		for _, b := range []int{12, side - 15} {
			rect(min(a, side-38), b, 26, 3, white)
			rect(a, min(b, side-38), 3, 26, white)
		}
	}
	label := strings.ToUpper(key) + " STATION"
	rect(24, 25, 36+len(label)*12, 29, ink)
	rect(34, 35, 9, 9, red)
	lettering(dst, label, 52, 32, white)
	coords := fmt.Sprintf("X %03d  Y %03d  Z 2", x, y)
	rect(side-44-len(coords)*12, side-54, len(coords)*12+20, 29, ink)
	lettering(dst, coords, side-34-len(coords)*12, side-47, white)
	return dst
}

// Small 5x7 terminal glyphs, stored by column. Only fixed labels and coordinates.
var glyphs = map[rune][5]byte{
	'0': {62, 81, 73, 69, 62}, '1': {0, 66, 127, 64, 0}, '2': {66, 97, 81, 73, 70}, '3': {33, 65, 69, 75, 49},
	'4': {24, 20, 18, 127, 16}, '5': {39, 69, 69, 69, 57}, '6': {60, 74, 73, 73, 48}, '7': {1, 113, 9, 5, 3},
	'8': {54, 73, 73, 73, 54}, '9': {6, 73, 73, 41, 30},
	'A': {126, 9, 9, 9, 126}, 'B': {127, 73, 73, 73, 54}, 'C': {62, 65, 65, 65, 34}, 'E': {127, 73, 73, 73, 65},
	'F': {127, 9, 9, 9, 1}, 'G': {62, 65, 73, 73, 122}, 'H': {127, 8, 8, 8, 127}, 'I': {0, 65, 127, 65, 0},
	'L': {127, 64, 64, 64, 64}, 'M': {127, 2, 12, 2, 127}, 'N': {127, 4, 8, 16, 127}, 'O': {62, 65, 65, 65, 62},
	'P': {127, 9, 9, 9, 6}, 'R': {127, 9, 25, 41, 70}, 'S': {38, 73, 73, 73, 50}, 'T': {1, 1, 127, 1, 1},
	'U': {63, 64, 64, 64, 63}, 'X': {99, 20, 8, 20, 99}, 'Y': {3, 4, 120, 4, 3}, 'Z': {97, 81, 73, 69, 67},
}

func lettering(dst *image.RGBA, s string, x, y int, c color.RGBA) {
	for _, r := range s {
		for i, col := range glyphs[r] {
			for j := 0; j < 7; j++ {
				if col&(1<<j) != 0 {
					p := image.Pt(x+2*i, y+2*j)
					draw.Draw(dst, image.Rect(0, 0, 2, 2).Add(p), &image.Uniform{c}, image.Point{}, draw.Src)
				}
			}
		}
		x += 12
	}
}
