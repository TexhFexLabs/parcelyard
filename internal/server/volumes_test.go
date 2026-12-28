package server

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
)

func twoDisks(t *testing.T) (*rig, string) {
	fast := t.TempDir()
	return newRig(t, func(c *config.Config, _ *Options) {
		c.MainName, c.Volumes = "ssd", []config.Volume{{Name: "nvme", Dir: fast}}
	}), fast
}

type listed struct {
	ID, Name, Volume string
	Move             *struct{ Target, Error string }
}

func (v *visitor) list(folder string) (out []listed) {
	v.rig.t.Helper()
	var b struct{ Files []listed }
	v.want(200, "GET", "/api/admin/browse?folder="+folder, nil, &b)
	return b.Files
}

func (v *visitor) waitMove(id string) listed {
	v.rig.t.Helper()
	for range 300 {
		var f listed
		v.want(200, "GET", "/api/admin/files/"+id, nil, &f)
		if f.Move == nil || f.Move.Error != "" {
			return f
		}
		time.Sleep(10 * time.Millisecond)
	}
	v.rig.t.Fatal("Verschieben wird nicht fertig")
	return listed{}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestMoveBetweenDisks(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	data := noise(3<<20 + 17)
	id := a.upload("gross.bin", data)
	if !exists(blobIn(r.cfg.DataDir, id)) {
		t.Fatal("Liegt nicht auf der Hauptplatte")
	}
	a.want(400, "PUT", "/api/admin/files/"+id+"/volume", map[string]any{"volume": "gibtsnicht"}, nil)
	a.want(204, "PUT", "/api/admin/files/"+id+"/volume", map[string]any{"volume": "nvme"}, nil)
	if f := a.waitMove(id); f.Volume != "nvme" || f.Move != nil {
		t.Fatalf("%+v", f)
	}
	if exists(blobIn(r.cfg.DataDir, id)) || !exists(blobIn(fast, id)) {
		t.Fatal("Nach dem Verschieben liegt die Datei falsch")
	}
	if _, got := a.get("/api/admin/files/"+id+"/download", nil); !bytes.Equal(got, data) {
		t.Fatal("Der Inhalt hat sich geändert")
	}
	if left, _ := os.ReadDir(filepath.Join(fast, "uploads")); len(left) != 0 {
		t.Fatalf("Reste: %v", left)
	}
}

// TestDamagedFileStaysWhereItIs: the copy differs from the known checksum, so the original must not be removed.
func TestDamagedFileStaysWhereItIs(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	id := a.upload("a.bin", noise(5000))
	if err := os.WriteFile(blobIn(r.cfg.DataDir, id), noise(4000), 0o600); err != nil {
		t.Fatal(err)
	}
	a.want(204, "PUT", "/api/admin/files/"+id+"/volume", map[string]any{"volume": "nvme"}, nil)
	if f := a.waitMove(id); f.Volume != "ssd" || f.Move == nil || f.Move.Error != "checksum" {
		t.Fatalf("%+v", f)
	}
	if !exists(blobIn(r.cfg.DataDir, id)) || exists(blobIn(fast, id)) {
		t.Fatal("Das Original ist weg oder die falsche Kopie blieb")
	}
}

func TestFolderChoosesTheDisk(t *testing.T) {
	t.Parallel()
	r, fast := twoDisks(t)
	a := r.admin()
	var top, sub struct{ ID string }
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "Oben"}, &top)
	a.want(200, "POST", "/api/admin/folders", map[string]any{"name": "Unten", "parent": top.ID}, &sub)
	old := a.upload("alt.bin", noise(100))
	a.want(204, "PATCH", "/api/admin/files/"+old, map[string]any{"move": true, "folder": sub.ID}, nil)
	a.want(204, "PUT", "/api/admin/folders/"+top.ID+"/volume?all=1", map[string]any{"volume": "nvme"}, nil)
	if f := a.waitMove(old); f.Volume != "nvme" {
		t.Fatalf("%+v", f)
	}
	var u struct{ ID string }
	a.want(200, "POST", "/api/admin/uploads", map[string]any{"name": "neu.bin", "size": 5, "folder": sub.ID}, &u)
	if !exists(filepath.Join(fast, "uploads", u.ID)) {
		t.Fatal("Der Upload liegt nicht auf der Platte des Ordners")
	}
	a.want(204, "DELETE", "/api/admin/uploads/"+u.ID, nil, nil)
	if exists(filepath.Join(fast, "uploads", u.ID)) {
		t.Fatal("Der abgebrochene Upload liegt noch da")
	}
}

