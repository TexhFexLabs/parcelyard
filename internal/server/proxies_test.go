package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/devicecert"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
)

func TestTemplatesAreFilledIn(t *testing.T) {
	ca, err := devicecert.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range proxyKinds {
		for _, guard := range []string{settings.Devices, settings.Inside} {
			s := proxied(guard, settings.Link)
			s.CA, s.Proxy.Secret = ca, "secret"
			text := proxyTemplate(kind, "127.0.0.1:8081", s)
			if strings.Contains(text, "PRIVATE KEY") || !strings.Contains(text, shareName) || !strings.Contains(text, `"secret"`) || !strings.Contains(text, "127.0.0.1:8081") {
				t.Errorf("%s:\n%s", kind, text)
			}
			if strings.Contains(text, adminName) != (guard == settings.Devices) {
				t.Errorf("%s, %s: the name of the administration", kind, guard)
			}
			for _, left := range []string{"{SHARE}", "{ADMIN", "{TARGET}", "{SECRET}", "{CA"} {
				if strings.Contains(text, left) {
					t.Errorf("%s: %s is left", kind, left)
				}
			}
		}
	}
}

// TestRealProxies starts the real programs with our templates. It needs Docker: PARCELYARD_TEST_PROXIES=1 go test ...
func TestRealProxies(t *testing.T) {
	if os.Getenv("PARCELYARD_TEST_PROXIES") == "" {
		t.Skip("only with PARCELYARD_TEST_PROXIES=1")
	}
	for _, kind := range proxyKinds {
		t.Run(kind, func(t *testing.T) { t.Parallel(); tryProxy(t, kind) })
	}
}

func tryProxy(t *testing.T, kind string) {
	r := newRig(t, behind(proxied(settings.Devices, settings.Link)))
	_, pair, _ := r.device("Laptop")
	other, err := devicecert.Issue(r.srv.settings.Get().CA, "Unlisted")
	if err != nil {
		t.Fatal(err)
	}
	// Reachable from a container, unlike the server of the rig.
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: r.srv, ConnContext: Through(ProxyDoor)}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	target := fmt.Sprintf("host.docker.internal:%d", ln.Addr().(*net.TCPAddr).Port)
	text := proxyTemplate(kind, target, r.srv.settings.Get())
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	put := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	args := []string{"run", "-d", "--rm", "--add-host", "host.docker.internal:host-gateway", "-p", "127.0.0.1::443"}
	switch kind {
	case "caddy":
		args = append(args, "-v", put("Caddyfile", "{\n\tlocal_certs\n\tskip_install_trust\n}\n"+text)+":/etc/caddy/Caddyfile:ro", "caddy:2")
	case "nginx":
		cert, key := selfSigned(t)
		for _, h := range []string{shareName, adminName} {
			put(h+".pem", cert)
			put(h+".key", key)
		}
		// As the template tells: the end of the file goes into a file of its own.
		_, tail, _ := strings.Cut(text, "# parcelyard-devices.pem:\n")
		put("parcelyard-devices.pem", strings.ReplaceAll(strings.TrimSpace(tail), "# ", ""))
		args = append(args, "-v", dir+":/etc/nginx/certs:ro", "-v", put("site.conf", text)+":/etc/nginx/conf.d/default.conf:ro", "nginx:1-alpine")
	case "traefik":
		args = append(args, "-v", put("site.yaml", text)+":/etc/traefik/dynamic/site.yaml:ro", "traefik:v3", "--entrypoints.websecure.address=:443", "--providers.file.directory=/etc/traefik/dynamic")
	}
	docker := func(args ...string) string {
		out, err := exec.CommandContext(context.Background(), "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	lines := strings.Split(docker(args...), "\n")
	id := lines[len(lines)-1]
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", id).Run() })
	at := docker("port", id, "443/tcp")

	call := func(host, path string, with *settings.Pair, header map[string]string) (int, string) {
		c := &tls.Config{InsecureSkipVerify: true, ServerName: host}
		if with != nil {
			p, err := tls.X509KeyPair([]byte(with.Cert), []byte(with.Key))
			if err != nil {
				t.Fatal(err)
			}
			c.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &p, nil }
		}
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: c, ForceAttemptHTTP2: true, DisableKeepAlives: true,
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, at)
			}}}
		req, _ := http.NewRequest("GET", "https://"+host+path, nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
	status := 0
	for end := time.Now().Add(20 * time.Second); status != 200 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		status, _ = call(shareName, "/api/status", nil, nil)
	}
	if status != 200 {
		t.Fatalf("does not answer: %d\n%s\n%s", status, docker("logs", id), text)
	}
	const admin = "/api/admin/status"
	print, _ := devicecert.Print(pair.Cert)
	forged := map[string]string{deviceHeader: print, certHeader: url.PathEscape(pair.Cert), traefikCert: strings.Split(strings.ReplaceAll(pair.Cert, "\n", ""), "-----")[2], proxyHeader: "guess", "X-Real-IP": "203.0.113.77"}
	for _, c := range []struct {
		name, host string
		with       *settings.Pair
		header     map[string]string
		want       int
	}{
		{"approved device", adminName, &pair, nil, 200},
		{"no certificate", adminName, nil, nil, 403},
		{"certificate that is on no list", adminName, &other, nil, 403},
		{"forged headers", adminName, nil, forged, 403},
		{"forged headers and a certificate that is on no list", adminName, &other, forged, 403},
		{"approved device at the name for shares", shareName, &pair, nil, 404},
		{"forged headers at the name for shares", shareName, nil, forged, 404},
	} {
		if got, body := call(c.host, admin, c.with, c.header); got != c.want {
			t.Errorf("%s: %d instead of %d %.200s", c.name, got, c.want, body)
		}
	}
	// Who is asking has to be told apart, and nobody can pick an address.
	seen := make(chan string, 4)
	hs2 := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { seen <- r.srv.visitor(req); r.srv.ServeHTTP(w, req) })
	hs.Handler = hs2
	call(shareName, "/api/status", nil, map[string]string{"X-Real-IP": "203.0.113.77", "X-Forwarded-For": "203.0.113.77"})
	if got := <-seen; got == "203.0.113.77" || got == "" {
		t.Errorf("visitor %q", got)
	}
	// Large files go through.
	home := r.home()
	data := noise(9 << 20)
	sh := home.share("Large", nil, home.upload("a.bin", data))
	if got, body := call(shareName, sh.link(0), nil, nil); got != 200 || !bytes.Equal([]byte(body), data) {
		t.Errorf("download: %d, %d bytes", got, len(body))
	}
}

func selfSigned(t *testing.T) (cert, key string) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, DNSNames: []string{shareName, adminName}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := x509.MarshalPKCS8PrivateKey(k)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))
}
