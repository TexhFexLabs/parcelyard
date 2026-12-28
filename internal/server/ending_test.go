package server

import "testing"

func TestDeletingEndsEmptyShares(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	a := r.admin()
	one, two, three := a.upload("a.txt", []byte("a")), a.upload("b.txt", []byte("b")), a.upload("c.txt", []byte("c"))
	single, both := a.share("Einzeln", nil, one), a.share("Beide", nil, one, two)
	root := a.folder(nil, "Reise")
	inside := a.uploadTo(root, "d.txt", []byte("d"))
	folder := a.shareFolder("folder", "Norwegen", root, nil)

	type touched struct {
		Name string
		Ends bool
	}
	ask := func(files, folders []string) (out []touched) {
		t.Helper()
		a.want(200, "POST", "/api/admin/deletion", map[string]any{"files": files, "folders": folders}, &out)
		return
	}
	if got := ask([]string{one}, nil); len(got) != 2 || got[0] != (touched{"Einzeln", true}) || got[1] != (touched{"Beide", false}) {
		t.Fatalf("Eine Datei: %+v", got)
	}
	if got := ask([]string{one, two}, nil); len(got) != 2 || !got[0].Ends || !got[1].Ends {
		t.Fatalf("Beide Dateien: %+v", got)
	}
	if got := ask([]string{three}, nil); len(got) != 0 {
		t.Fatalf("Nicht freigegeben: %+v", got)
	}
	if got := ask([]string{inside}, nil); len(got) != 1 || got[0] != (touched{"Norwegen", false}) {
		t.Fatalf("Im freigegebenen Ordner: %+v", got)
	}
	if got := ask(nil, []string{root}); len(got) != 1 || !got[0].Ends {
		t.Fatalf("Der freigegebene Ordner: %+v", got)
	}

	a.want(204, "DELETE", "/api/admin/files/"+one+"?shares=1", nil, nil)
	a.want(404, "GET", "/api/admin/shares/"+single.ID, nil, nil)
	a.want(200, "GET", "/api/admin/shares/"+both.ID, nil, nil)
	r.visitor().want(404, "GET", "/api/share/"+single.Slug, nil, nil)
	a.want(204, "DELETE", "/api/admin/folders/"+root+"?shares=1", nil, nil)
	a.want(404, "GET", "/api/admin/shares/"+folder.ID, nil, nil)
	// Scripts that do not ask for it keep their shares.
	a.want(204, "DELETE", "/api/admin/files/"+two, nil, nil)
	a.want(200, "GET", "/api/admin/shares/"+both.ID, nil, nil)
}

// The names of shares carry a mark with the account in the database. Nobody is to see it.
func TestDeletionNamesSharesOfMembers(t *testing.T) {
	t.Parallel()
	r := newRig(t, nil)
	m, _ := r.member(r.admin(), "mia", "member", 1<<30)
	id := m.upload("a.txt", []byte("a"))
	m.share("Ferien", nil, id)
	var out []struct{ Name string }
	m.want(200, "POST", "/api/admin/deletion", map[string]any{"files": []string{id}}, &out)
	if len(out) != 1 || out[0].Name != "Ferien" {
		t.Fatalf("%+q", out)
	}
}
