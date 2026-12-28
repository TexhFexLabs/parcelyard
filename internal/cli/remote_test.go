package cli

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// certificate makes a self-signed client certificate.
func certificate(t *testing.T, name string, end time.Time) (cert, key string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: end},
		&x509.Certificate{Subject: pkix.Name{CommonName: "Aussteller"}}, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := x509.MarshalPKCS8PrivateKey(k)
	dir := t.TempDir()
	cert = write(t, filepath.Join(dir, "x.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return cert, write(t, filepath.Join(dir, "x.key"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))
}

func TestCertificateTravelsAlong(t *testing.T) {
	var seen atomic.Pointer[string]
	st, _, ts := parcelyard(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(r.TLS.PeerCertificates) == 0 { // what Cloudflare does
				http.Error(w, "<html>blocked</html>", http.StatusForbidden)
				return
			}
			name := r.TLS.PeerCertificates[0].Subject.CommonName
			seen.Store(&name)
			h.ServeHTTP(w, r)
		})
	})
	ts.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	ts.StartTLS()
	roots = x509.NewCertPool()
	roots.AddCert(ts.Certificate())
	defer func() { roots = nil }()
	secret := fullKey(t, st)
	signIn := func(args ...string) (string, error) {
		in, _ := os.Open(write(t, filepath.Join(t.TempDir(), "eingabe"), []byte(secret+"\n")))
		defer in.Close()
		var out bytes.Buffer
		err := SignIn(context.Background(), append([]string{ts.URL}, args...), in, &out)
		return out.String(), err
	}
	if _, err := signIn(); err == nil || !strings.Contains(err.Error(), "--cert") {
		t.Fatalf("Ohne Zertifikat: %v", err)
	}
	cert, key := certificate(t, "parcelyard-mac", time.Now().Add(time.Hour))
	_, foreign := certificate(t, "anderes", time.Now().Add(time.Hour))
	if _, err := signIn("--cert", cert, "--key", foreign); err == nil {
		t.Fatal("Fremder Schlüssel angenommen")
	}
	old, oldKey := certificate(t, "alt", time.Now().Add(-time.Hour))
	if _, err := signIn("--cert", old, "--key", oldKey); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("Abgelaufen: %v", err)
	}
	if out, err := signIn("--cert", cert, "--key", key); err != nil || strings.Contains(out, secret) {
		t.Fatalf("%s %v", out, err)
	}
	// From now on the copies count, and nobody else can read them.
	os.Remove(cert)
	os.Remove(key)
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "parcelyard")
	for _, name := range []string{"login.json", "client.pem", "client.key"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", name, info, err)
		}
	}
	seen.Store(nil)
	if err := List(context.Background(), nil, io.Discard); err != nil || seen.Load() == nil || *seen.Load() != "parcelyard-mac" {
		t.Fatalf("Zertifikat nicht mitgeschickt: %v", err)
	}
	if _, err := signIn(); err != nil { // a new key, the same certificate
		t.Fatal(err)
	}
	// The environment goes first.
	other, otherKey := certificate(t, "parcelyard-bau", time.Now().Add(time.Hour))
	t.Setenv("PARCELYARD_CERT", other)
	t.Setenv("PARCELYARD_CERT_KEY", otherKey)
	if err := List(context.Background(), nil, io.Discard); err != nil || *seen.Load() != "parcelyard-bau" {
		t.Fatalf("%v %v", err, *seen.Load())
	}
}

type upJSON struct {
	Files []struct {
		ID, Path, SHA256 string
		New              bool
	} `json:"files"`
	Failed  []struct{ Path, Fehler string } `json:"failed"`
	Skipped []string                        `json:"skipped"`
}

func up(t *testing.T, stdin string, args ...string) (out upJSON) {
	t.Helper()
	var raw, log bytes.Buffer
	if err := Up(context.Background(), append(args, "--json"), strings.NewReader(stdin), &raw, &log); err != nil {
		t.Fatalf("%v: %s", err, raw.String())
	}
	if err := json.Unmarshal(raw.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, raw.String())
	}
	return out
}

