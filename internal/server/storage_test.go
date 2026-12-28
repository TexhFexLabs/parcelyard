package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/r2"
)

type placed struct {
	Storage  r2.Place
	Versions []struct {
		Items []struct {
			Name    string
			Storage r2.Place
		}
	}
}

func (v *visitor) fileAt(id string) r2.Place {
	v.rig.t.Helper()
	var f placed
	v.want(200, "GET", "/api/admin/files/"+id, nil, &f)
	return f.Storage
}

func (v *visitor) shareAt(id string) r2.Place {
	v.rig.t.Helper()
	var s struct {
		Versions []struct{ Items []struct{ Storage r2.Place } }
	}
	v.want(200, "GET", "/api/admin/shares/"+id, nil, &s)
	return s.Versions[0].Items[0].Storage
}

func (v *visitor) choose(id, choice string) {
	v.want(200, "PUT", "/api/admin/files/"+id+"/storage", map[string]any{"storage": choice}, nil)
}

func TestOwnerChoosesWhereAFileIsKept(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil) // the rule starts at 1000 bytes, the ceiling is 10 000
	a := r.admin()
	small := a.upload("klein.txt", noise(200))
	sh := a.share("Offen", nil, small)
	if got := a.fileAt(small); got.State != "server" || got.Reason != r2.Small || got.Effective != "auto" {
		t.Fatalf("Regel: %+v", got)
	}
	from := func() int { res, _ := r.visitor().get(sh.link(0), nil); return res.StatusCode }

	a.choose(small, "r2")
	r.eventually("Kopie nach Wunsch", func() bool { return a.shareAt(sh.ID).State == "ready" })
	if code := from(); code != 302 {
		t.Errorf("Mit Kopie: %d", code)
	}
	a.choose(small, "server")
	if code := from(); code != 200 { // at once, not only when the copy is gone
		t.Errorf("Nur Server: %d", code)
	}
	// The object is gone a moment before the database knows.
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 && a.fileAt(small).State == "server" })
	if got := a.fileAt(small); got.Reason != "" || got.Choice != "server" {
		t.Errorf("%+v", got)
	}

	// Share and default only count without a choice of its own.
	a.choose(small, "")
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"storage": "r2"}, nil)
	r.eventually("Kopie nach der Freigabe", func() bool { return a.fileAt(small).State == "ready" })
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"storage": ""}, nil)
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })
	a.want(204, "PUT", "/api/admin/storage", map[string]any{"storage": "r2"}, nil)
	r.eventually("Kopie nach der Vorgabe", func() bool { return a.fileAt(small).State == "ready" })
	a.want(400, "PUT", "/api/admin/storage", map[string]any{"storage": ""}, nil)
	a.want(400, "PUT", "/api/admin/files/"+small+"/storage", map[string]any{"storage": "wolke"}, nil)
	a.want(404, "PUT", "/api/admin/files/gibtesnicht/storage", map[string]any{"storage": "r2"}, nil)
}

// TestDeletedShareTakesItsLinksAlong: the file itself is to stay in R2, but a link that was handed out must not work on.
func TestDeletedShareTakesItsLinksAlong(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	file := a.upload("a.zip", noise(2000))
	a.choose(file, "r2")
	sh := a.share("Offen", nil, file)
	r.eventually("Kopie in R2", func() bool { return r.ready(file) })
	res, _ := r.visitor().get(sh.link(0), nil)
	link, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != 302 {
		t.Fatalf("%d %v", res.StatusCode, err)
	}
	key := strings.TrimPrefix(link.Path, "/halde/")
	has := func() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.objects[key] != nil }
	if !has() {
		t.Fatalf("Der Link zeigt nicht auf die Kopie: %s", key)
	}
	a.want(204, "DELETE", "/api/admin/shares/"+sh.ID, nil, nil)
	r.eventually("Der alte Link ist tot", func() bool { return !has() })
	r.eventually("Die gewünschte Kopie liegt unter neuem Namen", func() bool { return r.ready(file) && b.count() == 1 })
	if has() {
		t.Error("Der alte Link gilt wieder")
	}
}

