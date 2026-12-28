package server

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"

	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

type handed struct {
	Device   struct{ ID, Name string }
	URL      string
	Password string
	Fetched  bool
}

func TestADeviceFetchesItsCertificate(t *testing.T) {
	t.Parallel()
	r := newRig(t, behind(proxied(settings.Devices, settings.Private))) // also then a new device has to get in
	home := r.home()
	home.want(403, "POST", "/api/admin/devices", map[string]any{"name": "Handy", "kind": "iphone", "password": "falsch"}, nil)
	home.want(400, "POST", "/api/admin/devices", map[string]any{"name": "Handy", "kind": "toaster", "password": testPassword}, nil)
	var h handed
	home.want(200, "POST", "/api/admin/devices", map[string]any{"name": "Mein Händy", "kind": "iphone", "password": testPassword}, &h)
	path, found := strings.CutPrefix(h.URL, "https://"+shareName+"/device/")
	if !found || len(h.Password) != 10 || strings.Contains(h.Password, "-") {
		t.Fatalf("%+v", h)
	}
	phone := r.visitor()
	phone.host = shareName
	phone.header.Set(proxyHeader, "secret")
	api := "/api/device/" + path
	var view struct{ Name, Kind string }
	phone.want(200, "GET", api, nil, &view)
	if view.Name != "Mein Händy" || view.Kind != "iphone" {
		t.Errorf("%+v", view)
	}
	if res, body := phone.get(api, nil); res.StatusCode != 200 || strings.Contains(string(body), h.Password) {
		t.Error("The password must not be there before it was given")
	}
	phone.want(403, "POST", api, map[string]any{"password": "falsch"}, nil)
	var open struct{ Ticket, Password, Test string }
	phone.want(200, "POST", api, map[string]any{"password": strings.ToUpper(h.Password[:5]) + " " + h.Password[5:]}, &open)
	if open.Test != "https://"+adminName+"/admin" {
		t.Error(open.Test)
	}
	phone.want(404, "GET", api+"/"+strings.Repeat("a", 26)+"/p12", nil, nil)
	res, p12 := phone.get(api+"/"+open.Ticket+"/p12", nil)
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	key, cert, err := pkcs12.Decode(p12, h.Password)
	if err != nil || key == nil || cert.Subject.CommonName != "parcelyard-mein-h-ndy" {
		t.Fatalf("%v %v", cert, err)
	}
	ca, _ := pem.Decode([]byte(r.srv.settings.Get().CA.Cert))
	root, _ := x509.ParseCertificate(ca.Bytes)
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Error(err)
	}
	if res, body := phone.get(api+"/"+open.Ticket+"/profile", nil); res.StatusCode != 200 || !strings.Contains(string(body), "com.apple.security.pkcs12") || bytes.Contains(body, []byte(h.Password)) {
		t.Errorf("%d %.100s", res.StatusCode, body)
	}
	home.want(200, "GET", "/api/admin/devices/"+h.Device.ID+"/link", nil, &h)
	if !h.Fetched {
		t.Error("not marked as fetched")
	}
	// It is in, and nothing of the key is left.
	sum := sha256.Sum256(cert.Raw)
	in := map[string]string{proxyHeader: "secret", deviceHeader: hex.EncodeToString(sum[:])}
	if code, _ := r.calls(ProxyDoor, adminName, "/api/admin/status", "172.30.0.9:1", in); code != 200 {
		t.Fatal(code)
	}
	if n := len(r.srv.settings.Get().Handovers); n != 0 {
		t.Errorf("%d handovers left", n)
	}
	phone.want(404, "GET", api, nil, nil)
	home.want(404, "GET", "/api/admin/devices/"+h.Device.ID+"/link", nil, nil)
	home.want(204, "POST", "/api/admin/devices/"+h.Device.ID+"/block", nil, nil)
	if code, _ := r.calls(ProxyDoor, adminName, "/api/admin/status", "172.30.0.9:1", in); code != 403 {
		t.Error("still in after being blocked", code)
	}
}

func TestADeviceLinkEnds(t *testing.T) {
	t.Parallel()
	r := newRig(t, behind(proxied(settings.Devices, settings.Link)))
	home := r.home()
	add := func() (string, handed) {
		var h handed
		home.want(200, "POST", "/api/admin/devices", map[string]any{"name": "x", "kind": "cli", "password": testPassword}, &h)
		_, token, _ := strings.Cut(h.URL, "/device/")
		return "/api/device/" + token, h
	}
	v := r.visitor()
	v.host = shareName
	v.header.Set(proxyHeader, "secret")
	api, h := add()
	for range 4 {
		v.want(403, "POST", api, map[string]any{"password": "falsch"}, nil)
	}
	v.want(404, "POST", api, map[string]any{"password": "falsch"}, nil)
	v.want(404, "POST", api, map[string]any{"password": h.Password}, nil) // too late, however right

	change := func(f func(*settings.Handover)) {
		if err := r.srv.settings.Change(func(s *settings.Settings) error {
			for i := range s.Handovers {
				f(&s.Handovers[i])
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	api, h = add()
	change(func(h *settings.Handover) { h.Until = time.Now().Unix() - 1 })
	v.want(404, "GET", api, nil, nil)
	api, h = add()
	var open struct{ Ticket string }
	v.want(200, "POST", api, map[string]any{"password": h.Password}, &open)
	if res, body := v.get(api+"/"+open.Ticket+"/pem", nil); res.StatusCode != 200 || !strings.Contains(string(body), "PRIVATE KEY") {
		t.Fatal(res.StatusCode)
	}
	if res, _ := v.get(api+"/"+open.Ticket+"/pem", nil); res.StatusCode != 200 { // the first one may have gone wrong
		t.Error(res.StatusCode)
	}
	change(func(h *settings.Handover) { h.Fetched = time.Now().Add(-fetchLife - time.Second).Unix() })
	v.want(404, "GET", api+"/"+open.Ticket+"/pem", nil, nil)
	if err := r.srv.tidyHandovers(); err != nil || len(r.srv.settings.Get().Handovers) != 0 {
		t.Error(err, len(r.srv.settings.Get().Handovers))
	}
}
