package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/TexhFexLabs/parcelyard/internal/auth"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

func TestUploadResumesAfterBreak(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(3<<20 + 12345)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "groß.bin", "size": len(data)}, &u)

	if code := a.putPart(u.ID, 2, part(data, 2), sum(part(data, 2))); code != 200 {
		t.Fatalf("Teil 2: %d", code)
	}
	// The connection breaks in the middle of part 0.
	req, _ := http.NewRequest("PUT", r.http.URL+"/api/admin/uploads/"+u.ID+"/parts/0", io.MultiReader(bytes.NewReader(data[:500_000]), &broken{}))
	req.Host = "localhost"
	req.ContentLength = 1 << 20
	req.Header.Set("X-Parcelyard", "1")
	if res, err := a.client.Do(req); err == nil {
		res.Body.Close()
		t.Fatalf("Abgebrochener Teil angenommen: %d", res.StatusCode)
	}
	if code := a.putPart(u.ID, 1, part(data, 1), sum([]byte("anders"))); code != 422 {
		t.Fatalf("Falsche Prüfsumme: %d", code)
	}
	if code := a.putPart(u.ID, 1, part(data, 1)[:10], ""); code != 400 {
		t.Fatalf("Zu kurzer Teil: %d", code)
	}
	if code := a.putPart(u.ID, 4, []byte("x"), ""); code != 404 {
		t.Fatalf("Teil hinter dem Ende: %d", code)
	}
	a.want(409, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)

	var open []store.Upload
	a.want(200, "GET", "/api/admin/uploads", nil, &open)
	if len(open) != 1 || len(open[0].Parts) != 1 || open[0].Parts[0].Index != 2 {
		t.Fatalf("Vorhandene Teile: %+v", open)
	}
	for _, i := range []int{0, 1, 3} {
		if code := a.putPart(u.ID, i, part(data, i), sum(part(data, i))); code != 200 {
			t.Fatalf("Teil %d: %d", i, code)
		}
	}
	a.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{"sha256": sum(data)}, nil)
	if got := a.waitUpload(u.ID); got.State != "done" {
		t.Fatalf("Zustand %s", got.State)
	}
	if _, got := a.get("/api/admin/files/"+u.ID+"/download", nil); !bytes.Equal(got, data) {
		t.Fatal("Inhalt weicht ab")
	}
}

type broken struct{}

func (*broken) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestDamagedPartIsAskedForAgain(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(2 << 20)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "a.bin", "size": len(data)}, &u)
	a.putPart(u.ID, 0, part(data, 0), "")
	a.putPart(u.ID, 1, part(data, 1), "")
	f, err := os.OpenFile(r.srv.uploadPath(u.ID), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt([]byte("kaputt"), 1<<20+77)
	f.Close()
	a.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)
	if got := a.waitUpload(u.ID); got.State != "open" || len(got.Parts) != 1 || got.Parts[0].Index != 0 {
		t.Fatalf("%+v", got)
	}
	a.putPart(u.ID, 1, part(data, 1), "")
	a.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{"sha256": sum(data)}, nil)
	if got := a.waitUpload(u.ID); got.State != "done" {
		t.Fatalf("Zustand %s", got.State)
	}
}

func TestUploadFinishesAfterRestart(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(100)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "a.bin", "size": len(data)}, &u)
	a.putPart(u.ID, 0, data, "")
	r.cancel()
	r.srv.Wait()
	a.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)

	ctx, cancel := context.WithCancel(context.Background())
	again, err := New(ctx, Options{Config: r.cfg, Store: r.store, Log: r.srv.log})
	if err != nil {
		t.Fatal(err)
	}
	again.Start(ctx)
	defer func() { cancel(); again.Wait() }()
	if got := a.waitUpload(u.ID); got.State != "done" {
		t.Fatalf("Zustand %s", got.State)
	}
}

func TestEmptyFileAndSameName(t *testing.T) {
	t.Parallel()
	a := newRig(t, nil).admin()
	a.upload("leer.txt", nil)
	id := a.upload("leer.txt", []byte("x"))
	var f struct{ Files []struct{ ID, Name string } }
	a.want(200, "GET", "/api/admin/browse", nil, &f)
	if len(f.Files) != 2 || f.Files[0].ID != id && f.Files[1].ID != id || f.Files[0].Name != "leer (2).txt" {
		t.Fatalf("%+v", f.Files)
	}
}

func TestNoSpace(t *testing.T) {
	t.Parallel()
	a := newRig(t, func(c *config.Config, _ *Options) { c.ReserveBytes = 1 << 60 }).admin()
	a.want(507, "POST", "/api/admin/uploads", map[string]any{"name": "a", "size": 1}, nil)
}

