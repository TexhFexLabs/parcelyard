package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// These tests repeat the attacks of the security review of 25 December 2026.

func behindProxy(c *config.Config, _ *Options) {
	c.Way, c.Guard = settings.Cloudflare, settings.Nothing
	c.ShareURL = &url.URL{Scheme: "https", Host: "localhost"}
	c.AdminURL = c.ShareURL
}

// from is a visitor with an address of their own.
func (r *rig) from(n int) *visitor {
	v := r.visitor()
	v.header.Set("CF-Connecting-IP", fmt.Sprintf("2001:db8:%x::1", n))
	return v
}

// stall opens a request whose last byte never comes.
func (r *rig) stall(n int, path string, size int) net.Conn {
	r.t.Helper()
	c, err := net.Dial("tcp", r.http.Listener.Addr().String())
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { c.Close() })
	body := append([]byte(`{"password":"`), bytes.Repeat([]byte("x"), size-14)...)
	fmt.Fprintf(c, "POST %s HTTP/1.1\r\nHost: localhost\r\nX-Parcelyard: 1\r\nContent-Type: application/json\r\nCF-Connecting-IP: 2001:db8:%x::1\r\nContent-Length: %d\r\n\r\n", path, n, size)
	go c.Write(body)
	return c
}

// Not parallel: it measures the memory of the whole process.
func TestStalledRequestsDoNotFillMemory(t *testing.T) {
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Ziel", map[string]any{"password": "sesam öffne dich"}, a.upload("a.txt", []byte("a")))
	memory := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return (m.HeapAlloc + m.StackInuse) >> 20
	}
	before := memory()
	for i := range 200 {
		r.stall(i, "/api/share/gibtesnicht/unlock", 1<<20)
		r.stall(i, "/api/share/"+sh.Slug+"/unlock", 1<<20)
		r.stall(i, "/api/share/"+sh.Slug+"/unlock", 4000)
		r.stall(i, "/api/admin/login", 4000)
	}
	time.Sleep(700 * time.Millisecond)
	if after := memory(); after > before+60 {
		t.Errorf("%d MB statt %d MB", after, before)
	}
	// In the middle of it, a friend and the owner on a new device get through.
	r.from(5000).want(204, "POST", "/api/share/"+sh.Slug+"/unlock", map[string]any{"password": "sesam öffne dich"}, nil)
	r.from(5001).want(204, "POST", "/api/admin/login", map[string]any{"password": testPassword}, nil)
}

func TestStalledRequestEnds(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	c := r.stall(1, "/api/admin/login", 100)
	c.SetReadDeadline(time.Now().Add(14 * time.Second))
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("Nach 14 Sekunden noch offen: %v", err)
	}
}

type trickle struct {
	data []byte
	step time.Duration
}

func (s *trickle) Read(p []byte) (int, error) {
	if len(s.data) == 0 {
		return 0, io.EOF
	}
	time.Sleep(s.step)
	n := copy(p, s.data[:min(len(s.data), 100_000)])
	s.data = s.data[n:]
	return n, nil
}

func TestSlowUploadMayTakeLonger(t *testing.T) {
	t.Parallel()
	a := newRig(t, nil).admin()
	data := noise(1 << 20)
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "langsam.bin", "size": len(data)}, &u)
	res := a.request("PUT", "/api/admin/uploads/"+u.ID+"/parts/0", &trickle{data, 370 * time.Millisecond}, nil)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("Status %d", res.StatusCode)
	}
}

func TestStrangersCannotLockTheOwnerOut(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	owner := r.admin()
	owner.want(204, "POST", "/api/admin/logout", nil, nil)
	refused := 0
	for i := range 80 {
		v := r.from(i)
		raw, _ := json.Marshal(map[string]any{"password": "falsch"})
		res := v.request("POST", "/api/admin/login", bytes.NewReader(raw), map[string]string{"Content-Type": "application/json"})
		res.Body.Close()
		if res.StatusCode == 429 {
			refused++
		}
	}
	if refused == 0 {
		t.Fatal("Die gemeinsame Sperre greift nicht")
	}
	for range 3 {
		owner.want(204, "POST", "/api/admin/login", map[string]any{"password": testPassword}, nil)
	}
	// The way in through the server stays open as well, also for a device that has never been here.
	code, _ := NewSetupCode(context.Background(), r.store)
	r.from(7000).want(204, "POST", "/api/admin/setup", map[string]any{"code": code, "password": testPassword}, nil)
	// A refusal because of others is not held against the visitor.
	fresh := r.from(7001)
	for range 12 {
		fresh.request("POST", "/api/admin/login", strings.NewReader(`{"password":"`+testPassword+`"}`), map[string]string{"Content-Type": "application/json"}).Body.Close()
	}
	if wait := r.srv.loginIP.Take("login|" + r.srv.visitor(&http.Request{RemoteAddr: "127.0.0.1:1", Header: fresh.header})); wait > 0 {
		t.Fatalf("Die eigene Adresse muss %v warten", wait)
	}
}

