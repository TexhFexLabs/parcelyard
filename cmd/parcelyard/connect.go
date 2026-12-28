package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/TexhFexLabs/parcelyard/internal/cli"
	"github.com/TexhFexLabs/parcelyard/internal/cloudflare"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/tui"
)

const connectHelp = `parcelyard connect
parcelyard connect home
parcelyard connect cloudflare --shares files.example.org [--admin files-admin.example.org]
parcelyard connect tailscale
parcelyard connect proxy --kind caddy --shares files.example.org [--admin files-admin.example.org] [--target 127.0.0.1:8081]
parcelyard connect template [--target 127.0.0.1:8081]
parcelyard connect status

The same as the assistant in the browser. Alone it asks what it needs to know. With a way it asks nothing that can be said
in the command, for scripts and agents. The server has to be running. Every way replaces the one before.

  home         Only in your own network or over a VPN
  cloudflare   Cloudflare Tunnel. Tunnel, DNS entries and protection are made for you. Needs an API token once, from
               CLOUDFLARE_API_TOKEN or typed in. It is not stored
  tailscale    Tailscale Funnel. Prints a link for signing in and waits
  proxy        Your own Caddy, nginx or Traefik. Prints the configuration for it. It holds a secret
  template     The configuration for your own proxy once more
  status       How it is going, and what strangers can reach from outside

  --guard <how>      Protection of the administration for cloudflare and proxy:
                     devices  Only approved devices, needs --admin. This is the default
                     inside   Not from outside at all
                     nothing  Everybody sees the page for signing in
  --sharing <who>    link (default), password, private (only your own devices) or off
  --no-requests      Others cannot send you files
  --keep-http3       Cloudflare: leave HTTP/3 on. Safari on the Mac then cannot show its certificate
  --yes              Cloudflare: do not ask before making anything

After --guard devices approve the first device: parcelyard devices add iPhone --kind iphone
`

// inner talks to the server on this machine the way a browser at home does.
type inner struct {
	base, session string
	addr          string       // where the server listens
	step          func(string) // told what is going on, instead of printing it
}

func enter(ctx context.Context) (c *inner, leave func(), err error) {
	cfg, st, err := existing()
	if err != nil {
		return nil, nil, err
	}
	if health(ctx) != nil {
		st.Close()
		return nil, nil, errors.New("the server does not answer. Start it first")
	}
	token, _, err := st.CreateSession(ctx)
	if err == nil {
		err = st.SetSetting(ctx, server.LocalTool, store.Hash(token))
	}
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	_, port, _ := net.SplitHostPort(cfg.Addr)
	return &inner{base: "http://" + net.JoinHostPort("127.0.0.1", port), session: token, addr: cfg.Addr}, func() {
		ctx := context.WithoutCancel(ctx)
		st.SetSetting(ctx, server.LocalTool, "")
		st.DeleteSession(ctx, token)
		st.Close()
	}, nil
}

