package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TexhFexLabs/parcelyard/internal/cloudflare"
	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/tui"
)

// The assistant of the browser for a terminal: the same questions in the same order, see web/src/app/pages/welcome.ts.

// home is the address of this machine in its own network, as far as it is known.
func home(addr string) string {
	_, port, _ := net.SplitHostPort(addr)
	if p := os.Getenv("PARCELYARD_PORT"); p != "" {
		port = p // the one outside of the container
	}
	return "http://" + net.JoinHostPort(or(os.Getenv("PARCELYARD_HOST"), "localhost"), port)
}

// choosePassword sets the password of the owner right here.
func choosePassword(ctx context.Context, u *tui.UI, st *store.Store, addr string) error {
	u.Title("Your password")
	u.Hint("Best a long one from your password manager. You can add a passkey later in the browser.")
	u.Gap()
	for {
		password, err := u.Secret("Password, at least 14 characters", func(s string) error {
			if n := utf8.RuneCountInString(s); n < 14 {
				return fmt.Errorf("%d characters are not enough, it needs at least 14.", n)
			}
			return nil
		})
		if err != nil {
			return err
		}
		again, err := u.Secret("The same once more", nil)
		if err != nil {
			return err
		}
		if again != password {
			u.Bad("The two are not the same. Please try again.")
			u.Gap()
			continue
		}
		code, err := server.NewSetupCode(ctx, st)
		if err != nil {
			return err
		}
		_, port, _ := net.SplitHostPort(addr)
		c := &inner{base: "http://" + net.JoinHostPort("127.0.0.1", port)}
		return c.call(ctx, "POST", "/api/admin/setup", map[string]string{"code": code, "password": password}, nil)
	}
}

func guide(ctx context.Context, u *tui.UI) error {
	c, leave, err := enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	var now connection
	if err := c.call(ctx, "GET", "/api/admin/connection", nil, &now); err != nil {
		return err
	}
	g := &guided{UI: u, c: c, now: &now}
	return g.run(ctx)
}

type guided struct {
	*tui.UI
	c   *inner
	now *connection
}

func (g *guided) run(ctx context.Context) error {
	ways := []string{settings.Cloudflare, settings.Tailscale, settings.Proxy, settings.Home}
	presets := []string{"links", "private", "own"}

	g.Title("How should Parcelyard be reachable?")
	options := []tui.Option{
		{Title: "Through Cloudflare Tunnel", Text: "No open port needed. Tunnel, DNS and protection are made for you. You need a domain at Cloudflare."},
		{Title: "Through Tailscale", Text: "No domain and no open port needed. You get a fixed address that ends in ts.net. Rather slow for large files."},
		{Title: "Through my own proxy", Text: "You already run Caddy, nginx or Traefik with a domain. You get a finished template."},
		{Title: "Only at home or over a VPN", Text: "From outside there is nothing to see. Good for trying it out."},
	}
	if !g.now.Tunnel {
		options[0].Off = "The program cloudflared is missing on this server. The ready-made image contains it."
	}
	at := 0
	if g.now.Done {
		at = max(0, slices.Index(ways, g.now.Way))
	}
	i, err := g.Select("Way to the outside", options, at)
	if err != nil {
		return err
	}
	way := ways[i]
	if way == settings.Cloudflare && len(g.now.Made) > 0 {
		g.Gap()
		g.Say("Everything is set up at Cloudflare already. To change addresses or protection, remove the setup in the browser first, in the settings under “Access from outside”.")
		return nil
	}
	domain := way == settings.Cloudflare || way == settings.Proxy

	private := tui.Option{Title: "Fully private", Text: "Even shares only open on your own devices."}
	if way == settings.Home {
		private.Off = "At home everything is closed from outside already."
	}
	i, err = g.Select("What do you want to use it for?", []tui.Option{
		{Title: "Send links", Text: "Whoever has the link can download. Only your approved devices reach the management."}, private,
		{Title: "Choose myself", Text: "A few more questions about who may do what."},
	}, 0)
	if err != nil {
		return err
	}
	guard, sharing, requests := settings.Devices, settings.Link, true
	switch presets[i] {
	case "private":
		sharing = settings.Private
	case "own":
		if domain {
			guards := []string{settings.Devices, settings.Inside, settings.Nothing}
			i, err := g.Select("How do you reach the management on the road?", []tui.Option{
				{Title: "Only with approved devices", Text: "Every device gets a certificate of its own, installed once through a link. Recommended."},
				{Title: "Not from outside at all", Text: "It only exists at home or over your VPN."},
				{Title: "Without another lock", Text: "Everybody can open the sign-in page. Strangers can try passwords there."},
			}, 0)
			if err != nil {
				return err
			}
			guard = guards[i]
		}
		sharings := []string{settings.Link, settings.Password, settings.Private, settings.Off}
		own := tui.Option{Title: "Only your own devices", Text: "The lock in front of the management stands in front of the shares as well."}
		if way == settings.Home {
			own.Off = "At home everything is closed from outside already."
		} else if domain && guard != settings.Devices {
			own.Off = "This needs approved devices."
		}
		i, err := g.Select("Who may open your shares?", []tui.Option{
			{Title: "Everybody with the link", Text: "Password, expiry and limit can be set for every link."},
			{Title: "Only with link and password", Text: "No share can be made without a password."}, own,
			{Title: "Nobody", Text: "No shares, only your own storage."},
		}, 0)
		if err != nil {
			return err
		}
		if sharing = sharings[i]; sharing != settings.Off {
			if requests, err = g.Confirm("May others send you files?", "You send a link of its own for that, with limits for size and number.", true); err != nil {
				return err
			}
		}
	}
	wish := map[string]any{"way": way, "guard": guard, "sharing": sharing, "noRequests": !requests, "done": true}
	switch way {
	case settings.Cloudflare:
		err = g.cloudflare(ctx, wish)
	case settings.Proxy:
		err = g.proxy(ctx, wish)
	default:
		err = g.change(ctx, wish)
		if err == nil && way == settings.Tailscale {
			err = g.tailscale(ctx)
		}
	}
	if err != nil {
		return err
	}
	if way != settings.Home && way != settings.Proxy {
		g.outside(ctx)
	}
	if domain && guard == settings.Devices {
		if err := g.devices(ctx); err != nil && !errors.Is(err, tui.ErrCancelled) {
			return err
		}
	}
	return nil
}

