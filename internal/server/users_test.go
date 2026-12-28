package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type invitation struct {
	URL       string
	ExpiresAt int64
}

func (i invitation) code() string { _, c, _ := strings.Cut(i.URL, "#"); return c }

func (v *visitor) answer(method, path string, in string) (int, string) {
	v.rig.t.Helper()
	res := v.request(method, path, strings.NewReader(in), map[string]string{"Content-Type": "application/json"})
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

func (v *visitor) signIn(name, password string) (int, string) {
	v.rig.t.Helper()
	return v.answer("POST", "/api/admin/login", `{"name":"`+name+`","password":"`+password+`"}`)
}

// TestInvitationWorksOnce opens the same link many times at the same moment.
func TestInvitationWorksOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	var link invitation
	admin.want(200, "POST", "/api/admin/users", obj{"name": " Anna ", "role": "member", "quota": 1000}, &link)
	if !strings.HasPrefix(link.URL, "http://localhost/admin/invite#") || time.Until(time.Unix(link.ExpiresAt, 0)).Round(time.Hour) != 7*24*time.Hour {
		t.Fatalf("%+v", link)
	}
	var about struct{ Name, Role string }
	if r.visitor().want(200, "POST", "/api/admin/invite", obj{"code": link.code()}, &about); about.Name != "anna" || about.Role != "member" {
		t.Fatalf("%+v", about)
	}
	// Looking at it and a password that is too short do not use it up.
	r.visitor().want(400, "POST", "/api/admin/invite/accept", obj{"code": link.code(), "password": "zu kurz"}, nil)
	var good atomic.Int64
	var wg sync.WaitGroup
	for range 6 {
		v := r.visitor()
		wg.Go(func() {
			switch code, raw := v.answer("POST", "/api/admin/invite/accept", `{"code":"`+link.code()+`","password":"`+testPassword+`"}`); code {
			case 204:
				good.Add(1)
				if code, _ := v.answer("GET", "/api/admin/browse", ""); code != 200 {
					t.Errorf("Nach der Einladung: %d", code)
				}
			case 403:
			default:
				t.Errorf("%d %s", code, raw)
			}
		})
	}
	wg.Wait()
	if good.Load() != 1 {
		t.Fatalf("Die Einladung ging %d Mal", good.Load())
	}
	r.visitor().want(403, "POST", "/api/admin/invite", obj{"code": link.code()}, nil)
	admin.want(409, "POST", "/api/admin/users", obj{"name": "anna", "role": "member", "quota": 1000}, nil)
	for _, name := range []string{"", "a", "parcelyard", "Admin", "zwei wörter", "../x", strings.Repeat("x", 33)} {
		admin.want(400, "POST", "/api/admin/users", obj{"name": name, "role": "member", "quota": 1000}, nil)
	}
	for _, in := range []obj{{"name": "xx", "role": "admin", "quota": 1}, {"name": "xx", "role": "member", "quota": 0}, {"name": "xx", "role": "member"}, {"name": "xx", "quota": 5}} {
		admin.want(400, "POST", "/api/admin/users", in, nil)
	}
}