// softKey is a passkey in memory.
type softKey struct {
	key  *ecdsa.PrivateKey
	id   []byte
	n    uint32
	user *store.User
}

func newSoftKey(t *testing.T, r *rig) *softKey { return softKeyOf(t, r, store.Admin()) }

func softKeyOf(t *testing.T, r *rig, u *store.User) *softKey {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := []byte("weicher-passkey-01" + u.ID)
	pub, err := webauthncbor.Marshal(webauthncose.EC2PublicKeyData{
		PublicKeyData: webauthncose.PublicKeyData{KeyType: int64(webauthncose.EllipticKey), Algorithm: int64(webauthncose.AlgES256)},
		Curve:         int64(webauthncose.P256), XCoord: k.X.FillBytes(make([]byte, 32)), YCoord: k.Y.FillBytes(make([]byte, 32)),
	})
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := json.Marshal(webauthn.Credential{ID: id, PublicKey: pub, Flags: webauthn.CredentialFlags{UserPresent: true, UserVerified: true}})
	if u.IsAdmin() {
		err = r.store.AddPasskey(context.Background(), base64.RawURLEncoding.EncodeToString(id), "weich", string(cred))
	} else {
		err = r.store.AddUserPasskey(context.Background(), u.ID, base64.RawURLEncoding.EncodeToString(id), "weich", string(cred))
	}
	if err != nil {
		t.Fatal(err)
	}
	return &softKey{key: k, id: id, user: u}
}

type begun struct {
	Flow    string
	Options struct{ Challenge string }
}

// answer signs the challenge like a browser would.
func (k *softKey) answer(t *testing.T, r *rig, b begun) map[string]any {
	t.Helper()
	b64 := base64.RawURLEncoding.EncodeToString
	owner, err := r.srv.holder(context.Background(), k.user)
	if err != nil {
		t.Fatal(err)
	}
	k.n++
	client, _ := json.Marshal(map[string]any{"type": "webauthn.get", "challenge": b.Options.Challenge, "origin": "https://localhost", "crossOrigin": false})
	rp := sha256.Sum256([]byte("localhost"))
	auth := binary.BigEndian.AppendUint32(append(rp[:], 0x05), k.n)
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(bytes.Clone(auth), hash[:]...))
	sig, _ := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	out := map[string]any{"credential": map[string]any{"id": b64(k.id), "rawId": b64(k.id), "type": "public-key", "response": map[string]any{
		"clientDataJSON": b64(client), "authenticatorData": b64(auth), "signature": b64(sig), "userHandle": b64(owner.id),
	}}}
	if b.Flow != "" {
		out["flow"] = b.Flow
	}
	return out
}

func TestPasskeySurvivesCrowd(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	r.admin()
	k := newSoftKey(t, r)
	v := r.from(9000)
	var b begun
	v.want(200, "POST", "/api/admin/login/passkey/begin", nil, &b)
	for i := range 520 {
		r.from(i).want(200, "POST", "/api/admin/login/passkey/begin", nil, nil)
	}
	answer := k.answer(t, r, b)
	at, _ := url.Parse("https://localhost")
	cookies := v.client.Jar.Cookies(at)
	v.want(204, "POST", "/api/admin/login/passkey/finish", answer, nil)
	v.want(200, "GET", "/api/admin/browse", nil, nil)

	// The same answer does not work twice, and not with the challenge of someone else.
	thief := r.from(9001)
	thief.client.Jar.SetCookies(at, cookies)
	thief.want(403, "POST", "/api/admin/login/passkey/finish", answer, nil)
	other := r.from(9002)
	other.want(200, "POST", "/api/admin/login/passkey/begin", nil, &b)
	stranger := r.from(9003)
	stranger.want(200, "POST", "/api/admin/login/passkey/begin", nil, nil)
	mixed := k.answer(t, r, b)
	delete(mixed, "flow")
	stranger.want(403, "POST", "/api/admin/login/passkey/finish", mixed, nil)
}