func TestTrash(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	var dir struct{ ID string }
	a.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Uni", "Mathe"}}, &dir)
	id := a.upload("blatt.pdf", []byte("inhalt"))
	a.want(204, "PATCH", "/api/admin/files/"+id, map[string]any{"move": true, "folder": dir.ID}, nil)
	sh := a.share("Blatt", nil, id)
	a.want(204, "DELETE", "/api/admin/folders/"+dir.ID, nil, nil)
	if res, _ := r.visitor().get(sh.link(0), nil); res.StatusCode != 404 {
		t.Fatalf("Gelöschtes wird noch ausgeliefert: %d", res.StatusCode)
	}
	var bin struct {
		Files []struct {
			ID   string
			Path []string
		}
	}
	a.want(200, "GET", "/api/admin/trash", nil, &bin)
	if len(bin.Files) != 1 || len(bin.Files[0].Path) != 2 || bin.Files[0].Path[1] != "Mathe" {
		t.Fatalf("%+v", bin)
	}
	a.want(204, "POST", "/api/admin/trash/"+id+"/restore", nil, nil)
	if _, got := a.get("/api/admin/files/"+id+"/download", nil); string(got) != "inhalt" {
		t.Fatalf("%q", got)
	}
	a.want(200, "POST", "/api/admin/folders/ensure", map[string]any{"path": []string{"Uni", "Mathe"}}, &dir)
	if files := a.list(dir.ID); len(files) != 1 {
		t.Fatalf("Nicht am alten Ort: %+v", files)
	}
	a.want(204, "DELETE", "/api/admin/files/"+id, nil, nil)
	a.want(204, "DELETE", "/api/admin/trash/"+id, nil, nil)
	if exists(r.srv.blobPath(id)) {
		t.Fatal("Die Datei liegt noch auf der Platte")
	}
}

func (v *visitor) replace(name string, data []byte) string {
	v.rig.t.Helper()
	var u struct{ ID string }
	v.want(200, "POST", "/api/admin/uploads", map[string]any{"name": name, "size": len(data), "replace": true}, &u)
	if code := v.putPart(u.ID, 0, data, sum(data)); code != 200 {
		v.rig.t.Fatal(code)
	}
	v.want(202, "POST", "/api/admin/uploads/"+u.ID+"/complete", map[string]any{}, nil)
	v.waitUpload(u.ID)
	return u.ID
}

func TestReplacingKeepsEarlierContents(t *testing.T) {
	t.Parallel()
	r, _ := twoDisks(t)
	a := r.admin()
	one := a.upload("plan.txt", []byte("eins"))
	sh := a.share("Plan", nil, one)
	two := a.replace("plan.txt", []byte("zwei!"))
	three := a.replace("plan.txt", []byte("drei!!"))
	if files := a.list(""); len(files) != 1 || files[0].Name != "plan.txt" || files[0].ID != three {
		t.Fatalf("%+v", files)
	}
	// The link stays and hands out the newest content.
	if _, got := r.visitor().get(sh.link(0), nil); string(got) != "drei!!" {
		t.Fatalf("Freigabe liefert %q", got)
	}
	var past []struct{ ID string }
	a.want(200, "GET", "/api/admin/files/"+three+"/history", nil, &past)
	if len(past) != 2 || past[0].ID != two || past[1].ID != one {
		t.Fatalf("%+v", past)
	}
	a.want(404, "POST", "/api/admin/files/"+three+"/history/"+three, nil, nil)
	a.want(200, "POST", "/api/admin/files/"+three+"/history/"+one, nil, nil)
	if _, got := a.get("/api/admin/files/"+one+"/download", nil); string(got) != "eins" {
		t.Fatalf("%q", got)
	}
	a.want(200, "GET", "/api/admin/files/"+one+"/history", nil, &past)
	if len(past) != 2 || past[0].ID != three {
		t.Fatalf("%+v", past)
	}
	// Emptying the trash also removes the earlier contents.
	a.want(204, "DELETE", "/api/admin/files/"+one, nil, nil)
	a.want(204, "DELETE", "/api/admin/trash", nil, nil)
	for _, id := range []string{one, two, three} {
		if exists(blobIn(r.cfg.DataDir, id)) {
			t.Errorf("%s liegt noch auf der Platte", id)
		}
	}
}
