package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// halves is red on the left and blue on the right.
func halves(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{220, 20, 20, 255}
			if x >= w/2 {
				c = color.RGBA{20, 20, 220, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func asJPEG(img image.Image) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	return b.Bytes()
}

func asPNG(img image.Image) []byte {
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

// withTurn adds notes of a camera: an orientation and a secret place.
func withTurn(data []byte, turn uint16) []byte {
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	tiff = binary.BigEndian.AppendUint16(tiff, turn)
	tiff = append(tiff, "\x00\x00\x00\x00\x00\x00GEHEIMER-ORT"...)
	body := append([]byte("Exif\x00\x00"), tiff...)
	out := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(body)+2))
	return slices.Concat(out, body, data[2:])
}

func (v *visitor) thumb(id string) (image.Image, int, []byte) {
	v.rig.t.Helper()
	res, raw := v.get("/api/admin/files/"+id+"/thumb", nil)
	if res.StatusCode != 200 {
		return nil, res.StatusCode, raw
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		v.rig.t.Fatal(err)
	}
	return img, 200, raw
}

func isRed(c color.Color) bool { r, _, b, _ := c.RGBA(); return r > 2*b }

func TestThumbs(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	img, _, _ := a.thumb(a.upload("quer.jpg", asJPEG(halves(2400, 1200))))
	if b := img.Bounds(); b.Dx() != 480 || b.Dy() != 240 {
		t.Fatalf("Größe %v", b)
	}
	if !isRed(img.At(20, 120)) || isRed(img.At(460, 120)) {
		t.Fatal("Das Bild ist vertauscht")
	}
	// Orientation 6: the camera was held upright, the left side has to end up on top.
	img, _, raw := a.thumb(a.upload("hoch.jpg", withTurn(asJPEG(halves(2400, 1200)), 6)))
	if b := img.Bounds(); b.Dx() != 240 || b.Dy() != 480 {
		t.Fatalf("Größe nach dem Drehen %v", b)
	}
	if !isRed(img.At(120, 20)) || isRed(img.At(120, 460)) {
		t.Fatal("Falsch herum gedreht")
	}
	if bytes.Contains(raw, []byte("GEHEIM")) || bytes.Contains(raw, []byte("Exif")) {
		t.Fatal("Das Vorschaubild enthält Angaben aus dem Original")
	}
	// Transparency survives, small pictures are not blown up.
	clear := halves(60, 40)
	clear.SetRGBA(0, 0, color.RGBA{})
	img, _, _ = a.thumb(a.upload("klein.png", asPNG(clear)))
	if _, _, _, alpha := img.At(0, 0).RGBA(); alpha > 0x8000 || img.Bounds().Dx() != 60 {
		t.Fatalf("%v, Deckkraft %d", img.Bounds(), alpha)
	}
	var moving bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 900, 300), color.Palette{color.Black, color.White})
	gif.EncodeAll(&moving, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{1, 1}})
	if img, code, _ := a.thumb(a.upload("film.gif", moving.Bytes())); code != 200 || img.Bounds().Dx() != 480 {
		t.Fatalf("GIF: %d", code)
	}
	// The ending may lie.
	if _, code, _ := a.thumb(a.upload("eigentlich-png.jpg", asPNG(halves(10, 10)))); code != 200 {
		t.Fatalf("PNG mit falscher Endung: %d", code)
	}
	if _, code, _ := a.thumb(a.upload("notiz.txt", []byte("hallo"))); code != 404 {
		t.Fatalf("Text: %d", code)
	}
}

// bomb is a tiny PNG that claims to be huge.
func bomb(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32(nil, 13)
	body := []byte("IHDR")
	body = binary.BigEndian.AppendUint32(body, w)
	body = binary.BigEndian.AppendUint32(body, h)
	body = append(body, 8, 6, 0, 0, 0)
	out := slices.Concat([]byte("\x89PNG\r\n\x1a\n"), head, body)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
}