func TestRange(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(20<<20 + 5)
	sh := a.share("Bereiche", nil, a.upload("daten ä.zip", data))
	v := r.visitor()

	res, body := v.get(sh.link(0), nil)
	if res.StatusCode != 200 || !bytes.Equal(body, data) || res.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("Ganz: %d, %d Bytes", res.StatusCode, len(body))
	}
	if cd := res.Header.Get("Content-Disposition"); cd != "attachment; filename*=utf-8''daten%20%C3%A4.zip" {
		t.Fatalf("Name: %s", cd)
	}
	tag := res.Header.Get("ETag")
	for _, c := range []struct {
		rng, ifRange string
		status       int
		from, to     int
	}{
		{"bytes=0-0", "", 206, 0, 1},
		{"bytes=1000-9999999", "", 206, 1000, 10000000},
		{"bytes=8388600-", tag, 206, 8388600, len(data)},
		{"bytes=-7", "", 206, len(data) - 7, len(data)},
		{"bytes=5-9", `"alt"`, 200, 0, len(data)},
		{"bytes=99999999-", "", 416, 0, 0},
	} {
		res, body := v.get(sh.link(0), map[string]string{"Range": c.rng, "If-Range": c.ifRange})
		if res.StatusCode != c.status || c.status != 416 && !bytes.Equal(body, data[c.from:c.to]) {
			t.Errorf("%s: %d, %d Bytes", c.rng, res.StatusCode, len(body))
		}
	}
	// All of that was one visitor resuming one download.
	a.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &sh)
	if sh.DownloadCount != 1 {
		t.Fatalf("Gezählt: %d", sh.DownloadCount)
	}
}

func TestDownloadLimit(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Begrenzt", map[string]any{"maxDownloads": 3}, a.upload("a.jpg", noise(1000)))
	codes := make(chan int, 20)
	var wg sync.WaitGroup
	for i := range 20 { // twenty visitors at the same moment
		wg.Go(func() {
			res, _ := r.from(i).get(sh.link(0), map[string]string{"Range": "bytes=1-"})
			codes <- res.StatusCode
		})
	}
	wg.Wait()
	close(codes)
	good := 0
	for c := range codes {
		if c == 206 {
			good++
		} else if c != 410 {
			t.Fatalf("Status %d", c)
		}
	}
	if good != 3 {
		t.Fatalf("%d Downloads statt 3", good)
	}
	// Without a preview nobody gets around the limit.
	if res, _ := r.visitor().get("/api/share/"+sh.Slug+"/files/"+sh.Versions[0].Items[0].ID+"/preview", nil); res.StatusCode != 404 {
		t.Fatalf("Vorschau: %d", res.StatusCode)
	}
	if res, _ := r.visitor().get(sh.link(0), map[string]string{"Accept": "text/html"}); res.StatusCode != 303 || res.Header.Get("Location") != "/s/"+sh.Slug {
		t.Fatalf("Klick im Browser: %d", res.StatusCode)
	}
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"resetDownloads": true}, nil)
	if res, _ := r.visitor().get(sh.link(0), nil); res.StatusCode != 200 {
		t.Fatalf("Nach dem Zurücksetzen: %d", res.StatusCode)
	}
}

func TestShareRules(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Geheim", map[string]any{"password": "sesam öffne"}, a.upload("a.txt", []byte("hallo")))
	v := r.visitor()
	v.want(401, "GET", "/api/share/"+sh.Slug, nil, nil)
	v.want(401, "GET", sh.link(0), nil, nil)
	if _, page := v.get("/s/"+sh.Slug, nil); bytes.Contains(page, []byte("Geheim")) {
		t.Fatal("Der Name steht vor dem Passwort in der Seite")
	}
	v.want(403, "POST", "/api/share/"+sh.Slug+"/unlock", map[string]any{"password": "falsch"}, nil)
	v.want(204, "POST", "/api/share/"+sh.Slug+"/unlock", map[string]any{"password": "sesam öffne"}, nil)
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)
	if _, body := v.get(sh.link(0), nil); string(body) != "hallo" {
		t.Fatalf("%s", body)
	}
	// A new password locks everyone out again.
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"password": "ein neues Wort"}, nil)
	v.want(401, "GET", sh.link(0), nil, nil)
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"password": ""}, nil)
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)

	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": true}, nil)
	v.want(403, "GET", "/api/share/"+sh.Slug, nil, nil)
	v.want(403, "GET", sh.link(0), nil, nil)
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": false, "expiresAt": time.Now().Unix() - 1}, nil)
	v.want(410, "GET", "/api/share/"+sh.Slug, nil, nil)
	v.want(410, "GET", sh.link(0), nil, nil)
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"expiresAt": time.Now().Unix() + 60}, nil)
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)

	old := sh
	a.want(200, "POST", "/api/admin/shares/"+sh.ID+"/new-link", nil, &sh)
	v.want(404, "GET", "/api/share/"+old.Slug, nil, nil)
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)

	// A file of one share must not open through the link of another.
	other := a.share("Andere", nil, a.upload("b.txt", []byte("b")))
	v.want(404, "GET", "/d/"+other.Slug+"/"+sh.Versions[0].Items[0].ID+"/a.txt", nil, nil)
}

