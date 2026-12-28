package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var ctx = context.Background()

func open(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "parcelyard.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// file puts a finished file into the database.
func (s *Store) file(t *testing.T, name string, size int64) string {
	t.Helper()
	u := must(s.CreateUpload(ctx, "", "", name, size, 1<<20, 0))(t)
	if err := s.FinishUpload(ctx, u, "sha-"+u.ID); err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// share offers one file and returns the share with its item.
func (s *Store) share(t *testing.T, name, file string, change func(*Share)) (*Share, Item) {
	t.Helper()
	id := must(s.CreateShare(ctx, "", name))(t)
	must(s.PutVersion(ctx, "", id, "1", nil, []NewItem{{FileID: file}}))(t)
	sh := must(s.Share(ctx, id))(t)
	if change != nil {
		change(sh)
		if err := s.UpdateShare(ctx, sh); err != nil {
			t.Fatal(err)
		}
		sh = must(s.Share(ctx, id))(t)
	}
	return sh, sh.Versions[0].Items[0]
}

func ptr(n int64) *int64 { return &n }

func TestShareStatus(t *testing.T) {
	st := open(t)
	f := st.file(t, "a", 10)
	in := func(d time.Duration) *int64 { return ptr(time.Now().Add(d).Unix()) }
	for i, c := range []struct {
		want   string
		change func(*Share)
	}{
		{"open", func(*Share) {}},
		{"open", func(s *Share) { s.ExpiresAt = in(time.Hour) }},
		{"expired", func(s *Share) { s.ExpiresAt = in(-time.Second) }},
		{"locked", func(s *Share) { s.Locked = true; s.ExpiresAt = in(-time.Second) }},
		{"open", func(s *Share) { s.MaxDownloads = ptr(1) }},
	} {
		if sh, _ := st.share(t, fmt.Sprint(i), f, c.change); sh.Status != c.want {
			t.Errorf("Fall %d: %s statt %s", i, sh.Status, c.want)
		}
	}
	if _, err := st.CreateShare(ctx, "", "0"); !errors.Is(err, ErrExists) {
		t.Errorf("Gleicher Name: %v", err)
	}
	if _, err := st.ShareBySlug(ctx, "gibtesnicht"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Unbekannter Link: %v", err)
	}
}

func TestDownloadsNeverPassTheLimit(t *testing.T) {
	st := open(t)
	sh, it := st.share(t, "s", st.file(t, "a", 1000), func(s *Share) { s.MaxDownloads = ptr(5) })
	var good atomic.Int64
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			if _, err := st.StartDownload(ctx, Visit{Share: sh.ID, Item: it.ID}, it.ID, 1000, 1000, true); err == nil {
				good.Add(1)
			} else if !errors.Is(err, ErrExhausted) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	sh = must(st.Share(ctx, sh.ID))(t)
	if good.Load() != 5 || sh.DownloadCount != 5 || sh.Status != "exhausted" {
		t.Fatalf("%d Downloads, gezählt %d, %s", good.Load(), sh.DownloadCount, sh.Status)
	}
}

func TestReservations(t *testing.T) {
	st := open(t)
	sh, it := st.share(t, "s", st.file(t, "a", 1000), func(s *Share) { s.MaxDownloads = ptr(9) })
	ticket := must(st.StartDownload(ctx, Visit{Share: sh.ID, Item: it.ID}, it.ID, 1000, 1000, true))(t)
	left := func(want int64) {
		t.Helper()
		if got := must(st.TicketLeft(ctx, ticket, it.ID))(t); got != want {
			t.Fatalf("Übrig %d statt %d", got, want)
		}
	}
	left(500) // half the size is spare
	if err := st.TakeBytes(ctx, ticket, it.ID, 501); !errors.Is(err, ErrSpent) {
		t.Fatalf("Zu viel: %v", err)
	}
	if err := st.TakeBytes(ctx, ticket, "andere", 1); !errors.Is(err, ErrSpent) {
		t.Fatalf("Andere Datei: %v", err)
	}
	// 400 of the first 1000 bytes went out.
	if err := st.SettleBytes(ctx, ticket, 1000, 600); err != nil {
		t.Fatal(err)
	}
	left(1100)
	var good atomic.Int64
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if st.TakeBytes(ctx, ticket, it.ID, 300) == nil {
				good.Add(1)
			}
		})
	}
	wg.Wait()
	if good.Load() != 3 {
		t.Fatalf("%d gleichzeitige Reservierungen", good.Load())
	}
	left(200)
	// The server crashes. What was held is there again, once.
	for range 2 {
		if err := st.ReleaseHeld(ctx); err != nil {
			t.Fatal(err)
		}
		left(1100)
	}
	st.db.Exec("UPDATE tickets SET expires_at = 1")
	if err := st.TakeBytes(ctx, ticket, it.ID, 1); !errors.Is(err, ErrSpent) {
		t.Fatalf("Abgelaufen: %v", err)
	}
	if err := st.Tidy(ctx); err != nil {
		t.Fatal(err)
	}
	// A share without a limit leaves no ticket behind.
	open, item := st.share(t, "frei", st.file(t, "b", 10), nil)
	must(st.StartDownload(ctx, Visit{Share: open.ID, Item: item.ID}, item.ID, 10, 10, false))(t)
	var n int
	if st.db.QueryRow("SELECT count(*) FROM tickets").Scan(&n); n != 0 {
		t.Fatalf("%d Tickets", n)
	}
}