func (c *inner) call(ctx context.Context, method, path string, in, out any) error {
	body := &bytes.Buffer{}
	if in != nil {
		if err := json.NewEncoder(body).Encode(in); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Parcelyard", "1")
	req.AddCookie(&http.Cookie{Name: "parcelyard_session", Value: c.session})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 400 {
		var e struct{ Error, Message string }
		if json.Unmarshal(raw, &e) != nil || e.Message == "" {
			e.Message = res.Status
		}
		if e.Error == "cloud_rights" {
			e.Message = "the token lacks these permissions: " + e.Message
		}
		return errors.New(e.Message)
	}
	if out == nil || len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

type connection struct {
	Run, Way, ShareHost, AdminHost, Guard, Sharing string
	Done, Tunnel                                   bool
	ProxyKind                                      string
	State                                          struct{ State, Login, Host, Detail string }
	Made                                           []struct{ Kind, Note string }
}

func connect(ctx context.Context, args []string) error {
	words, opts, err := cli.Parse(args, "guard sharing shares admin kind target", "no-requests keep-http3 yes help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Print(connectHelp)
		return nil
	}
	if len(words) == 0 && len(opts) == 0 {
		if u := tui.New(); u != nil {
			if err := guide(ctx, u); err != nil {
				return u.End(err)
			}
			u.Gap()
			return nil
		}
	}
	if len(words) != 1 || !slices.Contains([]string{"home", "cloudflare", "tailscale", "proxy", "status", "template"}, words[0]) {
		return errors.New("Which way?\n\n" + connectHelp)
	}
	c, leave, err := enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	var now connection
	if err := c.call(ctx, "GET", "/api/admin/connection", nil, &now); err != nil {
		return err
	}
	if words[0] == "status" {
		return c.report(ctx, &now)
	}
	if words[0] == "template" {
		return c.template(ctx, &now, opts)
	}

	wish := map[string]any{
		"way": words[0], "shareHost": opts["shares"], "adminHost": opts["admin"], "guard": or(opts["guard"], settings.Devices), "sharing": or(opts["sharing"], settings.Link),
		"noRequests": opts["no-requests"] != "", "proxyKind": opts["kind"], "done": true,
	}
	outside := words[0] == "cloudflare" || words[0] == "proxy"
	if outside && opts["shares"] == "" {
		return errors.New("--shares is missing, the address for links, for example files.example.org")
	}
	if outside && wish["guard"] == settings.Devices && opts["admin"] == "" {
		return errors.New("--admin is missing, a second address for the administration, for example files-admin.example.org. Or choose --guard inside")
	}
	if words[0] == "cloudflare" {
		err = c.cloudflare(ctx, &now, wish, opts)
	} else if err = c.call(ctx, "PUT", "/api/admin/connection", wish, nil); err == nil {
		err = c.back(ctx, &now)
	}
	if err != nil {
		return err
	}
	switch words[0] {
	case "proxy":
		if err := c.template(ctx, &now, opts); err != nil {
			return err
		}
	case "home":
		fmt.Println("Parcelyard is only reachable in your own network now.")
	default:
		if err := c.wait(ctx, &now); err != nil {
			return err
		}
		if err := c.report(ctx, &now); err != nil {
			return err
		}
	}
	if len(now.Made) > 0 && words[0] != "cloudflare" {
		fmt.Fprintln(os.Stderr, "The earlier setup is still at Cloudflare. Remove it in the settings, under \"Access from outside\".")
	}
	if outside && wish["guard"] == settings.Devices {
		fmt.Fprintln(os.Stderr, "Next, for the administration on the road: parcelyard devices add <name> --kind <iphone, android, mac, windows, linux or cli>")
	}
	return nil
}

// template prints the configuration for the own proxy, and only that on the standard output.
func (c *inner) template(ctx context.Context, now *connection, opts map[string]string) error {
	if now.Way != settings.Proxy {
		return errors.New("there is only a template for the way through your own proxy")
	}
	var t struct{ Text string }
	if err := c.call(ctx, "GET", "/api/admin/connection/template/"+or(opts["kind"], now.ProxyKind)+"?target="+url.QueryEscape(or(opts["target"], "127.0.0.1:8081")), nil, &t); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Put this into the configuration of your proxy and reload it. It holds a secret. Then check with: parcelyard connect status")
	fmt.Print(t.Text)
	return nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// secret takes it from the environment or asks. It is never an option, those end up in the history of the shell.
func secret(name, what string) (string, error) {
	if v := os.Getenv(name); v != "" {
		return v, nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("%s is missing, set %s", what, name)
	}
	fmt.Fprintf(os.Stderr, "%s (not shown while you type): ", what)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	return strings.TrimSpace(string(b)), err
}

// back waits until the server has started anew.
func (c *inner) back(ctx context.Context, now *connection) error {
	run := now.Run
	for range 150 {
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return err
		}
		var next connection
		if c.call(ctx, "GET", "/api/admin/connection", nil, &next) == nil && next.Run != run {
			*now = next
			return nil
		}
	}
	return errors.New("the server has not come back. Look at its log")
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *inner) cloudflare(ctx context.Context, now *connection, wish map[string]any, opts map[string]string) error {
	if os.Getenv("CLOUDFLARE_API_TOKEN") == "" {
		fmt.Fprintf(os.Stderr, "Make a token here, all permissions are filled in. Only choose your domain and how long it is valid:\n%s\n\n", cloudflare.TokenLink(wish["guard"] == settings.Devices))
	}
	token, err := secret("CLOUDFLARE_API_TOKEN", "API token of Cloudflare")
	if err != nil {
		return err
	}
	wish["token"] = token
	delete(wish, "way")
	delete(wish, "proxyKind")
	var known struct{ Zones []string }
	if err := c.call(ctx, "POST", "/api/admin/cloudflare/zones", map[string]string{"token": token}, &known); err != nil {
		return err
	}
	// The longest one that fits, a token can know example.org and eu.example.org.
	slices.SortFunc(known.Zones, func(a, b string) int { return len(b) - len(a) })
	if i := slices.IndexFunc(known.Zones, func(z string) bool { return strings.HasSuffix("."+opts["shares"], "."+z) }); i >= 0 {
		wish["zone"] = known.Zones[i]
	}
	if wish["zone"] == nil {
		return fmt.Errorf("the token does not know the domain of %s. It knows: %s", opts["shares"], or(strings.Join(known.Zones, ", "), "none"))
	}
	var look cloudflare.Look
	if err := c.call(ctx, "POST", "/api/admin/cloudflare/look", wish, &look); err != nil {
		return err
	}
	switch {
	case len(look.Missing) > 0:
		return fmt.Errorf("the token lacks these permissions:\n  %s", strings.Join(look.Missing, "\n  "))
	case len(look.Taken) > 0:
		return fmt.Errorf("there already is a DNS entry for %s. Nothing is ever overwritten, choose another name or delete it at Cloudflare", strings.Join(look.Taken, " and "))
	case look.Full:
		return errors.New("all places for custom rules are taken in this domain. Delete one at Cloudflare, under Security")
	}
	lock := wish["guard"] == settings.Devices
	wish["http3Off"] = lock && look.HTTP3 && opts["keep-http3"] == ""
	fmt.Fprintf(os.Stderr, "This is made in %s:\n", wish["zone"])
	if lock {
		fmt.Fprintf(os.Stderr, "  two rules that only let approved devices to %s\n  %d client certificates\n", opts["admin"], cloudflare.Stock)
	}
	if wish["http3Off"] == true {
		fmt.Fprintf(os.Stderr, "  HTTP/3 is turned off for the whole domain, also for its %d other entries\n", look.Others)
	}
	fmt.Fprintln(os.Stderr, "  a tunnel and the DNS entries for your addresses")
	if opts["yes"] == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("nothing was made. Go on with --yes")
		}
		fmt.Fprint(os.Stderr, "Go on? [y/N] ")
		var answer string
		if fmt.Scanln(&answer); !strings.HasPrefix(strings.ToLower(answer), "y") {
			return errors.New("nothing was made")
		}
	}
	if err := c.call(ctx, "POST", "/api/admin/cloudflare/apply", wish, nil); err != nil {
		return err
	}
	return c.follow(ctx, now)
}

