package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type testLink struct {
	ID, Slug, Name, Status string
	DownloadCount          int64
	Received               int64
}

type linked struct {
	testShare
	Kind     string
	Links    []testLink
	Received store.Received
}

// folder makes a folder and returns its id.
func (v *visitor) folder(parent any, name string) string {
	v.rig.t.Helper()
	var f struct{ ID string }
	v.want(200, "POST", "/api/admin/folders", map[string]any{"parent": parent, "name": name}, &f)
	return f.ID
}

func (v *visitor) uploadTo(folder, name string, data []byte) string {
	v.rig.t.Helper()
	id := v.upload(name, data)
	v.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": folder}, nil)
	return id
}

func (v *visitor) shareFolder(kind, name, folder string, rules map[string]any) (out linked) {
	v.rig.t.Helper()
	in := map[string]any{"name": name, "kind": kind, "folder": folder}
	for k, x := range rules {
		in[k] = x
	}
	v.want(200, "POST", "/api/admin/shares", in, &out)
	return
}

type listing struct {
	Path    []struct{ ID, Name string }
	Folders []struct{ ID, Name string }
	Files   []struct{ ID, Name, URL, Preview string }
	Count   int
	Zip     string
}

func TestSharedFolder(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	above := a.folder(nil, "Vertraulich")
	root := a.folder(above, "Urlaub")
	sub := a.folder(root, "Tag 1")
	beside := a.folder(above, "Steuer")
	one, two := a.uploadTo(root, "eins.txt", []byte("eins")), a.uploadTo(sub, "zwei.txt", []byte("zwei"))
	secret, loose := a.uploadTo(beside, "geheim.txt", []byte("geheim")), a.upload("lose.txt", []byte("lose"))
	sh := a.shareFolder("folder", "Fotos", root, nil)
	v := r.visitor()

	var page struct {
		Kind   string
		Folder listing
	}
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, &page)
	if page.Kind != "folder" || len(page.Folder.Path) != 1 || page.Folder.Path[0].Name != "Fotos" || len(page.Folder.Folders) != 1 || len(page.Folder.Files) != 1 || page.Folder.Count != 2 {
		t.Fatalf("%+v", page)
	}
	if _, raw := v.get("/api/share/"+sh.Slug, nil); bytes.Contains(raw, []byte("Vertraulich")) || bytes.Contains(raw, []byte("Urlaub")) {
		t.Error("Die Antwort nennt Ordner, die niemand sehen soll")
	}
	in := func(folder string) (l listing) {
		t.Helper()
		v.want(200, "GET", "/api/share/"+sh.Slug+"/folders/"+folder, nil, &l)
		return
	}
	if l := in(sub); len(l.Path) != 2 || l.Files[0].ID != two {
		t.Fatalf("%+v", l)
	}
	if _, body := v.get(in(sub).Files[0].URL, nil); string(body) != "zwei" {
		t.Fatalf("%s", body)
	}
	// What comes later shows up by itself.
	a.uploadTo(sub, "drei.txt", []byte("drei"))
	if l := in(sub); len(l.Files) != 2 {
		t.Fatalf("%+v", l)
	}

	// Nobody gets out, neither with known ids nor with made up ones.
	closed := func(what, folder, file string) {
		t.Helper()
		var paths []string
		if folder != "" {
			paths = append(paths, "/api/share/"+sh.Slug+"/folders/"+folder, "/d/"+sh.Slug+"/zip/"+folder+"/x.zip")
		}
		if file != "" {
			paths = append(paths, "/d/"+sh.Slug+"/"+file+"/x.txt", "/api/share/"+sh.Slug+"/files/"+file+"/preview")
		}
		for _, p := range paths {
			if res, body := v.get(p, nil); res.StatusCode != 404 {
				t.Errorf("%s: %d %s", what, res.StatusCode, body)
			}
		}
	}
	closed("Darüber", above, "")
	closed("Daneben", beside, secret)
	closed("Oberste Ebene", "", loose)
	closed("Erfunden", store.NewID(), store.NewID())
	closed("Mit Sonderzeichen", "..%2f"+beside, "%25")
	// What is moved out is gone at once, also when a whole folder goes.
	a.want(204, "PATCH", "/api/admin/files/"+one, map[string]any{"move": true, "folder": beside}, nil)
	closed("Verschobene Datei", "", one)
	a.want(204, "PATCH", "/api/admin/folders/"+sub, map[string]any{"move": true, "folder": beside}, nil)
	closed("Verschobener Ordner", sub, two)
	// The folder that the share is about may move, the share goes with it. When it is deleted, nothing is left.
	a.want(204, "PATCH", "/api/admin/folders/"+root, map[string]any{"move": true, "folder": beside}, nil)
	in(root)
	closed("Neuer Nachbar", beside, secret)
	a.want(204, "DELETE", "/api/admin/folders/"+root, nil, nil)
	closed("Gelöschter Ordner", root, "")
	var gone struct{ Folder *listing }
	if v.want(200, "GET", "/api/share/"+sh.Slug, nil, &gone); gone.Folder != nil {
		t.Errorf("%+v", gone.Folder)
	}
	// A share made of versions knows no folders.
	other := a.share("Version", nil, loose)
	if res, _ := v.get("/api/share/"+other.Slug+"/folders/"+beside, nil); res.StatusCode != 404 {
		t.Errorf("Ordner in einer Freigabe aus Versionen: %d", res.StatusCode)
	}
	a.want(409, "POST", "/api/admin/shares/"+sh.ID+"/versions", map[string]any{"files": []map[string]any{{"fileId": loose}}}, nil)
}