func TestChoices(t *testing.T) {
	st := open(t)
	file := st.file(t, "a", 10)
	sh, _ := st.share(t, "s", file, nil)
	if c := must(st.DefaultChoice(ctx))(t); c != Automatic {
		t.Fatal(c)
	}
	if st.SetDefaultChoice(ctx, "quatsch") == nil || st.SetDefaultChoice(ctx, Inherit) == nil {
		t.Fatal("Ungültige Vorgabe angenommen")
	}
	for _, err := range []error{st.SetDefaultChoice(ctx, OnlyServer), st.SetShareChoice(ctx, sh.ID, AlsoR2), st.SetFileChoice(ctx, file, Automatic)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	offers := must(st.Offers(ctx))(t)
	if len(offers) != 1 || offers[0].Own != Automatic || offers[0].OfShare != AlsoR2 || !offers[0].Current {
		t.Fatalf("%+v", offers)
	}
	if err := st.SetFileChoice(ctx, "gibtesnicht", AlsoR2); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// The wish of an upload stays with the file, and goes with it.
	u := must(st.CreateUpload(ctx, "", "", "b", 10, 1<<20, 0))(t)
	if err := st.SetFileChoice(ctx, u.ID, AlsoR2); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishUpload(ctx, u, "x"); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		st.db.QueryRow("SELECT count(*) FROM file_choices").Scan(&n)
		return
	}
	if err := st.DeleteUpload(ctx, u.ID); err != nil || count() != 2 {
		t.Fatalf("%v, %d", err, count())
	}
	dropped := must(st.CreateUpload(ctx, "", "", "c", 10, 1<<20, 0))(t)
	st.SetFileChoice(ctx, dropped.ID, AlsoR2)
	st.DeleteUpload(ctx, dropped.ID)
	st.TrashFile(ctx, u.ID)
	if count() != 1 {
		t.Fatalf("%d Einträge statt 1", count())
	}
}

