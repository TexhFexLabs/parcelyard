package server

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
)

// picture describes a tree: folders, contents and dates.
func picture(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		switch {
		case rel == journalName:
		case d.IsDir():
			out[rel] = "folder"
		case d.Type().IsRegular():
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			info, _ := d.Info()
			out[rel] = sum(raw) + " " + info.ModTime().UTC().Truncate(time.Millisecond).String()
		default:
			out[rel] = "other"
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if b[k] != v {
			t.Errorf("%s: %q instead of %q", k, b[k], v)
		}
	}
	for k := range b {
		if _, known := a[k]; !known {
			t.Errorf("%s is extra", k)
		}
	}
}

func put(t *testing.T, root, name string, data []byte, at time.Time) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) export(target string, check bool) *TreeReport {
	r.t.Helper()
	rep, err := Export(context.Background(), r.cfg, r.store, target, check, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

func (r *rig) bringIn(source string, folder ...string) *TreeReport {
	r.t.Helper()
	rep, err := Import(context.Background(), r.cfg, r.store, source, "", folder, "", nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

// TestTreeGoesInACircle: in, out, in again and out again. The servers are running all the while.
func TestTreeGoesInACircle(t *testing.T) {
	t.Parallel()
	source, one, two := t.TempDir(), t.TempDir(), t.TempDir()
	then := time.Date(2019, 3, 4, 5, 6, 7, 890e6, time.UTC)
	put(t, source, "Uni/Math/sheet 1.pdf", noise(2<<20+5), then)
	put(t, source, "Uni/Math/empty.txt", nil, then.Add(time.Hour))
	put(t, source, "Uni/notes.md", []byte("# Ä ö ü"), then.Add(time.Minute))
	put(t, source, "Photos/.hidden", []byte("x"), then)
	put(t, source, "same.txt", []byte("x"), then)
	put(t, source, "-rf *; $(rm) 'q' \"z\".txt", []byte("evil"), then)
	os.MkdirAll(filepath.Join(source, "Empty", "Even emptier"), 0o700)

	r1, _ := twoDisks(t)
	if rep := r1.bringIn(source); rep.Files != 6 || len(rep.Problems) != 0 || len(rep.Notes) != 0 {
		t.Fatalf("%+v", rep)
	}
	if rep := r1.export(one, true); rep.Files != 6 || len(rep.Problems) != 0 {
		t.Fatalf("%+v", rep)
	}
	same(t, picture(t, source), picture(t, one))
	r2, _ := twoDisks(t)
	r2.bringIn(one)
	r2.export(two, false)
	same(t, picture(t, source), picture(t, two))
	// Nothing to do the second time, in either direction.
	if rep := r1.bringIn(source); rep.Files != 0 || rep.There != 6 {
		t.Fatalf("imported twice: %+v", rep)
	}
	if rep := r1.export(one, false); rep.Files != 0 || rep.There != 6 {
		t.Fatalf("exported twice: %+v", rep)
	}
	empty(t, r1.cfg.DataDir, r2.cfg.DataDir)
	// The server hands out what came in this way, and the date comes along.
	a := r1.admin()
	for _, f := range a.list("") {
		if f.Name == "same.txt" {
			if res, got := a.get("/api/admin/files/"+f.ID+"/download", nil); string(got) != "x" || res.Header.Get("X-Modified") != "1551675967890" {
				t.Errorf("%q %v", got, res.Header)
			}
		}
	}
}

func TestImportFollowsNoLinks(t *testing.T) {
	t.Parallel()
	secret, source := t.TempDir(), t.TempDir()
	put(t, secret, "secret.txt", []byte("secret"), time.Now())
	put(t, source, "good.txt", []byte("good"), time.Now())
	os.Symlink(filepath.Join(secret, "secret.txt"), filepath.Join(source, "file"))
	os.Symlink(secret, filepath.Join(source, "folder"))
	os.Symlink("good.txt", filepath.Join(source, "inside"))
	os.Symlink("..", filepath.Join(source, "loop"))
	r, _ := twoDisks(t)
	rep := r.bringIn(source, "New")
	if rep.Files != 1 || len(rep.Notes) != 4 {
		t.Fatalf("%+v", rep)
	}
	_, files, err := r.store.WholeTree(context.Background())
	if err != nil || len(files) != 1 || files[0].Name != "good.txt" {
		t.Fatalf("%+v %v", files, err)
	}
}

func TestImportOfDifficultNames(t *testing.T) {
	t.Parallel()
	source := t.TempDir()
	now := time.Now()
	put(t, source, "line\nbreak.txt", []byte("1"), now)
	put(t, source, "way\\to\\file.txt", []byte("2"), now)
	put(t, source, "gpj.\u202eexe", []byte("3"), now)
	put(t, source, "  ", []byte("4"), now)
	put(t, source, strings.Repeat("l", 245)+".txt", []byte("5"), now)
	r, _ := twoDisks(t)
	rep := r.bringIn(source)
	if rep.Files != 3 || len(rep.Problems) != 2 || len(rep.Notes) != 3 {
		t.Fatalf("%+v", rep)
	}
	// Again: neither copies with numbers nor silence about what is missing.
	if rep := r.bringIn(source); rep.Files != 0 || rep.There != 3 || len(rep.Problems) != 2 {
		t.Fatalf("%+v", rep)
	}
}

func TestImportKeepsWhatIsThere(t *testing.T) {
	t.Parallel()
	source := t.TempDir()
	put(t, source, "plan.txt", []byte("from Nextcloud"), time.Now())
	r, _ := twoDisks(t)
	r.admin().upload("plan.txt", []byte("from Parcelyard"))
	for want := 1; want >= 0; want-- { // the second time it is found under its new name
		if rep := r.bringIn(source); rep.Files != want {
			t.Fatalf("%+v", rep)
		}
	}
	_, files, _ := r.store.WholeTree(context.Background())
	if len(files) != 2 || files[0].Name != "plan (2).txt" || files[1].Name != "plan.txt" || files[1].SHA256 != sum([]byte("from Parcelyard")) {
		t.Fatalf("%+v", files)
	}
}

// TestTreesGoOnAfterABreak stops in the middle and looks at what a second run does.
func TestTreesGoOnAfterABreak(t *testing.T) {
	t.Parallel()
	source, target := t.TempDir(), t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		put(t, source, n+".bin", noise(3<<20+int(n[0])), time.Now())
	}
	r, _ := twoDisks(t)
	half := func(stop func()) Step {
		return func(name string, _, _ int64) {
			if strings.Contains(name, "c.bin") {
				stop()
			}
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	rep, err := Import(ctx, r.cfg, r.store, source, "", nil, "nvme", half(stop))
	if !errors.Is(err, context.Canceled) || rep.Files != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	empty(t, r.cfg.DataDir, r.cfg.Volumes[0].Dir)
	if rep := r.bringIn(source); rep.Files != 2 || rep.There != 2 {
		t.Fatalf("%+v", rep)
	}
	later, end := context.WithCancel(context.Background())
	defer end()
	rep, err = Export(later, r.cfg, r.store, target, false, half(end))
	if !errors.Is(err, context.Canceled) || rep != nil && rep.Files != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if p := picture(t, target); len(p) != 3 { // the folder itself and two files
		t.Fatalf("a half file was left: %v", p)
	}
	if rep := r.export(target, false); rep.Files != 2 || rep.There != 2 {
		t.Fatalf("%+v", rep)
	}
	same(t, picture(t, source), picture(t, target))
}

func TestExportOverwritesNothingForeign(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	target, outside := t.TempDir(), t.TempDir()
	for _, n := range []string{"own.txt", "other.txt", "changed.txt", "redirected.txt"} {
		a.upload(n, []byte("one "+n))
	}
	var dir struct{ ID string }
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "away"}, &dir)
	hidden := a.upload("inner.txt", []byte("inner"))
	a.want(204, "PATCH", "/api/admin/files/"+hidden, map[string]any{"move": true, "folder": dir.ID}, nil)

	put(t, target, "other.txt", []byte("not ours"), time.Now())
	os.Symlink(filepath.Join(outside, "new.txt"), filepath.Join(target, "redirected.txt"))
	os.Symlink(outside, filepath.Join(target, "away"))
	rep := r.export(target, false)
	if rep.Files != 2 || len(rep.Problems) != 3 {
		t.Fatalf("%+v", rep)
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatalf("wrote outside through a link: %v", left)
	}
	if raw, _ := os.ReadFile(filepath.Join(target, "other.txt")); string(raw) != "not ours" {
		t.Fatalf("overwritten: %s", raw)
	}
	// What we wrote follows the changes in Parcelyard, unless somebody has edited it.
	put(t, target, "changed.txt", []byte("by hand"), time.Now().Add(time.Hour))
	a.replace("own.txt", []byte("two"))
	a.replace("changed.txt", []byte("two"))
	rep = r.export(target, false)
	own, _ := os.ReadFile(filepath.Join(target, "own.txt"))
	edited, _ := os.ReadFile(filepath.Join(target, "changed.txt"))
	if string(own) != "two" || string(edited) != "by hand" || rep.Files != 1 || len(rep.Problems) != 4 {
		t.Fatalf("%s, %s, %+v", own, edited, rep)
	}
}

func TestExportFindsDamage(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	target := t.TempDir()
	good, broken := a.upload("good.bin", noise(5000)), a.upload("broken.bin", noise(6000))
	os.WriteFile(blobIn(r.cfg.DataDir, broken), noise(6001)[:6000], 0o600)
	rep := r.export(target, false)
	if rep.Files != 1 || len(rep.Problems) != 1 || !strings.Contains(rep.Problems[0], "broken.bin") || exists(filepath.Join(target, "broken.bin")) {
		t.Fatalf("%+v", rep)
	}
	// Bytes that change on the target without anybody touching the file are only seen with a full check.
	at := filepath.Join(target, "good.bin")
	info, _ := os.Stat(at)
	os.WriteFile(at, noise(5001)[:5000], 0o600)
	os.Chtimes(at, info.ModTime(), info.ModTime())
	if rep := r.export(target, false); rep.There != 1 {
		t.Fatalf("%+v", rep)
	}
	if rep := r.export(target, true); rep.Files != 1 {
		t.Fatalf("damage at the target went unnoticed: %+v", rep)
	}
	if raw, _ := os.ReadFile(at); sum(raw) != sum(noise(5000)) || good == "" {
		t.Fatal("not repaired")
	}
}

// TestExportWithTheSameNameTwice: Parcelyard allows a folder and a file with one name.
func TestExportWithTheSameNameTwice(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "old.d"}, nil)
	a.upload("old.d", []byte("file"))
	a.upload("old (2).d", []byte("other"))
	a.upload(journalName, []byte("harmless"))
	target := t.TempDir()
	for range 2 {
		if rep := r.export(target, true); len(rep.Problems) != 0 || rep.Files+rep.There != 3 {
			t.Fatalf("%+v", rep)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(target, "old (3).d")); string(raw) != "file" {
		t.Fatalf("%v", picture(t, target))
	}
}

func TestTreesStayApartFromParcelyard(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	for _, dir := range []string{r.cfg.DataDir, filepath.Join(fast, "target"), filepath.Dir(fast)} {
		if _, err := Export(context.Background(), r.cfg, r.store, dir, false, nil); err == nil {
			t.Errorf("export to %s", dir)
		}
	}
	for _, dir := range []string{r.cfg.DataDir, filepath.Join(fast, "blobs")} {
		if _, err := Import(context.Background(), r.cfg, r.store, dir, "", nil, "", nil); err == nil {
			t.Errorf("import from %s", dir)
		}
	}
	if _, err := Import(context.Background(), r.cfg, r.store, t.TempDir(), "", nil, "missing", nil); err == nil {
		t.Error("unknown disk")
	}
	if os.Geteuid() == 0 && runtime.GOOS == "linux" {
		os.Chown(r.cfg.DataDir, 65532, 65532)
		if _, err := Export(context.Background(), r.cfg, r.store, t.TempDir(), false, nil); err == nil {
			t.Error("as the wrong user")
		}
	}
}

func TestImportLeavesTheReserve(t *testing.T) {
	t.Parallel()
	r := newRig(t, func(c *config.Config, _ *Options) { c.ReserveBytes = 1 << 60 })
	source := t.TempDir()
	put(t, source, "a.bin", noise(100), time.Now())
	rep, err := Import(context.Background(), r.cfg, r.store, source, "", nil, "", nil)
	if err == nil || rep.Files != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
	empty(t, r.cfg.DataDir)
}