func TestZipOfFolder(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root := a.folder(nil, "Wurzel")
	sub := a.folder(root, "Größe & mehr")
	a.folder(root, "leer")
	data := noise(3 << 20)
	a.uploadTo(root, "a.bin", data)
	a.uploadTo(sub, "ü.txt", []byte("hallo"))
	a.uploadTo(sub, "nichts", nil)
	sh := a.shareFolder("folder", "Alles", root, map[string]any{"maxDownloads": 1})
	path := "/d/" + sh.Slug + "/zip/" + root + "/Alles.zip"
	v := r.visitor()
	if res := v.request("HEAD", path, nil, nil); res.StatusCode != 200 || res.ContentLength < 3<<20 {
		t.Fatalf("HEAD: %d, %d", res.StatusCode, res.ContentLength)
	}
	res, raw := v.get(path, nil)
	if res.StatusCode != 200 || res.ContentLength != int64(len(raw)) || !strings.Contains(res.Header.Get("Content-Disposition"), "Alles.zip") {
		t.Fatalf("%d, %d statt %d, %v", res.StatusCode, len(raw), res.ContentLength, res.Header)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range z.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(in)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		got[f.Name] = sum(body)
	}
	want := map[string]string{"Alles/a.bin": sum(data), "Alles/Größe & mehr/ü.txt": sum([]byte("hallo")), "Alles/Größe & mehr/nichts": sum(nil),
		"Alles/Größe & mehr/": sum(nil), "Alles/leer/": sum(nil)}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v", got)
	}

	// The archive was the one download there is, for files and archives alike.
	w := r.visitor()
	if res, _ := w.get(path, nil); res.StatusCode != 410 {
		t.Errorf("Zweites ZIP: %d", res.StatusCode)
	}
	if res, _ := w.get("/d/"+sh.Slug+"/zip/"+sub+"/x.zip", nil); res.StatusCode != 410 {
		t.Errorf("ZIP eines Unterordners: %d", res.StatusCode)
	}
	var page struct{ Folder listing }
	w.want(200, "GET", "/api/share/"+sh.Slug, nil, &page)
	if res, _ := w.get(page.Folder.Files[0].URL, nil); res.StatusCode != 410 {
		t.Errorf("Einzelne Datei: %d", res.StatusCode)
	}
	if page.Folder.Files[0].Preview != "" {
		t.Error("Eine Vorschau umgeht die Höchstzahl")
	}
	var after linked
	a.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &after)
	if after.Links[0].DownloadCount != 1 {
		t.Errorf("Gezählt: %d", after.Links[0].DownloadCount)
	}
	// Without a limit, trying again counts once.
	free := a.shareFolder("folder", "Frei", root, nil)
	for range 2 {
		v.get("/d/"+free.Slug+"/zip/"+root+"/x.zip", nil)
	}
	a.want(200, "GET", "/api/admin/shares/"+free.ID, nil, &after)
	if after.Links[0].DownloadCount != 1 {
		t.Errorf("Ohne Höchstzahl gezählt: %d", after.Links[0].DownloadCount)
	}
}

// holes keeps what was written, except for long stretches of zeros.
type holes struct {
	blocks map[int64][]byte
	n      int64
}

func (h *holes) Write(p []byte) (int, error) {
	if len(bytes.TrimLeft(p, "\x00")) > 0 {
		h.blocks[h.n] = bytes.Clone(p)
	}
	h.n += int64(len(p))
	return len(p), nil
}

