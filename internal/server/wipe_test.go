package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/wipe"
)

// remains lists every file below the folders.
func remains(t *testing.T, dirs ...string) []string {
	t.Helper()
	var out []string
	for _, dir := range dirs {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(dir, p)
				out = append(out, rel)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func TestWipeAsksProperly(t *testing.T) {
	t.Parallel()
	called := make(chan struct{})
	r := newRig(t, func(_ *config.Config, o *Options) { o.Stop = func() { close(called) } })
	admin := r.admin()
	host := r.cfg.Name()
	for _, in := range []map[string]any{
		{"mode": "all", "confirm": host, "password": testPassword},
		{"mode": "uninstall", "confirm": "", "password": testPassword},
		{"mode": "uninstall", "confirm": "other.example.org", "password": testPassword},
	} {
		admin.want(400, "POST", "/api/admin/wipe", in, nil)
	}
	admin.want(403, "POST", "/api/admin/wipe", map[string]any{"mode": "uninstall", "confirm": host, "password": "wrong"}, nil)
	r.visitor().want(401, "POST", "/api/admin/wipe", map[string]any{"mode": "uninstall", "confirm": host, "password": testPassword}, nil)
	if o, _ := wipe.Pending(r.cfg.DataDir); o != nil {
		t.Fatalf("%+v", o)
	}
	var out struct{ URL string }
	admin.want(202, "POST", "/api/admin/wipe", map[string]any{"mode": "reset", "confirm": strings.ToUpper(host), "password": testPassword}, &out)
	_, code, _ := strings.Cut(out.URL, "/admin/setup#")
	o, err := wipe.Pending(r.cfg.DataDir)
	if err != nil || o == nil || o.Mode != wipe.Reset || code == "" || !strings.HasPrefix(o.SetupCode, store.Hash(code)+" ") || strings.Contains(o.SetupCode, code) {
		t.Fatalf("%q %+v %v", out.URL, o, err)
	}
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("The server did not notice the wish")
	}
}

func TestWipeWithAnAPIKey(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	var k struct{ Secret string }
	r.admin().want(200, "POST", "/api/admin/keys", map[string]any{"name": "all", "scope": "full"}, &k)
	v := r.visitor()
	v.key = k.Secret
	res := v.request("POST", "/api/admin/wipe", strings.NewReader(`{"mode":"uninstall","confirm":"localhost","password":"`+testPassword+`"}`), map[string]string{"Content-Type": "application/json"})
	res.Body.Close()
	if o, _ := wipe.Pending(r.cfg.DataDir); res.StatusCode != 401 && res.StatusCode != 403 || o != nil {
		t.Fatal(res.StatusCode, o)
	}
}

// full makes folders with something of everything, and a bucket with copies, a leftover, half an upload and files of others.
func full(t *testing.T) (*config.Config, *bucket, http.RoundTripper) {
	t.Helper()
	b := &bucket{objects: map[string][]byte{"parcelyard/one": []byte("1"), "parcelyard/orphan": []byte("2"), "earlier/two": []byte("3"), "holiday/mine.jpg": []byte("not ours"), "parcelyards.txt": []byte("not ours")},
		parts: map[string]map[string][]byte{"parcelyard/half": {"00001": []byte("x")}, "others/half": {"00001": []byte("x")}}}
	ts := httptest.NewTLSServer(b)
	t.Cleanup(ts.Close)
	cfg := &config.Config{DataDir: t.TempDir(), Volumes: []config.Volume{{Name: "second", Dir: t.TempDir()}},
		R2: config.R2{Endpoint: ts.URL, Bucket: "bucket", KeyID: "key-id", Secret: "secret"}}
	st, err := store.Open(filepath.Join(cfg.DataDir, wipe.Database))
	if err != nil {
		t.Fatal(err)
	}
	for id, key := range map[string]string{"a": "parcelyard/one", "b": "earlier/two"} {
		if err := st.R2Add(context.Background(), store.R2Object{FileID: id, Key: key, Size: 1, State: "ready"}); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	for _, dir := range []string{cfg.DataDir, cfg.Volumes[0].Dir} {
		for _, name := range []string{"blobs/ab/abc", "uploads/x", "mine/keep.txt"} {
			p := filepath.Join(dir, name)
			if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("x"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range []string{"covers/c", "thumbs/ab/t", "backups/parcelyard-1.db"} {
		p := filepath.Join(cfg.DataDir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("x"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	return cfg, b, ts.Client().Transport
}

func TestWipeTakesAllOfOursAndNothingElse(t *testing.T) {
	t.Parallel()
	for _, mode := range []wipe.Mode{wipe.Reset, wipe.Uninstall} {
		cfg, b, way := full(t)
		o := wipe.Order{Mode: mode}
		if mode == wipe.Reset {
			_, o.SetupCode = newSetupCode()
		}
		if err := wipe.Ask(cfg.DataDir, o); err != nil {
			t.Fatal(err)
		}
		left, err := wipe.Run(context.Background(), cfg, &o, way, func(wipe.Step) {})
		if err != nil || len(left) != 2 {
			t.Fatalf("%s: %v %v", mode, left, err)
		}
		if len(b.objects) != 2 || b.objects["holiday/mine.jpg"] == nil || b.objects["parcelyards.txt"] == nil || len(b.parts) != 1 || b.parts["others/half"] == nil {
			t.Errorf("%s: the bucket holds %v %v", mode, b.objects, b.parts)
		}
		got := remains(t, cfg.DataDir, cfg.Volumes[0].Dir)
		want := []string{"mine/keep.txt", "mine/keep.txt", "removed"}
		if mode == wipe.Reset {
			want = []string{"mine/keep.txt", "mine/keep.txt", wipe.Database}
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s: %v", mode, got)
		}
		if wipe.Removed(cfg.DataDir) != (mode == wipe.Uninstall) {
			t.Errorf("%s: removed is wrong", mode)
		}
		if mode == wipe.Reset {
			st, err := store.Open(filepath.Join(cfg.DataDir, wipe.Database))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			if code, _ := st.Setting(context.Background(), "setup_code"); code != o.SetupCode {
				t.Errorf("setup code %q", code)
			}
			if have, _ := st.R2Objects(context.Background()); len(have) != 0 {
				t.Errorf("%v", have)
			}
		}
	}
}

func TestWipeTouchesNothingWithoutR2(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*config.Config, *bucket){
		"unreachable":  func(_ *config.Config, b *bucket) { b.fail = true },
		"wrong key":    func(c *config.Config, _ *bucket) { c.R2.KeyID = "other" },
		"switched off": func(c *config.Config, _ *bucket) { c.R2 = config.R2{} },
	} {
		cfg, b, way := full(t)
		change(cfg, b)
		before := remains(t, cfg.DataDir, cfg.Volumes[0].Dir)
		o := wipe.Order{Mode: wipe.Uninstall}
		_, err := wipe.Run(context.Background(), cfg, &o, way, func(wipe.Step) {})
		var untouched wipe.Untouched
		if !errors.As(err, &untouched) {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "switched off" && !errors.Is(err, wipe.ErrR2Off) {
			t.Errorf("%v", err)
		}
		after := remains(t, cfg.DataDir, cfg.Volumes[0].Dir)
		if strings.Join(before, " ") != strings.Join(after, " ") {
			t.Errorf("%s: before %v, after %v", name, before, after)
		}
		if err := errors.Join(wipe.Ask(cfg.DataDir, o), wipe.GiveUp(cfg.DataDir, err)); err != nil {
			t.Fatal(err)
		}
		if p, _ := wipe.Pending(cfg.DataDir); p != nil || wipe.Problem(cfg.DataDir) == "" {
			t.Errorf("%s: %v %q", name, p, wipe.Problem(cfg.DataDir))
		}
	}
}

func TestWipeGoesOnAfterACrash(t *testing.T) {
	t.Parallel()
	cfg, b, way := full(t)
	o := wipe.Order{Mode: wipe.Uninstall}
	if err := wipe.Ask(cfg.DataDir, o); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := wipe.Run(ctx, cfg, &o, way, func(s wipe.Step) {
		if s.What == "files" {
			cancel() // in the middle of it
		}
	}); err == nil {
		t.Fatal("It should have stopped")
	}
	again, err := wipe.Pending(cfg.DataDir)
	if err != nil || again == nil {
		t.Fatal(again, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, wipe.Database)); err != nil {
		t.Fatal("The database went before the files")
	}
	if _, err := wipe.Run(context.Background(), cfg, again, way, func(wipe.Step) {}); err != nil {
		t.Fatal(err)
	}
	if got := remains(t, cfg.DataDir, cfg.Volumes[0].Dir); strings.Join(got, " ") != "mine/keep.txt mine/keep.txt removed" || len(b.objects) != 2 {
		t.Fatalf("%v %v", got, b.objects)
	}
}

func TestWipeScreen(t *testing.T) {
	t.Parallel()
	p := &WipeScreen{}
	ask := func(path string) (int, string) {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String()
	}
	p.Step(wipe.Step{What: "r2", Gone: 3})
	if code, body := ask("/api/admin/status"); code != 503 || !strings.Contains(body, `"gone":3`) || !strings.Contains(body, `"wiping"`) {
		t.Error(code, body)
	}
	p.Removed()
	if code, body := ask("/api/admin/status"); code != 410 || !strings.Contains(body, `"removed"`) {
		t.Error(code, body)
	}
	if code, _ := ask("/healthz"); code != 200 {
		t.Error(code)
	}
	if code, _ := ask("/s/something"); code != 410 {
		t.Error(code)
	}
}
