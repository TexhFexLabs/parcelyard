package server

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// The picture messengers show for a link when the share has no cover: 1200 by 630, drawn here with our own typeface.

// JetBrains Mono at weight 750, latin and latin extended, made from web/public/fonts.
//
//go:embed font/jetbrains-mono-750.ttf
var monoFont []byte

var mono = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(monoFont) })

type card struct{ title, line, accent string }

func (c card) key() string { return store.Hash(c.title + "\x00" + c.line + "\x00" + c.accent)[:16] }

func (s *Server) cardOf(ctx context.Context, sh *store.Share) (card, error) {
	c := card{title: sh.Name, accent: sh.Accent}
	count, bytes := int64(0), sh.TotalSize
	switch {
	case sh.Kind == "request":
		c.line = "Upload files"
		return c, nil
	case sh.Kind == "folder" && sh.FolderID != nil:
		var err error
		if count, bytes, err = s.store.FolderSum(ctx, *sh.FolderID); err != nil {
			return c, err
		}
	case len(sh.Versions) > 0:
		if count = int64(len(sh.Versions[0].Items)); sh.Latest != "" {
			c.line = "Version " + sh.Latest + "  "
		}
	}
	if count == 1 {
		c.line += "1 file  "
	} else {
		c.line += fmt.Sprintf("%d files  ", count)
	}
	c.line += decimalSize(bytes)
	return c, nil
}

func decimalSize(n int64) string {
	units, v, i := []string{"Byte", "kB", "MB", "GB", "TB"}, float64(n), 0
	for ; v >= 999.5 && i < len(units)-1; i++ {
		v /= 1000
	}
	digits := 1
	if i < 2 || v >= 100 {
		digits = 0
	}
	return strings.Replace(strconv.FormatFloat(v, 'f', digits, 64), ".", ",", 1) + " " + units[i]
}

// cards keeps some finished pictures. One is drawn at a time, so a crowd cannot fill the memory with canvases.
type cards struct {
	mu   sync.Mutex
	made map[string][]byte
	slot chan struct{}
}

func (c *cards) get(ctx context.Context, what card) ([]byte, error) {
	key := what.key()
	c.mu.Lock()
	if c.slot == nil {
		c.slot, c.made = make(chan struct{}, 1), map[string][]byte{}
	}
	data := c.made[key]
	c.mu.Unlock()
	if data != nil {
		return data, nil
	}
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c.mu.Lock()
	data = c.made[key]
	c.mu.Unlock()
	if data != nil { // someone else asked for the same one
		return data, nil
	}
	data, err := what.draw()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.made) >= 50 {
		clear(c.made)
	}
	c.made[key] = data
	return data, nil
}

func (s *Server) viewCard(w http.ResponseWriter, r *http.Request) error {
	sh, l, err := s.openShare(r)
	if err != nil {
		return err
	}
	if !s.presentable(l) {
		return errNotFound
	}
	what, err := s.cardOf(r.Context(), sh)
	if err != nil {
		return err
	}
	data, err := s.cards.get(r.Context(), what)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+what.key()+`"`)
	http.ServeContent(&counter{ResponseWriter: w, guest: guestOf(r)}, r, "", time.Time{}, bytes.NewReader(data))
	return nil
}

// ─── Drawing ────────────────────────────────────────────────────────

const (
	cardWidth, cardHeight = 1200, 630
	cardEdge              = 84
	cardText              = 880 // the title stays left of the block
)

// The dark colours of styles.scss.
var (
	cardPaper = color.RGBA{0x10, 0x11, 0x13, 0xff}
	cardShade = color.RGBA{0x1d, 0x1e, 0x22, 0xff}
	cardInk   = color.RGBA{0xe4, 0xe2, 0xdc, 0xff}
	cardSoft  = color.RGBA{0x98, 0x97, 0x94, 0xff}
	cardEmber = color.RGBA{0xff, 0x5a, 0x36, 0xff}
)

