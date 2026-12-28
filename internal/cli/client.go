// Package cli is the command line client.
package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Login is what the client needs to reach a server. The environment wins over the saved file.
type Login struct {
	Server       string `json:"server"`
	Key          string `json:"key"`
	AccessID     string `json:"accessId,omitempty"` // service token, if Cloudflare Access protects the management
	AccessSecret string `json:"accessSecret,omitempty"`
	Cert         string `json:"cert,omitempty"` // paths of a client certificate and its key
	CertKey      string `json:"certKey,omitempty"`

	pair            *tls.Certificate
	certPEM, keyPEM []byte
}

func loginPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "parcelyard", "login.json"), nil
}

func readLogin(path string) (*Login, error) {
	l := &Login{}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, l); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", path, err)
	}
	return l, nil
}

func loadLogin() (*Login, error) {
	path, err := loginPath()
	if err != nil {
		return nil, err
	}
	l, err := readLogin(path)
	if err != nil {
		return nil, err
	}
	if cert := os.Getenv("PARCELYARD_CERT"); cert != "" {
		l.Cert, l.CertKey = cert, "" // never one of each
	}
	for name, field := range map[string]*string{
		"PARCELYARD_URL": &l.Server, "PARCELYARD_KEY": &l.Key, "PARCELYARD_ACCESS_CLIENT_ID": &l.AccessID, "PARCELYARD_ACCESS_CLIENT_SECRET": &l.AccessSecret, "PARCELYARD_CERT_KEY": &l.CertKey,
	} {
		if v := os.Getenv(name); v != "" {
			*field = v
		}
	}
	if l.Server == "" || l.Key == "" {
		return nil, errors.New("no access yet. Run \"parcelyard login <address>\" or set PARCELYARD_URL and PARCELYARD_KEY")
	}
	if err := l.check(); err != nil {
		return nil, err
	}
	return l, l.useCert()
}

func (l *Login) check() error {
	l.Server = strings.TrimRight(l.Server, "/")
	u, err := url.Parse(l.Server)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("%q is not an address like https://files.example.org", l.Server)
	}
	if u.Scheme == "http" {
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" && h != "::1" {
			return errors.New("without https the key would cross the network in the open. http is only allowed for localhost")
		}
	}
	return nil
}

type client struct {
	login *Login
	http  *http.Client
}

func newClient(l *Login) *client {
	return &client{l, &http.Client{
		Transport: l.transport(),
		// A redirect means a login page stands in the way, for example Cloudflare Access.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// failure is an answer from the server that says no.
type failure struct {
	Status  int
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (f *failure) Error() string {
	if f.Message != "" {
		return f.Message
	}
	return fmt.Sprintf("the server answers with %d", f.Status)
}

// final reports whether trying again would give the same answer.
func final(err error) bool {
	var f *failure
	if errors.As(err, &f) {
		return f.Status == http.StatusInsufficientStorage || f.Status < 500 && f.Status != 408 && f.Status != 409 && f.Status != 422 && f.Status != 429
	}
	var alert tls.AlertError // the other side does not like our certificate
	var untrusted *tls.CertificateVerificationError
	return errors.As(err, &alert) || errors.As(err, &untrusted)
}

func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	return retry(ctx, func() error { return c.once(ctx, method, path, in, out) })
}

// once is for what must not be done twice.
func (c *client) once(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.login.Server+"/api/admin"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *client) sign(req *http.Request) {
	if c.login.Key != "" { // approving a device comes before the key
		req.Header.Set("Authorization", "Bearer "+c.login.Key)
	}
	req.Header.Set("User-Agent", "parcelyard-cli")
	if c.login.AccessID != "" {
		req.Header.Set("CF-Access-Client-Id", c.login.AccessID)
		req.Header.Set("CF-Access-Client-Secret", c.login.AccessSecret)
	}
}

// refusal reads an answer that says no.
func (c *client) refusal(res *http.Response, raw []byte) error {
	f := &failure{Status: res.StatusCode}
	json.Unmarshal(raw, f)
	switch {
	case res.StatusCode < 400:
		f.Message = "a redirect came instead of an answer. Is Cloudflare Access in front? Then set PARCELYARD_ACCESS_CLIENT_ID and PARCELYARD_ACCESS_CLIENT_SECRET"
	case res.StatusCode == 403 && f.Code == "" && c.login.pair == nil:
		f.Message = "Cloudflare does not let this request through. The client certificate is probably missing: parcelyard login <address> --cert x.pem --key x.key"
	case res.StatusCode == 403 && f.Code == "":
		f.Message = "Cloudflare does not let this request through. Is the client certificate still valid, or was it revoked?"
	}
	return f
}

func (c *client) do(req *http.Request, out any) error {
	c.sign(req)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return c.refusal(res, raw)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unexpected answer from %s: %w", req.URL.Host, err)
	}
	return nil
}

// retry repeats with growing pauses for about five minutes. That bridges a restart or a lost connection.
func retry(ctx context.Context, try func() error) error {
	for n := 0; ; n++ {
		err := try()
		if err == nil || final(err) || n >= 12 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(30*time.Second, 500*time.Millisecond<<n)):
		}
	}
}
