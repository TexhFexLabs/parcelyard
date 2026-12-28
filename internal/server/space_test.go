package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

type spaceAnswer struct {
	Disks []struct {
		Name    string
		Total   int64
		Free    int64
		Used    store.Space
		Largest []struct{ ID, Name string }
		Days    []store.SpaceDay
		Health  *diskHealth
	}
	R2 struct {
		Enabled bool
		Bytes   int64
	}
	Speeds               []store.Speed
	HomeUpload, HomeSeen float64
	Health               struct {
		State string
		At    int64
	}
}

func empty(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		if left, err := os.ReadDir(filepath.Join(dir, "uploads")); err != nil || len(left) != 0 {
			t.Errorf("Reste in uploads: %v %v", left, err)
		}
	}
}

func TestSpaceTellsWhatLiesWhere(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	big, small := a.upload("gross.bin", noise(3<<20)), a.upload("klein.bin", noise(1000))
	gone := a.upload("weg.bin", noise(5000))
	a.want(204, "DELETE", "/api/admin/files/"+gone, nil, nil)
	a.replace("klein.bin", noise(2000))
	a.want(204, "PUT", "/api/admin/files/"+big+"/volume", map[string]any{"volume": "nvme"}, nil)
	a.waitMove(big)
	var u struct{ ID string }
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "halb.bin", "size": 3 << 20}, &u)
	a.putPart(u.ID, 0, noise(1<<20), "")
	if err := r.srv.noteSpace(context.Background()); err != nil {
		t.Fatal(err)
	}
	var s spaceAnswer
	a.want(200, "GET", "/api/admin/storage", nil, &s)
	ssd, nvme := s.Disks[0], s.Disks[1]
	if want := (store.Space{Files: 2000, Trash: 5000, Earlier: 1000, Uploads: 1 << 20}); ssd.Name != "ssd" || ssd.Used != want {
		t.Errorf("ssd: %+v", ssd)
	}
	if want := (store.Space{Files: 3 << 20}); nvme.Used != want || len(nvme.Largest) != 1 || nvme.Largest[0].ID != big {
		t.Errorf("nvme: %+v", nvme)
	}
	if len(ssd.Largest) != 1 || ssd.Largest[0].ID == small || len(ssd.Days) != 1 || ssd.Days[0].Used != ssd.Used.Sum() || ssd.Total <= 0 {
		t.Errorf("ssd: %+v", ssd)
	}
	if s.R2.Enabled || s.Health.State != "off" {
		t.Errorf("%+v", s)
	}
	a.want(204, "PUT", "/api/admin/home-line", map[string]any{"upload": 42.5}, nil)
	a.want(400, "PUT", "/api/admin/home-line", map[string]any{"upload": -1}, nil)
	a.want(200, "GET", "/api/admin/storage", nil, &s)
	if s.HomeUpload != 42.5 {
		t.Errorf("Leitung: %v", s.HomeUpload)
	}
}

func TestOnlyTheOwnerSeesTheMachine(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	r.admin()
	secret, _, err := r.store.CreateAPIKey(context.Background(), "", "bau", "upload")
	if err != nil {
		t.Fatal(err)
	}
	key, nobody := r.visitor(), r.visitor()
	key.key = secret
	for _, c := range [][2]string{{"GET", "/storage"}, {"GET", "/transfers"}, {"DELETE", "/transfers/move/x"}, {"PUT", "/home-line"},
		{"POST", "/speed/volumes/ssd"}, {"POST", "/speed/r2"}, {"POST", "/speed/line"}, {"GET", "/speed/line/x/down?bytes=1"}, {"POST", "/speed/line/x/up"}, {"POST", "/speed/line/x/end"}} {
		key.want(403, c[0], "/api/admin"+c[1], nil, nil)
		nobody.want(401, c[0], "/api/admin"+c[1], nil, nil)
	}
}

func TestMeasuringADiskLeavesNothing(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	a.want(404, "POST", "/api/admin/speed/volumes/gibtsnicht", map[string]any{}, nil)
	var v store.Speed
	a.want(200, "POST", "/api/admin/speed/volumes/nvme", map[string]any{}, &v)
	if v.Place != "volume:nvme" || v.Up <= 0 || v.Down <= 0 || v.At == 0 {
		t.Fatalf("%+v", v)
	}
	empty(t, r.cfg.DataDir, fast)
	var s spaceAnswer
	a.want(200, "GET", "/api/admin/storage", nil, &s)
	if len(s.Speeds) != 1 || s.Speeds[0] != v {
		t.Fatalf("%+v", s.Speeds)
	}
}

