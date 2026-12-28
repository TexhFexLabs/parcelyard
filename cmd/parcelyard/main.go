// Parcelyard is a small file server with share pages, and the command line client for it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/TexhFexLabs/parcelyard/internal/cli"
	"github.com/TexhFexLabs/parcelyard/internal/config"
	"github.com/TexhFexLabs/parcelyard/internal/server"
	"github.com/TexhFexLabs/parcelyard/internal/settings"
	"github.com/TexhFexLabs/parcelyard/internal/store"
	"github.com/TexhFexLabs/parcelyard/internal/tui"
	"github.com/TexhFexLabs/parcelyard/internal/update"
	"github.com/TexhFexLabs/parcelyard/internal/ways"
	"github.com/TexhFexLabs/parcelyard/internal/wipe"
)

// version is filled in when a release is built, see deploy/release.sh.
var version = "dev"

const help = `parcelyard, send files from your own server

On your own computer:
  parcelyard login <address>     Save address and API key, with --cert and --key if needed
  parcelyard device <link>       Approve this computer with the link from the page "Devices"
  parcelyard upload <file> ...   Upload files and folders, more with "parcelyard upload --help"
  parcelyard list [<folder>]     Show what is in Parcelyard
  parcelyard download <file>     Download and check a file or folder
  parcelyard link <file>         Share a file, prints the link
  parcelyard push <file> ...     Upload and publish a version, more with "parcelyard push --help"
  parcelyard shares              List the shares
  parcelyard storage <share>     Show or choose where files are kept: only on the server or also in R2

On the server:
  parcelyard serve               Start the server
  parcelyard setup               Print a one-time link for a new admin password, valid for one hour. --first: only if there is none
  parcelyard connect <way>       Set up how the server is reached, without a browser. More with "parcelyard connect --help"
  parcelyard devices add <name>  Approve another device. Prints link and password for it
  parcelyard open-home           Open the administration in the home network again, if every approved device is lost
  parcelyard export <target>     Write everything as a real folder tree. --verify reads back every file
  parcelyard import <source>     Take over a folder, with --folder <path>, --disk <name> and --account <name>
  parcelyard backup              Back up the database while running, the last 14 are kept
  parcelyard downgrade           Release the database for the previous version, only while the server is stopped
  parcelyard health              Check whether the server answers
  parcelyard reset               Delete everything, also in R2, and start over as on the first day
  parcelyard uninstall           Delete everything, also in R2, for good
`

func main() {
	handOver()
	umask() // database, files and backups are for this user only
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		if runtime.GOOS == "windows" {
			err = errors.New("the server does not run on Windows. Use Docker")
			break
		}
		err = serve(ctx)
	case "setup":
		err = access(ctx, args)
	case "backup":
		err = backup(ctx)
	case "downgrade":
		err = stepBack(ctx)
	case "health":
		err = health(ctx)
	case "reset":
		err = clean(ctx, wipe.Reset, args)
	case "uninstall":
		err = clean(ctx, wipe.Uninstall, args)
	case "export":
		err = export(ctx, args)
	case "import":
		err = bringIn(ctx, args)
	case "upload":
		err = cli.Up(ctx, args, os.Stdin, os.Stdout, os.Stderr)
	case "list":
		err = cli.List(ctx, args, os.Stdout)
	case "download":
		err = cli.Load(ctx, args, os.Stdout, os.Stderr)
	case "link":
		err = cli.Link(ctx, args, os.Stdout, os.Stderr)
	case "push":
		err = cli.Push(ctx, args, os.Stdout, os.Stderr)
	case "storage":
		err = cli.Storage(ctx, args, os.Stdout)
	case "login":
		err = cli.SignIn(ctx, args, os.Stdin, os.Stdout)
	case "device":
		err = cli.Device(ctx, args, os.Stdin, os.Stdout)
	case "connect":
		err = connect(ctx, args)
	case "devices":
		err = devices(ctx, args)
	case "open-home":
		err = openHome()
	case "shares":
		err = cli.Shares(ctx, os.Stdout)
	case "version", "--version":
		fmt.Println("parcelyard " + version)
		if image := os.Getenv(update.ImageEnv); image != "" {
			fmt.Println("image " + image)
		}
	case "", "help", "--help", "-h", "-help":
		fmt.Print(help)
	default:
		err = fmt.Errorf("unknown command %q\n\n%s", cmd, help)
	}
	if errors.Is(err, tui.ErrCancelled) {
		os.Exit(130)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func database(cfg *config.Config) (*store.Store, error) {
	path := filepath.Join(cfg.DataDir, wipe.Database)
	if os.Getenv(update.BackEnv) != "" {
		if err := store.AfterNewer(path); err != nil {
			return nil, err
		}
	}
	return store.Open(path)
}

// serve runs the server until ctx ends. It starts afresh inside when settings have changed or everything was deleted.
func serve(ctx context.Context) error {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	for ctx.Err() == nil {
		startOver() // with a newer version, if one has been fetched
		cfg, file, err := config.Load()
		if err != nil {
			return err
		}
		if wipe.Removed(cfg.DataDir) {
			log.Info("Parcelyard has been uninstalled here. The container and its data can go now")
			screen := &server.WipeScreen{}
			screen.Removed()
			return during(ctx, cfg, screen, func() error { <-ctx.Done(); return nil })
		}
		order, err := wipe.Pending(cfg.DataDir)
		if err != nil {
			return err
		}
		if order == nil {
			if err := run(ctx, cfg, file, log); err != nil {
				return err
			}
			continue
		}
		log.Info("deleting everything", "mode", order.Mode)
		screen := &server.WipeScreen{}
		if err := during(ctx, cfg, screen, func() error { return clear(ctx, cfg, log, order, screen.Step) }); err != nil {
			return err
		}
	}
	return nil
}

func clear(ctx context.Context, cfg *config.Config, log *slog.Logger, order *wipe.Order, step func(wipe.Step)) error {
	left, err := wipe.Run(ctx, cfg, order, nil, step)
	var untouched wipe.Untouched
	if errors.As(err, &untouched) && ctx.Err() == nil {
		log.Error("nothing was deleted on the server", "error", err)
		return wipe.GiveUp(cfg.DataDir, err)
	}
	if err != nil {
		return err // the wish is still there, so the next start goes on
	}
	for _, path := range left {
		log.Info("not made by Parcelyard, so it stays", "path", path)
	}
	log.Info("everything is deleted", "mode", order.Mode)
	return nil
}

// during answers visitors with screen while work is going on.
func during(ctx context.Context, cfg *config.Config, screen http.Handler, work func() error) error {
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	hs := &http.Server{Handler: screen, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 64 << 10, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)}
	go hs.Serve(ln)
	defer hs.Close()
	return work()
}

