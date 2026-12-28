package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/update"
)

func TestUpdatesFromTheSettings(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *config.Config, o *Options) { c.Updates, o.Version = settings.UpdatesAsk, "0.1.0" })
	a := r.admin()
	var v updateView
	if a.want(200, "GET", "/api/admin/update", nil, &v); v.Version != "0.1.0" || v.Mode != "ask" || v.SelfBuilt || v.Available != nil {
		t.Errorf("%+v", v)
	}
	a.want(409, "POST", "/api/admin/update/install", nil, nil)
	a.want(400, "PUT", "/api/admin/update", obj{"mode": "yes"}, nil)
	if a.want(200, "PUT", "/api/admin/update", obj{"mode": "auto"}, &v); v.Mode != "auto" || r.srv.settings.Get().Updates != "auto" {
		t.Errorf("%+v", v)
	}
	// A failed look says so, and changes nothing.
	r.srv.updates.source = update.Source{Base: "http://127.0.0.1:1", Client: &http.Client{}}
	if a.want(200, "POST", "/api/admin/update/check", nil, &v); v.Problem != "offline" || v.State != "" || v.CheckedAt != 0 {
		t.Errorf("%+v", v)
	}
	if r.srv.ripe() {
		t.Error("there is nothing to install")
	}
	set := func(rel *update.Release) {
		r.srv.updates.mu.Lock()
		r.srv.updates.release, r.srv.updates.problem = rel, ""
		r.srv.updates.mu.Unlock()
	}
	set(&update.Release{Version: "0.2.0", Notes: map[string][]string{"en": {"x"}}, Files: []update.File{{Name: "secret-place"}}})
	if res, body := a.get("/api/admin/update", nil); res.StatusCode != 200 || strings.Contains(string(body), "secret-place") || !strings.Contains(string(body), "0.2.0") {
		t.Error(string(body))
	}
	if !r.srv.ripe() || !r.srv.quiet() {
		t.Error("it could be installed")
	}
	set(&update.Release{Version: "0.3.0", Image: "0.2.0"})
	a.want(409, "POST", "/api/admin/update/install", nil, nil)
	if r.srv.ripe() {
		t.Error("an automatic update cannot replace the image")
	}

	fixed := newRig(t, func(c *config.Config, o *Options) { c.Updates, c.Fixed, o.Version = "off", []string{"updates"}, "dev" })
	f := fixed.admin()
	f.want(409, "PUT", "/api/admin/update", obj{"mode": "auto"}, nil)
	if f.want(200, "GET", "/api/admin/update", nil, &v); !v.Fixed || !v.SelfBuilt || v.Mode != "off" {
		t.Errorf("%+v", v)
	}
}
