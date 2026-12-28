package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSignInKeepsTheWayThroughAccess: a new key must not make anyone look for the service token again.
func TestSignInKeepsTheWayThroughAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("CF-Access-Client-Id") != "id" || r.Header.Get("CF-Access-Client-Secret") != "secret" {
			http.Redirect(w, r, "https://login.example", http.StatusFound)
			return
		}
		io.WriteString(w, "{}")
	}))
	defer srv.Close()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	signIn := func(key string) error {
		in := filepath.Join(t.TempDir(), "key")
		os.WriteFile(in, []byte(key), 0o600)
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return SignIn(context.Background(), []string{srv.URL}, f, io.Discard)
	}
	if err := signIn("one"); err == nil || !strings.Contains(err.Error(), "Access") {
		t.Fatalf("without access: %v", err)
	}
	t.Setenv("PARCELYARD_ACCESS_CLIENT_ID", "id")
	t.Setenv("PARCELYARD_ACCESS_CLIENT_SECRET", "secret")
	if err := signIn("one"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PARCELYARD_ACCESS_CLIENT_ID", "")
	t.Setenv("PARCELYARD_ACCESS_CLIENT_SECRET", "")
	if err := signIn("two"); err != nil {
		t.Fatalf("the access was forgotten: %v", err)
	}
	if l, err := loadLogin(); err != nil || l.Key != "two" || l.AccessID != "id" {
		t.Fatalf("%+v %v", l, err)
	}
}
