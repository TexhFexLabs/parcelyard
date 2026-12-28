package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

const testPassword = "ein langes Testpasswort"

type rig struct {
	t      *testing.T
	srv    *Server
	http   *httptest.Server
	store  *store.Store
	cfg    *config.Config
	cancel context.CancelFunc
	r2     *http.Client // trusts the stand-in for R2
}

// visitor is a browser: it keeps cookies, or carries an API key.
type visitor struct {
	rig    *rig
	client *http.Client
	key    string
	header http.Header
	host   string // the name it calls, otherwise localhost
}

func newRig(t *testing.T, change func(*config.Config, *Options)) *rig {
	t.Helper()
	pub, _ := url.Parse("http://localhost")
	cfg := &config.Config{DataDir: t.TempDir(), ShareURL: pub, Way: settings.Home, Guard: settings.Devices, Sharing: settings.Link, ChunkSize: 1 << 20, UploadTTL: time.Hour}
	st, err := store.Open(filepath.Join(cfg.DataDir, "parcelyard.db"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := settings.Open(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Config: cfg, Settings: file, Store: st, Log: slog.New(slog.NewTextHandler(t.Output(), nil))}
	if change != nil {
		change(cfg, &o)
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv, err := New(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, srv: srv, store: st, cfg: cfg, cancel: cancel}
	srv.Start(ctx)
	r.http = httptest.NewUnstartedServer(srv)
	r.http.Config.ConnContext = Through(r.door())
	r.http.Start()
	t.Cleanup(func() {
		r.http.Close()
		cancel()
		srv.Wait()
		st.Close()
	})
	return r
}

// door is the one everybody in this test comes through.
func (r *rig) door() Door {
	switch r.cfg.Way {
	case settings.Cloudflare:
		return TunnelDoor
	case settings.Proxy:
		return ProxyDoor
	case settings.Tailscale:
		return FunnelDoor
	}
	return HomeDoor
}

// httpsJar treats our test server as if it were behind https, or it would keep secure cookies back.
type httpsJar struct{ http.CookieJar }

func https(u *url.URL) *url.URL { c := *u; c.Scheme = "https"; return &c }

func (j httpsJar) SetCookies(u *url.URL, c []*http.Cookie) { j.CookieJar.SetCookies(https(u), c) }
func (j httpsJar) Cookies(u *url.URL) []*http.Cookie       { return j.CookieJar.Cookies(https(u)) }

func (r *rig) visitor() *visitor {
	plain, _ := cookiejar.New(nil)
	jar := httpsJar{plain}
	return &visitor{rig: r, header: http.Header{}, client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// admin sets the password through the setup link and returns the signed in browser.
func (r *rig) admin() *visitor {
	r.t.Helper()
	v := r.visitor()
	code, err := NewSetupCode(context.Background(), r.store)
	if err != nil {
		r.t.Fatal(err)
	}
	v.want(204, "POST", "/api/admin/setup", map[string]any{"code": code, "password": testPassword}, nil)
	return v
}

func (v *visitor) request(method, path string, body io.Reader, header map[string]string) *http.Response {
	v.rig.t.Helper()
	req, err := http.NewRequest(method, v.rig.http.URL+path, body)
	if err != nil {
		v.rig.t.Fatal(err)
	}
	req.Header = v.header.Clone()
	req.Host = cmp.Or(v.host, "localhost")
	if v.key != "" {
		req.Header.Set("Authorization", "Bearer "+v.key)
	} else {
		req.Header.Set("X-Parcelyard", "1")
	}
	for k, x := range header {
		if req.Header.Set(k, x); x == "" {
			req.Header.Del(k)
		}
	}
	res, err := v.client.Do(req)
	if err != nil {
		v.rig.t.Fatal(err)
	}
	return res
}

// want sends JSON, checks the status and decodes the answer.
func (v *visitor) want(status int, method, path string, in, out any) {
	v.rig.t.Helper()
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	res := v.request(method, path, body, map[string]string{"Content-Type": "application/json"})
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != status {
		v.rig.t.Fatalf("%s %s: %d statt %d: %s", method, path, res.StatusCode, status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			v.rig.t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
	}
}

func (v *visitor) get(path string, header map[string]string) (*http.Response, []byte) {
	v.rig.t.Helper()
	res := v.request("GET", path, nil, header)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		v.rig.t.Fatal(err)
	}
	return res, raw
}

func noise(n int) []byte {
	b := make([]byte, n)
	r := rand.NewChaCha8([32]byte{byte(n), byte(n >> 8), 1})
	r.Read(b)
	return b
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func part(data []byte, idx int) []byte { return data[idx<<20 : min(len(data), (idx+1)<<20)] }

func (v *visitor) putPart(id string, idx int, data []byte, sha string) int {
	v.rig.t.Helper()
	res := v.request("PUT", fmt.Sprintf("/api/admin/uploads/%s/parts/%d", id, idx), bytes.NewReader(data), map[string]string{"X-Part-Sha256": sha})
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res.StatusCode
}

func (v *visitor) waitUpload(id string) store.Upload {
	v.rig.t.Helper()
	for range 200 {
		var u store.Upload
		v.want(200, "GET", "/api/admin/uploads/"+id, nil, &u)
		if u.State != "finishing" {
			return u
		}
		time.Sleep(10 * time.Millisecond)
	}
	v.rig.t.Fatal("Upload wird nicht fertig")
	return store.Upload{}
}

func (v *visitor) upload(name string, data []byte) string {
	v.rig.t.Helper()
	var u store.Upload
	v.want(200, "POST", "/api/admin/uploads", map[string]any{"name": name, "size": len(data)}, &u)
	for i := range int(u.PartCount()) {
		if code := v.putPart(u.ID, i, part(data, i), sum(part(data, i))); code != 200 {
			v.rig.t.Fatalf("Teil %d: %d", i, code)
		}
	}
	v.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{"sha256": sum(data)}, nil)
	if got := v.waitUpload(u.ID); got.State != "done" {
		v.rig.t.Fatalf("Upload: %s", got.State)
	}
	return u.ID
}

type testShare struct {
	ID, Slug, URL, Status string
	DownloadCount         int64
	Versions              []struct {
		ID, Label string
		Items     []struct{ ID, Name, Platform, R2 string }
	}
}

func (s testShare) link(i int) string {
	it := s.Versions[0].Items[i]
	return "/d/" + s.Slug + "/" + it.ID + "/" + url.PathEscape(it.Name)
}

func (v *visitor) share(name string, rules map[string]any, files ...string) testShare {
	v.rig.t.Helper()
	list := []map[string]any{}
	for _, f := range files {
		list = append(list, map[string]any{"fileId": f})
	}
	in := map[string]any{"name": name, "version": map[string]any{"label": "1.0", "files": list}}
	for k, x := range rules {
		in[k] = x
	}
	var out testShare
	v.want(200, "POST", "/api/admin/shares", in, &out)
	return out
}

// guessUntilRefused sends wrong passwords. The first ones are free. On a busy machine checking can take longer than the
// first waits, but as they double, the refusal has to come soon.
func (v *visitor) guessUntilRefused(path string, free int) {
	v.rig.t.Helper()
	for n := range free + 6 {
		res := v.request("POST", path, strings.NewReader(`{"password":"falsch"}`), map[string]string{"Content-Type": "application/json"})
		res.Body.Close()
		if res.StatusCode == 429 && n >= free {
			return
		}
		if res.StatusCode != 403 {
			v.rig.t.Fatalf("Versuch %d: %d", n+1, res.StatusCode)
		}
	}
	v.rig.t.Fatal("Raten wird nicht gebremst")
}

func jsonOf(v any) ([]byte, error) { return json.Marshal(v) }
