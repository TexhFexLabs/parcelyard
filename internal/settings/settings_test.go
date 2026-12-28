package settings

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestChangesAreKeptCompletelyOrNotAtAll(t *testing.T) {
	dir := t.TempDir()
	f, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Change(func(s *Settings) error { s.Way, s.ShareHost, s.Guard = Proxy, "files.example.org", Inside; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := f.Change(func(s *Settings) error { s.ShareHost = "x"; return errors.New("no") }); err == nil || f.Get().ShareHost != "files.example.org" {
		t.Fatal(err, f.Get())
	}
	info, err := os.Stat(filepath.Join(dir, file))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode(), err)
	}
	again, err := Open(dir)
	if err != nil || again.Get().Guard != Inside {
		t.Fatal(err)
	}
	got := again.Get()
	got.Stock = append(got.Stock, Issued{ID: "x"})
	if len(again.Get().Stock) != 0 {
		t.Fatal("A copy changed the original")
	}
}

func TestCombinationsThatMakeNoSense(t *testing.T) {
	for name, s := range map[string]Settings{
		"home without home":         {Way: Home, Guard: Devices, Sharing: Link, HomeClosed: true},
		"no address":                {Way: Proxy, Guard: Inside, Sharing: Link},
		"devices on one name":       {Way: Proxy, ShareHost: "a.example.org", AdminHost: "a.example.org", Guard: Devices, Sharing: Link},
		"devices without a name":    {Way: Cloudflare, ShareHost: "a.example.org", Guard: Devices, Sharing: Link},
		"inside and home closed":    {Way: Proxy, ShareHost: "a.example.org", Guard: Inside, Sharing: Link, HomeClosed: true},
		"private without a lock":    {Way: Proxy, ShareHost: "a.example.org", Guard: Nothing, Sharing: Private},
		"private, but only at home": {Way: Proxy, ShareHost: "a.example.org", Guard: Inside, Sharing: Private},
		"unknown":                   {Way: "pigeon", Guard: Devices, Sharing: Link},
	} {
		if s.check() == nil {
			t.Error(name)
		}
	}
	if err := Default().check(); err != nil {
		t.Error(err)
	}
}

// The command line writes the file while the server is running and remembers something older.
func TestChangeKeepsWhatAnotherProcessWrote(t *testing.T) {
	dir := t.TempDir()
	server, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	set := func(f *File, change func(*Settings)) {
		t.Helper()
		if err := f.Change(func(s *Settings) error { change(s); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set(server, func(s *Settings) {
		s.Way, s.ShareHost, s.AdminHost, s.HomeClosed = Proxy, "files.example.org", "files-admin.example.org", true
	})
	line, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	set(line, func(s *Settings) { s.HomeClosed = false })
	set(server, func(s *Settings) { s.UploadDays = 3 })
	if again, err := Open(dir); err != nil || again.Get().HomeClosed || again.Get().UploadDays != 3 {
		t.Errorf("%+v %v", again.Get(), err)
	}
}