func TestBadPicturesDoNoHarm(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	whole := asJPEG(halves(800, 600))
	for name, data := range map[string][]byte{
		"bombe.png": bomb(60000, 60000), "schmal.png": bomb(1, 1<<31-1), "teuer.png": bomb(9000, 9000), "leer.jpg": {},
		"kaputt.jpg": noise(5000), "halb.jpg": whole[:len(whole)/3], "null.webp": []byte("RIFF\x04\x00\x00\x00WEBP"),
	} {
		id := a.upload(name, data)
		began := time.Now()
		if _, code, raw := a.thumb(id); code != 404 {
			t.Errorf("%s: %d %.80s", name, code, raw)
		}
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s: %s", name, took)
		}
		// It is remembered, and the file itself is untouched.
		if info, err := os.Stat(r.srv.thumbPath(id)); err != nil || info.Size() != 0 {
			t.Errorf("%s: nicht gemerkt: %v", name, err)
		}
		if _, got := a.get("/api/admin/files/"+id+"/download", nil); !bytes.Equal(got, data) {
			t.Errorf("%s: Datei verändert", name)
		}
	}
}

func TestThumbGoesWithTheFile(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	one := a.upload("bild.png", asPNG(halves(700, 500)))
	a.thumb(one)
	two := a.replace("bild.png", asPNG(halves(500, 700)))
	a.thumb(two)
	if !exists(r.srv.thumbPath(one)) || !exists(r.srv.thumbPath(two)) {
		t.Fatal("Kein Vorschaubild auf der Platte")
	}
	a.want(204, "DELETE", "/api/admin/files/"+two, nil, nil)
	if _, code, _ := a.thumb(two); code != 404 {
		t.Fatalf("Vorschaubild aus dem Papierkorb: %d", code)
	}
	a.want(204, "DELETE", "/api/admin/trash/"+two, nil, nil)
	if exists(r.srv.thumbPath(one)) || exists(r.srv.thumbPath(two)) {
		t.Fatal("Das Vorschaubild hat die Datei überlebt")
	}
	// An orphan goes with the hourly tidying, what is still needed stays.
	keep := a.upload("bleibt.png", asPNG(halves(70, 50)))
	a.thumb(keep)
	os.WriteFile(r.srv.thumbPath(one), []byte("x"), 0o600)
	r.srv.tidyFound(context.Background())
	if exists(r.srv.thumbPath(one)) || !exists(r.srv.thumbPath(keep)) {
		t.Fatal("Aufräumen hat das Falsche getan")
	}
}

type found struct {
	Total int64
	Files []struct {
		ID, Name string
		Tags     []string
		Path     []struct{ Name string }
	}
	Folders []struct{ Name string }
}

func (v *visitor) search(params ...string) (out found, names string) {
	v.rig.t.Helper()
	q := url.Values{}
	for i := 0; i < len(params); i += 2 {
		q.Add(params[i], params[i+1])
	}
	v.want(200, "GET", "/api/admin/search?"+q.Encode(), nil, &out)
	list := []string{}
	for _, f := range out.Files {
		list = append(list, f.Name)
	}
	return out, strings.Join(list, "|")
}