// old builds a database as an earlier version left it, with some of everything in it.
func old(t *testing.T, version int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "parcelyard.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, m := range migrations[:version] {
		run(m)
	}
	run(fmt.Sprintf("PRAGMA user_version = %d", version))
	later := time.Now().Add(time.Hour).Unix()
	run("INSERT INTO settings VALUES ('password', 'geheim')")
	run("INSERT INTO sessions VALUES (?, ?, ?, ?)", Hash("sitzung"), now(), now(), later)
	run("INSERT INTO api_keys (id, name, hint, token_hash, scope, created_at) VALUES ('k', 'Bau', 'abcd', ?, 'upload', 1)", Hash("schluessel"))
	run("INSERT INTO folders VALUES ('o', NULL, 'Ordner', 1)")
	for _, f := range []string{"f1", "f2"} {
		run("INSERT INTO files (id, folder_id, name, size, sha256, created_at) VALUES (?, 'o', ?, 100, 'x', 1)", f, f)
	}
	run("INSERT INTO uploads (id, folder_id, name, size, chunk_size, modified, state, created_at, updated_at) VALUES ('u', 'o', 'halb', 100, 50, 1, 'open', 1, ?)", now())
	run("INSERT INTO upload_parts VALUES ('u', 0, 'x')")
	run("INSERT INTO shares (id, slug, name, use_r2, created_at, updated_at) VALUES ('s1', 'link1', 'Mit R2', 1, 1, 1), ('s2', 'link2', 'Ohne R2', 0, 1, 1)")
	if version >= 4 { // from here on Parcelyard writes both, see SetShareChoice
		run("INSERT INTO share_choices VALUES ('s2', 'server')")
	}
	run("INSERT INTO versions (id, share_id, label, seq, created_at) VALUES ('v1', 's1', '1', 1, 1), ('v2', 's2', '1', 1, 1)")
	run("INSERT INTO version_files (id, version_id, file_id, seq) VALUES ('i1', 'v1', 'f1', 1), ('i2', 'v2', 'f2', 1)")
	run("INSERT INTO tickets (token_hash, item_id, bytes_left, expires_at) VALUES (?, 'i1', 70, ?)", Hash("ticket"), later)
	run("INSERT INTO stats VALUES ('2026-12-25', 's1', 'i1', 3, 2, 1)")
	run("INSERT INTO r2_objects VALUES ('f1', 'parcelyard/x', 100, 'ready', 1)")
	return path
}

func TestMigrationsKeepEverything(t *testing.T) {
	for version := 1; version < len(migrations); version++ {
		path := old(t, version)
		for range 2 { // the second start finds nothing to do
			st, err := Open(path)
			if err != nil {
				t.Fatalf("Von Stand %d: %v", version, err)
			}
			s1, s2 := must(st.ShareBySlug(ctx, "link1"))(t), must(st.ShareBySlug(ctx, "link2"))(t)
			if s1.Storage != Inherit || s2.Storage != OnlyServer || s1.Versions[0].Items[0].FileID != "f1" {
				t.Errorf("Freigaben: %+v %+v", s1, s2)
			}
			u := must(st.Upload(ctx, "u"))(t)
			if err := st.CheckSession(ctx, "sitzung"); err != nil || len(u.Parts) != 1 {
				t.Errorf("Sitzung %v, Upload %+v", err, u)
			}
			if _, err := st.CheckAPIKey(ctx, "schluessel"); err != nil {
				t.Error(err)
			}
			if err := st.TakeBytes(ctx, "ticket", "i1", 30); err != nil {
				t.Error(err)
			}
			if key, err := st.R2Ready(ctx, "f1"); err != nil || key != "parcelyard/x" {
				t.Errorf("R2: %s %v", key, err)
			}
			var bad int
			rows, _ := st.db.Query("PRAGMA foreign_key_check")
			for rows.Next() {
				bad++
			}
			rows.Close()
			if bad > 0 {
				t.Errorf("%d kaputte Verweise", bad)
			}
			st.Close()
		}
		copies, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "backups", "before-migration-*.db"))
		if len(copies) != 1 {
			t.Fatalf("Sicherungen vor der Umstellung: %v", copies)
		}
		db, _ := sql.Open("sqlite", copies[0])
		var was int
		db.QueryRow("PRAGMA user_version").Scan(&was)
		db.Close()
		if was != version {
			t.Errorf("Die Sicherung hat Stand %d statt %d", was, version)
		}
	}
}

func TestNoMigrationWithoutBackup(t *testing.T) {
	path := old(t, 3)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "backups"), nil, 0o600); err != nil { // in the way
		t.Fatal(err)
	}
	if st, err := Open(path); err == nil {
		st.Close()
		t.Fatal("Umgestellt, obwohl die Sicherung nicht ging")
	}
	db, _ := sql.Open("sqlite", path)
	defer db.Close()
	var version int
	if db.QueryRow("PRAGMA user_version").Scan(&version); version != 3 {
		t.Fatalf("Stand %d", version)
	}
}

