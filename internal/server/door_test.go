package server

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

const (
	shareName = "files.example.org"
	adminName = "files-admin.example.org"
)

// behind sets a rig up for one of the ways, the way config.Apply does it.
func behind(s settings.Settings) func(*config.Config, *Options) {
	return func(c *config.Config, o *Options) {
		if s.Way == settings.Proxy {
			s.Proxy = settings.ProxyData{Kind: "caddy", Secret: "secret"}
			if s.Guard == settings.Devices && s.CA == nil {
				s.CA, _ = devicecert.NewCA()
			}
		}
		if err := o.Settings.Change(func(x *settings.Settings) error { *x = s; return nil }); err != nil {
			panic(err)
		}
		c.Apply(o.Settings.Get())
	}
}

func proxied(guard, sharing string) settings.Settings {
	return settings.Settings{Way: settings.Proxy, ShareHost: shareName, AdminHost: adminName, Guard: guard, Sharing: sharing}
}

// calls asks for a path directly, through a door of our choice.
func (r *rig) calls(d Door, host, path, remote string, header map[string]string) (int, string) {
	req := httptest.NewRequest("GET", path, nil)
	req = req.WithContext(Through(d)(req.Context(), nil))
	req.Host, req.RemoteAddr = host, remote
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.srv.ServeHTTP(w, req)
	body, _ := io.ReadAll(w.Body)
	return w.Code, string(body)
}

// device adds one and returns the headers a proxy would send for it.
func (r *rig) device(name string) (*store.Device, settings.Pair, map[string]string) {
	r.t.Helper()
	pair, err := devicecert.Issue(r.srv.settings.Get().CA, name)
	if err != nil {
		r.t.Fatal(err)
	}
	print, err := devicecert.Print(pair.Cert)
	if err != nil {
		r.t.Fatal(err)
	}
	d := &store.Device{Name: name, Kind: "mac", Fingerprint: print}
	if err := r.store.AddDevice(context.Background(), d); err != nil {
		r.t.Fatal(err)
	}
	return d, pair, map[string]string{proxyHeader: "secret", deviceHeader: print}
}

