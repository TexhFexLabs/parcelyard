package server

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// What is being transferred right now. All of it is only in memory and gone when the transfer ends. While nobody looks
// at the page, a transfer costs one entry in a map: names are looked up when somebody asks.

type liveBook struct {
	mu      sync.Mutex
	sending map[string]*sending
	coming  map[string]*coming
	watched map[string]*sending // by the number the page made up for its download

	out  atomic.Int64 // bytes of files sent since the start
	best atomic.Int64 // fastest real download since it was last written down, bytes per second
}

// sending is one answer that hands out a file.
type sending struct {
	id, kind, file, slug, country string
	account                       string // id of the account that is loading, empty for the admin and for visitors
	owner                         string // of the file, looked up together with the name
	from, length                  int64  // the part of the file this answer has
	began                         time.Time
	outBefore                     int64
	ended                         time.Time // guarded by liveBook.mu
	sent                          atomic.Int64

	mu          sync.Mutex
	stopped     bool
	stop        func()
	named       bool
	name, share string
	size        int64
}

// move lets the transfer go on, unless the owner has stopped it. A nil one always goes on.
func (x *sending) move(next func() bool) bool {
	if x == nil {
		return next()
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return !x.stopped && next()
}

func (x *sending) end() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.stopped = true
	x.stop()
}

// visitorCountry is what Cloudflare says about the visitor, two letters. Only through the tunnel, elsewhere anyone could write it.
func visitorCountry(r *http.Request) string {
	c := r.Header.Get("CF-IPCountry")
	if doorOf(r) != TunnelDoor || len(c) != 2 || c == "XX" || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' {
		return ""
	}
	return c
}

// watchSending enters an answer whose headers are complete.
func (s *Server) watchSending(w http.ResponseWriter, r *http.Request, file string) *sending {
	h := w.Header()
	x := &sending{id: store.NewID(), kind: "view", file: file, slug: r.PathValue("slug"), country: visitorCountry(r), began: time.Now(), outBefore: s.live.out.Load()}
	if u, _ := r.Context().Value(accountContext{}).(*store.User); u != nil {
		x.account = u.ID
	}
	if strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		x.kind = "download"
	}
	x.length, _ = strconv.ParseInt(h.Get("Content-Length"), 10, 64)
	first, _, _ := strings.Cut(strings.TrimPrefix(h.Get("Content-Range"), "bytes "), "-")
	x.from, _ = strconv.ParseInt(first, 10, 64)
	guest, ctl := guestOf(r), http.NewResponseController(w)
	x.stop = func() {
		if guest != nil {
			guest.End()
		}
		ctl.SetWriteDeadline(time.Now())
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if s.live.sending == nil {
		s.live.sending = map[string]*sending{}
	}
	s.live.sending[x.id] = x
	s.live.watch(r.URL.Query().Get("n"), x)
	return x
}

const (
	lineBytes = 20 << 20 // a download has to be this large and this long to say something about the line
	lineTime  = 3 * time.Second
)

func (b *liveBook) sent(x *sending) {
	if x == nil {
		return
	}
	b.mu.Lock()
	delete(b.sending, x.id)
	x.ended = time.Now()
	b.mu.Unlock()
	// Several downloads share the line, so everything that went out meanwhile counts.
	if took := time.Since(x.began); x.sent.Load() >= lineBytes && took >= lineTime {
		speed := int64(float64(b.out.Load()-x.outBefore) / took.Seconds())
		for old := b.best.Load(); speed > old && !b.best.CompareAndSwap(old, speed); old = b.best.Load() {
		}
	}
}

// coming is an upload of which parts arrive.
type coming struct {
	began, last time.Time
	parts       int
	bytes       atomic.Int64 // of parts that are not confirmed yet
	country     string
}

// lull is how long an upload stays in the list between two parts.
const lull = 20 * time.Second

// part enters one part of an upload. What is written to w counts as arrived until done is called.
func (b *liveBook) part(id, country string) (w io.Writer, done func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.coming == nil {
		b.coming = map[string]*coming{}
	}
	x := b.coming[id]
	if x == nil || x.parts == 0 && time.Since(x.last) > lull {
		for old, y := range b.coming {
			if y.parts == 0 && time.Since(y.last) > lull {
				delete(b.coming, old)
			}
		}
		x = &coming{began: time.Now()}
		b.coming[id] = x
	}
	x.parts, x.last, x.country = x.parts+1, time.Now(), country
	mine := &tally{to: &x.bytes}
	return mine, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		x.parts, x.last = x.parts-1, time.Now()
		x.bytes.Add(-mine.n)
	}
}

type tally struct {
	to *atomic.Int64
	n  int64
}

func (t *tally) Write(p []byte) (int, error) {
	t.n += int64(len(p))
	t.to.Add(int64(len(p)))
	return len(p), nil
}

// busy reports whether at least n files are on their way, in or out.
func (b *liveBook) busy(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	running := len(b.sending)
	for _, x := range b.coming {
		if x.parts > 0 {
			running++
		}
	}
	return running >= n
}

// ─── Routes ─────────────────────────────────────────────────────────

type liveView struct {
	Kind    string `json:"kind"` // download, view, upload, check, move, r2
	ID      string `json:"id"`
	Name    string `json:"name"`
	Share   string `json:"share"`
	Size    int64  `json:"size"` // of the whole file
	Done    int64  `json:"done"` // how far it is, counted from the start of the file
	Elapsed int64  `json:"elapsed"`
	Country string `json:"country"`
	Target  string `json:"target"`
	Waiting bool   `json:"waiting"`
	Account string `json:"account,omitempty"` // whose file it is, if not the admin's. Its name is not told then.
}

