package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// maker is somebody who publishes: with a main key and a key for releases.
type maker struct {
	root            []byte
	key             ed25519.PrivateKey
	statement, sign []byte
}

func newMaker(t *testing.T, until string) *maker {
	main, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(main.Public())
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	m := &maker{root: pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), key: key}
	m.statement = []byte(keyHeader + "\ned25519 " + base64.StdEncoding.EncodeToString(pub) + "\nnot-after " + until + "\n")
	sum := sha256.Sum256(m.statement)
	m.sign, _ = ecdsa.SignASN1(rand.Reader, main, sum[:])
	return m
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func pack(t *testing.T, body string) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for name, text := range map[string]string{"p/LICENSE": "license", "p/parcelyard": body, "../../evil": "x"} {
		w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg})
		w.Write([]byte(text))
	}
	w.Close()
	z.Close()
	return out.Bytes()
}

func (m *maker) release(t *testing.T, version, body string) (raw, archive []byte, r *Release) {
	archive = pack(t, body)
	r = &Release{Version: version, Date: "2027-01-01", Files: []File{{Arch: arch(), Name: "parcelyard-" + version + "-linux-" + arch() + ".tar.gz", Size: int64(len(archive)), SHA256: sum(archive), Program: sum([]byte(body))}}}
	raw, err := seal(r, m.key, m.statement, m.sign, m.root)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func serve(t *testing.T, raw, archive []byte, version string) *Source {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /releases/latest/download/update.json", func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "parcelyard" || len(r.URL.RawQuery) > 0 {
			t.Errorf("told too much: %q", ua)
		}
		w.Write(raw)
	})
	mux.HandleFunc("GET /releases/download/v"+version+"/", func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return &Source{Base: ts.URL}
}

func TestFetchAndStart(t *testing.T) {
	m, dir := newMaker(t, "2099-12-31"), t.TempDir()
	raw, archive, _ := m.release(t, "0.2.0", "new program")
	s := serve(t, raw, archive, "0.2.0")
	s.Root = m.root
	r, got, err := s.Latest(context.Background())
	if err != nil || r.Version != "0.2.0" {
		t.Fatal(r, err)
	}
	last := 0
	if err := s.Install(context.Background(), dir, r, got, func(p int) { last = p }); err != nil || last != 100 {
		t.Fatal(err, last)
	}
	path, v, failed := pick(dir, "0.1.0", m.root, false)
	if body, _ := os.ReadFile(path); v != "0.2.0" || failed || string(body) != "new program" {
		t.Fatal(path, v, failed)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, folder, ".new-*")); len(left) > 0 {
		t.Error(left)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o700 {
		t.Error(info.Mode())
	}
	for own, want := range map[string]string{"0.2.0": "", "0.3.0": "", "dev": "", "0.2.0-beta.1": "0.2.0"} {
		if _, v, _ := pick(dir, own, m.root, false); v != want {
			t.Errorf("%s hands over to %q", own, v)
		}
	}
	// Somebody has changed the program or the version of the folder.
	os.Rename(filepath.Join(dir, folder, "0.2.0"), filepath.Join(dir, folder, "9.0.0"))
	if _, v, _ := pick(dir, "0.1.0", m.root, true); v != "" {
		t.Error("runs under another name")
	}
	os.Rename(filepath.Join(dir, folder, "9.0.0"), filepath.Join(dir, folder, "0.2.0"))
	os.WriteFile(path, []byte("evil program"), 0o700)
	if _, v, _ := pick(dir, "0.1.0", m.root, true); v != "" {
		t.Error("runs although it was changed")
	}
}