// door is a listener and what comes through it.
type door struct {
	addr string
	kind server.Door
}

func run(ctx context.Context, cfg *config.Config, file *settings.File, log *slog.Logger) error {
	st, err := database(cfg)
	if err != nil {
		return err
	}
	defer st.Close()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	work, stopWork := context.WithCancel(context.Background())
	defer stopWork()

	doors := []door{{cfg.Addr, server.HomeDoor}}
	var way server.Ways
	var keep func(context.Context) // the connection to the outside
	var tailnet *ways.Tailnet
	switch {
	case cfg.Way == settings.Proxy:
		doors = append(doors, door{cfg.OutsideAddr, server.ProxyDoor})
	case cfg.Way == settings.Cloudflare && cfg.TunnelToken != "":
		doors = append(doors, door{server.TunnelTarget, server.TunnelDoor})
		t := &ways.Tunnel{Token: cfg.TunnelToken, Log: log}
		way, keep = t, t.Run
	case cfg.Way == settings.Tailscale:
		tailnet = &ways.Tailnet{
			Dir: filepath.Join(cfg.DataDir, "tailscale"), Name: "parcelyard", Log: log, Own: server.Through(server.TailnetDoor),
			Funnel: func(ctx context.Context, c net.Conn, visitor netip.Addr) context.Context {
				return server.From(ctx, c, server.FunnelDoor, visitor)
			},
			Host: func(host string) {
				// The first time, or when the owner has renamed the device. Links need the address, so start again with it.
				if file.Get().ShareHost == host {
					return
				}
				if err := file.Change(func(s *settings.Settings) error { s.ShareHost, s.AdminHost = host, host; return nil }); err != nil {
					log.Error("keeping the address", "error", err)
					return
				}
				time.AfterFunc(2*time.Second, stop) // the page that waits for the address sees it before
			},
		}
		way, keep = tailnet, tailnet.Run
	}

	srv, err := server.New(ctx, server.Options{Config: cfg, Settings: file, Store: st, Log: log, Stop: stop, Ways: way, Version: version})
	if err != nil {
		return err
	}
	if tailnet != nil {
		tailnet.Handler = srv
	}
	failed := make(chan error, len(doors))
	var servers []*http.Server
	for _, d := range doors {
		ln, err := net.Listen("tcp", d.addr)
		if err != nil {
			for _, hs := range servers {
				hs.Close()
			}
			return err
		}
		hs := &http.Server{
			Handler: srv, ConnContext: server.Through(d.kind), DisableGeneralOptionsHandler: true, ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 16 * time.Minute, MaxHeaderBytes: 64 << 10,
			ErrorLog: slog.NewLogLogger(slog.DiscardHandler, slog.LevelError), // its lines name visitor addresses
		}
		servers = append(servers, hs)
		go func() { failed <- hs.Serve(ln) }()
	}
	srv.Start(work)
	var kept sync.WaitGroup
	if keep != nil {
		kept.Go(func() { keep(work) })
	}
	kept.Go(func() { prove(work, cfg.DataDir, log) })
	log.Info("Parcelyard is running", "version", version, "listening", cfg.Addr, "way", cfg.Way, "data", cfg.DataDir, "r2", cfg.R2.Enabled())
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("Parcelyard is stopping")
	// Docker kills us after 30 seconds. Whatever hangs, the database is safe: every change is a transaction.
	late := time.AfterFunc(25*time.Second, func() { log.Error("stopping takes too long, giving up"); os.Exit(1) })
	defer late.Stop()
	stopWork()
	kept.Wait()
	srv.Wait()
	// Short requests get the time to finish. Long downloads never would, they are cut and resume by themselves.
	end, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	var ending sync.WaitGroup
	for _, hs := range servers {
		ending.Go(func() {
			if hs.Shutdown(end) != nil {
				hs.Close()
			}
		})
	}
	ending.Wait()
	srv.Sent(5 * time.Second)
	return nil
}