func TestSharePasswordGuessing(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Raten", map[string]any{"password": "sesam öffne"}, a.upload("a.txt", []byte("a")))
	v := r.visitor()
	v.guessUntilRefused("/api/share/"+sh.Slug+"/unlock", 8)
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	v := r.visitor()
	v.want(401, "GET", "/api/admin/browse", nil, nil)
	v.want(403, "POST", "/api/admin/setup", map[string]any{"code": "geraten", "password": testPassword}, nil)
	v.want(403, "POST", "/api/admin/login", map[string]any{"password": ""}, nil)
	code, _ := NewSetupCode(context.Background(), r.store)
	v.want(400, "POST", "/api/admin/setup", map[string]any{"code": code, "password": "zu kurz"}, nil)
	v.want(204, "POST", "/api/admin/setup", map[string]any{"code": code, "password": testPassword}, nil)
	v.want(403, "POST", "/api/admin/setup", map[string]any{"code": code, "password": testPassword}, nil)
	v.want(200, "GET", "/api/admin/browse", nil, nil)

	if hash, _ := r.store.Setting(context.Background(), "password"); !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("Gespeichert ist %q", hash)
	}
	second := r.visitor()
	second.want(204, "POST", "/api/admin/login", map[string]any{"password": testPassword}, nil)
	v.want(403, "PUT", "/api/admin/password", map[string]any{"current": "falsch", "password": "noch ein langes Wort"}, nil)
	v.want(204, "PUT", "/api/admin/password", map[string]any{"current": testPassword, "password": "noch ein langes Wort"}, nil)
	second.want(401, "GET", "/api/admin/browse", nil, nil)
	v.want(200, "GET", "/api/admin/browse", nil, nil)
	v.want(204, "POST", "/api/admin/logout", nil, nil)
	v.want(401, "GET", "/api/admin/browse", nil, nil)
}

func TestSignInAttemptsAreLimited(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	r.admin()
	v := r.visitor()
	v.header.Set("CF-Connecting-IP", "203.0.113.7")
	v.guessUntilRefused("/api/admin/login", 5)
	v.header.Set("CF-Connecting-IP", "203.0.113.8")
	v.want(204, "POST", "/api/admin/login", map[string]any{"password": testPassword}, nil)
}

func TestAddressOnlyFromTheRightDoor(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	for _, c := range []struct {
		door               Door
		name, header, want string
	}{
		{TunnelDoor, "CF-Connecting-IP", "203.0.113.7", "203.0.113.7"},
		{TunnelDoor, "CF-Connecting-IP", "2001:db8:1:2:3::4", "2001:db8:1:2::/64"},
		{TunnelDoor, "CF-Connecting-IP", "Unsinn", "172.30.0.5"},
		{TunnelDoor, "X-Real-IP", "203.0.113.7", "172.30.0.5"},
		{ProxyDoor, "X-Real-IP", "203.0.113.7", "203.0.113.7"},
		{ProxyDoor, "CF-Connecting-IP", "203.0.113.7", "172.30.0.5"},
		{HomeDoor, "X-Real-IP", "203.0.113.7", "172.30.0.5"},
		{HomeDoor, "CF-Connecting-IP", "203.0.113.7", "172.30.0.5"},
		{FunnelDoor, "X-Real-IP", "203.0.113.7", "172.30.0.5"},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(Through(c.door)(req.Context(), nil))
		req.RemoteAddr = "172.30.0.5:1"
		req.Header.Set(c.name, c.header)
		if got := r.srv.visitor(req); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(From(req.Context(), nil, FunnelDoor, netip.MustParseAddr("203.0.113.9")))
	if got := r.srv.visitor(req); got != "203.0.113.9" {
		t.Errorf("Funnel: %s", got)
	}
}

func TestForeignPagesCannotAct(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	body := func() io.Reader { return strings.NewReader(`{"name":"x"}`) }
	for name, h := range map[string]map[string]string{
		"fremde Seite":     {"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"},
		"alter Browser":    {"Content-Type": "application/json", "Origin": "https://evil.example"},
		"ohne eigene Kopf": {"Content-Type": "application/json", "X-Parcelyard": ""},
	} {
		res := a.request("POST", "/api/admin/folders", body(), h)
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	res := a.request("POST", "/api/admin/folders", body(), map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "same-origin"})
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("Eigene Seite: %d", res.StatusCode)
	}
}

