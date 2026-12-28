package server

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Whoever is not signed in gets little: small bodies, little time to send them, and a place in one of these rooms. The
// route alone decides which one, nothing in the request does. auth.Room explains who leaves when a room is full.
type rooms struct {
	pages     *auth.Room // answers that are ready at once
	pictures  *auth.Room // covers and previews; a page may ask for many together
	downloads *auth.Room
	unlock    *auth.Room // passwords of shares
	requests  *auth.Room // starting and ending uploads of strangers
	incoming  *auth.Room // the parts of these uploads
	admin     *auth.Room // signing in, and everything else below /api/admin without a session or key
	rest      *auth.Room // what no route knows: wrong methods, wrong paths, redirects
}

func newRooms() rooms {
	return rooms{
		pages: auth.NewRoom(64, 500), pictures: auth.NewRoom(100, 300), downloads: auth.NewRoom(8, 300),
		requests: auth.NewRoom(16, 300), incoming: auth.NewRoom(8, 100),
		unlock: auth.NewRoom(8, 500), admin: auth.NewRoom(8, 500), rest: auth.NewRoom(8, 200),
	}
}

const (
	readTime   = 10 * time.Second // to send a JSON body
	writeTime  = time.Minute      // to take a normal answer; files extend this while bytes flow
	smallBody  = 4 << 10
	passkeyMax = 64 << 10
	jsonMax    = 1 << 20 // signed in or with an API key
)

var errBusy = &apiError{status: 503, Code: "busy", Message: "The server is busy. Please try again in a moment.", Retry: 5}

// ServeHTTP sets the headers and time limits that hold for every answer.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if secure(r) {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
	ctl := http.NewResponseController(w)
	if r.ContentLength > 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		// A length of -1 is let through: proxies may announce an empty body that way.
		h.Set("Connection", "close")
		ctl.SetReadDeadline(time.Now())
		s.fail(w, r, bad("This request must not have a body."))
		return
	}
	ctl.SetWriteDeadline(time.Now().Add(writeTime))
	if r.ContentLength != 0 {
		// Holds until the body has been read, also if nobody reads it. See bodyDone.
		ctl.SetReadDeadline(time.Now().Add(readTime))
	}
	defer func() {
		if v := recover(); v != nil {
			if v == http.ErrAbortHandler {
				panic(v)
			}
			s.log.Error("crash in a request", "route", r.Pattern, "error", v)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
	}()
	if err := s.gate(r); err != nil && r.Method+r.URL.Path != "GET/healthz" {
		s.elsewhere(w, r, func() { s.closed(w, r, err) })
		return
	}
	if doorOf(r) == TunnelDoor && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "http") {
		s.elsewhere(w, r, func() {
			h.Set("Connection", "close")
			http.Redirect(w, r, origin(r)+r.URL.RequestURI(), http.StatusPermanentRedirect)
		})
		return
	}
	// Our routes find a room by themselves. Everything the mux answers on its own goes into the last one.
	if to, _ := s.mux.Handler(r); !isRoute(to) {
		s.elsewhere(w, r, func() { s.mux.ServeHTTP(w, r) })
		return
	}
	s.mux.ServeHTTP(w, r)
}

// route marks the handlers that take care of their room.
type route func(http.ResponseWriter, *http.Request)

func (f route) ServeHTTP(w http.ResponseWriter, r *http.Request) { f(w, r) }

func isRoute(h http.Handler) bool {
	_, yes := h.(route)
	return yes
}

func (s *Server) elsewhere(w http.ResponseWriter, r *http.Request, answer func()) {
	if _, guest := s.enter(w, r, s.rooms.rest); guest != nil {
		defer guest.Leave()
		answer()
		if r.ContentLength != 0 { // nobody wants the body, do not wait for it
			http.NewResponseController(w).SetReadDeadline(time.Now())
		}
	}
}

