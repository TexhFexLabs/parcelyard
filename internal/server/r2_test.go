package server

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
)

// bucket is a stand-in for R2 that knows just the calls Parcelyard makes.
type bucket struct {
	mu      sync.Mutex
	objects map[string][]byte
	parts   map[string]map[string][]byte
	calls   int // writes that Cloudflare would bill
	peak    int // most bytes ever stored
	fail    bool
	hold    chan struct{} // while open, uploads of parts hang
}

func (b *bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	hold := b.hold
	b.mu.Unlock()
	if hold != nil && r.Method == "PUT" {
		io.Copy(io.Discard, r.Body)
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	key, q := strings.TrimPrefix(r.URL.Path, "/halde/"), r.URL.Query()
	if !strings.Contains(r.Header.Get("Authorization"), "Credential=kennung/") && q.Get("X-Amz-Signature") == "" {
		w.WriteHeader(403)
		return
	}
	if b.fail {
		w.WriteHeader(503)
		return
	}
	body, _ := io.ReadAll(r.Body)
	if r.Method != "GET" && r.Method != "DELETE" || q.Has("list-type") || q.Has("uploads") {
		b.calls++
	}
	reply := func(v any) { w.Header().Set("Content-Type", "application/xml"); xml.NewEncoder(w).Encode(v) }
	type content struct{ Key string }
	switch {
	case r.Method == "GET" && q.Has("list-type"):
		type ListBucketResult struct {
			IsTruncated bool
			Contents    []content
		}
		out := ListBucketResult{}
		for k := range b.objects {
			out.Contents = append(out.Contents, content{k})
		}
		reply(out)
	case r.Method == "GET" && q.Has("uploads"):
		type up struct{ Key, UploadId string }
		type ListMultipartUploadsResult struct{ Upload []up }
		out := ListMultipartUploadsResult{}
		for id := range b.parts {
			out.Upload = append(out.Upload, up{id, id})
		}
		reply(out)
	case r.Method == "HEAD" && b.objects[key] == nil:
		w.WriteHeader(404)
	case r.Method == "GET" || r.Method == "HEAD":
		w.Header().Set("Content-Disposition", q.Get("response-content-disposition"))
		w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", `"x"`)
		w.Write(b.objects[key])
	case r.Method == "POST" && q.Has("uploads"):
		type InitiateMultipartUploadResult struct{ Bucket, Key, UploadId string }
		b.parts[key] = map[string][]byte{}
		reply(InitiateMultipartUploadResult{"halde", key, key})
	case r.Method == "PUT" && !q.Has("uploadId"):
		b.objects[key] = body
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, md5.Sum(body)))
	case r.Method == "PUT":
		b.parts[q.Get("uploadId")][fmt.Sprintf("%05s", q.Get("partNumber"))] = body
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, md5.Sum(body)))
	case r.Method == "POST":
		type CompleteMultipartUploadResult struct{ Bucket, Key, ETag string }
		var names []string
		for n := range b.parts[key] {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			b.objects[key] = append(b.objects[key], b.parts[key][n]...)
		}
		delete(b.parts, key)
		reply(CompleteMultipartUploadResult{"halde", key, "x"})
	case r.Method == "DELETE" && q.Has("uploadId"):
		delete(b.parts, q.Get("uploadId"))
		w.WriteHeader(204)
	case r.Method == "DELETE":
		delete(b.objects, key)
		w.WriteHeader(204)
	}
	sum := 0
	for _, o := range b.objects {
		sum += len(o)
	}
	for _, u := range b.parts {
		for _, p := range u {
			sum += len(p)
		}
	}
	b.peak = max(b.peak, sum)
}

func (b *bucket) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.objects)
}

func newR2Rig(t *testing.T, change func(*config.R2)) (*rig, *bucket) {
	b := &bucket{objects: map[string][]byte{"parcelyard/verwaist": []byte("alt")}, parts: map[string]map[string][]byte{"parcelyard/halb": {"00001": []byte("x")}}}
	ts := httptest.NewTLSServer(b)
	t.Cleanup(ts.Close)
	r := newRig(t, func(c *config.Config, o *Options) {
		c.R2 = config.R2{Endpoint: ts.URL, Bucket: "halde", KeyID: "kennung", Secret: "geheim", MaxBytes: 10_000, MinBytes: 1000, MaxReads: 1000, MaxWrites: 1000}
		if change != nil {
			change(&c.R2)
		}
		o.R2Transport = ts.Client().Transport
	})
	r.r2 = ts.Client()
	return r, b
}