func TestInvitationEnds(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	var first, second invitation
	admin.want(200, "POST", "/api/admin/users", obj{"name": "anna", "role": "member", "quota": 1000}, &first)
	u, _ := r.store.UserByName(context.Background(), "anna")
	refused := func(what string, link invitation) {
		t.Helper()
		for _, path := range []string{"/invite", "/invite/accept", "/invite/passkey/begin"} {
			in := `{"code":"` + link.code() + `"}`
			if path == "/invite/accept" {
				in = `{"code":"` + link.code() + `","password":"` + testPassword + `"}`
			}
			if code, _ := r.visitor().answer("POST", "/api/admin"+path, in); code != 403 {
				t.Errorf("%s %s: %d", what, path, code)
			}
		}
	}
	admin.want(200, "POST", "/api/admin/users/"+u.ID+"/invite", obj{}, &second)
	refused("Durch eine neue ersetzt", first)
	admin.want(204, "DELETE", "/api/admin/users/"+u.ID+"/invite", nil, nil)
	refused("Zurückgezogen", second)
	admin.want(200, "POST", "/api/admin/users/"+u.ID+"/invite", obj{}, &second)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"locked": true}, nil)
	refused("Gesperrt", second)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"locked": false}, nil)
	r.visitor().want(204, "POST", "/api/admin/invite/accept", obj{"code": second.code(), "password": testPassword}, nil)

	// A new link for an account in use replaces every way in that was there.
	old := r.visitor()
	if code, _ := old.signIn("anna", testPassword); code != 204 {
		t.Fatal(code)
	}
	key := softKeyOf(t, r, u)
	admin.want(200, "POST", "/api/admin/users/"+u.ID+"/invite", obj{}, &second)
	old.want(200, "GET", "/api/admin/browse", nil, nil) // nothing happens until it is used
	r.visitor().want(204, "POST", "/api/admin/invite/accept", obj{"code": second.code(), "password": "das ganz neue Passwort"}, nil)
	old.want(401, "GET", "/api/admin/browse", nil, nil)
	if code, _ := r.visitor().signIn("anna", testPassword); code != 403 {
		t.Errorf("Altes Passwort: %d", code)
	}
	v := r.visitor()
	var b begun
	v.want(200, "POST", "/api/admin/login/passkey/begin", nil, &b)
	v.want(403, "POST", "/api/admin/login/passkey/finish", key.answer(t, r, b), nil)
}

// TestSignInTellsNothing: unknown names, wrong passwords, locked accounts and those without a password look the same and
// are slowed down the same.
func TestSignInTellsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	admin := r.admin()
	_, anna := r.member(admin, "anna", "member", 1000)
	_, ben := r.member(admin, "ben", "member", 1000)
	admin.want(204, "PATCH", "/api/admin/users/"+ben.ID, obj{"locked": true}, nil)
	admin.want(200, "POST", "/api/admin/users", obj{"name": "carl", "role": "member", "quota": 1000}, nil)
	var first []string
	for i, x := range [][2]string{{"gibtesnicht", testPassword}, {"anna", "falsch"}, {"ben", passwordOf("ben")}, {"carl", ""}, {"carl", testPassword}} {
		v := r.from(100 + i)
		var got []string
		for range 9 {
			code, raw := v.signIn(x[0], x[1])
			if code == 429 {
				raw = "gebremst"
			}
			got = append(got, raw)
			if len(v.client.Jar.Cookies(must(url.Parse("https://localhost")))) != 0 {
				t.Errorf("%s bekommt ein Cookie", x[0])
			}
		}
		if n := slices.Index(got, "gebremst"); n < 5 { // the waits double, so it may let one more pass on a slow machine
			t.Errorf("%s: gebremst ab %d: %v", x[0], n, got)
		}
		if first = append(first, got[0]); got[0] != first[0] {
			t.Errorf("%s antwortet anders: %s statt %s", x[0], got[0], first[0])
		}
	}
	// The same work as well. The median of a few, on a machine that may be busy, so only a large gap counts.
	took := func(name string) time.Duration {
		var all []time.Duration
		for i := range 7 {
			v, at := r.from(200+i+len(name)*10), time.Now()
			v.signIn(name, "falsch")
			all = append(all, time.Since(at))
		}
		slices.Sort(all)
		return all[len(all)/2]
	}
	known, unknown := took("anna"), took("niemandem")
	if ratio := float64(known) / float64(unknown); ratio < 0.4 || ratio > 2.5 {
		t.Errorf("Bekannter Name %v, unbekannter %v", known, unknown)
	}
	if code, _ := r.from(300).signIn(" ANNA ", passwordOf("anna")); code != 204 {
		t.Errorf("Richtiges Passwort: %d", code)
	}
	if u, _ := r.store.User(context.Background(), anna.ID); u.LastLogin != time.Now().Format(time.DateOnly) {
		t.Errorf("Letzte Anmeldung: %q", u.LastLogin)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// TestGuessingMembersDoesNotTouchTheAdmin: strangers use up everything there is for members.
func TestGuessingMembersDoesNotTouchTheAdmin(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1000)
	for i := range 60 {
		r.srv.userAll.Take("x")
		if code, _ := r.from(i).signIn("anna", "falsch"); code == 429 {
			break
		} else if i == 59 {
			t.Fatal("Raten von vielen Adressen wird nicht gebremst")
		}
	}
	// The owner comes in from an address nobody knows, with and without a name.
	for i, name := range []string{"", "parcelyard"} {
		if code, raw := r.from(1000+i).signIn(name, testPassword); code != 204 {
			t.Errorf("Der Admin als %q: %d %s", name, code, raw)
		}
	}
	// So does the member on a device that has been in before.
	if code, raw := anna.signIn("anna", passwordOf("anna")); code != 204 {
		t.Errorf("Das bekannte Gerät: %d %s", code, raw)
	}
	// While strangers check passwords, there is room left. Those that do not fit are told to come back.
	for range cap(r.srv.queue) {
		r.srv.queue <- struct{}{}
	}
	r.srv.turn <- struct{}{}
	if code, _ := r.from(2000).signIn("niemand", "falsch"); code != 503 {
		t.Errorf("Volle Schlange: %d", code)
	}
	if code, _ := r.from(2001).signIn("", testPassword); code != 204 {
		t.Errorf("Der Admin bei voller Schlange: %d", code)
	}
}