func TestTrial(t *testing.T) {
	m, dir := newMaker(t, "2099-12-31"), t.TempDir()
	put := func(version string) {
		raw, archive, r := m.release(t, version, "program "+version)
		if err := serve(t, raw, archive, version).Install(context.Background(), dir, r, raw, func(int) {}); err != nil {
			t.Fatal(err)
		}
	}
	put("0.2.0")
	if err := Prove(dir, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	put("0.3.0")
	for range 2 {
		if _, v, failed := pick(dir, "0.1.0", m.root, true); v != "0.3.0" || failed {
			t.Fatal(v, failed)
		}
	}
	// It has been started twice. A command beside it follows it and does not judge.
	if _, v, failed := pick(dir, "0.1.0", m.root, false); v != "0.3.0" || failed || Failed(dir, "0.3.0") {
		t.Fatal(v, failed)
	}
	// It never got far.
	if _, v, failed := pick(dir, "0.1.0", m.root, true); v != "0.2.0" || !failed || !Failed(dir, "0.3.0") || Installed(dir, "0.3.0") {
		t.Fatal(v, failed)
	}
	put("0.4.0")
	Prove(dir, "0.4.0")
	if got := strings.Join(versions(dir), " "); got != "0.4.0 0.2.0" {
		t.Error(got)
	}
	// The way back on purpose.
	if there, err := Reject(dir, "0.4.0"); !there || err != nil {
		t.Fatal(there, err)
	}
	if _, v, failed := pick(dir, "0.1.0", m.root, true); v != "0.2.0" || !failed {
		t.Error(v, failed)
	}
	if there, _ := Reject(dir, "0.1.0"); there {
		t.Error("the version of the image cannot be put aside")
	}
	// Where a start cannot be counted, nothing new begins.
	put("0.5.0")
	os.Mkdir(at(dir, "0.5.0", trial), 0o700)
	if _, v, failed := pick(dir, "0.1.0", m.root, true); v != "0.2.0" || !failed {
		t.Error(v, failed)
	}
	Tidy(dir, "0.5.0")
	if got := versions(dir); len(got) != 0 {
		t.Error("the image has overtaken them", got)
	}
}

func TestOnlyWhatIsSigned(t *testing.T) {
	m, other := newMaker(t, "2099-12-31"), newMaker(t, "2099-12-31")
	raw, _, r := m.release(t, "0.2.0", "x")
	var good Bundle
	json.Unmarshal(raw, &good)
	try := func(name string, change func(*Bundle)) {
		b := good
		change(&b)
		x, _ := json.Marshal(b)
		if _, err := open(x, m.root, time.Now()); !errors.Is(err, ErrSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	try("another payload", func(b *Bundle) { b.Payload = bytes.Replace(b.Payload, []byte("0.2.0"), []byte("0.9.0"), 1) })
	try("another key with its own statement", func(b *Bundle) {
		b.Key, b.KeySignature = other.statement, other.sign
		b.Signature = ed25519.Sign(other.key, append([]byte(purpose), b.Payload...))
	})
	try("the statement of somebody else", func(b *Bundle) { b.Key = other.statement })
	try("a signature without its purpose", func(b *Bundle) { b.Signature = ed25519.Sign(m.key, b.Payload) })
	try("nothing", func(b *Bundle) { *b = Bundle{} })
	if _, err := open([]byte("<html>"), m.root, time.Now()); err == nil {
		t.Error("a page of a proxy")
	}
	old := newMaker(t, "2020-01-01")
	if _, err := seal(r, old.key, old.statement, old.sign, old.root); !errors.Is(err, ErrSignature) {
		t.Error("the key has expired", err)
	}
	if _, err := Open(raw, time.Now()); !errors.Is(err, ErrSignature) {
		t.Error("the real main key accepts a stranger", err)
	}
	// The statement for the real key was signed on the hardware token. Without it no release would ever be accepted.
	if block, _ := pem.Decode(rootPub); block == nil {
		t.Error("no main key")
	}
}

func TestDamagedDownload(t *testing.T) {
	m, dir := newMaker(t, "2099-12-31"), t.TempDir()
	raw, archive, r := m.release(t, "0.2.0", "program")
	for name, a := range map[string][]byte{"changed": append([]byte{1}, archive[1:]...), "short": archive[:20], "long": append(append([]byte{}, archive...), 0)} {
		if err := serve(t, raw, a, "0.2.0").Install(context.Background(), dir, r, raw, func(int) {}); err == nil || Installed(dir, "0.2.0") {
			t.Error(name, err)
		}
	}
}

func TestNewer(t *testing.T) {
	order := []string{"0.1.0-beta.1", "0.1.0-beta.2", "0.1.0-beta.10", "0.1.0-rc.1", "0.1.0", "0.1.1", "0.2.0", "0.10.0", "1.0.0"}
	for i, a := range order {
		for j, b := range order {
			if Newer(a, b) != (i > j) {
				t.Error(a, b)
			}
		}
	}
	for _, v := range []string{"dev", "", "v1.0.0", "1.0", "1.0.0/../x", "99999999.0.0"} {
		if Known(v) || Newer(v, "0.1.0") || Newer("0.1.0", v) {
			t.Error(v)
		}
	}
}
