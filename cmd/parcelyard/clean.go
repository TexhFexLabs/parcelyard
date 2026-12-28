package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/cli"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/tui"
	"github.com/TexhFexLabs/parcelyard/internal/wipe"
)

const cleanHelp = `parcelyard reset [--yes]
parcelyard uninstall [--yes]

Both delete everything Parcelyard has stored: files on all disks, trash, earlier states, previews, shares, accounts, keys,
statistics, backups of the database, and all copies in Cloudflare R2. This cannot be undone. To keep the files, run
"parcelyard export <target>" first.

With CLOUDFLARE_API_TOKEN set, what Parcelyard has made at Cloudflare is removed as well: tunnel, DNS entries, rules and
certificates.

R2 comes first. If it cannot be emptied, nothing is deleted on the server.

  reset       Starts over as on the first day. After that "parcelyard setup" prints a link for a new password
  uninstall   Stays empty. What is left to do outside is printed at the end

  --yes       Do not ask
`

func clean(ctx context.Context, mode wipe.Mode, args []string) error {
	words, opts, err := cli.Parse(args, "", "yes help h")
	if err != nil {
		return err
	}
	if opts["help"]+opts["h"] != "" {
		fmt.Print(cleanHelp)
		return nil
	}
	if len(words) > 0 {
		return errors.New("Something is too much.\n\n" + cleanHelp)
	}
	cfg, _, err := config.Load()
	if err != nil {
		return err
	}
	running := health(ctx) == nil
	if wipe.Removed(cfg.DataDir) {
		if mode == wipe.Uninstall {
			fmt.Println("Parcelyard is already uninstalled here.")
			return nil
		}
		if err := wipe.Welcome(cfg.DataDir); err != nil {
			return err
		}
		fmt.Println("Ready to start over. Restart the server: docker compose restart parcelyard")
		return nil
	}
	_, st, err := existing()
	if err != nil {
		return err
	}
	v, err := server.WipeView(ctx, cfg, st)
	st.Close()
	if err != nil {
		return err
	}
	if v.R2Off {
		return wipe.ErrR2Off
	}
	u := tui.New()
	if opts["yes"] != "" {
		u = nil
	}
	token := os.Getenv("CLOUDFLARE_API_TOKEN")
	if u != nil {
		u.Title("This deletes everything for good")
		u.Item(fmt.Sprintf("%d files, %s", v.Files, cli.BytesText(v.Bytes)))
		u.Item(fmt.Sprintf("%d shares, %d further accounts", v.Shares, v.Accounts))
		if v.R2 > 0 {
			u.Item(fmt.Sprintf("%d copies in R2, %s", v.R2, cli.BytesText(v.R2Bytes)))
		}
		u.Item("Settings, keys, statistics and backups of the database")
		u.Gap()
		if cfg.Made > 0 && running && token == "" {
			also, err := u.Select("Remove what exists at Cloudflare as well?", []tui.Option{
				{Title: "Yes", Text: "Tunnel, DNS entries, rules and certificates that Parcelyard has made. Needs a token once more, you get a link for it."},
				{Title: "No", Text: "It stays there, and you delete it yourself."},
			}, 0)
			if err != nil {
				return u.End(err)
			}
			if also == 0 {
				u.Gap()
				u.Say("Open this in your browser, make a token and paste it here:")
				u.Line(home(cfg.Addr) + "/cloudflare-token")
				u.Gap()
				if token, err = u.Secret("Token from Cloudflare", nil); err != nil {
					return u.End(err)
				}
				token = strings.TrimSpace(token)
			}
		}
		if _, err := u.Text("Type "+v.Host+" to confirm", "", func(s string) error {
			if !strings.EqualFold(s, v.Host) {
				return errors.New("That does not match. Nothing has been deleted.")
			}
			return nil
		}); err != nil {
			return u.End(err)
		}
	} else {
		fmt.Printf("This deletes everything of %s for good:\n  %d files, %s\n  %d shares, %d further accounts\n  %d copies in R2, %s\n", v.Host, v.Files, cli.BytesText(v.Bytes), v.Shares, v.Accounts, v.R2, cli.BytesText(v.R2Bytes))
		if cfg.Made > 0 && (token == "" || !running) {
			fmt.Println("\nWhat Parcelyard has made at Cloudflare stays there: tunnel, DNS entries, rules and certificates. To remove it as\nwell, start again with CLOUDFLARE_API_TOKEN set while the server is running, or do it in the settings before.")
		}
		if opts["yes"] == "" {
			fmt.Printf("\nType %s to go on: ", v.Host)
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if !strings.EqualFold(strings.TrimSpace(line), v.Host) {
				return errors.New("not confirmed, nothing was deleted")
			}
		}
	}
	// do shows a step in a terminal, and only does it elsewhere.
	do := func(name string, work func() error) error {
		if u == nil {
			return work()
		}
		return u.Task(name, func(func(string)) error { return work() })
	}
	cloud := cfg.Made > 0 && token != "" && running
	if cloud {
		if err := do("Remove at Cloudflare", func() error { return cleanCloud(ctx, token, u != nil) }); err != nil {
			err = fmt.Errorf("%w. Nothing was deleted on the server", err)
			if u != nil {
				return u.End(err)
			}
			return err
		}
	}
	if err := do("Delete all files and data", func() error {
		if err := wipe.Ask(cfg.DataDir, wipe.Order{Mode: mode}); err != nil {
			return err
		}
		if running {
			return follow(ctx, cfg)
		}
		log := slog.New(slog.NewTextHandler(os.Stderr, nil))
		if u != nil {
			log = slog.New(slog.DiscardHandler)
		}
		if err := clear(ctx, cfg, log, &wipe.Order{Mode: mode}, func(wipe.Step) {}); err != nil {
			return err
		}
		return problem(cfg)
	}); err != nil {
		if u != nil {
			return u.End(err)
		}
		return err
	}
	if os.Getenv("PARCELYARD_SCRIPT") != "" {
		return nil // deploy/uninstall.sh goes on and says the rest
	}
	if u == nil {
		fmt.Println("Everything is deleted.")
	}
	if mode == wipe.Reset {
		fmt.Println("Next: parcelyard setup")
		return nil
	}
	fmt.Print(outside(cfg, cloud))
	return nil
}