// TestMembersDeviceIsNoKeyToTheAdmin: a known device has a limit of its own. A member could make as many as he likes, so
// they must not count when somebody guesses the password of the admin, nor that of another account.
func TestMembersDeviceIsNoKeyToTheAdmin(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	admin := r.admin()
	anna, a := r.member(admin, "anna", "member", 1000)
	_, b := r.member(admin, "ben", "member", 1000)
	at := must(url.Parse("https://localhost"))
	req, _ := http.NewRequest("GET", r.http.URL, nil)
	for _, c := range anna.client.Jar.Cookies(at) {
		req.AddCookie(c)
		req.AddCookie(&http.Cookie{Name: "__Host-parcelyard_device", Value: c.Value})
	}
	req = req.WithContext(Through(TunnelDoor)(req.Context(), nil))
	if r.srv.device(req) != "" || r.srv.userDevice(req, b.ID) != "" || r.srv.userDevice(req, a.ID) == "" {
		t.Fatal("Das Gerät von anna gilt für andere, oder nicht für sie")
	}
}

func TestMemberSignsInWithPasskey(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	admin := r.admin()
	newSoftKey(t, r)
	_, u := r.member(admin, "anna", "member", 1000)
	k := softKeyOf(t, r, u)
	enter := func() (*visitor, int) {
		v := r.visitor()
		var b begun
		v.want(200, "POST", "/api/admin/login/passkey/begin", nil, &b)
		res := v.request("POST", "/api/admin/login/passkey/finish", jsonBody(k.answer(t, r, b)), map[string]string{"Content-Type": "application/json"})
		res.Body.Close()
		return v, res.StatusCode
	}
	v, code := enter()
	var who struct {
		Name, Role string
		SignedIn   bool
	}
	if v.want(200, "GET", "/api/admin/status", nil, &who); code != 204 || who.Name != "anna" || who.Role != "member" || !who.SignedIn {
		t.Fatalf("%d %+v", code, who)
	}
	v.want(403, "GET", "/api/admin/users", nil, nil)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"locked": true}, nil)
	if _, code := enter(); code != 403 {
		t.Errorf("Gesperrt, mit Passkey: %d", code)
	}
}

func jsonBody(v any) io.Reader { return bytes.NewReader(must(jsonOf(v))) }