func (r *rig) eventually(what string, check func() bool) {
	r.t.Helper()
	for range 300 {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("Nicht eingetreten: " + what)
}

func (r *rig) ready(id string) bool {
	_, err := r.store.R2Ready(context.Background(), id)
	return err == nil
}

func TestLargePublicSharesComeFromR2(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	r.eventually("Verwaistes ist weg", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.objects)+len(b.parts) == 0 })
	data := noise(4000)
	big, small, secret := a.upload("Groß.zip", data), a.upload("klein.txt", noise(10)), a.upload("geheim.zip", noise(3000))
	sh := a.share("Offen", nil, big, small)
	a.share("Geheim", map[string]any{"password": "sesam öffne"}, secret)
	a.share("Gezählt", map[string]any{"maxDownloads": 5}, secret)
	r.eventually("Kopie in R2", func() bool { return r.ready(big) })
	if b.count() != 1 {
		t.Fatalf("%d Objekte in R2", b.count())
	}

	v := r.visitor()
	res, _ := v.get(sh.link(0), nil)
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 302 || loc.Query().Get("X-Amz-Expires") != "900" {
		t.Fatalf("%d %s", res.StatusCode, loc)
	}
	out, err := r.r2.Get(loc.String())
	if err != nil {
		t.Fatal(err)
	}
	defer out.Body.Close()
	if got, _ := io.ReadAll(out.Body); !bytes.Equal(got, data) || !strings.HasPrefix(out.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("Aus R2: %d Bytes, %v", len(got), out.Header)
	}
	if res, _ := v.get(sh.link(1), nil); res.StatusCode != 200 {
		t.Fatalf("Kleine Datei: %d", res.StatusCode)
	}

	// Locking the share removes the copy.
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": true}, nil)
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })
	// So does deleting the file.
	a.want(200, "PATCH", "/api/admin/shares/"+sh.ID, map[string]any{"locked": false}, nil)
	r.eventually("Kopie wieder da", func() bool { return r.ready(big) })
	a.want(204, "DELETE", "/api/admin/files/"+big, nil, nil)
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })
}

func TestExpiredShareLeavesR2(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	id := a.upload("a.zip", noise(2000))
	a.share("Kurz", map[string]any{"expiresAt": time.Now().Unix() + 2}, id)
	r.eventually("Kopie in R2", func() bool { return r.ready(id) })
	time.Sleep(2100 * time.Millisecond)
	r.srv.mirror.Kick() // in operation the comparison runs every five minutes
	r.eventually("Kopie entfernt", func() bool { return b.count() == 0 })
}

func TestR2StaysBelowCeiling(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	a := r.admin()
	var ids []string
	for i := range 4 { // 16 kB for a ceiling of 10 kB
		id := a.upload(fmt.Sprintf("v%d.zip", i), noise(4000+i))
		ids = append(ids, id)
		in := map[string]any{"share": "Reihe", "label": fmt.Sprint(i), "files": []any{map[string]any{"fileId": id}}}
		a.want(200, "POST", "/api/admin/publish", in, nil)
		r.eventually("neueste Version in R2", func() bool { return r.ready(id) })
	}
	r.eventually("alte Versionen entfernt", func() bool { return b.count() == 2 && !r.ready(ids[0]) && !r.ready(ids[1]) })
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.peak > 10_000 {
		t.Fatalf("Zeitweise %d Bytes in R2", b.peak)
	}
}

func TestR2LimitsPerMonth(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, func(c *config.R2) { c.MaxReads, c.MaxWrites = 2, 8 })
	a := r.admin()
	id := a.upload("a.zip", noise(2000))
	sh := a.share("Begehrt", nil, id)
	r.eventually("Kopie in R2", func() bool { return r.ready(id) })
	for i, want := range []int{302, 302, 200, 200} {
		if res, _ := r.visitor().get(sh.link(0), nil); res.StatusCode != want {
			t.Fatalf("Abruf %d: %d", i, res.StatusCode)
		}
	}
	for i := range 5 {
		a.share(fmt.Sprint("Mehr ", i), nil, a.upload(fmt.Sprint(i, ".zip"), noise(1100+i)))
	}
	time.Sleep(300 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.calls > 8 {
		t.Fatalf("%d Schreibzugriffe", b.calls)
	}
}

func TestR2DownKeepsDownloadsRunning(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, nil)
	b.mu.Lock()
	b.fail = true
	b.mu.Unlock()
	a := r.admin()
	sh := a.share("Trotzdem", nil, a.upload("a.zip", noise(2000)))
	if res, body := r.visitor().get(sh.link(0), nil); res.StatusCode != 200 || len(body) != 2000 {
		t.Fatalf("%d", res.StatusCode)
	}
}