func (h *holes) ReadAt(p []byte, at int64) (int, error) {
	n := int(min(int64(len(p)), h.n-at))
	if n <= 0 {
		return 0, io.EOF
	}
	clear(p[:n])
	for start, b := range h.blocks {
		if from, to := max(start, at), min(start+int64(len(b)), at+int64(n)); from < to {
			copy(p[from-at:to-at], b[from-start:to-start])
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
func (zeros) Close() error               { return nil }

func TestZipBeyondFourGigabytes(t *testing.T) {
	t.Parallel()
	entries := []zipEntry{{name: "x/klein", id: "1", size: 10, modified: 1.7e9}, {name: "x/groß", id: "2", size: 1<<32 + 5, modified: 1.7e9},
		{name: "x/", modified: 1.7e9}, {name: "x/dahinter", id: "3", size: 7, modified: 1.7e9}}
	open := func(zipEntry) (io.ReadCloser, error) { return zeros{}, nil }
	want, _ := writeZip(nil, entries, nil)
	h := &holes{blocks: map[int64][]byte{}}
	if n, err := writeZip(h, entries, open); err != nil || n != want || h.n != want {
		t.Fatalf("%d geschrieben, %d berechnet, %v", h.n, want, err)
	}
	z, err := zip.NewReader(h, h.n)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range z.File {
		if f.Name != entries[i].name || f.UncompressedSize64 != uint64(entries[i].size) || !f.Modified.Equal(time.Unix(1.7e9, 0)) {
			t.Errorf("%+v", f.FileHeader)
		}
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.Copy(io.Discard, in); err != nil || n != entries[i].size {
			t.Errorf("%s: %d, %v", f.Name, n, err)
		}
	}
	// So many entries that their number needs more than 16 bits.
	many := make([]zipEntry, 70_000)
	for i := range many {
		many[i] = zipEntry{name: fmt.Sprint(i), id: "x", size: 1}
	}
	var out bytes.Buffer
	want, _ = writeZip(nil, many, nil)
	if n, err := writeZip(&out, many, open); err != nil || n != want {
		t.Fatalf("%d statt %d, %v", n, want, err)
	}
	if z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len())); err != nil || len(z.File) != len(many) {
		t.Fatal(err)
	}
}

func TestZipStopsWhenAFileIsMovedAway(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root, away := a.folder(nil, "Freigabe"), a.folder(nil, "Privat")
	a.uploadTo(root, "a.bin", noise(20<<20))
	private := a.uploadTo(root, "b.bin", []byte("streng geheim"))
	sh := a.shareFolder("folder", "Weg", root, nil)
	res := r.visitor().request("GET", "/d/"+sh.Slug+"/zip/"+root+"/x.zip", nil, nil)
	defer res.Body.Close()
	io.CopyN(io.Discard, res.Body, 1000)
	a.want(204, "PATCH", "/api/admin/files/"+private, map[string]any{"move": true, "folder": away}, nil)
	rest, err := io.ReadAll(res.Body)
	if err == nil || bytes.Contains(rest, []byte("streng geheim")) {
		t.Fatalf("Das ZIP lief weiter: %v", err)
	}
}

func (v *visitor) link(share string, rules map[string]any) testLink {
	v.rig.t.Helper()
	var out linked
	v.want(200, "POST", "/api/admin/shares/"+share+"/links", rules, &out)
	return out.Links[len(out.Links)-1]
}

func TestLinksHaveTheirOwnRules(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Viele Links", map[string]any{"maxDownloads": 5}, a.upload("a.bin", noise(5000)))
	second := a.link(sh.ID, map[string]any{"name": "Oma", "maxDownloads": 1})
	third := a.link(sh.ID, map[string]any{"name": "Verein", "password": "sesam öffne dich"})
	at := func(slug string) string { return strings.Replace(sh.link(0), sh.Slug, slug, 1) }
	v := r.visitor()
	status := func(what string, want int, path string) {
		t.Helper()
		if res, _ := v.get(path, nil); res.StatusCode != want {
			t.Errorf("%s: %d statt %d", what, res.StatusCode, want)
		}
	}
	status("Oma", 200, at(second.Slug))
	status("Verein ohne Passwort", 401, at(third.Slug))
	if code := v.unlock(third.Slug, "sesam öffne dich"); code != 204 {
		t.Fatalf("Passwort: %d", code)
	}
	status("Verein", 200, at(third.Slug))
	// One ticket is good for one link: that of Oma does not open the first one for free, and the other way round.
	w := r.visitor()
	if res, _ := w.get(at(second.Slug), nil); res.StatusCode != 410 {
		t.Errorf("Oma ist aufgebraucht: %d", res.StatusCode)
	}
	if res, _ := w.get(at(sh.Slug), nil); res.StatusCode != 200 {
		t.Errorf("Der erste Link: %d", res.StatusCode)
	}
	if res, _ := w.get(at(second.Slug), nil); res.StatusCode != 410 {
		t.Errorf("Oma mit fremdem Ticket: %d", res.StatusCode)
	}
	state := func() linked {
		t.Helper()
		var out linked
		a.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &out)
		return out
	}
	if l := state().Links; l[0].DownloadCount != 1 || l[1].DownloadCount != 1 || l[2].DownloadCount != 1 || l[1].Status != "exhausted" || l[0].Status != "open" {
		t.Errorf("%+v", l)
	}
	path := "/api/admin/shares/" + sh.ID + "/links/"
	// A lock on the first link leaves the others open. The lock of the share closes all of them, and gives them back
	// as they were.
	a.want(200, "PATCH", path+sh.ID, map[string]any{"locked": true}, nil)
	status("Erster gesperrt", 403, "/api/share/"+sh.Slug)
	status("Verein bleibt offen", 200, "/api/share/"+third.Slug)
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": true}, nil)
	status("Alles gesperrt", 403, "/api/share/"+third.Slug)
	if s := state(); s.Status != "locked" {
		t.Errorf("Freigabe: %s", s.Status)
	}
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": false}, nil)
	status("Erster bleibt gesperrt", 403, "/api/share/"+sh.Slug)
	status("Verein wieder offen", 200, "/api/share/"+third.Slug)
	a.want(200, "PATCH", path+sh.ID, map[string]any{"locked": false, "resetDownloads": true}, nil)
	if l := state().Links[0]; l.DownloadCount != 0 || l.Status != "open" {
		t.Errorf("%+v", l)
	}
	// A new address, and the end of a link.
	a.want(200, "POST", path+third.ID+"/new-link", nil, nil)
	status("Alte Adresse", 404, "/api/share/"+third.Slug)
	a.want(200, "DELETE", path+second.ID, nil, nil)
	status("Gelöschter Link", 404, at(second.Slug))
	a.want(409, "DELETE", path+sh.ID, nil, nil)
	// A link can only be reached through its own share.
	other := a.share("Andere", nil, a.upload("b", []byte("b")))
	a.want(404, "PATCH", "/api/admin/shares/"+other.ID+"/links/"+third.ID, map[string]any{"locked": true}, nil)
	// A key for uploads does not learn about them.
	secret, _, err := r.store.CreateAPIKey(context.Background(), "", "Bau", "upload", sh.ID)
	if err != nil {
		t.Fatal(err)
	}
	k := r.visitor()
	k.key = secret
	var seen linked
	k.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &seen)
	if len(seen.Links) != 1 {
		t.Errorf("Der Schlüssel sieht %d Links", len(seen.Links))
	}
	k.want(403, "POST", "/api/admin/shares/"+sh.ID+"/links", map[string]any{}, nil)
}

