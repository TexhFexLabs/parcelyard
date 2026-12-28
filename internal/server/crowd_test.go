package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// These tests repeat the attacks of the second security review: a crowd of strangers against real visitors.

// idle opens a request and never reads the answer.
func (r *rig) idle(n int, path, extra string) net.Conn {
	r.t.Helper()
	return r.raw(n, path, extra, 4<<10)
}

func (r *rig) raw(n int, path, extra string, buffer int) net.Conn {
	r.t.Helper()
	return r.send(n, "GET "+path, extra, buffer)
}

func (r *rig) idleLine(n int, line, extra string) net.Conn {
	r.t.Helper()
	return r.send(n, line, extra, 64<<10)
}

func (r *rig) send(n int, line, extra string, buffer int) net.Conn {
	r.t.Helper()
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.Dial("tcp", r.http.Listener.Addr().String())
	if err != nil {
		r.t.Fatal(err)
	}
	c.(*net.TCPConn).SetReadBuffer(buffer)
	r.t.Cleanup(func() { c.Close() })
	fmt.Fprintf(c, "%s HTTP/1.1\r\nHost: localhost\r\nCF-Connecting-IP: 2001:db8:%x::1\r\n%s\r\n", line, n, extra)
	return c
}

func TestIdleDownloadsDoNotBlockVisitors(t *testing.T) {
	r := newRig(t, behindProxy)
	a := r.admin()
	data := noise(8 << 20)
	sh := a.share("Begehrt", nil, a.upload("a.bin", data), a.upload("b.txt", []byte("b")))

	// A friend with a slow line is in the middle of it when the crowd comes.
	slow := r.from(60000).request("GET", sh.link(0), nil, nil)
	defer slow.Body.Close()
	result := make(chan error, 1)
	go func() {
		got := 0
		for buf := make([]byte, 64<<10); ; time.Sleep(12 * time.Millisecond) {
			n, err := io.ReadFull(slow.Body, buf)
			if got += n; got == len(data) {
				result <- nil
				return
			}
			if err != nil {
				result <- fmt.Errorf("nach %d von %d Bytes: %w", got, len(data), err)
				return
			}
		}
	}()
	for i := range 560 {
		r.idle(i%70, sh.link(0), "")
		time.Sleep(2 * time.Millisecond)
	}
	for i := range 5 {
		v := r.from(61000 + i)
		v.want(200, "GET", "/api/share/"+sh.Slug, nil, nil)
		if res, body := v.get(sh.link(0), nil); res.StatusCode != 200 || !bytes.Equal(body, data) {
			t.Fatalf("Download eines Freundes: %d", res.StatusCode)
		}
		if res, _ := v.get("/api/share/"+sh.Slug+"/files/"+sh.Versions[0].Items[1].ID+"/preview", nil); res.StatusCode != 200 {
			t.Fatalf("Vorschau: %d", res.StatusCode)
		}
	}
	if err := <-result; err != nil {
		t.Fatalf("Der langsame Freund wurde verdrängt: %v", err)
	}
}

