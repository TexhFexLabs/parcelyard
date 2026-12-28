package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// recording is silent in the first quarter, quiet in the second and loud from there on.
func recordingLevel(at float64) float64 {
	switch {
	case at < 0.25:
		return 0
	case at < 0.5:
		return 0.1
	}
	return 0.8
}

func asWAV(kind, bits, channels, seconds int) []byte {
	const rate = 8000
	le := binary.LittleEndian
	var data []byte
	for i := range rate * seconds {
		v := recordingLevel(float64(i)/float64(rate*seconds)) * math.Sin(float64(i)/3)
		for range channels {
			switch {
			case kind == 3:
				data = le.AppendUint32(data, math.Float32bits(float32(v)))
			case bits == 8:
				data = append(data, byte(128+v*127))
			case bits == 16:
				data = le.AppendUint16(data, uint16(int16(v*32767)))
			case bits == 24:
				data = append(data, le.AppendUint32(nil, uint32(int32(v*8388607)))[:3]...)
			}
		}
	}
	head := le.AppendUint16(nil, uint16(kind))
	head = le.AppendUint16(head, uint16(channels))
	head = le.AppendUint32(head, rate)
	head = le.AppendUint32(head, uint32(rate*channels*bits/8))
	head = le.AppendUint16(head, uint16(channels*bits/8))
	head = le.AppendUint16(head, uint16(bits))
	part := func(name string, b []byte) []byte { return append(le.AppendUint32([]byte(name), uint32(len(b))), b...) }
	return part("RIFF", slices.Concat([]byte("WAVE"), part("LIST", []byte("INFO")), part("fmt ", head), part("data", data)))
}

// asMP3 writes frames that hold nothing but their side information: MPEG 1, 128 kbit/s, 44100 Hz, stereo.
func asMP3(frames int) []byte {
	out := append([]byte("ID3\x04\x00\x00\x00\x00\x02\x00"), make([]byte, 256)...)
	for i := range frames {
		level := recordingLevel(float64(i) / float64(frames))
		f := make([]byte, 417)
		copy(f, "\xFF\xFB\x90\x00")
		at := 32 + 20
		write := func(v, n int) {
			for k := n - 1; k >= 0; k-- {
				f[at>>3] |= byte(v>>k&1) << (7 - at&7)
				at++
			}
		}
		for range 4 {
			if level == 0 {
				at += 59
				continue
			}
			write(700, 12)
			write(100, 9)
			write(int(210+4*math.Log2(level)), 8)
			at += 30
		}
		out = append(out, f...)
	}
	return out
}

func (v *visitor) wave(path string) (int, []byte) {
	v.rig.t.Helper()
	res, raw := v.get(path+"/wave", nil)
	return res.StatusCode, raw
}

func TestWaves(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	cut := asWAV(1, 16, 2, 4)
	for name, data := range map[string][]byte{
		"acht.wav": asWAV(1, 8, 1, 4), "sechzehn.WAV": asWAV(1, 16, 2, 4), "vierundzwanzig.wav": asWAV(1, 24, 2, 4), "komma.wav": asWAV(3, 32, 1, 4),
		"ohne-laenge.wav": bytes.Replace(cut, append([]byte("data"), cut[len(cut)-4*8000*4-4:len(cut)-4*8000*4]...), []byte("data\xFF\xFF\xFF\xFF"), 1),
		"lied.mp3":        asMP3(800), "stoerung.mp3": slices.Concat(noise(3000), asMP3(400), noise(500), asMP3(0), []byte("TAG")), "eigentlich-wav.mp3": asWAV(1, 16, 1, 4),
	} {
		code, got := a.wave("/api/admin/files/" + a.upload(name, data))
		if code != 200 || len(got) != waveBars {
			t.Errorf("%s: %d %.80s", name, code, got)
			continue
		}
		if name == "stoerung.mp3" {
			continue
		}
		if silent, quiet, loud := got[20], got[75], got[150]; silent != 0 || quiet < 15 || quiet > 90 || loud < 240 {
			t.Errorf("%s: %v", name, got)
		}
	}
	if code, _ := a.wave("/api/admin/files/" + a.upload("lied.flac", asMP3(100))); code != 404 {
		t.Errorf("FLAC: %d", code)
	}
}