// TestRulesHoldOnEveryPublicWay goes through all addresses a stranger could try, with each reason to keep them out.
func TestRulesHoldOnEveryPublicWay(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root := a.folder(nil, "Ordner")
	file := a.uploadTo(root, "a.txt", []byte("inhalt"))
	version := linked{testShare: a.share("Versionen", nil, a.upload("b.txt", []byte("inhalt")))}
	folder, request := a.shareFolder("folder", "Baum", root, nil), a.shareFolder("request", "Eingang", root, nil)
	for _, x := range []struct {
		name   string
		status int
		rules  map[string]any
	}{
		{"gesperrt", 403, map[string]any{"locked": true}},
		{"abgelaufen", 410, map[string]any{"expiresAt": time.Now().Unix() - 1}},
		{"Passwort", 401, map[string]any{"password": "sesam öffne dich"}},
	} {
		for _, first := range []bool{true, false} {
			slug := func(sh linked) string {
				if first {
					a.want(200, "PATCH", "/api/admin/shares/"+sh.ID+"/links/"+sh.ID, map[string]any{"locked": false, "expiresAt": 0, "password": ""}, nil)
					// An upload that began while the link was open.
					return sh.Slug
				}
				return a.link(sh.ID, nil).Slug
			}
			vs, fs, rs := slug(version), slug(folder), slug(request)
			v := r.visitor()
			u := v.bring(rs, "c.txt", []byte("c"))
			for _, sh := range []struct{ id, slug string }{{version.ID, vs}, {folder.ID, fs}, {request.ID, rs}} {
				var s linked
				a.want(200, "GET", "/api/admin/shares/"+sh.id, nil, &s)
				for _, l := range s.Links {
					if l.Slug == sh.slug {
						a.want(200, "PATCH", "/api/admin/shares/"+sh.id+"/links/"+l.ID, x.rules, nil)
					}
				}
			}
			item := version.Versions[0].Items[0].ID
			for _, way := range []string{
				"GET /api/share/" + vs, "GET /api/share/" + vs + "/cover", "GET /api/share/" + vs + "/card", "GET /api/share/" + vs + "/files/" + item + "/preview", "GET /api/share/" + vs + "/files/" + item + "/thumb", "GET /api/share/" + vs + "/files/" + item + "/wave",
				"GET /d/" + vs + "/" + item + "/b.txt", "HEAD /d/" + vs + "/" + item + "/b.txt", "GET /d/" + vs + "/all/" + version.Versions[0].ID + "/x.zip",
				"GET /api/share/" + fs, "GET /api/share/" + fs + "/folders/" + root, "GET /api/share/" + fs + "/files/" + file + "/preview", "GET /api/share/" + fs + "/files/" + file + "/thumb", "GET /api/share/" + fs + "/card",
				"GET /d/" + fs + "/" + file + "/a.txt", "GET /d/" + fs + "/zip/" + root + "/x.zip", "HEAD /d/" + fs + "/zip/" + root + "/x.zip",
				"GET /api/share/" + rs, "POST /api/share/" + rs + "/uploads", "GET /api/share/" + rs + "/uploads/" + u.ID, "PUT /api/share/" + rs + "/uploads/" + u.ID + "/parts/0",
				"POST /api/share/" + rs + "/uploads/" + u.ID + "/complete", "DELETE /api/share/" + rs + "/uploads/" + u.ID,
			} {
				method, path, _ := strings.Cut(way, " ")
				var body io.Reader
				if method == "POST" || method == "PUT" {
					body = strings.NewReader(`{}`)
				}
				res := v.request(method, path, body, map[string]string{"X-Upload-Token": u.Token, "Content-Type": "application/json"})
				raw, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if res.StatusCode != x.status {
					t.Errorf("%s, erster Link %v, %s: %d %s", x.name, first, r.shorten(way, vs, fs, rs), res.StatusCode, raw)
				}
			}
			for _, s := range []string{vs, fs, rs} {
				if _, page := v.get("/s/"+s, nil); bytes.Contains(page, []byte("og:")) {
					t.Errorf("%s: Die Seite verrät etwas über die Freigabe", x.name)
				}
			}
		}
	}
}

