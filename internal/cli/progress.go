package cli

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// reporter is told how far one file is.
type reporter interface {
	start(what, name string, total, sent int64)
	add(n int64)
	finish(text string)
}

// progress draws one line on a terminal. In a log it only writes what is finished.
type progress struct {
	w    io.Writer
	live bool

	mu          sync.Mutex
	what, name  string
	total, sent int64
	from        int64
	began, last time.Time
}

func (p *progress) start(what, name string, total, sent int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.what, p.name, p.total, p.sent, p.from, p.began, p.last = what, name, total, sent, sent, time.Now(), time.Time{}
	if sent > 0 && what == "Upload" {
		p.line(fmt.Sprintf("%s: %s are already there, carrying on", name, BytesText(sent)))
	}
	p.draw()
}

func (p *progress) add(n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent += n
	if time.Since(p.last) > 100*time.Millisecond {
		p.draw()
	}
}

func (p *progress) finish(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.line(text)
}

func (p *progress) line(text string) {
	if p.live {
		fmt.Fprint(p.w, "\r\x1b[2K")
	}
	fmt.Fprintln(p.w, text)
}

func (p *progress) draw() {
	p.last = time.Now()
	if !p.live || p.total == 0 {
		return
	}
	share := float64(p.sent) / float64(p.total)
	const width = 24
	full := max(0, min(width, int(share*width)))
	speed := ""
	if s := time.Since(p.began).Seconds(); s > 0.5 && p.sent > p.from {
		speed = BytesText(int64(float64(p.sent-p.from)/s)) + "/s"
	}
	fmt.Fprintf(p.w, "\r\x1b[2K%-10s %s%s %3d %%  %s  %s", p.what, strings.Repeat("■", full), strings.Repeat("·", width-full), int(share*100), speed, p.name)
}

func BytesText(n int64) string {
	units := []string{"B", "kB", "MB", "GB", "TB"}
	v, i := float64(n), 0
	for v >= 1000 && i < len(units)-1 {
		v, i = v/1000, i+1
	}
	if i < 2 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