func cleanCloud(ctx context.Context, token string, quiet bool) error {
	c, leave, err := enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	var now connection
	if err := c.call(ctx, "GET", "/api/admin/connection", nil, &now); err != nil {
		return err
	}
	if err := c.call(ctx, "POST", "/api/admin/cloudflare/remove", map[string]string{"token": token}, nil); err != nil {
		return err
	}
	if quiet {
		c.step = func(string) {}
	}
	return c.follow(ctx, &now)
}

func problem(cfg *config.Config) error {
	if why := wipe.Problem(cfg.DataDir); why != "" {
		return fmt.Errorf("nothing was deleted on the server: %s", why)
	}
	return nil
}

// follow waits until the running server is through with it.
func follow(ctx context.Context, cfg *config.Config) error {
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return errors.New("the server goes on with it by itself")
		case <-time.After(500 * time.Millisecond):
		}
		if o, err := wipe.Pending(cfg.DataDir); err != nil || o != nil {
			if err != nil {
				return err
			}
			continue
		}
		if err := problem(cfg); err != nil {
			return err
		}
		// Not before the server answers again, with whatever comes next.
		if res, err := http.Get("http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz"); err == nil {
			res.Body.Close()
			return nil
		}
	}
}

// outside lists what a program inside a container cannot remove.
func outside(cfg *config.Config, cloud bool) string {
	var b strings.Builder
	b.WriteString("\nWhat is left is outside of this program:\n  On the server: ./deploy/uninstall.sh, or docker compose down --volumes\n")
	if cfg.Made > 0 && !cloud {
		b.WriteString("  At Cloudflare: the tunnel, the DNS entries of " + cfg.Name() + ", the rules and certificates named Parcelyard\n")
	}
	if cfg.AccessTeam != "" {
		b.WriteString("  Cloudflare Access: the application and its service tokens\n")
	}
	if cfg.R2.Enabled() {
		b.WriteString("  Cloudflare R2: the bucket " + cfg.R2.Bucket + " (empty of ours now) and its API token\n")
	}
	return b.String()
}