func TestLimitHoldsForOneTicket(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	data := noise(6 << 20)
	for name, file := range map[string][]byte{"groß.bin": data, "klein.bin": data[:1000]} {
		sh := a.share(name, map[string]any{"maxDownloads": 1}, a.upload(name, file))
		v := r.from(1)
		at, _ := url.Parse("https://localhost")
		// The ticket comes with the first bytes, the rest is given up.
		res := v.request("GET", sh.link(0), nil, nil)
		io.CopyN(io.Discard, res.Body, 10)
		var full int
		var mu sync.Mutex
		var wg sync.WaitGroup
		if _, err := io.Copy(io.Discard, res.Body); err == nil {
			full++
		}
		res.Body.Close()
		cookies := v.client.Jar.Cookies(at)
		for i := range 30 {
			wg.Go(func() {
				w := r.from(100 + i)
				w.client.Jar.SetCookies(at, cookies)
				res := w.request("GET", sh.link(0), nil, nil)
				got, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if len(got) == len(file) {
					mu.Lock()
					full++
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		if full != 1 {
			t.Errorf("%s: %d vollständige Kopien bei höchstens einem Download", name, full)
		}
	}
}

func TestLimitedDownloadCanResume(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	data := noise(40 << 20)
	sh := a.share("Einmal", map[string]any{"maxDownloads": 1}, a.upload("a.bin", data))
	v := r.visitor()
	res := v.request("GET", sh.link(0), nil, nil)
	got := make([]byte, 10<<20)
	if _, err := io.ReadFull(res.Body, got); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	r.eventually("Unbenutztes ist zurück", func() bool {
		res := v.request("GET", sh.link(0), nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-", len(got))})
		defer res.Body.Close()
		if res.StatusCode != 206 {
			return false
		}
		rest, _ := io.ReadAll(res.Body)
		return bytes.Equal(append(got, rest...), data)
	})
}

func TestUploadKeyReachesOnlyItsOwn(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	private := a.upload("privat.txt", []byte("geheim"))
	sh := a.share("Atlas", nil, a.upload("alt.zip", noise(10)))
	other := a.share("Privat", nil, private)
	var foreign store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "offen.bin", "size": 10}, &foreign)
	a.want(400, "POST", "/api/admin/keys", map[string]any{"name": "ohne", "scope": "upload"}, nil)
	var made struct{ Secret string }
	a.want(200, "POST", "/api/admin/keys", map[string]any{"name": "Bau", "scope": "upload", "shares": []string{sh.ID}}, &made)
	k := r.visitor()
	k.key = made.Secret

	k.want(403, "GET", "/api/admin/files/"+private+"/download", nil, nil)
	k.want(403, "GET", "/api/admin/files/"+private+"/preview", nil, nil)
	k.want(404, "GET", "/api/admin/files/"+private, nil, nil)
	k.want(403, "GET", "/api/admin/files?q=privat", nil, nil)
	k.want(403, "GET", "/api/admin/browse", nil, nil)
	k.want(403, "GET", "/api/admin/stats", nil, nil)
	var files []any
	k.want(200, "GET", "/api/admin/files?sha256="+sum([]byte("geheim")), nil, &files)
	var shares []testShare
	k.want(200, "GET", "/api/admin/shares", nil, &shares)
	var open []store.Upload
	k.want(200, "GET", "/api/admin/uploads", nil, &open)
	if len(files) != 0 || len(open) != 0 || len(shares) != 1 || shares[0].ID != sh.ID {
		t.Errorf("Sichtbar: %v %v %v", files, open, shares)
	}
	k.want(404, "GET", "/api/admin/shares/"+other.ID, nil, nil)
	k.want(404, "DELETE", "/api/admin/uploads/"+foreign.ID, nil, nil)
	if code := k.putPart(foreign.ID, 0, noise(10), ""); code != 404 {
		t.Errorf("Teil eines fremden Uploads: %d", code)
	}

	publish := func(status int, share, label, file string) {
		t.Helper()
		k.want(status, "POST", "/api/admin/publish", map[string]any{"share": share, "label": label, "files": []any{map[string]any{"fileId": file}}}, nil)
	}
	publish(404, "Atlas", "2.0", private)
	own := k.upload("alt.zip", noise(20))
	publish(403, "Privat", "2.0", own)
	publish(403, "Neu", "2.0", own)
	publish(403, "Atlas", "1.0", own) // made by the owner
	publish(200, "Atlas", "2.0", own)
	publish(200, "Atlas", "2.0", k.upload("alt.zip", noise(30)))
}

func TestKeyCanBringItsShare(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	var made struct {
		Secret string
		Key    struct{ Shares []struct{ ID, Name string } }
	}
	r.admin().want(200, "POST", "/api/admin/keys", map[string]any{"name": "Bau", "scope": "upload", "newShare": "Atlas"}, &made)
	if len(made.Key.Shares) != 1 || made.Key.Shares[0].Name != "Atlas" {
		t.Fatalf("%+v", made)
	}
}

func TestShortSharePasswordIsRefused(t *testing.T) {
	t.Parallel()
	a := newRig(t, nil).admin()
	sh := a.share("Kurz", nil, a.upload("a.txt", []byte("a")))
	a.want(400, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"password": "neunlang9"}, nil)
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"password": "zehnlang10"}, nil)
}