func TestReasonInsteadOfSilence(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	id := a.upload("a.zip", noise(2000))
	a.choose(id, "r2")
	r.eventually("Kopie auch ohne Freigabe", func() bool { return a.fileAt(id).State == "ready" })
	sh := a.share("Regeln", nil, id)
	for _, c := range []struct {
		on, off map[string]any
		reason  string
	}{
		{map[string]any{"password": "k7mpx-q2dvf-9hrta"}, map[string]any{"password": ""}, r2.Password},
		{map[string]any{"maxDownloads": 3}, map[string]any{"maxDownloads": 0}, r2.Limited},
		{map[string]any{"locked": true}, map[string]any{"locked": false}, r2.Locked},
	} {
		r.eventually("Kopie liegt bereit", func() bool { return a.shareAt(sh.ID).State == "ready" })
		a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, c.on, nil)
		if got := a.shareAt(sh.ID); got.Reason != c.reason || got.State == "ready" {
			t.Errorf("%v: %+v", c.on, got)
		}
		r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })
		a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, c.off, nil)
	}
	big := a.upload("riesig.zip", noise(10_001))
	a.choose(big, "r2")
	if got := a.fileAt(big); got.Reason != r2.TooBig {
		t.Errorf("Zu groß: %+v", got)
	}
}

func TestWithoutR2TheReasonIsNamed(t *testing.T) {
	t.Parallel()
	a := newRig(t, nil).admin()
	id := a.upload("a.zip", noise(20))
	a.choose(id, "r2")
	if got := a.fileAt(id); got.State != "server" || got.Reason != r2.Off || got.Choice != "r2" {
		t.Errorf("%+v", got)
	}
}

func TestCopyShowsProgressAndTrouble(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, func(c *config.R2) { c.MaxWrites = 40 })
	b.mu.Lock()
	b.hold = make(chan struct{})
	b.mu.Unlock()
	a := r.admin()
	first, second := a.upload("a.zip", noise(3000)), a.upload("b.zip", noise(3001))
	a.choose(first, "r2")
	r.eventually("Fortschritt", func() bool { p := a.fileAt(first); return p.State == "copying" && p.Percent > 50 && p.Percent < 100 })
	a.choose(second, "r2")
	if got := a.fileAt(second); got.State != "waiting" {
		t.Errorf("Die zweite wartet: %+v", got)
	}
	b.mu.Lock()
	close(b.hold)
	b.hold, b.fail = nil, true
	b.mu.Unlock()
	r.eventually("Störung wird genannt", func() bool { return a.fileAt(second).Reason == r2.Failed })
}

func TestChoiceWhileUploading(t *testing.T) {
	t.Parallel()
	r, _ := newR2Rig(t, nil)
	a := r.admin()
	data := noise(300)
	start := func(extra map[string]any) string {
		in := map[string]any{"name": "x.bin", "size": len(data)}
		for k, v := range extra {
			in[k] = v
		}
		var u struct{ ID string }
		a.want(200, "POST", "/api/admin/uploads", in, &u)
		return u.ID
	}
	finish := func(id string) {
		a.putPart(id, 0, data, "")
		a.want(202, "POST", "/api/admin/uploads/"+id+"/complete", map[string]any{}, nil)
		a.waitUpload(id)
	}
	early := start(map[string]any{"storage": "r2"})
	late := start(nil)
	a.choose(late, "r2")
	finish(early)
	finish(late)
	r.eventually("beide in R2", func() bool { return a.fileAt(early).State == "ready" && a.fileAt(late).State == "ready" })
	a.want(400, "POST", "/api/admin/uploads", map[string]any{"name": "x", "size": 1, "storage": "wolke"}, nil)
}

func TestUploadKeyChoosesOnlyForItsFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	foreign := a.upload("privat.zip", noise(20))
	sh := a.share("Atlas", nil, foreign)
	var made struct{ Secret string }
	a.want(200, "POST", "/api/admin/keys", map[string]any{"name": "Bau", "scope": "upload", "shares": []string{sh.ID}}, &made)
	k := r.visitor()
	k.key = made.Secret
	k.want(404, "PUT", "/api/admin/files/"+foreign+"/storage", map[string]any{"storage": "r2"}, nil)
	k.want(403, "PUT", "/api/admin/storage", map[string]any{"storage": "r2"}, nil)
	k.want(403, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"storage": "r2"}, nil)
	k.choose(k.upload("eigen.zip", noise(30)), "server")
}

// ─── Third security review ──────────────────────────────────────────