func TestStoppedMeasurementLeavesNothing(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	ctx, stop := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", r.http.URL+"/api/admin/speed/volumes/nvme", strings.NewReader("{}"))
	req.Host = "localhost"
	req.Header.Set("X-Parcelyard", "1")
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		if res, err := a.client.Do(req); err == nil {
			res.Body.Close()
		}
	}()
	busy := func() bool {
		r.srv.gauge.mu.Lock()
		defer r.srv.gauge.mu.Unlock()
		return r.srv.gauge.run != ""
	}
	for end := time.Now().Add(5 * time.Second); !busy(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Die Messung beginnt nicht")
		}
	}
	// The file has no name while it is written. It had one for a moment when it was made.
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if left, _ := os.ReadDir(filepath.Join(fast, "uploads")); len(left) == 0 {
			break
		}
	}
	if !busy() {
		t.Fatal("Die Messung war schon vorbei")
	}
	empty(t, fast)
	// Two at once would halve each other.
	a.want(409, "POST", "/api/admin/speed/volumes/ssd", map[string]any{}, nil)
	stop()
	<-done
	for end := time.Now().Add(5 * time.Second); busy(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Die Messung läuft weiter, obwohl niemand mehr wartet")
		}
	}
	empty(t, r.cfg.DataDir, fast)
	var s spaceAnswer
	a.want(200, "GET", "/api/admin/storage", nil, &s)
	if len(s.Speeds) != 0 {
		t.Fatalf("Ein abgebrochenes Ergebnis wurde gespeichert: %+v", s.Speeds)
	}
}

func TestMeasuringRespectsTheReserve(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *config.Config, _ *Options) { c.ReserveBytes = 1 << 60 })
	r.admin().want(507, "POST", "/api/admin/speed/volumes/server", map[string]any{}, nil)
	empty(t, r.cfg.DataDir)
}

func TestMeasuringTheLine(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	a.want(409, "GET", "/api/admin/speed/line/erfunden/down?bytes=10", nil, nil)
	var l struct {
		Run string
		Max int64
	}
	a.want(200, "POST", "/api/admin/speed/line", map[string]any{}, &l)
	path := "/api/admin/speed/line/" + l.Run
	a.want(409, "POST", "/api/admin/speed/line", map[string]any{}, nil)
	a.want(409, "POST", "/api/admin/speed/volumes/ssd", map[string]any{}, nil)
	if res, got := a.get(path+"/down?bytes=3000000", nil); res.StatusCode != 200 || len(got) != 3000000 {
		t.Fatalf("%d, %d Bytes", res.StatusCode, len(got))
	}
	a.want(400, "GET", path+"/down?bytes=16777217", nil, nil)
	send := func(n int) int {
		res := a.request("POST", path+"/up", bytes.NewReader(make([]byte, n)), nil)
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	if one, two := send(2<<20), send(16<<20+1); one != 200 || two != 413 {
		t.Fatalf("%d %d", one, two)
	}
	a.want(200, "POST", path+"/end", map[string]any{"up": 1000, "down": 2000}, nil)
	a.want(409, "POST", path+"/end", map[string]any{"up": 1000, "down": 2000}, nil)
	a.want(200, "POST", "/api/admin/speed/line", map[string]any{}, &l) // free again
}

func TestMeasuringR2(t *testing.T) {
	t.Parallel()
	r, b := newR2Rig(t, func(c *config.R2) { c.MaxBytes = 100 << 20 })
	a := r.admin()
	var v store.Speed
	a.want(200, "POST", "/api/admin/speed/r2", map[string]any{}, &v)
	if v.Place != "r2" || v.Up <= 0 || v.Down <= 0 {
		t.Fatalf("%+v", v)
	}
	b.mu.Lock()
	for key := range b.objects {
		if strings.Contains(key, "tempo-") {
			t.Errorf("%s liegt noch in R2", key)
		}
	}
	b.mu.Unlock()
	_, writes, reads, err := r.store.R2Usage(context.Background())
	if err != nil || reads != 2 || writes < 2 {
		t.Fatalf("Gebucht: %d Schreiben, %d Lesen, %v", writes, reads, err)
	}
	plain, _ := twoDisks(t)
	plain.admin().want(409, "POST", "/api/admin/speed/r2", map[string]any{}, nil)
}

type transferList struct{ List []liveView }

func (v *visitor) transfer(kind string) *liveView {
	v.rig.t.Helper()
	var l transferList
	v.want(200, "GET", "/api/admin/transfers", nil, &l)
	for _, x := range l.List {
		if x.Kind == kind {
			return &x
		}
	}
	return nil
}

func (v *visitor) waitTransfer(kind string, there bool) *liveView {
	v.rig.t.Helper()
	for range 500 {
		if x := v.transfer(kind); (x != nil) == there {
			return x
		}
		time.Sleep(10 * time.Millisecond)
	}
	v.rig.t.Fatalf("%s: erwartet %v", kind, there)
	return nil
}

func TestRunningDownloadIsShownAndStopped(t *testing.T) {
	t.Parallel()
	r := newRig(t, behindProxy)
	a := r.admin()
	data := noise(24 << 20)
	sh := a.share("Spiel", nil, a.upload("spiel.zip", data))
	res := r.visitor().request("GET", sh.link(0), nil, map[string]string{"CF-IPCountry": "AT", "CF-Connecting-IP": "203.0.113.77", "Range": "bytes=1048576-"})
	defer res.Body.Close()
	if _, err := io.ReadFull(res.Body, make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	x := a.waitTransfer("download", true)
	if x.Name != "spiel.zip" || x.Share != "Spiel" || x.Country != "AT" || x.Size != int64(len(data)) || x.Done < 2<<20 || x.Done >= x.Size {
		t.Fatalf("%+v", x)
	}
	_, raw := a.get("/api/admin/transfers", nil)
	if s := string(raw); strings.Contains(s, "203.0.113") || strings.Contains(s, sh.Slug) {
		t.Fatalf("Adresse oder Link in der Antwort: %s", s)
	}
	a.want(204, "DELETE", "/api/admin/transfers/download/"+x.ID, nil, nil)
	if n, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatalf("Der Download lief zu Ende, %d Bytes", n)
	}
	a.waitTransfer("download", false)
	a.want(404, "DELETE", "/api/admin/transfers/download/"+x.ID, nil, nil)

	// The owner's own download has no place in a room, but can be stopped all the same.
	id := a.upload("eigen.bin", data)
	res = a.request("GET", "/api/admin/files/"+id+"/download", nil, nil)
	defer res.Body.Close()
	x = a.waitTransfer("download", true)
	a.want(204, "DELETE", "/api/admin/transfers/download/"+x.ID, nil, nil)
	if _, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatal("Der eigene Download lief zu Ende")
	}
}