// bodyDone lifts the read limit once the whole body is here. Otherwise it would cancel the request while we still
// work on the answer.
func bodyDone(w http.ResponseWriter, r *http.Request) {
	ctl := http.NewResponseController(w)
	guestOf(r).Stay(func() {
		ctl.SetReadDeadline(time.Time{})
		ctl.SetWriteDeadline(time.Now().Add(writeTime))
	})
}

type guestContext struct{}

// guestOf returns nil for the owner and for API keys.
func guestOf(r *http.Request) *auth.Guest {
	g, _ := r.Context().Value(guestContext{}).(*auth.Guest)
	return g
}

// refuse turns a request away without waiting for the rest of its body.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Connection", "close")
	http.NewResponseController(w).SetReadDeadline(time.Now())
	s.fail(w, r, errBusy)
}

// enter finds a place in the room. It answers by itself and returns nil if there is none.
func (s *Server) enter(w http.ResponseWriter, r *http.Request, room *auth.Room) (*http.Request, *auth.Guest) {
	ctx, cancel := context.WithCancel(r.Context())
	ctl := http.NewResponseController(w)
	visitor := s.visitor(r)
	guest := room.Enter(ctx, visitor, s.neighbours(visitor), func() {
		cancel()
		ctl.SetReadDeadline(time.Now())
		ctl.SetWriteDeadline(time.Now())
	})
	if guest == nil {
		cancel()
		s.refuse(w, r)
		return r, nil
	}
	context.AfterFunc(r.Context(), cancel)
	return r.WithContext(context.WithValue(ctx, guestContext{}, guest)), guest
}

// peer is the address at the other end of the connection, and whether it is a proxy we trust.
func (s *Server) peer(r *http.Request) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr := ap.Addr().Unmap()
	d := doorOf(r)
	return addr, d == ProxyDoor || d == TunnelDoor
}

// visitor returns a key for limiting. It is only held in memory. The address Cloudflare reports counts only if the
// request came through a proxy we trust, otherwise anyone could make one up.
func (s *Server) visitor(r *http.Request) string {
	addr, trusted := s.peer(r)
	if trusted {
		name := "X-Real-IP" // the templates for proxies set it
		if doorOf(r) == TunnelDoor {
			name = "CF-Connecting-IP"
		}
		if real, err := netip.ParseAddr(r.Header.Get(name)); err == nil {
			addr = real.Unmap()
		}
	} else if real, known := r.Context().Value(sourceKey{}).(netip.Addr); known {
		addr = real.Unmap()
	}
	if addr.Is6() { // one household usually has a whole /64
		p, _ := addr.WithZone("").Prefix(64)
		return p.String()
	}
	return addr.String()
}

// neighbours is the wider network of a visitor. One customer often has a whole /56 or /48 of IPv6, or some addresses
// side by side.
func (s *Server) neighbours(visitor string) string {
	addr, err := netip.ParseAddr(visitor)
	bits := 24
	if err != nil {
		p, err := netip.ParsePrefix(visitor)
		if err != nil {
			return visitor
		}
		addr, bits = p.Addr(), 48
	}
	p, _ := addr.Prefix(bits)
	return p.String()
}

type keyContext struct{}

// uploadKeyOf returns the key if the request was made with one that may only upload. Its reach is limited to what it
// brought itself and to the shares chosen for it.
func uploadKeyOf(r *http.Request) *store.APIKey {
	k, _ := r.Context().Value(keyContext{}).(*store.APIKey)
	return k
}

func keyID(r *http.Request) string {
	if k := uploadKeyOf(r); k != nil {
		return k.ID
	}
	return ""
}

// mine reports whether the request may touch something that was brought by the given key.
func mine(r *http.Request, maker *string) bool {
	k := uploadKeyOf(r)
	return k == nil || maker != nil && *maker == k.ID
}

func mayPublish(r *http.Request, share string) bool {
	k := uploadKeyOf(r)
	if k == nil {
		return true
	}
	for _, s := range k.Shares {
		if s.ID == share {
			return true
		}
	}
	return false
}

func withKey(r *http.Request, k *store.APIKey) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), keyContext{}, k))
}
