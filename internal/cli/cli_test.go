package cli

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
)

// parcelyard starts a server with two disks behind the given handler.
func parcelyard(t *testing.T, around func(http.Handler) http.Handler) (*store.Store, *config.Config, *httptest.Server) {
	t.Helper()
	pub, _ := url.Parse("http://localhost")
	cfg := &config.Config{DataDir: t.TempDir(), ShareURL: pub, Way: settings.Home, Sharing: settings.Link, ChunkSize: 1 << 20, UploadTTL: time.Hour, MainName: "ssd", Volumes: []config.Volume{{Name: "nvme", Dir: t.TempDir()}}}
	st, err := store.Open(filepath.Join(cfg.DataDir, "parcelyard.db"))
	if err != nil {
		t.Fatal(err)
	}
	work, stop := context.WithCancel(context.Background())
	srv, err := server.New(work, server.Options{Config: cfg, Store: st, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	srv.Start(work)
	ts := httptest.NewUnstartedServer(around(srv))
	t.Cleanup(func() { ts.Close(); stop(); srv.Wait(); st.Close() })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	return st, cfg, ts
}

func plainly(h http.Handler) http.Handler { return h }

func fullKey(t *testing.T, st *store.Store) string {
	t.Helper()
	secret, _, err := st.CreateAPIKey(context.Background(), "", "test", "full")
	if err != nil {
		t.Fatal(err)
	}
	return secret
}

func random(n int) []byte {
	data := make([]byte, n)
	rand.NewChaCha8([32]byte{byte(n), byte(n >> 8), 7}).Read(data)
	return data
}

func write(t *testing.T, path string, data []byte) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestPushResumes interrupts a push, starts it again, and checks that only the missing parts are sent.
func TestPushResumes(t *testing.T) {
	ctx, interrupt := context.WithCancel(context.Background())
	var parts atomic.Int64
	var again sync.Map // which parts came after the break; one may come twice, if the server is still busy with the old try
	st, cfg, ts := parcelyard(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				if n := parts.Add(1); n == 5 {
					interrupt()
				} else if n > 100 {
					again.Store(r.URL.Path, true)
				}
			}
			h.ServeHTTP(w, r)
		})
	})
	ts.Start()
	share, err := st.CreateShare(context.Background(), "", "Game")
	if err != nil {
		t.Fatal(err)
	}
	secret, _, err := st.CreateAPIKey(context.Background(), "", "test", "upload", share)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PARCELYARD_URL", ts.URL)
	t.Setenv("PARCELYARD_KEY", secret)

	data := make([]byte, 12<<20+99)
	rand.NewChaCha8([32]byte{7}).Read(data)
	path := filepath.Join(t.TempDir(), "Game-win64.zip")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{path, "--share", "Game", "--version=1.2", "--notes", "New"}
	if err := Push(ctx, args, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("interrupted: %v", err)
	}
	open, err := st.Uploads(context.Background(), "open")
	if err != nil || len(open) != 1 || len(open[0].Parts) == 0 {
		t.Fatalf("nothing was left to resume: %+v %v", open, err)
	}
	had := int64(len(open[0].Parts))
	parts.Store(100)
	var out, log bytes.Buffer
	if err := Push(context.Background(), args, &out, &log); err != nil {
		t.Fatal(err)
	}
	// Parts that were on their way when we interrupted may have arrived after we counted.
	sent := int64(0)
	again.Range(func(any, any) bool { sent++; return true })
	if sent > 13-had || sent < 13-had-parallel {
		t.Fatalf("%d parts sent, %d were already there", sent, had)
	}
	sh, err := st.ShareByName(context.Background(), "", "game")
	if err != nil {
		t.Fatal(err)
	}
	it := sh.Versions[0].Items[0]
	if strings.TrimSpace(out.String()) != "http://localhost/s/"+sh.Slug || sh.Latest != "1.2" || sh.Versions[0].Notes != "New" || it.Platform != "windows" {
		t.Fatalf("%s %+v", out.String(), sh)
	}
	if got, err := os.ReadFile(filepath.Join(cfg.DataDir, "blobs", it.FileID[:2], it.FileID)); err != nil || !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	// Another share is out of reach, and that is said before anything is sent.
	parts.Store(500)
	if err := Push(context.Background(), []string{path, "--share", "Foreign"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "not valid") || parts.Load() != 500 {
		t.Fatalf("foreign share: %v", err)
	}
	// A third time there is nothing left to send.
	parts.Store(1000)
	if err := Push(context.Background(), args, io.Discard, &log); err != nil || parts.Load() != 1000 {
		t.Fatalf("sent twice: %d %v", parts.Load()-1000, err)
	}
}

func TestParse(t *testing.T) {
	words, opts, err := Parse([]string{"a.zip", "--share", "X", "b.zip", "--json", "--version=2"}, "share version", "json")
	if err != nil || strings.Join(words, " ") != "a.zip b.zip" || opts["share"] != "X" || opts["version"] != "2" || opts["json"] != "1" {
		t.Fatalf("%v %v %v", words, opts, err)
	}
	for _, bad := range [][]string{{"--share"}, {"--unknown", "x"}} {
		if _, _, err := Parse(bad, "share", ""); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestKeyNeverTravelsUnencrypted(t *testing.T) {
	for server, good := range map[string]bool{"https://parcelyard.example.org/": true, "http://localhost:8080": true, "http://parcelyard.example.org": false, "parcelyard.example.org": false} {
		if err := (&Login{Server: server}).check(); (err == nil) != good {
			t.Errorf("%s: %v", server, err)
		}
	}
}