func TestSearch(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	a.want(204, "PUT", "/api/admin/volume", map[string]any{"volume": "ssd"}, nil)
	var uni, math struct{ ID string }
	a.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Uni"}}, &uni)
	a.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Uni", "Mathe"}}, &math)
	put := func(name, folder string, size int) string {
		id := a.upload(name, noise(size))
		if folder != "" {
			a.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": folder}, nil)
		}
		return id
	}
	put("100%_fertig.txt", "", 10)
	put("100 fertig.txt", "", 20)
	put("Übung Blatt 3.pdf", math.ID, 3000)
	photo := put("O'Brien \"x\" \\ [a]*.jpg", uni.ID, 500)
	put("Fertig.ZIP", uni.ID, 9000)
	for _, c := range []struct {
		want   string
		params []string
	}{
		{"100%_fertig.txt", []string{"q", "%"}},
		{"100%_fertig.txt", []string{"q", "_"}},
		{"Übung Blatt 3.pdf", []string{"q", "ÜBUNG"}},
		{"Übung Blatt 3.pdf", []string{"q", "blatt u\u0308bung"}}, // any order, and the way a Mac writes it
		{"O'Brien \"x\" - [a]*.jpg", []string{"q", "o'brien"}},
		{"O'Brien \"x\" - [a]*.jpg", []string{"q", "\"x\" [a]*"}},
		{"", []string{"q", "' OR 1=1 --"}},
		{"Fertig.ZIP", []string{"kind", "archive"}},
		{"Übung Blatt 3.pdf", []string{"q", "3", "kind", "document"}},
		{"", []string{"kind", "other"}},
		{"100 fertig.txt|100%_fertig.txt|Fertig.ZIP", []string{"q", "fertig"}},
		{"Fertig.ZIP|100 fertig.txt|100%_fertig.txt", []string{"q", "fertig", "sort", "size", "desc", "1"}},
		{"Fertig.ZIP|O'Brien \"x\" - [a]*.jpg|Übung Blatt 3.pdf", []string{"folder", uni.ID}},
		{"O'Brien \"x\" - [a]*.jpg|Übung Blatt 3.pdf", []string{"min", "100", "max", "3000"}},
		{"", []string{"from", "99999999999"}},
		{"", []string{"until", "5"}},
		{"", []string{"volume", "nvme"}},
		{"Fertig.ZIP", []string{"volume", "ssd", "min", "5000"}},
	} {
		if out, names := a.search(c.params...); names != c.want || int(out.Total) != len(out.Files) {
			t.Errorf("%q: %q statt %q", c.params, names, c.want)
		}
	}
	out, _ := a.search("q", "übung")
	if p := out.Files[0].Path; len(p) != 2 || p[0].Name != "Uni" || p[1].Name != "Mathe" {
		t.Errorf("Weg: %+v", p)
	}
	if out, _ := a.search("q", "MATH"); len(out.Folders) != 1 || out.Folders[0].Name != "Mathe" {
		t.Errorf("Ordner: %+v", out.Folders)
	}
	for _, bad := range []string{"kind=x", "min=-1", "max=a", "volume=x", "offset=-1", "q=" + strings.Repeat("a", 300)} {
		a.want(400, "GET", "/api/admin/search?"+bad, nil, nil)
	}
	a.want(404, "GET", "/api/admin/search?folder=gibtsnicht", nil, nil)
	r.visitor().want(401, "GET", "/api/admin/search?q=a", nil, nil)

	var tree []struct {
		ID, Name string
		Folders  int
	}
	a.want(200, "GET", "/api/admin/folders", nil, &tree)
	if len(tree) != 1 || tree[0].Name != "Uni" || tree[0].Folders != 1 {
		t.Errorf("Baum: %+v", tree)
	}
	a.share("Bilder", nil, photo)
	var shares []struct{ Name, Version string }
	a.want(200, "GET", "/api/admin/files/"+photo+"/shares", nil, &shares)
	if len(shares) != 1 || shares[0].Name != "Bilder" || shares[0].Version != "1.0" {
		t.Errorf("Freigaben: %+v", shares)
	}
}

