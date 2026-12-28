package server

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// slowPart sends the first bytes of a part and holds the rest back until rest is closed. It returns once the server
// has the part in hand.
func (r *rig) slowPart(v *visitor, u *store.Upload, part string, first, last []byte) (rest func() int) {
	r.t.Helper()
	body, feed := io.Pipe()
	req, _ := http.NewRequest("PUT", r.http.URL+"/api/admin/uploads/"+u.ID+"/parts/"+part, body)
	req.Host = "localhost"
	req.ContentLength = int64(len(first) + len(last))
	req.Header.Set("X-Parcelyard", "1")
	code := make(chan int, 1)
	go func() {
		res, err := v.client.Do(req)
		if err != nil {
			code <- 0
			return
		}
		res.Body.Close()
		code <- res.StatusCode
	}()
	if _, err := feed.Write(first); err != nil {
		r.t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	r.t.Cleanup(func() { feed.Close() })
	return func() int {
		feed.Write(last)
		feed.Close()
		return <-code
	}
}

// What has been checked must not change any more: no part may still be on its way when the check begins.
func TestCheckedFileCannotChange(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(1 << 20)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "a.bin", "size": len(data)}, &u)
	if code := a.putPart(u.ID, 0, data, ""); code != 200 {
		t.Fatalf("Teil: %d", code)
	}
	evil := bytes.Repeat([]byte("x"), len(data))
	copy(evil, data[:1000]) // the start is the same, so the check itself would not notice
	rest := r.slowPart(a, &u, "0", evil[:1000], evil[1000:])
	a.want(409, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)
	rest()

	// With nothing on its way it goes on. The part that came last is the one that counts.
	a.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)
	if got := a.waitUpload(u.ID); got.State != "done" {
		t.Fatalf("Zustand %s", got.State)
	}
	var f store.File
	a.want(200, "GET", "/api/admin/files/"+u.ID, nil, &f)
	if _, got := a.get("/api/admin/files/"+u.ID+"/download", nil); sum(got) != f.SHA256 {
		t.Fatal("Der Inhalt passt nicht mehr zur Prüfsumme")
	}
	if code := a.putPart(u.ID, 0, data, ""); code != 409 {
		t.Fatalf("Teil nach dem Ende: %d", code)
	}
}

func TestSamePartUnderAnotherSpelling(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(1 << 20)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "a.bin", "size": len(data)}, &u)
	rest := r.slowPart(a, &u, "0", data[:1000], data[1000:])
	for _, other := range []string{"0", "00", "+0"} {
		req, _ := http.NewRequest("PUT", r.http.URL+"/api/admin/uploads/"+u.ID+"/parts/"+url.PathEscape(other), bytes.NewReader(data))
		req.Host = "localhost"
		req.Header.Set("X-Parcelyard", "1")
		res, err := a.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 409 {
			t.Errorf("Teil %q neben sich selbst: %d", other, res.StatusCode)
		}
	}
	if code := rest(); code != 200 {
		t.Fatalf("Teil: %d", code)
	}
}