func TestTheDoorForHome(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	const lan, path = "192.168.1.20:5000", "/api/admin/status"
	for _, c := range []struct {
		host, remote string
		header       map[string]string
		want         int
	}{
		{"192.168.1.20:8080", lan, nil, 200},
		{"localhost:8080", "127.0.0.1:1", nil, 200},
		{"nas:8080", lan, nil, 200},
		{"nas.fritz.box", lan, nil, 200},
		{"[fd00::1]:8080", "[fd00::2]:1", nil, 200},
		{"192.168.1.20:8080", "100.101.1.2:1", nil, 200},                                   // over Tailscale of the machine itself
		{"192.168.1.20:8080", "203.0.113.5:1", nil, 403},                                   // from the internet
		{"files.example.org", lan, nil, 403},                                               // a name on the internet
		{"192.168.1.20.nip.io", lan, nil, 403},                                             // that points at us
		{"localhost:8080", "172.17.0.1:1", map[string]string{"X-Forwarded-For": "1"}, 403}, // a proxy at the wrong port
		{"localhost:8080", "172.17.0.1:1", map[string]string{"CF-Connecting-IP": "1"}, 403},
		{"localhost:8080", "172.17.0.1:1", map[string]string{"X-Real-IP": "1"}, 403},
	} {
		if got, _ := r.calls(HomeDoor, c.host, path, c.remote, c.header); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	if code, _ := r.calls(HomeDoor, "files.example.org", "/healthz", "203.0.113.5:1", nil); code != 200 {
		t.Error("health", code)
	}
}

func TestWhoReachesTheAdministration(t *testing.T) {
	t.Parallel()
	const lan, far = "192.168.1.20:5000", "172.30.0.9:1"
	secret := map[string]string{proxyHeader: "secret"}
	for _, c := range []struct {
		name  string
		s     settings.Settings
		door  Door
		host  string
		share int // for the start page
		admin int
	}{
		{"home", settings.Default(), HomeDoor, "localhost", 200, 200},
		{"devices, share name", proxied(settings.Devices, settings.Link), ProxyDoor, shareName, 200, 404},
		{"devices, admin name, no certificate", proxied(settings.Devices, settings.Link), ProxyDoor, adminName, 200, 403},
		{"devices, home stays open", proxied(settings.Devices, settings.Link), HomeDoor, "localhost", 200, 200},
		{"inside", proxied(settings.Inside, settings.Link), ProxyDoor, shareName, 200, 404},
		{"inside, admin name is unknown", proxied(settings.Inside, settings.Link), ProxyDoor, adminName, 403, 403},
		{"nothing", proxied(settings.Nothing, settings.Link), ProxyDoor, adminName, 200, 200},
		{"nothing, other name", proxied(settings.Nothing, settings.Link), ProxyDoor, shareName, 200, 404},
		{"tailnet", settings.Settings{Way: settings.Tailscale, ShareHost: shareName, AdminHost: shareName, Guard: settings.Devices, Sharing: settings.Link}, TailnetDoor, shareName, 200, 200},
		{"funnel", settings.Settings{Way: settings.Tailscale, ShareHost: shareName, AdminHost: shareName, Guard: settings.Devices, Sharing: settings.Link}, FunnelDoor, shareName, 200, 404},
		{"foreign name", proxied(settings.Nothing, settings.Link), ProxyDoor, "evil.example.org", 403, 403},
	} {
		r := newRig(t, behind(c.s))
		remote, header := far, secret
		if c.door == HomeDoor {
			remote, header = lan, nil
		}
		if got, _ := r.calls(c.door, c.host, "/", remote, header); got != c.share {
			t.Errorf("%s: / gives %d", c.name, got)
		}
		for _, path := range []string{"/api/admin/status", "/admin", "/admin/files", "/admin/setup"} {
			if got, body := r.calls(c.door, c.host, path, remote, header); got != c.admin {
				t.Errorf("%s: %s gives %d %.80s", c.name, path, got, body)
			}
		}
	}
	// The door for home can be closed.
	s := proxied(settings.Devices, settings.Link)
	s.HomeClosed = true
	r := newRig(t, behind(s))
	if got, _ := r.calls(HomeDoor, "localhost", "/api/admin/status", lan, nil); got != 404 {
		t.Errorf("closed at home: %d", got)
	}
	// Whoever goes around the proxy does not know its secret.
	for _, h := range []map[string]string{nil, {proxyHeader: ""}, {proxyHeader: "wrong"}} {
		if got, _ := r.calls(ProxyDoor, shareName, "/", far, h); got != 403 {
			t.Errorf("%v: %d", h, got)
		}
	}
}

func TestDevices(t *testing.T) {
	t.Parallel()
	r := newRig(t, behind(proxied(settings.Devices, settings.Link)))
	d, pair, good := r.device("Laptop")
	const far, path = "172.30.0.9:1", "/api/admin/status"
	try := func(name string, want int, host string, h map[string]string) {
		t.Helper()
		if got, _ := r.calls(ProxyDoor, host, path, far, h); got != want {
			t.Errorf("%s: %d instead of %d", name, got, want)
		}
	}
	b, _ := pem.Decode([]byte(pair.Cert))
	flat := base64.StdEncoding.EncodeToString(b.Bytes)
	try("Caddy", 200, adminName, good)
	try("nginx", 200, adminName, map[string]string{proxyHeader: "secret", certHeader: url.PathEscape(pair.Cert)})
	try("Traefik", 200, adminName, map[string]string{proxyHeader: "secret", traefikCert: flat})
	try("wrong name", 404, shareName, good)
	try("nonsense", 403, adminName, map[string]string{proxyHeader: "secret", deviceHeader: strings.Repeat("0", 64)})
	try("no certificate", 403, adminName, map[string]string{proxyHeader: "secret", certHeader: "nonsense"})
	try("without the secret of the proxy", 403, adminName, map[string]string{deviceHeader: good[deviceHeader]})
	// A certificate of the same authority that is on no list, as from another service with the same Cloudflare account.
	other, _ := devicecert.Issue(r.srv.settings.Get().CA, "Other")
	print, _ := devicecert.Print(other.Cert)
	try("not on the list", 403, adminName, map[string]string{proxyHeader: "secret", deviceHeader: print})
	if now, _ := r.store.Device(context.Background(), d.ID); now.SetUpAt == nil || now.Seen == "" {
		t.Errorf("%+v", now)
	}
	if err := r.store.BlockDevice(context.Background(), d.ID); err != nil {
		t.Fatal(err)
	}
	try("blocked", 403, adminName, good)
	// The tunnel only believes what the rule at Cloudflare sets.
	cloud := newRig(t, behind(settings.Settings{Way: settings.Cloudflare, ShareHost: shareName, AdminHost: adminName, Guard: settings.Devices, Sharing: settings.Link}))
	if err := cloud.store.AddDevice(context.Background(), &store.Device{Name: "x", Kind: "mac", Fingerprint: print}); err != nil {
		t.Fatal(err)
	}
	if got, _ := cloud.calls(TunnelDoor, adminName, path, far, map[string]string{deviceHeader: strings.ToUpper(print)}); got != 200 {
		t.Errorf("Tunnel: %d", got)
	}
	if got, _ := cloud.calls(TunnelDoor, adminName, path, far, map[string]string{certHeader: url.PathEscape(other.Cert), traefikCert: flat}); got != 403 {
		t.Errorf("tunnel with foreign details: %d", got)
	}
	if got, _ := cloud.calls(HomeDoor, "localhost", path, "192.168.1.5:1", map[string]string{deviceHeader: print}); got != 200 {
		t.Errorf("at home: %d", got)
	}
}

func TestWhoOpensShares(t *testing.T) {
	t.Parallel()
	const lan, far = "192.168.1.20:5000", "172.30.0.9:1"
	secret := map[string]string{proxyHeader: "secret"}
	for _, c := range []struct {
		sharing                   string
		share, admin, home, card  int
		create, withPassword, req int
	}{
		{settings.Link, 200, 200, 200, 200, 200, 200, 200},
		{settings.Password, 403, 403, 403, 403, 400, 200, 400},
		{settings.Private, 404, 200, 200, 404, 200, 200, 200},
		{settings.Off, 404, 404, 404, 404, 409, 409, 409},
	} {
		r := newRig(t, behind(proxied(settings.Devices, c.sharing)))
		_, _, good := r.device("Laptop")
		// A share from before the setting was changed.
		r.cfg.Sharing = settings.Link
		home := r.home()
		sh := home.share("Vintage", nil, home.upload("a.txt", []byte("a")))
		r.cfg.Sharing = c.sharing
		path := "/api/share/" + sh.Slug
		check := func(where string, want int, d Door, host, remote string, h map[string]string) {
			t.Helper()
			if got, body := r.calls(d, host, path, remote, h); got != want {
				t.Errorf("%s, %s: %d instead of %d %.80s", c.sharing, where, got, want, body)
			}
		}
		check("strangers", c.share, ProxyDoor, shareName, far, secret)
		check("own device", c.admin, ProxyDoor, adminName, far, good)
		check("at home", c.home, HomeDoor, "localhost", lan, nil)
		if got, _ := r.calls(ProxyDoor, shareName, path+"/card", far, secret); got != c.card {
			t.Errorf("%s: thumbnail %d", c.sharing, got)
		}
		if c.sharing != settings.Link {
			if _, body := r.calls(ProxyDoor, shareName, "/s/"+sh.Slug, far, secret); strings.Contains(body, "Vintage") {
				t.Errorf("%s: the page holds the name of the share", c.sharing)
			}
		}
		file := map[string]any{"files": []any{map[string]any{"fileId": home.upload("b.txt", []byte("b"))}}}
		home.want(c.create, "POST", "/api/admin/shares", map[string]any{"name": "New", "version": file}, nil)
		home.want(c.withPassword, "POST", "/api/admin/shares", map[string]any{"name": "New with", "password": "open sesame ö", "version": file}, nil)
		r.cfg.NoRequests = true
		if c.sharing == settings.Link {
			home.want(409, "POST", "/api/admin/shares", map[string]any{"name": "Request", "kind": "request"}, nil)
		}
	}
}

// home is the owner at home, whatever door the rig is for.
func (r *rig) home() *visitor {
	r.t.Helper()
	ts := httptest.NewUnstartedServer(r.srv)
	ts.Config.ConnContext = Through(HomeDoor)
	ts.Start()
	r.t.Cleanup(ts.Close)
	old := r.http
	v := &visitor{rig: &rig{t: r.t, srv: r.srv, http: ts, store: r.store, cfg: r.cfg}, header: http.Header{}, client: r.visitor().client}
	_ = old
	code, err := NewSetupCode(context.Background(), r.store)
	if err != nil {
		r.t.Fatal(err)
	}
	v.want(204, "POST", "/api/admin/setup", map[string]any{"code": code, "password": testPassword}, nil)
	return v
}

func TestOnlyWhereThereIsAWayIsThereALink(t *testing.T) {
	t.Parallel()
	r := newRig(t, behind(proxied(settings.Devices, settings.Link)))
	for name, want := range map[string]struct {
		d    Door
		host string
		link bool
	}{"shares": {ProxyDoor, shareName, false}, "administration without a device": {ProxyDoor, adminName, false}, "home": {HomeDoor, "192.168.1.2:8080", true}} {
		req := httptest.NewRequest("GET", "http://"+want.host+"/api/status", nil)
		req.RemoteAddr = "192.168.1.9:1"
		if want.d == ProxyDoor {
			req.Header.Set(proxyHeader, r.srv.cfg.ProxySecret)
		}
		w := httptest.NewRecorder()
		r.srv.ServeHTTP(w, req.WithContext(Through(want.d)(context.Background(), nil)))
		if got := strings.Contains(w.Body.String(), `"manage":true`); w.Code != 200 || got != want.link {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestPublicAddressIsNotHome(t *testing.T) {
	for host, want := range map[string]bool{"192.168.1.2:8080": true, "localhost:8080": true, "[fd00::1]:8080": true, "100.101.102.103:8080": true, "nas.local": true, "203.0.113.5:8080": false, "[2001:db8::1]:8080": false, "files.example.org": false} {
		if homeName(host) != want {
			t.Error(host)
		}
	}
}