// TestFolderThereAndBack sends a folder, interrupts, goes on, and loads it again with another break.
func TestFolderThereAndBack(t *testing.T) {
	ctx, interrupt := context.WithCancel(context.Background())
	var parts, cut atomic.Int64
	var again sync.Map
	st, _, ts := parcelyard(t, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				if n := parts.Add(1); n == 6 {
					interrupt()
				} else if n > 100 {
					again.Store(r.URL.Path, true)
				}
			}
			if strings.HasSuffix(r.URL.Path, "/download") && cut.Add(-1) >= 0 {
				w = &breaking{ResponseWriter: w, left: 1 << 20}
			}
			h.ServeHTTP(w, r)
		})
	})
	ts.Start()
	t.Setenv("PARCELYARD_URL", ts.URL)
	t.Setenv("PARCELYARD_KEY", fullKey(t, st))
	dir := filepath.Join(t.TempDir(), "Projekt")
	want := map[string][]byte{"gross.bin": random(9<<20 + 7), "a/gleich.txt": []byte("eins"), "b/gleich.txt": []byte("eins"), "b/leer.txt": {}}
	for name, data := range want {
		write(t, filepath.Join(dir, name), data)
	}
	os.Mkdir(filepath.Join(dir, "nichts"), 0o700)
	os.Symlink("/etc/hosts", filepath.Join(dir, "link"))
	then := time.UnixMilli(1551675967890)
	os.Chtimes(filepath.Join(dir, "gross.bin"), then, then)

	if err := Up(ctx, []string{dir, "--folder", "Uni/2026"}, nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Fatalf("Unterbrochen: %v", err)
	}
	open, _ := st.Uploads(context.Background(), "open")
	had := 0
	for _, u := range open {
		had += len(u.Parts)
	}
	if had == 0 {
		t.Fatal("Es blieb nichts zum Fortsetzen")
	}
	parts.Store(100)
	out := up(t, "", dir, "--folder", "/Uni/2026/", "--disk", "nvme")
	if len(out.Files) != 4 || len(out.Skipped) != 1 {
		t.Fatalf("%+v", out)
	}
	sent := 0
	again.Range(func(any, any) bool { sent++; return true })
	if sent > 12-had { // 10 parts of the large file and one for each text
		t.Fatalf("%d Teile gesendet, %d waren schon da", sent, had)
	}
	parts.Store(1000)
	for _, f := range up(t, "", dir, "--folder", "Uni/2026").Files {
		if f.New || !strings.HasPrefix(f.Path, "Uni/2026/Projekt/") {
			t.Errorf("%+v", f)
		}
	}
	if parts.Load() != 1000 {
		t.Fatal("Doppelt gesendet")
	}

	target := t.TempDir()
	cut.Store(3)
	var printed bytes.Buffer
	if err := Load(context.Background(), []string{"Uni/2026/Projekt", "--to", target}, &printed, io.Discard); err != nil {
		t.Fatal(err)
	}
	for name, data := range want {
		if got, err := os.ReadFile(filepath.Join(target, "Projekt", name)); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if info, err := os.Stat(filepath.Join(target, "Projekt", "nichts")); err != nil || !info.IsDir() {
		t.Error("Der leere Ordner fehlt")
	}
	if info, _ := os.Stat(filepath.Join(target, "Projekt", "gross.bin")); !info.ModTime().Equal(then) {
		t.Errorf("Datum: %v", info.ModTime())
	}
	if left, _ := filepath.Glob(filepath.Join(target, "Projekt", ".parcelyard-*")); len(left) != 0 {
		t.Errorf("Reste: %v", left)
	}
	// Something else with the same name stays, until it is said.
	mine := write(t, filepath.Join(target, "Projekt", "a", "gleich.txt"), []byte("meins"))
	args := []string{"Uni/2026/Projekt/a/gleich.txt", "--to", filepath.Dir(mine)}
	if err := Load(context.Background(), args, io.Discard, io.Discard); err == nil {
		t.Error("Überschrieben ohne Auftrag")
	}
	if got, _ := os.ReadFile(mine); string(got) != "meins" {
		t.Errorf("%s", got)
	}
	if err := Load(context.Background(), append(args, "--replace"), io.Discard, io.Discard); err != nil {
		t.Error(err)
	}
}

// breaking cuts the connection after some bytes.
type breaking struct {
	http.ResponseWriter
	left int
}

func (b *breaking) Unwrap() http.ResponseWriter { return b.ResponseWriter }

func (b *breaking) Write(p []byte) (int, error) {
	if b.left -= len(p); b.left < 0 {
		http.NewResponseController(b.ResponseWriter).Flush()
		panic(http.ErrAbortHandler)
	}
	return b.ResponseWriter.Write(p)
}

func TestDamagedRestIsLoadedAgain(t *testing.T) {
	st, _, ts := parcelyard(t, plainly)
	ts.Start()
	t.Setenv("PARCELYARD_URL", ts.URL)
	t.Setenv("PARCELYARD_KEY", fullKey(t, st))
	data := random(3 << 20)
	f := up(t, "", write(t, filepath.Join(t.TempDir(), "a.bin"), data)).Files[0]
	target := t.TempDir()
	// What an earlier try left is wrong.
	write(t, filepath.Join(target, ".parcelyard-"+f.SHA256[:16]+".part"), make([]byte, 1<<20))
	if err := Load(context.Background(), []string{f.ID, "--to", target}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "a.bin")); !bytes.Equal(got, data) {
		t.Fatal("Der Inhalt weicht ab")
	}
}

