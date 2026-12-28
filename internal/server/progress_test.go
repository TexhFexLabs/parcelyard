package server

import (
	"io"
	"strings"
	"testing"
	"time"
)

type followed struct {
	Done, Total int64
	Ended       bool
}

func TestPageCanFollowItsDownload(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	size := int64(24 << 20)
	sh := a.share("Spiel", nil, a.upload("spiel.zip", noise(int(size))))
	v, number := r.visitor(), strings.Repeat("a1", 12)
	v.want(404, "GET", "/api/progress/"+number, nil, nil)
	res := v.request("GET", sh.link(0)+"?n="+number, nil, nil)
	io.CopyN(io.Discard, res.Body, 1<<20)
	var p followed
	v.want(200, "GET", "/api/progress/"+number, nil, &p)
	if p.Done < 1<<20 || p.Done >= size || p.Total != size || p.Ended {
		t.Fatalf("Unterwegs: %+v", p)
	}
	res.Body.Close()
	for range 300 {
		if v.want(200, "GET", "/api/progress/"+number, nil, &p); p.Ended {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !p.Ended || p.Done >= size {
		t.Fatalf("Abgebrochen: %+v", p)
	}
	// Resuming goes on where it stopped, under the same number.
	res = v.request("GET", sh.link(0)+"?n="+number, nil, map[string]string{"Range": "bytes=4194304-"})
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	for range 300 {
		if v.want(200, "GET", "/api/progress/"+number, nil, &p); p.Ended {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !p.Ended || p.Done != size || p.Total != size {
		t.Fatalf("Fortgesetzt: %+v", p)
	}
	// Numbers that could be guessed are not taken.
	res = v.request("GET", sh.link(0)+"?n=1", nil, nil)
	res.Body.Close()
	v.want(404, "GET", "/api/progress/1", nil, nil)
}

func TestWatchedDownloadsAreForgotten(t *testing.T) {
	var b liveBook
	old := &sending{ended: time.Now().Add(-2 * watchedLife)}
	b.watch(strings.Repeat("a", 20), old)
	b.watch(strings.Repeat("b", 20), &sending{})
	if b.forget(); len(b.watched) != 1 {
		t.Fatalf("%d gemerkt", len(b.watched))
	}
}