// TestRoleHoldsAtOnce changes the role while sessions and keys exist.
func TestRoleHoldsAtOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, u := r.member(admin, "anna", "member", 1<<20)
	file := anna.put("", "a.txt", []byte("Inhalt"), false)
	key := r.visitor()
	var made struct{ Secret string }
	anna.want(200, "POST", "/api/admin/keys", obj{"name": "x", "scope": "full"}, &made)
	key.key = made.Secret
	try := func(change int) {
		t.Helper()
		for _, v := range []*visitor{anna, key} {
			v.want(200, "GET", "/api/admin/files/"+file, nil, nil)
			if _, raw := v.get("/api/admin/files/"+file+"/download", nil); string(raw) != "Inhalt" {
				t.Errorf("Laden: %s", raw)
			}
			v.want(change, "PATCH", "/api/admin/files/"+file, obj{"name": "b.txt"}, nil)
			v.want(403, "GET", "/api/admin/storage", nil, nil)
		}
	}
	try(204)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"role": "reader"}, nil)
	try(403)
	anna.want(403, "POST", "/api/admin/keys", obj{"name": "x", "scope": "full"}, nil)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"role": "member"}, nil)
	try(204)
}

func (r *rig) used(admin *visitor, name string) int64 {
	r.t.Helper()
	var all []store.User
	admin.want(200, "GET", "/api/admin/users", nil, &all)
	for _, u := range all {
		if u.Name == name {
			return u.Used
		}
	}
	r.t.Fatal("kein Account " + name)
	return 0
}

func TestQuota(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, u := r.member(admin, "anna", "member", 1000)
	data := bytes.Repeat([]byte("x"), 300)
	start := func(want int, size int) string {
		t.Helper()
		var up store.Upload
		anna.want(want, "POST", "/api/admin/uploads", obj{"name": "neu.bin", "size": size}, &up)
		return up.ID
	}
	first := anna.put("", "a.bin", data, false)
	start(507, 701)
	anna.put("", "a.bin", data, true) // the earlier content still counts
	if n := r.used(admin, "anna"); n != 600 {
		t.Fatalf("Belegt: %d", n)
	}
	start(507, 401)
	open := start(200, 400) // an open upload counts with its full size
	start(507, 1)
	anna.want(204, "DELETE", "/api/admin/uploads/"+open, nil, nil)
	var l struct{ Files []store.File }
	anna.want(200, "GET", "/api/admin/browse", nil, &l)
	anna.want(204, "DELETE", "/api/admin/files/"+l.Files[0].ID, nil, nil)
	if n := r.used(admin, "anna"); n != 600 { // the trash and what belongs to it
		t.Fatalf("Belegt mit Papierkorb: %d (%s)", n, first)
	}
	start(507, 401)
	anna.want(204, "DELETE", "/api/admin/trash", nil, nil)
	if n := r.used(admin, "anna"); n != 0 {
		t.Fatalf("Belegt danach: %d", n)
	}

	// Many at the same moment do not get past it together.
	var good atomic.Int64
	var wg sync.WaitGroup
	var ids sync.Map
	for range 12 {
		wg.Go(func() {
			code, raw := anna.answer("POST", "/api/admin/uploads", `{"name":"p.bin","size":300}`)
			if code == 200 {
				good.Add(1)
				ids.Store(raw[7:33], true)
			} else if code != 507 {
				t.Errorf("%d %s", code, raw)
			}
		})
	}
	wg.Wait()
	if good.Load() != 3 {
		t.Fatalf("%d Uploads zu 300 Byte in 1000 Byte", good.Load())
	}
	ids.Range(func(id, _ any) bool {
		anna.want(204, "DELETE", "/api/admin/uploads/"+id.(string), nil, nil)
		return true
	})

	// The limit goes down while something is on its way.
	id := start(200, 300)
	anna.putPart(id, 0, data, "")
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"quota": 299}, nil)
	anna.want(507, "POST", "/api/admin/uploads/"+id+"/complete", obj{}, nil)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"quota": 300}, nil)
	anna.want(202, "POST", "/api/admin/uploads/"+id+"/complete", obj{}, nil)
	if up := anna.waitUpload(id); up.State != "done" {
		t.Fatal(up.State)
	}

	// The admin has no limit, and what members have is none of his business there.
	admin.put("", "gross.bin", bytes.Repeat([]byte("y"), 5000), false)
	var system struct{ Files, Used, Free, Quota int64 }
	if anna.want(200, "GET", "/api/admin/system", nil, &system); system.Files != 1 || system.Used != 300 || system.Free != 0 || system.Quota != 300 {
		t.Errorf("%+v", system)
	}
}