func (r *rig) shorten(way string, slugs ...string) string {
	for i, s := range slugs {
		way = strings.ReplaceAll(way, s, "{"+[]string{"Versionen", "Ordner", "Anfrage"}[i]+"}")
	}
	return way
}

// ─── Requests ───────────────────────────────────────────────────────

// begin starts an upload to a request.
func (v *visitor) begin(slug, name string, size int) (guestUpload, int) {
	v.rig.t.Helper()
	raw, _ := json.Marshal(map[string]any{"name": name, "size": size})
	res := v.request("POST", "/api/share/"+slug+"/uploads", bytes.NewReader(raw), map[string]string{"Content-Type": "application/json"})
	defer res.Body.Close()
	var u guestUpload
	json.NewDecoder(res.Body).Decode(&u)
	return u, res.StatusCode
}

func (v *visitor) do(u guestUpload, slug, method, more string, body []byte) (int, guestUpload) {
	v.rig.t.Helper()
	var in io.Reader
	if body != nil {
		in = bytes.NewReader(body)
	}
	res := v.request(method, "/api/share/"+slug+"/uploads/"+u.ID+more, in, map[string]string{"X-Upload-Token": u.Token, "Content-Type": "application/json"})
	defer res.Body.Close()
	var out guestUpload
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// bring starts an upload that must be accepted, and sends its first part.
func (v *visitor) bring(slug, name string, data []byte) guestUpload {
	v.rig.t.Helper()
	u, code := v.begin(slug, name, len(data))
	if code != 200 || u.Token == "" {
		v.rig.t.Fatalf("%s: %d %s", name, code, slug)
	}
	if code, _ := v.do(u, slug, "PUT", "/parts/0", part(data, 0)); code != 200 {
		v.rig.t.Fatalf("Teil: %d", code)
	}
	return u
}

func (v *visitor) finish(slug string, u guestUpload) (out guestUpload) {
	v.rig.t.Helper()
	if code, _ := v.do(u, slug, "POST", "/complete", []byte("{}")); code != 202 {
		v.rig.t.Fatalf("Abschließen: %d", code)
	}
	v.rig.eventually("Datei ist da", func() bool {
		_, out = v.do(u, slug, "GET", "", nil)
		return out.State == "done"
	})
	return
}

func TestRequestTakesFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	inbox := a.folder(nil, "Eingang privat")
	before := a.uploadTo(inbox, "foto.jpg", []byte("schon da"))
	sh := a.shareFolder("request", "Bitte Fotos", inbox, map[string]any{"maxFile": 3 << 20, "maxTotal": 5 << 20, "maxFiles": 3})
	v, w := r.visitor(), r.visitor()

	// The page tells the limits and nothing about what is there.
	_, page := v.get("/api/share/"+sh.Slug, nil)
	for _, word := range []string{"foto.jpg", "Eingang privat", inbox, before} {
		if bytes.Contains(page, []byte(word)) {
			t.Errorf("Die Seite verrät %q: %s", word, page)
		}
	}
	for _, p := range []string{"/d/" + sh.Slug + "/" + before + "/x", "/api/share/" + sh.Slug + "/folders/" + inbox, "/d/" + sh.Slug + "/zip/" + inbox + "/x.zip", "/api/share/" + sh.Slug + "/files/" + before + "/preview"} {
		if res, _ := v.get(p, nil); res.StatusCode != 404 {
			t.Errorf("%s: %d", r.shorten(p, "-", "-", sh.Slug), res.StatusCode)
		}
	}

	// Two parts, a break, the rest. The name is taken: it gets a number, the old file stays as it is.
	data := noise(2<<20 - 100)
	u := v.bring(sh.Slug, "foto.jpg", data)
	code, there := v.do(u, sh.Slug, "GET", "", nil)
	if code != 200 || len(there.Parts) != 1 || there.Token != "" {
		t.Fatalf("%d %+v", code, there)
	}
	// Nobody else gets at it: not without the secret, not with that of another upload, not through another link.
	x := w.bring(sh.Slug, "fremd.txt", []byte("fremd"))
	second := a.link(sh.ID, nil)
	for what, c := range map[string]struct {
		u    guestUpload
		slug string
	}{"ohne Merkmal": {guestUpload{ID: u.ID}, sh.Slug}, "mit fremdem Merkmal": {guestUpload{ID: u.ID, Token: x.Token}, sh.Slug}, "über einen anderen Link": {u, second.Slug}} {
		for _, way := range []string{"GET ", "PUT /parts/1", "POST /complete", "DELETE "} {
			method, more, _ := strings.Cut(way, " ")
			var body []byte
			if method == "PUT" || method == "POST" {
				body = []byte("{}")
			}
			if code, _ := w.do(c.u, c.slug, method, more, body); code != 404 {
				t.Errorf("%s, %s: %d", what, way, code)
			}
		}
	}
	if code, _ := v.do(u, sh.Slug, "POST", "/complete", []byte("{}")); code != 409 {
		t.Errorf("Unvollständig abgeschlossen: %d", code)
	}
	if code, _ := v.do(u, sh.Slug, "PUT", "/parts/1", part(data, 1)); code != 200 {
		t.Fatalf("Zweiter Teil: %d", code)
	}
	if done := v.finish(sh.Slug, u); done.SHA256 != sum(data) || done.Name != "foto.jpg" {
		t.Errorf("%+v", done)
	}
	names := map[string]int64{}
	var stored struct {
		Files []struct {
			Name string
			Size int64
		}
	}
	a.want(200, "GET", "/api/admin/browse?folder="+inbox, nil, &stored)
	for _, f := range stored.Files {
		names[f.Name] = f.Size
	}
	if names["foto.jpg"] != 8 || names["foto (2).jpg"] != int64(len(data)) {
		t.Fatalf("%v", names)
	}
	if code, _ := v.do(u, sh.Slug, "DELETE", "", nil); code != 409 {
		t.Errorf("Angekommenes gelöscht: %d", code)
	}

	// The owner's list of unfinished uploads has only their own.
	var open []store.Upload
	if a.want(200, "GET", "/api/admin/uploads", nil, &open); len(open) != 0 {
		t.Errorf("%+v", open)
	}

	// The limits.
	if _, code := v.begin(sh.Slug, "riesig", 3<<20+1); code != 413 {
		t.Errorf("Zu große Datei: %d", code)
	}
	if _, code := v.begin(sh.Slug, "negativ", -1); code != 400 {
		t.Errorf("Negative Größe: %d", code)
	}
	if _, code := v.begin(sh.Slug, "zu viel", 3<<20+0); code != 200 {
		t.Errorf("Passt noch: %d", code)
	}
	if _, code := v.begin(sh.Slug, "einer mehr", 1); code != 409 {
		t.Errorf("Vierte Datei: %d", code)
	}
	// Whatever is cancelled makes room again. What has arrived counts until the owner says otherwise.
	if code, _ := w.do(x, sh.Slug, "DELETE", "", nil); code != 204 {
		t.Errorf("Abbrechen: %d", code)
	}
	if _, code := v.begin(sh.Slug, "wieder Platz", 1<<20); code != 409 {
		t.Errorf("Mehr als insgesamt erlaubt: %d", code)
	}
	small, code := v.begin(sh.Slug, "wieder Platz", 1)
	if code != 200 {
		t.Errorf("Nach dem Abbrechen: %d", code)
	}
	_ = small
	a.want(204, "DELETE", "/api/admin/files/"+u.ID, nil, nil)
	if _, code := v.begin(sh.Slug, "noch eine", 1); code != 409 {
		t.Errorf("Gelöschte Dateien geben Platz frei: %d", code)
	}
	var after linked
	if a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"resetReceived": true}, &after); after.Received.Files != 2 || after.Received.Open != 2 {
		t.Errorf("Nach dem Zurücksetzen: %+v", after.Received)
	}
	// No request without an end.
	for _, bad := range []map[string]any{{"maxTotal": 0}, {"maxFiles": 0}, {"maxFile": -1}} {
		a.want(400, "PATCH", "/api/admin/shares/"+sh.ID, bad, nil)
	}
	a.want(400, "POST", "/api/admin/shares", map[string]any{"name": "ohne Ordner", "kind": "request"}, nil)
}