// TestWayBack checks what the previous version relies on: its tables look exactly as it left them.
func TestWayBack(t *testing.T) {
	path := old(t, 3)
	shape := func() (out []string) {
		db, _ := sql.Open("sqlite", path)
		defer db.Close()
		rows, err := db.Query("SELECT name, sql FROM sqlite_schema WHERE type IN ('table', 'index') AND sql IS NOT NULL ORDER BY name")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name, sql string
			rows.Scan(&name, &sql)
			if !slices.Contains([]string{"file_choices", "share_choices", "file_volumes", "folder_volumes", "moves", "trash", "file_history", "upload_replaces", "trash_batch", "file_history_file",
				"share_more", "share_links", "share_links_share", "link_tickets", "stats_by", "request_uploads", "request_uploads_share",
				"speeds", "space_days", "line_days", "file_dates",
				"tags", "file_tags", "file_tags_tag", "files_created", "folders_parent", "files_folder",
				"users", "user_sessions", "user_sessions_user", "user_passkeys", "user_passkeys_user", "invites", "share_owners", "share_owners_user",
				"tag_owners", "tag_owners_user", "key_owners", "key_owners_user", "trash_owners", "trash_owners_user", "devices", "given", "given_to"}, name) {
				out = append(out, name+": "+sql)
			}
		}
		return
	}
	before := shape()
	st := must(Open(path))(t)
	if err := st.SetShareChoice(ctx, "s1", OnlyServer); err != nil {
		t.Fatal(err)
	}
	if err := st.SetShareChoice(ctx, "s2", AlsoR2); err != nil {
		t.Fatal(err)
	}
	if err := st.StepBack(ctx); err != nil {
		t.Fatal(err)
	}
	var version, one, two int
	st.db.QueryRow("PRAGMA user_version").Scan(&version)
	st.db.QueryRow("SELECT (SELECT use_r2 FROM shares WHERE id = 's1'), (SELECT use_r2 FROM shares WHERE id = 's2')").Scan(&one, &two)
	st.Close()
	if version != len(migrations)-1 || one != 0 || two != 1 || !slices.Equal(before, shape()) {
		t.Fatalf("Stand %d, use_r2 %d %d", version, one, two)
	}
	// And forward again, with the choices still there.
	st = must(Open(path))(t)
	defer st.Close()
	if sh := must(st.Share(ctx, "s2"))(t); sh.Storage != AlsoR2 {
		t.Errorf("Wahl nach dem Rückweg: %q", sh.Storage)
	}
}

// TestChangesMadeAfterTheWayBackHold: R2 is switched off and on in the previous version, then comes the update again.
func TestChangesMadeAfterTheWayBackHold(t *testing.T) {
	path := old(t, 3)
	st := must(Open(path))(t)
	for id, choice := range map[string]string{"s1": AlsoR2, "s2": OnlyServer} {
		if err := st.SetShareChoice(ctx, id, choice); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.Exec("PRAGMA user_version = 3"); err != nil { // back to before the choices
		t.Fatal(err)
	}
	if _, err := st.db.Exec("UPDATE shares SET use_r2 = 1 - use_r2"); err != nil { // what the previous version does
		t.Fatal(err)
	}
	st.Close()
	st = must(Open(path))(t)
	defer st.Close()
	if off, on := must(st.Share(ctx, "s1"))(t), must(st.Share(ctx, "s2"))(t); off.Storage != OnlyServer || on.Storage != Inherit {
		t.Errorf("Ausgeschaltet: %q, eingeschaltet: %q", off.Storage, on.Storage)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	path := old(t, 3)
	db, _ := sql.Open("sqlite", path)
	db.Exec("PRAGMA user_version = 99")
	db.Close()
	if st, err := Open(path); err == nil {
		st.Close()
		t.Fatal("Eine neuere Datenbank wurde angenommen")
	}
}