func TestCountryOnlyThroughTheTunnel(t *testing.T) {
	t.Parallel()
	for d, want := range map[Door]string{HomeDoor: "", ProxyDoor: "", FunnelDoor: "", TailnetDoor: "", TunnelDoor: "AT"} {
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(Through(d)(context.Background(), nil))
		req.Header.Set("CF-IPCountry", "AT")
		if visitorCountry(req) != want || country(req) != want {
			t.Errorf("%v: %q, %q", d, visitorCountry(req), country(req))
		}
	}
}

func TestRunningUploadIsShownAndStopped(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	var u store.Upload
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "video.mov", "size": 3 << 20}, &u)
	if a.transfer("upload") != nil {
		t.Fatal("Ein ruhender Upload läuft nicht")
	}
	a.putPart(u.ID, 0, noise(1<<20), "")
	pr, pw := io.Pipe()
	sent := make(chan int, 1)
	go func() {
		req, _ := http.NewRequest("PUT", r.http.URL+"/api/admin/uploads/"+u.ID+"/parts/1", pr)
		req.Host = "localhost"
		req.ContentLength = 1 << 20
		req.Header.Set("X-Parcelyard", "1")
		res, err := a.client.Do(req)
		if err != nil {
			sent <- 0
			return
		}
		res.Body.Close()
		sent <- res.StatusCode
	}()
	pw.Write(make([]byte, 600<<10))
	var x *liveView
	for end := time.Now().Add(5 * time.Second); x == nil || x.Done <= 1<<20; x = a.transfer("upload") {
		if time.Now().After(end) {
			t.Fatalf("%+v", x)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if x.Name != "video.mov" || x.Size != 3<<20 || x.Done > 2<<20 {
		t.Fatalf("%+v", x)
	}
	a.want(204, "DELETE", "/api/admin/transfers/upload/"+u.ID, nil, nil)
	pw.Write(make([]byte, 424<<10))
	pw.Close()
	if code := <-sent; code != 404 {
		t.Fatalf("Ein Teil des abgebrochenen Uploads wurde angenommen: %d", code)
	}
	if a.transfer("upload") != nil || exists(filepath.Join(r.cfg.DataDir, "uploads", u.ID)) {
		t.Fatal("Der Upload ist noch da")
	}
}

func TestMoveCanBeStopped(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	id := a.upload("gross.bin", noise(5<<20))
	// The file is replaced by a pipe, so the copy waits until we have looked.
	pipe := blobIn(r.cfg.DataDir, id)
	os.Remove(pipe)
	if err := exec.Command("mkfifo", pipe).Run(); err != nil {
		t.Skip("mkfifo fehlt")
	}
	a.want(204, "PUT", "/api/admin/files/"+id+"/volume", map[string]any{"volume": "nvme"}, nil)
	w, err := os.OpenFile(pipe, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Write(noise(1000))
	x := a.waitTransfer("move", true)
	for x != nil && x.Waiting {
		x = a.transfer("move")
	}
	if x == nil || x.Name != "gross.bin" || x.Target != "nvme" {
		t.Fatalf("%+v", x)
	}
	a.want(204, "DELETE", "/api/admin/transfers/move/"+id, nil, nil)
	w.Write(noise(1000))
	if f := a.waitMove(id); f.Volume != "ssd" || f.Move != nil {
		t.Fatalf("%+v", f)
	}
	for range 200 {
		if left, _ := os.ReadDir(filepath.Join(fast, "uploads")); len(left) == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	empty(t, fast)
}

// ─── Health ─────────────────────────────────────────────────────────

const smartNVMe = `{"model_name":"WD_BLACK SN850 1TB","smart_status":{"passed":true},"temperature":{"current":44},"power_on_time":{"hours":12000},
"nvme_smart_health_information_log":{"percentage_used":7,"data_units_written":100000000,"media_errors":0}}`
const smartSATA = `{"model_name":"Samsung SSD 850 EVO 250GB","logical_block_size":512,"smart_status":{"passed":true},"temperature":{"current":31},"power_on_time":{"hours":40000},
"ata_smart_attributes":{"table":[{"id":5,"value":100,"raw":{"value":0}},{"id":177,"value":88,"raw":{"value":240}},{"id":187,"value":100,"raw":{"value":0}},{"id":241,"value":99,"raw":{"value":200000000000}}]}}`

// TestScriptAndServerAgree runs the script of the host with a stand-in for smartctl and lets the server read the result.
func TestScriptAndServerAgree(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"bash", "python3", "install"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " fehlt")
		}
	}
	bin, out := t.TempDir(), t.TempDir()
	fake := "#!/bin/sh\nfor d; do :; done\ncase $d in\n/dev/nvme0) cat <<'E'\n" + smartNVMe + "\nE\n;;\n/dev/sda) cat <<'E'\n" + smartSATA + "\nE\n;;\nesac\nexit 4\n"
	if err := os.WriteFile(filepath.Join(bin, "smartctl"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(out, "disks.json")
	cmd := exec.Command("bash", "../../deploy/disks.sh", file, "nvme=/dev/nvme0", "ssd=/dev/sda", "weg=/dev/sdz")
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	fast := t.TempDir()
	r := newRig(t, func(c *config.Config, _ *Options) {
		c.MainName, c.Volumes, c.HealthFile = "ssd", []config.Volume{{Name: "nvme", Dir: fast}}, file
	})
	var s spaceAnswer
	r.admin().want(200, "GET", "/api/admin/storage", nil, &s)
	ssd, nvme := s.Disks[0].Health, s.Disks[1].Health
	if s.Health.State != "ok" || time.Since(time.Unix(s.Health.At, 0)) > time.Minute || ssd == nil || nvme == nil {
		t.Fatalf("%+v", s)
	}
	if *nvme.Wear != 7 || *nvme.Written != 51.2e12 || *nvme.Temperature != 44 || nvme.State != "good" || nvme.Model != "WD_BLACK SN850 1TB" {
		t.Errorf("nvme: %+v", nvme)
	}
	if *ssd.Wear != 12 || *ssd.Written != 102.4e12 || *ssd.Hours != 40000 || *ssd.Errors != 0 {
		t.Errorf("ssd: %+v", ssd)
	}
}

func TestHealthFileIsNotTrusted(t *testing.T) {
	t.Parallel()
	now := time.Now()
	write := func(v any) string {
		path := filepath.Join(t.TempDir(), "p.json")
		raw, isText := v.(string)
		if !isText {
			b, _ := json.Marshal(v)
			raw = string(b)
		}
		os.WriteFile(path, []byte(raw), 0o600)
		return path
	}
	for name, v := range map[string]any{"kein JSON": "x", "zu groß": strings.Repeat(" ", healthMax+1) + "{}", "andere Form": `{"version":2,"time":1}`, "Zukunft": map[string]any{"version": 1, "time": now.Unix() + 9999}} {
		if _, err := parseHealth(write(v), now); err == nil {
			t.Errorf("%s: angenommen", name)
		}
	}
	if _, err := parseHealth(t.TempDir(), now); err == nil {
		t.Error("Ordner angenommen")
	}
	v, err := parseHealth(write(map[string]any{"version": 1, "time": now.Add(-5 * time.Hour).Unix(), "disks": []any{
		map[string]any{"name": "a", "model": "X\x1b[31m" + strings.Repeat("y", 100), "passed": false, "temperature": 9999, "wear": 85, "errors": 3},
	}}), now)
	if err != nil || v.State != "old" {
		t.Fatalf("%+v %v", v, err)
	}
	if d := v.disks["a"]; d.Temperature != nil || len(d.Model) != 60 || strings.Contains(d.Model, "\x1b") || d.State != "bad" || strings.Join(d.Reasons, " ") != "failing errors wear" {
		t.Errorf("%+v", d)
	}
}
