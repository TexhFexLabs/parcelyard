package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Small pictures for lists. They are made when somebody asks for the first time and lie on the main disk, named like
// the bytes they show. An empty file says that these bytes give no picture, so nobody tries again.

const (
	thumbSide   = 480
	thumbPixels = 100_000_000
	thumbMemory = 200 << 20 // for one decoded picture, the container has 512 MB in all
	thumbTime   = 30 * time.Second
	thumbWait   = 45 * time.Second

	guestThumbWait = 8 * time.Second // then the page shows the icon and asks again a little later
	guestThumbBusy = 8               // so many transfers at the same time are too much beside it
)

var (
	errNoThumb  = &apiError{status: 404, Code: "no_thumb", Message: "There is no preview for this file."}
	errTooLarge = errors.New("picture is too large")
)

type decoder struct {
	config func(io.Reader) (image.Config, error)
	decode func(io.Reader) (image.Image, error)
}

// The name says whether to try at all, the first bytes say what it really is.
var decoders = map[string]decoder{
	"image/jpeg": {jpeg.DecodeConfig, jpeg.Decode}, "image/png": {png.DecodeConfig, png.Decode},
	"image/gif": {gif.DecodeConfig, gif.Decode}, "image/webp": {webp.DecodeConfig, webp.Decode},
}

func hasThumb(name string) bool {
	return slices.Contains([]string{".jpg", ".jpeg", ".png", ".gif", ".webp"}, strings.ToLower(path.Ext(name)))
}

// Whatever is made out of the bytes of a file lies here: small pictures, and next to them the waveforms of waves.go.
func (s *Server) thumbDir() string { return filepath.Join(s.cfg.DataDir, "thumbs") }

func (s *Server) thumbPath(id string) string { return filepath.Join(s.thumbDir(), id[:2], id) }