// TestQuotaHoldsForRequests: strangers cannot bring more than fits, do not hear why, and cannot keep the room taken.
func TestQuotaHoldsForRequests(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1000)
	var f store.Folder
	anna.want(200, "POST", "/api/admin/folders", obj{"name": "Eingang"}, &f)
	var sh testShare
	anna.want(200, "POST", "/api/admin/shares", obj{"name": "Bitte", "kind": "request", "folder": f.ID}, &sh)
	begin := func(size int) (int, string) {
		return r.visitor().answer("POST", "/api/share/"+sh.Slug+"/uploads", string(must(jsonOf(obj{"name": "x.bin", "size": size}))))
	}
	if code, raw := begin(1001); code != 409 || !strings.Contains(raw, "request_full") {
		t.Fatalf("%d %s", code, raw)
	}
	code, raw := begin(900)
	if code != 200 {
		t.Fatalf("%d %s", code, raw)
	}
	if code, _ := begin(200); code != 409 {
		t.Fatalf("Zu viel: %d", code)
	}
	anna.want(507, "POST", "/api/admin/uploads", obj{"name": "eigen.bin", "size": 200}, nil)
	// It never came. After a while it makes way, for the owner and for others.
	id := raw[7:33]
	if err := r.store.TouchUpload(context.Background(), id, time.Now().Add(-guestIdle-time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}
	anna.want(507, "POST", "/api/admin/uploads", obj{"name": "eigen.bin", "size": 1001}, nil)
	if _, err := r.store.Upload(context.Background(), id); err != nil {
		t.Fatal("Verworfen, obwohl es nichts genützt hat")
	}
	anna.want(200, "POST", "/api/admin/uploads", obj{"name": "eigen.bin", "size": 200}, nil)
	if _, err := r.store.Upload(context.Background(), id); err == nil {
		t.Fatal("Der liegen gebliebene Upload ist noch da")
	}
}

// TestLockedAccount: sessions, keys and running downloads end at once, shares only if the admin says so.
func TestLockedAccount(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, u := r.member(admin, "anna", "member", 1<<30)
	file := anna.put("", "gross.bin", noise(30<<20), false)
	open, closed := anna.share("offen", nil, file), anna.share("zu", obj{"locked": true}, file)
	anna.want(200, "POST", "/api/admin/shares/"+open.ID+"/links", obj{"name": "zwei"}, nil)
	status := func(want int, slugs ...string) {
		t.Helper()
		for _, s := range slugs {
			if res, _ := r.visitor().get("/api/share/"+s, nil); res.StatusCode != want {
				t.Errorf("Freigabe: %d statt %d", res.StatusCode, want)
			}
		}
	}
	sh, _ := r.store.Share(context.Background(), open.ID)
	links := []string{sh.Links[0].Slug, sh.Links[1].Slug}
	res := anna.request("GET", "/api/admin/files/"+file+"/download", nil, nil)
	defer res.Body.Close()
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"locked": true}, nil)
	if n, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Errorf("Der laufende Download ging weiter, %d Byte", n)
	}
	anna.want(401, "GET", "/api/admin/browse", nil, nil)
	status(200, links...)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"sharesLocked": true}, nil)
	status(403, append(links, closed.Slug)...)
	offers, err := r.store.Offers(context.Background()) // what decides about copies in R2
	if err != nil || len(offers) != 3 || slices.ContainsFunc(offers, func(o store.Offer) bool { return !o.Locked }) {
		t.Errorf("R2 dürfte noch ausliefern: %+v %v", offers, err)
	}
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"locked": false}, nil)
	anna.want(401, "GET", "/api/admin/browse", nil, nil) // the old session does not come back
	if code, _ := anna.signIn("anna", passwordOf("anna")); code != 204 {
		t.Fatal(code)
	}
	// The member cannot open them, and changing something does not turn the lock into one of his own.
	anna.want(200, "PATCH", "/api/admin/shares/"+open.ID, obj{"locked": false, "description": "neu"}, nil)
	status(403, links...)
	admin.want(204, "PATCH", "/api/admin/users/"+u.ID, obj{"sharesLocked": false}, nil)
	status(200, links...)
	status(403, closed.Slug)
}