// veil keeps names out of the answer that belong to other accounts. Only the admin sees this list. owner fails for what
// is gone, then there is no name either.
func (s *Server) veil(ctx context.Context, names map[string]string, v *liveView, owner string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		v.Name, v.Share = "", ""
		return nil
	}
	if err == nil && owner != "" {
		v.Name, v.Share, v.Account = "", "", names[owner]
	}
	return err
}

func (s *Server) getTransfers(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	now := time.Now()
	out := []liveView{}
	names, err := s.store.UserNames(ctx)
	if err != nil {
		return err
	}
	add := func(v liveView, owner string, err error) error {
		err = s.veil(ctx, names, &v, owner, err)
		out = append(out, v)
		return err
	}
	s.live.mu.Lock()
	sends := make([]*sending, 0, len(s.live.sending))
	for _, x := range s.live.sending {
		sends = append(sends, x)
	}
	type arriving struct {
		began   time.Time
		country string
		bytes   int64
	}
	comes := map[string]arriving{}
	for id, x := range s.live.coming {
		if x.parts > 0 || now.Sub(x.last) < lull {
			comes[id] = arriving{x.began, x.country, x.bytes.Load()}
		}
	}
	s.live.mu.Unlock()

	for _, x := range sends {
		name, share, owner, size, err := s.name(ctx, x)
		if err != nil {
			return err
		}
		if size == 0 {
			size = x.from + x.length
		}
		if err := add(liveView{Kind: x.kind, ID: x.id, Name: name, Share: share, Size: size, Done: x.from + x.sent.Load(), Elapsed: now.Sub(x.began).Milliseconds(), Country: x.country}, owner, nil); err != nil {
			return err
		}
	}

	open, err := s.store.OpenUploads(ctx)
	if err != nil {
		return err
	}
	checking := s.checking.get()
	for _, u := range open {
		v := liveView{Kind: "upload", ID: u.ID, Name: u.Name, Size: u.Size}
		x, active := comes[u.ID]
		switch {
		case u.Finishing:
			v.Kind, v.Waiting = "check", u.ID != checking.file
			if !v.Waiting {
				v.Done, v.Elapsed = checking.sent, now.Sub(checking.began).Milliseconds()
			}
		case active:
			v.Done, v.Elapsed, v.Country = min(u.Size, u.Arrived+x.bytes), now.Sub(x.began).Milliseconds(), x.country
		default:
			continue
		}
		owner, err := s.store.UploadOwner(ctx, u.ID)
		if err := add(v, owner, err); err != nil {
			return err
		}
	}

	moves, err := s.store.Moves(ctx)
	if err != nil {
		return err
	}
	moving := s.moving.get()
	for _, m := range moves {
		if m.Error != "" {
			continue
		}
		f, err := s.store.File(ctx, m.FileID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		v := liveView{Kind: "move", ID: m.FileID, Name: f.Name, Size: f.Size, Target: m.Target, Waiting: m.FileID != moving.file}
		if !v.Waiting {
			v.Done, v.Elapsed = moving.sent, now.Sub(moving.began).Milliseconds()
		}
		owner, err := s.store.FileOwner(ctx, m.FileID)
		if err := add(v, owner, err); err != nil {
			return err
		}
	}

	if id, sent, size, since := s.mirror.Copying(); id != "" {
		f, err := s.store.File(ctx, id)
		if err == nil {
			owner, err := s.store.FileOwner(ctx, id)
			if err := add(liveView{Kind: "r2", ID: id, Name: f.Name, Size: size, Done: min(size, sent), Elapsed: now.Sub(since).Milliseconds(), Target: "R2"}, owner, err); err != nil {
				return err
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	// at lets the page work out the speed without the delays of the network in it.
	return ok(w, map[string]any{"at": now.UnixMilli(), "list": out})
}

// name looks up what the transfer is about, once.
func (s *Server) name(ctx context.Context, x *sending) (name, share, owner string, size int64, err error) {
	x.mu.Lock()
	name, share, owner, size = x.name, x.share, x.owner, x.size
	named := x.named
	x.mu.Unlock()
	if named {
		return
	}
	if f, err := s.store.File(ctx, x.file); err == nil {
		name, size = f.Name, f.Size
		if owner, err = s.store.FileOwner(ctx, x.file); errors.Is(err, store.ErrNotFound) {
			name = "" // gone just now, so nobody can say whose it was
		} else if err != nil {
			return "", "", "", 0, err
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", "", "", 0, err
	}
	if x.slug != "" {
		if sh, _, err := s.store.OpenLink(ctx, x.slug); err == nil {
			share = sh.Name
			owner = cmp.Or(owner, sh.Owner)
		} else if !errors.Is(err, store.ErrNotFound) {
			return "", "", "", 0, err
		}
	}
	x.mu.Lock()
	x.name, x.share, x.owner, x.size, x.named = name, share, owner, size, true
	x.mu.Unlock()
	return name, share, owner, size, nil
}

func (s *Server) stopTransfer(w http.ResponseWriter, r *http.Request) error {
	ctx, id := r.Context(), r.PathValue("id")
	switch r.PathValue("kind") {
	case "download", "view":
		s.live.mu.Lock()
		x := s.live.sending[id]
		s.live.mu.Unlock()
		if x == nil {
			return errNotFound
		}
		x.end()
	case "upload":
		if err := s.dropUpload(ctx, id); err != nil {
			return err
		}
	case "move":
		if err := s.store.DropMove(ctx, id); err != nil {
			return err
		}
		s.moving.cancel(id)
	case "r2":
		// Without a choice of its own the file would be copied again at once.
		if err := s.store.SetFileChoice(ctx, id, store.OnlyServer); err != nil {
			return err
		}
		s.mirror.Kick()
	default:
		return errNotFound
	}
	return done(w)
}