func TestTags(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	var red, blue struct{ ID string }
	a.want(200, "POST", "/api/admin/tags", map[string]any{"name": "Wichtig", "color": "red"}, &red)
	a.want(200, "POST", "/api/admin/tags", map[string]any{"name": "Uni"}, &blue)
	a.want(409, "POST", "/api/admin/tags", map[string]any{"name": "wichtig"}, nil)
	a.want(400, "POST", "/api/admin/tags", map[string]any{"name": "x", "color": "#fff"}, nil)
	a.want(400, "POST", "/api/admin/tags", map[string]any{"name": strings.Repeat("ä", 41)}, nil)

	one, other := a.upload("plan.txt", []byte("eins")), a.upload("zwei.txt", []byte("zwei"))
	put := func(code int, files, add, remove []string) {
		t.Helper()
		a.want(code, "POST", "/api/admin/files/tags", map[string]any{"files": files, "add": add, "remove": remove}, nil)
	}
	put(204, []string{one, other}, []string{red.ID, blue.ID}, nil)
	put(204, []string{one, other}, []string{red.ID}, []string{blue.ID})
	put(404, []string{other, "gibtsnicht"}, nil, []string{red.ID}) // all or nothing
	put(404, []string{other}, []string{"gibtsnicht"}, nil)
	check := func(when, want string) {
		t.Helper()
		if _, names := a.search("tag", red.ID); names != want {
			t.Errorf("%s: %q statt %q", when, names, want)
		}
	}
	check("nach dem Anlegen", "plan.txt|zwei.txt")

	// Replacing and bringing back both give the file a new id.
	two := a.replace("plan.txt", []byte("neu!"))
	check("nach dem Ersetzen", "plan.txt|zwei.txt")
	a.want(200, "POST", "/api/admin/files/"+two+"/history/"+one, nil, nil)
	check("nach dem Zurückholen eines Stands", "plan.txt|zwei.txt")

	a.want(204, "DELETE", "/api/admin/files/"+one, nil, nil)
	check("im Papierkorb", "zwei.txt")
	r.srv.tidyFound(context.Background())
	a.want(204, "POST", "/api/admin/trash/"+one+"/restore", nil, nil)
	check("nach dem Papierkorb", "plan.txt|zwei.txt")
	a.want(204, "DELETE", "/api/admin/files/"+one, nil, nil)
	a.want(204, "DELETE", "/api/admin/trash/"+one, nil, nil)
	if tags, err := r.store.FileTags(context.Background()); err != nil || len(tags) != 1 || len(tags[other]) != 1 {
		t.Errorf("Nach endgültigem Löschen: %v %v", tags, err)
	}

	a.want(204, "PUT", "/api/admin/tags/"+red.ID, map[string]any{"name": "Dringend", "color": "blue"}, nil)
	a.want(409, "PUT", "/api/admin/tags/"+red.ID, map[string]any{"name": "Uni", "color": "blue"}, nil)
	var list []struct {
		Name, Color string
		Files       int
	}
	a.want(200, "GET", "/api/admin/tags", nil, &list)
	if len(list) != 2 || list[0].Name != "Dringend" || list[0].Color != "blue" || list[0].Files != 1 {
		t.Errorf("%+v", list)
	}
	a.want(204, "DELETE", "/api/admin/tags/"+red.ID, nil, nil)
	if tags, _ := r.store.FileTags(context.Background()); len(tags) != 0 {
		t.Errorf("Nach dem Löschen des Schlagworts: %v", tags)
	}
}

// TestUploadKeySeesNoTags: how the owner sorts files is not for a key that may only upload.
func TestUploadKeySeesNoTags(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	secret, _, err := r.store.CreateAPIKey(context.Background(), "", "Bau", "upload")
	if err != nil {
		t.Fatal(err)
	}
	k := r.visitor()
	k.key = secret
	id := k.upload("a.png", asPNG(halves(5, 5)))
	var tag struct{ ID string }
	a.want(200, "POST", "/api/admin/tags", map[string]any{"name": "Geheim"}, &tag)
	a.want(204, "POST", "/api/admin/files/tags", map[string]any{"files": []string{id}, "add": []string{tag.ID}}, nil)
	var f struct{ Tags []string }
	if k.want(200, "GET", "/api/admin/files/"+id, nil, &f); len(f.Tags) != 0 {
		t.Errorf("Der Schlüssel sieht %v", f.Tags)
	}
	if a.want(200, "GET", "/api/admin/files/"+id, nil, &f); len(f.Tags) != 1 {
		t.Errorf("Der Besitzer sieht %v", f.Tags)
	}
	for _, path := range []string{"search?q=a", "tags", "folders", "files/" + id + "/thumb", "files/" + id + "/shares"} {
		k.want(403, "GET", "/api/admin/"+path, nil, nil)
	}
}

// TestLargePhotoStaysSmall: a photo of 48 megapixels must fit into the memory the container has.
func TestLargePhotoStaysSmall(t *testing.T) {
	data := asJPEG(image.NewYCbCr(image.Rect(0, 0, 8000, 6000), image.YCbCrSubsampleRatio420))
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	small, err := shrink(bytes.NewReader(data))
	runtime.ReadMemStats(&after)
	if err != nil || len(small) == 0 {
		t.Fatal(err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > thumbMemory {
		t.Errorf("%d MB für ein Vorschaubild", used>>20)
	}
}
