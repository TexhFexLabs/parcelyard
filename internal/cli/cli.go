package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

const PushHelp = `parcelyard push <file> [more files] --share <name> [--version <x>]

Uploads files and publishes them as a version of a share. The API key has to be valid for this share, a key with full
rights creates missing shares. If the upload breaks off, run the same command again: it carries on from there.

  --share <name>        Name of the share
  --version <x>         Version, for example 1.4.0
  --notes <text>        What is new. @file.md reads the text from a file
  --system <name>       mac, windows, linux, android, ios or all. Otherwise the file name decides
  --folder <path>       Where to keep it in the folder of the key, otherwise <share>/<version>
  --storage <choice>    server: only on the server, r2: also in R2, auto: by rule. Otherwise the default applies
  --json                Print the result as JSON

Access: "parcelyard login" or the variables PARCELYARD_URL and PARCELYARD_KEY, with Cloudflare Access in front also
PARCELYARD_ACCESS_CLIENT_ID and PARCELYARD_ACCESS_CLIENT_SECRET.
`

// Parse splits the arguments into words and --options, in any order. Options in flags take no value.
func Parse(args []string, options, flags string) (words []string, opts map[string]string, err error) {
	opts = map[string]string{}
	has := func(list, name string) bool {
		for _, x := range strings.Fields(list) {
			if x == name {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(words, args[i+1:]...), opts, nil
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			words = append(words, a)
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case has(flags, name) && !inline:
			value = "1"
		case !has(options, name):
			return nil, nil, fmt.Errorf("unknown option %s", a)
		case !inline:
			if i++; i >= len(args) {
				return nil, nil, fmt.Errorf("a value is missing after %s", a)
			}
			value = args[i]
		}
		opts[name] = value
	}
	return words, opts, nil
}

func Push(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	words, opts, err := Parse(args, "share version notes system folder storage", "json help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, PushHelp)
		return nil
	}
	if len(words) == 0 || opts["share"] == "" {
		return errors.New("Something is missing.\n\n" + PushHelp)
	}
	o := pushOptions{files: words, share: opts["share"], version: opts["version"], platform: opts["system"], folder: opts["folder"], notesIn: opts["notes"], storage: opts["storage"]}
	switch o.platform {
	case "", "mac", "windows", "linux", "android", "ios", "all":
	default:
		return fmt.Errorf("--system does not know %q. Possible: mac, windows, linux, android, ios, all", o.platform)
	}
	if o.storage != "" && storageNames[o.storage] == "" {
		return fmt.Errorf("--storage does not know %q. Possible: server, r2, auto", o.storage)
	}
	if path, isFile := strings.CutPrefix(o.notesIn, "@"); isFile {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		o.notesIn = string(raw)
	}
	login, err := loadLogin()
	if err != nil {
		return err
	}
	note := &progress{w: stderr}
	if f, isFile := stderr.(*os.File); isFile {
		note.live = term.IsTerminal(int(f.Fd()))
	}
	sh, err := newClient(login).push(ctx, o, stdout, note)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("stopped. The same command carries on from there")
		}
		return err
	}
	if opts["json"] != "" {
		return json.NewEncoder(stdout).Encode(map[string]any{"url": sh.URL, "share": sh.Name, "version": o.version, "status": sh.Status, "files": sh.files(o.version)})
	}
	for _, f := range sh.files(o.version) {
		fmt.Fprintf(stderr, "%s: %s\n", f.Name, f.Storage.text())
	}
	if sh.Status != "open" {
		fmt.Fprintln(stderr, "Note: the share is not open right now (blocked, expired or used up).")
	}
	fmt.Fprintln(stdout, sh.URL)
	return nil
}

// Shares lists the shares.
func Shares(ctx context.Context, stdout io.Writer) error {
	login, err := loadLogin()
	if err != nil {
		return err
	}
	var list []struct {
		Name, Latest, Status, URL string
		DownloadCount             int64
	}
	if err := newClient(login).call(ctx, "GET", "/shares", nil, &list); err != nil {
		return err
	}
	state := map[string]string{"open": "open", "locked": "blocked", "expired": "expired", "exhausted": "used up"}
	for _, s := range list {
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%d downloads\t%s\n", s.Name, s.Latest, state[s.Status], s.DownloadCount, s.URL)
	}
	return nil
}

const SignInHelp = `parcelyard login <address> [--cert x.pem --key x.key]

Asks for the API key, checks the access and saves it in ~/.config/parcelyard, readable only by you.
Never put the API key into the command, or it ends up in the history of the shell.

  --cert <file>         Client certificate, if the server wants one. Parcelyard keeps a copy
  --key <file>          The key to it, without a password. Not needed if both are in one file

Without logging in, for example in scripts: PARCELYARD_URL, PARCELYARD_KEY, PARCELYARD_CERT and PARCELYARD_CERT_KEY (paths).
`

// SignIn saves address and key for later calls. The key is asked for, so it does not end up in the shell history.
func SignIn(ctx context.Context, args []string, stdin *os.File, stdout io.Writer) error {
	words, opts, err := Parse(args, "cert key", "help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Fprint(stdout, SignInHelp)
		return nil
	}
	if len(words) != 1 {
		return errors.New("Something is missing.\n\n" + SignInHelp)
	}
	l := &Login{Server: words[0], Cert: opts["cert"], CertKey: opts["key"]}
	if err := l.check(); err != nil {
		return err
	}
	path, err := loginPath()
	if err != nil {
		return err
	}
	if l.Cert == "" && l.CertKey == "" {
		l.Cert, l.CertKey = os.Getenv("PARCELYARD_CERT"), os.Getenv("PARCELYARD_CERT_KEY")
	}
	l.AccessID, l.AccessSecret = os.Getenv("PARCELYARD_ACCESS_CLIENT_ID"), os.Getenv("PARCELYARD_ACCESS_CLIENT_SECRET")
	// A new key for the same server does not make the certificate or the way through Cloudflare Access worthless.
	if old, err := readLogin(path); err == nil && strings.TrimRight(old.Server, "/") == l.Server {
		if l.Cert == "" && l.CertKey == "" {
			l.Cert, l.CertKey = old.Cert, old.CertKey
		}
		if l.AccessID == "" && l.AccessSecret == "" {
			l.AccessID, l.AccessSecret = old.AccessID, old.AccessSecret
		}
	}
	// What "parcelyard device" has fetched on this computer.
	if file := filepath.Join(filepath.Dir(path), "device.pem"); l.Cert == "" && l.CertKey == "" {
		if _, err := os.Stat(file); err == nil {
			l.Cert = file
		}
	}
	if err := l.useCert(); err != nil {
		return err
	}
	fmt.Fprint(stdout, "API key (not shown while you type): ")
	raw, err := readSecret(stdin)
	fmt.Fprintln(stdout)
	if err != nil {
		return err
	}
	l.Key = strings.TrimSpace(raw)
	if err := newClient(l).call(ctx, "GET", "/system", nil, nil); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := l.keepCert(filepath.Dir(path)); err != nil {
		return err
	}
	out, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := writeSecret(path, append(out, '\n')); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Logged in. Saved in "+path)
	if l.pair != nil {
		fmt.Fprintln(stdout, "The certificate is valid until "+l.pair.Leaf.NotAfter.Format("2006-01-02"))
	}
	return nil
}

func readSecret(in *os.File) (string, error) {
	if term.IsTerminal(int(in.Fd())) {
		b, err := term.ReadPassword(int(in.Fd()))
		return string(b), err
	}
	b, err := io.ReadAll(io.LimitReader(in, 4096))
	return string(b), err
}