func TestStandardInputAndReplacing(t *testing.T) {
	st, _, ts := parcelyard(t, plainly)
	ts.Start()
	t.Setenv("PARCELYARD_URL", ts.URL)
	t.Setenv("PARCELYARD_KEY", fullKey(t, st))
	one := up(t, "eins", "-", "--name", "log.txt", "--folder", "Logs").Files[0]
	if one.Path != "Logs/log.txt" || !one.New {
		t.Fatalf("%+v", one)
	}
	if two := up(t, "zwei", "-", "--name", "log.txt", "--folder", "Logs").Files[0]; two.Path != "Logs/log (2).txt" {
		t.Fatalf("%+v", two)
	}
	if three := up(t, "drei!", "-", "--name", "log.txt", "--folder", "Logs", "--replace").Files[0]; three.Path != "Logs/log.txt" {
		t.Fatalf("%+v", three)
	}
	past, err := st.History(context.Background(), up(t, "drei!", "-", "--name", "log.txt", "--folder", "Logs").Files[0].ID)
	if err != nil || len(past) != 1 || past[0].SHA256 != one.SHA256 {
		t.Fatalf("%+v %v", past, err)
	}
	if err := Up(context.Background(), []string{"-", "--disk", "gibtsnicht"}, strings.NewReader("x"), io.Discard, io.Discard); err == nil {
		t.Error("Unbekannte Platte angenommen")
	}
	var out bytes.Buffer
	if err := List(context.Background(), []string{"Logs"}, &out); err != nil || strings.Count(out.String(), "\n") != 2 || !strings.Contains(out.String(), "log (2).txt") {
		t.Errorf("%q %v", out.String(), err)
	}
	if err := List(context.Background(), []string{"Fehlt"}, io.Discard); err == nil {
		t.Error("Unbekannter Ordner")
	}
}

func TestLink(t *testing.T) {
	st, _, ts := parcelyard(t, plainly)
	ts.Start()
	t.Setenv("PARCELYARD_URL", ts.URL)
	t.Setenv("PARCELYARD_KEY", fullKey(t, st))
	up(t, "inhalt", "-", "--name", "blatt.pdf", "--folder", "Uni")
	link := func(args ...string) (string, string) {
		t.Helper()
		var out, log bytes.Buffer
		if err := Link(context.Background(), args, &out, &log); err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out.String()), log.String()
	}
	url, _ := link("Uni/blatt.pdf")
	slug, found := strings.CutPrefix(url, "http://localhost/s/")
	sh, err := st.ShareBySlug(context.Background(), slug)
	if !found || err != nil || sh.Name != "blatt.pdf" || sh.PasswordHash != "" || sh.MaxDownloads != nil {
		t.Fatalf("%q %+v %v", url, sh, err)
	}
	if left := time.Until(time.Unix(*sh.ExpiresAt, 0)); left < 6*24*time.Hour || left > 8*24*time.Hour {
		t.Fatalf("Gilt %v", left)
	}
	// The same file once more is another link with rules of its own. The password never stands next to the link.
	url, log := link("Uni/blatt.pdf", "--days", "0", "--max", "10", "--password")
	sh, err = st.ShareBySlug(context.Background(), strings.TrimPrefix(url, "http://localhost/s/"))
	if err != nil || sh.Name != "blatt.pdf (2)" || sh.ExpiresAt != nil || *sh.MaxDownloads != 10 || sh.PasswordHash == "" || !strings.Contains(log, "Password") {
		t.Fatalf("%+v %v %q", sh, err, log)
	}
	for _, args := range [][]string{{"Uni"}, {"fehlt.pdf"}, {"Uni/blatt.pdf", "--days", "-1"}, {"Uni/blatt.pdf", "--password=geheim"}} {
		if err := Link(context.Background(), args, io.Discard, io.Discard); err == nil {
			t.Errorf("%v angenommen", args)
		}
	}
}

func TestNamesFromTheServerStayInside(t *testing.T) {
	for _, name := range []string{"..", ".", "", "/etc/passwd", "a/b", `a\b`, "../x", "a\x00"} {
		if _, err := inside("ziel", name); err == nil {
			t.Errorf("%q angenommen", name)
		}
	}
	if Plain("a\x1b[2Jb") != "a?[2Jb" {
		t.Error("Steuerzeichen kommen durch")
	}
}

func TestPaceFindsTheLine(t *testing.T) {
	settle := func(line float64) (last, most int) {
		p := newPace()
		for range 40 {
			p.report(min(line, float64(p.lanes)*5))
			most = max(most, p.lanes)
		}
		return p.lanes, most
	}
	if last, _ := settle(1000); last != lanesMax {
		t.Errorf("Schnelle Leitung: %d", last)
	}
	if _, most := settle(12); most > 4 {
		t.Errorf("Langsame Leitung: %d", most)
	}
}