func TestRequestsCannotChooseTheirRoom(t *testing.T) {
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Begehrt", nil, a.upload("a.bin", noise(8<<20)))
	res := r.visitor().request("GET", "/api/share/"+sh.Slug, strings.NewReader("x"), nil)
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Errorf("GET mit Inhalt: %d", res.StatusCode)
	}
	// Announced as a chunked body, the request goes where its route belongs. Those who must leave really stop.
	var conns []net.Conn
	for i := range 640 {
		conns = append(conns, r.idle(i, sh.link(0), "Transfer-Encoding: chunked\r\n"))
	}
	time.Sleep(time.Second)
	var open atomic.Int64
	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Go(func() {
			c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			if n, err := io.Copy(io.Discard, c); errors.Is(err, nil) && n < 8<<20 || err != nil && !isTimeout(err) {
				return // cut off
			}
			open.Add(1)
		})
	}
	wg.Wait()
	if n := open.Load(); n > 300 {
		t.Errorf("%d Downloads zugleich", n)
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// A proxy may announce the missing body of a GET as chunked. Slow downloads have to survive that.
func TestChunkedGetMayTakeLong(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Langsam", nil, a.upload("a.bin", noise(6<<20)))
	c := r.raw(1, sh.link(0), "Transfer-Encoding: chunked\r\n", 256<<10)
	io.WriteString(c, "0\r\n\r\n")
	total := 0
	for buf := make([]byte, 512<<10); total < 6<<20; time.Sleep(time.Second) {
		n, err := io.ReadFull(c, buf)
		if total += n; err != nil && total < 6<<20 {
			c.SetReadDeadline(time.Now())
			t.Fatalf("Abbruch nach %d Bytes: %v", total, err)
		}
		if total+len(buf) > 6<<20 {
			buf = buf[:6<<20-total+100]
		}
	}
}

func (v *visitor) unlock(slug, password string) int {
	res := v.request("POST", "/api/share/"+slug+"/unlock", strings.NewReader(`{"password":"`+password+`"}`), map[string]string{"Content-Type": "application/json"})
	res.Body.Close()
	return res.StatusCode
}

func TestGuessingDoesNotKeepFriendsOut(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	const made, own = "k7mpx-q2dvf-9hrta", "sesam öffne dich"
	generated := a.share("Erzeugt", map[string]any{"password": made}, a.upload("a.txt", []byte("a")))
	chosen := a.share("Ausgedacht", map[string]any{"password": own}, a.upload("b.txt", []byte("b")))
	friend := r.from(100)
	if code := friend.unlock(chosen.Slug, own); code != 204 {
		t.Fatal(code)
	}
	at, _ := url.Parse("https://localhost")
	remembered := friend.client.Jar.Cookies(at)
	braked := 0
	for i := range 90 {
		if r.from(1000+i).unlock(chosen.Slug, "falsch") == 429 {
			braked++
		}
		if code := r.from(1000+i).unlock(generated.Slug, "k7mpx-q2dvf-9hrtb"); code != 403 {
			t.Fatalf("Erzeugtes Passwort, falscher Versuch %d: %d", i, code)
		}
	}
	if braked == 0 {
		t.Error("Raten eines ausgedachten Passworts wird nicht gebremst")
	}
	if code := r.from(101).unlock(generated.Slug, made); code != 204 {
		t.Errorf("Neuer Freund, erzeugtes Passwort: %d", code)
	}
	// The friend comes back from elsewhere after the twelve hours are over.
	later := r.from(102)
	later.client.Jar, _ = cookiejar.New(nil)
	for _, c := range remembered {
		if !strings.Contains(c.Name, "parcelyard_share_") {
			later.client.Jar.SetCookies(at, []*http.Cookie{c})
		}
	}
	later.want(401, "GET", "/api/share/"+chosen.Slug, nil, nil)
	if code := later.unlock(chosen.Slug, own); code != 204 {
		t.Errorf("Bekannter Freund, ausgedachtes Passwort: %d", code)
	}
}

func TestResumeWhileOldConnectionHangs(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(30 << 20)
	sh := a.share("Einmal", map[string]any{"maxDownloads": 1}, a.upload("a.bin", data))
	v := r.visitor()
	old := v.request("GET", sh.link(0), nil, nil)
	defer old.Body.Close()
	got := make([]byte, 5<<20)
	if _, err := io.ReadFull(old.Body, got); err != nil {
		t.Fatal(err)
	}
	// The phone changes the network. The old connection is still there, nobody reads from it.
	res, rest := v.get(sh.link(0), map[string]string{"Range": fmt.Sprintf("bytes=%d-", len(got))})
	if res.StatusCode != 206 || !bytes.Equal(append(got, rest...), data) {
		t.Fatalf("Fortsetzen: %d, %d Bytes", res.StatusCode, len(rest))
	}
	if n, err := io.Copy(io.Discard, old.Body); err == nil && n == int64(len(data)-len(got)) {
		t.Error("Die alte Übertragung lief weiter")
	}
}

func TestResumeAfterCrash(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(3 << 20)
	sh := a.share("Einmal", map[string]any{"maxDownloads": 1}, a.upload("a.bin", data))
	item := sh.Versions[0].Items[0].ID
	// A download has begun, then the server is gone without a word.
	ticket, err := r.store.StartDownload(context.Background(), store.Visit{Share: sh.ID, Item: item}, item, int64(len(data)), int64(len(data)), true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := New(context.Background(), Options{Config: r.cfg, Store: r.store, Log: r.srv.log})
	if err != nil {
		t.Fatal(err)
	}
	r.http.Config.Handler = again
	res, rest := r.visitor().get(sh.link(0), map[string]string{"Range": "bytes=1000000-", "Cookie": "parcelyard_dl_" + item + "=" + ticket})
	if res.StatusCode != 206 || !bytes.Equal(rest, data[1000000:]) {
		t.Fatalf("Fortsetzen nach dem Absturz: %d", res.StatusCode)
	}
}

// deadlines is an answer that notes when it is given more time.
type deadlines struct {
	http.ResponseWriter
	since, longest int
}

func (d *deadlines) SetWriteDeadline(time.Time) error { d.since = 0; return nil }
func (d *deadlines) Write(p []byte) (int, error) {
	d.since += len(p)
	d.longest = max(d.longest, d.since)
	return len(p), nil
}

func TestSlowDownloadGetsTimeForEveryPiece(t *testing.T) {
	t.Parallel()
	d := &deadlines{}
	c := &counter{ResponseWriter: d}
	if n, err := io.Copy(c, io.LimitReader(bytes.NewReader(noise(20<<20)), 20<<20)); err != nil || n != 20<<20 {
		t.Fatal(n, err)
	}
	if d.longest > 128<<10 {
		t.Errorf("Eine Frist gilt für %d Bytes", d.longest)
	}
}

func TestSetupCodeWorksOnce(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	code, _ := NewSetupCode(context.Background(), r.store)
	r.visitor().want(400, "POST", "/api/admin/setup", map[string]any{"code": code, "password": "zu kurz"}, nil)
	var good atomic.Int64
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			res := r.visitor().request("POST", "/api/admin/setup", strings.NewReader(`{"code":"`+code+`","password":"`+testPassword+`"}`), map[string]string{"Content-Type": "application/json"})
			res.Body.Close()
			if res.StatusCode == 204 {
				good.Add(1)
			}
		})
	}
	wg.Wait()
	if good.Load() != 1 {
		t.Errorf("Der Code galt %d-mal", good.Load())
	}
}

