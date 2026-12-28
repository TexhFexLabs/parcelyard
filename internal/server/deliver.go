package server

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// ─── What is counted ────────────────────────────────────────────────

// visit says where to count something. It holds no address and nothing else that belongs to one visitor alone.
func (s *Server) visit(r *http.Request, sh *store.Share, l *store.Link, item string) store.Visit {
	return store.Visit{Share: sh.ID, Link: l.ID, Item: item, Country: country(r), Device: deviceKind(r.UserAgent())}
}

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// country is what Cloudflare says, if the request came through the tunnel. Elsewhere anyone could fill the table.
func country(r *http.Request) string {
	c := r.Header.Get("CF-IPCountry")
	if doorOf(r) != TunnelDoor || !countryCode.MatchString(c) || c == "XX" {
		return ""
	}
	return c
}

// deviceKind reads four kinds off the browser's name, nothing finer.
func deviceKind(agent string) string {
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(agent, w) {
				return true
			}
		}
		return false
	}
	switch {
	case !strings.HasPrefix(agent, "Mozilla/") || has("bot", "Bot", "spider", "crawler"):
		return "tool"
	case has("iPad", "Tablet") || has("Android") && !has("Mobile"):
		return "tablet"
	case has("iPhone", "Mobile", "Android"):
		return "phone"
	case has("Windows", "Macintosh", "Linux", "X11", "CrOS"):
		return "computer"
	}
	return ""
}

// ─── Counting a download ────────────────────────────────────────────

// booking is a download that has been counted, or that goes on with one that was.
type booking struct {
	visit   store.Visit
	limited bool
	fresh   bool // counted just now
	ticket  string
	run     *transfer
	n       int64
	began   time.Time
	outside bool // it goes out over the line whose speed we want to know
}

// book counts a download when it starts. The browser gets a cookie with it, so resuming after a break, or trying again
// within a few hours, does not count a second time. For a link with a limit it also reserves the n bytes of the answer.
// Every booking has to be settled.
func (s *Server) book(w http.ResponseWriter, r *http.Request, sh *store.Share, l *store.Link, item string, size, n int64) (*booking, error) {
	ctx := r.Context()
	b := &booking{visit: s.visit(r, sh, l, item), limited: l.MaxDownloads != nil, n: n, began: time.Now()}
	_, b.outside = s.peer(r)
	good := b.visit.TicketItem(sh.Kind) // what the cookie is good for
	jar, path := "parcelyard_dl_"+item, "/"
	if good != item {
		// A folder has many files. Their cookies only go where they are needed.
		jar, path = "parcelyard_dl", strings.TrimSuffix(r.URL.Path, "/"+r.PathValue("name"))+"/"
	}
	cookie := s.cookieAt(r, jar, path)
	if b.limited {
		var err error
		if b.run, err = s.running.take(ctx, s.store, guestOf(r), cookie, good, n); err != nil {
			return nil, err
		}
		b.fresh = b.run == nil
	} else {
		_, known := s.unseal("download "+good, cookie)
		b.fresh = !known
	}
	if b.fresh {
		if wait := s.freshIP.Take(s.visitor(r)); wait > 0 {
			return nil, tooMany(wait)
		}
		ticket, err := s.store.StartDownload(ctx, b.visit, good, size, n, b.limited)
		if errors.Is(err, store.ErrExhausted) {
			return nil, errExhausted
		}
		if err != nil {
			return nil, err
		}
		if cookie = ticket; b.limited {
			b.run = s.running.add(cookie, guestOf(r), n)
		} else {
			cookie = s.seal("download "+good, "", unlockLife)
		}
		s.setCookieAt(w, r, jar, path, cookie, unlockLife)
	}
	b.ticket = cookie
	return b, nil
}

// settle books what was really sent. The visitor may be gone by now, the bytes count anyway.
func (s *Server) settle(ctx context.Context, b *booking, sent int64) {
	ctx = context.WithoutCancel(ctx)
	if b.limited {
		if err := s.store.SettleBytes(ctx, b.ticket, b.n, b.n-sent); err != nil {
			s.log.Error("statistics", "error", err)
		}
		s.running.remove(b.ticket, b.run)
	}
	if err := s.store.AddBytes(ctx, b.visit, sent); err != nil {
		s.log.Error("statistics", "error", err)
	}
	if took := time.Since(b.began); b.outside && sent >= 32<<20 && took > 0 {
		// The fastest download of late is close to what the line can do. A slow visitor says nothing about it, and a
		// small file only tells how fast the buffers on the way are.
		speed := int64(float64(sent) / took.Seconds())
		s.pace.Store(max(speed, s.pace.Load()*95/100))
	}
}

// Cookies for one path cannot have the __Host- prefix. They hold nothing but a sealed mark or a random ticket.
func pathCookie(r *http.Request, name string) string {
	if secure(r) {
		return "__Secure-" + name
	}
	return name
}

func (s *Server) setCookieAt(w http.ResponseWriter, r *http.Request, name, path, value string, life time.Duration) {
	if path == "/" {
		s.setCookie(w, r, name, value, life, http.SameSiteLaxMode)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: pathCookie(r, name), Value: value, Path: path, HttpOnly: true, Secure: secure(r), SameSite: http.SameSiteLaxMode, MaxAge: int(life.Seconds())})
}

func (s *Server) cookieAt(r *http.Request, name, path string) string {
	if path == "/" {
		return s.cookie(r, name)
	}
	c, err := r.Cookie(pathCookie(r, name))
	if err != nil {
		return ""
	}
	return c.Value
}
