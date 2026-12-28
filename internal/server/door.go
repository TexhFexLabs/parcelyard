package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// Door is where a request came in. Every door has a listener of its own, so nobody can pretend to come from elsewhere.
// Addresses and headers say nothing about that: what comes through a tunnel also has a private address at the end.
type Door int

const (
	HomeDoor    Door = iota // the own network, without https
	ProxyDoor               // a proxy of the owner, proves itself with a secret
	TunnelDoor              // our own cloudflared, on an address only this program can reach
	TailnetDoor             // devices in the owner's Tailscale network
	FunnelDoor              // everybody else, through Tailscale Funnel
)

const (
	proxyHeader  = "X-Parcelyard-Proxy"       // the secret
	deviceHeader = "X-Parcelyard-Device"      // SHA-256 of the client certificate, from Caddy and Cloudflare
	certHeader   = "X-Parcelyard-Device-Cert" // the whole certificate, from nginx
	traefikCert  = "X-Forwarded-Tls-Client-Cert"
)

type doorKey struct{}
type sourceKey struct{}

// Through marks the connections of a listener.
func Through(d Door) func(context.Context, net.Conn) context.Context {
	return func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ConnContext(ctx, c), doorKey{}, d)
	}
}

// From is Through for a door that knows the visitor's address without a header.
func From(ctx context.Context, c net.Conn, d Door, visitor netip.Addr) context.Context {
	return context.WithValue(Through(d)(ctx, c), sourceKey{}, visitor)
}

func doorOf(r *http.Request) Door {
	d, _ := r.Context().Value(doorKey{}).(Door)
	return d
}

// secure reports whether the visitor reaches us over https.
func secure(r *http.Request) bool { return doorOf(r) != HomeDoor }

// origin is the address the visitor sees, without a trailing slash. The name has been checked, see gate.
func origin(r *http.Request) string {
	if secure(r) {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// shareOrigin is where links lead. Without an address of its own it is wherever the owner is right now.
func (s *Server) shareOrigin(r *http.Request) string { return address(s.cfg.ShareURL, r) }

// adminOrigin is the same for links into the administration.
func (s *Server) adminOrigin(r *http.Request) string { return address(s.cfg.AdminURL, r) }

func address(u *url.URL, r *http.Request) string {
	if u == nil {
		return origin(r)
	}
	return u.Scheme + "://" + u.Host
}

func is(u *url.URL, r *http.Request) bool { return u != nil && strings.EqualFold(u.Host, r.Host) }

var (
	errNotHere  = &apiError{status: 404, Code: "not_here", Message: "The administration cannot be reached this way."}
	errWrongWay = &apiError{status: 403, Code: "wrong_way", Message: "This request did not come the way it should. If you run a proxy, use the template from the settings."}
	errHomeOnly = &apiError{status: 403, Code: "home_only", Message: "This port is only for your own network. For visitors there is another one, see the settings."}
)

// gate refuses what does not belong to a door at all, before anything else looks at the request.
func (s *Server) gate(r *http.Request) error {
	switch doorOf(r) {
	case HomeDoor:
		// Somebody has put a proxy or a tunnel in front of the wrong port, or opened it to the internet.
		for _, h := range []string{"CF-Connecting-IP", "CF-Ray", "X-Forwarded-For", "X-Forwarded-Host", "Forwarded", "X-Real-IP"} {
			if r.Header.Get(h) != "" {
				return errHomeOnly
			}
		}
		if ap, err := netip.ParseAddrPort(r.RemoteAddr); err != nil || !inside(ap.Addr().Unmap()) || !homeName(r.Host) {
			return errHomeOnly
		}
	case ProxyDoor:
		if s.cfg.ProxySecret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(proxyHeader)), []byte(s.cfg.ProxySecret)) != 1 {
			return errWrongWay
		}
		fallthrough
	default:
		if !is(s.cfg.ShareURL, r) && !is(s.cfg.AdminURL, r) && !is(s.cfg.DeviceURL, r) {
			return errWrongWay
		}
	}
	return nil
}

var shared = netip.MustParsePrefix("100.64.0.0/10") // Tailscale and the like

func inside(a netip.Addr) bool {
	return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || shared.Contains(a)
}

// homeName: an address, or a name that cannot be one on the internet. Foreign pages could otherwise point a name of
// theirs at our address and talk to us through the visitor's browser.
func homeName(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
	if a, err := netip.ParseAddr(host); err == nil {
		// A public address in the browser means: this port has been opened to the internet.
		return inside(a.Unmap())
	}
	if !strings.Contains(host, ".") {
		return host != ""
	}
	for _, end := range []string{".local", ".lan", ".home", ".internal", ".home.arpa", ".fritz.box", ".localhost", ".localdomain", ".ts.net"} {
		if strings.HasSuffix(host, end) {
			return true
		}
	}
	return false
}