func TestIdleUploadsMakeWay(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.shareFolder("request", "Eng", a.folder(nil, "E"), map[string]any{"maxFiles": 2})
	v := r.visitor()
	old, _ := v.begin(sh.Slug, "alt", 10)
	young, _ := v.begin(sh.Slug, "jung", 10)
	if _, code := v.begin(sh.Slug, "neu", 10); code != 409 {
		t.Fatalf("Zu früh verdrängt: %d", code)
	}
	r.touch(old.ID, -2*guestIdle)
	if _, code := v.begin(sh.Slug, "neu", 10); code != 200 {
		t.Fatalf("Ein stehen gebliebener Upload hält den Platz: %d", code)
	}
	if code, _ := v.do(old, sh.Slug, "GET", "", nil); code != 404 {
		t.Errorf("Der alte ist noch da: %d", code)
	}
	if exists(r.srv.uploadPath(old.ID)) {
		t.Error("Seine Datei liegt noch auf der Platte")
	}
	if code, _ := v.do(young, sh.Slug, "GET", "", nil); code != 200 {
		t.Errorf("Der junge ist weg: %d", code)
	}
	r.touch(young.ID, -guestUploadLife-time.Minute)
	r.srv.tidy(context.Background())
	if code, _ := v.do(young, sh.Slug, "GET", "", nil); code != 404 {
		t.Errorf("Nach einem Tag noch da: %d", code)
	}
}

func (r *rig) touch(upload string, by time.Duration) {
	r.t.Helper()
	if err := r.store.TouchUpload(context.Background(), upload, time.Now().Add(by).Unix()); err != nil {
		r.t.Fatal(err)
	}
}