func (c card) draw() ([]byte, error) {
	f, err := mono()
	if err != nil {
		return nil, err
	}
	accent := cardEmber
	if v, err := strconv.ParseUint(strings.TrimPrefix(c.accent, "#"), 16, 32); err == nil && len(c.accent) == 7 {
		accent = visible(color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff})
	}
	img := image.NewRGBA(image.Rect(0, 0, cardWidth, cardHeight))
	fill := func(x, y, w, h int, col color.Color) {
		draw.Draw(img, image.Rect(x, y, x+w, y+h), image.NewUniform(col), image.Point{}, draw.Src)
	}
	// The mark on a grid of 32: a tray, and a block that lies in it.
	mark := func(x, y, unit int, tray color.Color) {
		for _, r := range [][4]int{{3, 11, 4, 18}, {25, 11, 4, 18}, {3, 25, 26, 4}} {
			fill(x+r[0]*unit, y+r[1]*unit, r[2]*unit, r[3]*unit, tray)
		}
		fill(x+11*unit, y+5*unit, 10*unit, 10*unit, accent)
	}
	fill(0, 0, cardWidth, cardHeight, cardPaper)
	mark(790, 90, 18, cardShade)
	mark(cardEdge-6, 64, 2, cardInk)

	write := func(text string, size float64, x, y int, col color.Color) error {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return err
		}
		defer face.Close()
		d := font.Drawer{Dst: img, Src: image.NewUniform(col), Face: face, Dot: fixed.P(x, y)}
		for _, r := range text { // a little tighter, like the headings of the page
			d.DrawString(string(r))
			d.Dot.X -= fixed.Int26_6(size * 0.05 * 64)
		}
		return nil
	}
	if err := write("Parcelyard", 34, cardEdge+72, 110, cardInk); err != nil {
		return nil, err
	}
	size, lines := layout(drawable(f, c.title))
	y := cardHeight - 150 - int(float64(len(lines)-1)*size*1.1)
	for i, l := range lines {
		if err := write(l, size, cardEdge, y+int(float64(i)*size*1.1), cardInk); err != nil {
			return nil, err
		}
	}
	if err := write(drawable(f, c.line), 30, cardEdge, cardHeight-72, cardSoft); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&out, img)
	return out.Bytes(), err
}

// drawable leaves out what the typeface does not have, such as emoji.
func drawable(f *opentype.Font, text string) string {
	text = strings.Map(func(r rune) rune {
		if i, err := f.GlyphIndex(nil, r); err != nil || i == 0 {
			return -1
		}
		return r
	}, text)
	if text = strings.TrimSpace(text); text == "" {
		return "Parcelyard"
	}
	return text
}

// layout finds the largest size at which the title fits in at most three lines. Every sign is 0.6 of the size wide,
// less the tightening.
func layout(title string) (size float64, lines []string) {
	for _, size = range []float64{104, 88, 74, 62, 52} {
		room := int(cardText / (size * 0.55))
		if lines = wrapText(title, room); len(lines) <= 3 {
			return size, lines
		}
	}
	lines = lines[:3]
	last := []rune(lines[2])
	lines[2] = strings.TrimRight(string(last[:max(0, len(last)-1)]), " ") + "…"
	return size, lines
}

func wrapText(text string, room int) (lines []string) {
	line := []rune{}
	for _, word := range strings.Fields(text) {
		w := []rune(word)
		if len(line) > 0 && len(line)+1+len(w) <= room {
			line = append(append(line, ' '), w...)
			continue
		}
		if len(line) > 0 {
			lines = append(lines, string(line))
		}
		for len(w) > room {
			lines = append(lines, string(w[:room]))
			w = w[room:]
		}
		line = append([]rune{}, w...)
	}
	return append(lines, string(line))
}

// visible lightens a colour until it stands out from the dark ground, three to one.
func visible(c color.RGBA) color.RGBA {
	for range 40 {
		if (light(c)+0.05)/(light(cardPaper)+0.05) >= 3 {
			break
		}
		up := func(v uint8) uint8 { return v + uint8((255-int(v)+15)/16) }
		c = color.RGBA{up(c.R), up(c.G), up(c.B), 0xff}
	}
	return c
}

func light(c color.RGBA) float64 {
	part := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*part(c.R) + 0.7152*part(c.G) + 0.0722*part(c.B)
}