func TestBadRecordingsDoNoHarm(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	le := binary.LittleEndian
	whole := asWAV(1, 16, 1, 1)
	change := func(at int, b ...byte) []byte { return slices.Concat(whole[:at], b, whole[at+len(b):]) }
	liar := bytes.Replace(asMP3(3), []byte("\x00\x00\x02\x00"), []byte("\x7F\x7F\x7F\x7F"), 1)
	parts := []byte("RIFF\x00\x00\x00\x00WAVE")
	for range 5000 {
		parts = append(parts, "junk\x00\x00\x00\x00"...)
	}
	const format = 12 + 12 + 8
	for name, data := range map[string][]byte{
		"leer.mp3": {}, "leer.wav": {}, "kurz.wav": []byte("RIFF\x00\x00\x00\x00WAVE"), "rauschen.mp3": noise(3 << 20), "nullen.mp3": make([]byte, 3<<20), "einsen.mp3": bytes.Repeat([]byte{0xFF}, 1<<20),
		"luege.mp3": liar, "wenig.mp3": asMP3(3), "teile.wav": parts, "riesig.wav": append([]byte("RIFF\x00\x00\x00\x00WAVEjunk"), le.AppendUint32(nil, 1<<32-2)...),
		"keine-kanaele.wav": change(format+2, 0, 0), "kein-block.wav": change(format+12, 0, 0), "adpcm.wav": change(format, 2), "null-bits.wav": change(format+14, 0, 0),
	} {
		id := a.upload(name, data)
		began := time.Now()
		if code, raw := a.wave("/api/admin/files/" + id); code != 404 {
			t.Errorf("%s: %d %.80q", name, code, raw)
		}
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s: %s", name, took)
		}
		if info, err := os.Stat(r.srv.wavePath(id)); err != nil || info.Size() != 0 {
			t.Errorf("%s: nicht gemerkt: %v", name, err)
		}
	}
	// Floats that are no numbers.
	nan := asWAV(3, 32, 1, 1)
	for i := 100; i+4 < len(nan); i += 8 {
		le.PutUint32(nan[i:], 0x7FC00000)
	}
	if code, _ := a.wave("/api/admin/files/" + a.upload("nan.wav", nan)); code != 200 {
		t.Errorf("Keine Zahlen: %d", code)
	}
}

func TestWaveGoesWithTheFile(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	one, two := a.upload("a.mp3", asMP3(50)), a.upload("b.mp3", asMP3(50))
	a.wave("/api/admin/files/" + one)
	a.wave("/api/admin/files/" + two)
	r.srv.tidyFound(context.Background())
	if !exists(r.srv.wavePath(one)) || !exists(r.srv.wavePath(two)) {
		t.Fatal("Aufräumen nimmt, was noch gebraucht wird")
	}
	a.want(204, "DELETE", "/api/admin/files/"+one, nil, nil)
	a.want(204, "DELETE", "/api/admin/trash/"+one, nil, nil)
	if exists(r.srv.wavePath(one)) {
		t.Fatal("Die Wellenform hat die Datei überlebt")
	}
	os.WriteFile(r.srv.wavePath(one), []byte("x"), 0o600)
	r.srv.tidyFound(context.Background())
	if exists(r.srv.wavePath(one)) || !exists(r.srv.wavePath(two)) {
		t.Fatal("Aufräumen hat das Falsche getan")
	}
}

// Strangers see a waveform exactly when they may play the file, and playing is no download.
func TestVisitorsPlay(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	root, beside := a.folder(nil, "Folgen"), a.folder(nil, "Privat")
	in, out := a.uploadTo(root, "1.mp3", asMP3(200)), a.uploadTo(beside, "2.mp3", asMP3(200))
	open := a.shareFolder("folder", "Podcast", root, nil)
	closed := a.shareFolder("folder", "Geheim", root, map[string]any{"password": "ein gutes Passwort"})
	few := a.shareFolder("folder", "Wenige", root, map[string]any{"maxDownloads": 3})
	v := r.visitor()
	base := func(slug, id string) string { return "/api/share/" + slug + "/files/" + id }
	for _, x := range []struct {
		what, path string
		status     int
	}{
		{"nebenan", base(open.Slug, out), 404}, {"mit Höchstzahl", base(few.Slug, in), 404}, {"ohne Passwort", base(closed.Slug, in), 401},
	} {
		if code, _ := v.wave(x.path); code != x.status {
			t.Errorf("Wellenform %s: %d statt %d", x.what, code, x.status)
		}
	}
	if exists(r.srv.wavePath(in)) || exists(r.srv.wavePath(out)) {
		t.Error("Gerechnet, bevor der Link geprüft war")
	}
	if code, got := v.wave(base(open.Slug, in)); code != 200 || len(got) != waveBars {
		t.Errorf("Wellenform: %d", code)
	}

	// Chromecast fetches by itself, but only what needs no password.
	for range 3 {
		res, raw := v.get(base(open.Slug, in)+"/preview", map[string]string{"Range": "bytes=100-299"})
		if res.StatusCode != 206 || len(raw) != 200 || res.Header.Get("Cross-Origin-Resource-Policy") != "cross-origin" || !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("Abspielen: %d, %d Bytes, %v", res.StatusCode, len(raw), res.Header)
		}
	}
	if code := v.unlock(closed.Slug, "ein gutes Passwort"); code != 204 {
		t.Fatal(code)
	}
	if res, _ := v.get(base(closed.Slug, in)+"/preview", nil); res.StatusCode != 200 || res.Header.Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("Mit Passwort: %d %q", res.StatusCode, res.Header.Get("Cross-Origin-Resource-Policy"))
	}
	var page struct{ Protected bool }
	if v.want(200, "GET", "/api/share/"+closed.Slug, nil, &page); !page.Protected {
		t.Error("Die Seite weiß nichts vom Passwort")
	}
	var sh testShare
	if a.want(200, "GET", "/api/admin/shares/"+open.ID, nil, &sh); sh.DownloadCount != 0 {
		t.Errorf("Abspielen zählt als %d Downloads", sh.DownloadCount)
	}
}