func TestUploadKeyStaysInItsFolder(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	sh := a.share("Atlas", nil, a.upload("a.zip", noise(10)))
	var private struct{ ID string }
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "Privat"}, &private)
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "Bau"}, nil)
	var made struct{ Secret string }
	a.want(200, "POST", "/api/admin/keys", map[string]any{"name": "Bau", "scope": "upload", "shares": []string{sh.ID}}, &made)
	k := r.visitor()
	k.key = made.Secret
	var folder struct{ ID string }
	k.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Privat"}}, &folder)
	if folder.ID == private.ID {
		t.Fatal("Der Schlüssel bekam den privaten Ordner")
	}
	k.want(404, "POST", "/api/admin/folders/ensure", map[string]any{"parent": private.ID, "path": []string{"x"}}, nil)
	k.want(404, "POST", "/api/admin/uploads", map[string]any{"folder": private.ID, "name": "x", "size": 1}, nil)
	var u store.Upload
	k.want(200, "POST", "/api/admin/uploads", map[string]any{"folder": folder.ID, "name": "x", "size": 1}, &u)
	k.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "ohne Ordner", "size": 1}, &u)
	var top struct {
		Folders []struct {
			Name  string
			Items int
		}
	}
	a.want(200, "GET", "/api/admin/browse", nil, &top)
	if got := fmt.Sprint(top.Folders); got != "[{Bau 0} {Bau (2) 1} {Privat 0}]" {
		t.Error(got)
	}
}