func (s *Server) thumbFile(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.File(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.sendThumb(w, r, f.ID, f.Name)
}

// sendThumb answers with the small picture of a stored file. Whoever may see the file may see this.
func (s *Server) sendThumb(w http.ResponseWriter, r *http.Request, id, name string) error {
	if !hasThumb(name) {
		return errNoThumb
	}
	f, info, err := s.drawn(w, r, sketch{id, s.thumbPath(id), shrink})
	if err != nil {
		return err
	}
	defer f.Close()
	if info.Size() == 0 {
		return errNoThumb
	}
	kind := make([]byte, 1)
	if _, err := f.ReadAt(kind, 0); err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	if kind[0] == 0x89 {
		h.Set("Content-Type", "image/png")
	}
	return sendDrawn(w, r, f, info, "t-"+id)
}

// sketch is something small that is made out of the bytes of a file and kept.
type sketch struct {
	id, target string
	make       func(io.ReadSeeker) ([]byte, error)
}

// drawn opens the sketch. If nobody has asked for it before, it is made first. It is empty if these bytes give none.
func (s *Server) drawn(w http.ResponseWriter, r *http.Request, k sketch) (*os.File, os.FileInfo, error) {
	f, err := os.Open(k.target)
	if errors.Is(err, os.ErrNotExist) {
		draw := s.makeThumb
		if guestOf(r) != nil {
			draw = s.makeGuestThumb
		}
		if err := draw(r.Context(), k); err != nil {
			return nil, nil, err
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeTime)) // waiting has used it up
		f, err = os.Open(k.target)
	}
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

func sendDrawn(w http.ResponseWriter, r *http.Request, f *os.File, info os.FileInfo, tag string) error {
	h := w.Header()
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	h.Set("Cache-Control", "private, max-age=86400") // the id names the bytes, they never change
	if guestOf(r) != nil {
		h.Set("Cache-Control", "private, no-cache") // but the link may be locked at any time
	}
	h.Set("ETag", `"`+tag+`"`)
	http.ServeContent(&counter{ResponseWriter: w, guest: guestOf(r)}, r, "", info.ModTime(), f)
	return nil
}

// makeThumb waits for its turn: decoding takes much memory, so only one thing is ever made at a time.
func (s *Server) makeThumb(ctx context.Context, k sketch) error {
	late := time.NewTimer(thumbWait)
	defer late.Stop()
	select {
	case s.thumbing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-late.C:
		return errBusy
	}
	defer func() { <-s.thumbing }()
	return s.drawThumb(k)
}

// makeGuestThumb does the same for strangers, as long as little is going on. Every picture is made only once, so all of
// them together cannot cause more work than there are pictures in open shares. They queue among themselves: the owner
// never waits for more than the one that is being made, and while the owner has pictures made, strangers get none.
// Pictures that are there already do not come here, so a crowd can only delay new ones.
func (s *Server) makeGuestThumb(ctx context.Context, k sketch) error {
	late := time.NewTimer(guestThumbWait)
	defer late.Stop()
	select {
	case s.guestThumbing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	case <-late.C:
		return errBusy
	}
	defer func() { <-s.guestThumbing }()
	if ctx.Err() != nil { // both may have been ready
		return ctx.Err()
	}
	if s.live.busy(guestThumbBusy) {
		return errBusy
	}
	select {
	case s.thumbing <- struct{}{}:
	default:
		return errBusy
	}
	defer func() { <-s.thumbing }()
	return s.drawThumb(k)
}

func (s *Server) drawThumb(k sketch) error {
	id, target := k.id, k.target
	if _, err := os.Stat(target); err == nil {
		return nil // somebody else was faster
	}
	src, err := s.openBlob(id)
	if err != nil {
		return err
	}
	defer src.Close()
	data, err := k.make(src)
	if errors.Is(err, errDisk) {
		return err // the picture may be fine
	}
	if err != nil {
		s.log.Info("no preview", "id", id, "reason", err)
		data = nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	part, err := os.CreateTemp(s.thumbDir(), "neu-*")
	if err != nil {
		return err
	}
	defer os.Remove(part.Name())
	_, err = part.Write(data)
	if err = errors.Join(err, part.Close()); err != nil {
		return err
	}
	if err := os.Rename(part.Name(), target); err != nil {
		return err
	}
	// If the file was deleted for good meanwhile, nobody would come back for this.
	if _, err := os.Stat(s.blobPath(id)); errors.Is(err, os.ErrNotExist) {
		os.Remove(target)
		return errNotFound
	}
	return nil
}

func (s *Server) removeThumb(id string) {
	for _, p := range []string{s.thumbPath(id), s.wavePath(id)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.log.Error("preview not deleted", "id", id, "error", err)
		}
	}
}

// tidyThumbs removes pictures of files that are gone, and what a crash has left behind.
func (s *Server) tidyThumbs(ctx context.Context) error {
	if _, err := os.Stat(s.thumbDir()); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	known, err := s.store.KnownBytes(ctx)
	if err != nil {
		return err
	}
	return filepath.WalkDir(s.thumbDir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || known[strings.TrimSuffix(d.Name(), waveEnding)] {
			return err
		}
		if info, err := d.Info(); err == nil && (!strings.HasPrefix(d.Name(), "neu-") || time.Since(info.ModTime()) > time.Hour) {
			os.Remove(p)
		}
		return nil
	})
}

// patient ends reading after a while. Some formats let a small file keep the decoder busy for hours.
type patient struct {
	r    io.Reader
	end  time.Time
	disk *error // told if reading itself fails, not all decoders pass that on
}

var errDisk = errors.New("picture not readable")

func (p *patient) Read(b []byte) (int, error) {
	if time.Now().After(p.end) {
		return 0, errors.New("decoding takes too long")
	}
	n, err := p.r.Read(b)
	if err != nil && err != io.EOF {
		*p.disk = err
	}
	return n, err
}