func TestCollectedCookiesDoNotHelpGuessing(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Ausgedacht", map[string]any{"password": "sesam öffne dich"}, a.upload("a.txt", []byte("a")))
	at, _ := url.Parse("https://localhost")
	var friends []*visitor
	for i := range 80 {
		v := r.from(i)
		if code := v.unlock(sh.Slug, "sesam öffne dich"); code != 204 {
			t.Fatal(i, code)
		}
		friends = append(friends, v)
	}
	guess := func() (checked int) {
		for range 2 {
			for i, v := range friends {
				w := r.from(5000 + i) // from ever new networks
				w.client.Jar.SetCookies(at, v.client.Jar.Cookies(at))
				if w.unlock(sh.Slug, "falsch") == 403 {
					checked++
				}
			}
		}
		return
	}
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"password": "ein neues Wort"}, nil)
	if n := guess(); n > 60 {
		t.Errorf("Nach dem Passwortwechsel wurden %d von 160 Versuchen geprüft", n)
	}
}

func TestSteadyDownloadsOfFewNetworksMakeRoom(t *testing.T) {
	r := newRig(t, behindProxy)
	a := r.admin()
	data := noise(3 << 20)
	big, small := a.upload("a.bin", noise(24<<20)), a.upload("b.bin", data)
	sh := a.share("Begehrt", nil, big, small)
	stop := make(chan struct{})
	defer close(stop)
	for i := range 304 { // 38 networks, all of them reading steadily
		c := r.raw(i%38, sh.link(0), "", 64<<10)
		go func() {
			for buf := make([]byte, 64<<10); ; {
				select {
				case <-stop:
					return
				case <-time.After(150 * time.Millisecond):
				}
				if _, err := c.Read(buf); err != nil {
					return
				}
			}
		}()
	}
	time.Sleep(300 * time.Millisecond)
	for i := range 8 {
		v := r.visitor()
		v.header.Set("CF-Connecting-IP", fmt.Sprintf("203.0.%d.9", i))
		if res, body := v.get(sh.link(1), nil); res.StatusCode != 200 || !bytes.Equal(body, data) {
			t.Fatalf("Freund %d: %d", i, res.StatusCode)
		}
	}
}

func TestEveryRequestHasARoom(t *testing.T) {
	r := newRig(t, behindProxy)
	r.http.Config.DisableGeneralOptionsHandler = true // as in cmd/parcelyard
	for _, c := range []struct{ line, extra string }{
		{"POST /healthz", ""}, {"DELETE /s/x", ""}, {"POST //api/x", ""}, {"POST /s/x", "X-Forwarded-Proto: http\r\n"}, {"OPTIONS *", ""},
	} {
		open := 0
		for i := range 30 { // one network
			conn := r.idleLine(1, c.line, c.extra+"Content-Length: 100\r\n")
			conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			buf := make([]byte, 4096)
			for {
				if _, err := conn.Read(buf); err != nil {
					if isTimeout(err) {
						open++
					}
					break
				}
			}
			if i > 3 && open > 3 {
				break
			}
		}
		if open > 0 {
			t.Errorf("%s: Die Verbindung bleibt nach der Antwort offen", c.line)
		}
	}
}

func TestSecondClickLeavesTheDownloadAlone(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(60 << 20)
	sh := a.share("Einmal", map[string]any{"maxDownloads": 1}, a.upload("a.bin", data))
	v := r.visitor()
	first := v.request("GET", sh.link(0), nil, nil)
	defer first.Body.Close()
	got := make([]byte, 40<<20)
	if _, err := io.ReadFull(first.Body, got); err != nil {
		t.Fatal(err)
	}
	if res, _ := v.get(sh.link(0), nil); res.StatusCode != http.StatusGone {
		t.Errorf("Zweiter Klick: %d", res.StatusCode)
	}
	rest := make([]byte, len(data)-len(got))
	if _, err := io.ReadFull(first.Body, rest); err != nil || !bytes.Equal(append(got, rest...), data) {
		t.Errorf("Der laufende Download brach ab: %v", err)
	}
}

func TestStorageOfForeignSharesStaysHidden(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Offen", nil, a.upload("a.txt", []byte("a")))
	_, body := r.visitor().get("/api/share/"+sh.Slug, nil)
	if strings.Contains(string(body), "storage") {
		t.Errorf("Besucher sehen den Speicherort: %s", body)
	}
}