func TestRequestKeepsTheReserve(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *config.Config, _ *Options) { c.ReserveBytes = 1 << 60 })
	a := r.admin()
	sh := a.shareFolder("request", "Voll", a.folder(nil, "E"), nil)
	if _, code := r.visitor().begin(sh.Slug, "a", 1); code != 507 {
		t.Fatalf("%d", code)
	}
}

// TestStalledPartsMakeRoom: a crowd that starts sending parts and stops must not keep a real sender out.
func TestStalledPartsMakeRoom(t *testing.T) {
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.shareFolder("request", "Begehrt", a.folder(nil, "E"), nil)
	u, _ := r.from(1).begin(sh.Slug, "a.bin", 1<<20)
	for i := range 140 {
		r.idleLine(100+i, "PUT /api/share/"+sh.Slug+"/uploads/"+u.ID+"/parts/0", "X-Upload-Token: "+u.Token+"\r\nContent-Length: 1048576\r\n")
		r.idleLine(300+i, "POST /api/share/"+sh.Slug+"/uploads", "Content-Type: application/json\r\nContent-Length: 100\r\n")
	}
	time.Sleep(1100 * time.Millisecond)
	v := r.from(5000)
	f := v.bring(sh.Slug, "echt.bin", noise(1000))
	v.finish(sh.Slug, f)
}

// ─── Sums, pictures, quick links, R2 ────────────────────────────────

func TestSumsByCountryAndDevice(t *testing.T) {
	t.Parallel()
	phone := "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148"
	for _, trusted := range []bool{true, false} {
		r := newRig(t, func(c *config.Config, o *Options) {
			if trusted {
				behindProxy(c, o)
			}
		})
		a := r.admin()
		sh := a.share("Zahlen", nil, a.upload("a.bin", noise(1000)))
		second := a.link(sh.ID, map[string]any{"name": "Zwei"})
		for i, country := range []string{"DE", "AT", "<script>"} {
			v := r.visitor()
			if trusted {
				v = r.from(i + 1)
			}
			v.header.Set("User-Agent", phone)
			v.header.Set("CF-IPCountry", country)
			v.want(200, "GET", "/api/share/"+second.Slug, nil, nil)
			v.get(strings.Replace(sh.link(0), sh.Slug, second.Slug, 1), nil)
		}
		var out struct{ Links, Countries, Devices []store.ValueSums }
		r.eventually("Alles gebucht", func() bool {
			a.want(200, "GET", "/api/admin/stats?days=7&share="+sh.ID, nil, &out)
			return len(out.Links) == 1 && out.Links[0].Bytes == 3000
		})
		if out.Links[0].Value != second.ID || out.Links[0].Views != 3 || len(out.Devices) != 1 || out.Devices[0].Value != "phone" || out.Devices[0].Downloads != 3 {
			t.Errorf("%+v", out)
		}
		countries := map[string]int64{}
		for _, c := range out.Countries {
			countries[c.Value] = c.Downloads
		}
		if want := map[bool]string{true: "map[:1 AT:1 DE:1]", false: "map[:3]"}[trusted]; fmt.Sprint(countries) != want {
			t.Errorf("Vertraut %v: %v", trusted, countries)
		}
	}
	for agent, want := range map[string]string{"curl/8.9": "tool", "Mozilla/5.0 (Windows NT 10.0)": "computer", "Mozilla/5.0 (Linux; Android 16; SM-X910)": "tablet",
		"Mozilla/5.0 (Linux; Android 16; Pixel 10) Mobile": "phone", "": "tool", "Mozilla/5.0 (compatible; Googlebot/2.1)": "tool"} {
		if got := deviceKind(agent); got != want {
			t.Errorf("%s: %s", agent, got)
		}
	}
}

func TestCardForMessengers(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Ein sehr langer Name für eine Freigabe, der über mehrere Zeilen geht 🎉 "+strings.Repeat("und weiter ", 12), map[string]any{"accent": "#112233"}, a.upload("a.bin", noise(1000)))
	v := r.visitor()
	_, page := v.get("/s/"+sh.Slug, nil)
	_, rest, found := strings.Cut(string(page), `og:image" content="http://localhost`)
	path, _, _ := strings.Cut(rest, `"`)
	if !found {
		t.Skip("Die Oberfläche ist nicht eingebaut")
	}
	res, raw := v.get(path, nil)
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil || res.StatusCode != 200 || img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 630 || len(raw) > 300_000 {
		t.Fatalf("%d, %d Bytes, %v", res.StatusCode, len(raw), err)
	}
	if to := os.Getenv("PARCELYARD_CARD"); to != "" { // to have a look at it
		os.WriteFile(to, raw, 0o600)
	}
	a.want(400, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"accent": "red;background:url(x)"}, nil)
}