func TestProbesLeaveNoTrace(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	open := a.share("Offen", nil, a.upload("a.bin", noise(5000)))
	limited := a.share("Begrenzt", map[string]any{"maxDownloads": 3}, a.upload("b.bin", noise(5001)))
	tickets := func() (n int) {
		db, err := sql.Open("sqlite", r.cfg.DataDir+"/parcelyard.db")
		if err == nil {
			defer db.Close()
			err = db.QueryRow("SELECT count(*) FROM tickets").Scan(&n)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, sh := range []testShare{open, limited} {
		for range 20 {
			res, body := r.visitor().get(sh.link(0), map[string]string{"Range": "bytes=0-0"})
			if res.StatusCode != 206 || len(body) != 1 {
				t.Fatalf("Probe: %d, %d Bytes", res.StatusCode, len(body))
			}
		}
		res, _ := r.visitor().get(sh.link(0), nil)
		if res, body := r.visitor().get(sh.link(0), map[string]string{"If-None-Match": res.Header.Get("ETag")}); res.StatusCode != 304 || len(body) != 0 {
			t.Fatalf("Unverändert: %d", res.StatusCode)
		}
		r.visitor().get(sh.link(0), map[string]string{"Range": "bytes=99999-"})
		a.want(200, "GET", "/api/admin/shares/"+sh.ID, nil, &sh)
		if sh.DownloadCount != 1 {
			t.Errorf("Gezählt: %d statt 1", sh.DownloadCount)
		}
	}
	for range 30 {
		r.visitor().get(open.link(0), nil)
	}
	if n := tickets(); n != 1 {
		t.Errorf("%d Tickets in der Datenbank", n)
	}
}

func TestNewDownloadsPerAddressAreLimited(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	sh := a.share("Offen", nil, a.upload("a.bin", noise(3)))
	last := 0
	for range 230 {
		res, _ := r.from(1).get(sh.link(0), nil)
		last = res.StatusCode
	}
	if last != 429 {
		t.Errorf("Nach 230 neuen Downloads: %d", last)
	}
	if res, _ := r.from(2).get(sh.link(0), nil); res.StatusCode != 200 {
		t.Errorf("Eine andere Adresse: %d", res.StatusCode)
	}
}

func TestLockingWorksDuringLongCopy(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	first := a.upload("a.zip", noise(2000))
	one := a.share("Erste", nil, first)
	r.eventually("erste Kopie", func() bool { return r.ready(first) })
	b.mu.Lock()
	b.hold = make(chan struct{})
	b.mu.Unlock()
	two := a.share("Zweite", nil, a.upload("b.zip", noise(3000)))
	uploading := func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.parts) == 1 }
	r.eventually("zweite Kopie läuft", uploading)
	a.want(200, "PATCH", "/api/admin/shares/"+one.ID, map[string]any{"locked": true}, nil)
	r.eventually("erste Kopie weg, während die zweite läuft", func() bool { return b.count() == 0 })
	if !uploading() {
		t.Fatal("Die zweite Kopie wurde gestört")
	}
	a.want(200, "PATCH", "/api/admin/shares/"+two.ID, map[string]any{"locked": true}, nil)
	r.eventually("zweite Kopie abgebrochen", func() bool { return !uploading() })
	b.mu.Lock()
	close(b.hold)
	b.hold = nil
	b.mu.Unlock()
	a.want(200, "PATCH", "/api/admin/shares/"+one.ID, map[string]any{"locked": false}, nil)
	r.eventually("nach dem Entsperren wieder da", func() bool { return r.ready(first) })
}

func TestPlainHTTPIsRedirected(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	res, _ := r.visitor().get("/s/abc?x=1", map[string]string{"X-Forwarded-Proto": "http"})
	if res.StatusCode != 308 || res.Header.Get("Location") != "https://localhost/s/abc?x=1" {
		t.Errorf("%d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := r.visitor().get("/healthz", nil); res.StatusCode != 200 {
		t.Errorf("Healthcheck: %d", res.StatusCode)
	}
	// At home nobody has a say in this.
	r = newRig(t, nil)
	if res, _ := r.visitor().get("/api/status", map[string]string{"X-Forwarded-Proto": "http"}); res.StatusCode != 200 {
		t.Errorf("Zu Hause: %d", res.StatusCode)
	}
}
