package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// overall shows how far several files are together: share, speed, time left. Files run side by side, so there is one line
// for all of them.
type overall struct {
	w     io.Writer
	live  bool
	quiet bool // no lines for single files

	mu           sync.Mutex
	what         string
	files, ready int
	total        int64 // bytes of all files
	hashed       int64
	done         int64 // there or sent
	last         time.Time
	seen         []sample
	began        time.Time
	moved        int64 // what really went over the line
}

type sample struct {
	at    time.Time
	moved int64
}

func newOverall(w io.Writer, what string, files int, total int64) *overall {
	o := &overall{w: w, what: what, files: files, total: total, began: time.Now(), quiet: files > 20}
	if f, isFile := w.(*os.File); isFile {
		o.live = term.IsTerminal(int(f.Fd()))
	}
	return o
}

// file returns the reporter for one of the files.
func (o *overall) file(size int64) *oneFile { return &oneFile{all: o, size: size} }

type oneFile struct {
	all     *overall
	size    int64
	sending bool
	at      int64 // counted into done, under the lock of all
}

func (f *oneFile) start(what, name string, total, sent int64) {
	o := f.all
	o.mu.Lock()
	defer o.mu.Unlock()
	f.sending = what == "Upload" || what == "Download"
	if f.sending {
		o.done += sent - f.at
		f.at = sent
		if sent > 0 && sent < total && !o.quiet {
			o.line(fmt.Sprintf("%s: %s are already there, carrying on", name, BytesText(sent)))
		}
	}
	o.draw(true)
}

func (f *oneFile) add(n int64) {
	o := f.all
	o.mu.Lock()
	defer o.mu.Unlock()
	if f.sending {
		f.at += n
		o.done += n
		o.moved += n
	} else {
		o.hashed += n
	}
	o.draw(false)
}

func (f *oneFile) finish(text string) {
	o := f.all
	o.mu.Lock()
	defer o.mu.Unlock()
	o.done += f.size - f.at
	f.at = f.size
	o.ready++
	if !o.quiet {
		o.line(text)
	}
	o.draw(true)
}

func (o *overall) say(text string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.line(text)
	o.draw(true)
}

func (o *overall) line(text string) {
	if o.live {
		fmt.Fprint(o.w, "\r\x1b[2K")
	}
	fmt.Fprintln(o.w, text)
}

// speed is taken over the last seconds, so it follows the line and does not jump.
func (o *overall) speed(now time.Time) float64 {
	o.seen = append(o.seen, sample{now, o.moved})
	for len(o.seen) > 2 && now.Sub(o.seen[0].at) > 8*time.Second {
		o.seen = o.seen[1:]
	}
	first := o.seen[0]
	if took := now.Sub(first.at).Seconds(); took > 0.7 {
		return max(0, float64(o.moved-first.moved)/took)
	}
	return 0
}

func (o *overall) draw(now bool) {
	t := time.Now()
	if !o.live || !now && t.Sub(o.last) < 100*time.Millisecond {
		return
	}
	o.last = t
	const width = 24
	share := 1.0
	if o.total > 0 {
		share = float64(o.done) / float64(o.total)
	}
	what := o.what
	if o.done == 0 && o.hashed > 0 {
		what, share = "Checksum", float64(o.hashed)/float64(max(1, o.total))
	}
	full := max(0, min(width, int(share*width)))
	text := fmt.Sprintf("%-10s %s%s %3d %%", what, strings.Repeat("■", full), strings.Repeat("·", width-full), min(100, int(share*100)))
	if v := o.speed(t); v > 0 {
		text += "  " + BytesText(int64(v)) + "/s  left " + durationText(time.Duration(float64(o.total-o.done)/v*float64(time.Second)))
	}
	if o.files > 1 {
		text += fmt.Sprintf("  %d/%d files", o.ready, o.files)
	}
	fmt.Fprint(o.w, "\r\x1b[2K"+text)
}

// end leaves a line that stays: how much, how long, how fast.
func (o *overall) end() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.live {
		fmt.Fprint(o.w, "\r\x1b[2K")
	}
	took := time.Since(o.began)
	if o.moved > 0 {
		fmt.Fprintf(o.w, "%s transferred in %s, %s/s\n", BytesText(o.moved), durationText(took), BytesText(int64(float64(o.moved)/max(0.001, took.Seconds()))))
	}
}

func durationText(d time.Duration) string {
	switch s := int(d.Seconds() + 0.5); {
	case s < 1:
		return "1 s"
	case s < 100:
		return fmt.Sprintf("%d s", s)
	case s < 6000:
		return fmt.Sprintf("%d min", (s+30)/60)
	default:
		return fmt.Sprintf("%d h %02d min", s/3600, s%3600/60)
	}
}

// Line shows the progress of work on this computer.
type Line struct{ all *overall }

func NewLine(w io.Writer) *Line { return &Line{all: newOverall(w, "Copying", 0, 0)} }

// Step is told how many bytes of all are done.
func (l *Line) Step(_ string, done, all int64) {
	o := l.all
	o.mu.Lock()
	defer o.mu.Unlock()
	o.total, o.done = all, done
	o.moved = max(o.moved, done)
	o.draw(false)
}

func (l *Line) End() {
	if l.all.live {
		fmt.Fprint(l.all.w, "\r\x1b[2K")
	}
}