// follow shows the work at Cloudflare and waits until the server is back.
func (c *inner) follow(ctx context.Context, now *connection) error {
	last := ""
	for {
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return errors.New("the server goes on by itself. See how it went with: parcelyard connect status")
		}
		var job struct {
			State, Step, Error string
			Left               bool
		}
		if err := c.call(ctx, "GET", "/api/admin/cloudflare", nil, &job); err != nil {
			continue // starting anew
		}
		if job.Step != last && job.Step != "" {
			last = job.Step
			what := map[string]string{"rules": "making the rules", "names": "asking for certificates", "certificates": "issuing certificates", "http3": "turning off HTTP/3", "tunnel": "making the tunnel", "dns": "making the DNS entries", "undo": "taking everything back", "remove": "removing"}[last]
			if c.step != nil {
				c.step(what)
			} else {
				fmt.Fprintln(os.Stderr, "  "+what)
			}
		}
		if job.State == "failed" {
			if last == "remove" {
				return fmt.Errorf("not everything could be removed at Cloudflare: %s", job.Error)
			}
			if job.Left {
				return fmt.Errorf("something is left at Cloudflare, remove it in the settings under \"Access from outside\": %s", job.Error)
			}
			return fmt.Errorf("everything that was made is removed again: %s", job.Error)
		}
		if job.State == "done" || job.State == "idle" {
			return c.back(ctx, now)
		}
	}
}