// shrink decodes the picture, after checking what that would cost, and returns a small one without any of the notes
// the original may carry, such as the place where it was taken.
func shrink(src io.ReadSeeker) (data []byte, err error) {
	var disk error
	defer func() {
		if v := recover(); v != nil {
			data, err = nil, fmt.Errorf("Absturz beim Dekodieren: %v", v)
		}
		if disk != nil {
			data, err = nil, fmt.Errorf("%w: %w", errDisk, disk)
		}
	}()
	start := func() (*bufio.Reader, error) {
		_, err := src.Seek(0, io.SeekStart)
		if err != nil {
			disk = err
		}
		return bufio.NewReaderSize(&patient{src, time.Now().Add(thumbTime), &disk}, 64<<10), err
	}
	r, err := start()
	if err != nil {
		return nil, err
	}
	head, _ := r.Peek(512)
	kind := http.DetectContentType(head)
	d, known := decoders[kind]
	if !known {
		return nil, errors.New("not a known picture format")
	}
	conf, err := d.config(r)
	if err != nil {
		return nil, err
	}
	if conf.Width <= 0 || conf.Height <= 0 {
		return nil, errors.New("picture is empty")
	}
	if int64(conf.Width)*int64(conf.Height) > thumbPixels {
		return nil, errTooLarge
	}
	perPixel, turn := 0.0, 1
	switch kind {
	case "image/jpeg":
		if r, err = start(); err != nil {
			return nil, err
		}
		perPixel, turn = lookAtJPEG(r)
	case "image/webp":
		perPixel = 10
		if r, err = start(); err != nil {
			return nil, err
		}
		turn = webpTurn(r)
	case "image/gif":
		perPixel = 1
	default:
		perPixel = 6 // and half as much again for interlaced ones
		if conf.ColorModel == color.RGBA64Model || conf.ColorModel == color.NRGBA64Model {
			perPixel = 12
		}
	}
	if perPixel*float64(conf.Width)*float64(conf.Height) > thumbMemory {
		return nil, errTooLarge
	}
	if r, err = start(); err != nil {
		return nil, err
	}
	img, err := d.decode(r)
	if err != nil {
		return nil, err
	}
	small := rotate(resize(img, thumbSide), turn)
	var out bytes.Buffer
	if small.Opaque() {
		err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 82})
	} else {
		err = png.Encode(&out, small)
	}
	return out.Bytes(), err
}

// resize fits the picture into a square of this size. It first averages whole blocks of pixels, strip by strip, so that
// a large photo needs hardly any memory beside itself. What remains is a small step of good quality.
func resize(img image.Image, side int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	tw, th := w, h
	if w > side || h > side {
		if w >= h {
			tw, th = side, max(1, (h*side+w/2)/w)
		} else {
			tw, th = max(1, (w*side+h/2)/h), side
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, tw, th))
	k := max(w, h) / (2 * side)
	if k < 2 {
		draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Src, nil)
		return out
	}
	mw, mh := (w+k-1)/k, (h+k-1)/k
	mid := image.NewRGBA(image.Rect(0, 0, mw, mh))
	strip := image.NewRGBA(image.Rect(0, 0, w, k))
	sums := make([]uint32, mw*4)
	for y := range mh {
		rows := min(k, h-y*k)
		draw.Draw(strip, image.Rect(0, 0, w, rows), img, image.Pt(b.Min.X, b.Min.Y+y*k), draw.Src)
		clear(sums)
		for j := range rows {
			line := strip.Pix[j*strip.Stride:][:w*4]
			for x := range w {
				at := x / k * 4
				for c := range 4 {
					sums[at+c] += uint32(line[x*4+c])
				}
			}
		}
		for x := range mw {
			n := uint32(min(k, w-x*k) * rows)
			for c := range 4 {
				mid.Pix[y*mid.Stride+x*4+c] = uint8((sums[x*4+c] + n/2) / n)
			}
		}
	}
	draw.CatmullRom.Scale(out, out.Bounds(), mid, mid.Bounds(), draw.Src, nil)
	return out
}

