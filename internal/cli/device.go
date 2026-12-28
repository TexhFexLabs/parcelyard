package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const DeviceHelp = `parcelyard device <link>

Approves this computer: fetches its certificate through the link that Parcelyard shows for a new device, keeps it next to
the login and checks that it opens the way to the administration. The password beside the link is asked for.

After that: parcelyard login <address of the administration>

In scripts the password can come through standard input.
`

var deviceLink = regexp.MustCompile(`^/device/([a-z0-9]{26})/?$`)

// Device fetches the certificate for this computer.
func Device(ctx context.Context, args []string, stdin *os.File, stdout io.Writer) error {
	words, opts, err := Parse(args, "", "help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, DeviceHelp)
		return nil
	}
	if len(words) != 1 {
		return errors.New("Something is missing.\n\n" + DeviceHelp)
	}
	u, err := url.Parse(words[0])
	if err != nil || deviceLink.FindStringSubmatch(u.Path) == nil {
		return errors.New("this is not a link for a device. It looks like https://files.example.org/device/…")
	}
	l := &Login{Server: u.Scheme + "://" + u.Host}
	if err := l.check(); err != nil {
		return err
	}
	c := newClient(l)
	at := l.Server + "/api/device/" + deviceLink.FindStringSubmatch(u.Path)[1]
	ask := func(method, path string, in any, out any) error {
		body := io.Reader(http.NoBody)
		if in != nil {
			raw, err := json.Marshal(in)
			if err != nil {
				return err
			}
			body = strings.NewReader(string(raw))
		}
		req, err := http.NewRequestWithContext(ctx, method, path, body)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Parcelyard", "1")
		return c.do(req, out)
	}
	var device struct{ Name string }
	if err := ask("GET", at, nil, &device); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Password for %q (not shown while you type): ", Plain(device.Name))
	password, err := readSecret(stdin)
	fmt.Fprintln(stdout)
	if err != nil {
		return err
	}
	var open struct{ Ticket, Test string }
	if err := ask("POST", at, map[string]string{"password": strings.TrimSpace(password)}, &open); err != nil {
		return err
	}
	res, err := c.http.Get(at + "/" + url.PathEscape(open.Ticket) + "/pem")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	pem, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return c.refusal(res, pem)
	}

	path, err := loginPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	file := filepath.Join(dir, "device.pem")
	if err := writeSecret(file, pem); err != nil {
		return err
	}
	admin := &Login{Server: strings.TrimSuffix(open.Test, "/admin"), Cert: file}
	if err := errors.Join(admin.check(), admin.useCert()); err != nil {
		return err
	}
	// The first visit with the certificate also tells the server that it has arrived. Then it forgets its copy.
	if err := newClient(admin).call(ctx, "GET", "/status", nil, nil); err != nil {
		return fmt.Errorf("the certificate is saved in %s, but the administration does not let it in: %w", file, err)
	}
	fmt.Fprintf(stdout, "This computer is approved. The certificate is saved in %s\nNow log in with an API key: parcelyard login %s\n", file, admin.Server)
	return nil
}
