package server

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"sync"
	"testing"
	"time"
)

func (v *visitor) guestThumb(slug, item string) int {
	v.rig.t.Helper()
	res, raw := v.get("/api/share/"+slug+"/files/"+item+"/thumb", nil)
	if res.StatusCode == 200 {
		if img, _, err := image.Decode(bytes.NewReader(raw)); err != nil || img.Bounds().Dx() > thumbSide {
			v.rig.t.Fatalf("not a small picture: %v", err)
		}
		if got := res.Header.Get("Cache-Control"); got != "private, no-cache" {
			v.rig.t.Errorf("a lock would not apply at once: %q", got)
		}
	}
	return res.StatusCode
}

func TestVisitorsSeeSmallPictures(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	photo := asJPEG(halves(900, 600))
	above := a.folder(nil, "Top")
	root, beside := a.folder(above, "Pictures"), a.folder(above, "Private")
	in, out := a.uploadTo(root, "a.jpg", photo), a.uploadTo(beside, "b.jpg", photo)
	loose := a.upload("c.jpg", photo)
	folder, version := a.shareFolder("folder", "Photos", root, nil), a.share("Version", nil, loose)
	item := version.Versions[0].Items[0].ID
	v := r.visitor()

	var page struct {
		Folder struct{ Files []publicFile }
	}
	v.want(200, "GET", "/api/share/"+folder.Slug, nil, &page)
	if len(page.Folder.Files) != 1 || !page.Folder.Files[0].Thumb {
		t.Fatalf("%+v", page)
	}
	for _, x := range []struct {
		what, slug, item string
		status           int
	}{
		{"picture in the folder", folder.Slug, in, 200}, {"picture of a version", version.Slug, item, 200},
		{"picture beside", folder.Slug, out, 404}, {"picture without folder", folder.Slug, loose, 404},
		{"id of the file instead of the item", version.Slug, loose, 404}, {"wrong share", version.Slug, in, 404},
	} {
		if code := v.guestThumb(x.slug, x.item); code != x.status {
			t.Errorf("%s: %d instead of %d", x.what, code, x.status)
		}
	}
	if _, err := os.Stat(r.srv.thumbPath(out)); err == nil {
		t.Error("computed for a foreign picture")
	}

	// Moved out, limited or locked: gone at once, although the small picture is there.
	a.want(204, "PATCH", "/api/admin/files/"+in, map[string]any{"move": true, "folder": beside}, nil)
	if code := v.guestThumb(folder.Slug, in); code != 404 {
		t.Errorf("moved picture: %d", code)
	}
	a.want(200, "PATCH", "/api/admin/shares/"+version.ID, map[string]any{"maxDownloads": 3}, nil)
	if code := v.guestThumb(version.Slug, item); code != 404 {
		t.Errorf("with a limit: %d", code)
	}
	if _, raw := v.get("/api/share/"+version.Slug, nil); bytes.Contains(raw, []byte(`"thumb"`)) {
		t.Error("a thumbnail is announced although there is a limit")
	}
	a.want(200, "PATCH", "/api/admin/shares/"+version.ID, map[string]any{"maxDownloads": 0, "locked": true}, nil)
	if code := v.guestThumb(version.Slug, item); code != 403 {
		t.Errorf("locked: %d", code)
	}
}

// Strangers may not keep the machine busy. What is there already they always get.
func TestStrangersGetPicturesMadeOnlyInQuietTimes(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	root := a.folder(nil, "Pictures")
	var ids []string
	for i := range 6 {
		ids = append(ids, a.uploadTo(root, fmt.Sprintf("%d.jpg", i), asJPEG(halves(60+i, 40))))
	}
	sh := a.shareFolder("folder", "Photos", root, nil)
	v := r.from(1)
	if code := v.guestThumb(sh.Slug, ids[0]); code != 200 {
		t.Fatal(code)
	}

	// The owner has a picture made: strangers do not queue behind it.
	r.srv.thumbing <- struct{}{}
	began := time.Now()
	if code := v.guestThumb(sh.Slug, ids[1]); code != 503 || time.Since(began) > guestThumbWait/2 {
		t.Errorf("while the owner has the turn: %d after %s", code, time.Since(began))
	}
	if code := v.guestThumb(sh.Slug, ids[0]); code != 200 {
		t.Errorf("finished picture: %d", code)
	}
	<-r.srv.thumbing

	// Many transfers are running.
	r.srv.live.mu.Lock()
	r.srv.live.sending = map[string]*sending{}
	for i := range guestThumbBusy {
		r.srv.live.sending[fmt.Sprint(i)] = &sending{}
	}
	r.srv.live.mu.Unlock()
	if code := v.guestThumb(sh.Slug, ids[1]); code != 503 {
		t.Errorf("with many transfers: %d", code)
	}
	if _, code, _ := a.thumb(ids[1]); code != 200 {
		t.Errorf("the owner does not get the picture: %d", code)
	}
	r.srv.live.mu.Lock()
	clear(r.srv.live.sending)
	r.srv.live.mu.Unlock()

	// A page asks for all at once: they come one after the other.
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			res, _ := r.visitor().get("/api/share/"+sh.Slug+"/files/"+id+"/thumb", nil)
			if res.StatusCode != 200 {
				t.Errorf("picture %d: %d", i, res.StatusCode)
			}
		})
	}
	wg.Wait()

	// Somebody holds the turn of the strangers. The owner does not notice.
	r.srv.guestThumbing <- struct{}{}
	late := a.uploadTo(root, "new.jpg", asJPEG(halves(50, 50)))
	if _, code, _ := a.thumb(late); code != 200 {
		t.Errorf("the owner waits for strangers: %d", code)
	}
	<-r.srv.guestThumbing
}