// rotate applies the orientation a camera has noted, 1 to 8.
func rotate(img *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if turn >= 5 {
		out = image.NewRGBA(image.Rect(0, 0, h, w))
	}
	for y := range h {
		for x := range w {
			var u, v int
			switch turn {
			case 2:
				u, v = w-1-x, y
			case 3:
				u, v = w-1-x, h-1-y
			case 4:
				u, v = x, h-1-y
			case 5:
				u, v = y, x
			case 6:
				u, v = h-1-y, x
			case 7:
				u, v = h-1-y, w-1-x
			case 8:
				u, v = y, w-1-x
			}
			copy(out.Pix[v*out.Stride+u*4:][:4], img.Pix[y*img.Stride+x*4:][:4])
		}
	}
	return out
}

// lookAtJPEG reads the headers: how many bytes a pixel takes while decoding, and the orientation.
func lookAtJPEG(r io.Reader) (perPixel float64, turn int) {
	perPixel, turn = 20, 1 // the worst case, if the headers do not say
	var b [4]byte
	if _, err := io.ReadFull(r, b[:2]); err != nil {
		return
	}
	for {
		if _, err := io.ReadFull(r, b[:2]); err != nil || b[0] != 0xFF {
			return
		}
		for b[1] == 0xFF { // padding
			if _, err := io.ReadFull(r, b[1:2]); err != nil {
				return
			}
		}
		mark := b[1]
		if mark == 0x01 || mark >= 0xD0 && mark <= 0xD8 {
			continue // these have no content
		}
		if mark == 0xD9 || mark == 0xDA {
			return
		}
		if _, err := io.ReadFull(r, b[2:4]); err != nil {
			return
		}
		body := io.LimitReader(r, int64(binary.BigEndian.Uint16(b[2:4]))-2)
		switch {
		case mark == 0xE1 && turn == 1:
			raw, _ := io.ReadAll(body)
			if tiff, found := bytes.CutPrefix(raw, []byte("Exif\x00\x00")); found {
				turn = exifTurn(tiff)
			}
		case mark >= 0xC0 && mark <= 0xC2:
			raw, _ := io.ReadAll(body)
			if len(raw) < 6 || len(raw) < 6+3*int(raw[5]) {
				return
			}
			area, most := 0, 1
			for i := range int(raw[5]) {
				f := raw[6+3*i+1]
				area += int(f>>4) * int(f&15)
				most = max(most, int(f>>4)*int(f&15))
			}
			perPixel = float64(area) / float64(most)
			if mark == 0xC2 {
				perPixel *= 5 // progressive: all coefficients are kept, four bytes each
			}
			if raw[5] == 4 {
				perPixel += 4
			}
			return
		}
		if _, err := io.Copy(io.Discard, body); err != nil {
			return
		}
	}
}

func webpTurn(r io.Reader) int {
	var head [12]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 1
	}
	for {
		if _, err := io.ReadFull(r, head[:8]); err != nil {
			return 1
		}
		size := int64(binary.LittleEndian.Uint32(head[4:8]))
		if string(head[:4]) == "EXIF" && size < 1<<20 {
			raw, _ := io.ReadAll(io.LimitReader(r, size))
			return exifTurn(bytes.TrimPrefix(raw, []byte("Exif\x00\x00")))
		}
		if n, err := io.CopyN(io.Discard, r, size+size&1); err != nil || n == 0 && size > 0 {
			return 1
		}
	}
}

// exifTurn finds the orientation in the first directory of the notes, or returns 1.
func exifTurn(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	if t[0] == 'M' {
		order = binary.BigEndian
	}
	at := int64(order.Uint32(t[4:]))
	if at+2 > int64(len(t)) {
		return 1
	}
	count := int(order.Uint16(t[at:]))
	for i := range count {
		e := at + 2 + int64(i)*12
		if e+12 > int64(len(t)) {
			return 1
		}
		if order.Uint16(t[e:]) == 0x0112 {
			if v := order.Uint16(t[e+8:]); v >= 1 && v <= 8 {
				return int(v)
			}
			return 1
		}
	}
	return 1
}
