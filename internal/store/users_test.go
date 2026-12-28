package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// rows writes down every row of every table that was there before.
func rows(t *testing.T, path string, tables []string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out strings.Builder
	for _, table := range tables {
		rs, err := db.Query("SELECT * FROM " + table)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rs.Columns()
		var lines []string
		for rs.Next() {
			cells, to := make([]any, len(cols)), make([]any, len(cols))
			for i := range cells {
				to[i] = &cells[i]
			}
			if err := rs.Scan(to...); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, fmt.Sprint(cells))
		}
		rs.Close()
		slices.Sort(lines)
		fmt.Fprintln(&out, table, lines)
	}
	return out.String()
}

func tables(t *testing.T, path string) (out []string) {
	t.Helper()
	db, _ := sql.Open("sqlite", path)
	defer db.Close()
	rs, err := db.Query("SELECT name FROM sqlite_schema WHERE type = 'table' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	for rs.Next() {
		var name string
		rs.Scan(&name)
		out = append(out, name)
	}
	return
}

// TestAccountsChangeNothingForTheAdmin goes from the version before accounts to this one.
func TestAccountsChangeNothingForTheAdmin(t *testing.T) {
	path := old(t, 8)
	all := tables(t, path)
	before := rows(t, path, all)
	st := must(Open(path))(t)
	if u := must(st.SessionUser(ctx, "sitzung"))(t); !u.IsAdmin() {
		t.Errorf("Die Sitzung gehört %+v", u)
	}
	if hash := must(st.Setting(ctx, "password"))(t); hash != "geheim" {
		t.Error("Das Passwort ist weg")
	}
	st.Close()
	if after := rows(t, path, all); after != before {
		t.Errorf("Vorhandenes hat sich geändert:\n%s\n%s", before, after)
	}
	st = must(Open(path))(t)
	defer st.Close()
	k := must(st.CheckAPIKey(ctx, "schluessel"))(t)
	if !k.User.IsAdmin() {
		t.Errorf("Der Schlüssel gehört %+v", k.User)
	}
	if l := must(st.Folders(ctx, ""))(t); len(l) != 1 || len(must(st.Shares(ctx, ""))(t)) != 2 {
		t.Errorf("%+v", l)
	}
}

// TestNothingIsLeftToTheAdmin: an account cannot disappear while something is still entered under its name. Otherwise that
// would become the admin's, because what has no owner is his.
func TestNothingIsLeftToTheAdmin(t *testing.T) {
	st := open(t)
	id, _, err := st.CreateUser(ctx, "anna", RoleMember, 1000)
	if err != nil {
		t.Fatal(err)
	}
	must(st.CreateShare(ctx, id, "s"))(t)
	if _, err := st.db.Exec("DELETE FROM users WHERE id = ?", id); err == nil {
		t.Fatal("Das Konto ging, die Freigabe blieb")
	}
	if _, err := st.DeleteUser(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	// A request that was already on its way comes too late.
	if _, err := st.CreateShare(ctx, id, "zu spät"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Freigabe für ein gelöschtes Konto: %v", err)
	}
	if _, err := st.CreateTag(ctx, id, "zu spät", "red"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Schlagwort für ein gelöschtes Konto: %v", err)
	}
	if _, _, err := st.CreateAPIKey(ctx, id, "zu spät", "full"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Schlüssel für ein gelöschtes Konto: %v", err)
	}
	if n := len(must(st.Shares(ctx, ""))(t)) + len(must(st.Tags(ctx, ""))(t)) + len(must(st.APIKeys(ctx, ""))(t)); n != 0 {
		t.Errorf("%d Dinge beim Admin", n)
	}
}
