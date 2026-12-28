package server

import (
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/cloudflare/fake"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

func TestCloudflareFromTheAssistant(t *testing.T) {
	t.Parallel()
	cloud := fake.New()
	ts := httptest.NewServer(cloud)
	t.Cleanup(ts.Close)
	var stops atomic.Int32
	r := newRig(t, func(_ *config.Config, o *Options) { o.Stop = func() { stops.Add(1) } })
	r.srv.cloudBase = ts.URL
	a := r.admin()
	before := cloud.State()
	wish := map[string]any{"token": "good", "zone": "example.org", "shareHost": shareName, "adminHost": adminName, "guard": "devices", "sharing": "link", "http3Off": true, "done": true}
	with := func(k string, v any) map[string]any {
		out := map[string]any{}
		for x, y := range wish {
			out[x] = y
		}
		out[k] = v
		return out
	}
	a.want(422, "POST", "/api/admin/cloudflare/zones", map[string]any{"token": "bad"}, nil)
	a.want(400, "POST", "/api/admin/cloudflare/look", with("shareHost", "deep.files.example.org"), nil)
	a.want(400, "POST", "/api/admin/cloudflare/look", with("shareHost", "files.example.com"), nil)
	a.want(400, "POST", "/api/admin/cloudflare/look", with("adminHost", ""), nil)
	a.want(409, "POST", "/api/admin/cloudflare/apply", with("shareHost", "www.example.org"), nil)

	wait := func(state string) (v cloudView) {
		t.Helper()
		r.eventually(state, func() bool {
			a.want(200, "GET", "/api/admin/cloudflare", nil, &v)
			return v.State == state
		})
		return v
	}
	cloud.Lock()
	cloud.FailOn = "POST dns_records"
	cloud.Unlock()
	a.want(202, "POST", "/api/admin/cloudflare/apply", wish, nil)
	if v := wait("failed"); v.Error == "" || strings.Contains(v.Error, "good") {
		t.Errorf("%+v", v)
	}
	if cloud.State() != before || r.srv.settings.Get().Way != settings.Home || r.srv.settings.Get().Done || stops.Load() != 0 {
		t.Fatal("Something of the failed attempt is left")
	}
	cloud.Lock()
	cloud.FailOn = ""
	cloud.Unlock()

	a.want(202, "POST", "/api/admin/cloudflare/apply", wish, nil)
	wait("done")
	got := r.srv.settings.Get()
	if got.Way != settings.Cloudflare || got.Cloudflare.TunnelToken == "" || len(got.Stock) != 10 || !got.Done {
		t.Fatalf("%+v", got)
	}
	r.eventually("restart", func() bool { return stops.Load() == 1 })
	if res, body := a.get("/api/admin/connection", nil); res.StatusCode != 200 || strings.Contains(string(body), got.Cloudflare.TunnelToken) || strings.Contains(string(body), "PRIVATE") {
		t.Error("A secret is in the answer")
	}
	// What is there has to go first, and only the owner may do that.
	wish["password"] = testPassword
	a.want(409, "POST", "/api/admin/cloudflare/apply", wish, nil)
	a.want(403, "POST", "/api/admin/cloudflare/remove", map[string]any{"token": "good", "password": "wrong"}, nil)
	// A token that may not do everything touches nothing, and the answer says what it lacks.
	full := cloud.State()
	cloud.Lock()
	cloud.Forbid = []string{"cfd_tunnel", "settings/http3"}
	cloud.Unlock()
	var no struct{ Error, Message string }
	a.want(422, "POST", "/api/admin/cloudflare/remove", map[string]any{"token": "good", "password": testPassword}, &no)
	if no.Error != "cloud_rights" || no.Message != "Account, Cloudflare Tunnel, Edit; Zone, Zone Settings, Edit" || cloud.State() != full || r.srv.settings.Get().Way != settings.Cloudflare {
		t.Errorf("%+v", no)
	}
	cloud.Lock()
	cloud.Forbid = nil
	cloud.Unlock()
	a.want(202, "POST", "/api/admin/cloudflare/remove", map[string]any{"token": "good", "password": testPassword}, nil)
	wait("done")
	if got := r.srv.settings.Get(); cloud.State() != before || got.Cloudflare != nil || got.Way != settings.Home || len(got.Stock) != 0 {
		t.Errorf("%+v\n%s", got, cloud.State())
	}
}
