package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

const (
	stall     = 10 * time.Minute // a transfer without any progress ends after this
	textLimit = 256 << 10
)

// counter passes a file through to the network and counts what was sent. It hands the kernel small pieces: the bytes
// never pass through our memory, and every piece that goes out is a sign that the visitor is still there.
type counter struct {
	http.ResponseWriter
	guest *auth.Guest
	n     int64
	run   *transfer // told how far it got, may be nil

	watch func() *sending // called before the first piece
	live  *sending
	out   *atomic.Int64
}

func (c *counter) sent(n int64) {
	c.n += n
	if c.run != nil {
		c.run.sent.Add(n)
	}
	if c.live != nil {
		c.live.sent.Add(n)
		c.out.Add(n)
	}
}

const piece = 64 << 10

var errLeave = errors.New("made room for someone else")

// next gives the visitor time for one more piece, unless they have to leave.
func (c *counter) next() error {
	if c.watch != nil {
		c.live, c.watch = c.watch(), nil
	}
	ctl := http.NewResponseController(c.ResponseWriter)
	if !c.live.move(func() bool { return c.guest.Move(func() { ctl.SetWriteDeadline(time.Now().Add(stall)) }) }) {
		return errLeave
	}
	return nil
}

func (c *counter) Write(p []byte) (int, error) {
	if err := c.next(); err != nil {
		return 0, err
	}
	n, err := c.ResponseWriter.Write(p)
	c.sent(int64(n))
	return n, err
}

func (c *counter) ReadFrom(src io.Reader) (total int64, err error) {
	var out io.Writer = c.ResponseWriter
	if runtime.GOOS == "darwin" {
		// With many visitors who do not read, sendfile on macOS runs out of network buffers and then waits inside the
		// kernel, where neither a deadline nor closing the connection reaches it. Linux does not have this problem.
		out = struct{ io.Writer }{out}
	}
	lr, limited := src.(*io.LimitedReader)
	if !limited {
		lr = &io.LimitedReader{R: src, N: 1<<63 - 1}
	}
	for lr.N > 0 {
		if err := c.next(); err != nil {
			return total, err
		}
		want := min(lr.N, piece)
		n, err := io.Copy(out, io.LimitReader(lr.R, want))
		total += n
		c.sent(n)
		lr.N -= n
		if err != nil || n < want {
			return total, err
		}
	}
	return total, nil
}

// sendFile answers with the bytes of a stored file, including ranges, and returns how many were sent.
func (s *Server) sendFile(w http.ResponseWriter, r *http.Request, id, sha string) (int64, error) {
	return s.sendWatched(w, r, id, sha, nil)
}

func (s *Server) sendWatched(w http.ResponseWriter, r *http.Request, id, sha string, run *transfer) (int64, error) {
	f, err := s.openBlob(id)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	w.Header().Set("ETag", `"`+sha+`"`)
	c := &counter{ResponseWriter: w, guest: guestOf(r), run: run, out: &s.live.out}
	if r.Method == http.MethodGet {
		c.watch = func() *sending { return s.watchSending(w, r, id) }
		defer func() { s.live.sent(c.live) }()
	}
	http.ServeContent(c, r, "", info.ModTime(), f)
	return c.n, nil
}

// attach sets the headers that make a browser save the file and never run it.
func attach(w http.ResponseWriter, name, sha string) {
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", r2.Attachment(name))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
	h.Set("X-Checksum-Sha256", sha)
}

// sendPreview shows a file inside the page, if its type is on the list.
func (s *Server) sendPreview(w http.ResponseWriter, r *http.Request, id, name, sha string) error {
	kind := previews[strings.ToLower(path.Ext(name))]
	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	switch kind[0] {
	case "":
		return errNotFound
	case "text":
		f, err := s.openBlob(id)
		if err != nil {
			return err
		}
		defer f.Close()
		text, err := io.ReadAll(io.LimitReader(f, textLimit+1))
		if err != nil {
			return err
		}
		if len(text) > textLimit {
			text = text[:textLimit]
			h.Set("X-Truncated", "1")
		}
		text = bytes.ToValidUTF8(text, []byte("\uFFFD"))
		h.Set("Content-Type", kind[1])
		h.Set("Content-Length", strconv.Itoa(len(text)))
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; frame-ancestors 'none'")
		w.Write(text)
		return nil
	case "pdf":
		// Browsers refuse to show a PDF in a sandbox. Their viewer does not run in our origin.
		h.Set("Content-Security-Policy", "default-src 'none'; object-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'")
	default:
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; media-src 'self'; img-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	}
	h.Set("Content-Type", kind[1])
	h.Set("Content-Disposition", strings.Replace(r2.Attachment(name), "attachment", "inline", 1))
	_, err := s.sendFile(w, r, id, sha)
	return err
}

// ConnContext keeps what waits in the kernel for one visitor small. Otherwise a few megabytes vanish into it at once,
// and neither the progress nor the bytes of a broken download could be told.
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	if t, isTCP := c.(*net.TCPConn); isTCP {
		t.SetWriteBuffer(256 << 10)
	}
	return ctx
}

// transfer is one answer that uses up a ticket.
type transfer struct {
	guest    *auth.Guest
	reserved int64
	sent     atomic.Int64
}

// transfers knows which requests are sending on which ticket.
type transfers struct {
	mu sync.Mutex
	by map[string][]*transfer
}

func (t *transfers) add(ticket string, g *auth.Guest, n int64) *transfer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.put(ticket, g, n)
}

func (t *transfers) put(ticket string, g *auth.Guest, n int64) *transfer {
	if t.by == nil {
		t.by = map[string][]*transfer{}
	}
	x := &transfer{guest: g, reserved: n}
	t.by[ticket] = append(t.by[ticket], x)
	return x
}

func (t *transfers) remove(ticket string, x *transfer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.by[ticket] = slices.DeleteFunc(t.by[ticket], func(y *transfer) bool { return x == y }); len(t.by[ticket]) == 0 {
		delete(t.by, ticket)
	}
}

// take reserves n bytes on the ticket, or returns nil if it does not cover them. They may be missing because an earlier
// request still holds them. If what that one has not sent yet is enough, its visitor has given it up to resume here:
// it has to end. If it is not enough, someone just clicked again, and the running download stays as it is.
func (t *transfers) take(ctx context.Context, st *store.Store, g *auth.Guest, ticket, item string, n int64) (*transfer, error) {
	for end := time.Now().Add(5 * time.Second); ; {
		t.mu.Lock()
		err := st.TakeBytes(ctx, ticket, item, n)
		if err == nil {
			x := t.put(ticket, g, n)
			t.mu.Unlock()
			return x, nil
		}
		old := slices.Clone(t.by[ticket])
		t.mu.Unlock()
		if !errors.Is(err, store.ErrSpent) {
			return nil, err
		}
		if len(old) == 0 || time.Now().After(end) {
			return nil, nil
		}
		left, err := st.TicketLeft(ctx, ticket, item)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		for _, x := range old {
			left += x.reserved - x.sent.Load()
		}
		if left < n {
			return nil, nil
		}
		for _, x := range old {
			x.guest.End()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
