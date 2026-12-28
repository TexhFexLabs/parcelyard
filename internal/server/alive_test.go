package server

import (
	"archive/zip"
	"bytes"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPublicStatusTellsLittle(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	v := r.visitor()
	res, raw := v.get("/api/status", nil)
	if res.StatusCode != 200 || strings.TrimSpace(string(raw)) != `{"ok":true,"database":true,"storage":true,"manage":true}` {
		t.Fatalf("%d %s", res.StatusCode, raw)
	}
	for _, dir := range []string{r.cfg.DataDir, fast} {
		if left, _ := os.ReadDir(dir + "/uploads"); len(left) != 0 {
			t.Fatalf("Reste: %v", left)
		}
	}
	// A disk that is gone shows, once the kept answer has run out.
	if err := os.RemoveAll(fast + "/uploads"); err != nil {
		t.Fatal(err)
	}
	var a alive
	if v.want(200, "GET", "/api/status", nil, &a); !a.OK {
		t.Fatal("Die Antwort wird nicht aufgehoben")
	}
	r.srv.alive.mu.Lock()
	r.srv.alive.at = time.Time{}
	r.srv.alive.mu.Unlock()
	if v.want(200, "GET", "/api/status", nil, &a); a.OK || a.Storage || !a.Database {
		t.Fatalf("Fehlende Platte: %+v", a)
	}
}

func TestZipOfSeveralFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	one, two := a.upload("Folge 1.mp3", noise(2<<20)), a.upload("Folge 2.mp3", []byte("zwei"))
	three := a.uploadTo(a.folder(nil, "Anders"), "Folge 2.mp3", []byte("drei"))
	type page struct {
		Versions []struct{ Zip string }
	}
	open := func(sh testShare) (p page) {
		r.visitor().want(200, "GET", "/api/share/"+sh.Slug, nil, &p)
		return
	}
	if p := open(a.share("Einzeln", nil, one)); p.Versions[0].Zip != "" {
		t.Fatal("Ein ZIP für eine einzige Datei")
	}
	sh := a.share("Podcast", map[string]any{"maxDownloads": 1}, one, two)
	link := open(sh).Versions[0].Zip
	if !strings.HasSuffix(link, url.PathEscape("Podcast 1.0.zip")) {
		t.Fatalf("Adresse: %s", link)
	}
	// Someone else's version does not come out through this link.
	other := a.share("Andere", nil, two, three)
	r.visitor().want(404, "GET", strings.Replace(open(other).Versions[0].Zip, other.Slug, sh.Slug, 1), nil, nil)

	v := r.visitor()
	res, raw := v.get(link, nil)
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if res.StatusCode != 200 || err != nil || len(z.File) != 2 || z.File[0].Name != "Podcast 1.0/Folge 1.mp3" {
		t.Fatalf("%d %v", res.StatusCode, err)
	}
	for _, f := range z.File {
		in, _ := f.Open()
		if _, err := io.Copy(io.Discard, in); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}
	// It was the one download there is.
	r.visitor().want(410, "GET", link, nil, nil)
	r.visitor().want(410, "GET", sh.link(0), nil, nil)

	free := a.share("Offen", nil, one, two)
	link = open(free).Versions[0].Zip
	resp := r.visitor().request("GET", link, nil, nil)
	defer resp.Body.Close()
	io.CopyN(io.Discard, resp.Body, 1000)
	a.want(200, "PATCH", "/api/admin/shares/"+free.ID, map[string]any{"locked": true}, nil)
	r.visitor().want(403, "GET", link, nil, nil)
}