// mayAdmin says whether the administration can be reached the way this request came. Signing in comes after that.
func (s *Server) mayAdmin(r *http.Request) error {
	switch doorOf(r) {
	case HomeDoor:
		if s.cfg.HomeClosed {
			return errNotHere
		}
		return nil
	case TailnetDoor:
		return nil
	case ProxyDoor, TunnelDoor:
		if !is(s.cfg.AdminURL, r) {
			return errNotHere
		}
		if s.cfg.Guard == settings.Nothing {
			return nil
		}
		if s.cfg.Guard == settings.Devices {
			d, err := s.deviceAt(r)
			if err != nil {
				return err
			}
			if d != nil {
				return nil
			}
			return errCertificate
		}
	}
	return errNotHere
}

// mayShare says whether shares can be opened the way this request came.
func (s *Server) mayShare(r *http.Request) error {
	switch s.cfg.Sharing {
	case settings.Off:
		return errNotFound
	case settings.Private:
		if s.mayAdmin(r) != nil {
			return errNotFound
		}
	}
	return nil
}

// deviceAt returns the approved device whose certificate came along, or nil. The proxy has checked that the device has
// the key to it and takes these headers away from everybody else.
func (s *Server) deviceAt(r *http.Request) (*store.Device, error) {
	if d := doorOf(r); d != ProxyDoor && d != TunnelDoor {
		return nil, nil
	}
	print := strings.ToLower(strings.ReplaceAll(r.Header.Get(deviceHeader), ":", ""))
	if doorOf(r) == ProxyDoor {
		for _, h := range []string{certHeader, traefikCert} {
			if raw := r.Header.Get(h); raw != "" {
				print = printOf(raw)
			}
		}
	}
	if len(print) != 64 {
		return nil, nil
	}
	d, err := s.store.DeviceByPrint(r.Context(), print)
	if errors.Is(err, store.ErrNotFound) || err == nil && d.BlockedAt != nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.arrived(r.Context(), d)
	return d, nil
}

// printOf reads a certificate the way nginx (PEM, escaped) or Traefik (Base64 without the frame) sends it.
func printOf(raw string) string {
	raw, _, _ = strings.Cut(raw, ",") // only the first one is that of the device
	if text, err := url.PathUnescape(raw); err == nil {
		raw = text
	}
	var der []byte
	if b, _ := pem.Decode([]byte(raw)); b != nil {
		der = b.Bytes
	} else if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw)); err == nil {
		der = b
	}
	if _, err := x509.ParseCertificate(der); err != nil {
		return ""
	}
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// closed says why somebody does not get in, as a page for people and as JSON for programs.
func (s *Server) closed(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if !errors.As(err, &ae) || strings.HasPrefix(r.URL.Path, "/api/") {
		s.fail(w, r, err)
		return
	}
	german := map[string]string{
		"not_here":    "Die Verwaltung ist auf diesem Weg nicht erreichbar.",
		"wrong_way":   "Diese Anfrage kam nicht auf dem vorgesehenen Weg an. Bei einem eigenen Proxy hilft die Vorlage aus den Einstellungen.",
		"home_only":   "Dieser Anschluss ist nur für dein eigenes Netz. Für Besucher gibt es einen anderen, siehe Einstellungen.",
		"certificate": "Dieses Gerät ist nicht freigegeben. Hast du das Zertifikat gerade installiert, dann schließe den Browser ganz und öffne ihn neu. Wähle bei der Frage das Zertifikat, das mit „parcelyard-“ beginnt.",
	}[ae.Code]
	english := ae.Message
	if ae.Code == "certificate" {
		english = "This device is not approved. If you have just installed the certificate, quit the browser completely and open it again. When asked, choose the certificate that starts with “parcelyard-”."
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'sha256-"+plainStyleSum+"'; frame-ancestors 'none'")
	w.WriteHeader(ae.status)
	w.Write([]byte(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Parcelyard</title><style>` + plainStyle +
		`</style><main><h1>Parcelyard</h1><p>` + english + `</p><p lang="de">` + german + `</p></main></html>`))
}

const plainStyle = `:root{color-scheme:light dark}body{margin:0;display:grid;place-items:center;min-height:100vh;background:light-dark(#f2eee5,#101113);color:light-dark(#17150f,#e4e2dc);font:16px/1.6 system-ui,sans-serif}main{max-width:32rem;padding:2rem}h1{font:700 1.3rem ui-monospace,Menlo,monospace}p[lang=de]{opacity:.75}`

var plainStyleSum = func() string {
	sum := sha256.Sum256([]byte(plainStyle))
	return base64.StdEncoding.EncodeToString(sum[:])
}()