func (g *guided) change(ctx context.Context, wish map[string]any) error {
	return g.Task("Take over the settings", func(func(string)) error {
		if err := g.c.call(ctx, "PUT", "/api/admin/connection", wish, nil); err != nil {
			return err
		}
		return g.c.back(ctx, g.now)
	})
}

func hostCheck(s string) error {
	if !strings.Contains(s, ".") || strings.ContainsAny(s, " /:@") {
		return errors.New("An address looks like files.example.org.")
	}
	return nil
}

// ─── Cloudflare ─────────────────────────────────────────────────────

var prefixes = []string{"files", "parcelyard", "send", "drop"} // as in web/src/app/core/wish.ts

func (g *guided) cloudflare(ctx context.Context, wish map[string]any) error {
	lock := wish["guard"] == settings.Devices
	delete(wish, "way")
	g.Title("Cloudflare")
	g.Say("Parcelyard makes everything itself. For that it needs a token once. It is not stored.")
	g.Gap()
	link := home(g.c.addr) + "/cloudflare-token"
	if !lock {
		link += "?devices=no"
	}
	g.Step(1, "Open this in your browser. It leads to a form at Cloudflare with all permissions chosen:")
	g.Line(link)
	g.Step(2, "Choose your domain there and a short validity, for example 7 days.")
	g.Step(3, "“Review token”, “Create token”, copy it and paste it here.")
	g.Gap()

	var zones struct{ Zones []string }
	for {
		token := os.Getenv("CLOUDFLARE_API_TOKEN")
		if token == "" {
			var err error
			if token, err = g.Secret("Token from Cloudflare", func(s string) error {
				if len(strings.TrimSpace(s)) < 20 {
					return errors.New("That is too short for a token.")
				}
				return nil
			}); err != nil {
				return err
			}
		}
		wish["token"] = strings.TrimSpace(token)
		err := g.Task("Check the token", func(func(string)) error {
			if err := g.c.call(ctx, "POST", "/api/admin/cloudflare/zones", map[string]any{"token": wish["token"]}, &zones); err != nil {
				return err
			}
			if len(zones.Zones) == 0 {
				return errors.New("The token is valid but does not know any domain. Choose your domain under “Zone Resources”.")
			}
			return nil
		})
		if err == nil {
			break
		}
		if os.Getenv("CLOUDFLARE_API_TOKEN") != "" || ctx.Err() != nil {
			return err
		}
		g.Bad(err.Error())
		g.Gap()
	}

	var look cloudflare.Look
	see := func() error {
		look = cloudflare.Look{}
		return g.Task("Look what is there already", func(func(string)) error {
			return g.c.call(ctx, "POST", "/api/admin/cloudflare/look", wish, &look)
		})
	}
	for {
		zone := zones.Zones[0]
		if len(zones.Zones) > 1 {
			var options []tui.Option
			for _, z := range zones.Zones {
				options = append(options, tui.Option{Title: z})
			}
			i, err := g.Select("Domain", options, 0)
			if err != nil {
				return err
			}
			zone = zones.Zones[i]
		}
		wish["zone"] = zone
		// The first names that are free are the proposal.
		if err := g.Task("Look what is there already", func(func(string)) error {
			for _, p := range prefixes {
				wish["shareHost"], wish["adminHost"] = p+"."+zone, ""
				if lock {
					wish["adminHost"] = p + "-admin." + zone
				}
				look = cloudflare.Look{}
				if err := g.c.call(ctx, "POST", "/api/admin/cloudflare/look", wish, &look); err != nil {
					return err
				}
				if len(look.Taken) == 0 {
					break
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if len(look.Missing) > 0 {
			return fmt.Errorf("the token lacks these permissions: %s. Make a new one with the link above, it has all of them", strings.Join(look.Missing, "; "))
		}
		if !look.Full {
			break
		}
		g.Bad("All places for custom rules are taken in " + zone + ". Take another domain, or delete a rule you no longer need at Cloudflare, under Security.")
		if len(zones.Zones) == 1 {
			return tui.ErrCancelled
		}
	}
	for {
		check := func(s string) error {
			if s != wish["zone"] && !strings.HasSuffix(s, "."+wish["zone"].(string)) {
				return fmt.Errorf("It has to end in .%s", wish["zone"])
			}
			return hostCheck(s)
		}
		share, err := g.Text("Address for shares", wish["shareHost"].(string), check)
		if err != nil {
			return err
		}
		changed := share != wish["shareHost"]
		wish["shareHost"] = share
		if lock {
			admin, err := g.Text("Address for the management", wish["adminHost"].(string), func(s string) error {
				if s == share {
					return errors.New("It has to be a second address, so browsers only ask for the certificate there.")
				}
				return check(s)
			})
			if err != nil {
				return err
			}
			changed = changed || admin != wish["adminHost"]
			wish["adminHost"] = admin
		}
		if changed {
			if err := see(); err != nil {
				return err
			}
		}
		if len(look.Taken) == 0 {
			break
		}
		g.Bad("There already is a DNS entry for " + strings.Join(look.Taken, " and ") + ". Parcelyard never overwrites anything, please choose another name.")
	}
	wish["http3Off"] = false
	if lock && look.HTTP3 {
		g.Gap()
		text := "Safari on the Mac sends no certificate over HTTP/3, so you would not get in with it. Without HTTP/3 everything keeps running over HTTP/2."
		if look.Others > 0 {
			text += fmt.Sprintf(" This concerns the whole domain, so also its %d other DNS entries.", look.Others)
		}
		off, err := g.Confirm("Turn off HTTP/3 for "+wish["zone"].(string)+"?", text, true)
		if err != nil {
			return err
		}
		wish["http3Off"] = off
	}

	g.Title("This is made at Cloudflare")
	if lock {
		g.Item(fmt.Sprintf("A lock for %s, before the address even exists", wish["adminHost"]))
		g.Item(fmt.Sprintf("Certificates for up to %d devices", cloudflare.Stock))
	}
	if wish["http3Off"] == true {
		g.Item("HTTP/3 is turned off for the domain")
	}
	g.Item("A tunnel from this server to Cloudflare")
	if lock {
		g.Item(fmt.Sprintf("DNS entries for %s and %s", wish["shareHost"], wish["adminHost"]))
	} else {
		g.Item(fmt.Sprintf("A DNS entry for %s", wish["shareHost"]))
	}
	g.Gap()
	if yes, err := g.Confirm("Go on?", "", true); err != nil || !yes {
		return tui.ErrCancelled
	}
	if err := g.Task("Set up Cloudflare", func(step func(string)) error {
		if err := g.c.call(ctx, "POST", "/api/admin/cloudflare/apply", wish, nil); err != nil {
			return err
		}
		g.c.step = step
		return g.c.follow(ctx, g.now)
	}); err != nil {
		return err
	}
	return g.Task("Connect", func(func(string)) error {
		for range 90 {
			if g.now.State.State == "on" {
				return nil
			}
			if err := g.again(ctx); err != nil {
				return err
			}
		}
		return errors.New("The tunnel does not come up yet. Parcelyard keeps trying. See: parcelyard connect status")
	})
}

func (g *guided) again(ctx context.Context) error {
	if err := sleep(ctx, time.Second); err != nil {
		return tui.ErrCancelled
	}
	var next connection
	if g.c.call(ctx, "GET", "/api/admin/connection", nil, &next) == nil {
		*g.now = next
	}
	return nil
}

// ─── Own proxy ──────────────────────────────────────────────────────

func (g *guided) proxy(ctx context.Context, wish map[string]any) error {
	g.Title("Your proxy")
	kinds := []string{"caddy", "nginx", "traefik"}
	i, err := g.Select("Which one is it?", []tui.Option{{Title: "Caddy"}, {Title: "nginx"}, {Title: "Traefik"}}, max(0, slices.Index(kinds, g.now.ProxyKind)))
	if err != nil {
		return err
	}
	wish["proxyKind"] = kinds[i]
	share, err := g.Text("Address for shares, it points to your proxy", or(g.now.ShareHost, "files.example.org"), hostCheck)
	if err != nil {
		return err
	}
	wish["shareHost"] = share
	if wish["guard"] == settings.Devices {
		name, rest, _ := strings.Cut(share, ".")
		if wish["adminHost"], err = g.Text("Address for the management, a second one", name+"-admin."+rest, func(s string) error {
			if s == share {
				return errors.New("It has to be a second address, so browsers only ask for the certificate there.")
			}
			return hostCheck(s)
		}); err != nil {
			return err
		}
	}
	if err := g.change(ctx, wish); err != nil {
		return err
	}
	g.Gap()
	g.Say("Now your proxy needs its configuration. Run this in the folder of Parcelyard. It writes a file that holds a secret, so keep it private:")
	g.Line("(umask 077; docker compose exec -T parcelyard parcelyard connect template > parcelyard." + map[string]string{"caddy": "caddy", "nginx": "conf", "traefik": "yaml"}[kinds[i]] + ")")
	g.Hint("If the proxy runs in a container, add --target parcelyard:8081 and put it into the network parcelyard_default.")
	g.Gap()
	g.Say("Put it into your proxy and reload it. Then look whether everything works:")
	g.Line("docker compose exec parcelyard parcelyard connect status")
	return nil
}

// ─── Tailscale ──────────────────────────────────────────────────────

func (g *guided) tailscale(ctx context.Context) error {
	g.Title("Tailscale")
	for {
		s := g.now.State
		waiting := "Connect"
		switch s.State {
		case "on":
			// The first time the server starts anew with the address it has got.
			return g.Task("Connect", func(func(string)) error {
				for n := 0; n < 20 && g.now.ShareHost != s.Host; n++ {
					if err := g.again(ctx); err != nil {
						return err
					}
				}
				g.now.ShareHost = or(g.now.ShareHost, s.Host)
				return nil
			})
		case "login":
			if s.Login != "" {
				g.Say("Sign in your server at Tailscale. Open this, or scan the code:")
				g.Line(s.Login)
				g.QR(s.Login)
				waiting = "Waiting for you to sign in"
			}
		case "approve":
			g.Say("Your network wants you to approve new devices. Approve “parcelyard” here:")
			g.Line("https://login.tailscale.com/admin/machines")
			waiting = "Waiting for the approval"
		case "locked":
			g.Say("New devices have to be signed in your network. Run this on a device that may sign:")
			g.Line(s.Detail)
			waiting = "Waiting for the signature"
		case "https":
			g.Say("https certificates are still off in your network. Turn them on once:")
			g.Line(or(s.Login, "https://login.tailscale.com/admin/dns"))
			waiting = "Waiting for https"
		case "funnel":
			g.Say("Funnel makes the shares reachable for others. Allow it for this device:")
			g.Line(or(s.Login, "https://login.tailscale.com/admin/acls"))
			waiting = "Waiting for Funnel"
		case "problem":
			g.Bad("It does not work yet, trying again: " + s.Detail)
		}
		began := s
		if err := g.Task(waiting, func(func(string)) error {
			for range 15 * 60 {
				if g.now.State.State != began.State || began.Login == "" && g.now.State.Login != "" {
					return nil
				}
				if err := g.again(ctx); err != nil {
					return err
				}
			}
			return errors.New("Nothing has happened for 15 minutes. Parcelyard keeps waiting, see: parcelyard connect status")
		}); err != nil {
			return err
		}
	}
}

// ─── The end ────────────────────────────────────────────────────────

// outside looks at the addresses the way strangers do. A new one takes a while until everybody knows it.
func (g *guided) outside(ctx context.Context) {
	var o struct{ Share, Admin, To string }
	err := g.Task("Look from outside", func(step func(string)) error {
		for n := range 15 {
			if err := g.c.call(ctx, "POST", "/api/admin/connection/outside", nil, &o); err != nil {
				return err
			}
			if o.Share != "unreachable" && o.Admin != "unreachable" {
				return nil
			}
			if n == 0 {
				step("a new address takes a moment until it is known everywhere")
			}
			if sleep(ctx, 6*time.Second) != nil {
				return tui.ErrCancelled
			}
		}
		return tui.ErrLater
	})
	g.Title("Your addresses")
	g.Item("Shares: https://" + g.now.ShareHost)
	switch {
	case g.now.Way == settings.Tailscale:
		g.Item("Management: https://" + g.now.ShareHost + "/admin, only from your Tailscale network")
	case g.now.Guard == settings.Devices:
		g.Item("Management: https://" + g.now.AdminHost + "/admin, only with approved devices")
	case g.now.Guard == settings.Nothing:
		g.Item("Management: https://" + g.now.ShareHost + "/admin")
	}
	g.Item("At home: " + home(g.c.addr) + "/admin")
	g.Gap()
	switch {
	case err != nil:
		g.Say("The new address does not answer yet. That can take a few minutes more. Look again with: parcelyard connect status")
	case o.To != "":
		g.Bad("A redirect sends visitors to " + o.To + ". Take your two addresses out of that rule, at Cloudflare under Rules or in your proxy. Then look again with: parcelyard connect status")
	case o.Share == "other":
		g.Bad("Something else answers at the address for shares, not this server.")
	case o.Admin == "open" && g.now.Guard != settings.Nothing:
		g.Bad("Strangers see the sign-in page although only approved devices should get through.")
	case g.now.Guard == settings.Nothing && g.now.Way != settings.Tailscale:
		g.Hint("Everybody sees the sign-in page. Use a long password and a passkey.")
	default:
		g.Hint("Checked from outside: shares can be reached, strangers do not get to the management.")
	}
}

func (g *guided) devices(ctx context.Context) error {
	kinds := []string{"iphone", "android", "mac", "windows", "linux", "cli"}
	names := []string{"iPhone", "Android phone", "Mac", "Windows PC", "Linux PC", "Command line"}
	g.Title("Devices")
	for first := true; ; first = false {
		question := "Approve your first device now?"
		if !first {
			question = "Approve another one?"
		}
		text := ""
		if first {
			text = "With an approved device you reach the management on the road as well. At home you do not need it."
		}
		if yes, err := g.Confirm(question, text, first); err != nil || !yes {
			return err
		}
		i, err := g.Select("What is it?", []tui.Option{{Title: "iPhone or iPad"}, {Title: "Android"}, {Title: "Mac"}, {Title: "Windows"}, {Title: "Linux"}, {Title: "Command line"}}, 0)
		if err != nil {
			return err
		}
		name, err := g.Text("Name", names[i], nil)
		if err != nil {
			return err
		}
		var v struct {
			Device        struct{ ID string }
			URL, Password string
		}
		if err := g.c.call(ctx, "POST", "/api/admin/devices", map[string]string{"name": name, "kind": kinds[i]}, &v); err != nil {
			return err
		}
		g.Gap()
		if kinds[i] == "cli" {
			g.Say("Run this on the other computer:")
			g.Line("parcelyard device " + v.URL)
		} else {
			g.Say("Open this on the new device, or scan the code:")
			g.Line(v.URL)
			g.QR(v.URL)
		}
		g.Say("The page asks for this password:")
		g.Line(v.Password)
		g.Gap()
		g.Hint("The page explains the rest. Link and password are valid for 24 hours.")
		g.Gap()
	}
}

// ready says goodbye.
func ready(u *tui.UI, addr string) {
	u.Title("All set up")
	u.Say("Open this in your browser and sign in with your password:")
	u.Line(home(addr) + "/admin")
	u.Gap()
}
