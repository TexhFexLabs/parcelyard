package server

import (
	"bytes"
	"strings"
	"testing"
)

type givenList struct {
	Items  []givenView
	Others bool
}

func (l givenList) names() string {
	var out []string
	for _, x := range l.Items {
		out = append(out, x.From+":"+x.Name)
	}
	return strings.Join(out, " ")
}

func (v *visitor) given() (l givenList) {
	v.rig.t.Helper()
	v.want(200, "GET", "/api/admin/given", nil, &l)
	return
}

func (v *visitor) give(want int, kind, id string, to ...string) {
	v.rig.t.Helper()
	v.want(want, "PUT", "/api/admin/"+kind+"s/"+id+"/given", obj{"to": append([]string{}, to...)}, nil)
}

func TestGivingFilesToOthers(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	admin := r.admin()
	if admin.given().Others {
		t.Error("nobody is there yet")
	}
	const room = 1 << 30
	anna, annaIs := r.member(admin, "anna", "member", room)
	ben, benIs := r.member(admin, "ben", "member", room)
	reader, _ := r.member(admin, "reader", "reader", room)

	top := anna.folder(nil, "Vacation")
	below := anna.folder(top, "Day 1")
	beside := anna.folder(nil, "Private")
	data := []byte("a picture from the road")
	inside, deep, secret := anna.uploadTo(top, "plan.txt", data), anna.uploadTo(below, "beach.txt", data), anna.uploadTo(beside, "diary.txt", data)
	loose := anna.upload("alone.txt", data)

	open := func(v *visitor, want int, files ...string) {
		t.Helper()
		for _, id := range files {
			for _, what := range []string{"download", "preview"} {
				res, body := v.get("/api/admin/given/files/"+id+"/"+what, nil)
				if res.StatusCode != want || want == 200 && !bytes.Contains(body, data) {
					t.Errorf("%s of %s: %d instead of %d", what, id, res.StatusCode, want)
				}
			}
		}
	}
	look := func(v *visitor, want int, folder string) (f publicFolder) {
		t.Helper()
		if want == 200 {
			v.want(200, "GET", "/api/admin/given/folders/"+folder, nil, &f)
		} else {
			v.want(want, "GET", "/api/admin/given/folders/"+folder, nil, nil)
		}
		return
	}

	// Only one account.
	anna.give(204, "folder", top, benIs.ID)
	if got := ben.given(); got.names() != "anna:Vacation" || !got.Others || got.Items[0].Items != 2 {
		t.Errorf("%+v", got)
	}
	open(ben, 200, inside, deep)
	open(ben, 404, secret, loose)
	if f := look(ben, 200, below); len(f.Path) != 2 || f.Path[0].Name != "Vacation" || len(f.Files) != 1 || f.Files[0].URL != "/api/admin/given/files/"+deep+"/download" {
		t.Errorf("%+v", f)
	}
	look(ben, 404, beside)
	look(ben, 404, annaIs.Home)
	for _, v := range []*visitor{admin, reader, anna} {
		open(v, 404, inside)
		look(v, 404, top)
		if v.given().names() != "" {
			t.Error("somebody else sees it")
		}
	}
	// It may be looked at, nothing else.
	for _, path := range []string{"/files/" + inside, "/folders/" + top} {
		ben.want(404, "PATCH", "/api/admin"+path, obj{"name": "mine"}, nil)
		ben.want(404, "DELETE", "/api/admin"+path, nil, nil)
		ben.want(404, "PUT", "/api/admin"+path+"/given", obj{"to": []string{"all"}}, nil)
	}
	ben.want(404, "GET", "/api/admin/files/"+inside+"/download", nil, nil)
	ben.want(404, "GET", "/api/admin/browse?folder="+top, nil, nil)
	ben.want(404, "POST", "/api/admin/shares/quick", obj{"files": []string{inside}}, nil)

	// New content for a file that is shared stays shared.
	list := anna.uploadTo(beside, "list.txt", []byte("an old list"))
	anna.give(204, "file", list, benIs.ID)
	list = anna.put(beside, "list.txt", data, true)
	open(ben, 200, list)
	anna.give(204, "file", list)
	open(ben, 404, list)

	// Everybody, also those who only look, the admin, and whoever comes later.
	anna.give(204, "file", loose, "all", benIs.ID)
	later, _ := r.member(admin, "later", "member", room)
	for _, v := range []*visitor{admin, ben, reader, later} {
		if open(v, 200, loose); !strings.Contains(v.given().names(), "anna:alone.txt") {
			t.Error(v.given().names())
		}
	}
	var to struct{ To []string }
	if anna.want(200, "GET", "/api/admin/files/"+loose+"/given", nil, &to); len(to.To) != 1 || to.To[0] != "all" {
		t.Error(to)
	}
	var l struct{ Given []string }
	if anna.want(200, "GET", "/api/admin/browse", nil, &l); len(l.Given) != 2 {
		t.Error("the list does not show what is given", l)
	}

	// The admin gives and gets as well.
	own := admin.upload("bylaws.txt", data)
	admin.give(204, "file", own, annaIs.ID)
	anna.give(204, "file", secret, "admin")
	open(anna, 200, own)
	open(ben, 404, own)
	open(admin, 200, secret)
	if got := anna.given().names(); got != ":bylaws.txt" {
		t.Error(got)
	}

	anna.give(400, "file", loose, "missing")
	anna.give(400, "file", loose, annaIs.ID)
	reader.want(403, "GET", "/api/admin/people", nil, nil)
	var people []person
	if anna.want(200, "GET", "/api/admin/people", nil, &people); len(people) != 4 || people[0].ID != "admin" {
		t.Errorf("%+v", people)
	}

	// Moved out of the folder, thrown away, taken back: over at once.
	anna.want(204, "PATCH", "/api/admin/files/"+inside, obj{"move": true, "folder": beside}, nil)
	open(ben, 404, inside)
	anna.want(204, "DELETE", "/api/admin/files/"+loose, nil, nil)
	open(ben, 404, loose)
	open(ben, 200, deep)
	anna.give(204, "folder", top)
	open(ben, 404, deep)

	// A locked account gives nothing, and what a deleted one has given does not live on as the admin's.
	anna.give(204, "folder", top, "all")
	open(ben, 200, deep)
	for _, lock := range []string{"locked", "sharesLocked"} {
		admin.want(204, "PATCH", "/api/admin/users/"+annaIs.ID, obj{lock: true}, nil)
		if open(ben, 404, deep); strings.Contains(ben.given().names(), "Vacation") {
			t.Error(lock, ben.given().names())
		}
		admin.want(204, "PATCH", "/api/admin/users/"+annaIs.ID, obj{lock: false}, nil)
	}
	open(ben, 200, deep)
	admin.want(204, "DELETE", "/api/admin/users/"+annaIs.ID+"?files=keep", nil, nil)
	open(ben, 404, deep)
	look(ben, 404, top)
	if got := ben.given().names(); got != "" {
		t.Error(got)
	}
	// An API key for uploads only gets nowhere.
	key := r.visitor()
	key.key = r.world(ben, "ben").uploadKey
	key.want(403, "GET", "/api/admin/given", nil, nil)
}