func TestQuickLink(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	id := a.upload("foto.jpg", []byte("bild"))
	var one, two struct {
		testShare
		Name      string
		ExpiresAt int64
	}
	a.want(200, "POST", "/api/admin/shares/quick", map[string]any{"files": []string{id}}, &one)
	a.want(200, "POST", "/api/admin/shares/quick", map[string]any{"files": []string{id}}, &two)
	if days := time.Until(time.Unix(one.ExpiresAt, 0)).Hours() / 24; one.Name != "foto" || two.Name != "foto (2)" || days < 6.9 || days > 7 {
		t.Fatalf("%q %q, %.1f Tage", one.Name, two.Name, days)
	}
	if _, body := r.visitor().get(one.link(0), nil); string(body) != "bild" {
		t.Errorf("%s", body)
	}
	r.visitor().want(401, "POST", "/api/admin/shares/quick", map[string]any{"files": []string{id}}, nil)
	a.want(404, "POST", "/api/admin/shares/quick", map[string]any{"files": []string{"gibtesnicht"}}, nil)
}

func TestR2AsksTheLinkThatIsUsed(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	id := a.upload("groß.zip", noise(4000))
	sh := a.share("Gemischt", map[string]any{"password": "sesam öffne dich"}, id)
	time.Sleep(50 * time.Millisecond)
	if b.count() > 1 || r.ready(id) {
		t.Fatal("Eine Freigabe nur mit Passwort hat eine Kopie in R2")
	}
	open := a.link(sh.ID, nil)
	counted := a.link(sh.ID, map[string]any{"maxDownloads": 3})
	r.eventually("Kopie in R2", func() bool { return r.ready(id) })
	v := r.visitor()
	at := func(slug string) string { return strings.Replace(sh.link(0), sh.Slug, slug, 1) }
	if res, _ := v.get(at(open.Slug), nil); res.StatusCode != 302 {
		t.Errorf("Offener Link: %d", res.StatusCode)
	}
	if res, _ := v.get(at(counted.Slug), nil); res.StatusCode != 200 {
		t.Errorf("Link mit Höchstzahl: %d", res.StatusCode)
	}
	v.unlock(sh.Slug, "sesam öffne dich")
	if res, _ := v.get(sh.link(0), nil); res.StatusCode != 200 {
		t.Errorf("Link mit Passwort: %d", res.StatusCode)
	}
	a.want(200, "DELETE", "/api/admin/shares/"+sh.ID+"/links/"+open.ID, nil, nil)
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })

	// A shared folder brings its files along, and takes them back when they leave it.
	f := a.folder(nil, "Groß")
	a.shareFolder("folder", "Ordner", f, nil)
	a.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": f}, nil)
	r.eventually("Kopie aus dem Ordner", func() bool { return r.ready(id) })
	a.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": nil}, nil)
	r.eventually("Kopie wieder entfernt", func() bool { return b.count() == 0 })
}

func TestCookiesOfFolderFilesStayApart(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root := a.folder(nil, "Viele")
	for i := range 5 {
		a.uploadTo(root, fmt.Sprintf("%d.bin", i), noise(100+i))
	}
	sh := a.shareFolder("folder", "Viele", root, nil)
	v := r.visitor()
	var page struct{ Folder listing }
	v.want(200, "GET", "/api/share/"+sh.Slug, nil, &page)
	for _, f := range page.Folder.Files {
		v.get(f.URL, nil)
		v.get(f.URL, nil)
	}
	at, _ := url.Parse("https://localhost")
	if n := len(v.client.Jar.Cookies(at)); n != 0 {
		t.Errorf("%d Cookies werden überallhin geschickt", n)
	}
	var after linked
	a.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &after)
	if after.Links[0].DownloadCount != 5 {
		t.Errorf("%d statt 5 Downloads", after.Links[0].DownloadCount)
	}
}

// TestRunningZipIsShown: the archive belongs to no single file, and it is loaded over a further link.
func TestRunningZipIsShown(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root := a.folder(nil, "Reise")
	a.uploadTo(root, "a.bin", noise(20<<20))
	sh := a.shareFolder("folder", "Norwegen", root, nil)
	l := a.link(sh.ID, map[string]any{"name": "Forum"})
	res := r.visitor().request("GET", "/d/"+l.Slug+"/zip/"+root+"/x.zip", nil, nil)
	defer res.Body.Close()
	io.CopyN(io.Discard, res.Body, 1<<20)
	x := a.waitTransfer("download", true)
	if x.Name != "Norwegen.zip" || x.Share != "Norwegen" || x.Size < 20<<20 || x.Done < 1<<20 {
		t.Fatalf("%+v", x)
	}
	a.want(204, "DELETE", "/api/admin/transfers/download/"+x.ID, nil, nil)
	if _, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatal("Das ZIP lief zu Ende")
	}
	a.waitTransfer("download", false)
}

func TestFileKnowsTheFolderSharesItIsIn(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root := a.folder(nil, "Reise")
	id := a.uploadTo(a.folder(root, "Tag 1"), "a.txt", []byte("a"))
	outside := a.upload("b.txt", []byte("b"))
	a.shareFolder("folder", "Norwegen", root, nil)
	var in, not []struct{ Name string }
	a.want(200, "GET", "/api/admin/files/"+id+"/shares", nil, &in)
	a.want(200, "GET", "/api/admin/files/"+outside+"/shares", nil, &not)
	if len(in) != 1 || in[0].Name != "Norwegen" || len(not) != 0 {
		t.Fatalf("%+v %+v", in, not)
	}
}