func TestAPIKeys(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Atlas", nil, a.upload("alt.zip", noise(10)))
	key := func(scope string) (*visitor, string) {
		var out struct {
			Secret string
			Key    struct{ ID string }
		}
		a.want(200, "POST", "/api/admin/keys", map[string]any{"name": scope, "scope": scope, "shares": []string{sh.ID}}, &out)
		v := r.visitor()
		v.key = out.Secret
		return v, out.Key.ID
	}
	up, upID := key("upload")
	full, _ := key("full")

	id := up.upload("Atlas-mac.zip", noise(100))
	in := map[string]any{"share": "Atlas", "label": "1.1", "files": []any{map[string]any{"fileId": id}}}
	up.want(200, "POST", "/api/admin/publish", in, &sh)
	up.want(200, "POST", "/api/admin/publish", in, &sh)
	if len(sh.Versions) != 2 || len(sh.Versions[0].Items) != 1 || sh.Versions[0].Items[0].Platform != "mac" {
		t.Fatalf("Zweimal veröffentlicht: %+v", sh)
	}
	up.want(403, "DELETE", "/api/admin/files/"+id, nil, nil)
	up.want(403, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": true}, nil)
	for _, v := range []*visitor{up, full} { // no key may manage access
		v.want(401, "GET", "/api/admin/account", nil, nil)
		v.want(401, "POST", "/api/admin/keys", map[string]any{"name": "x", "scope": "full"}, nil)
	}
	full.want(204, "DELETE", "/api/admin/files/"+id, nil, nil)
	full.want(204, "DELETE", "/api/admin/trash/"+id, nil, nil)
	if _, err := os.Stat(r.srv.blobPath(id)); !os.IsNotExist(err) {
		t.Fatal("Die Datei liegt noch auf der Platte")
	}
	a.want(204, "DELETE", "/api/admin/keys/"+upID, nil, nil)
	up.want(401, "GET", "/api/admin/shares", nil, nil)

	raw, _ := os.ReadFile(r.cfg.DataDir + "/parcelyard.db")
	wal, _ := os.ReadFile(r.cfg.DataDir + "/parcelyard.db-wal")
	if bytes.Contains(append(raw, wal...), []byte(full.key)) {
		t.Fatal("Der Schlüssel steht im Klartext in der Datenbank")
	}
}

func TestCloudflareAccess(t *testing.T) {
	t.Parallel()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	team := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{
			"kid": "k1", "kty": "RSA", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	defer team.Close()
	r := newRig(t, func(c *config.Config, o *Options) {
		behindProxy(c, o)
		c.AccessTeam, c.AccessAudience = team.URL, "parcelyard"
	})
	token := func(change func(jwt.MapClaims)) string {
		c := jwt.MapClaims{"iss": team.URL, "aud": []string{"parcelyard"}, "exp": time.Now().Add(time.Hour).Unix()}
		change(c)
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
		tok.Header["kid"] = "k1"
		s, _ := tok.SignedString(key)
		return s
	}
	v := r.visitor()
	v.want(403, "GET", "/api/admin/status", nil, nil)
	for name, change := range map[string]func(jwt.MapClaims){
		"andere Anwendung": func(c jwt.MapClaims) { c["aud"] = "x" },
		"abgelaufen":       func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"ohne Ablauf":      func(c jwt.MapClaims) { delete(c, "exp") },
		"anderes Team":     func(c jwt.MapClaims) { c["iss"] = "https://x.cloudflareaccess.com" },
	} {
		v.header.Set("Cf-Access-Jwt-Assertion", token(change))
		if res, _ := v.get("/api/admin/status", nil); res.StatusCode != 403 {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	v.header.Set("Cf-Access-Jwt-Assertion", token(func(jwt.MapClaims) {}))
	v.want(200, "GET", "/api/admin/status", nil, nil)
	v.want(401, "GET", "/api/admin/browse", nil, nil) // Access alone is not enough
}

func TestUploadsNeverRunInOurOrigin(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	evil := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	sh := a.share("Böse", nil, a.upload("x.html", evil), a.upload("x.svg", evil), a.upload("x.png", evil), a.upload("x.exe", evil))
	v := r.visitor()
	for i, it := range sh.Versions[0].Items {
		res, _ := v.get(sh.link(i), nil)
		h := res.Header
		if h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
			h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || !strings.Contains(h.Get("Cache-Control"), "no-store") {
			t.Errorf("%s: %v", it.Name, h)
		}
		res, _ = v.get("/api/share/"+sh.Slug+"/files/"+it.ID+"/preview", nil)
		want := map[string]string{"x.html": "text/plain; charset=utf-8", "x.svg": "text/plain; charset=utf-8", "x.png": "image/png"}[it.Name]
		if it.Name == "x.exe" && res.StatusCode != 404 || it.Name != "x.exe" && res.Header.Get("Content-Type") != want {
			t.Errorf("Vorschau %s: %d %s", it.Name, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
	req := a.request("PUT", "/api/admin/shares/"+sh.ID+"/cover", bytes.NewReader(evil), nil)
	req.Body.Close()
	if req.StatusCode != 400 {
		t.Errorf("SVG als Titelbild: %d", req.StatusCode)
	}
}

func TestNamesNeverTouchTheDisk(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	for in, want := range map[string]string{
		"../../etc/passwd": "..-..-etc-passwd", "a\\b\x00c": "a-b c", "rechnung\u202Efdp.exe": "rechnungfdp.exe", "u\u0308ber.txt": "über.txt",
	} {
		id := a.upload(in, []byte("x"))
		f, err := r.store.File(context.Background(), id)
		if err != nil || f.Name != want {
			t.Errorf("%q wurde %+v", in, f)
		}
		if _, err := os.Stat(r.srv.blobPath(id)); err != nil {
			t.Error(err)
		}
	}
	for _, in := range []string{"", " ", "..", strings.Repeat("x", 300)} {
		a.want(400, "POST", "/api/admin/uploads", map[string]any{"name": in, "size": 1}, nil)
	}
}

func TestFolders(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	var top, sub struct{ ID string }
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "Oben"}, &top)
	a.want(409, "POST", "/api/admin/folders", map[string]any{"name": "Oben"}, nil)
	a.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Oben", "Unten"}}, &sub)
	a.want(400, "PATCH", "/api/admin/folders/"+top.ID, map[string]any{"move": true, "folder": sub.ID}, nil)
	id := a.upload("a.txt", []byte("a"))
	a.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": sub.ID, "name": "b.txt"}, nil)
	var b struct {
		Path  []struct{ Name string }
		Files []struct{ Name string }
	}
	a.want(200, "GET", "/api/admin/browse?folder="+sub.ID, nil, &b)
	if len(b.Path) != 2 || b.Path[0].Name != "Oben" || len(b.Files) != 1 || b.Files[0].Name != "b.txt" {
		t.Fatalf("%+v", b)
	}
	a.want(204, "DELETE", "/api/admin/folders/"+top.ID, nil, nil)
	a.want(204, "DELETE", "/api/admin/trash", nil, nil)
	if _, err := os.Stat(r.srv.blobPath(id)); !os.IsNotExist(err) {
		t.Fatal("Die Datei liegt noch auf der Platte")
	}
}

func TestStatsHoldNoVisitors(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Zahlen", nil, a.upload("a.bin", noise(1000)))
	a.want(200, "GET", "/api/share/"+sh.Slug, nil, nil) // own visits do not count
	for range 2 {
		v := r.visitor()
		v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)
		v.get(sh.link(0), nil)
	}
	var out struct {
		Days   []store.DaySums
		Shares []store.ShareSums
	}
	for range 50 { // the bytes are booked after the answer
		a.want(200, "GET", "/api/admin/stats?days=7", nil, &out)
		if out.Days[6].Bytes == 2000 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(out.Days) != 7 || out.Days[6].Sums != (store.Sums{Views: 2, Downloads: 2, Bytes: 2000}) || len(out.Shares) != 1 || out.Shares[0].Downloads != 2 {
		t.Fatalf("%+v", out)
	}
}

func TestLimiterWaitsLonger(t *testing.T) {
	t.Parallel()
	l := auth.NewLimiter(2, time.Hour, time.Hour)
	for i := range 3 {
		if w := l.Take("a"); w != 0 && i < 2 {
			t.Fatalf("Versuch %d wartet %v", i, w)
		}
	}
	if w := l.Take("a"); w <= 0 {
		t.Fatal("Keine Wartezeit")
	}
	if w := l.Take("b"); w != 0 {
		t.Fatal("Andere warten mit")
	}
	l.Forgive("a")
	if w := l.Take("a"); w != 0 {
		t.Fatal("Nach dem Erfolg bleibt die Wartezeit")
	}
}