// wait shows what the owner has to do until the connection is there.
func (c *inner) wait(ctx context.Context, now *connection) error {
	said := ""
	for end := time.Now().Add(15 * time.Minute); time.Now().Before(end); {
		s := now.State
		if s.State == "on" && (now.Way != settings.Tailscale || now.ShareHost != "") { // that one gets its address first
			return nil
		}
		text := map[string]string{
			"login":   "Sign in your server at Tailscale: " + s.Login,
			"approve": "Approve the new device: https://login.tailscale.com/admin/machines",
			"locked":  "Sign the new device on one that may do that: " + s.Detail,
			"https":   "Turn on HTTPS for your network: " + or(s.Login, "https://login.tailscale.com/admin/dns"),
			"funnel":  "Allow Funnel for this device: " + or(s.Login, "https://login.tailscale.com/admin/acls"),
			"problem": "The connection does not work yet, trying again: " + s.Detail,
		}[s.State]
		if s.State == "login" && s.Login == "" {
			text = ""
		}
		if text != "" && text != said {
			said = text
			fmt.Println(text)
		}
		if err := sleep(ctx, time.Second); err != nil {
			return errors.New("the server goes on by itself. See how it is going with: parcelyard connect status")
		}
		var next connection
		if c.call(ctx, "GET", "/api/admin/connection", nil, &next) == nil {
			*now = next
		}
	}
	return errors.New("no connection within 15 minutes. The server keeps trying, see: parcelyard connect status")
}

func (c *inner) report(ctx context.Context, now *connection) error {
	fmt.Printf("way: %s\n", now.Way)
	if now.Way == settings.Home {
		return nil
	}
	if now.State.State != "" {
		fmt.Printf("connection: %s\n", now.State.State)
		if now.State.Login+now.State.Detail != "" {
			fmt.Printf("to do: %s\n", or(now.State.Login, now.State.Detail))
		}
	}
	if now.ShareHost == "" {
		return nil // Tailscale has not given an address yet
	}
	fmt.Printf("shares: https://%s (%s)\n", now.ShareHost, now.Sharing)
	switch {
	case now.Way == settings.Tailscale:
		fmt.Printf("administration: https://%s/admin (only from your Tailscale network)\n", now.ShareHost)
	case now.Guard == settings.Inside:
		fmt.Println("administration: only at home")
	default:
		fmt.Printf("administration: https://%s/admin (%s)\n", or(now.AdminHost, now.ShareHost), now.Guard)
	}
	var o struct{ Share, Admin, To string }
	if err := c.call(ctx, "POST", "/api/admin/connection/outside", nil, &o); err != nil {
		return err
	}
	fmt.Printf("seen from outside, shares: %s\nseen from outside, administration: %s\n", o.Share, o.Admin)
	if o.To != "" {
		fmt.Printf("A redirect sends visitors to %s. Take your addresses out of that rule at Cloudflare or in your proxy.\n", o.To)
	}
	if o.Share == "unreachable" {
		fmt.Println("A new DNS entry can take a few minutes. Check again with: parcelyard connect status")
	}
	return nil
}

// openHome is the way back in when every approved device is lost and the door at home is closed.
func openHome() error {
	_, file, err := config.Load()
	if err != nil {
		return err
	}
	if !file.Get().HomeClosed {
		fmt.Println("The administration is open in the home network already.")
		return nil
	}
	if err := file.Change(func(s *settings.Settings) error { s.HomeClosed = false; return nil }); err != nil {
		return err
	}
	fmt.Println("Done. Restart the server now: docker compose restart parcelyard")
	return nil
}

const devicesHelp = `parcelyard devices
parcelyard devices add <name> --kind <iphone, android, mac, windows, linux or cli>

Shows the approved devices, or approves another one: prints a link and a password. Open the link on the new device, the
page there says how to go on. The link is valid for 24 hours.
`

func devices(ctx context.Context, args []string) error {
	words, opts, err := cli.Parse(args, "kind", "help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Print(devicesHelp)
		return nil
	}
	if len(words) != 0 && (len(words) != 2 || words[0] != "add") {
		return errors.New("Something is wrong here.\n\n" + devicesHelp)
	}
	c, leave, err := enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	if len(words) == 0 {
		var v struct {
			Devices []struct{ Name, Kind, State, Seen string }
		}
		if err := c.call(ctx, "GET", "/api/admin/devices", nil, &v); err != nil {
			return err
		}
		for _, d := range v.Devices {
			fmt.Printf("%-24s %-8s %-8s %s\n", cli.Plain(d.Name), d.Kind, d.State, d.Seen)
		}
		if len(v.Devices) == 0 {
			fmt.Println("No device yet.")
		}
		return nil
	}
	var v struct{ URL, Password string }
	if err := c.call(ctx, "POST", "/api/admin/devices", map[string]string{"name": words[1], "kind": opts["kind"]}, &v); err != nil {
		return err
	}
	fmt.Printf("Link:     %s\nPassword: %s\n", v.URL, v.Password)
	return nil
}
