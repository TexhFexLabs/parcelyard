package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
)

func TestDevice(t *testing.T) {
	ca, err := devicecert.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	pair, err := devicecert.Issue(ca, "Laptop")
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 26)
	seen := false
	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	defer ts.Close()
	mux.HandleFunc("GET /api/device/{token}", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"name":"Laptop","kind":"cli"}`)) })
	mux.HandleFunc("POST /api/device/{token}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Password string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.Password != "secret" {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"wrong_password","message":"The password is not correct."}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"ticket": "t", "test": ts.URL + "/admin"})
	})
	mux.HandleFunc("GET /api/device/{token}/t/pem", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(pair.Cert + pair.Key)) })
	mux.HandleFunc("GET /api/admin/status", func(w http.ResponseWriter, r *http.Request) {
		if _, there := r.Header["Authorization"]; there { // an empty key would be refused
			w.WriteHeader(401)
		}
		seen = true
		w.Write([]byte("{}"))
	})
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	run := func(link, password string) (string, error) {
		in := filepath.Join(t.TempDir(), "in")
		os.WriteFile(in, []byte(password+"\n"), 0o600)
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		var out bytes.Buffer
		err = Device(context.Background(), []string{link}, f, &out)
		return out.String(), err
	}
	file := filepath.Join(dir, "parcelyard", "device.pem")
	for _, link := range []string{ts.URL, ts.URL + "/device/short", "http://files.example.org/device/" + token} {
		if _, err := run(link, "secret"); err == nil {
			t.Error(link)
		}
	}
	if _, err := run(ts.URL+"/device/"+token, "wrong"); err == nil || seen {
		t.Fatal("a wrong password got through")
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("something was saved")
	}
	out, err := run(ts.URL+"/device/"+token, "secret")
	if err != nil || !seen || strings.Contains(out, "secret") || strings.Contains(out, "PRIVATE") {
		t.Fatal(out, err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Error(info, err)
	}
}