func TestDeletedAccount(t *testing.T) {
	t.Parallel()
	for _, files := range []string{"keep", "trash"} {
		t.Run(files, func(t *testing.T) {
			r := newRig(t, nil)
			admin := r.admin()
			anna, u := r.member(admin, "anna", "member", 1<<30)
			ben, _ := r.member(admin, "ben", "member", 1<<30)
			a, b := r.world(anna, "anna"), r.world(ben, "ben")
			before := r.seen(ben, b)
			var tag store.Tag // one with the same name as the admin has
			anna.want(200, "POST", "/api/admin/tags", obj{"name": "Gleich"}, &tag)
			anna.want(204, "POST", "/api/admin/files/tags", obj{"files": []string{a.file}, "add": []string{tag.ID}}, nil)
			admin.want(200, "POST", "/api/admin/tags", obj{"name": "gleich"}, nil)
			admin.want(200, "POST", "/api/admin/folders", obj{"name": "Account anna"}, nil)
			key := r.visitor()
			key.key = a.secret
			admin.want(400, "DELETE", "/api/admin/users/"+u.ID, nil, nil)
			admin.want(204, "DELETE", "/api/admin/users/"+u.ID+"?files="+files, nil, nil)

			for _, v := range []*visitor{anna, key} {
				v.want(401, "GET", "/api/admin/browse", nil, nil)
			}
			if code, _ := r.visitor().signIn("anna", passwordOf("anna")); code != 403 {
				t.Errorf("Anmeldung: %d", code)
			}
			for _, slug := range []string{a.slug, a.slug2} {
				if res, _ := r.visitor().get("/api/share/"+slug, nil); res.StatusCode != 404 {
					t.Errorf("Der Link geht noch: %d", res.StatusCode)
				}
			}
			var bin struct{ Files []store.Trashed }
			admin.want(200, "GET", "/api/admin/trash", nil, &bin)
			want := map[string]int{"keep": 1, "trash": 2}[files] // what was in the trash before, and the file
			if len(bin.Files) != want {
				t.Fatalf("Papierkorb: %+v", bin.Files)
			}
			for _, f := range bin.Files {
				if f.Path[0] != "Account anna (2)" {
					t.Errorf("%+v", f)
				}
				admin.want(204, "POST", "/api/admin/trash/"+f.ID+"/restore", nil, nil)
			}
			_, raw := admin.get("/api/admin/files/"+a.file+"/download", nil)
			if sum(raw) != a.sha {
				t.Errorf("Die Datei: %s", raw)
			}
			var found struct {
				Files []struct {
					Tags []string
					Path []store.Step
				}
			}
			if admin.want(200, "GET", "/api/admin/search?q=Datei+von+anna", nil, &found); len(found.Files) != 1 || len(found.Files[0].Tags) != 2 || found.Files[0].Path[0].Name != "Account anna (2)" {
				t.Errorf("%+v", found)
			}
			var tags []store.Tag
			if admin.want(200, "GET", "/api/admin/tags", nil, &tags); len(tags) != 2 {
				t.Errorf("%+v", tags)
			}
			var shares []testShare
			if admin.want(200, "GET", "/api/admin/shares", nil, &shares); len(shares) != 0 {
				t.Errorf("Freigaben beim Admin: %+v", shares)
			}
			if left, _ := os.ReadDir(filepath.Join(r.cfg.DataDir, "covers")); len(left) != 1 {
				t.Errorf("%d Titelbilder", len(left))
			}
			if now := r.seen(ben, b); now != before {
				t.Error("Bei ben ist etwas anders")
			}
		})
	}
}

