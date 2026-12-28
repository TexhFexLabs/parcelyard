package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

func TestChangingTheConnection(t *testing.T) {
	t.Parallel()
	var stops atomic.Int32
	r := newRig(t, func(_ *config.Config, o *Options) { o.Stop = func() { stops.Add(1) } })
	a := r.admin()
	put := func(want int, in map[string]any) {
		t.Helper()
		a.want(want, "PUT", "/api/admin/connection", in, nil)
	}
	proxy := func(change map[string]any) map[string]any {
		in := map[string]any{"way": "proxy", "proxyKind": "caddy", "shareHost": " HTTPS://Files.Example.org/ ", "adminHost": adminName, "guard": "devices", "sharing": "link", "done": true}
		for k, v := range change {
			in[k] = v
		}
		return in
	}
	for name, in := range map[string]map[string]any{
		"unknown way":       proxy(map[string]any{"way": "pigeon"}),
		"one name for both": proxy(map[string]any{"adminHost": shareName}),
		"no proxy":          proxy(map[string]any{"proxyKind": ""}),
		"no name":           proxy(map[string]any{"shareHost": ""}),
		"strange name":      proxy(map[string]any{"shareHost": `a.example.org" or true`}),
		"cloudflare":        {"way": "cloudflare", "guard": "devices", "sharing": "link", "shareHost": shareName, "adminHost": adminName},
	} {
		res := a.request("PUT", "/api/admin/connection", strings.NewReader(toJSON(in)), map[string]string{"Content-Type": "application/json"})
		if res.Body.Close(); res.StatusCode != 400 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	put(409, proxy(map[string]any{"homeClosed": true})) // from home, that would lock the owner out
	if stops.Load() != 0 || r.srv.settings.Get().Way != settings.Home {
		t.Fatal("Something was changed after all")
	}
	put(202, proxy(nil)) // the first time without a password, it has just been chosen
	got := r.srv.settings.Get()
	if got.ShareHost != shareName || got.Proxy.Secret == "" || got.CA == nil || !got.Done {
		t.Fatalf("%+v", got)
	}
	r.eventually("restart", func() bool { return stops.Load() == 1 })
	put(403, proxy(map[string]any{"guard": "nothing"})) // now it needs the password
	put(202, proxy(map[string]any{"guard": "nothing", "password": testPassword}))
	if again := r.srv.settings.Get(); again.Proxy.Secret != got.Proxy.Secret || again.CA.Cert != got.CA.Cert || again.Guard != settings.Nothing {
		t.Error("The secret of the proxy has to stay, or its configuration no longer fits")
	}
	var v connectionView
	a.want(200, "GET", "/api/admin/connection", nil, &v)
	if v.Way != settings.Proxy || !v.AtHome || !v.Done {
		t.Errorf("%+v", v)
	}
	if res, body := a.get("/api/admin/connection", nil); res.StatusCode != 200 || strings.Contains(string(body), got.Proxy.Secret) || strings.Contains(string(body), "PRIVATE") {
		t.Error("A secret is in the answer")
	}
	var text struct{ Text string }
	a.want(200, "GET", "/api/admin/connection/template/caddy?target=evil%22%7D", nil, &text)
	if !strings.Contains(text.Text, "reverse_proxy 127.0.0.1:8081") {
		t.Error(text.Text)
	}
}

func TestR2FromTheSettings(t *testing.T) {
	t.Parallel()
	b := &bucket{objects: map[string][]byte{"mine.txt": []byte("x")}, parts: map[string]map[string][]byte{}}
	ts := httptest.NewTLSServer(b)
	t.Cleanup(ts.Close)
	var stops atomic.Int32
	r := newRig(t, func(_ *config.Config, o *Options) {
		o.Stop, o.R2Transport = func() { stops.Add(1) }, ts.Client().Transport
	})
	a := r.admin()
	in := map[string]any{"endpoint": ts.URL + "/", "bucket": "bucket", "keyId": "wrong", "secret": "secret", "maxGB": 9, "minMB": 50}
	a.want(422, "PUT", "/api/admin/r2", in, nil)
	in["keyId"] = "key-id"
	a.want(202, "PUT", "/api/admin/r2", in, nil)
	if got := r.srv.settings.Get().R2; got == nil || got.Secret != "secret" || len(b.objects) != 1 {
		t.Fatalf("%+v %v", got, b.objects)
	}
	in["secret"], in["maxGB"] = "", 5 // it is never shown, so it does not have to be entered again
	a.want(202, "PUT", "/api/admin/r2", in, nil)
	if got := r.srv.settings.Get().R2; got.Secret != "secret" || got.MaxGB != 5 {
		t.Errorf("%+v", got)
	}
	a.want(202, "DELETE", "/api/admin/r2", nil, nil)
	if r.srv.settings.Get().R2 != nil {
		t.Error("still there")
	}
	a.want(400, "PUT", "/api/admin/limits", map[string]any{"reserveGB": 0, "uploadDays": 3}, nil)
	a.want(202, "PUT", "/api/admin/limits", map[string]any{"reserveGB": 2, "uploadDays": 3}, nil)
	fixed := newRig(t, func(c *config.Config, _ *Options) { c.Fixed = []string{"r2"} })
	fixed.admin().want(409, "PUT", "/api/admin/r2", in, nil)
}

func TestHelloProvesWhoWeAre(t *testing.T) {
	t.Parallel()
	one, two := newRig(t, nil), newRig(t, nil)
	nonce := strings.Repeat("a", 26)
	var x, y, z struct{ Hello string }
	one.visitor().want(200, "GET", "/api/hello/"+nonce, nil, &x)
	one.visitor().want(200, "GET", "/api/hello/"+strings.Repeat("b", 26), nil, &y)
	two.visitor().want(200, "GET", "/api/hello/"+nonce, nil, &z)
	if x.Hello == "" || x.Hello == y.Hello || x.Hello == z.Hello {
		t.Error(x, y, z)
	}
}

func TestANewWayNeverLocksTheOwnerOut(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	r.srv.settings.Change(func(c *settings.Settings) error {
		*c = proxied(settings.Devices, settings.Link)
		c.HomeClosed, c.Proxy = true, settings.ProxyData{Kind: "caddy", Secret: "secret"}
		return nil
	})
	a := r.admin()
	for _, change := range []map[string]any{{"guard": "inside"}, {"adminHost": "other.example.org"}, {"way": "tailscale"}} {
		in := map[string]any{"way": "proxy", "proxyKind": "caddy", "shareHost": shareName, "adminHost": adminName, "guard": "devices", "sharing": "link", "done": true}
		for k, v := range change {
			in[k] = v
		}
		r.srv.settings.Change(func(c *settings.Settings) error {
			c.Way, c.Guard, c.AdminHost, c.HomeClosed, c.Done = settings.Proxy, settings.Devices, adminName, true, false
			return nil
		})
		a.want(202, "PUT", "/api/admin/connection", in, nil)
		if r.srv.settings.Get().HomeClosed {
			t.Errorf("%v: home is still closed", change)
		}
	}
	// While something is made at Cloudflare nothing may start the server anew.
	r.srv.job.begin("set-up")
	a.want(409, "PUT", "/api/admin/limits", map[string]any{"reserveGB": 2, "uploadDays": 3}, nil)
	a.want(409, "POST", "/api/admin/wipe", map[string]any{"mode": "reset", "confirm": r.srv.cfg.Name(), "password": testPassword}, nil)
}

type answers func(*http.Request) *http.Response

func (f answers) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestLookFromOutside(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	r.srv.cfg.DeviceURL, _ = url.Parse("https://" + shareName)
	r.srv.cfg.AdminURL, _ = url.Parse("https://" + adminName)
	a := r.admin()
	answer := func(status int, location, body string) *http.Response {
		h := http.Header{}
		if location != "" {
			h.Set("Location", location)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body))}
	}
	for name, c := range map[string]struct {
		f    answers
		want outsideView
	}{
		"as it should be": {func(q *http.Request) *http.Response {
			if q.Host == adminName {
				return answer(403, "", "")
			}
			return answer(200, "", `{"hello":"`+r.srv.sign("hello", path.Base(q.URL.Path))+`"}`)
		}, outsideView{"ok", "closed", ""}},
		"a redirect of the domain": {func(q *http.Request) *http.Response { return answer(301, "https://www.example.com/", "") }, outsideView{"redirect", "redirect", "www.example.com"}},
		"somebody else":            {func(q *http.Request) *http.Response { return answer(200, "", "<html>") }, outsideView{"other", "open", ""}},
	} {
		r.srv.outsideClient = &http.Client{Transport: c.f, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		var got outsideView
		if a.want(200, "POST", "/api/admin/connection/outside", nil, &got); got != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestOnlyTheCommandLineNeedsNoPassword(t *testing.T) {
	t.Parallel()
	r := newRig(t, behind(proxied(settings.Nothing, settings.Link)))
	r.srv.settings.Change(func(c *settings.Settings) error {
		c.Done, c.Guard, c.AdminHost = true, settings.Devices, adminName
		return nil
	})
	r.srv.cfg.Guard = settings.Devices
	ctx := context.Background()
	token, _, err := r.store.CreateSession(ctx)
	if err != nil {
		t.Fatal(err)
	}
	try := func(d Door, token string) int {
		req := httptest.NewRequest("POST", "http://localhost/api/admin/devices", strings.NewReader(`{"name":"x","kind":"mac"}`))
		if d == HomeDoor {
			req.RemoteAddr = "127.0.0.1:1"
		}
		req.Header.Set("X-Parcelyard", "1")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "parcelyard_session", Value: token})
		w := httptest.NewRecorder()
		r.srv.ServeHTTP(w, req.WithContext(Through(d)(ctx, nil)))
		return w.Code
	}
	if got := try(HomeDoor, token); got != 403 {
		t.Errorf("an ordinary session: %d", got)
	}
	r.store.SetSetting(ctx, LocalTool, store.Hash(token))
	if got := try(HomeDoor, token); got != 200 {
		t.Errorf("the command line: %d", got)
	}
	if got := try(ProxyDoor, token); got == 200 {
		t.Error("the command line comes from inside, never through the proxy")
	}
	other, _, _ := r.store.CreateSession(ctx)
	if got := try(HomeDoor, other); got != 403 {
		t.Errorf("another session at the same time: %d", got)
	}
	r.store.DeleteSession(ctx, token)
	if got := try(HomeDoor, token); got != 401 {
		t.Errorf("after the end of the session: %d", got)
	}
}

func toJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
