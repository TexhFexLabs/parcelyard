package store

import (
	"database/sql"
	"testing"
)

// TestOldLocksHoldForTheWholeShare: until now a lock closed the share with its only link.
func TestOldLocksHoldForTheWholeShare(t *testing.T) {
	path := old(t, 5)
	edit := func(query string) {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	edit("UPDATE shares SET locked = 1, password_hash = 'p', max_downloads = 3, download_count = 2 WHERE id = 's1'")
	st := must(Open(path))(t)
	sh := must(st.ShareBySlug(ctx, "link1"))(t)
	if l := sh.Links[0]; !sh.Locked || sh.Status != "locked" || l.Status != "locked" || l.Slug != "link1" || l.PasswordHash != "p" || *l.MaxDownloads != 3 || l.DownloadCount != 2 {
		t.Fatalf("%+v", sh)
	}
	id := must(st.CreateLink(ctx, "s1", "Zwei"))(t)
	if l := must(st.Share(ctx, "s1"))(t).Link(id); l.Status != "locked" {
		t.Errorf("Der zweite Link einer gesperrten Freigabe ist %s", l.Status)
	}
	// The previous version opens s1 and locks s2, then comes the update again.
	if err := st.StepBack(ctx); err != nil {
		t.Fatal(err)
	}
	st.Close()
	edit("PRAGMA user_version = 5; UPDATE shares SET locked = 1 - locked")
	st = must(Open(path))(t)
	defer st.Close()
	if a, b := must(st.Share(ctx, "s1"))(t), must(st.Share(ctx, "s2"))(t); a.Locked || a.Links[0].Locked || !b.Locked || len(a.Links) != 2 {
		t.Errorf("%+v %+v", a, b)
	}
}