// TestTransfersHideNames: the admin sees that something is running for an account, but not what.
func TestTransfersHideNames(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1<<30)
	file := anna.put("", "geheim.bin", noise(30<<20), false)
	sh := anna.share("Geheime Freigabe", nil, file)
	for _, v := range []func() *http.Response{
		func() *http.Response { return anna.request("GET", "/api/admin/files/"+file+"/download", nil, nil) },
		func() *http.Response { return r.visitor().request("GET", sh.link(0), nil, nil) },
	} {
		res := v()
		defer res.Body.Close()
	}
	var up store.Upload
	anna.want(200, "POST", "/api/admin/uploads", obj{"name": "geheimer Upload", "size": 5}, &up)
	anna.putPart(up.ID, 0, []byte("12345"), "")
	_, raw := admin.get("/api/admin/transfers", nil)
	if strings.Contains(strings.ToLower(string(raw)), "geheim") || strings.Count(string(raw), `"account":"anna"`) != 3 {
		t.Fatalf("%s", raw)
	}
	_, raw = admin.get("/api/admin/storage", nil)
	if strings.Contains(string(raw), "geheim") {
		t.Errorf("Speicherseite: %s", raw)
	}
}

// TestTreesKnowAccounts: export has every area in a folder of its own, einlesen can bring files into one.
func TestTreesKnowAccounts(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	reader, _ := r.member(admin, "leser", "reader", 1<<20)
	admin.want(200, "POST", "/api/admin/folders", obj{"name": "Account leser"}, nil)
	source := t.TempDir()
	os.MkdirAll(filepath.Join(source, "Bilder"), 0o700)
	os.WriteFile(filepath.Join(source, "Bilder", "a.txt"), []byte("hallo"), 0o600)
	if _, err := Import(context.Background(), r.cfg, r.store, source, "niemand", nil, "", nil); err == nil {
		t.Error("Ein Konto, das es nicht gibt")
	}
	if rep, err := Import(context.Background(), r.cfg, r.store, source, "leser", []string{"Alt"}, "", nil); err != nil || rep.Files != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	var hits struct {
		Files []struct{ ID string }
	}
	for v, want := range map[*visitor]int{reader: 1, admin: 0} {
		if v.want(200, "GET", "/api/admin/search?q=a.txt", nil, &hits); len(hits.Files) != want {
			t.Errorf("%d Treffer statt %d", len(hits.Files), want)
		}
	}
	if n := r.used(admin, "leser"); n != 5 {
		t.Errorf("Belegt: %d", n)
	}
	target := t.TempDir()
	if rep, err := Export(context.Background(), r.cfg, r.store, target, false, nil); err != nil || len(rep.Problems) != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
	if raw, err := os.ReadFile(filepath.Join(target, "Account leser (2)", "Alt", "Bilder", "a.txt")); string(raw) != "hallo" {
		t.Errorf("%s %v", raw, err)
	}
}

// TestLookingAtOnesOwnShareIsNoVisit, but looking at that of someone else is.
func TestLookingAtOnesOwnShareIsNoVisit(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	anna, _ := r.member(admin, "anna", "member", 1<<20)
	sh := anna.share("s", nil, anna.put("", "a.txt", []byte("a"), false))
	for _, v := range []*visitor{anna, admin} {
		v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)
	}
	var stats struct{ Shares []store.ShareSums }
	if anna.want(200, "GET", "/api/admin/stats", nil, &stats); len(stats.Shares) != 1 || stats.Shares[0].Views != 1 || stats.Shares[0].Name != "s" {
		t.Errorf("%+v", stats)
	}
}