// existing opens the database of a server that has run at least once.
func existing() (*config.Config, *store.Store, error) {
	cfg, _, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	if wipe.Removed(cfg.DataDir) {
		return nil, nil, errors.New("Parcelyard has been uninstalled here. To use it again: parcelyard reset")
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, wipe.Database)); err != nil {
		return nil, nil, fmt.Errorf("no database in %s. Start the server first", cfg.DataDir)
	}
	st, err := database(cfg)
	return cfg, st, err
}

func access(ctx context.Context, args []string) error {
	first := slices.Equal(args, []string{"--first"})
	if len(args) > 0 && !first {
		return errors.New("parcelyard setup [--first]. With --first there is only a link if no password has been set yet")
	}
	cfg, st, err := existing()
	if err != nil {
		return err
	}
	defer st.Close()
	password, err := st.Setting(ctx, "password")
	if err != nil {
		return err
	}
	u := tui.New()
	if first && password != "" {
		if u != nil {
			u.Say("There is a password already, so nothing is left to do. Open this in your browser:")
			u.Line(home(cfg.Addr) + "/admin")
			u.Gap()
		} else {
			fmt.Printf("There is a password already. Open %s/admin\n", home(cfg.Addr))
		}
		return nil
	}
	if u != nil && health(ctx) == nil {
		here, err := u.Select("How do you want to go on?", []tui.Option{
			{Title: "In the browser", Text: "You get a link. The assistant there asks the same questions and shows a little more."},
			{Title: "Here in the terminal", Text: "Everything with the keyboard, right here."},
		}, 0)
		if errors.Is(err, tui.ErrCancelled) {
			u.Hint("You can go on at any time with: docker compose exec parcelyard parcelyard setup")
			u.Gap()
			return nil
		}
		if err != nil {
			return err
		}
		if here == 1 {
			if err := choosePassword(ctx, u, st, cfg.Addr); err != nil {
				return u.End(err)
			}
			if password == "" {
				if err := guide(ctx, u); err != nil {
					u.End(err)
					u.Hint("The password is set. You can go on at any time with: docker compose exec parcelyard parcelyard connect")
					u.Gap()
					return nil
				}
			}
			ready(u, cfg.Addr)
			return nil
		}
	}
	code, err := server.NewSetupCode(ctx, st)
	if err != nil {
		return err
	}
	link := home(cfg.Addr) + "/admin/setup#" + code
	if u != nil {
		u.Gap()
		u.Say("Open this link in your browser and set a password:")
		u.Line(link)
		u.Gap()
		u.Hint("It works once and for one hour. A new one: docker compose exec parcelyard parcelyard setup")
		u.Gap()
		return nil
	}
	fmt.Printf("Open this link in your browser and set a password. It works once and for one hour:\n\n  %s\n\n", link)
	if os.Getenv("PARCELYARD_HOST") == "" {
		fmt.Println("From another computer in your network, put the address of this one in place of localhost.")
	}
	return nil
}

func backup(ctx context.Context) error {
	cfg, st, err := existing()
	if err != nil {
		return err
	}
	defer st.Close()
	dir := filepath.Join(cfg.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	target := filepath.Join(dir, "parcelyard-"+time.Now().Format("2006-01-02-150405")+".db")
	if err := st.Backup(ctx, target); err != nil {
		return err
	}
	fmt.Println(target)
	old, err := filepath.Glob(filepath.Join(dir, "parcelyard-*.db"))
	if err != nil {
		return err
	}
	sort.Strings(old)
	for _, f := range old[:max(0, len(old)-14)] {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}

// stepBack prepares going back to the previous version. The server must be stopped.
func stepBack(ctx context.Context) error {
	if health(ctx) == nil {
		return errors.New("the server is still running. Stop it first: docker compose stop parcelyard")
	}
	cfg, st, err := existing()
	if err != nil {
		return err
	}
	defer st.Close()
	// Came through an update: the one before is still there and adapts the database itself.
	if there, err := update.Reject(cfg.DataDir, version); err != nil {
		return err
	} else if there {
		fmt.Println("Version " + version + " is put aside. Start Parcelyard again, then the version before runs: docker compose up -d")
		return nil
	}
	if err := st.StepBack(ctx); err != nil {
		return err
	}
	fmt.Println("The database now fits the previous version. Do not start this program again, start the old image.")
	return nil
}

func health(ctx context.Context) error {
	cfg, _, err := config.Load()
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(strings.ToLower(res.Status))
	}
	return nil
}
